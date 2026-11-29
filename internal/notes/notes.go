// Package notes: notes on a project's charts ("Launched pricing page"), made in the app or by an
// AI app through the annotate tool (AI agents PRD 4.2). A note marks a moment; it never changes data.
package notes

import (
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	DB  *sql.DB
	Who func(*http.Request) int64
}

type Note struct {
	ID     string `json:"id"`
	At     string `json:"at"`
	Text   string `json:"text"`
	Source string `json:"source"`
	By     string `json:"by,omitempty"`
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
	p := "/api/projects/{id}/notes"
	mux.HandleFunc("GET "+p, guard("viewer", a.list))
	mux.HandleFunc("POST "+p, guard("editor", a.create))
	mux.HandleFunc("DELETE "+p+"/{nid}", guard("editor", a.remove))
	mux.HandleFunc("GET /api/projects/{id}/annotations", guard("viewer", a.annotations))
}

// List gives a project's notes between from and to (RFC 3339), oldest first.
func List(db *sql.DB, project int64, from, to string) ([]Note, error) {
	rows, err := db.Query(`SELECT n.id, n.at, n.text, n.source, coalesce(u.name, u.email, '') FROM chart_notes n LEFT JOIN users u ON u.id = n.created_by
		WHERE n.project_id = ? AND n.deleted_at IS NULL AND n.at >= ? AND n.at <= ? ORDER BY n.at LIMIT 200`, project, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Note{}
	for rows.Next() {
		var n Note
		rows.Scan(&n.ID, &n.At, &n.Text, &n.Source, &n.By)
		out = append(out, n)
	}
	return out, rows.Err()
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to")
	if from == "" {
		from = "0000"
	}
	if to == "" {
		to = "9999"
	}
	ns, err := List(a.DB, pid(r), from, to)
	if err != nil {
		send(w, 500, problem("internal", "Notes could not be read."))
		return
	}
	send(w, 200, map[string]any{"notes": ns})
}

func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		At   string `json:"at"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "The note could not be read."))
		return
	}
	text := strings.Join(strings.Fields(in.Text), " ")
	if text == "" || utf8.RuneCountInString(text) > 140 {
		send(w, 400, problem("invalid_text", "A note is 1 to 140 characters."))
		return
	}
	at := time.Now().UTC()
	if in.At != "" {
		t, err := time.Parse(time.RFC3339, in.At)
		if err != nil {
			if d, err2 := time.Parse("2006-01-02", in.At); err2 == nil {
				t = d
			} else {
				send(w, 400, problem("invalid_at", "at is a date (2026-11-25) or a time (2026-11-25T14:00:00Z)."))
				return
			}
		}
		if t.After(time.Now().Add(24*time.Hour)) || t.Before(time.Now().AddDate(-10, 0, 0)) {
			send(w, 400, problem("invalid_at", "A note marks a moment in the last 10 years, up to tomorrow."))
			return
		}
		at = t.UTC()
	}
	source := "app"
	if r.Header.Get("X-Platform-Via") == "mcp" {
		source = "ai"
	}
	b := make([]byte, 10)
	rand.Read(b)
	id := "n_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO chart_notes (id, project_id, at, text, source, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, pid(r), at.Format(time.RFC3339), text, source, a.Who(r), time.Now().UTC().Format(time.RFC3339)); err != nil {
		send(w, 500, problem("internal", "The note could not be saved."))
		return
	}
	send(w, 201, Note{ID: id, At: at.Format(time.RFC3339), Text: text, Source: source})
}

func (a *API) remove(w http.ResponseWriter, r *http.Request) {
	res, err := a.DB.ExecContext(r.Context(), `UPDATE chart_notes SET deleted_at = ? WHERE id = ? AND project_id = ? AND deleted_at IS NULL`,
		time.Now().UTC().Format(time.RFC3339), r.PathValue("nid"), pid(r))
	if err != nil {
		send(w, 500, problem("internal", "The note could not be removed."))
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 404, problem("not_found", "Not found."))
		return
	}
	send(w, 200, map[string]any{"ok": true})
}
