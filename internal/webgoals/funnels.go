package webgoals

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"
)

// Funnel: 2 to 10 of the project's goals in order, counted within one visit (PRD 9.11, WA-22).
type Funnel struct {
	ID        string   `json:"id"`
	Name      string   `json:"name"`
	GoalIDs   []string `json:"goal_ids"`
	CreatedAt string   `json:"created_at"`
}

func (a *API) mountFunnels(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/web-funnels"
	mux.HandleFunc("GET "+p, guard("viewer", a.listFunnels))
	mux.HandleFunc("POST "+p, guard("editor", a.saveFunnel))
	mux.HandleFunc("PATCH "+p+"/{fid}", guard("editor", a.saveFunnel))
	mux.HandleFunc("DELETE "+p+"/{fid}", guard("editor", a.removeFunnel))
}

// Funnels returns a project's funnels, oldest first.
func Funnels(db *sql.DB, projectID int64) ([]Funnel, error) {
	rows, err := db.Query(`SELECT id, name, goal_ids, created_at FROM web_funnels WHERE project_id = ? AND deleted_at IS NULL ORDER BY created_at, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Funnel{}
	for rows.Next() {
		var f Funnel
		var ids string
		if rows.Scan(&f.ID, &f.Name, &ids, &f.CreatedAt) == nil {
			json.Unmarshal([]byte(ids), &f.GoalIDs)
			out = append(out, f)
		}
	}
	return out, rows.Err()
}

func (a *API) listFunnels(w http.ResponseWriter, r *http.Request) {
	fs, err := Funnels(a.DB, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Funnels could not be read.", ""))
		return
	}
	send(w, 200, map[string]any{"funnels": fs})
}

func (a *API) saveFunnel(w http.ResponseWriter, r *http.Request) {
	var f Funnel
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&f) != nil {
		send(w, 400, problem("invalid_body", "The funnel could not be read.", ""))
		return
	}
	f.Name = strings.TrimSpace(f.Name)
	if len(f.GoalIDs) < 2 || len(f.GoalIDs) > 10 {
		send(w, 400, problem("invalid_funnel", "Pick 2 to 10 steps.", "goal_ids"))
		return
	}
	// every step must be one of this project's goals
	goals, _ := List(a.DB, pid(r))
	have := map[string]string{}
	for _, g := range goals {
		have[g.ID] = g.Name
	}
	var names []string
	for _, id := range f.GoalIDs {
		n, ok := have[id]
		if !ok {
			send(w, 400, problem("invalid_funnel", "A step is not one of this project's goals.", "goal_ids"))
			return
		}
		names = append(names, n)
	}
	if f.Name == "" {
		f.Name = names[0] + " to " + names[len(names)-1]
	}
	if len(f.Name) > 120 {
		f.Name = f.Name[:120]
	}
	ids, _ := json.Marshal(f.GoalIDs)
	if fid := r.PathValue("fid"); fid != "" {
		res, _ := a.DB.Exec(`UPDATE web_funnels SET name = ?, goal_ids = ? WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, f.Name, string(ids), fid, pid(r))
		if n, _ := res.RowsAffected(); n == 0 {
			send(w, 404, problem("not_found", "That funnel does not exist.", ""))
			return
		}
		f.ID = fid
		send(w, 200, f)
		return
	}
	var n int
	a.DB.QueryRow(`SELECT count(*) FROM web_funnels WHERE project_id = ? AND deleted_at IS NULL`, pid(r)).Scan(&n)
	if n >= 20 {
		send(w, 400, problem("too_many", "A project can have 20 funnels. Remove one first.", ""))
		return
	}
	f.ID = "fun_" + newID()[4:]
	var by any
	if a.Who != nil {
		if u := a.Who(r); u > 0 {
			by = u
		}
	}
	if _, err := a.DB.Exec(`INSERT INTO web_funnels (id, project_id, name, goal_ids, created_by) VALUES (?, ?, ?, ?, ?)`, f.ID, pid(r), f.Name, string(ids), by); err != nil {
		send(w, 500, problem("internal", "The funnel could not be saved.", ""))
		return
	}
	send(w, 201, f)
}

func (a *API) removeFunnel(w http.ResponseWriter, r *http.Request) {
	res, _ := a.DB.Exec(`UPDATE web_funnels SET deleted_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, r.PathValue("fid"), pid(r))
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 404, problem("not_found", "That funnel does not exist.", ""))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}
