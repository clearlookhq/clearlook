package staff

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* The data behind /admin's first pages (admin spec AD-3).
 *
 *   /api/staff/today        the morning tiles: last 24 hours against the 24 before, the server now
 *   /api/staff/activation   a sign-up cohort: activation rate (first event within 24h), time to
 *                           first event, the funnel, and the accounts stuck before their first event
 *
 * Totals only, never a customer's visitors. The one list with emails is the stuck accounts, which
 * exists so the owner can write to each one; reading it goes in the audit log like every admin page. */

const realUsers = `u.is_instance_admin = 0 AND u.email NOT LIKE '%@example.com' AND u.email NOT LIKE '%@example.test'`
const realProjects = `json_extract(p.settings, '$.demo') IS NULL AND coalesce(json_extract(p.settings, '$.internal'), 0) = 0`

func (g *Gate) MountPages(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/staff/today", g.Guard("admin_viewed", g.today))
	mux.HandleFunc("GET /api/staff/activation", g.Guard("admin_viewed", g.activation))
}

type pair struct {
	Now  float64 `json:"now"`
	Prev float64 `json:"prev"`
}

func (g *Gate) today(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
	ctx := r.Context()
	now := g.now()
	a, b, c := now.Add(-24*time.Hour).Format(time.RFC3339Nano), now.Add(-48*time.Hour).Format(time.RFC3339Nano), now.Format(time.RFC3339Nano)
	two := func(q string) pair {
		var p pair
		g.DB.QueryRowContext(ctx, q, a, c).Scan(&p.Now)
		g.DB.QueryRowContext(ctx, q, b, a).Scan(&p.Prev)
		return p
	}
	out := map[string]any{
		"signups":        two(`SELECT count(*) FROM users u WHERE u.email_verified_at >= ? AND u.email_verified_at < ? AND ` + realUsers),
		"installed":      two(`SELECT count(*) FROM selftrack_seen WHERE kind = 'installed' AND at >= ? AND at < ?`),
		"sites_added":    two(`SELECT count(*) FROM projects p WHERE p.created_at >= ? AND p.created_at < ? AND ` + realProjects),
		"signins_failed": two(`SELECT count(*) FROM login_attempts WHERE ok = 0 AND at >= ? AND at < ?`),
	}
	day := func(metric, d string) float64 {
		var v float64
		g.DB.QueryRowContext(ctx, `SELECT coalesce(sum(value), 0) FROM admin_daily WHERE metric = ? AND date = ?`, metric, d).Scan(&v)
		return v
	}
	td, yd := now.Format("2006-01-02"), now.AddDate(0, 0, -1).Format("2006-01-02")
	out["events"] = pair{day("events", td), day("events", yd)}
	out["active_sites"] = pair{day("active_sites", td), day("active_sites", yd)}
	// the server right now: the latest minute sample of each
	health := map[string]float64{}
	rows, err := g.DB.QueryContext(ctx, `SELECT metric, value FROM admin_minute WHERE time = (SELECT max(time) FROM admin_minute)`)
	if err == nil {
		for rows.Next() {
			var k string
			var v float64
			if rows.Scan(&k, &v) == nil {
				health[k] = v
			}
		}
		rows.Close()
	}
	out["health"] = health
	var open int
	g.DB.QueryRowContext(ctx, `SELECT count(*) FROM alerts WHERE status <> 'resolved' AND severity IN ('warning','critical')`).Scan(&open)
	out["open_alerts"] = open
	var backup string
	if g.DB.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'backup_last'`).Scan(&backup) == nil {
		out["backup"] = json.RawMessage(backup)
	}
	send(w, out)
}

func (g *Gate) activation(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
	ctx := r.Context()
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 365 {
		days = 30
	}
	from := g.now().AddDate(0, 0, -days).Format(time.RFC3339Nano)
	type person struct {
		ID        int64   `json:"-"`
		Email     string  `json:"email"`
		Signed    string  `json:"signed_up"`
		Site      string  `json:"site,omitempty"`
		SiteAt    string  `json:"site_added,omitempty"`
		Path      string  `json:"setup_path,omitempty"`
		Installed string  `json:"installed,omitempty"`
		Known     bool    `json:"-"` // installed, with a known time (the funnel job saw it happen)
		Minutes   float64 `json:"-"`
		Deeper    bool    `json:"-"`
	}
	// each real account that confirmed in the window, its first site, and when that got its first event
	rows, err := g.DB.QueryContext(ctx, `SELECT u.id, u.email, u.email_verified_at,
			coalesce(p.name, ''), coalesce(p.created_at, ''),
			CASE WHEN p.id IS NULL THEN '' WHEN EXISTS (SELECT 1 FROM project_collectors c WHERE c.project_id = p.id) THEN 'cloudflare' ELSE 'script' END,
			coalesce((SELECT min(x.at) FROM selftrack_seen x JOIN projects q ON CAST(q.id AS TEXT) = x.ref JOIN memberships mm ON mm.organisation_id = q.organisation_id
				WHERE x.kind = 'installed' AND mm.user_id = u.id), ''),
			EXISTS (SELECT 1 FROM projects q JOIN memberships mm ON mm.organisation_id = q.organisation_id
				WHERE mm.user_id = u.id AND (EXISTS (SELECT 1 FROM site_usage su WHERE su.project_id = q.id AND su.used > 0))),
			EXISTS (SELECT 1 FROM selftrack_seen x JOIN projects q ON CAST(q.id AS TEXT) = x.ref JOIN memberships mm ON mm.organisation_id = q.organisation_id
				WHERE x.kind LIKE 'feature_%' AND mm.user_id = u.id)
		FROM users u
		LEFT JOIN projects p ON p.id = (SELECT q.id FROM projects q JOIN memberships mm ON mm.organisation_id = q.organisation_id
			WHERE mm.user_id = u.id AND json_extract(q.settings, '$.demo') IS NULL AND coalesce(json_extract(q.settings, '$.internal'), 0) = 0 ORDER BY q.created_at LIMIT 1)
		WHERE u.email_verified_at >= ? AND `+realUsers+` ORDER BY u.email_verified_at DESC`, from)
	if err != nil {
		w.WriteHeader(500)
		return
	}
	var people []person
	for rows.Next() {
		var p person
		var hasEvents bool
		if rows.Scan(&p.ID, &p.Email, &p.Signed, &p.Site, &p.SiteAt, &p.Path, &p.Installed, &hasEvents, &p.Deeper) != nil {
			continue
		}
		if p.Installed != "" {
			p.Known = true
			s, e := parse(p.Signed), parse(p.Installed)
			if !s.IsZero() && !e.IsZero() {
				p.Minutes = e.Sub(s).Minutes()
			}
		} else if hasEvents {
			p.Installed = "before tracking" // installed before the funnel job ran: no time
		}
		people = append(people, p)
	}
	rows.Close()

	signed, sites, installed, deeper, in24, known := len(people), 0, 0, 0, 0, 0
	var mins []float64
	var stuck []person
	for _, p := range people {
		if p.Site != "" {
			sites++
		}
		if p.Installed != "" {
			installed++
		}
		if p.Deeper {
			deeper++
		}
		if p.Known {
			known++
			mins = append(mins, p.Minutes)
			if p.Minutes <= 24*60 {
				in24++
			}
		}
		// stuck: signed up over a day ago, added a site, nothing has arrived from it
		if p.Site != "" && p.Installed == "" && g.now().Sub(parse(p.Signed)) > 24*time.Hour {
			stuck = append(stuck, p)
		}
	}
	sort.Float64s(mins)
	pct := func(q float64) any {
		if len(mins) == 0 {
			return nil
		}
		return mins[int(q*float64(len(mins)-1))]
	}
	var rate any
	if signed > 0 {
		rate = float64(in24) / float64(signed)
	}
	if stuck == nil {
		stuck = []person{}
	}
	send(w, map[string]any{
		"days":   days,
		"funnel": map[string]int{"signed_up": signed, "site_added": sites, "installed": installed, "went_deeper": deeper},
		"rate":   rate, "within_24h": in24, "timed": known,
		"minutes_median": pct(0.5), "minutes_p90": pct(0.9),
		"stuck": stuck,
	})
}

func parse(s string) time.Time {
	for _, f := range []string{time.RFC3339Nano, "2006-01-02 15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}
