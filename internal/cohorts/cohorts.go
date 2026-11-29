// Package cohorts keeps saved sets of people (PRD 10.8): static ones from a list or a CSV, and
// dynamic ones from rules, recalculated on save, on request and every hour.
//
//	GET    /api/projects/{id}/cohorts[?person=…]   the cohorts (or the ones a person is in)
//	POST   /api/projects/{id}/cohorts              {name, kind, def | members}
//	GET    /api/projects/{id}/cohorts/{cid}
//	PATCH  /api/projects/{id}/cohorts/{cid}        {name?, def?}
//	DELETE /api/projects/{id}/cohorts/{cid}
//	POST   /api/projects/{id}/cohorts/{cid}/calculate
//	GET    /api/projects/{id}/cohorts/{cid}/members?offset=&format=csv
//	POST   /api/projects/{id}/cohorts/{cid}/members  {add: [...], remove: [...]}   static only
//
// A calculation runs in the background with a two-minute limit; the cohort says "calculating" while
// it runs, "error" with the reason if it fails, and a restart or an overrun never leaves it stuck.
package cohorts

import (
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/query"
	"github.com/clearlookhq/clearlook/internal/store"
)

const (
	calcLimit  = 2 * time.Minute
	refreshAge = time.Hour
	maxStatic  = 100_000
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type Service struct {
	Meta   *sql.DB
	Events *sql.DB
	Who    func(*http.Request) int64

	mu      sync.Mutex
	running map[int64]bool
}

type Cohort struct {
	ID           int64           `json:"id"`
	Name         string          `json:"name"`
	Kind         string          `json:"kind"`
	Def          json.RawMessage `json:"def"`
	Status       string          `json:"status"`
	Error        string          `json:"error"`
	Members      int64           `json:"members"`
	CalculatedAt *string         `json:"calculated_at"`
	CreatedAt    string          `json:"created_at"`
	CreatedBy    string          `json:"created_by"`
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]string {
	return map[string]string{"code": code, "message": msg}
}

func ids(r *http.Request) (int64, int64) {
	p, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	c, _ := strconv.ParseInt(r.PathValue("cid"), 10, 64)
	return p, c
}

func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/cohorts"
	mux.HandleFunc("GET "+p, guard("viewer", s.list))
	mux.HandleFunc("POST "+p, guard("editor", s.create))
	mux.HandleFunc("GET "+p+"/{cid}", guard("viewer", s.one))
	mux.HandleFunc("PATCH "+p+"/{cid}", guard("editor", s.edit))
	mux.HandleFunc("DELETE "+p+"/{cid}", guard("editor", s.remove))
	mux.HandleFunc("POST "+p+"/{cid}/calculate", guard("editor", s.calculateNow))
	mux.HandleFunc("GET "+p+"/{cid}/members", guard("viewer", s.members))
	mux.HandleFunc("POST "+p+"/{cid}/members", guard("editor", s.changeMembers))
}

const cols = `c.id, c.name, c.kind, c.def, c.status, c.error, c.members, c.calculated_at, c.created_at, coalesce(u.name, u.email, '')`

func scan(r interface{ Scan(...any) error }) (Cohort, error) {
	var c Cohort
	var def string
	var calc sql.NullString
	err := r.Scan(&c.ID, &c.Name, &c.Kind, &def, &c.Status, &c.Error, &c.Members, &calc, &c.CreatedAt, &c.CreatedBy)
	c.Def = json.RawMessage(def)
	if calc.Valid {
		c.CalculatedAt = &calc.String
	}
	return c, err
}

func (s *Service) get(ctx context.Context, pid, cid int64) (Cohort, error) {
	return scan(s.Meta.QueryRowContext(ctx, `SELECT `+cols+` FROM cohorts c LEFT JOIN users u ON u.id = c.created_by WHERE c.id = ? AND c.project_id = ? AND c.deleted_at IS NULL`, cid, pid))
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	pid, _ := ids(r)
	q := `SELECT ` + cols + ` FROM cohorts c LEFT JOIN users u ON u.id = c.created_by WHERE c.project_id = ? AND c.deleted_at IS NULL`
	args := []any{pid}
	// the cohorts one person is in (their profile)
	if person := r.URL.Query().Get("person"); person != "" {
		in := []int64{}
		rows, err := s.Events.QueryContext(r.Context(), `SELECT DISTINCT cohort_id FROM cohort_members WHERE project_id = ? AND person = ?`, uint64(pid), person)
		if err == nil {
			for rows.Next() {
				var id int64
				rows.Scan(&id)
				in = append(in, id)
			}
			rows.Close()
		}
		if len(in) == 0 {
			send(w, 200, map[string]any{"cohorts": []Cohort{}})
			return
		}
		ph := strings.TrimSuffix(strings.Repeat("?,", len(in)), ",")
		q += ` AND c.id IN (` + ph + `)`
		for _, id := range in {
			args = append(args, id)
		}
	}
	rows, err := s.Meta.QueryContext(r.Context(), q+` ORDER BY c.name COLLATE NOCASE`, args...)
	if err != nil {
		send(w, 500, problem("internal", "Cohorts could not be read."))
		return
	}
	defer rows.Close()
	out := []Cohort{}
	for rows.Next() {
		if c, err := scan(rows); err == nil {
			out = append(out, c)
		}
	}
	send(w, 200, map[string]any{"cohorts": out})
}

func (s *Service) one(w http.ResponseWriter, r *http.Request) {
	pid, cid := ids(r)
	c, err := s.get(r.Context(), pid, cid)
	if err != nil {
		send(w, 404, problem("not_found", "That cohort does not exist."))
		return
	}
	send(w, 200, c)
}

// check: a definition compiles and does not lean on itself
func (s *Service) check(pid, cid int64, raw json.RawMessage) (json.RawMessage, error) {
	def, err := query.ParseCohortDef(raw)
	if err != nil {
		return nil, err
	}
	for _, r := range def.Rules {
		if r.Type == "cohort" && cid != 0 && r.Cohort == cid {
			return nil, errors.New("A cohort cannot include itself.")
		}
	}
	if _, _, err := query.CohortSQL(def, store.Scope{ProjectID: pid, Environment: "production"}, time.Now()); err != nil {
		return nil, err
	}
	b, _ := json.Marshal(def)
	return b, nil
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid, _ := ids(r)
	var b struct {
		Name    string          `json:"name"`
		Kind    string          `json:"kind"`
		Def     json.RawMessage `json:"def"`
		Members []string        `json:"members"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&b); err != nil {
		send(w, 400, problem("invalid_body", "The cohort could not be read."))
		return
	}
	name := strings.TrimSpace(b.Name)
	if name == "" || len([]rune(name)) > 120 {
		send(w, 400, map[string]string{"code": "invalid_name", "message": "Give the cohort a name.", "field": "name"})
		return
	}
	def := json.RawMessage(`{}`)
	switch b.Kind {
	case "dynamic":
		d, err := s.check(pid, 0, b.Def)
		if err != nil {
			send(w, 400, problem("invalid_cohort", err.Error()))
			return
		}
		def = d
	case "static":
		if len(b.Members) > maxStatic {
			send(w, 400, problem("too_many", fmt.Sprintf("A static cohort holds up to %d people.", maxStatic)))
			return
		}
	default:
		send(w, 400, problem("invalid_kind", "A cohort is static or dynamic."))
		return
	}
	var by any
	if u := s.Who(r); u != 0 {
		by = u
	}
	t := now()
	res, err := s.Meta.ExecContext(ctx, `INSERT INTO cohorts (project_id, name, kind, def, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`, pid, name, b.Kind, string(def), by, t, t)
	if err != nil {
		send(w, 500, problem("internal", "The cohort could not be saved."))
		return
	}
	cid, _ := res.LastInsertId()
	if b.Kind == "static" {
		if _, err := s.addStatic(ctx, pid, cid, b.Members); err != nil {
			slog.Error("cohorts: static members", "err", err)
			s.Meta.ExecContext(ctx, `UPDATE cohorts SET status = 'error', error = ? WHERE id = ?`, "The members could not be stored.", cid)
		}
	} else {
		s.start(pid, cid)
	}
	c, _ := s.get(ctx, pid, cid)
	send(w, 201, c)
}

func (s *Service) edit(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid, cid := ids(r)
	c, err := s.get(ctx, pid, cid)
	if err != nil {
		send(w, 404, problem("not_found", "That cohort does not exist."))
		return
	}
	var b struct {
		Name *string         `json:"name"`
		Def  json.RawMessage `json:"def"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&b)
	if b.Name != nil {
		name := strings.TrimSpace(*b.Name)
		if name == "" || len([]rune(name)) > 120 {
			send(w, 400, map[string]string{"code": "invalid_name", "message": "Give the cohort a name.", "field": "name"})
			return
		}
		s.Meta.ExecContext(ctx, `UPDATE cohorts SET name = ?, updated_at = ? WHERE id = ?`, name, now(), cid)
	}
	if len(b.Def) > 0 && c.Kind == "dynamic" {
		d, err := s.check(pid, cid, b.Def)
		if err != nil {
			send(w, 400, problem("invalid_cohort", err.Error()))
			return
		}
		s.Meta.ExecContext(ctx, `UPDATE cohorts SET def = ?, updated_at = ? WHERE id = ?`, string(d), now(), cid)
		s.start(pid, cid)
	}
	c, _ = s.get(ctx, pid, cid)
	send(w, 200, c)
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	pid, cid := ids(r)
	if _, err := s.get(r.Context(), pid, cid); err != nil {
		send(w, 404, problem("not_found", "That cohort does not exist."))
		return
	}
	s.Meta.ExecContext(r.Context(), `UPDATE cohorts SET deleted_at = ? WHERE id = ?`, now(), cid)
	s.Events.ExecContext(r.Context(), `DELETE FROM cohort_members WHERE project_id = ? AND cohort_id = ?`, uint64(pid), cid)
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) calculateNow(w http.ResponseWriter, r *http.Request) {
	pid, cid := ids(r)
	c, err := s.get(r.Context(), pid, cid)
	if err != nil {
		send(w, 404, problem("not_found", "That cohort does not exist."))
		return
	}
	if c.Kind != "dynamic" {
		send(w, 400, problem("static", "A static cohort keeps the people it was given."))
		return
	}
	s.start(pid, cid)
	c, _ = s.get(r.Context(), pid, cid)
	send(w, 202, c)
}

/* ── members ───────────────────────────────────────────── */

// resolve turns what someone pasted (ids or email addresses) into person keys this project knows
func (s *Service) resolve(ctx context.Context, pid int64, in []string) []string {
	seen := map[string]bool{}
	var vals []string
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" && len(v) <= 300 && !seen[v] {
			seen[v] = true
			vals = append(vals, v)
		}
	}
	if len(vals) == 0 {
		return nil
	}
	// emails become the user ids they belong to
	mapped := map[string]string{}
	rows, err := s.Events.QueryContext(ctx, `SELECT DISTINCT user_id, lower(json_extract_string(properties, '$."$set".email')) AS email FROM events
		WHERE project_id = ? AND user_id != '' AND json_extract_string(properties, '$."$set".email') IS NOT NULL
		AND list_contains(?, lower(json_extract_string(properties, '$."$set".email')))`, uint64(pid), lower(vals))
	if err == nil {
		for rows.Next() {
			var u, e string
			rows.Scan(&u, &e)
			mapped[e] = u
		}
		rows.Close()
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		if u, ok := mapped[strings.ToLower(v)]; ok {
			out = append(out, u)
		} else {
			out = append(out, v)
		}
	}
	return out
}

func lower(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = strings.ToLower(x)
	}
	return out
}

func (s *Service) addStatic(ctx context.Context, pid, cid int64, raw []string) (int, error) {
	people := s.resolve(ctx, pid, raw)
	tx, err := s.Events.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO cohort_members (project_id, cohort_id, person)
		SELECT ?, ?, p FROM (SELECT unnest(?::VARCHAR[]) AS p) WHERE p NOT IN (SELECT person FROM cohort_members WHERE project_id = ? AND cohort_id = ?)`,
		uint64(pid), cid, people, uint64(pid), cid); err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return len(people), s.recount(ctx, pid, cid)
}

func (s *Service) recount(ctx context.Context, pid, cid int64) error {
	var n int64
	s.Events.QueryRowContext(ctx, `SELECT count(*) FROM cohort_members WHERE project_id = ? AND cohort_id = ?`, uint64(pid), cid).Scan(&n)
	_, err := s.Meta.ExecContext(ctx, `UPDATE cohorts SET members = ?, status = 'ready', error = '', calculated_at = ?, updated_at = ? WHERE id = ?`, n, now(), now(), cid)
	return err
}

func (s *Service) changeMembers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid, cid := ids(r)
	c, err := s.get(ctx, pid, cid)
	if err != nil {
		send(w, 404, problem("not_found", "That cohort does not exist."))
		return
	}
	if c.Kind != "static" {
		send(w, 400, problem("dynamic", "A dynamic cohort's members come from its rules."))
		return
	}
	var b struct {
		Add    []string `json:"add"`
		Remove []string `json:"remove"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(&b); err != nil {
		send(w, 400, problem("invalid_body", "The change could not be read."))
		return
	}
	if c.Members+int64(len(b.Add)) > maxStatic {
		send(w, 400, problem("too_many", fmt.Sprintf("A static cohort holds up to %d people.", maxStatic)))
		return
	}
	if len(b.Remove) > 0 {
		s.Events.ExecContext(ctx, `DELETE FROM cohort_members WHERE project_id = ? AND cohort_id = ? AND list_contains(?, person)`, uint64(pid), cid, b.Remove)
	}
	if len(b.Add) > 0 {
		if _, err := s.addStatic(ctx, pid, cid, b.Add); err != nil {
			send(w, 500, problem("internal", "The members could not be stored."))
			return
		}
	}
	s.recount(ctx, pid, cid)
	c, _ = s.get(ctx, pid, cid)
	send(w, 200, c)
}

type member struct {
	Person string `json:"person"`
	Name   string `json:"name"`
	Email  string `json:"email"`
}

func (s *Service) members(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid, cid := ids(r)
	if _, err := s.get(ctx, pid, cid); err != nil {
		send(w, 404, problem("not_found", "That cohort does not exist."))
		return
	}
	csvOut := r.URL.Query().Get("format") == "csv"
	limit, offset := 100, 0
	if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v > 0 {
		offset = v
	}
	if csvOut {
		limit, offset = maxStatic, 0
	}
	rows, err := s.Events.QueryContext(ctx, `
		WITH m AS (SELECT person FROM cohort_members WHERE project_id = ? AND cohort_id = ? ORDER BY person LIMIT ? OFFSET ?)
		SELECT m.person,
		  coalesce(any_value(json_extract_string(e.properties, '$."$set".name')), '') AS name,
		  coalesce(any_value(json_extract_string(e.properties, '$."$set".email')), '') AS email
		FROM m LEFT JOIN events e ON e.project_id = ? AND e.user_id = m.person AND json_extract(e.properties, '$."$set"') IS NOT NULL
		GROUP BY m.person ORDER BY m.person`, uint64(pid), cid, limit+1, offset, uint64(pid))
	if err != nil {
		send(w, 500, problem("internal", "Members could not be read."))
		return
	}
	defer rows.Close()
	out := []member{}
	for rows.Next() {
		var m member
		rows.Scan(&m.Person, &m.Name, &m.Email)
		out = append(out, m)
	}
	if csvOut {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="cohort-%d.csv"`, cid))
		cw := csv.NewWriter(w)
		cw.Write([]string{"person", "name", "email"})
		for _, m := range out {
			cw.Write([]string{m.Person, m.Name, m.Email})
		}
		cw.Flush()
		return
	}
	more := len(out) > limit
	if more {
		out = out[:limit]
	}
	send(w, 200, map[string]any{"members": out, "more": more, "offset": offset})
}

/* ── calculation ───────────────────────────────────────── */

// start calculates a dynamic cohort in the background (once at a time per cohort).
func (s *Service) start(pid, cid int64) {
	s.mu.Lock()
	if s.running == nil {
		s.running = map[int64]bool{}
	}
	if s.running[cid] {
		s.mu.Unlock()
		return
	}
	s.running[cid] = true
	s.mu.Unlock()
	s.Meta.Exec(`UPDATE cohorts SET status = 'calculating', error = '', started_at = ? WHERE id = ?`, now(), cid)
	go func() {
		defer func() {
			s.mu.Lock()
			delete(s.running, cid)
			s.mu.Unlock()
		}()
		ctx, cancel := context.WithTimeout(context.Background(), calcLimit)
		defer cancel()
		if err := s.calculate(ctx, pid, cid); err != nil {
			msg := err.Error()
			if errors.Is(err, context.DeadlineExceeded) || strings.Contains(msg, "deadline") || strings.Contains(msg, "interrupted") {
				msg = "This took longer than two minutes. Try narrower rules, or retry."
			}
			var qe *query.Error
			if errors.As(err, &qe) {
				msg = qe.Message
			}
			slog.Warn("cohorts: calculation failed", "cohort", cid, "err", err)
			s.Meta.Exec(`UPDATE cohorts SET status = 'error', error = ? WHERE id = ?`, msg, cid)
		}
	}()
}

func (s *Service) calculate(ctx context.Context, pid, cid int64) error {
	var raw string
	if err := s.Meta.QueryRowContext(ctx, `SELECT def FROM cohorts WHERE id = ? AND kind = 'dynamic' AND deleted_at IS NULL`, cid).Scan(&raw); err != nil {
		return err
	}
	def, err := query.ParseCohortDef(json.RawMessage(raw))
	if err != nil {
		return err
	}
	sqlText, args, err := query.CohortSQL(def, store.Scope{ProjectID: pid, Environment: "production"}, time.Now())
	if err != nil {
		return err
	}
	// $n placeholders: shift by the two the insert adds in front
	shifted := shift(sqlText, 2)
	conn, err := s.Events.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `DELETE FROM cohort_members WHERE project_id = ? AND cohort_id = ?`, uint64(pid), cid); err != nil {
		return err
	}
	all := append([]any{uint64(pid), cid}, args...)
	if _, err := tx.ExecContext(ctx, `INSERT INTO cohort_members (project_id, cohort_id, person) SELECT $1, $2, person FROM (`+shifted+`)`, all...); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.recount(ctx, pid, cid)
}

// shift renumbers $1, $2 … to $3, $4 … so arguments can go in front
func shift(sqlText string, by int) string {
	var b strings.Builder
	for i := 0; i < len(sqlText); i++ {
		if sqlText[i] == '$' && i+1 < len(sqlText) && sqlText[i+1] >= '0' && sqlText[i+1] <= '9' {
			j := i + 1
			for j < len(sqlText) && sqlText[j] >= '0' && sqlText[j] <= '9' {
				j++
			}
			n, _ := strconv.Atoi(sqlText[i+1 : j])
			fmt.Fprintf(&b, "$%d", n+by)
			i = j - 1
			continue
		}
		b.WriteByte(sqlText[i])
	}
	return b.String()
}

// Run: at start, a cohort left calculating by a restart says so; then every few minutes, dynamic
// cohorts older than an hour recalculate, and one overrunning its limit is marked failed.
func (s *Service) Run(ctx context.Context) {
	s.Meta.ExecContext(ctx, `UPDATE cohorts SET status = 'error', error = 'The server restarted while this was calculating. Retry.' WHERE status = 'calculating'`)
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		cut := time.Now().UTC().Add(-calcLimit - 30*time.Second).Format(time.RFC3339Nano)
		s.Meta.ExecContext(ctx, `UPDATE cohorts SET status = 'error', error = 'This took longer than two minutes. Retry.' WHERE status = 'calculating' AND started_at < ?`, cut)
		old := time.Now().UTC().Add(-refreshAge).Format(time.RFC3339Nano)
		rows, err := s.Meta.QueryContext(ctx, `SELECT id, project_id FROM cohorts WHERE kind = 'dynamic' AND deleted_at IS NULL AND status = 'ready' AND (calculated_at IS NULL OR calculated_at < ?)`, old)
		if err != nil {
			continue
		}
		type pair struct{ cid, pid int64 }
		var todo []pair
		for rows.Next() {
			var x pair
			rows.Scan(&x.cid, &x.pid)
			todo = append(todo, x)
		}
		rows.Close()
		for _, x := range todo {
			s.start(x.pid, x.cid)
		}
	}
}
