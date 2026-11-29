package quota

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/clearlookhq/clearlook/internal/auth"
)

// Mount: the public caps, a team's usage (any member), and the operator's grants (instance
// admins only).
func (m *Meter) Mount(mux *http.ServeMux, person func(http.HandlerFunc) http.HandlerFunc, who func(*http.Request) *auth.Who) {
	mux.HandleFunc("GET /v1/limits", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "public, max-age=300")
		json.NewEncoder(w).Encode(Public())
	})
	mux.HandleFunc("GET /api/orgs/{oid}/usage", person(func(w http.ResponseWriter, r *http.Request) {
		oid, _ := strconv.ParseInt(r.PathValue("oid"), 10, 64)
		if auth.OrgRole(r.Context(), m.DB, who(r), oid) == "" {
			send(w, 404, map[string]string{"code": "not_found", "message": "That team does not exist."})
			return
		}
		send(w, 200, m.UsageOf(r.Context(), oid))
	}))
	mux.HandleFunc("PUT /api/instance/orgs/{oid}/quotas", person(func(w http.ResponseWriter, r *http.Request) {
		if u := who(r); u == nil || !u.Admin {
			send(w, 403, map[string]string{"code": "forbidden", "message": "Only the person who runs this server can change limits."})
			return
		}
		oid, _ := strconv.ParseInt(r.PathValue("oid"), 10, 64)
		var b struct {
			EventsMonth, ErrorsMonth, ReplaysMonth, Experiments        *int
			Projects, Monitors, MonitorMinS, StatusPages, Links, Seats *int
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&b) != nil {
			send(w, 400, map[string]string{"code": "invalid_body", "message": "The form could not be read."})
			return
		}
		if _, err := m.DB.ExecContext(r.Context(), `INSERT INTO tenant_quotas (organisation_id, events_month, errors_month, replays_month, experiments, projects, monitors, monitor_min_s, status_pages, links, seats, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, strftime('%Y-%m-%dT%H:%M:%fZ','now'))
			ON CONFLICT (organisation_id) DO UPDATE SET events_month = excluded.events_month, errors_month = excluded.errors_month,
				replays_month = excluded.replays_month, experiments = excluded.experiments, projects = excluded.projects, monitors = excluded.monitors,
				monitor_min_s = excluded.monitor_min_s, status_pages = excluded.status_pages, links = excluded.links, seats = excluded.seats, updated_at = excluded.updated_at`,
			oid, b.EventsMonth, b.ErrorsMonth, b.ReplaysMonth, b.Experiments, b.Projects, b.Monitors, b.MonitorMinS, b.StatusPages, b.Links, b.Seats); err != nil {
			send(w, 400, map[string]string{"code": "not_found", "message": "That team does not exist."})
			return
		}
		send(w, 200, m.UsageOf(r.Context(), oid))
	}))
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
