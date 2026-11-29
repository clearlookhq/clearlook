package quota

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/notify"
)

// Features metered per site and month.
const (
	Events  = "events"  // product events: custom events, identify, page views of a hosted site, link clicks, logs
	Errors  = "errors"  // error events
	Replays = "replays" // recordings started
)

var featureWords = map[string]struct{ one, many string }{
	Events:  {"event", "product events"},
	Errors:  {"error", "errors"},
	Replays: {"replay", "replays"},
}

// Mode is what a site's feature does with what arrives.
type Mode int

const (
	Store  Mode = iota // under the cap: kept in full
	Totals             // over the cap, within 7 days: counted per day, not stored
	Paused             // 7 days over: turned away until the month ends
)

// Upsell is the one line every cap message ends with (PRD 7.2).
const Upsell = "Use your own Cloudflare or self-host for unlimited."

func (l Limits) capOf(feature string) int {
	switch feature {
	case Events:
		return l.EventsMonth
	case Errors:
		return l.ErrorsMonth
	case Replays:
		return l.ReplaysMonth
	}
	return 0
}

type meterKey struct {
	pid     int64
	feature string
}

type totalKey struct {
	meterKey
	day, name string
}

// Meter counts each site's use per feature and month, and says what to do with what arrives.
type Meter struct {
	DB      *sql.DB
	Mail    notify.SMTP
	BaseURL string
	// AllowMail spends one alert email from the day's budget (nil = always)
	AllowMail func(ctx context.Context) bool
	now       func() time.Time

	mu      sync.Mutex
	pending map[meterKey]int64
	totals  map[totalKey]int64
	modes   map[meterKey]Mode // this month's sites over a cap
	orgOf   map[int64]int64
}

func (m *Meter) clock() time.Time {
	if m.now != nil {
		return m.now()
	}
	return time.Now().UTC()
}

func month(t time.Time) string { return t.UTC().Format("2006-01") }
func ts(t time.Time) string    { return t.UTC().Format(time.RFC3339Nano) }

func (m *Meter) team(ctx context.Context, projectID int64) int64 {
	m.mu.Lock()
	oid, ok := m.orgOf[projectID]
	m.mu.Unlock()
	if ok {
		return oid
	}
	m.DB.QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, projectID).Scan(&oid)
	m.mu.Lock()
	if m.orgOf == nil {
		m.orgOf = map[int64]int64{}
	}
	m.orgOf[projectID] = oid
	m.mu.Unlock()
	return oid
}

// Mode says what to do with a site's feature right now.
func (m *Meter) Mode(_ context.Context, projectID int64, feature string) Mode {
	if m == nil || !Enabled {
		return Store
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.modes[meterKey{projectID, feature}]
}

// Allow is false once a site's feature is paused.
func (m *Meter) Allow(ctx context.Context, projectID int64, feature string) bool {
	return m.Mode(ctx, projectID, feature) != Paused
}

// Add counts n stored items.
func (m *Meter) Add(_ context.Context, projectID int64, feature string, n int) {
	if m == nil || !Enabled || n <= 0 || projectID == 0 {
		return
	}
	m.mu.Lock()
	if m.pending == nil {
		m.pending = map[meterKey]int64{}
	}
	m.pending[meterKey{projectID, feature}] += int64(n)
	m.mu.Unlock()
}

// Count adds n to the day's totals for a site over its cap (name: the event name, or "").
func (m *Meter) Count(_ context.Context, projectID int64, feature, name string, n int) {
	if m == nil || !Enabled || n <= 0 || projectID == 0 {
		return
	}
	if len(name) > 200 {
		name = name[:200]
	}
	m.mu.Lock()
	if m.totals == nil {
		m.totals = map[totalKey]int64{}
	}
	m.totals[totalKey{meterKey{projectID, feature}, m.clock().Format("2006-01-02"), name}] += int64(n)
	m.mu.Unlock()
}

// Run writes the counts every 10 seconds and moves sites through warn, totals and paused.
func (m *Meter) Run(ctx context.Context) {
	if !Enabled {
		return
	}
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		m.Flush(ctx)
		select {
		case <-ctx.Done():
			m.Flush(context.Background())
			return
		case <-t.C:
		}
	}
}

// Flush writes pending counts and totals, then sends the 80%, 100% and paused emails once each.
func (m *Meter) Flush(ctx context.Context) {
	m.mu.Lock()
	batch, tot := m.pending, m.totals
	m.pending, m.totals = map[meterKey]int64{}, map[totalKey]int64{}
	m.mu.Unlock()
	now := m.clock()
	mon := month(now)
	for k, n := range batch {
		m.DB.ExecContext(ctx, `INSERT INTO site_usage (project_id, feature, month, used) VALUES (?, ?, ?, ?)
			ON CONFLICT (project_id, feature, month) DO UPDATE SET used = used + excluded.used`, k.pid, k.feature, mon, n)
	}
	for k, n := range tot {
		m.DB.ExecContext(ctx, `INSERT INTO site_totals (project_id, feature, day, name, n) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (project_id, feature, day, name) DO UPDATE SET n = n + excluded.n`, k.pid, k.feature, k.day, k.name, n)
	}
	rows, err := m.DB.QueryContext(ctx, `SELECT u.project_id, p.organisation_id, p.name, u.feature, u.used, u.warned_at IS NOT NULL, u.over_at, u.paused_at IS NOT NULL
		FROM site_usage u JOIN projects p ON p.id = u.project_id WHERE u.month = ?`, mon)
	if err != nil {
		return
	}
	type row struct {
		pid, oid       int64
		site, feature  string
		used           int64
		warned, paused bool
		over           sql.NullString
	}
	var list []row
	for rows.Next() {
		var r row
		rows.Scan(&r.pid, &r.oid, &r.site, &r.feature, &r.used, &r.warned, &r.over, &r.paused)
		list = append(list, r)
	}
	rows.Close()
	modes := map[meterKey]Mode{}
	next := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC).Format("2 January")
	for _, r := range list {
		limit := int64(For(ctx, m.DB, r.oid).capOf(r.feature))
		w, ok := featureWords[r.feature]
		if limit <= 0 || !ok {
			continue
		}
		k := meterKey{r.pid, r.feature}
		set := func(col string) {
			m.DB.ExecContext(ctx, `UPDATE site_usage SET `+col+` = coalesce(`+col+`, ?) WHERE project_id = ? AND feature = ? AND month = ?`, ts(now), r.pid, r.feature, mon)
		}
		rowsOf := []mailtpl.Row{{Label: "Site", Value: r.site}, {Label: "This month", Value: comma(r.used) + " " + w.many}, {Label: "Free cap", Value: comma(limit)}}
		switch {
		case r.used >= limit && !r.over.Valid:
			set("over_at")
			set("warned_at")
			r.over = sql.NullString{String: ts(now), Valid: true}
			until := now.Add(grace).Format("2 January")
			m.tell(ctx, r.oid, fmt.Sprintf("%s reached its free %s cap", r.site, w.one), mailtpl.Email{Preheader: "We keep counting totals for 7 days.", Label: "Your limits",
				Title: fmt.Sprintf("%s reached this month's %s cap", r.site, w.one), Art: "hourglass",
				Body:   []string{fmt.Sprintf("Until %s we keep counting daily totals of %s, without the detail. After that, %s pause for this site until %s. Nothing stored is deleted.", until, w.many, w.many, next)},
				Rows:   append(rowsOf, mailtpl.Row{Label: "Totals until", Value: until}),
				Button: &mailtpl.Button{Label: "See your usage", URL: m.BaseURL},
				After:  []string{Upsell}})
		case r.used >= limit*8/10 && !r.warned:
			set("warned_at")
			m.tell(ctx, r.oid, fmt.Sprintf("%s has used 80%% of its free %s", r.site, w.many), mailtpl.Email{Preheader: "Nothing changes yet.", Label: "Your limits",
				Title: fmt.Sprintf("%s has used 80%% of this month's %s", r.site, w.many), Art: "kpi",
				Body:   []string{"Nothing changes yet. At the cap we keep counting daily totals for 7 days, then pause until the month ends."},
				Rows:   rowsOf,
				Button: &mailtpl.Button{Label: "See your usage", URL: m.BaseURL},
				After:  []string{Upsell}})
		}
		if !r.over.Valid {
			continue
		}
		modes[k] = Totals
		if at, err := time.Parse(time.RFC3339Nano, r.over.String); err == nil && now.Sub(at) >= grace {
			modes[k] = Paused
			if !r.paused {
				set("paused_at")
				m.tell(ctx, r.oid, fmt.Sprintf("%s: %s are paused until %s", r.site, w.many, next), mailtpl.Email{Preheader: "Everything already stored stays.", Label: "Your limits",
					Title: fmt.Sprintf("%s are paused for %s until %s", capFirst(w.many), r.site, next), Art: "lock",
					Body:   []string{"The 7 days of totals ended, so new " + w.many + " are turned away for this site until the month ends. Everything already stored stays, and your dashboards still work."},
					Button: &mailtpl.Button{Label: "Open Clearlook", URL: m.BaseURL},
					After:  []string{Upsell}})
				slog.Info("audit", "action", "site_cap_paused", "project_id", r.pid, "feature", r.feature)
			}
		}
	}
	m.mu.Lock()
	m.modes = modes
	m.mu.Unlock()
}

func capFirst(s string) string {
	if s == "" {
		return s
	}
	return string(s[0]-32) + s[1:]
}

// tell emails the team's owners and admins.
func (m *Meter) tell(ctx context.Context, oid int64, subject string, e mailtpl.Email) {
	html, text := mailtpl.Render(m.BaseURL, e)
	rows, err := m.DB.QueryContext(ctx, `SELECT u.email FROM memberships ms JOIN users u ON u.id = ms.user_id JOIN roles r ON r.id = ms.role_id
		WHERE ms.organisation_id = ? AND r.name IN ('owner','admin')`, oid)
	if err != nil {
		return
	}
	var to []string
	for rows.Next() {
		var e string
		rows.Scan(&e)
		to = append(to, e)
	}
	rows.Close()
	if len(to) == 0 || m.Mail.URL == "" {
		return
	}
	if m.AllowMail != nil && !m.AllowMail(ctx) {
		slog.Warn("quota email skipped: the day's email budget is spent", "organisation_id", oid)
		return
	}
	if _, err := notify.SendMail(ctx, m.Mail, to, subject, text, html, nil); err != nil {
		slog.Warn("quota email", "err", err)
	}
}

/* ── what the app shows ── */

// FeatureUsage is one site's month so far for one feature.
type FeatureUsage struct {
	Feature string `json:"feature"`
	Used    int64  `json:"used"`
	Cap     int    `json:"cap"`
	State   string `json:"state"`           // ok | warn | totals | paused
	Until   string `json:"until,omitempty"` // totals: when the pause starts; paused: when the month resets
}

// SiteUsage is one site's caps.
type SiteUsage struct {
	ProjectID int64          `json:"project_id"`
	Name      string         `json:"name"`
	DataMode  string         `json:"data_mode"` // hosted | cloudflare
	Features  []FeatureUsage `json:"features"`
	Monitors  [2]int         `json:"monitors"` // used, cap
}

// Usage is a team's month so far, for the banner and the usage screen.
type Usage struct {
	Shared bool              `json:"shared"`
	Month  string            `json:"month"`
	State  string            `json:"state"` // the worst of any site: ok | warn | totals | paused
	Sites  []SiteUsage       `json:"sites"`
	Counts map[string][2]int `json:"counts"` // team kinds → used, limit
	Upsell string            `json:"upsell"`
}

var stateRank = map[string]int{"ok": 0, "warn": 1, "totals": 2, "paused": 3}

// UsageOf reads a team's usage (pending counts included).
func (m *Meter) UsageOf(ctx context.Context, oid int64) Usage {
	now := m.clock()
	u := Usage{Shared: Enabled, Month: month(now), State: "ok", Sites: []SiteUsage{}, Counts: map[string][2]int{}, Upsell: Upsell}
	if !Enabled {
		return u
	}
	l := For(ctx, m.DB, oid)
	rows, err := m.DB.QueryContext(ctx, `SELECT id, name, data_mode FROM projects WHERE organisation_id = ? ORDER BY id`, oid)
	if err != nil {
		return u
	}
	for rows.Next() {
		var s SiteUsage
		rows.Scan(&s.ProjectID, &s.Name, &s.DataMode)
		u.Sites = append(u.Sites, s)
	}
	rows.Close()
	resets := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	for i := range u.Sites {
		s := &u.Sites[i]
		for _, f := range []string{Events, Errors, Replays} {
			fu := FeatureUsage{Feature: f, Cap: l.capOf(f), State: "ok"}
			var over, paused sql.NullString
			m.DB.QueryRowContext(ctx, `SELECT used, over_at, paused_at FROM site_usage WHERE project_id = ? AND feature = ? AND month = ?`, s.ProjectID, f, u.Month).Scan(&fu.Used, &over, &paused)
			m.mu.Lock()
			fu.Used += m.pending[meterKey{s.ProjectID, f}]
			m.mu.Unlock()
			switch {
			case paused.Valid:
				fu.State, fu.Until = "paused", ts(resets)
			case over.Valid:
				fu.State = "totals"
				if at, err := time.Parse(time.RFC3339Nano, over.String); err == nil {
					fu.Until = ts(at.Add(grace))
				}
			case fu.Cap > 0 && fu.Used >= int64(fu.Cap)*8/10:
				fu.State = "warn"
			}
			if stateRank[fu.State] > stateRank[u.State] {
				u.State = fu.State
			}
			s.Features = append(s.Features, fu)
		}
		var n int
		m.DB.QueryRowContext(ctx, siteCounts["monitors"].sql, s.ProjectID).Scan(&n)
		s.Monitors = [2]int{n, l.Monitors}
	}
	kinds := make([]string, 0, len(counts))
	for k := range counts {
		kinds = append(kinds, k)
	}
	sort.Strings(kinds)
	for _, kind := range kinds {
		var n int
		m.DB.QueryRowContext(ctx, counts[kind].sql, oid).Scan(&n)
		u.Counts[kind] = [2]int{n, l.of(kind)}
	}
	return u
}

// PublicCaps are the free caps as the public limits page shows them: the defaults, not grants.
type PublicCaps struct {
	Shared         bool   `json:"shared"`
	EventsMonth    int    `json:"events_month"`
	DetailDays     int    `json:"detail_days"`
	TotalsMonths   int    `json:"totals_months"`
	ReplaysMonth   int    `json:"replays_month"`
	ReplayDays     int    `json:"replay_days"`
	ErrorsMonth    int    `json:"errors_month"`
	Monitors       int    `json:"monitors"`
	MonitorMinutes int    `json:"monitor_minutes"`
	Experiments    int    `json:"experiments"`
	ResultsHours   int    `json:"results_hours"`
	Flags          string `json:"flags"`
	AI             string `json:"ai"`
	Sites          int    `json:"sites"`
	WarnPct        int    `json:"warn_pct"`
	TotalsDays     int    `json:"totals_days"`
	Upsell         string `json:"upsell"`
}

// Public is what /v1/limits answers.
func Public() PublicCaps {
	d := Defaults
	return PublicCaps{Shared: Enabled, EventsMonth: d.EventsMonth, DetailDays: 30, TotalsMonths: 13, ReplaysMonth: d.ReplaysMonth, ReplayDays: 14,
		ErrorsMonth: d.ErrorsMonth, Monitors: d.Monitors, MonitorMinutes: d.MonitorMinS / 60, Experiments: d.Experiments, ResultsHours: 6,
		Flags: "unlimited", AI: "your own key", Sites: d.Projects, WarnPct: 80, TotalsDays: 7, Upsell: Upsell}
}
