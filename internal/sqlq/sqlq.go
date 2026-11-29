// Package sqlq is the SQL editor's server (PRD 10, "SQL editor over documented read-only views").
//
//	what you can read   five views of this project's production data, made fresh for each run on a
//	                    connection of its own: events, persons, sessions, errors, cohort_members
//	what is refused     before anything runs, DuckDB parses the text and every table and function in
//	                    it is checked: one SELECT only; tables only from the views (or your own WITH
//	                    names, which may not shadow a real table); no schema or catalog names, no
//	                    table functions, no file reads ('x.csv', read_csv), no system functions
//	limits              30 seconds, 10,000 rows, 60 runs a minute per person
//	errors              say the line and column, whether DuckDB refused the text or the check did
//
//	POST /api/projects/{id}/sql            {sql} → {columns, rows, truncated, ms}; ?format=csv
//	GET  /api/projects/{id}/sql/schema     the views and their columns, described
//	GET|POST /api/projects/{id}/sql/saved  saved queries; PATCH|DELETE …/saved/{qid}
package sqlq

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	maxRows   = 10_000
	runLimit  = 30 * time.Second
	perMinute = 60
	maxText   = 100_000
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type Service struct {
	Meta   *sql.DB
	Events *sql.DB
	Who    func(*http.Request) int64

	mu     sync.Mutex
	recent map[int64][]time.Time
	tables map[string]bool // real tables, which a WITH name may not shadow
}

/* ── the views ─────────────────────────────────────────── */

type Column struct {
	Name string `json:"name"`
	Type string `json:"type"`
	Says string `json:"says"`
}

type View struct {
	Name    string   `json:"name"`
	Says    string   `json:"says"`
	Columns []Column `json:"columns"`
	body    string
}

// the person key: the merged user id, or the device of someone never identified
const personExpr = `CASE WHEN e.user_id != '' THEN coalesce(a.to_user_id, e.user_id) ELSE coalesce(o.user_id, e.device_id) END`

func views(pid int64, cat ...string) []View {
	db := "main"
	if len(cat) > 0 && cat[0] != "" {
		db = `"` + strings.ReplaceAll(cat[0], `"`, `""`) + `".main`
	}
	scope := fmt.Sprintf("project_id = %d AND environment = 'production'", pid)
	ev := fmt.Sprintf(`SELECT e.id, e.timestamp, e.event, %s AS person, e.device_id, e.user_id, e.session_id, e.pathname, e.host,
			e.referrer_domain, e.channel, e.utm_source, e.utm_medium, e.utm_campaign, e.country_code, e.region_code, e.city,
			e.device_type, e.browser, e.os, e.is_bot, CAST(e.properties AS JSON) AS properties
		FROM %[5]s.events e
		LEFT JOIN (SELECT device_id, user_id FROM %[5]s.device_owner WHERE %[2]s) o ON o.device_id = e.device_id
		LEFT JOIN (SELECT from_user_id, to_user_id FROM %[5]s.user_aliases WHERE %[3]s) a ON a.from_user_id = e.user_id
		WHERE e.project_id = %[4]d AND e.environment = 'production'`, personExpr, scope, scope, pid, db)
	return []View{
		{Name: "events", Says: "Every event, newest data included. One row per event.", body: ev, Columns: []Column{
			{"id", "UUID", "The event's id"}, {"timestamp", "TIMESTAMP", "When it happened, in UTC"}, {"event", "VARCHAR", "Its name, like $pageview or signed_up"},
			{"person", "VARCHAR", "Who did it: their user id, or their device if never identified"}, {"device_id", "VARCHAR", "The browser or app install"},
			{"user_id", "VARCHAR", "Set once they signed in"}, {"session_id", "VARCHAR", "The visit"}, {"pathname", "VARCHAR", "The page path"}, {"host", "VARCHAR", "The site's host"},
			{"referrer_domain", "VARCHAR", "Where they came from"}, {"channel", "VARCHAR", "Direct, Organic Search, Referral…"}, {"utm_source", "VARCHAR", ""}, {"utm_medium", "VARCHAR", ""},
			{"utm_campaign", "VARCHAR", ""}, {"country_code", "VARCHAR", "Two letters"}, {"region_code", "VARCHAR", ""}, {"city", "VARCHAR", ""}, {"device_type", "VARCHAR", "Desktop, Mobile or Tablet"},
			{"browser", "VARCHAR", ""}, {"os", "VARCHAR", ""}, {"is_bot", "BOOLEAN", "Bots are left out of every chart; filter them here too"},
			{"properties", "JSON", "Everything else sent with it: properties->>'plan'"},
		}},
		{Name: "persons", Says: "One row per person seen in events.", body: `SELECT person, min(timestamp) AS first_seen, max(timestamp) AS last_seen, count(*) AS events,
			bool_or(user_id != '') AS identified, any_value(country_code ORDER BY timestamp DESC) AS country_code FROM events WHERE NOT is_bot GROUP BY person`,
			Columns: []Column{{"person", "VARCHAR", "The same key as events.person"}, {"first_seen", "TIMESTAMP", ""}, {"last_seen", "TIMESTAMP", ""}, {"events", "BIGINT", ""},
				{"identified", "BOOLEAN", "They signed in at some point"}, {"country_code", "VARCHAR", "The latest country"}}},
		{Name: "sessions", Says: "One row per visit.", body: `SELECT session_id, any_value(person) AS person, min(timestamp) AS started_at, max(timestamp) AS ended_at,
			count(*) FILTER (WHERE event = '$pageview') AS pageviews, arg_min(pathname, timestamp) FILTER (WHERE event = '$pageview') AS entry_page,
			arg_max(pathname, timestamp) FILTER (WHERE event = '$pageview') AS exit_page, any_value(channel) AS channel, any_value(country_code) AS country_code, any_value(device_type) AS device_type
			FROM events WHERE NOT is_bot AND session_id != '' GROUP BY session_id`,
			Columns: []Column{{"session_id", "VARCHAR", ""}, {"person", "VARCHAR", ""}, {"started_at", "TIMESTAMP", ""}, {"ended_at", "TIMESTAMP", ""}, {"pageviews", "BIGINT", ""},
				{"entry_page", "VARCHAR", ""}, {"exit_page", "VARCHAR", ""}, {"channel", "VARCHAR", ""}, {"country_code", "VARCHAR", ""}, {"device_type", "VARCHAR", ""}}},
		{Name: "errors", Says: "Every error event, one row per burst (see occurrences).", body: fmt.Sprintf(`SELECT id, timestamp, issue_id, exception_type, message, level, handled, release,
			session_id, user_id, occurrences FROM %s.error_events WHERE %s`, db, scope),
			Columns: []Column{{"id", "UUID", ""}, {"timestamp", "TIMESTAMP", ""}, {"issue_id", "VARCHAR", "Groups the same error"}, {"exception_type", "VARCHAR", ""}, {"message", "VARCHAR", ""},
				{"level", "VARCHAR", ""}, {"handled", "BOOLEAN", ""}, {"release", "VARCHAR", ""}, {"session_id", "VARCHAR", "Joins sessions"}, {"user_id", "VARCHAR", ""}, {"occurrences", "UINTEGER", "Identical errors in one burst"}}},
		{Name: "cohort_members", Says: "Who is in each cohort.", body: fmt.Sprintf(`SELECT cohort_id, person FROM %s.cohort_members WHERE project_id = %d`, db, pid),
			Columns: []Column{{"cohort_id", "BIGINT", "The number in the cohort's address"}, {"person", "VARCHAR", "Joins events.person and persons.person"}}},
	}
}

/* ── the check ─────────────────────────────────────────── */

// QueryError is a problem with the text, with where it is (1-based; 0 when unknown).
type QueryError struct {
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
	Line    int    `json:"line"`
	Column  int    `json:"column"`
}

func (e *QueryError) Error() string { return e.Message }

func at(text string, offset int, msg string) *QueryError {
	if offset < 0 || offset > len(text) {
		return &QueryError{Message: msg}
	}
	line := 1 + strings.Count(text[:offset], "\n")
	col := offset - strings.LastIndex(text[:offset], "\n")
	return &QueryError{Message: msg, Line: line, Column: col}
}

var denied = regexp.MustCompile(`^(read_|scan_|glob|parquet_|sqlite_|postgres_|mysql_|duckdb_|pragma_|iceberg_|delta_|query$|query_table|getenv|current_setting|getvariable|load_|install_|which_secret|json_execute_serialized_sql|json_deserialize_sql|json_serialize_sql|export_|from_substrait|get_substrait|sql_auto_complete|enable_|disable_|checkpoint|force_checkpoint|.*_scan$)`)

// Check parses the text with DuckDB and walks every node.
func (s *Service) Check(ctx context.Context, text string) error {
	if strings.TrimSpace(text) == "" {
		return &QueryError{Message: "Write a query first."}
	}
	if len(text) > maxText {
		return &QueryError{Message: "That query is too long."}
	}
	var raw string
	if err := s.Events.QueryRowContext(ctx, `SELECT CAST(json_serialize_sql(?) AS VARCHAR)`, text).Scan(&raw); err != nil {
		return &QueryError{Message: "The query could not be read."}
	}
	var parsed struct {
		Error      bool              `json:"error"`
		Type       string            `json:"error_type"`
		Message    string            `json:"error_message"`
		Position   string            `json:"position"`
		Statements []json.RawMessage `json:"statements"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return &QueryError{Message: "The query could not be read."}
	}
	if parsed.Error {
		if parsed.Type == "not implemented" {
			return &QueryError{Message: "Only SELECT queries can run here. Nothing can be changed."}
		}
		pos, _ := strconv.Atoi(parsed.Position)
		return at(text, pos, strings.TrimPrefix(parsed.Message, "Parser Error: "))
	}
	if len(parsed.Statements) != 1 {
		return &QueryError{Message: "Run one query at a time."}
	}
	var tree any
	json.Unmarshal(parsed.Statements[0], &tree)
	allowed := map[string]bool{}
	for _, v := range views(0) {
		allowed[v.Name] = true
	}
	ctes := map[string]bool{}
	var problem *QueryError
	// the WITH names first, so a reference before its definition in the text still checks
	walk(tree, func(m map[string]any) {
		if cm, ok := m["cte_map"].(map[string]any); ok {
			if list, ok := cm["map"].([]any); ok {
				for _, x := range list {
					if kv, ok := x.(map[string]any); ok {
						name := strings.ToLower(fmt.Sprint(kv["key"]))
						if s.realTable(ctx, name) && !allowed[name] {
							problem = &QueryError{Message: fmt.Sprintf("Pick another name for %q; it is the name of a table you cannot read.", name)}
						}
						ctes[name] = true
					}
				}
			}
		}
	})
	if problem != nil {
		return problem
	}
	walk(tree, func(m map[string]any) {
		if problem != nil {
			return
		}
		loc := -1
		if f, ok := m["query_location"].(float64); ok && f < 1e15 {
			loc = int(f)
		}
		switch m["type"] {
		case "BASE_TABLE":
			name := strings.ToLower(fmt.Sprint(m["table_name"]))
			if fmt.Sprint(m["schema_name"]) != "" || fmt.Sprint(m["catalog_name"]) != "" {
				problem = at(text, loc, fmt.Sprintf("Write %s without a schema; only the views listed are readable.", name))
			} else if !allowed[name] && !ctes[name] {
				problem = at(text, loc, fmt.Sprintf("There is no view called %q. You can read events, persons, sessions, errors and cohort_members.", m["table_name"]))
			}
		case "TABLE_FUNCTION":
			problem = at(text, loc, "Table functions are not allowed here. Read from the views.")
		}
		if m["class"] == "FUNCTION" {
			name := strings.ToLower(fmt.Sprint(m["function_name"]))
			if fmt.Sprint(m["schema"]) != "" || fmt.Sprint(m["catalog"]) != "" || denied.MatchString(name) {
				problem = at(text, loc, fmt.Sprintf("The function %s is not allowed here.", name))
			}
		}
	})
	if problem != nil {
		return problem
	}
	return nil
}

func walk(v any, f func(map[string]any)) {
	switch x := v.(type) {
	case map[string]any:
		f(x)
		for _, c := range x {
			walk(c, f)
		}
	case []any:
		for _, c := range x {
			walk(c, f)
		}
	}
}

func (s *Service) realTable(ctx context.Context, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tables == nil {
		s.tables = map[string]bool{}
		rows, err := s.Events.QueryContext(ctx, `SELECT lower(table_name) FROM duckdb_tables() UNION SELECT lower(view_name) FROM duckdb_views() WHERE NOT internal`)
		if err == nil {
			for rows.Next() {
				var t string
				rows.Scan(&t)
				s.tables[t] = true
			}
			rows.Close()
		}
	}
	return s.tables[name]
}

/* ── running ───────────────────────────────────────────── */

type Result struct {
	Columns   []Column `json:"columns"`
	Rows      [][]any  `json:"rows"`
	Truncated bool     `json:"truncated"`
	MS        int64    `json:"ms"`
}

var lineRe = regexp.MustCompile(`LINE (\d+):`)

// Run checks and runs one query for a project, with the editor's limits.
func (s *Service) Run(ctx context.Context, pid int64, text string) (*Result, error) {
	return s.RunLimited(ctx, pid, text, maxRows, runLimit)
}

// RunLimited is Run with tighter limits, for AI apps (PRD 41.8.2: 200 rows, 10 seconds).
func (s *Service) RunLimited(ctx context.Context, pid int64, text string, rowCap int, limit time.Duration) (*Result, error) {
	if err := s.Check(ctx, text); err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	conn, err := s.Events.Conn(ctx)
	if err != nil {
		return nil, err
	}
	// the views exist only on this connection, and the connection is thrown away afterwards (never
	// returned to the pool), so no other query can ever meet them
	defer func() {
		conn.Raw(func(any) error { return driver.ErrBadConn })
		conn.Close()
	}()
	var cat string
	conn.QueryRowContext(ctx, `SELECT current_database()`).Scan(&cat)
	for _, v := range views(pid, cat) {
		if _, err := conn.ExecContext(ctx, `CREATE OR REPLACE TEMP VIEW `+v.Name+` AS `+v.body); err != nil {
			return nil, fmt.Errorf("view %s: %w", v.Name, err)
		}
	}
	start := time.Now()
	rows, err := conn.QueryContext(ctx, text)
	if err != nil {
		return nil, friendly(text, err, ctx)
	}
	defer rows.Close()
	types, _ := rows.ColumnTypes()
	res := &Result{Rows: [][]any{}}
	for _, t := range types {
		res.Columns = append(res.Columns, Column{Name: t.Name(), Type: t.DatabaseTypeName()})
	}
	for rows.Next() {
		if len(res.Rows) >= rowCap {
			res.Truncated = true
			break
		}
		vals := make([]any, len(types))
		ptrs := make([]any, len(types))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, friendly(text, err, ctx)
		}
		for i, v := range vals {
			vals[i] = plain(v)
		}
		res.Rows = append(res.Rows, vals)
	}
	if err := rows.Err(); err != nil {
		return nil, friendly(text, err, ctx)
	}
	res.MS = time.Since(start).Milliseconds()
	return res, nil
}

func friendly(text string, err error, ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || strings.Contains(err.Error(), "Interrupted") {
		return &QueryError{Message: "This query ran out of time. Narrow the date range or add a LIMIT.", Code: "timeout"}
	}
	msg := err.Error()
	qe := &QueryError{}
	if m := lineRe.FindStringSubmatch(msg); m != nil {
		qe.Line, _ = strconv.Atoi(m[1])
		// the caret line under the quoted line gives the column
		lines := strings.Split(msg, "\n")
		for i, l := range lines {
			if strings.HasPrefix(l, "LINE ") && i+1 < len(lines) {
				if c := strings.Index(lines[i+1], "^"); c >= 0 {
					prefix := len(l) - len(strings.TrimLeft(l[strings.Index(l, ":")+1:], " ")) + 0
					qe.Column = c - prefix + 1
					if qe.Column < 1 {
						qe.Column = 1
					}
				}
			}
		}
		msg = strings.TrimSpace(msg[:strings.Index(msg, "LINE ")])
	}
	for _, p := range []string{"Binder Error: ", "Catalog Error: ", "Parser Error: ", "Conversion Error: ", "Invalid Input Error: "} {
		msg = strings.TrimPrefix(msg, p)
	}
	qe.Message = strings.TrimSpace(msg)
	_ = text
	return qe
}

// plain turns a DuckDB value into something JSON and CSV show as people expect
func plain(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case time.Time:
		return x.UTC().Format("2006-01-02 15:04:05")
	case []byte:
		return string(x)
	case *big.Int:
		return x.String()
	case float64, float32, int64, int32, int16, int8, uint64, uint32, uint16, uint8, int, bool, string:
		return x
	case map[string]any, []any:
		b, _ := json.Marshal(x)
		return string(b)
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		var back any
		if json.Unmarshal(b, &back) == nil {
			if s, ok := back.(string); ok {
				return s
			}
		}
		return string(b)
	}
}

/* ── HTTP ──────────────────────────────────────────────── */

func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/sql"
	mux.HandleFunc("POST "+p, guard("viewer", s.run))
	mux.HandleFunc("GET "+p+"/schema", guard("viewer", s.schema))
	mux.HandleFunc("GET "+p+"/saved", guard("viewer", s.listSaved))
	mux.HandleFunc("POST "+p+"/saved", guard("editor", s.save))
	mux.HandleFunc("PATCH "+p+"/saved/{qid}", guard("editor", s.update))
	mux.HandleFunc("DELETE "+p+"/saved/{qid}", guard("editor", s.remove))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func (s *Service) allow(uid int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.recent == nil {
		s.recent = map[int64][]time.Time{}
	}
	cut := time.Now().Add(-time.Minute)
	keep := s.recent[uid][:0]
	for _, t := range s.recent[uid] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= perMinute {
		s.recent[uid] = keep
		return false
	}
	s.recent[uid] = append(keep, time.Now())
	return true
}

func (s *Service) run(w http.ResponseWriter, r *http.Request) {
	var b struct {
		SQL string `json:"sql"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxText+1024)).Decode(&b); err != nil {
		send(w, 400, map[string]string{"code": "invalid_body", "message": "The query could not be read."})
		return
	}
	if !s.allow(s.Who(r)) {
		w.Header().Set("Retry-After", "30")
		send(w, 429, map[string]string{"code": "rate_limited", "message": "That is 60 queries this minute. Wait a moment."})
		return
	}
	res, err := s.Run(r.Context(), pid(r), b.SQL)
	if err != nil {
		var qe *QueryError
		if errors.As(err, &qe) {
			send(w, 400, map[string]any{"code": "query_error", "message": qe.Message, "line": qe.Line, "column": qe.Column})
			return
		}
		send(w, 500, map[string]string{"code": "internal", "message": "The query could not run."})
		return
	}
	if r.URL.Query().Get("format") == "csv" {
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="query.csv"`)
		cw := csv.NewWriter(w)
		head := make([]string, len(res.Columns))
		for i, c := range res.Columns {
			head[i] = c.Name
		}
		cw.Write(head)
		for _, row := range res.Rows {
			out := make([]string, len(row))
			for i, v := range row {
				if v != nil {
					out[i] = fmt.Sprint(v)
				}
			}
			cw.Write(out)
		}
		cw.Flush()
		return
	}
	send(w, 200, res)
}

// Views describes the readable views, for docs and AI apps.
func Views() []View { return views(0) }

func (s *Service) schema(w http.ResponseWriter, r *http.Request) {
	send(w, 200, map[string]any{"views": views(pid(r))})
}

type Saved struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	SQL       string `json:"sql"`
	By        string `json:"by"`
	UpdatedAt string `json:"updated_at"`
}

func (s *Service) listSaved(w http.ResponseWriter, r *http.Request) {
	rows, err := s.Meta.QueryContext(r.Context(), `SELECT q.id, q.name, q.sql, coalesce(u.name, u.email, ''), q.updated_at FROM sql_queries q LEFT JOIN users u ON u.id = q.created_by
		WHERE q.project_id = ? AND q.deleted_at IS NULL ORDER BY q.updated_at DESC`, pid(r))
	if err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "Saved queries could not be read."})
		return
	}
	defer rows.Close()
	out := []Saved{}
	for rows.Next() {
		var q Saved
		rows.Scan(&q.ID, &q.Name, &q.SQL, &q.By, &q.UpdatedAt)
		out = append(out, q)
	}
	send(w, 200, map[string]any{"queries": out})
}

func readSaved(w http.ResponseWriter, r *http.Request) (name, text string, ok bool) {
	var b struct {
		Name string `json:"name"`
		SQL  string `json:"sql"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxText+1024)).Decode(&b); err != nil {
		send(w, 400, map[string]string{"code": "invalid_body", "message": "The query could not be read."})
		return "", "", false
	}
	name = strings.TrimSpace(b.Name)
	if name == "" || len([]rune(name)) > 120 {
		send(w, 400, map[string]string{"code": "invalid_name", "message": "Give the query a name.", "field": "name"})
		return "", "", false
	}
	return name, b.SQL, true
}

func (s *Service) save(w http.ResponseWriter, r *http.Request) {
	name, text, ok := readSaved(w, r)
	if !ok {
		return
	}
	var by any
	if u := s.Who(r); u != 0 {
		by = u
	}
	t := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.Meta.ExecContext(r.Context(), `INSERT INTO sql_queries (project_id, name, sql, created_by, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`, pid(r), name, text, by, t, t)
	if err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "The query could not be saved."})
		return
	}
	id, _ := res.LastInsertId()
	send(w, 201, Saved{ID: id, Name: name, SQL: text, UpdatedAt: t})
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	name, text, ok := readSaved(w, r)
	if !ok {
		return
	}
	qid, _ := strconv.ParseInt(r.PathValue("qid"), 10, 64)
	t := time.Now().UTC().Format(time.RFC3339Nano)
	res, _ := s.Meta.ExecContext(r.Context(), `UPDATE sql_queries SET name = ?, sql = ?, updated_at = ? WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, name, text, t, qid, pid(r))
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 404, map[string]string{"code": "not_found", "message": "That query does not exist."})
		return
	}
	send(w, 200, Saved{ID: qid, Name: name, SQL: text, UpdatedAt: t})
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	qid, _ := strconv.ParseInt(r.PathValue("qid"), 10, 64)
	s.Meta.ExecContext(r.Context(), `UPDATE sql_queries SET deleted_at = ? WHERE id = ? AND project_id = ?`, time.Now().UTC().Format(time.RFC3339Nano), qid, pid(r))
	send(w, 200, map[string]bool{"ok": true})
}
