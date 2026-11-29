package telemetry

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// Guard checks the caller's role on the project in the path.
type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

// Query is what a logs search asks for. Empty fields don't filter.
type Query struct {
	From, To         time.Time
	Text             string // in the message, case-insensitive
	Level            string // info, warning, error, fatal; "error" also takes fatal
	MinStatus        int    // 500 = server errors
	Path             string // prefix
	RequestID, Trace string
	Limit            int
}

// Row is one log line as the API and MCP answer it.
type Row struct {
	TS         string            `json:"ts"`
	Level      string            `json:"level"`
	Source     string            `json:"source,omitempty"`
	Message    string            `json:"message"`
	Method     string            `json:"method,omitempty"`
	Path       string            `json:"path,omitempty"`
	Status     *int              `json:"status,omitempty"`
	RequestID  string            `json:"request_id,omitempty"`
	TraceID    string            `json:"trace_id,omitempty"`
	Deployment string            `json:"deployment_id,omitempty"`
	Service    string            `json:"service,omitempty"`
	Attrs      map[string]string `json:"attrs,omitempty"`
}

// Search reads log lines, newest first.
func Search(ctx context.Context, db *sql.DB, pid int64, q Query) ([]Row, error) {
	if q.To.IsZero() {
		q.To = time.Now().UTC().Add(time.Minute)
	}
	if q.From.IsZero() {
		q.From = q.To.Add(-24 * time.Hour)
	}
	if q.Limit <= 0 || q.Limit > 500 {
		q.Limit = 100
	}
	where := []string{"project_id = ?", "ts >= ?", "ts < ?"}
	args := []any{uint64(pid), q.From.UTC(), q.To.UTC()}
	if q.Text != "" {
		where, args = append(where, "message ILIKE ?"), append(args, "%"+strings.NewReplacer("%", `\%`, "_", `\_`).Replace(q.Text)+"%")
	}
	switch q.Level {
	case "error":
		where = append(where, "level IN ('error', 'fatal')")
	case "warning", "info", "fatal", "debug":
		where, args = append(where, "level = ?"), append(args, q.Level)
	}
	if q.MinStatus > 0 {
		where, args = append(where, "status >= ?"), append(args, q.MinStatus)
	}
	if q.Path != "" {
		where, args = append(where, "starts_with(path, ?)"), append(args, q.Path)
	}
	if q.RequestID != "" {
		where, args = append(where, "request_id = ?"), append(args, q.RequestID)
	}
	if q.Trace != "" {
		where, args = append(where, "trace_id = ?"), append(args, q.Trace)
	}
	rows, err := db.QueryContext(ctx, `SELECT strftime(ts, '%Y-%m-%dT%H:%M:%S.%gZ'), level, source, message, method, path, status, request_id, trace_id, deployment_id, service, attrs
		FROM logs WHERE `+strings.Join(where, " AND ")+` ORDER BY ts DESC LIMIT `+strconv.Itoa(q.Limit), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Row{}
	for rows.Next() {
		var r Row
		var st sql.NullInt64
		var attrs string
		if err := rows.Scan(&r.TS, &r.Level, &r.Source, &r.Message, &r.Method, &r.Path, &st, &r.RequestID, &r.TraceID, &r.Deployment, &r.Service, &attrs); err != nil {
			return nil, err
		}
		if st.Valid {
			n := int(st.Int64)
			r.Status = &n
		}
		json.Unmarshal([]byte(attrs), &r.Attrs)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SpanRow is one span of a trace, as the API answers it.
type SpanRow struct {
	SpanID     string  `json:"span_id"`
	ParentID   string  `json:"parent_id,omitempty"`
	Name       string  `json:"name"`
	Kind       string  `json:"kind,omitempty"`
	TS         string  `json:"ts"`
	DurationMS float64 `json:"duration_ms"`
	OK         bool    `json:"ok"`
	Status     *int    `json:"status,omitempty"`
	Path       string  `json:"path,omitempty"`
	Service    string  `json:"service,omitempty"`
}

// Trace reads one trace's spans in start order (at most 500).
func Trace(ctx context.Context, db *sql.DB, pid int64, traceID string) ([]SpanRow, error) {
	rows, err := db.QueryContext(ctx, `SELECT span_id, parent_id, name, kind, strftime(ts, '%Y-%m-%dT%H:%M:%S.%gZ'), duration_ms, ok, status, path, service
		FROM spans WHERE project_id = ? AND trace_id = ? ORDER BY ts LIMIT 500`, uint64(pid), traceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SpanRow{}
	for rows.Next() {
		var s SpanRow
		var st sql.NullInt64
		if err := rows.Scan(&s.SpanID, &s.ParentID, &s.Name, &s.Kind, &s.TS, &s.DurationMS, &s.OK, &st, &s.Path, &s.Service); err != nil {
			return nil, err
		}
		if st.Valid {
			n := int(st.Int64)
			s.Status = &n
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

// Mount: GET /api/projects/{id}/logs and /api/projects/{id}/traces/{trace}.
func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	mux.HandleFunc("GET /api/projects/{id}/logs", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		v := r.URL.Query()
		q := Query{Text: v.Get("q"), Level: v.Get("level"), Path: v.Get("path"), RequestID: v.Get("request_id"), Trace: v.Get("trace_id")}
		q.From, _ = time.Parse(time.RFC3339, v.Get("from"))
		q.To, _ = time.Parse(time.RFC3339, v.Get("to"))
		q.MinStatus, _ = strconv.Atoi(v.Get("min_status"))
		q.Limit, _ = strconv.Atoi(v.Get("limit"))
		list, err := Search(r.Context(), s.Events, pid(r), q)
		if err != nil {
			send(w, 500, map[string]string{"code": "internal", "message": "Logs could not be read."})
			return
		}
		send(w, 200, map[string]any{"logs": list, "keep_days": KeepDays})
	}))
	mux.HandleFunc("GET /api/projects/{id}/traces/{trace}", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		list, err := Trace(r.Context(), s.Events, pid(r), r.PathValue("trace"))
		if err != nil {
			send(w, 500, map[string]string{"code": "internal", "message": "The trace could not be read."})
			return
		}
		logs, _ := Search(r.Context(), s.Events, pid(r), Query{Trace: r.PathValue("trace"), From: time.Now().AddDate(0, 0, -KeepDays), Limit: 200})
		send(w, 200, map[string]any{"spans": list, "logs": logs})
	}))
}
