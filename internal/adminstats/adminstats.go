// Package adminstats keeps the numbers /admin shows (admin spec AD-2), so its pages read a few
// small rows instead of scanning anything on page load.
//
//	admin_daily    one row per day, metric and dimension; the last 2 days are recomputed every
//	               hour (today keeps moving), and the first run fills the last 90 days
//	admin_minute   one row per minute and metric for the server's own health; kept 7 days
//	totals only    counts across the install: never a visitor, a page or anything a customer's
//	               visitors sent
//	left out       the install's owners, sample data, test addresses and the internal project
//
// Daily metrics:
//
//	signups              accounts that confirmed their email that day (dimension: how they first signed in)
//	sites_added          sites made that day (dimension: script or cloudflare)
//	active_sites         sites that sent at least one event that day (event store, bots left out)
//	active_accounts      accounts with a session in use that day (from today on; sessions keep only their latest use)
//	installed            sites that got their first event that day (from the funnel job, AD-0)
//	events               events all sites sent that day (event store, bots left out)
//	*_month              this month so far, from the monthly counters: events_month, errors_month, replays_month
//	signins_failed       failed sign-in attempts that day
package adminstats

import (
	"context"
	"database/sql"
	"log/slog"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"strconv"
	"strings"
	"time"
)

type Service struct {
	DB *sql.DB
	// Events is the event store: daily events and active sites are counted there (one grouped query
	// over the days being refreshed); nil leaves them out
	Events *sql.DB
	// Sample adds machine numbers to each minute (memory available, disk free…); nil = Go's own only
	Sample func() map[string]float64
	Now    func() time.Time
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Run keeps both tables up to date until ctx ends: a sample every minute, the days every hour.
func (s *Service) Run(ctx context.Context) {
	if err := s.Minute(ctx); err != nil {
		slog.Warn("adminstats: minute", "err", err)
	}
	if err := s.Days(ctx, 90); err != nil {
		slog.Warn("adminstats: first fill", "err", err)
	}
	minute := time.NewTicker(time.Minute)
	hour := time.NewTicker(time.Hour)
	defer minute.Stop()
	defer hour.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-minute.C:
			if err := s.Minute(ctx); err != nil {
				slog.Warn("adminstats: minute", "err", err)
			}
		case <-hour.C:
			if err := s.Days(ctx, 2); err != nil {
				slog.Warn("adminstats: days", "err", err)
			}
		}
	}
}

const realUsers = `u.is_instance_admin = 0 AND u.email NOT LIKE '%@example.com' AND u.email NOT LIKE '%@example.test'`
const realProjects = `json_extract(p.settings, '$.demo') IS NULL AND coalesce(json_extract(p.settings, '$.internal'), 0) = 0`

// each daily metric: SQL that returns (dimension, value) for the day given as ?1 (YYYY-MM-DD)
var daily = []struct{ metric, sql string }{
	{"signups", `SELECT coalesce((SELECT method FROM sessions WHERE user_id = u.id ORDER BY created_at LIMIT 1), 'unknown'), count(*)
		FROM users u WHERE substr(u.email_verified_at, 1, 10) = ?1 AND ` + realUsers + ` GROUP BY 1`},
	{"sites_added", `SELECT CASE WHEN EXISTS (SELECT 1 FROM project_collectors c WHERE c.project_id = p.id) THEN 'cloudflare' ELSE 'script' END, count(*)
		FROM projects p WHERE substr(p.created_at, 1, 10) = ?1 AND ` + realProjects + ` GROUP BY 1`},
	{"installed", `SELECT '', count(*) FROM selftrack_seen WHERE kind = 'installed' AND substr(at, 1, 10) = ?1`},
	{"signins_failed", `SELECT '', count(*) FROM login_attempts WHERE ok = 0 AND substr(at, 1, 10) = ?1`},
	// what capture turned away, by reason (from the minute samples), API requests, and AI app calls by tool
	{"rejected", `SELECT substr(metric, 10), sum(value) FROM admin_minute WHERE metric LIKE 'rejected_%' AND substr(time, 1, 10) = ?1 GROUP BY 1`},
	{"mail", `SELECT substr(metric, 6), sum(value) FROM admin_minute WHERE metric LIKE 'mail_%' AND substr(time, 1, 10) = ?1 GROUP BY 1`},
	{"api_requests", `SELECT '', coalesce(sum(value), 0) FROM admin_minute WHERE metric = 'requests_api' AND substr(time, 1, 10) = ?1`},
	{"ai_calls", `SELECT tool, count(*) FROM mcp_calls WHERE substr(at, 1, 10) = ?1 GROUP BY tool`},
	// the data folder at the end of the day (the last minute sample), so disk growth is known past 7 days
	{"data_bytes", `SELECT '', value FROM admin_minute WHERE metric = 'data_bytes' AND substr(time, 1, 10) = ?1 ORDER BY time DESC LIMIT 1`},
}

// today only: who is active right now can't be rebuilt for past days
var todayOnly = []struct{ metric, sql string }{
	{"active_accounts", `SELECT '', count(DISTINCT s.user_id) FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE substr(s.last_seen_at, 1, 10) = ?1 AND s.revoked_at IS NULL AND ` + realUsers},
	{"events_month", `SELECT '', coalesce(sum(su.used), 0) FROM site_usage su JOIN projects p ON p.id = su.project_id WHERE su.feature = 'events' AND su.month = substr(?1, 1, 7) AND ` + realProjects},
	{"errors_month", `SELECT '', coalesce(sum(su.used), 0) FROM site_usage su JOIN projects p ON p.id = su.project_id WHERE su.feature = 'errors' AND su.month = substr(?1, 1, 7) AND ` + realProjects},
	{"replays_month", `SELECT '', coalesce(sum(su.used), 0) FROM site_usage su JOIN projects p ON p.id = su.project_id WHERE su.feature = 'replays' AND su.month = substr(?1, 1, 7) AND ` + realProjects},
}

// Days recomputes the last n days (today included).
func (s *Service) Days(ctx context.Context, n int) error {
	today := s.now().Format("2006-01-02")
	if err := s.eventDays(ctx, n); err != nil {
		slog.Warn("adminstats: event days", "err", err)
	}
	for i := n - 1; i >= 0; i-- {
		day := s.now().AddDate(0, 0, -i).Format("2006-01-02")
		list := daily
		if day == today {
			list = append(append([]struct{ metric, sql string }{}, daily...), todayOnly...)
		}
		if err := s.day(ctx, day, list); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) day(ctx context.Context, day string, list []struct{ metric, sql string }) error {
	type row struct {
		metric, dim string
		v           float64
	}
	var rows []row
	for _, m := range list {
		rs, err := s.DB.QueryContext(ctx, m.sql, day)
		if err != nil {
			return err
		}
		got := false
		for rs.Next() {
			var dim string
			var v float64
			if rs.Scan(&dim, &v) == nil {
				rows = append(rows, row{m.metric, dim, v})
				got = true
			}
		}
		rs.Close()
		if !got {
			rows = append(rows, row{m.metric, "", 0})
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// a day's rows are replaced whole, so a dimension that went to zero disappears
	for _, m := range list {
		tx.ExecContext(ctx, `DELETE FROM admin_daily WHERE date = ? AND metric = ?`, day, m.metric)
	}
	for _, r := range rows {
		if _, err := tx.ExecContext(ctx, `INSERT INTO admin_daily (date, metric, dimension, value) VALUES (?, ?, ?, ?)`, day, r.metric, r.dim, r.v); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Minute writes one sample of the server's own health and drops samples older than 7 days.
func (s *Service) Minute(ctx context.Context) error {
	t := s.now().Truncate(time.Minute).Format(time.RFC3339)
	vals := goStats()
	if s.Sample != nil {
		for k, v := range s.Sample() {
			vals[k] = v
		}
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range vals {
		tx.ExecContext(ctx, `INSERT OR REPLACE INTO admin_minute (time, metric, value) VALUES (?, ?, ?)`, t, k, v)
	}
	tx.ExecContext(ctx, `DELETE FROM admin_minute WHERE time < ?`, s.now().Add(-7*24*time.Hour).Format(time.RFC3339))
	return tx.Commit()
}

// goStats: what the Go runtime itself says (its memory estimate is total minus released, Go issue 67120)
func goStats() map[string]float64 {
	ss := []metrics.Sample{
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
		{Name: "/gc/heap/goal:bytes"},
		{Name: "/sched/goroutines:goroutines"},
	}
	metrics.Read(ss)
	v := func(i int) float64 {
		if ss[i].Value.Kind() == metrics.KindUint64 {
			return float64(ss[i].Value.Uint64())
		}
		return 0
	}
	return map[string]float64{
		"go_memory_bytes": v(0) - v(1),
		"go_heap_goal":    v(2),
		"goroutines":      v(3),
		"go_memory_limit": float64(debugLimit()),
		"cpus":            float64(runtime.NumCPU()),
	}
}

// debugLimit is the soft memory limit the server runs with (GOMEMLIMIT); math.MaxInt64 when none
func debugLimit() int64 { return debug.SetMemoryLimit(-1) }

// eventDays counts events and active sites per day from the event store, in one grouped query
func (s *Service) eventDays(ctx context.Context, n int) error {
	if s.Events == nil {
		return nil
	}
	// the sites that never count: the sample and our own internal project
	skip := []string{"0"}
	rows, err := s.DB.QueryContext(ctx, `SELECT id FROM projects p WHERE NOT (`+realProjects+`)`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			skip = append(skip, strconv.FormatInt(id, 10))
		}
	}
	rows.Close()
	from := s.now().AddDate(0, 0, -n+1).Format("2006-01-02")
	got := map[string][2]float64{}
	rs, err := s.Events.QueryContext(ctx, `SELECT strftime(CAST(timestamp AS DATE), '%Y-%m-%d'), count(*), count(DISTINCT project_id) FROM events
		WHERE timestamp >= CAST(? AS TIMESTAMP) AND NOT is_bot AND project_id NOT IN (`+strings.Join(skip, ",")+`) GROUP BY 1`, from)
	if err != nil {
		return err
	}
	for rs.Next() {
		var d string
		var ev, sites float64
		if rs.Scan(&d, &ev, &sites) == nil {
			got[d] = [2]float64{ev, sites}
		}
	}
	rs.Close()
	// each site's events per day, for the top sites and the spike check (totals only)
	type siteDay struct {
		day  string
		site int64
		n    float64
	}
	var perSite []siteDay
	if ps, err := s.Events.QueryContext(ctx, `SELECT strftime(CAST(timestamp AS DATE), '%Y-%m-%d'), project_id, count(*) FROM events
		WHERE timestamp >= CAST(? AS TIMESTAMP) AND NOT is_bot AND project_id NOT IN (`+strings.Join(skip, ",")+`) GROUP BY 1, 2`, from); err == nil {
		for ps.Next() {
			var x siteDay
			if ps.Scan(&x.day, &x.site, &x.n) == nil {
				perSite = append(perSite, x)
			}
		}
		ps.Close()
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i := 0; i < n; i++ {
		d := s.now().AddDate(0, 0, -i).Format("2006-01-02")
		v := got[d]
		tx.ExecContext(ctx, `INSERT OR REPLACE INTO admin_daily (date, metric, dimension, value) VALUES (?, 'events', '', ?), (?, 'active_sites', '', ?)`, d, v[0], d, v[1])
	}
	for i := 0; i < n; i++ {
		tx.ExecContext(ctx, `DELETE FROM admin_daily WHERE date = ? AND metric = 'site_events'`, s.now().AddDate(0, 0, -i).Format("2006-01-02"))
	}
	for _, x := range perSite {
		tx.ExecContext(ctx, `INSERT OR REPLACE INTO admin_daily (date, metric, dimension, value) VALUES (?, 'site_events', ?, ?)`, x.day, strconv.FormatInt(x.site, 10), x.n)
	}
	return tx.Commit()
}
