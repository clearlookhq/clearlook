package webgoals

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// PathRule: a path matching Pattern (the whole path) is shown as Alias (PRD 9.10, WA-19).
type PathRule struct {
	Pattern string `json:"pattern"`
	Alias   string `json:"alias"`
}

// PathRules returns a project's rules in order (the first that matches wins).
func PathRules(db *sql.DB, projectID int64) []PathRule {
	rows, err := db.Query(`SELECT pattern, alias FROM web_path_rules WHERE project_id = ? ORDER BY position`, projectID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []PathRule
	for rows.Next() {
		var r PathRule
		if rows.Scan(&r.Pattern, &r.Alias) == nil {
			out = append(out, r)
		}
	}
	return out
}

func (a *API) mountPaths(mux *http.ServeMux, guard Guard) {
	mux.HandleFunc("GET /api/projects/{id}/path-rules", guard("viewer", a.listPaths))
	mux.HandleFunc("PUT /api/projects/{id}/path-rules", guard("editor", a.savePaths))
}

func (a *API) listPaths(w http.ResponseWriter, r *http.Request) {
	rules := PathRules(a.DB, pid(r))
	if rules == nil {
		rules = []PathRule{}
	}
	send(w, 200, map[string]any{"rules": rules})
}

// savePaths replaces the list; every pattern must compile (RE2, the same family DuckDB uses).
func (a *API) savePaths(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Rules []PathRule `json:"rules"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&b) != nil {
		send(w, 400, problem("invalid_body", "The rules could not be read.", ""))
		return
	}
	if len(b.Rules) > 50 {
		send(w, 400, problem("too_many", "A project can have 50 rules.", ""))
		return
	}
	for i := range b.Rules {
		x := &b.Rules[i]
		x.Pattern, x.Alias = strings.TrimSpace(x.Pattern), strings.TrimSpace(x.Alias)
		if x.Pattern == "" || len(x.Pattern) > 200 {
			send(w, 400, problem("invalid_rule", "Each rule needs a pattern, up to 200 characters.", "rules"))
			return
		}
		if _, err := regexp.Compile("^(?:" + x.Pattern + ")$"); err != nil {
			send(w, 400, problem("invalid_rule", "Rule "+strconv.Itoa(i+1)+" is not a valid pattern: "+err.Error(), "rules"))
			return
		}
		if !strings.HasPrefix(x.Alias, "/") || len(x.Alias) > 200 {
			send(w, 400, problem("invalid_rule", "Rule "+strconv.Itoa(i+1)+" needs a name that starts with /, like /orders/:id.", "rules"))
			return
		}
	}
	tx, err := a.DB.Begin()
	if err != nil {
		send(w, 500, problem("internal", "The rules could not be saved.", ""))
		return
	}
	defer tx.Rollback()
	tx.Exec(`DELETE FROM web_path_rules WHERE project_id = ?`, pid(r))
	for i, x := range b.Rules {
		if _, err := tx.Exec(`INSERT INTO web_path_rules (project_id, position, pattern, alias) VALUES (?, ?, ?, ?)`, pid(r), i, x.Pattern, x.Alias); err != nil {
			send(w, 500, problem("internal", "The rules could not be saved.", ""))
			return
		}
	}
	tx.Commit()
	if b.Rules == nil {
		b.Rules = []PathRule{}
	}
	send(w, 200, map[string]any{"rules": b.Rules})
}
