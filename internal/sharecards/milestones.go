package sharecards

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * ROUND NUMBERS WORTH A CARD (SC-10)
 *
 *   each night   after midnight in the site's time zone, its totals up to midnight are held
 *                against the list: visitors, each goal, sales, countries, AI visits
 *   once         a round number is written down the first time and never found again
 *   quiet        what a site had passed before we began to look is kept, not announced; of two
 *                passed in one night only the bigger is
 *   7 days       it asks for a card on the Web page and in the weekly email, then stops
 * ───────────────────────────────────────────────────────── */

const promptDays = 7

type Milestone struct {
	Metric   string  `json:"metric"`
	Value    float64 `json:"value"`
	Currency string  `json:"currency,omitempty"`
	Text     string  `json:"text"`
	Money    bool    `json:"money,omitempty"`
	FoundAt  string  `json:"found_at"`
}

// RunMilestones looks every half hour for sites whose day has turned
func (s *Service) RunMilestones(ctx context.Context) {
	t := time.NewTicker(30 * time.Minute)
	defer t.Stop()
	for {
		s.LookForMilestones(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) LookForMilestones(ctx context.Context) {
	s.ready()
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id, p.timezone, coalesce(r.day, '') FROM projects p LEFT JOIN share_milestone_runs r ON r.project_id = p.id
		WHERE json_extract(p.settings, '$.demo') IS NULL AND coalesce(json_extract(p.settings, '$.share_cards_off'), 0) = 0`)
	if err != nil {
		slog.Warn("milestones", "err", err)
		return
	}
	type due struct {
		id  int64
		day string
	}
	var list []due
	for rows.Next() {
		var d due
		var tz, last string
		if rows.Scan(&d.id, &tz, &last) != nil {
			continue
		}
		loc := loadZone(tz)
		if loc == nil {
			loc = time.UTC
		}
		if d.day = s.now().In(loc).Format("2006-01-02"); d.day != last {
			list = append(list, d)
		}
	}
	rows.Close()
	for _, d := range list {
		if err := s.lookAt(ctx, d.id); err != nil {
			slog.Warn("milestones", "project_id", d.id, "err", err)
			continue // its day isn't written down, so the next round tries again
		}
		s.DB.ExecContext(ctx, `INSERT INTO share_milestone_runs (project_id, day) VALUES (?, ?) ON CONFLICT (project_id) DO UPDATE SET day = excluded.day`, d.id, d.day)
		select { // the server has other work
		case <-ctx.Done():
			return
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func (s *Service) lookAt(ctx context.Context, id int64) error {
	p, err := s.project(ctx, id)
	if err != nil {
		return err
	}
	first, ok := s.began(ctx, id, "visitors")
	now := s.now()
	today, before := midnight(now, p.loc, 0), midnight(now, p.loc, -1)
	if _, sales := s.began(ctx, id, "revenue"); !ok && !sales {
		return nil
	}
	var seen int
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM share_milestone_runs WHERE project_id = ?`, id).Scan(&seen)

	r := &reader{s: s, p: p, w: &words{lang: "en"}}
	metrics := []string{"visitors", "countries", "ai"}
	for _, g := range p.goals {
		if safeName(g.Name) != "" {
			metrics = append(metrics, "goal:"+g.ID)
		}
	}
	if start, sales := s.began(ctx, id, "revenue"); sales && start.Before(today) {
		rep, err := s.Revenue(ctx, id, "day", "", now.Add(-time.Minute), now, p.loc)
		if err != nil {
			return err
		}
		r.cur = rep.Currency
		metrics = append(metrics, "payments", "revenue")
	}
	for _, m := range metrics {
		start, ok := s.began(ctx, id, m)
		if !ok || !start.Before(today) {
			continue
		}
		// single events go after a while: a total of what is left is not the total
		if rawOnly(m) && midnight(start, p.loc, 0).After(midnight(first, p.loc, 0)) {
			continue
		}
		from := midnight(start, p.loc, 0)
		total, err := r.value(ctx, m, from, today)
		if err != nil {
			return err
		}
		was := -1.0
		if seen == 0 && from.Before(before) { // the first look: what it had by the day before is old news
			if was, err = r.value(ctx, m, from, before); err != nil {
				return err
			}
		}
		marks := milestones(m, r.cur)
		if m == "payments" { // after the first sale, the money tells it
			marks = marks[:1]
		}
		top := 0.0
		for _, v := range marks {
			if v <= total {
				top = v
			}
		}
		for _, v := range marks {
			if v > total {
				break
			}
			cur := ""
			if m == "revenue" {
				cur = r.cur
			}
			if _, err := s.DB.ExecContext(ctx, `INSERT OR IGNORE INTO share_milestones (project_id, metric, value, currency, found_at, quiet) VALUES (?,?,?,?,?,?)`,
				id, m, v, cur, now.UTC().Format(time.RFC3339), v < top || v <= was); err != nil {
				return err
			}
		}
	}
	return nil
}

// Milestones are a site's newest round numbers that still ask for a card, the latest first
func (s *Service) Milestones(ctx context.Context, id int64) []Milestone {
	out := []Milestone{}
	p, err := s.project(ctx, id)
	if err != nil || p.off {
		return out
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT metric, value, currency, found_at FROM share_milestones WHERE project_id = ? AND quiet = 0 AND closed_at IS NULL AND found_at >= ? ORDER BY substr(found_at, 1, 10) DESC,
		CASE metric WHEN 'payments' THEN 0 WHEN 'revenue' THEN 1 WHEN 'visitors' THEN 2 WHEN 'countries' THEN 4 WHEN 'ai' THEN 5 ELSE 3 END, value DESC`,
		id, s.now().UTC().AddDate(0, 0, -promptDays).Format(time.RFC3339))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var m Milestone
		if rows.Scan(&m.Metric, &m.Value, &m.Currency, &m.FoundAt) != nil {
			continue
		}
		if m.Text = p.passed(m); m.Text != "" {
			m.Money = m.Metric == "revenue"
			out = append(out, m)
		}
	}
	return out
}

func (p project) passed(m Milestone) string {
	n := commas(m.Value)
	switch m.Metric {
	case "visitors":
		return "You just passed " + n + " visitors"
	case "countries":
		return "People from " + n + " countries have visited"
	case "payments":
		return "You made your first sale"
	case "ai":
		if m.Value == 1 {
			return "An AI assistant sent you its first visitor"
		}
		return "AI assistants have sent you " + n + " visitors"
	case "revenue":
		return "You just passed " + localeOf("en").number(m.Value, unitMoney, m.Currency, Exact) + " in sales"
	}
	for _, g := range p.goals {
		if "goal:"+g.ID == m.Metric {
			if name := safeName(g.Name); name != "" {
				return name + " just passed " + n
			}
		}
	}
	return "" // its goal was deleted
}

func commas(v float64) string {
	s := fmt.Sprintf("%.0f", v)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// Week is what the weekly email says about cards: a button to this week's, and a round number
// passed. An amount of money never goes in an email. Both empty when the site has cards off
func (s *Service) Week(ctx context.Context, id int64) (button, line, lineURL string) {
	p, err := s.project(ctx, id)
	if err != nil || p.off {
		return
	}
	base := fmt.Sprintf("%s/p/%d/web?card=", strings.TrimSuffix(s.BaseURL, "/"), id)
	button = base + "weekly"
	for _, m := range s.Milestones(ctx, id) {
		if !m.Money {
			if m.Metric == "payments" {
				return button, m.Text + ". Make a card?", base + "first_sale"
			}
			return button, m.Text + ". Make a card?", base + "milestone&metric=" + url.QueryEscape(m.Metric)
		}
	}
	return
}

// closeMilestone: its card was made, or the owner put it away. Smaller ones of the same number go with it
func (s *Service) closeMilestone(ctx context.Context, id int64, metric string, value float64) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE share_milestones SET closed_at = ? WHERE project_id = ? AND metric = ? AND value <= ? AND closed_at IS NULL`,
		s.now().UTC().Format(time.RFC3339), id, metric, value)
	return err
}

func (s *Service) mountMilestones(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/share-milestones"
	mux.HandleFunc("GET "+p, guard("viewer", s.admins(func(w http.ResponseWriter, r *http.Request) {
		send(w, 200, map[string]any{"milestones": s.Milestones(r.Context(), pid(r))})
	})))
	mux.HandleFunc("POST "+p+"/close", guard("admin", func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Metric string
			Value  float64
		}
		if json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&b) != nil || b.Metric == "" {
			send(w, 400, problem("invalid_body", "Say which one.", "metric"))
			return
		}
		if err := s.closeMilestone(r.Context(), pid(r), b.Metric, b.Value); err != nil {
			fail(w, err)
			return
		}
		send(w, 200, map[string]bool{"ok": true})
	}))
}

/* ── sign-ups that came from a card (SC-12): counted by card and day, never by person ── */

func (s *Service) SignedUp(ctx context.Context, code string) {
	if code = clean(code); code == "" {
		return
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO share_signups (code, day, n) SELECT code, ?, 1 FROM share_cards WHERE code = ? ON CONFLICT (code, day) DO UPDATE SET n = n + 1`,
		s.now().UTC().Format("2006-01-02"), code); err != nil {
		slog.Warn("share card: sign-up not counted", "err", err)
	}
}

// Report is for Clearlook's own team: how many cards are made, opened, and bring people in
func (s *Service) Report(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	from := s.now().UTC().AddDate(0, 0, -30)
	const real = `json_extract(p.settings, '$.demo') IS NULL AND coalesce(json_extract(p.settings, '$.internal'), 0) = 0`
	var cards, sites, opens, ups, active int
	s.DB.QueryRowContext(ctx, `SELECT count(*), count(DISTINCT c.project_id) FROM share_cards c JOIN projects p ON p.id = c.project_id WHERE c.created_at >= ? AND `+real, from.Format(time.RFC3339Nano)).Scan(&cards, &sites)
	s.DB.QueryRowContext(ctx, `SELECT coalesce(sum(c.views), 0) FROM share_cards c JOIN projects p ON p.id = c.project_id WHERE `+real).Scan(&opens)
	s.DB.QueryRowContext(ctx, `SELECT coalesce(sum(n), 0) FROM share_signups WHERE day >= ?`, from.Format("2006-01-02")).Scan(&ups)
	s.DB.QueryRowContext(ctx, `SELECT count(DISTINCT d.dimension) FROM admin_daily d JOIN projects p ON CAST(p.id AS TEXT) = d.dimension WHERE d.metric = 'site_events' AND d.value > 0 AND d.date >= ? AND `+real, from.Format("2006-01-02")).Scan(&active)
	type one struct {
		Code    string `json:"code"`
		Type    string `json:"type"`
		Site    string `json:"site"`
		Views   int    `json:"views"`
		Signups int    `json:"signups"`
	}
	list := []one{}
	rows, err := s.DB.QueryContext(ctx, `SELECT c.code, c.type, CASE WHEN json_extract(c.options_json, '$.show_site') THEN coalesce(json_extract(c.snapshot_json, '$.site'), '') ELSE '' END, c.views, sum(g.n)
		FROM share_signups g JOIN share_cards c ON c.code = g.code GROUP BY c.code ORDER BY 5 DESC, c.views DESC LIMIT 50`)
	if err == nil {
		for rows.Next() {
			var x one
			if rows.Scan(&x.Code, &x.Type, &x.Site, &x.Views, &x.Signups) == nil {
				list = append(list, x)
			}
		}
		rows.Close()
	}
	send(w, 200, map[string]any{"cards_30d": cards, "sites_30d": sites, "active_sites_30d": active, "opens": opens, "signups_30d": ups, "by_card": list})
}
