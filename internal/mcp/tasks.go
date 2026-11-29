package mcp

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* ─────────────────────────────────────────────────────────
 * TASKS (io.modelcontextprotocol/tasks, SEP-2663, 2026-07-28): long jobs
 * run in the background while the AI keeps working (AI agents PRD 3).
 *
 *   who          the client says it supports tasks in each request's
 *                _meta; the server alone decides which calls become one
 *   start        a slow tool (taskTools) is stored first, then run on a
 *                goroutine with the caller's context; the reply is the
 *                flat handle: resultType "task", taskId, status…
 *   check        tasks/get returns the status, and once done the tool's
 *                result inline; tasks/cancel stops it at the next safe
 *                point; tasks/update acknowledges (no tool asks mid-run yet)
 *   owner        every tasks/* call checks the task is the caller's;
 *                anyone else gets -32602, as if it didn't exist
 *   no tasks     a client without the extension gets a job id in the
 *                answer and the get_job / cancel_job tools instead
 *   limits       two running jobs per person; more wait their turn
 * ───────────────────────────────────────────────────────── */

const tasksExt = "io.modelcontextprotocol/tasks"

// taskTools are the tools that may take longer than about 20 seconds.
var taskTools = map[string]bool{"investigate": true, "verify_install": true}

type taskState struct {
	ID             string          `json:"taskId"`
	Status         string          `json:"status"`
	StatusMessage  string          `json:"statusMessage,omitempty"`
	CreatedAt      string          `json:"createdAt"`
	LastUpdatedAt  string          `json:"lastUpdatedAt"`
	TTLMs          int64           `json:"ttlMs"`
	PollIntervalMs int64           `json:"pollIntervalMs,omitempty"`
	Result         json.RawMessage `json:"result,omitempty"`
	Error          json.RawMessage `json:"error,omitempty"`
}

type createTaskResult struct {
	sdk.ResultBase
	ResultType string `json:"resultType"`
	taskState
}

type taskParams struct {
	sdk.ParamsBase
	TaskID         string         `json:"taskId"`
	InputResponses map[string]any `json:"inputResponses,omitempty"`
}

type getTaskResult struct {
	sdk.ResultBase
	ResultType string `json:"resultType"`
	taskState
}

type ackResult struct {
	sdk.ResultBase
	ResultType string `json:"resultType"`
}

// a running job's cancel switch, and each person's running count
type runner struct {
	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	slots   map[int64]chan struct{}
}

var jobs = &runner{cancels: map[string]context.CancelFunc{}, slots: map[int64]chan struct{}{}}

func (r *runner) slot(uid int64) chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.slots[uid] == nil {
		r.slots[uid] = make(chan struct{}, 2) // two running jobs per person (free service limit)
	}
	return r.slots[uid]
}

func newTaskID() string {
	b := make([]byte, 16)
	rand.Read(b)
	return "t_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

func iso(t time.Time) string { return t.UTC().Format(time.RFC3339) }

// clientHasTasks reads the per-request client capabilities in _meta.
func clientHasTasks(meta map[string]any) bool {
	caps, _ := meta[sdk.MetaKeyClientCapabilities].(map[string]any)
	ext, _ := caps["extensions"].(map[string]any)
	_, ok := ext[tasksExt]
	return ok
}

// ttl for a task: an hour for investigations, a day for the rest
func ttlFor(tool string) time.Duration {
	if tool == "investigate" || tool == "verify_install" {
		return time.Hour
	}
	return 24 * time.Hour
}

// wantsTask says whether this call should run in the background.
func wantsTask(tool string, args json.RawMessage) bool {
	if !taskTools[tool] {
		return false
	}
	if tool == "verify_install" {
		var a struct {
			WaitS int `json:"wait_s"`
		}
		json.Unmarshal(args, &a)
		return a.WaitS > 20
	}
	return true
}

// startTask stores a task and runs the call in the background.
func (s *Service) startTask(ctx context.Context, c *caller, tool string, run func(context.Context) (sdk.Result, error)) (taskState, error) {
	now := s.now()
	ttl := ttlFor(tool)
	st := taskState{ID: newTaskID(), Status: "working", StatusMessage: "Started.", CreatedAt: iso(now), LastUpdatedAt: iso(now), TTLMs: ttl.Milliseconds(), PollIntervalMs: 3000}
	if _, err := s.Meta.ExecContext(ctx, `INSERT INTO mcp_tasks (id, user_id, key_id, tool, status, status_message, ttl_ms, created_at, updated_at) VALUES (?, ?, ?, ?, 'working', ?, ?, ?, ?)`,
		st.ID, c.who.UserID, fmt.Sprint(c.who.Connection), tool, st.StatusMessage, st.TTLMs, st.CreatedAt, st.LastUpdatedAt); err != nil {
		return st, err
	}
	bg, cancel := context.WithTimeout(context.WithoutCancel(ctx), ttl)
	bg = context.WithValue(bg, taskKey{}, st.ID)
	jobs.mu.Lock()
	jobs.cancels[st.ID] = cancel
	jobs.mu.Unlock()
	go func() {
		defer cancel()
		defer func() { jobs.mu.Lock(); delete(jobs.cancels, st.ID); jobs.mu.Unlock() }()
		slot := jobs.slot(c.who.UserID)
		select {
		case slot <- struct{}{}:
		default:
			s.progress(bg, "Waiting for your other jobs to finish.")
			select {
			case slot <- struct{}{}:
			case <-bg.Done():
			}
		}
		defer func() { <-slot }()
		if bg.Err() != nil {
			s.finish(st.ID, "cancelled", "Cancelled.", nil, nil)
			return
		}
		s.progress(bg, "Working on it.")
		res, err := run(bg)
		switch {
		case bg.Err() == context.Canceled:
			s.finish(st.ID, "cancelled", "Cancelled; nothing was changed.", nil, nil)
		case err != nil:
			// a tool error is a completed task with isError; only protocol errors fail it
			if te, ok := asTool(err).(*toolError); ok && te != nil {
				r := &sdk.CallToolResult{IsError: true, Content: []sdk.Content{&sdk.TextContent{Text: te.text()}}}
				b, _ := json.Marshal(r)
				s.finish(st.ID, "completed", "Done, with an error.", b, nil)
				return
			}
			e, _ := json.Marshal(map[string]any{"code": -32603, "message": err.Error()})
			s.finish(st.ID, "failed", "It failed: "+err.Error(), nil, e)
		default:
			b, _ := json.Marshal(res)
			s.finish(st.ID, "completed", "Done.", b, nil)
		}
	}()
	return st, nil
}

type taskKey struct{}

// progress puts a line in the running task's statusMessage (no progress notifications on tasks).
func (s *Service) progress(ctx context.Context, msg string) {
	id, _ := ctx.Value(taskKey{}).(string)
	if id == "" {
		return
	}
	s.Meta.ExecContext(context.WithoutCancel(ctx), `UPDATE mcp_tasks SET status_message = ?, updated_at = ? WHERE id = ? AND status = 'working'`, msg, iso(s.now()), id)
}

func (s *Service) finish(id, status, msg string, result, errObj []byte) {
	s.Meta.Exec(`UPDATE mcp_tasks SET status = ?, status_message = ?, result = ?, error = ?, updated_at = ? WHERE id = ? AND status IN ('working','input_required')`,
		status, msg, nullBytes(result), nullBytes(errObj), iso(s.now()), id)
}

func nullBytes(b []byte) any {
	if b == nil {
		return nil
	}
	return string(b)
}

// loadTask reads a task of the caller's; anyone else's is "not found".
func (s *Service) loadTask(ctx context.Context, c *caller, id string) (taskState, error) {
	var st taskState
	var created, updated string
	var res, errObj sql.NullString
	err := s.Meta.QueryRowContext(ctx, `SELECT id, status, status_message, result, error, ttl_ms, created_at, updated_at FROM mcp_tasks WHERE id = ? AND user_id = ?`, id, c.who.UserID).
		Scan(&st.ID, &st.Status, &st.StatusMessage, &res, &errObj, &st.TTLMs, &created, &updated)
	if err != nil {
		return st, &jsonrpc.Error{Code: -32602, Message: "Failed to retrieve task: Task not found"}
	}
	if t, err := time.Parse(time.RFC3339, created); err == nil && s.now().After(t.Add(time.Duration(st.TTLMs)*time.Millisecond)) {
		return st, &jsonrpc.Error{Code: -32602, Message: "Failed to retrieve task: Task expired"}
	}
	st.CreatedAt, st.LastUpdatedAt = created, updated
	if st.Status == "working" {
		st.PollIntervalMs = 3000
		if t, err := time.Parse(time.RFC3339, created); err == nil && s.now().Sub(t) > time.Minute {
			st.PollIntervalMs = 10000
		}
	}
	if res.Valid {
		st.Result = json.RawMessage(res.String)
	}
	if errObj.Valid {
		st.Error = json.RawMessage(errObj.String)
	}
	return st, nil
}

var errNoTasks = &jsonrpc.Error{Code: -32021, Message: "Missing required client capability", Data: json.RawMessage(`{"requiredCapabilities":{"extensions":{"io.modelcontextprotocol/tasks":{}}}}`)}

// tasksExtension adds the tasks methods, the middleware that starts tasks, and the job fallback.
func (s *Service) tasksExtension(srv *sdk.Server, c *caller) {
	sdk.AddReceivingCustomMethod(srv, "tasks/get", func(ctx context.Context, _ *sdk.ServerSession, p *taskParams) (*getTaskResult, error) {
		if !clientHasTasks(p.GetMeta()) {
			return nil, errNoTasks
		}
		st, err := s.loadTask(ctx, c, p.TaskID)
		if err != nil {
			return nil, err
		}
		return &getTaskResult{ResultType: "complete", taskState: st}, nil
	})
	sdk.AddReceivingCustomMethod(srv, "tasks/update", func(ctx context.Context, _ *sdk.ServerSession, p *taskParams) (*ackResult, error) {
		if !clientHasTasks(p.GetMeta()) {
			return nil, errNoTasks
		}
		if _, err := s.loadTask(ctx, c, p.TaskID); err != nil {
			return nil, err
		}
		return &ackResult{ResultType: "complete"}, nil
	})
	sdk.AddReceivingCustomMethod(srv, "tasks/cancel", func(ctx context.Context, _ *sdk.ServerSession, p *taskParams) (*ackResult, error) {
		if !clientHasTasks(p.GetMeta()) {
			return nil, errNoTasks
		}
		if _, err := s.loadTask(ctx, c, p.TaskID); err != nil {
			return nil, err
		}
		s.cancelTask(p.TaskID)
		return &ackResult{ResultType: "complete"}, nil
	})

	srv.AddReceivingMiddleware(func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			if p := req.GetParams(); p != nil {
				s.noteCaps(ctx, p.GetMeta(), req.GetSession())
			}
			switch method {
			case "tools/list":
				// the job tools are only for clients without tasks
				res, err := next(ctx, method, req)
				if lr, ok := res.(*sdk.ListToolsResult); ok && err == nil {
					meta := req.GetParams().GetMeta()
					tasks, asks := clientHasTasks(meta), clientCanAsk(meta, req.GetSession())
					var keep []*sdk.Tool
					for _, t := range lr.Tools {
						// job tools only without tasks; removals only where the person can be asked
						if tasks && (t.Name == "get_job" || t.Name == "cancel_job") {
							continue
						}
						if !asks && t.Annotations != nil && t.Annotations.DestructiveHint != nil && *t.Annotations.DestructiveHint {
							continue
						}
						keep = append(keep, t)
					}
					lr.Tools = keep
				}
				return res, err
			case "tools/call":
				p, ok := req.GetParams().(*sdk.CallToolParamsRaw)
				if !ok || !wantsTask(p.Name, p.Arguments) || c.who.UserID == 0 {
					return next(ctx, method, req)
				}
				run := func(bg context.Context) (sdk.Result, error) {
					res, err := next(bg, method, req)
					if err == nil {
						if r, ok := res.(*sdk.CallToolResult); ok && r.IsError {
							return r, nil
						}
					}
					return res, err
				}
				st, err := s.startTask(ctx, c, p.Name, run)
				if err != nil {
					return next(ctx, method, req) // can't store it: answer directly instead
				}
				if clientHasTasks(p.GetMeta()) {
					return &createTaskResult{ResultType: "task", taskState: st}, nil
				}
				// no tasks in this client: say where to check
				return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: fmt.Sprintf(
					"This runs in the background (job %s, status working). Check it with get_job in a little while; cancel it with cancel_job.", st.ID)}},
					StructuredContent: map[string]any{"job_id": st.ID, "status": "working", "check_with": "get_job"}}, nil
			}
			return next(ctx, method, req)
		}
	})

	// the fallback tools
	type jobIn struct {
		JobID string `json:"job_id" jsonschema:"The id from the answer that started the job, like t_…"`
	}
	add(s, srv, c, "mcp:read", "get_job", "Check a background job",
		"The status of a job started earlier, and its answer once it's done.",
		func(ctx context.Context, in jobIn) (*sdk.CallToolResult, Out, error) {
			st, err := s.loadTask(ctx, c, in.JobID)
			if err != nil {
				return nil, Out{}, fail("not_found", "No job "+clean(trunc(in.JobID, 40))+".", "")
			}
			if st.Status == "completed" && len(st.Result) > 0 {
				var r sdk.CallToolResult
				if json.Unmarshal(st.Result, &r) == nil {
					return &r, Out{Result: map[string]any{"job_id": st.ID, "status": st.Status}}, nil
				}
			}
			return text(fmt.Sprintf("Job %s: %s. %s", st.ID, st.Status, st.StatusMessage)), Out{Result: map[string]any{"job_id": st.ID, "status": st.Status, "message": st.StatusMessage}}, nil
		})
	add(s, srv, c, "mcp:read", "cancel_job", "Cancel a background job",
		"Stops a running job at its next safe point. Nothing half-done is kept.",
		func(ctx context.Context, in jobIn) (*sdk.CallToolResult, Out, error) {
			if _, err := s.loadTask(ctx, c, in.JobID); err != nil {
				return nil, Out{}, fail("not_found", "No job "+clean(trunc(in.JobID, 40))+".", "")
			}
			s.cancelTask(in.JobID)
			return text("Asked job " + in.JobID + " to stop."), Out{}, nil
		})
}

func (s *Service) cancelTask(id string) {
	jobs.mu.Lock()
	cancel := jobs.cancels[id]
	jobs.mu.Unlock()
	if cancel != nil {
		cancel()
	} else {
		s.finish(id, "cancelled", "Cancelled.", nil, nil)
	}
}
