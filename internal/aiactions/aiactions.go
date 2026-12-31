// Package aiactions: what AI apps changed in a project, after the person confirmed it (AI agents
// PRD 4.3), with Undo for 7 days on creations. Undo goes through the app's own routes as the person
// pressing it, so their role is checked again.
package aiactions

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"time"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	DB  *sql.DB
	App http.Handler
}

type Action struct {
	ID        string            `json:"id"`
	Tool      string            `json:"tool"`
	Client    string            `json:"client"`
	Who       string            `json:"who"`
	Values    map[string]string `json:"values"`
	Ref       string            `json:"ref"`
	CreatedAt string            `json:"created_at"`
	UndoUntil string            `json:"undo_until,omitempty"`
	UndoneAt  string            `json:"undone_at,omitempty"`
	CanUndo   bool              `json:"can_undo"`
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/ai-actions"
	mux.HandleFunc("GET "+p, guard("viewer", a.list))
	mux.HandleFunc("POST "+p+"/{aid}/undo", guard("editor", a.undo))
}

// undoOf says how a creation is taken back; changes that aren't creations have no undo.
func undoOf(project int64, tool, ref string) (method, path string, body any) {
	base := "/api/projects/" + strconv.FormatInt(project, 10)
	e := url.PathEscape(ref)
	switch tool {
	case "create_goal":
		return "DELETE", base + "/goals/" + e, nil
	case "create_monitor":
		return "DELETE", base + "/monitors/" + e, nil
	case "create_short_link":
		return "DELETE", base + "/links/" + e, nil
	case "create_alert":
		return "PATCH", base + "/alert-rules/" + e, map[string]any{"enabled": false}
	case "create_share_card":
		return "DELETE", base + "/share-cards/" + e, nil
	case "annotate":
		return "DELETE", base + "/notes/" + e, nil
	}
	return "", "", nil
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT x.id, x.tool, x.client, coalesce(u.name, u.email, ''), x.confirmed_json, coalesce(x.result_ref, ''), x.created_at,
		coalesce(x.undo_until, ''), coalesce(x.undone_at, '') FROM ai_actions x LEFT JOIN users u ON u.id = x.user_id
		WHERE x.project_id = ? ORDER BY x.created_at DESC LIMIT 100`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "AI changes could not be read."))
		return
	}
	defer rows.Close()
	now := time.Now().UTC().Format(time.RFC3339)
	out := []Action{}
	for rows.Next() {
		var x Action
		var vals string
		rows.Scan(&x.ID, &x.Tool, &x.Client, &x.Who, &vals, &x.Ref, &x.CreatedAt, &x.UndoUntil, &x.UndoneAt)
		json.Unmarshal([]byte(vals), &x.Values)
		m, _, _ := undoOf(pid(r), x.Tool, x.Ref)
		x.CanUndo = m != "" && x.Ref != "" && x.UndoneAt == "" && x.UndoUntil > now
		out = append(out, x)
	}
	send(w, 200, map[string]any{"actions": out})
}

func (a *API) undo(w http.ResponseWriter, r *http.Request) {
	var tool, ref, until, undone string
	err := a.DB.QueryRowContext(r.Context(), `SELECT tool, coalesce(result_ref, ''), coalesce(undo_until, ''), coalesce(undone_at, '') FROM ai_actions WHERE id = ? AND project_id = ?`,
		r.PathValue("aid"), pid(r)).Scan(&tool, &ref, &until, &undone)
	if err != nil {
		send(w, 404, problem("not_found", "Not found."))
		return
	}
	now := time.Now().UTC().Format(time.RFC3339)
	method, path, body := undoOf(pid(r), tool, ref)
	switch {
	case undone != "":
		send(w, 409, problem("already_undone", "This change was already undone."))
		return
	case method == "" || ref == "":
		send(w, 400, problem("no_undo", "Only things an AI app created can be undone here."))
		return
	case until <= now:
		send(w, 400, problem("undo_expired", "Undo lasts 7 days, and this change is older."))
		return
	}
	var rd *bytes.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	} else {
		rd = bytes.NewReader(nil)
	}
	// the same person, through the app's own route: their role is checked there again
	req := httptest.NewRequestWithContext(r.Context(), method, path, rd)
	req.Header = r.Header.Clone()
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = r.RemoteAddr
	rec := httptest.NewRecorder()
	a.App.ServeHTTP(rec, req)
	if rec.Code >= 400 && rec.Code != 404 { // 404: it's already gone, which is what undo wants
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rec.Code)
		w.Write(rec.Body.Bytes())
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE ai_actions SET undone_at = ? WHERE id = ?`, now, r.PathValue("aid"))
	send(w, 200, map[string]any{"ok": true})
}
