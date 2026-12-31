package mcp

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

/* ─────────────────────────────────────────────────────────
 * SAFE WRITES (AI agents PRD 4): the AI asks before it changes anything.
 *
 *   scope       changes:write, off by default at consent; the app's own
 *               routes check the person's role again (editor or more)
 *   confirm     clients that can ask the person (elicitation) get a
 *               form showing exactly what will change, prefilled and
 *               editable; the answer comes back with a signed
 *               requestState bound to the person, the tool, the
 *               arguments and ten minutes
 *   no form     other clients get a preview and a single-use
 *               confirm_token; the second call with confirm: true makes
 *               the change. Removals (type the name) aren't offered there
 *   decline     writes nothing and says so, so the AI doesn't retry
 *   record      every change lands in ai_actions: who, which app, which
 *               tool, the confirmed values, and what was made
 *   limits      30 changes an hour a person; the sample is read-only
 * ───────────────────────────────────────────────────────── */

const writeScope = "changes:write"

// confirmIn is added to every write tool's input for clients without a confirmation form.
type confirmIn struct {
	Confirm      bool   `json:"confirm,omitempty" jsonschema:"Only with confirm_token, after the user agreed to the preview."`
	ConfirmToken string `json:"confirm_token,omitempty" jsonschema:"The token from the preview."`
}

// field is one editable entry of a confirmation form (flat, as elicitation requires).
type field struct {
	Key, Title, Default string
	Choices             []string
	Required            bool
}

// plan is what a write will do, shown to the person before it happens.
type plan struct {
	Project  ProjectRef
	Says     string  // "Create goal Sign up (event signed_up) on Tandem"
	Fields   []field // what they may edit
	TypeName string  // for removals: the person types this to confirm
}

var (
	usedTokens   = map[string]time.Time{}
	usedTokensMu sync.Mutex
	writeTimes   = map[int64][]time.Time{}
	writeTimesMu sync.Mutex
)

func (s *Service) mac(data string) string {
	if s.MAC == nil {
		return ""
	}
	return hex.EncodeToString(s.MAC("mcp-confirm", []byte(data)))
}

// stamp signs "user|tool|argsHash|expiry".
func (s *Service) stamp(uid int64, tool, args string, exp time.Time) string {
	body := fmt.Sprintf("%d|%s|%s|%d", uid, tool, args, exp.Unix())
	return base64.RawURLEncoding.EncodeToString([]byte(body)) + "." + s.mac(body)
}

func (s *Service) checkStamp(st string, uid int64, tool, args string) bool {
	b64, sig, ok := strings.Cut(st, ".")
	if !ok || s.MAC == nil {
		return false
	}
	raw, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil || !hmac.Equal([]byte(sig), []byte(s.mac(string(raw)))) {
		return false
	}
	parts := strings.Split(string(raw), "|")
	if len(parts) != 4 || parts[0] != fmt.Sprint(uid) || parts[1] != tool || parts[2] != args {
		return false
	}
	exp, _ := strconv.ParseInt(parts[3], 10, 64)
	return s.now().Unix() <= exp
}

func argsHash(raw json.RawMessage) string {
	var m map[string]any
	json.Unmarshal(raw, &m)
	delete(m, "confirm")
	delete(m, "confirm_token")
	b, _ := json.Marshal(m) // map keys are sorted, so the same arguments hash the same
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:16])
}

// canAsk says whether this client can show a confirmation form: in this request's _meta (2026-07-28)
// or at initialize (older clients).
func canAsk(req *sdk.CallToolRequest) bool { return clientCanAsk(req.Params.GetMeta(), req.Session) }

func clientCanAsk(meta map[string]any, sess sdk.Session) bool {
	if caps, ok := meta[sdk.MetaKeyClientCapabilities].(map[string]any); ok {
		_, has := caps["elicitation"]
		return has
	}
	if ss, ok := sess.(*sdk.ServerSession); ok && ss != nil {
		if ip := ss.InitializeParams(); ip != nil && ip.Capabilities != nil {
			return ip.Capabilities.Elicitation != nil
		}
	}
	return false
}

func (s *Service) underLimit(uid int64) bool {
	writeTimesMu.Lock()
	defer writeTimesMu.Unlock()
	cut := s.now().Add(-time.Hour)
	var keep []time.Time
	for _, t := range writeTimes[uid] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	writeTimes[uid] = keep
	return len(keep) < 30
}

func (s *Service) counted(uid int64) {
	writeTimesMu.Lock()
	writeTimes[uid] = append(writeTimes[uid], s.now())
	writeTimesMu.Unlock()
}

// addWrite registers one write tool. prepare reads the arguments and says what will happen;
// apply makes the change with the values the person confirmed (edited form fields, or the
// arguments as previewed) and returns what to say and a reference to what was made.
func addWrite[In any](s *Service, srv *sdk.Server, c *caller, name, title, desc string, destructive bool,
	prepare func(ctx context.Context, in In) (plan, error),
	apply func(ctx context.Context, p plan, in In, values map[string]string) (string, string, error)) {
	if !c.grants[writeScope] {
		return
	}
	t := &sdk.Tool{Name: name, Title: title, Description: desc,
		Annotations: &sdk.ToolAnnotations{Title: title, ReadOnlyHint: false, DestructiveHint: &destructive, IdempotentHint: false, OpenWorldHint: no()}}
	sdk.AddTool(srv, t, func(ctx context.Context, req *sdk.CallToolRequest, in In) (*sdk.CallToolResult, Out, error) {
		cc := callerOf(ctx)
		if cc == nil || !cc.grants[writeScope] {
			return nil, Out{}, fail("insufficient_scope", "This connection may not make changes.", "Reconnect the app and tick Make changes on the consent screen.")
		}
		uid := cc.who.UserID
		p, err := prepare(ctx, in)
		if err != nil {
			return nil, Out{}, asTool(err)
		}
		var demo int
		s.Meta.QueryRowContext(ctx, `SELECT count(*) FROM projects WHERE id = ? AND json_extract(settings, '$.demo') IS NOT NULL`, p.Project.id).Scan(&demo)
		if demo > 0 {
			return text("The demo is read-only, so nothing was changed. Try this on one of your own sites."), Out{Project: &p.Project}, nil
		}
		if !s.underLimit(uid) {
			return nil, Out{}, fail("rate_limited", "That's 30 changes in the last hour, the limit.", "Wait a while, or make the change in the app.")
		}
		args := argsHash(req.Params.Arguments)
		values := map[string]string{}
		for _, f := range p.Fields {
			values[f.Key] = f.Default
		}
		var ci confirmIn
		json.Unmarshal(req.Params.Arguments, &ci)

		if canAsk(req) {
			if resp, ok := req.Params.InputResponses["confirm"]; ok && s.checkStamp(req.Params.RequestState, uid, name, args) {
				er, _ := resp.(*sdk.ElicitResult)
				if er == nil || er.Action != "accept" {
					return text("Nothing changed: you declined."), Out{Project: &p.Project, Result: map[string]any{"changed": false}}, nil
				}
				for k, v := range er.Content {
					if _, known := values[k]; known {
						values[k] = strings.TrimSpace(fmt.Sprint(v))
					}
				}
				if p.TypeName != "" && !strings.EqualFold(strings.TrimSpace(fmt.Sprint(er.Content["type_the_name"])), p.TypeName) {
					return text("Nothing changed: the name you typed didn't match " + p.TypeName + "."), Out{Project: &p.Project, Result: map[string]any{"changed": false}}, nil
				}
				return doWrite(s, ctx, cc, name, p, in, values, apply)
			}
			// ask: a flat form with what will happen and what can be edited
			props := map[string]any{}
			var required []string
			for _, f := range p.Fields {
				prop := map[string]any{"type": "string", "title": f.Title, "default": f.Default}
				if len(f.Choices) > 0 {
					prop["enum"] = f.Choices
				}
				props[f.Key] = prop
				if f.Required {
					required = append(required, f.Key)
				}
			}
			if p.TypeName != "" {
				props["type_the_name"] = map[string]any{"type": "string", "title": "Type " + p.TypeName + " to confirm"}
				required = append(required, "type_the_name")
			}
			schema := map[string]any{"type": "object", "properties": props}
			if len(required) > 0 {
				schema["required"] = required
			}
			return &sdk.CallToolResult{
				InputRequests: sdk.InputRequestMap{"confirm": &sdk.ElicitParams{Mode: "form", Message: p.Says + "?", RequestedSchema: schema}},
				RequestState:  s.stamp(uid, name, args, s.now().Add(10*time.Minute)),
			}, Out{}, nil
		}

		// no confirmation form in this client: preview, then a second call with the token
		if destructive {
			return nil, Out{}, fail("needs_confirmation", "Removing things needs your confirmation in a client that can ask you.", "Do it in the app, or use an AI app that supports confirmations.")
		}
		if ci.Confirm && ci.ConfirmToken != "" {
			usedTokensMu.Lock()
			_, used := usedTokens[ci.ConfirmToken]
			if !used {
				usedTokens[ci.ConfirmToken] = s.now()
			}
			for k, at := range usedTokens {
				if s.now().Sub(at) > time.Hour {
					delete(usedTokens, k)
				}
			}
			usedTokensMu.Unlock()
			if used || !s.checkStamp(ci.ConfirmToken, uid, name, args) {
				return nil, Out{}, fail("invalid_confirm_token", "That confirmation is used, expired, or for different values.", "Call again without confirm to get a new preview.")
			}
			return doWrite(s, ctx, cc, name, p, in, values, apply)
		}
		tok := s.stamp(uid, name, args, s.now().Add(10*time.Minute))
		return text("Preview, nothing changed yet: " + strings.TrimRight(p.Says, ".") + ".\nShow this to the user. If they agree, call " + name + " again with the same arguments plus confirm: true and confirm_token: " + tok),
			Out{Project: &p.Project, Result: map[string]any{"changed": false, "preview": p.Says, "confirm_token": tok}}, nil
	})
}

// doWrite makes the change and records it.
func doWrite[In any](s *Service, ctx context.Context, cc *caller, tool string, p plan, in In, values map[string]string,
	apply func(ctx context.Context, p plan, in In, values map[string]string) (string, string, error)) (*sdk.CallToolResult, Out, error) {
	said, ref, err := apply(ctx, p, in, values)
	if err != nil {
		return nil, Out{}, asTool(err)
	}
	s.counted(cc.who.UserID)
	conf, _ := json.Marshal(values)
	id := "act_" + newTaskID()[2:]
	s.Meta.ExecContext(ctx, `INSERT INTO ai_actions (id, user_id, project_id, client, tool, confirmed_json, result_ref, undo_until, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, cc.who.UserID, p.Project.id, orStr(cc.client, cc.who.Via), tool, string(conf), ref, iso(s.now().Add(7*24*time.Hour)), iso(s.now()))
	slog.Info("audit", "action", "ai_change", "user_id", cc.who.UserID, "project_id", p.Project.id, "tool", tool, "ref", ref, "client", orStr(cc.client, cc.who.Via))
	return text(said), Out{Project: &p.Project, Result: map[string]any{"changed": true, "ref": ref}}, nil
}

var seenCaps sync.Map // connection id → the caps JSON last stored

// noteCaps keeps what this connection's client declared it can do, for the status line in
// Settings › AI (AI agents PRD 7.3): from the facts, never from guesses about plans.
func (s *Service) noteCaps(ctx context.Context, meta map[string]any, sess sdk.Session) {
	c := callerOf(ctx)
	if c == nil || c.who.Connection == 0 {
		return
	}
	ext := map[string]any{}
	if caps, ok := meta[sdk.MetaKeyClientCapabilities].(map[string]any); ok {
		ext, _ = caps["extensions"].(map[string]any)
	} else if ss, ok := sess.(*sdk.ServerSession); ok && ss != nil {
		if ip := ss.InitializeParams(); ip != nil && ip.Capabilities != nil {
			for k, v := range ip.Capabilities.Extensions {
				ext[k] = v
			}
		}
	}
	_, skills := ext[skillsExt]
	_, tasks := ext[tasksExt]
	_, files := ext["io.modelcontextprotocol/files"]
	b, _ := json.Marshal(map[string]bool{"skills": skills, "tasks": tasks, "confirmations": clientCanAsk(meta, sess), "files": files})
	if prev, ok := seenCaps.Load(c.who.Connection); ok && prev.(string) == string(b) {
		return
	}
	seenCaps.Store(c.who.Connection, string(b))
	s.Meta.ExecContext(ctx, `UPDATE mcp_connections SET caps_json = ? WHERE id = ?`, string(b), c.who.Connection)
}
