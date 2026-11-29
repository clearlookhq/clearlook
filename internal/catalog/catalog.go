// Package catalog is the Data page's knowledge of events: what each one means (a description the
// team writes) and which properties it carries, with how often each appears and a few examples.
//
//	GET  /api/projects/{id}/event-definitions                 {definitions: {event: {description, updated_at, by}}}
//	PUT  /api/projects/{id}/event-definitions/{event}         {description}            editor
//	GET  /api/projects/{id}/event-properties?event=…          the last 30 days, at most 20,000 events read
package catalog

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	Meta   *sql.DB
	Events *sql.DB
	Who    func(*http.Request) int64
}

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}"
	mux.HandleFunc("GET "+p+"/event-definitions", guard("viewer", a.definitions))
	mux.HandleFunc("PUT "+p+"/event-definitions/{event}", guard("editor", a.define))
	mux.HandleFunc("GET "+p+"/event-properties", guard("viewer", a.properties))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func (a *API) definitions(w http.ResponseWriter, r *http.Request) {
	rows, err := a.Meta.QueryContext(r.Context(), `SELECT d.event, d.description, d.updated_at, coalesce(u.name, u.email, '')
		FROM event_definitions d LEFT JOIN users u ON u.id = d.updated_by WHERE d.project_id = ? AND d.description != ''`, pid(r))
	if err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "Definitions could not be read."})
		return
	}
	defer rows.Close()
	out := map[string]map[string]string{}
	for rows.Next() {
		var ev, desc, at, by string
		rows.Scan(&ev, &desc, &at, &by)
		out[ev] = map[string]string{"description": desc, "updated_at": at, "by": by}
	}
	send(w, 200, map[string]any{"definitions": out})
}

func (a *API) define(w http.ResponseWriter, r *http.Request) {
	ev := r.PathValue("event")
	var b struct {
		Description string `json:"description"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b); err != nil || ev == "" || len(ev) > 200 {
		send(w, 400, map[string]string{"code": "invalid_body", "message": "The description could not be read."})
		return
	}
	desc := strings.TrimSpace(b.Description)
	if len([]rune(desc)) > 500 {
		send(w, 400, map[string]string{"code": "too_long", "message": "Keep it under 500 characters.", "field": "description"})
		return
	}
	var by any
	if a.Who != nil {
		if u := a.Who(r); u != 0 {
			by = u
		}
	}
	if _, err := a.Meta.ExecContext(r.Context(), `INSERT INTO event_definitions (project_id, event, description, updated_by, updated_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (project_id, event) DO UPDATE SET description = excluded.description, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		pid(r), ev, desc, by, time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "The description could not be saved."})
		return
	}
	send(w, 200, map[string]string{"event": ev, "description": desc})
}

// Property is one key an event carries.
type Property struct {
	Key      string   `json:"key"`
	Seen     int64    `json:"seen"`     // events with it
	Share    float64  `json:"share"`    // of the events read
	Distinct int64    `json:"distinct"` // different values, roughly
	Examples []string `json:"examples"`
	Type     string   `json:"type"` // string | number | boolean | object
}

func (a *API) properties(w http.ResponseWriter, r *http.Request) {
	ev := r.URL.Query().Get("event")
	if ev == "" || a.Events == nil {
		send(w, 400, map[string]string{"code": "invalid_event", "message": "Name an event."})
		return
	}
	ctx := r.Context()
	since := time.Now().UTC().Add(-30 * 24 * time.Hour)
	var total int64
	a.Events.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT 1 FROM events WHERE project_id = ? AND environment = 'production' AND event = ? AND timestamp >= ? LIMIT 20000)`,
		uint64(pid(r)), ev, since).Scan(&total)
	rows, err := a.Events.QueryContext(ctx, `
		WITH sample AS (
			SELECT properties FROM events WHERE project_id = ? AND environment = 'production' AND event = ? AND timestamp >= ?
			ORDER BY timestamp DESC LIMIT 20000
		), kv AS (
			SELECT key, json_extract(properties, '$."' || key || '"') AS j FROM (SELECT properties, unnest(json_keys(properties)) AS key FROM sample)
		)
		SELECT key, count(*) AS n, approx_count_distinct(CAST(j AS VARCHAR)) AS d,
		       list(DISTINCT CAST(j AS VARCHAR))[1:4] AS ex, any_value(json_type(j)) AS t
		FROM kv GROUP BY key ORDER BY n DESC, key LIMIT 100`, uint64(pid(r)), ev, since)
	if err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "Properties could not be read."})
		return
	}
	defer rows.Close()
	out := []Property{}
	for rows.Next() {
		var p Property
		var ex []any
		var t sql.NullString
		if err := rows.Scan(&p.Key, &p.Seen, &p.Distinct, &ex, &t); err != nil {
			continue
		}
		for _, x := range ex {
			s := strings.Trim(toStr(x), `"`)
			if len(s) > 80 {
				s = s[:80] + "…"
			}
			p.Examples = append(p.Examples, s)
		}
		if total > 0 {
			p.Share = float64(p.Seen) / float64(total)
		}
		switch strings.ToUpper(t.String) {
		case "BIGINT", "UBIGINT", "DOUBLE":
			p.Type = "number"
		case "BOOLEAN":
			p.Type = "boolean"
		case "OBJECT", "ARRAY":
			p.Type = "object"
		default:
			p.Type = "string"
		}
		out = append(out, p)
	}
	send(w, 200, map[string]any{"event": ev, "read": total, "properties": out})
}

func toStr(x any) string {
	switch v := x.(type) {
	case string:
		return v
	case []byte:
		return string(v)
	case nil:
		return ""
	default:
		b, _ := json.Marshal(v)
		return string(b)
	}
}
