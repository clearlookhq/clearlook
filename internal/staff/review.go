package staff

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* Retention, the weekly review and the decision log (admin spec AD-10).
 *
 *   /api/staff/retention  account cohorts by sign-up week (activated accounts still active in weeks
 *                         1, 4 and 12), site retention after 30 and 90 days, feature adoption among
 *                         active accounts, and silent sites (events last week, none this week)
 *   /api/staff/review     the Monday review on one page: the week against the one before, activation,
 *                         the newest full cohort row, top sites, cost per million events, alerts fired,
 *                         and the decision log; numbers no decision used in a month are named
 *   POST /api/staff/decisions  one decision: the number it rests on and what was decided
 *
 * Everything comes from the roll-ups (site_events per site per day), never raw events. */

// ReviewMetrics are the numbers the weekly review shows, and a decision can rest on.
var ReviewMetrics = []string{"growth", "activation", "retention", "top_sites", "cost", "alerts", "server", "self_host", "other"}

func (g *Gate) MountReview(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/staff/retention", g.Guard("admin_viewed", g.retention))
	mux.HandleFunc("GET /api/staff/review", g.Guard("admin_viewed", g.review))
	mux.HandleFunc("POST /api/staff/decisions", g.Guard("admin_decision_logged", func(w http.ResponseWriter, r *http.Request, who *auth.Who) {
		var in struct {
			Metric   string `json:"metric"`
			Decision string `json:"decision"`
		}
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil {
			w.WriteHeader(400)
			return
		}
		in.Decision = strings.TrimSpace(in.Decision)
		ok := false
		for _, m := range ReviewMetrics {
			ok = ok || m == in.Metric
		}
		if !ok || in.Decision == "" || len(in.Decision) > 1000 {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(400)
			w.Write([]byte(`{"code":"invalid","message":"Pick the number it rests on and write the decision."}`))
			return
		}
		now := g.now()
		if _, err := g.DB.ExecContext(r.Context(), `INSERT INTO admin_decisions (date, metric, decision, made_by, created_at) VALUES (?, ?, ?, ?, ?)`,
			now.Format("2006-01-02"), in.Metric, in.Decision, who.UserID, now.Format(time.RFC3339Nano)); err != nil {
			w.WriteHeader(500)
			return
		}
		send(w, map[string]any{"ok": true})
	}))
}

// activity: for every real account, its sign-up time, and the days any of its sites sent events
type account struct {
	id     int64
	signed time.Time
	days   map[string]bool
}

func (g *Gate) accounts(r *http.Request, since time.Time) []*account {
	ctx := r.Context()
	byID := map[int64]*account{}
	var list []*account
	rows, err := g.DB.QueryContext(ctx, `SELECT u.id, u.email_verified_at FROM users u WHERE u.email_verified_at >= ? AND `+realUsers, since.Format(time.RFC3339Nano))
	if err != nil {
		return nil
	}
	for rows.Next() {
		var a account
		var at string
		if rows.Scan(&a.id, &at) == nil {
			a.signed, a.days = parse(at), map[string]bool{}
			byID[a.id] = &a
			list = append(list, &a)
		}
	}
	rows.Close()
	rows, err = g.DB.QueryContext(ctx, `SELECT DISTINCT m.user_id, d.date FROM admin_daily d
		JOIN projects p ON CAST(p.id AS TEXT) = d.dimension JOIN memberships m ON m.organisation_id = p.organisation_id
		WHERE d.metric = 'site_events' AND d.value > 0 AND d.date >= ?`, since.Format("2006-01-02"))
	if err != nil {
		return list
	}
	for rows.Next() {
		var id int64
		var day string
		if rows.Scan(&id, &day) == nil && byID[id] != nil {
			byID[id].days[day] = true
		}
	}
	rows.Close()
	return list
}

func (a *account) activeIn(from time.Time) bool {
	for i := 0; i < 7; i++ {
		if a.days[from.AddDate(0, 0, i).Format("2006-01-02")] {
			return true
		}
	}
	return false
}

func monday(t time.Time) time.Time {
	t = time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
	return t.AddDate(0, 0, -((int(t.Weekday()) + 6) % 7))
}

type cohort struct {
	Week      string     `json:"week"`
	SignedUp  int        `json:"signed_up"`
	Activated int        `json:"activated"`
	Weeks     []*float64 `json:"weeks"` // share of activated still active in weeks 1, 4, 12; nil = not reached yet
}

func cohorts(list []*account, now time.Time, n int) []cohort {
	start := monday(now).AddDate(0, 0, -7*(n-1))
	out := make([]cohort, n)
	for i := range out {
		out[i] = cohort{Week: start.AddDate(0, 0, 7*i).Format("2006-01-02"), Weeks: make([]*float64, 3)}
	}
	still := make([][3]int, n)
	for _, a := range list {
		if a.signed.Before(start) {
			continue
		}
		i := int(monday(a.signed).Sub(start).Hours() / (24 * 7))
		if i < 0 || i >= n {
			continue
		}
		out[i].SignedUp++
		if len(a.days) == 0 {
			continue
		}
		out[i].Activated++
		for k, wk := range []int{1, 4, 12} {
			if a.activeIn(a.signed.AddDate(0, 0, 7*wk)) {
				still[i][k]++
			}
		}
	}
	for i := range out {
		for k, wk := range []int{1, 4, 12} {
			wkStart, _ := time.Parse("2006-01-02", out[i].Week)
			if now.Before(wkStart.AddDate(0, 0, 7*wk+7+6)) || out[i].Activated == 0 { // the whole cohort hasn't lived that week yet
				continue
			}
			v := float64(still[i][k]) / float64(out[i].Activated)
			out[i].Weeks[k] = &v
		}
	}
	return out
}

func (g *Gate) retention(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
	ctx := r.Context()
	now := g.now()
	list := g.accounts(r, monday(now).AddDate(0, 0, -7*15))

	// sites: first day with events, and whether they still send after 30 and 90 days
	type site struct {
		first, last string
		days        []string
	}
	sites := map[string]*site{}
	if rows, err := g.DB.QueryContext(ctx, `SELECT dimension, date FROM admin_daily WHERE metric = 'site_events' AND value > 0 ORDER BY date`); err == nil {
		for rows.Next() {
			var id, d string
			if rows.Scan(&id, &d) == nil {
				s := sites[id]
				if s == nil {
					s = &site{first: d}
					sites[id] = s
				}
				s.last = d
				s.days = append(s.days, d)
			}
		}
		rows.Close()
	}
	after := func(days int) (eligible, still int) {
		for _, s := range sites {
			f := parse(s.first + "T00:00:00Z")
			if now.Sub(f) < time.Duration(days)*24*time.Hour {
				continue
			}
			eligible++
			if s.last >= f.AddDate(0, 0, days).Format("2006-01-02") {
				still++
			}
		}
		return
	}
	e30, s30 := after(30)
	e90, s90 := after(90)

	// silent: events in the 7 days before last, none in the last 7
	thisWeek, lastWeek := now.AddDate(0, 0, -6).Format("2006-01-02"), now.AddDate(0, 0, -13).Format("2006-01-02")
	type silent struct {
		Name string `json:"name"`
		Team string `json:"team"`
		Last string `json:"last"`
	}
	silents := []silent{}
	for id, s := range sites {
		if s.last >= lastWeek && s.last < thisWeek {
			var x silent
			if g.DB.QueryRowContext(ctx, `SELECT p.name, coalesce(o.name, '') FROM projects p LEFT JOIN organisations o ON o.id = p.organisation_id WHERE CAST(p.id AS TEXT) = ? AND `+realProjects, id).Scan(&x.Name, &x.Team) == nil {
				x.Last = s.last
				silents = append(silents, x)
			}
		}
	}
	sort.Slice(silents, func(i, j int) bool { return silents[i].Last > silents[j].Last })

	// feature adoption among teams whose sites sent events in the last 30 days
	from30 := now.AddDate(0, 0, -29).Format("2006-01-02")
	activeTeams := `SELECT DISTINCT p.organisation_id FROM admin_daily d JOIN projects p ON CAST(p.id AS TEXT) = d.dimension WHERE d.metric = 'site_events' AND d.value > 0 AND d.date >= '` + from30 + `'`
	var teams int
	g.DB.QueryRowContext(ctx, `SELECT count(*) FROM (`+activeTeams+`)`).Scan(&teams)
	type adoption struct {
		Key   string `json:"key"`
		Teams int    `json:"teams"`
	}
	adopt := []adoption{{"analytics", teams}}
	for _, f := range []struct{ key, table string }{{"errors", "issues"}, {"uptime", "monitors"}, {"links", "links"}, {"revenue", "revenue_connections"}, {"flags", "flags"}, {"status_pages", "status_pages"}} {
		var n int
		g.DB.QueryRowContext(ctx, `SELECT count(DISTINCT p.organisation_id) FROM `+f.table+` x JOIN projects p ON p.id = x.project_id WHERE p.organisation_id IN (`+activeTeams+`)`).Scan(&n)
		adopt = append(adopt, adoption{f.key, n})
	}
	var replays int
	g.DB.QueryRowContext(ctx, `SELECT count(DISTINCT p.organisation_id) FROM site_usage su JOIN projects p ON p.id = su.project_id WHERE su.feature = 'replays' AND su.used > 0 AND p.organisation_id IN (`+activeTeams+`)`).Scan(&replays)
	adopt = append(adopt, adoption{"replays", replays})
	sort.SliceStable(adopt[1:], func(i, j int) bool { return adopt[1+i].Teams > adopt[1+j].Teams })

	send(w, map[string]any{
		"cohorts":      cohorts(list, now, 12),
		"sites":        map[string]int{"eligible_30": e30, "still_30": s30, "eligible_90": e90, "still_90": s90},
		"active_teams": teams, "adoption": adopt, "silent": silents,
	})
}

func (g *Gate) review(w http.ResponseWriter, r *http.Request, _ *auth.Who) {
	ctx := r.Context()
	now := g.now()
	wk := monday(now)
	if now.Sub(wk) < 24*time.Hour { // on Monday, review the week that just ended
		wk = wk.AddDate(0, 0, -7)
	}
	a, b, c := wk.AddDate(0, 0, -7).Format("2006-01-02"), wk.Format("2006-01-02"), wk.AddDate(0, 0, 7).Format("2006-01-02")
	sum := func(metric, from, to string) float64 {
		var v float64
		g.DB.QueryRowContext(ctx, `SELECT coalesce(sum(value), 0) FROM admin_daily WHERE metric = ? AND date >= ? AND date < ?`, metric, from, to).Scan(&v)
		return v
	}
	pairOf := func(m string) pair { return pair{sum(m, b, c), sum(m, a, b)} }
	nums := map[string]pair{}
	for _, m := range []string{"signups", "sites_added", "installed", "events", "rejected", "signins_failed"} {
		nums[m] = pairOf(m)
	}
	// the newest cohort to have lived its week 1, and its activation
	list := g.accounts(r, wk.AddDate(0, 0, -7*13))
	cs := cohorts(list, now, 13)
	var latest *cohort
	for i := len(cs) - 1; i >= 0; i-- {
		if cs[i].Weeks[0] != nil {
			latest = &cs[i]
			break
		}
	}
	// top sites this week
	type top struct {
		Name   string  `json:"name"`
		Events float64 `json:"events"`
	}
	tops := []top{}
	if rows, err := g.DB.QueryContext(ctx, `SELECT p.name, sum(d.value) FROM admin_daily d JOIN projects p ON CAST(p.id AS TEXT) = d.dimension
		WHERE d.metric = 'site_events' AND d.date >= ? AND d.date < ? GROUP BY p.id ORDER BY 2 DESC LIMIT 5`, b, c); err == nil {
		for rows.Next() {
			var t top
			if rows.Scan(&t.Name, &t.Events) == nil {
				tops = append(tops, t)
			}
		}
		rows.Close()
	}
	// cost per million events this month
	month := now.Format("2006-01")
	var cost, events float64
	g.DB.QueryRowContext(ctx, `SELECT coalesce(sum(amount_usd), 0) FROM admin_costs WHERE month = ? AND line <> 'credits'`, month).Scan(&cost)
	g.DB.QueryRowContext(ctx, `SELECT coalesce(sum(value), 0) FROM admin_daily WHERE metric = 'events' AND substr(date, 1, 7) = ?`, month).Scan(&events)
	var perM *float64
	if cost > 0 && events > 0 {
		v := cost / (events / 1e6)
		perM = &v
	}
	// alerts that started in the week
	type fired struct {
		Level string `json:"level"`
		Title string `json:"title"`
		At    string `json:"at"`
		Open  bool   `json:"open"`
	}
	alerts := []fired{}
	if rows, err := g.DB.QueryContext(ctx, `SELECT level, title, first_at, cleared_at IS NULL FROM admin_alerts WHERE first_at >= ? AND first_at < ? ORDER BY first_at DESC`, b, c); err == nil {
		for rows.Next() {
			var f fired
			if rows.Scan(&f.Level, &f.Title, &f.At, &f.Open) == nil {
				alerts = append(alerts, f)
			}
		}
		rows.Close()
	}
	// the decision log, and the numbers no decision has used in a month (once the log is a month old)
	type decision struct {
		Date     string `json:"date"`
		Metric   string `json:"metric"`
		Decision string `json:"decision"`
	}
	decisions := []decision{}
	used := map[string]bool{}
	var oldest string
	if rows, err := g.DB.QueryContext(ctx, `SELECT date, metric, decision FROM admin_decisions ORDER BY created_at DESC LIMIT 200`); err == nil {
		for rows.Next() {
			var d decision
			if rows.Scan(&d.Date, &d.Metric, &d.Decision) == nil {
				decisions = append(decisions, d)
				oldest = d.Date
				if d.Date >= now.AddDate(0, 0, -30).Format("2006-01-02") {
					used[d.Metric] = true
				}
			}
		}
		rows.Close()
	}
	unused := []string{}
	if oldest != "" && oldest <= now.AddDate(0, 0, -30).Format("2006-01-02") {
		for _, m := range ReviewMetrics {
			if m != "other" && !used[m] {
				unused = append(unused, m)
			}
		}
	}
	thisWeek := false
	for _, d := range decisions {
		thisWeek = thisWeek || d.Date >= monday(now).Format("2006-01-02")
	}
	send(w, map[string]any{
		"week": b, "numbers": nums, "cohort": latest, "top_sites": tops,
		"cost_per_million": perM, "alerts": alerts,
		"decisions": decisions, "metrics": ReviewMetrics, "unused": unused, "decided_this_week": thisWeek,
	})
}
