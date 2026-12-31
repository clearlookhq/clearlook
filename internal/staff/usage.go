package staff

import (
	"context"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* Usage and limits (admin spec AD-5): which sites use the most, how near their caps they are, what
 * capture turned away and why, and the signs of abuse: a site at 10 times its normal traffic, the
 * addresses that keep sending unknown keys, free sites over their cap month after month.
 * Totals per site only, never what a site's visitors did. */

// Cap is one site's month so far for one capped feature (from the usage meter).
type Cap struct {
	ProjectID int64  `json:"project_id"`
	Feature   string `json:"feature"`
	Used      int64  `json:"used"`
	Cap       int    `json:"cap"`
	State     string `json:"state"`
}

type UsageHooks struct {
	Caps    func(ctx context.Context) []Cap
	BadKeys func(top int) [][2]any
}

func (g *Gate) MountUsage(mux *http.ServeMux, h UsageHooks) {
	mux.HandleFunc("GET /api/staff/usage", g.Guard("admin_viewed", g.usage(h)))
}

func (g *Gate) usage(h UsageHooks) func(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
	return func(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
		ctx := r.Context()
		now := g.now()
		day := func(i int) string { return now.AddDate(0, 0, -i).Format("2006-01-02") }
		type site struct {
			ID       int64   `json:"id"`
			Name     string  `json:"name"`
			Team     string  `json:"team"`
			Events30 float64 `json:"events_30d"`
			Today    float64 `json:"today"`
			Normal   float64 `json:"normal"` // median of the 7 days before yesterday
			Spike    bool    `json:"spike"`
			Caps     []Cap   `json:"caps"`
			MaxPct   float64 `json:"max_pct"`
			OverMon  int     `json:"over_months"` // months over a cap, of the last 3
		}
		sites := map[int64]*site{}
		rows, err := g.DB.QueryContext(ctx, `SELECT p.id, p.name, o.name FROM projects p JOIN organisations o ON o.id = p.organisation_id WHERE `+realProjects)
		if err != nil {
			w.WriteHeader(500)
			return
		}
		for rows.Next() {
			var x site
			if rows.Scan(&x.ID, &x.Name, &x.Team) == nil {
				x.Caps = []Cap{}
				sites[x.ID] = &x
			}
		}
		rows.Close()
		// events per day per site
		per := map[int64]map[string]float64{}
		if rs, err := g.DB.QueryContext(ctx, `SELECT dimension, date, value FROM admin_daily WHERE metric = 'site_events' AND date >= ?`, day(30)); err == nil {
			for rs.Next() {
				var dim, d string
				var v float64
				if rs.Scan(&dim, &d, &v) == nil {
					id, _ := strconv.ParseInt(dim, 10, 64)
					if per[id] == nil {
						per[id] = map[string]float64{}
					}
					per[id][d] += v
				}
			}
			rs.Close()
		}
		for id, days := range per {
			x := sites[id]
			if x == nil {
				continue
			}
			for d, v := range days {
				if d > day(30) {
					x.Events30 += v
				}
			}
			x.Today = days[day(0)]
			var week []float64
			for i := 2; i <= 8; i++ {
				week = append(week, days[day(i)])
			}
			sort.Float64s(week)
			x.Normal = week[3]
			// 10 times its normal, today or yesterday, and enough to matter
			for _, v := range []float64{days[day(0)], days[day(1)]} {
				if v >= 1000 && v > 10*max(x.Normal, 1) {
					x.Spike = true
				}
			}
		}
		if h.Caps != nil {
			for _, c := range h.Caps(ctx) {
				if x := sites[c.ProjectID]; x != nil {
					x.Caps = append(x.Caps, c)
					if c.Cap > 0 {
						x.MaxPct = max(x.MaxPct, 100*float64(c.Used)/float64(c.Cap))
					}
				}
			}
		}
		if rs, err := g.DB.QueryContext(ctx, `SELECT project_id, count(DISTINCT month) FROM site_usage WHERE over_at IS NOT NULL AND month >= ? GROUP BY 1`, now.AddDate(0, -2, 0).Format("2006-01")); err == nil {
			for rs.Next() {
				var id int64
				var n int
				if rs.Scan(&id, &n) == nil && sites[id] != nil {
					sites[id].OverMon = n
				}
			}
			rs.Close()
		}
		var list []*site
		for _, x := range sites {
			list = append(list, x)
		}
		sort.Slice(list, func(i, j int) bool { return list[i].Events30 > list[j].Events30 })
		var top, near, spikes, over []*site
		for i, x := range list {
			if i < 20 && x.Events30 > 0 {
				top = append(top, x)
			}
			if x.MaxPct >= 70 {
				near = append(near, x)
			}
			if x.Spike {
				spikes = append(spikes, x)
			}
			if x.OverMon >= 2 {
				over = append(over, x)
			}
		}
		sort.Slice(near, func(i, j int) bool { return near[i].MaxPct > near[j].MaxPct })
		// rejected, by reason: the last 30 days and the last 2
		rej := map[string][2]float64{}
		if rs, err := g.DB.QueryContext(ctx, `SELECT dimension, sum(value), sum(CASE WHEN date >= ? THEN value ELSE 0 END) FROM admin_daily WHERE metric = 'rejected' AND dimension <> '' AND value > 0 AND date >= ? GROUP BY 1`, day(1), day(30)); err == nil {
			for rs.Next() {
				var reason string
				var a, b float64
				if rs.Scan(&reason, &a, &b) == nil {
					rej[reason] = [2]float64{a, b}
				}
			}
			rs.Close()
		}
		ai := map[string]float64{}
		if rs, err := g.DB.QueryContext(ctx, `SELECT dimension, sum(value) FROM admin_daily WHERE metric = 'ai_calls' AND dimension <> '' AND value > 0 AND date >= ? GROUP BY 1`, day(30)); err == nil {
			for rs.Next() {
				var tool string
				var v float64
				if rs.Scan(&tool, &v) == nil {
					ai[tool] = v
				}
			}
			rs.Close()
		}
		var api float64
		g.DB.QueryRowContext(ctx, `SELECT coalesce(sum(value), 0) FROM admin_daily WHERE metric = 'api_requests' AND date >= ?`, day(30)).Scan(&api)
		var bad [][2]any
		if h.BadKeys != nil {
			bad = h.BadKeys(10)
		}
		nz := func(s []*site) []*site {
			if s == nil {
				return []*site{}
			}
			return s
		}
		if bad == nil {
			bad = [][2]any{}
		}
		send(w, map[string]any{"top": nz(top), "near_cap": nz(near), "spikes": nz(spikes), "over_cap_repeat": nz(over), "rejected": rej, "ai_calls": ai, "api_requests_30d": api, "bad_keys": bad, "at": now.Format(time.RFC3339)})
	}
}
