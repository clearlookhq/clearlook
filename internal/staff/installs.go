package staff

import (
	"net/http"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* Self-host installs (admin spec AD-9), from the anonymous daily heartbeats:
 * active installs (a heartbeat in the last 7 days), new installs per week, versions in use, host
 * types, setup stuck by step, and installs that went quiet after their first week. */

func (g *Gate) MountInstalls(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/staff/installs", g.Guard("admin_viewed", func(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
		ctx := r.Context()
		now := g.now()
		d7, d14 := now.AddDate(0, 0, -6).Format("2006-01-02"), now.AddDate(0, 0, -13).Format("2006-01-02")
		type kv struct {
			Key string `json:"key"`
			N   int    `json:"n"`
		}
		list := func(q string, args ...any) []kv {
			out := []kv{}
			rows, err := g.DB.QueryContext(ctx, q, args...)
			if err != nil {
				return out
			}
			defer rows.Close()
			for rows.Next() {
				var x kv
				if rows.Scan(&x.Key, &x.N) == nil {
					out = append(out, x)
				}
			}
			return out
		}
		// each active install's latest heartbeat
		latest := `SELECT h.* FROM install_heartbeats h JOIN (SELECT install_id, max(date) d FROM install_heartbeats WHERE date >= ?1 GROUP BY 1) l ON l.install_id = h.install_id AND l.d = h.date`
		var active, prev, quiet int
		g.DB.QueryRowContext(ctx, `SELECT count(DISTINCT install_id) FROM install_heartbeats WHERE date >= ?`, d7).Scan(&active)
		g.DB.QueryRowContext(ctx, `SELECT count(DISTINCT install_id) FROM install_heartbeats WHERE date >= ? AND date < ?`, d14, d7).Scan(&prev)
		// went quiet: first seen over 2 weeks ago, reported only in its first week, nothing for 7 days
		g.DB.QueryRowContext(ctx, `SELECT count(*) FROM (SELECT install_id, min(date) f, max(date) l FROM install_heartbeats GROUP BY 1)
			WHERE f < ? AND l < ? AND julianday(l) - julianday(f) < 7`, d14, d7).Scan(&quiet)
		weeks := list(`SELECT strftime('%Y-%m-%d', f, 'weekday 1', '-7 days'), count(*) FROM (SELECT install_id, min(date) f FROM install_heartbeats GROUP BY 1)
			WHERE f >= ? GROUP BY 1 ORDER BY 1`, now.AddDate(0, 0, -84).Format("2006-01-02"))
		send(w, map[string]any{
			"active": active, "active_prev": prev, "quiet_after_week": quiet,
			"new_per_week": weeks,
			"versions":     list(`SELECT version, count(*) FROM (`+latest+`) GROUP BY 1 ORDER BY 2 DESC`, d7),
			"hosts":        list(`SELECT host, count(*) FROM (`+latest+`) GROUP BY 1 ORDER BY 2 DESC`, d7),
			"setup":        list(`SELECT setup, count(*) FROM (`+latest+`) GROUP BY 1 ORDER BY setup = 'ok', 2 DESC`, d7),
			"sizes":        list(`SELECT events_per_day, count(*) FROM (`+latest+`) GROUP BY 1 ORDER BY 2 DESC`, d7),
			"features":     list(`SELECT f.value, count(*) FROM (`+latest+`) x, json_each(x.features) f GROUP BY 1 ORDER BY 2 DESC`, d7),
			"as_of":        now.Format(time.RFC3339),
		})
	}))
}
