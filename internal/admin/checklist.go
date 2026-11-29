package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"time"
)

// The setup checklist in analytics (PRD PA-67): first event, first identified user and first
// custom event, each ticked from what has arrived. Ticks are kept on the project once seen, so
// erasing the event that ticked one never unticks it and a finished list costs no queries.

type checkItem struct {
	Done    bool   `json:"done"`
	At      string `json:"at,omitempty"`
	Event   string `json:"event,omitempty"`   // the custom event that ticked it
	Skipped bool   `json:"skipped,omitempty"` // the person said it does not apply (no sign-in, say)
}

func (i checkItem) settled() bool { return i.Done || i.Skipped }

type checklist struct {
	Event      checkItem `json:"event"`
	Identified checkItem `json:"identified"`
	Custom     checkItem `json:"custom"`
	Dismissed  bool      `json:"dismissed"`
}

func (c checklist) complete() bool {
	return c.Event.Done && c.Identified.settled() && c.Custom.settled()
}

// setupChecklist: GET /api/projects/{id}/setup-checklist
func (a *API) setupChecklist(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	c := a.loadChecklist(ctx, pid)
	if !c.complete() && !c.Dismissed {
		before := c
		a.tickChecklist(ctx, pid, &c)
		if c != before {
			a.saveChecklist(ctx, pid, c)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	send(w, 200, c)
}

// dismissChecklist: POST /api/projects/{id}/setup-checklist/dismiss hides it for the project
func (a *API) dismissChecklist(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	c := a.loadChecklist(ctx, pid)
	c.Dismissed = true
	if err := a.saveChecklist(ctx, pid, c); err != nil {
		send(w, 500, bad("save_failed", "That did not save. Try again."))
		return
	}
	send(w, 200, c)
}

// skipChecklist: POST /api/projects/{id}/setup-checklist/skip {"item":"identified"|"custom"} sets a
// step aside; a later matching event still ticks it
func (a *API) skipChecklist(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var b struct{ Item string }
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&b)
	pid := intPath(r, "id")
	c := a.loadChecklist(ctx, pid)
	switch b.Item {
	case "identified":
		c.Identified.Skipped = true
	case "custom":
		c.Custom.Skipped = true
	default:
		send(w, 400, bad("invalid_item", "Only the identify and custom event steps can be skipped."))
		return
	}
	if err := a.saveChecklist(ctx, pid, c); err != nil {
		send(w, 500, bad("save_failed", "That did not save. Try again."))
		return
	}
	send(w, 200, c)
}

func (a *API) loadChecklist(ctx context.Context, pid int64) checklist {
	var c checklist
	var raw sql.NullString
	a.db().QueryRowContext(ctx, `SELECT json_extract(settings, '$.setup_checklist') FROM projects WHERE id = ?`, pid).Scan(&raw)
	if raw.Valid && raw.String != "" {
		json.Unmarshal([]byte(raw.String), &c)
	}
	return c
}

func (a *API) saveChecklist(ctx context.Context, pid int64, c checklist) error {
	js, _ := json.Marshal(c)
	_, err := a.db().ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.setup_checklist', json(?)), updated_at = ? WHERE id = ?`, string(js), now(), pid)
	return err
}

// tickChecklist looks for each item not yet ticked: one pass over the project's rows each, and
// only until it ticks, since ticks are saved.
func (a *API) tickChecklist(ctx context.Context, pid int64, c *checklist) {
	d, ok := a.Events.(interface{ DB() *sql.DB })
	if !ok {
		return
	}
	db := d.DB()
	first := func(where string) (time.Time, string, bool) {
		var at sql.NullTime
		var ev sql.NullString
		err := db.QueryRowContext(ctx, `SELECT min(timestamp), arg_min(event, timestamp) FROM events WHERE project_id = ? AND `+where, uint64(pid)).Scan(&at, &ev)
		return at.Time, ev.String, err == nil && at.Valid
	}
	stamp := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	if !c.Event.Done {
		if at, _, ok := first(`event <> '$verify'`); ok { // a test from platform verify is not the site
			c.Event = checkItem{Done: true, At: stamp(at)}
		}
	}
	if !c.Identified.Done {
		if at, _, ok := first(`user_id <> ''`); ok {
			c.Identified = checkItem{Done: true, At: stamp(at), Skipped: c.Identified.Skipped}
		}
	}
	if !c.Custom.Done {
		// names starting with $ are the ones the script sends by itself
		if at, ev, ok := first(`NOT starts_with(event, '$')`); ok {
			c.Custom = checkItem{Done: true, At: stamp(at), Event: ev, Skipped: c.Custom.Skipped}
		}
	}
}
