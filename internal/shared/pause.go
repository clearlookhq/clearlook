package shared

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"runtime/metrics"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/notify"
)

// hold: a trigger pauses sign-ups only once it has held this long (34.4.4)
const hold = 15 * time.Minute

// Run checks the pause triggers once a minute and, while sign-ups are open, invites people from the
// waitlist in sign-up order. Only on the shared instance.
func (s *Service) Run(ctx context.Context) {
	if !s.Shared {
		return
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	tenants, tenantsAt := 0, time.Time{}
	for {
		now := s.clock()
		held := map[string]bool{}
		if diskShort(s.DataDir, s.DiskPct) {
			held["disk"] = true
		}
		if s.ActiveTenants != nil && now.Sub(tenantsAt) > 10*time.Minute {
			if n, err := s.ActiveTenants(ctx); err == nil {
				tenants, tenantsAt = n, now
			}
		}
		if tenants > or(s.TenantCap, 300) {
			held["tenants"] = true
		}
		if p95 := s.sampleRSS(); p95 > orU(s.RSSBytes, 6<<30) {
			held["memory"] = true
		}
		s.settle(now, held)
		if paused, _ := s.Paused(ctx); !paused {
			s.invite(ctx)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// settle keeps each trigger's start time and turns those held 15 minutes into pause reasons.
func (s *Service) settle(now time.Time, held map[string]bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.since == nil {
		s.since = map[string]time.Time{}
	}
	for k := range s.since {
		if !held[k] {
			delete(s.since, k)
		}
	}
	var reasons []string
	for k := range held {
		if _, ok := s.since[k]; !ok {
			s.since[k] = now
		}
		if now.Sub(s.since[k]) >= hold {
			reasons = append(reasons, k)
		}
	}
	slices.Sort(reasons)
	if !slices.Equal(reasons, s.reasons) {
		slog.Info("signups", "paused_for", reasons)
	}
	s.reasons = reasons
}

// sampleRSS adds this minute's memory use and returns the 95th percentile over the last hour.
func (s *Service) sampleRSS() uint64 {
	sample := []metrics.Sample{{Name: "/memory/classes/total:bytes"}, {Name: "/memory/classes/heap/released:bytes"}}
	metrics.Read(sample)
	used := sample[0].Value.Uint64() - sample[1].Value.Uint64()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.rss = append(s.rss, used)
	if len(s.rss) > 60 {
		s.rss = s.rss[len(s.rss)-60:]
	}
	sorted := slices.Clone(s.rss)
	slices.Sort(sorted)
	return sorted[min(len(sorted)*95/100, len(sorted)-1)]
}

// invite sends up to 5 waitlist invites a minute (20 an hour), each holding a place for 72 hours.
func (s *Service) invite(ctx context.Context) {
	now := s.clock()
	var lastHour int
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM waitlist WHERE invited_at > ?`, ts(now.Add(-time.Hour))).Scan(&lastHour)
	room := min(5, 20-lastHour)
	if room <= 0 {
		return
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, email FROM waitlist WHERE invited_at IS NULL AND joined_at IS NULL ORDER BY id LIMIT ?`, room)
	if err != nil {
		return
	}
	type person struct {
		id    int64
		email string
	}
	var list []person
	for rows.Next() {
		var p person
		rows.Scan(&p.id, &p.email)
		list = append(list, p)
	}
	rows.Close()
	for _, p := range list {
		if !s.budgetLeft(ctx, "waitlist") {
			return
		}
		html, text := mailtpl.Render(s.BaseURL, mailtpl.Email{Preheader: "It's held for you for 72 hours.", Label: "Waitlist", Title: "Your place is ready",
			Body:   []string{"A place on Clearlook's free server is open for you. Sign up within 72 hours and it's yours.", fmt.Sprintf("Use this email address (%s) when you sign up.", p.email)},
			Button: &mailtpl.Button{Label: "Sign up", URL: strings.TrimSuffix(s.BaseURL, "/") + "/signup"}, Art: "invite"})
		if s.Mail.URL == "" && s.Dev {
			slog.Info("development: waitlist invite (no email set up)", "email", p.email)
		} else if _, err := notify.SendMail(ctx, s.Mail, []string{p.email}, "Your place is ready", text, html, nil); err != nil {
			slog.Warn("waitlist invite not sent", "err", err)
			return
		}
		s.spend(ctx, "waitlist")
		s.DB.ExecContext(ctx, `UPDATE waitlist SET invited_at = ?, slot_until = ? WHERE id = ?`, ts(now), ts(now.Add(slotHold)), p.id)
	}
}

// diskShort: the data volume is close to full. By room left, not by share: on a small disk a share
// trips with gigabytes still free (70% of 19 GB left 5.7 GB, and closed sign-ups for nothing). Under
// 2 GB free, or over 95% full; DiskPct, when set, is a share to use instead.
func diskShort(dir string, pct int) bool {
	var st syscall.Statfs_t
	if dir == "" || syscall.Statfs(dir, &st) != nil || st.Blocks == 0 {
		return false
	}
	if pct > 0 {
		used, ok := diskUsed(dir)
		return ok && used > pct
	}
	free := st.Bavail * uint64(st.Bsize)
	used, _ := diskUsed(dir)
	return free < 2<<30 || used > 95
}

// diskUsed: the share of the data volume in use, as a percentage
func diskUsed(dir string) (int, bool) {
	if dir == "" {
		return 0, false
	}
	var st syscall.Statfs_t
	if syscall.Statfs(dir, &st) != nil || st.Blocks == 0 {
		return 0, false
	}
	used := st.Blocks - st.Bfree
	return int(used * 100 / (used + st.Bavail)), true
}

func or(v, d int) int {
	if v > 0 {
		return v
	}
	return d
}

func orU(v, d uint64) uint64 {
	if v > 0 {
		return v
	}
	return d
}

// SizeFor sets the memory and active-site triggers from the service's memory limit when they are
// not set: the PRD's 6 GB and 300 sites were for a 24 GB machine, and a 1 GB server would be
// killed by its limit long before either fired. limit is the cgroup's memory.max (0 = none found).
func (s *Service) SizeFor(limit uint64) {
	if limit == 0 {
		return
	}
	if s.RSSBytes == 0 {
		s.RSSBytes = limit * 6 / 10
	}
	if s.TenantCap == 0 {
		s.TenantCap = max(20, int(limit/(20<<20)))
	}
}

// CgroupLimit reads this process's memory limit (cgroup v2), 0 when there is none
func CgroupLimit() uint64 {
	b, err := os.ReadFile("/sys/fs/cgroup/memory.max")
	if err != nil {
		return 0
	}
	v := strings.TrimSpace(string(b))
	if v == "max" {
		return 0
	}
	n, _ := strconv.ParseUint(v, 10, 64)
	return n
}
