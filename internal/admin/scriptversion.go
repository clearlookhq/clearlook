package admin

import (
	"database/sql"
	"net/http"
	"time"

	"github.com/clearlookhq/clearlook/internal/scripts"
)

// scriptVersion: GET /api/projects/{id}/script-version. Which versions of the tracking script this
// site ran in the last 14 days, and the newest there is, so Connect your site can say "Your site
// uses script 0.1.0; update available" (security PRD 3.1).
func (a *API) scriptVersion(w http.ResponseWriter, r *http.Request) {
	m, _ := scripts.Load()
	latest := m.Latest()
	out := map[string]any{"latest": latest, "seen": []any{}}
	d, ok := a.Events.(interface{ DB() *sql.DB })
	if !ok {
		send(w, 200, out)
		return
	}
	rows, err := d.DB().QueryContext(r.Context(), `SELECT lib_version, max(timestamp), count(*) FROM events
		WHERE project_id = ? AND lib = '@platform/web' AND lib_version <> '' AND timestamp > ? GROUP BY lib_version`,
		uint64(intPath(r, "id")), time.Now().UTC().Add(-14*24*time.Hour))
	if err != nil {
		send(w, 200, out)
		return
	}
	defer rows.Close()
	var seen []map[string]any
	old := false
	for rows.Next() {
		var v string
		var last time.Time
		var n int64
		if rows.Scan(&v, &last, &n) != nil {
			continue
		}
		behind := scripts.Less(v, latest)
		old = old || behind
		seen = append(seen, map[string]any{"version": v, "last_seen": last.UTC().Format(time.RFC3339), "events": n, "behind": behind})
	}
	if seen != nil {
		out["seen"] = seen
	}
	out["update_available"] = old
	w.Header().Set("Cache-Control", "no-store")
	send(w, 200, out)
}

// scriptVersions: GET /api/instance/script-versions, for the person who runs the server. Every site
// that ran an older script version in the last 14 days, with its owners' emails, so they can be
// told when a version needs replacing (a security fix, or retirement after the notice period).
func (a *API) scriptVersions(w http.ResponseWriter, r *http.Request) {
	who := a.who(r)
	if who == nil || !who.Admin {
		send(w, 403, bad("forbidden", "Only the person who runs this server can see this."))
		return
	}
	ctx := r.Context()
	m, _ := scripts.Load()
	latest := m.Latest()
	type site struct {
		ProjectID int64    `json:"project_id"`
		Name      string   `json:"name"`
		Versions  []string `json:"versions"`
		LastSeen  string   `json:"last_seen"`
		Owners    []string `json:"owners"`
	}
	out := map[string]any{"latest": latest, "sites": []site{}}
	d, ok := a.Events.(interface{ DB() *sql.DB })
	if !ok {
		send(w, 200, out)
		return
	}
	rows, err := d.DB().QueryContext(ctx, `SELECT project_id, lib_version, max(timestamp) FROM events
		WHERE lib = '@platform/web' AND lib_version <> '' AND timestamp > ? GROUP BY project_id, lib_version ORDER BY project_id`,
		time.Now().UTC().Add(-14*24*time.Hour))
	if err != nil {
		send(w, 200, out)
		return
	}
	byProject := map[int64]*site{}
	var order []int64
	for rows.Next() {
		var pid uint64
		var v string
		var last time.Time
		if rows.Scan(&pid, &v, &last) != nil || !scripts.Less(v, latest) {
			continue
		}
		s := byProject[int64(pid)]
		if s == nil {
			s = &site{ProjectID: int64(pid)}
			byProject[int64(pid)] = s
			order = append(order, int64(pid))
		}
		s.Versions = append(s.Versions, v)
		if t := last.UTC().Format(time.RFC3339); t > s.LastSeen {
			s.LastSeen = t
		}
	}
	rows.Close()
	var sites []site
	for _, pid := range order {
		s := byProject[pid]
		a.db().QueryRowContext(ctx, `SELECT name FROM projects WHERE id = ?`, pid).Scan(&s.Name)
		er, err := a.db().QueryContext(ctx, `SELECT u.email FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id
			JOIN roles ro ON ro.id = m.role_id JOIN users u ON u.id = m.user_id WHERE p.id = ? AND ro.name IN ('owner', 'admin') ORDER BY u.email`, pid)
		if err == nil {
			for er.Next() {
				var e string
				er.Scan(&e)
				s.Owners = append(s.Owners, e)
			}
			er.Close()
		}
		sites = append(sites, *s)
	}
	if sites != nil {
		out["sites"] = sites
	}
	w.Header().Set("Cache-Control", "no-store")
	send(w, 200, out)
}
