package leads

import (
	"context"
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

// API serves a project's leads to its team. Reading needs editor: they are people's own words.
type API struct {
	DB     *sql.DB
	Events store.EventStore
}

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/leads"
	mux.HandleFunc("GET "+p, guard("editor", a.list))
	mux.HandleFunc("GET "+p+"/{lid}", guard("editor", a.get))
	mux.HandleFunc("DELETE "+p+"/{lid}", guard("editor", a.remove))
	mux.HandleFunc("POST "+p+"/forget", guard("editor", a.forget))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func pid(r *http.Request) int64 {
	v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return v
}

type Lead struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Email     string  `json:"email"`
	Form      string  `json:"form"`
	Page      string  `json:"page"`
	Fields    []Field `json:"fields"`
	CreatedAt string  `json:"created_at"`
	Source    string  `json:"source"`
	Pages     int64   `json:"pages"`
	Linked    bool    `json:"linked"` // the visit was found
	session   string
}

// placeholders: a visit whose answers never came (the send failed) is let go after a day
func (a *API) sweep(ctx context.Context, project int64) {
	a.DB.ExecContext(ctx, `DELETE FROM leads WHERE project_id = ? AND fields = '[]' AND created_at < ?`, project, iso(time.Now().Add(-24*time.Hour)))
}

func (a *API) load(ctx context.Context, project int64, where string, args ...any) []*Lead {
	rows, err := a.DB.QueryContext(ctx, `SELECT id, name, email, form, page, fields, created_at, session_id FROM leads WHERE project_id = ? AND fields <> '[]' `+where,
		append([]any{project}, args...)...)
	if err != nil {
		slog.Warn("leads: list", "err", err)
		return nil
	}
	defer rows.Close()
	var out []*Lead
	for rows.Next() {
		l := &Lead{}
		var fs string
		if rows.Scan(&l.ID, &l.Name, &l.Email, &l.Form, &l.Page, &fs, &l.CreatedAt, &l.session) == nil {
			json.Unmarshal([]byte(fs), &l.Fields)
			if l.Fields == nil {
				l.Fields = []Field{}
			}
			out = append(out, l)
		}
	}
	return out
}

func (a *API) q(ctx context.Context, sqlText string, args ...any) []store.Row {
	res, err := a.Events.Query(ctx, []store.Plan{{SQL: sqlText, Args: args}}, store.Limits{Timeout: 10 * time.Second, MaxRows: 5000})
	if err != nil {
		slog.Warn("leads: query", "err", err)
		return nil
	}
	if len(res) == 0 {
		return nil
	}
	return res[0]
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func num(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int32:
		return int64(x)
	case uint64:
		return int64(x)
	case uint32:
		return int64(x)
	case int:
		return int64(x)
	case float64:
		return int64(x)
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}

// sourceOf names where a visit came from: its campaign source, else the site that sent it, else
// its channel, else Direct
func sourceOf(utm, ref, channel string) string {
	switch {
	case utm != "":
		return utm
	case ref != "":
		return ref
	case channel != "":
		return channel
	}
	return "Direct"
}

// visits fills each lead's source and page count from its visit's events, one query for all
func (a *API) visits(ctx context.Context, project int64, ls []*Lead) {
	var ids []string
	oldest := time.Now()
	for _, l := range ls {
		if l.session == "" {
			continue
		}
		ids = append(ids, l.session)
		if t, err := time.Parse(time.RFC3339, l.CreatedAt); err == nil && t.Before(oldest) {
			oldest = t
		}
	}
	if len(ids) == 0 {
		return
	}
	rows := a.q(ctx, `SELECT session_id, arg_min(utm_source, timestamp) AS utm, arg_min(referrer_domain, timestamp) AS ref, arg_min(channel, timestamp) AS ch,
		count(*) FILTER (WHERE event = '$pageview') AS pages
		FROM events WHERE project_id = ? AND timestamp >= ? AND list_contains(?, session_id) GROUP BY 1`, uint64(project), oldest.Add(-26*time.Hour), ids)
	by := map[string]store.Row{}
	for _, r := range rows {
		by[str(r["session_id"])] = r
	}
	for _, l := range ls {
		if r, ok := by[l.session]; ok {
			l.Linked = true
			l.Source = sourceOf(str(r["utm"]), str(r["ref"]), str(r["ch"]))
			l.Pages = num(r["pages"])
		}
	}
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	a.sweep(ctx, pid(r))
	ls := a.load(ctx, pid(r), `ORDER BY created_at DESC LIMIT 200`)
	if ls == nil {
		ls = []*Lead{}
	}
	a.visits(ctx, pid(r), ls)
	var total int64
	a.DB.QueryRowContext(ctx, `SELECT count(*) FROM leads WHERE project_id = ? AND fields <> '[]'`, pid(r)).Scan(&total)
	send(w, 200, map[string]any{"leads": ls, "total": total})
}

// Step is one page of the visit, in order
type Step struct {
	Kind    string `json:"kind"` // page | contact | link | lead
	Path    string `json:"path"`
	At      string `json:"at"`
	Depth   int64  `json:"depth,omitempty"`   // % of the page scrolled
	Seconds int64  `json:"seconds,omitempty"` // time the page was in view
	Detail  string `json:"detail,omitempty"`  // the contact channel or the link
}

func (a *API) get(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	ls := a.load(ctx, pid(r), `AND id = ?`, r.PathValue("lid"))
	if len(ls) == 0 {
		send(w, 404, map[string]any{"code": "not_found", "message": "This lead was deleted or never existed."})
		return
	}
	l := ls[0]
	a.visits(ctx, pid(r), ls)
	steps := []Step{}
	if l.session != "" {
		created, _ := time.Parse(time.RFC3339, l.CreatedAt)
		rows := a.q(ctx, `SELECT event, pathname, timestamp, json_extract_string(properties, '$."$scroll_depth"') AS depth, json_extract_string(properties, '$."$engaged_ms"') AS ms,
			json_extract_string(properties, '$.channel') AS channel, json_extract_string(properties, '$."$link_slug"') AS slug
			FROM events WHERE project_id = ? AND session_id = ? AND timestamp >= ? AND event IN ('$pageview', '$pageleave', '$contact', '$lead', '$link_click')
			ORDER BY timestamp LIMIT 300`, uint64(pid(r)), l.session, created.Add(-26*time.Hour))
		open := map[string]int{} // path → its newest page step not yet left
		for _, e := range rows {
			at := ""
			if t, ok := e["timestamp"].(time.Time); ok {
				at = t.UTC().Format(time.RFC3339)
			}
			path := str(e["pathname"])
			switch str(e["event"]) {
			case "$pageview":
				open[path] = len(steps)
				steps = append(steps, Step{Kind: "page", Path: path, At: at})
			case "$pageleave":
				if i, ok := open[path]; ok {
					steps[i].Depth = num(e["depth"])
					steps[i].Seconds = num(e["ms"]) / 1000
					delete(open, path)
				}
			case "$contact":
				steps = append(steps, Step{Kind: "contact", Path: path, At: at, Detail: str(e["channel"])})
			case "$link_click":
				steps = append(steps, Step{Kind: "link", Path: path, At: at, Detail: str(e["slug"])})
			case "$lead":
				steps = append(steps, Step{Kind: "lead", Path: path, At: at})
			}
		}
	}
	send(w, 200, map[string]any{"lead": l, "steps": steps})
}

func (a *API) remove(w http.ResponseWriter, r *http.Request) {
	res, _ := a.DB.ExecContext(r.Context(), `DELETE FROM leads WHERE project_id = ? AND id = ?`, pid(r), r.PathValue("lid"))
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 404, map[string]any{"code": "not_found", "message": "This lead was already deleted."})
		return
	}
	send(w, 200, map[string]any{"deleted": 1})
}

// forget deletes every lead from one email: a person asking to be removed
func (a *API) forget(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Email string `json:"email"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&b)
	email := strings.ToLower(strings.TrimSpace(b.Email))
	if !strings.Contains(email, "@") {
		send(w, 400, map[string]any{"code": "invalid", "message": "Enter the email the person sent.", "field": "email"})
		return
	}
	// the email may sit in any answer, not only the one found as the email
	res, err := a.DB.ExecContext(r.Context(), `DELETE FROM leads WHERE project_id = ? AND (email = ? OR instr(lower(fields), ?) > 0)`, pid(r), email, `"`+email+`"`)
	if err != nil {
		send(w, 500, map[string]any{"code": "failed", "message": "Couldn't delete. Try again."})
		return
	}
	n, _ := res.RowsAffected()
	send(w, 200, map[string]any{"deleted": n})
}

// Forget deletes the leads of erased visitors (People, erase a person)
func Forget(ctx context.Context, db *sql.DB, project int64, deviceIDs []string) {
	for _, d := range deviceIDs {
		if d != "" {
			db.ExecContext(ctx, `DELETE FROM leads WHERE project_id = ? AND device_id = ?`, project, d)
		}
	}
}
