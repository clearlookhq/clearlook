package links

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

/* ─────────────────────────────────────────────────────────
 * HOSTED FAIR USE (Deep Links PRD decision, 16 Dec)
 *   links       unlimited
 *   taps        250,000 a month and 50 a second per project
 *   over        the owner is emailed once a month and offered
 *               self-hosting. Links never stop working. Above 50 a
 *               second, detailed stats are sampled 1 in 10 (each kept
 *               tap carries $sample_rate 10); taps that go to the app
 *               or a store are always kept, so installs still match
 *   self-host   off (FairUse is zero)
 * ───────────────────────────────────────────────────────── */

type FairUse struct {
	MonthTaps int64 // 0: no monthly limit
	PerSecond int   // 0: never sampled
	// Over tells the project's owners, once a month, that it went past MonthTaps
	Over func(ctx context.Context, project int64, taps int64)
}

// tapCount counts a sampled tap as the SampleRate taps it stands for (DuckDB, over events)
const tapWeight = `coalesce(TRY_CAST(json_extract_string(properties, '$."$sample_rate"') AS BIGINT), 1)`
const tapCount = `coalesce(CAST(sum(` + tapWeight + `) AS BIGINT), 0)`

func tapsWhere(cond string) string {
	return `coalesce(CAST(sum(` + tapWeight + `) FILTER (WHERE ` + cond + `) AS BIGINT), 0)`
}

// SampleRate: above PerSecond, one tap in this many is kept for stats
const SampleRate = 10

type usage struct {
	sec, inSec int64 // the current second and taps in it
	skipped    int64 // taps over the budget this second, for picking 1 in SampleRate
	month      string
	taps       int64 // this month, as stored plus unsaved
	unsaved    int64
	loaded     bool
	told       bool
}

type fairState struct {
	mu sync.Mutex
	by map[int64]*usage
}

func monthOf(t time.Time) string { return t.UTC().Format("2006-01") }

// keep counts one event and says whether its details are stored (false only for sampled-out taps)
func (s *Service) keep(pid int64, ev *store.Event) bool {
	f := s.FairUse
	if f.MonthTaps == 0 && f.PerSecond == 0 {
		return true
	}
	if ev.Event != "$link_click" {
		return true
	}
	s.fair.mu.Lock()
	defer s.fair.mu.Unlock()
	if s.fair.by == nil {
		s.fair.by = map[int64]*usage{}
	}
	u := s.fair.by[pid]
	t := now()
	if u == nil || u.month != monthOf(t) {
		u = &usage{month: monthOf(t)}
		s.fair.by[pid] = u
	}
	u.taps++
	u.unsaved++
	if sec := t.Unix(); sec != u.sec {
		u.sec, u.inSec, u.skipped = sec, 0, 0
	}
	u.inSec++
	if f.PerSecond == 0 || u.inSec <= int64(f.PerSecond) || ev.IsBot {
		return true
	}
	if to, _ := ev.Properties["$link_to"].(string); to == "app_or_store" {
		return true // an install may come back for this click
	}
	u.skipped++
	if u.skipped%SampleRate != 1 {
		return false
	}
	ev.Properties["$sample_rate"] = SampleRate
	return true
}

// saveUsage writes the month's taps and tells owners who went over; run from flush
func (s *Service) saveUsage(ctx context.Context) {
	f := s.FairUse
	if f.MonthTaps == 0 && f.PerSecond == 0 {
		return
	}
	type pending struct {
		pid     int64
		month   string
		n       int64
		loaded  bool
		told    bool
		current *usage
	}
	var todo []pending
	s.fair.mu.Lock()
	for pid, u := range s.fair.by {
		if u.unsaved > 0 || !u.loaded {
			todo = append(todo, pending{pid, u.month, u.unsaved, u.loaded, u.told, u})
			u.unsaved = 0
		}
	}
	s.fair.mu.Unlock()
	for _, p := range todo {
		if p.n > 0 {
			if _, err := s.db().ExecContext(ctx, `INSERT INTO link_usage (project_id, month, taps) VALUES (?, ?, ?)
				ON CONFLICT(project_id, month) DO UPDATE SET taps = taps + excluded.taps`, p.pid, p.month, p.n); err != nil {
				s.fair.mu.Lock()
				p.current.unsaved += p.n // try again next time
				s.fair.mu.Unlock()
				continue
			}
		}
		var taps int64
		var told *string
		if s.db().QueryRowContext(ctx, `SELECT taps, told_at FROM link_usage WHERE project_id = ? AND month = ?`, p.pid, p.month).Scan(&taps, &told) != nil {
			continue
		}
		s.fair.mu.Lock()
		p.current.taps, p.current.loaded, p.current.told = taps+p.current.unsaved, true, told != nil
		s.fair.mu.Unlock()
		if f.MonthTaps > 0 && taps > f.MonthTaps && told == nil {
			res, err := s.db().ExecContext(ctx, `UPDATE link_usage SET told_at = ? WHERE project_id = ? AND month = ? AND told_at IS NULL`, iso(now()), p.pid, p.month)
			if n, _ := res.RowsAffected(); err == nil && n == 1 && f.Over != nil {
				slog.Info("links: project over the monthly taps", "project", p.pid, "taps", taps)
				go f.Over(context.WithoutCancel(ctx), p.pid, taps)
			}
		}
	}
}
