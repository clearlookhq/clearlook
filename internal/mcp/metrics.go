package mcp

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/webgoals"
)

/* ─────────────────────────────────────────────────────────
 * Governed metrics (PRD 41.8.1): the numbers people ask about,
 * defined once and answered by the dashboard's own compiler, so
 * the chat answer and the chart cannot disagree. A question these
 * cannot answer gets outside_governed_scope, never a guess.
 * ───────────────────────────────────────────────────────── */

type metric struct {
	Name     string   `json:"name"`
	Unit     string   `json:"unit"`
	Version  int      `json:"version"`
	Says     string   `json:"definition"`
	Synonyms []string `json:"synonyms"`
	Breaks   bool     `json:"breakdowns"` // by channel, page, country…
	web      string   // the dashboard's metric name, for web metrics
	kind     string
	goal     string // conversion of this goal (a goal asked for by name), not the project's first
}

var metricList = []metric{
	{Name: "visitors", Unit: "count", Version: 1, web: "visitors", kind: "web", Breaks: true,
		Says: "Distinct browsers or devices that visited, bots left out. The Visitors number on the Web page.", Synonyms: []string{"users", "people", "unique visitors", "uniques", "audience"}},
	{Name: "sessions", Unit: "count", Version: 1, web: "visits", kind: "web", Breaks: true,
		Says: "Visits: activity from one device with no gap over 30 minutes, bots left out. The Visits number on the Web page.", Synonyms: []string{"visits"}},
	{Name: "pageviews", Unit: "count", Version: 1, web: "pageviews", kind: "web", Breaks: true,
		Says: "$pageview events, bots left out.", Synonyms: []string{"page views", "views", "hits"}},
	{Name: "bounce_rate", Unit: "percent", Version: 1, web: "bounce_rate", kind: "web", Breaks: true,
		Says: "Share of visits with one pageview and no other interaction.", Synonyms: []string{"bounce", "bounces"}},
	{Name: "visit_duration", Unit: "seconds", Version: 1, web: "visit_duration", kind: "web", Breaks: true,
		Says: "Average time from a visit's first to its last event.", Synonyms: []string{"duration", "time on site", "session length", "session duration"}},
	{Name: "views_per_visit", Unit: "count", Version: 1, web: "views_per_visit", kind: "web", Breaks: true,
		Says: "Pageviews divided by visits.", Synonyms: []string{"pages per visit", "pages per session"}},
	{Name: "conversion_rate", Unit: "percent", Version: 1, kind: "conversion",
		Says: "Visitors who completed the project's first goal, divided by visitors. The goal cards on the Web page.", Synonyms: []string{"conversion", "conversions", "goal rate", "cr"}},
	{Name: "revenue", Unit: "currency", Version: 1, kind: "revenue",
		Says: "Sum of the revenue property on goals that carry one, in the project currency.", Synonyms: []string{"sales", "income", "money"}},
	{Name: "errors", Unit: "count", Version: 1, kind: "errors",
		Says: "Error events in production, each repeat in a burst counted.", Synonyms: []string{"exceptions", "crashes", "error count"}},
	{Name: "error_rate", Unit: "percent", Version: 1, kind: "error_rate",
		Says: "Visits with at least one error, divided by visits.", Synonyms: []string{"crash rate", "error percentage"}},
	{Name: "uptime", Unit: "percent", Version: 1, kind: "uptime",
		Says: "Successful checks divided by checks, across every monitor, weighted by checks.", Synonyms: []string{"availability", "up time"}},
	{Name: "link_clicks", Unit: "count", Version: 1, kind: "links",
		Says: "Short-link clicks, bots left out.", Synonyms: []string{"clicks", "link clicks", "short link clicks"}},
}

// findMetricFor is findMetric, then the project's goals by name: "Sign up" is that goal's
// conversion rate, the number on its goal card. The nearest names include the goals.
func (s *Service) findMetricFor(p ProjectRef, word string) (metric, string, []string) {
	m, matched, near := findMetric(word)
	if m.Name != "" {
		return m, matched, near
	}
	w := strings.ToLower(strings.TrimSpace(word))
	for _, suffix := range []string{" conversion rate", " conversions", " conversion", " rate"} {
		w = strings.TrimSuffix(w, suffix)
	}
	goals, _ := webgoals.List(s.Meta, p.id)
	for _, g := range goals {
		if strings.ToLower(strings.TrimSpace(g.Name)) == w {
			c, _, _ := findMetric("conversion_rate")
			c.goal = g.ID
			c.Says = fmt.Sprintf("Visitors who completed the goal %q, divided by visitors. Its goal card on the Web page.", g.Name)
			return c, word, nil
		}
	}
	for i, g := range goals {
		if i == 3 {
			break
		}
		near = append([]string{g.Name}, near...)
	}
	if len(near) > 3 {
		near = near[:3]
	}
	return metric{}, "", near
}

// findMetric matches a word to one metric, and says which word matched
func findMetric(word string) (metric, string, []string) {
	w := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(word, "_", " ")))
	for _, m := range metricList {
		if strings.ReplaceAll(m.Name, "_", " ") == w {
			return m, "", nil
		}
	}
	for _, m := range metricList {
		for _, s := range m.Synonyms {
			if s == w {
				return m, word, nil
			}
		}
	}
	// the nearest names, for the error
	type near struct {
		name string
		d    int
	}
	var all []near
	for _, m := range metricList {
		all = append(all, near{m.Name, distance(w, strings.ReplaceAll(m.Name, "_", " "))})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].d < all[j].d })
	return metric{}, "", []string{all[0].name, all[1].name, all[2].name}
}

func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			c := 1
			if ra[i-1] == rb[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev = cur
	}
	return prev[len(rb)]
}

/* ── answering ───────────────────────────────────────── */

type point struct {
	T     string  `json:"t"`
	Value float64 `json:"value"`
}

type metricAnswer struct {
	Value     *float64 `json:"value"`
	Before    *float64 `json:"previous,omitempty"`
	Series    []point  `json:"series,omitempty"`
	Breakdown []struct {
		Key   string  `json:"key"`
		Value float64 `json:"value"`
	} `json:"-"`
	state   string
	signals map[string]bool
	caveats []string
}

func f64(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	case int:
		return float64(x)
	case interface{ Float64() (float64, error) }:
		f, _ := x.Float64()
		return f
	}
	var f float64
	fmt.Sscan(fmt.Sprint(v), &f)
	return f
}

// webQuery asks the dashboard's compiler (POST /query) as the caller
func (s *Service) webQuery(ctx context.Context, p ProjectRef, spec map[string]any) ([]map[string]any, error) {
	var out struct {
		Results [][]map[string]any `json:"results"`
	}
	if err := s.call(ctx, "POST", fmt.Sprintf("/api/projects/%d/query", p.id), spec, &out); err != nil {
		return nil, err
	}
	if len(out.Results) == 0 {
		return nil, nil
	}
	return out.Results[0], nil
}

func duck(t time.Time) time.Time { return t.UTC() }

// value answers one metric over one window: the total, and the series when granularity is set
func (s *Service) value(ctx context.Context, p ProjectRef, m metric, w Window, granularity string, filters []map[string]string) (metricAnswer, error) {
	a := metricAnswer{state: "ok", signals: map[string]bool{}}
	set := func(v float64) { a.Value = &v }
	switch m.kind {
	case "web":
		spec := map[string]any{"kind": "web_overview", "range": w.queryRange(), "filters": filters}
		rows, err := s.webQuery(ctx, p, spec)
		if err != nil {
			return a, err
		}
		if len(rows) > 0 {
			set(f64(rows[0][m.web]))
		}
		if granularity != "" {
			rows, err := s.webQuery(ctx, p, map[string]any{"kind": "web_series", "metric": m.web, "interval": granularity, "range": w.queryRange(), "filters": filters})
			if err != nil {
				return a, err
			}
			for _, r := range rows {
				a.Series = append(a.Series, point{T: fmt.Sprint(r["t"]), Value: f64(r["value"])})
			}
		}
	case "conversion", "revenue":
		goals, _ := webgoals.List(s.Meta, p.id)
		a.signals["goals"] = len(goals) > 0
		var rev []webgoals.Goal
		for _, g := range goals {
			if g.RevenueProp != "" {
				rev = append(rev, g)
			}
		}
		a.signals["revenue"] = len(rev) > 0
		use := goals
		if m.kind == "revenue" {
			use = rev
		} else if len(goals) > 0 {
			use = goals[:1]
			for _, g := range goals {
				if m.goal != "" && g.ID == m.goal {
					use = []webgoals.Goal{g}
				}
			}
		}
		if len(use) == 0 {
			a.state = "no_data"
			if m.kind == "revenue" {
				a.caveats = append(a.caveats, "No goal carries a revenue property, so there is no revenue to report.")
			} else {
				a.caveats = append(a.caveats, "This project has no goals yet, so there is no conversion to report. Add one on the Web page.")
			}
			return a, nil
		}
		rows, err := s.webQuery(ctx, p, map[string]any{"kind": "web_goals", "goals": use, "range": w.queryRange(), "filters": filters})
		if err != nil {
			return a, err
		}
		if m.kind == "revenue" {
			total := 0.0
			for _, r := range rows {
				total += f64(r["revenue"])
			}
			set(total)
		} else {
			vis, err := s.webQuery(ctx, p, map[string]any{"kind": "web_overview", "range": w.queryRange(), "filters": filters})
			if err != nil {
				return a, err
			}
			den := 0.0
			if len(vis) > 0 {
				den = f64(vis[0]["visitors"])
			}
			if len(rows) > 0 && den > 0 {
				set(float64(int(10000*f64(rows[0]["uniques"])/den+0.5)) / 100)
			} else {
				set(0)
			}
			a.caveats = append(a.caveats, fmt.Sprintf("The goal is %q, the project's first.", use[0].Name))
		}
	case "errors", "error_rate":
		var total float64
		err := s.Events.QueryRowContext(ctx, `SELECT coalesce(sum(occurrences), 0) FROM error_events WHERE project_id = ? AND environment = 'production' AND timestamp >= ? AND timestamp < ?`,
			uint64(p.id), duck(w.from), duck(w.to)).Scan(&total)
		if err != nil {
			return a, err
		}
		if m.kind == "errors" {
			set(total)
			if granularity != "" {
				a.Series, err = s.series(ctx, `SELECT strftime(date_trunc(?, timezone(?, timestamp)), '%Y-%m-%dT%H:%M:%S') AS t, sum(occurrences) AS v FROM error_events
					WHERE project_id = ? AND environment = 'production' AND timestamp >= ? AND timestamp < ? GROUP BY 1 ORDER BY 1`, granularity, p.tz, uint64(p.id), duck(w.from), duck(w.to))
				if err != nil {
					return a, err
				}
			}
			break
		}
		var withErr float64
		s.Events.QueryRowContext(ctx, `SELECT count(DISTINCT session_id) FROM error_events WHERE project_id = ? AND environment = 'production' AND session_id != '' AND timestamp >= ? AND timestamp < ?`,
			uint64(p.id), duck(w.from), duck(w.to)).Scan(&withErr)
		rows, err := s.webQuery(ctx, p, map[string]any{"kind": "web_overview", "range": w.queryRange()})
		if err != nil {
			return a, err
		}
		visits := 0.0
		if len(rows) > 0 {
			visits = f64(rows[0]["visits"])
		}
		if visits == 0 {
			set(0)
		} else {
			set(float64(int(10000*withErr/visits+0.5)) / 100)
		}
		a.caveats = append(a.caveats, "Errors without a session (servers, background jobs) are not in this rate.")
	case "links":
		var total float64
		err := s.Events.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE project_id = ? AND environment = 'production' AND event = '$link_click' AND NOT is_bot AND timestamp >= ? AND timestamp < ?`,
			uint64(p.id), duck(w.from), duck(w.to)).Scan(&total)
		if err != nil {
			return a, err
		}
		set(total)
		if granularity != "" {
			a.Series, err = s.series(ctx, `SELECT strftime(date_trunc(?, timezone(?, timestamp)), '%Y-%m-%dT%H:%M:%S') AS t, count(*) AS v FROM events
				WHERE project_id = ? AND environment = 'production' AND event = '$link_click' AND NOT is_bot AND timestamp >= ? AND timestamp < ? GROUP BY 1 ORDER BY 1`, granularity, p.tz, uint64(p.id), duck(w.from), duck(w.to))
			if err != nil {
				return a, err
			}
		}
	case "uptime":
		mons, err := s.monitors(ctx, p)
		if err != nil {
			return a, err
		}
		a.signals["monitors"] = len(mons) > 0
		if len(mons) == 0 {
			a.state = "no_data"
			a.caveats = append(a.caveats, "No uptime monitors are set up for this project.")
			return a, nil
		}
		up, checks := 0.0, 0.0
		for _, m := range mons {
			for _, d := range m.Days {
				t, err := time.ParseInLocation("2006-01-02", d.Day, time.UTC)
				if err != nil || t.Before(w.from.UTC().Truncate(24*time.Hour)) || !t.Before(w.to.UTC()) {
					continue
				}
				up += d.Uptime * d.Checks
				checks += d.Checks
			}
		}
		if checks == 0 {
			a.state = "empty_window"
			return a, nil
		}
		set(float64(int(100*up/checks+0.5)) / 100)
		a.caveats = append(a.caveats, "Uptime is counted per UTC day, so the first and last day may reach past the window's edges.")
	}
	if a.Value != nil && *a.Value == 0 && a.state == "ok" && m.kind != "uptime" {
		// zero in the window: was there ever any?
		var ever int
		switch m.kind {
		case "errors", "error_rate":
			s.Events.QueryRowContext(ctx, `SELECT count(*) FROM error_events WHERE project_id = ? LIMIT 1`, uint64(p.id)).Scan(&ever)
		case "links":
			s.Events.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE project_id = ? AND event = '$link_click' LIMIT 1`, uint64(p.id)).Scan(&ever)
		default:
			s.Events.QueryRowContext(ctx, `SELECT count(*) FROM events WHERE project_id = ? LIMIT 1`, uint64(p.id)).Scan(&ever)
		}
		if ever == 0 {
			a.state = "no_data"
		} else {
			a.state = "empty_window"
		}
	}
	return a, nil
}

func (s *Service) series(ctx context.Context, q string, args ...any) ([]point, error) {
	rows, err := s.Events.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []point
	for rows.Next() {
		var p point
		if err := rows.Scan(&p.T, &p.Value); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

type monitor struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Type     string  `json:"type"`
	Target   string  `json:"target"`
	Status   string  `json:"status"`
	Since    string  `json:"since"`
	Paused   bool    `json:"paused"`
	LastMS   float64 `json:"last_ms"`
	LastErr  *string `json:"last_error"`
	Cert     *string `json:"cert_expires_at"`
	Domain   *string `json:"domain_expires_at"`
	Uptime90 float64 `json:"uptime_90d"`
	Days     []struct {
		Day    string  `json:"day"`
		Status string  `json:"status"`
		Uptime float64 `json:"uptime"`
		DownS  float64 `json:"down_s"`
		Checks float64 `json:"checks"`
	} `json:"days"`
}

func (s *Service) monitors(ctx context.Context, p ProjectRef) ([]monitor, error) {
	var out struct {
		Monitors []monitor `json:"monitors"`
	}
	err := s.call(ctx, "GET", fmt.Sprintf("/api/projects/%d/monitors", p.id), nil, &out)
	return out.Monitors, err
}

// traffic says how much was left out as bots in the window, and how late events arrive
func (s *Service) traffic(ctx context.Context, p ProjectRef, w Window) (Traffic, Completeness) {
	t := Traffic{ConsentMode: "consent_free"}
	var all, bots float64
	s.Events.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE is_bot) FROM events WHERE project_id = ? AND environment = 'production' AND timestamp >= ? AND timestamp < ?`,
		uint64(p.id), duck(w.from), duck(w.to)).Scan(&all, &bots)
	if all > 0 {
		t.BotsExcludedShare = float64(int(10000*bots/all+0.5)) / 10000
	}
	var lag float64
	// live events only: imports and backfills (sent as historical, stored as ts_status
	// 'imported') arrive now with old timestamps and would read as hours or weeks of lag
	s.Events.QueryRowContext(ctx, `SELECT coalesce(quantile_cont(epoch(received_at) - epoch(timestamp), 0.5), 0) FROM events
		WHERE project_id = ? AND received_at > ? AND coalesce(ts_status, '') <> 'imported'`,
		uint64(p.id), time.Now().UTC().Add(-time.Hour)).Scan(&lag)
	if lag < 0 {
		lag = 0
	}
	var mode string
	s.Meta.QueryRowContext(ctx, `SELECT tracking_mode_default FROM projects WHERE id = ?`, p.id).Scan(&mode)
	switch mode {
	case "identified":
		t.ConsentMode = "identified_after_consent"
	case "mixed":
		t.ConsentMode = "mixed"
	}
	c := Completeness{IngestionLagS: int64(lag)}
	if w.StillFilling {
		c.LateEventsUntil = w.to.Add(10 * time.Minute).UTC().Format(time.RFC3339)
	}
	return t, c
}
