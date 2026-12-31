// Package webgoals: goals on the web analytics page (PRD 9.11, WA-21): a page someone reaches or an
// event they send, made without code and applied to all past data. Conversions are counted by the
// query engine (kind web_goals); this package keeps the definitions.
package webgoals

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	DB  *sql.DB
	Who func(*http.Request) int64
}

type Goal struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Kind        string `json:"kind"` // path | event (a payment goal is saved as the $payment event)
	Match       string `json:"match"`
	PropKey     string `json:"prop_key,omitempty"`
	PropValue   string `json:"prop_value,omitempty"`
	RevenueProp string `json:"revenue_prop,omitempty"`
	Currency    string `json:"currency,omitempty"`
	CreatedAt   string `json:"created_at"`
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg, field string) map[string]any {
	m := map[string]any{"code": code, "message": msg}
	if field != "" {
		m["field"] = field
	}
	return m
}

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/goals"
	mux.HandleFunc("GET "+p, guard("viewer", a.list))
	mux.HandleFunc("POST "+p, guard("editor", a.create))
	mux.HandleFunc("PATCH "+p+"/{gid}", guard("editor", a.edit))
	mux.HandleFunc("DELETE "+p+"/{gid}", guard("editor", a.remove))
	a.mountFunnels(mux, guard)
	a.mountPaths(mux, guard)
}

var (
	eventRe = regexp.MustCompile(`^[^\x00-\x1f]{1,200}$`)
	propRe  = regexp.MustCompile(`^[A-Za-z0-9_$.\-]{1,64}$`)
	curRe   = regexp.MustCompile(`^[A-Z]{3}$`)
)

// Check cleans a definition and says what is wrong, with the field (also used by the query engine).
func Check(g *Goal) (field, msg string) {
	g.Name = strings.TrimSpace(g.Name)
	g.Match = strings.TrimSpace(g.Match)
	g.PropKey, g.PropValue = strings.TrimSpace(g.PropKey), strings.TrimSpace(g.PropValue)
	g.RevenueProp, g.Currency = strings.TrimSpace(g.RevenueProp), strings.ToUpper(strings.TrimSpace(g.Currency))
	switch g.Kind {
	case "path":
		if g.Match == "*" { // any page; our own project's first goals were saved this way
			g.Match = "/*"
		}
		if !strings.HasPrefix(g.Match, "/") || len(g.Match) > 500 {
			return "match", "Type a page path that starts with /, like /thank-you or /blog/*."
		}
		g.PropKey, g.PropValue, g.RevenueProp = "", "", ""
	case "event":
		if !eventRe.MatchString(g.Match) {
			return "match", "Type the event name your site sends, like signup."
		}
		if g.PropKey != "" && !propRe.MatchString(g.PropKey) {
			return "prop_key", "A property name uses letters, numbers, _ . - and $."
		}
		if g.PropKey == "" {
			g.PropValue = ""
		}
		if g.RevenueProp != "" && !propRe.MatchString(g.RevenueProp) {
			return "revenue_prop", "A property name uses letters, numbers, _ . - and $."
		}
	case "payment":
		// a confirmed payment from the visitor ($payment, written by the revenue code), worth its amount
		// stored as that event (the table allows page or event), so it reads back as one
		g.Kind, g.Match, g.PropKey, g.PropValue, g.RevenueProp, g.Currency = "event", "$payment", "", "", "$amount", ""
	default:
		return "kind", "Pick a page, an event or a payment."
	}
	if g.Currency != "" && !curRe.MatchString(g.Currency) {
		return "currency", "Use a three-letter currency code, like USD or EUR."
	}
	if g.Name == "" {
		g.Name = g.Match
	}
	if len(g.Name) > 120 {
		g.Name = g.Name[:120]
	}
	return "", ""
}

func newID() string {
	b := make([]byte, 10)
	rand.Read(b)
	return "gol_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

const cols = `id, name, kind, match, coalesce(prop_key,''), coalesce(prop_value,''), coalesce(revenue_prop,''), coalesce(currency,''), created_at`

func scan(s interface{ Scan(...any) error }) (Goal, error) {
	var g Goal
	err := s.Scan(&g.ID, &g.Name, &g.Kind, &g.Match, &g.PropKey, &g.PropValue, &g.RevenueProp, &g.Currency, &g.CreatedAt)
	return g, err
}

// List returns a project's goals, oldest first (the order the card shows them).
func List(db *sql.DB, projectID int64) ([]Goal, error) {
	rows, err := db.Query(`SELECT `+cols+` FROM web_goals WHERE project_id = ? AND deleted_at IS NULL ORDER BY created_at, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Goal{}
	for rows.Next() {
		g, err := scan(rows)
		if err == nil {
			out = append(out, g)
		}
	}
	return out, rows.Err()
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	gs, err := List(a.DB, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Goals could not be read.", ""))
		return
	}
	send(w, 200, map[string]any{"goals": gs})
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var g Goal
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&g) != nil {
		send(w, 400, problem("invalid_body", "The goal could not be read.", ""))
		return
	}
	if f, m := Check(&g); f != "" {
		send(w, 400, problem("invalid_goal", m, f))
		return
	}
	var n int
	a.DB.QueryRow(`SELECT count(*) FROM web_goals WHERE project_id = ? AND deleted_at IS NULL`, pid(r)).Scan(&n)
	if n >= 50 {
		send(w, 400, problem("too_many", "A project can have 50 goals. Remove one first.", ""))
		return
	}
	g.ID = newID()
	var by any
	if a.Who != nil {
		if u := a.Who(r); u > 0 {
			by = u
		}
	}
	if _, err := a.DB.Exec(`INSERT INTO web_goals (id, project_id, name, kind, match, prop_key, prop_value, revenue_prop, currency, created_by) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		g.ID, pid(r), g.Name, g.Kind, g.Match, nullable(g.PropKey), nullable(g.PropValue), nullable(g.RevenueProp), nullable(g.Currency), by); err != nil {
		send(w, 500, problem("internal", "The goal could not be saved.", ""))
		return
	}
	out, _ := scan(a.DB.QueryRow(`SELECT `+cols+` FROM web_goals WHERE id = ?`, g.ID))
	send(w, 201, out)
}

func (a *API) edit(w http.ResponseWriter, r *http.Request) {
	g, err := scan(a.DB.QueryRow(`SELECT `+cols+` FROM web_goals WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, r.PathValue("gid"), pid(r)))
	if err != nil {
		send(w, 404, problem("not_found", "That goal does not exist.", ""))
		return
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&g) != nil {
		send(w, 400, problem("invalid_body", "The goal could not be read.", ""))
		return
	}
	g.ID = r.PathValue("gid")
	if f, m := Check(&g); f != "" {
		send(w, 400, problem("invalid_goal", m, f))
		return
	}
	a.DB.Exec(`UPDATE web_goals SET name = ?, kind = ?, match = ?, prop_key = ?, prop_value = ?, revenue_prop = ?, currency = ? WHERE id = ?`,
		g.Name, g.Kind, g.Match, nullable(g.PropKey), nullable(g.PropValue), nullable(g.RevenueProp), nullable(g.Currency), g.ID)
	out, _ := scan(a.DB.QueryRow(`SELECT `+cols+` FROM web_goals WHERE id = ?`, g.ID))
	send(w, 200, out)
}

func (a *API) remove(w http.ResponseWriter, r *http.Request) {
	res, _ := a.DB.Exec(`UPDATE web_goals SET deleted_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, r.PathValue("gid"), pid(r))
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 404, problem("not_found", "That goal does not exist.", ""))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}
