package demo

// Keeping the sample current: the Demo project was filled once, up to the moment it was made, so
// by the next day every chart fell to zero at its right edge and Web led with "22% fewer people".
// Run tops it up every half hour with the visitors of the time since, at the rate it had reached,
// and brings back the people who signed up earlier at a slowly falling weekly rate.

import (
	"context"
	"database/sql"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/store"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

const topUpEvery = 30 * time.Minute

// Run tops up every ready sample project until ctx ends.
func (s *Service) Run(ctx context.Context) {
	s.renameSampleCheck(ctx)
	t := time.NewTicker(topUpEvery)
	defer t.Stop()
	checks := time.NewTicker(sampleCheckEvery)
	defer checks.Stop()
	for {
		s.topUpAll(ctx, time.Now())
	wait:
		select {
		case <-ctx.Done():
			return
		case <-checks.C:
			if s.Clean {
				s.sampleChecks(ctx, time.Now())
			}
			goto wait
		case <-t.C:
		}
	}
}

// sampleCheckEvery: the calm sample's made-up checks run on the interval they claim
const sampleCheckEvery = 3 * time.Minute

// sampleChecks: the calm sample watches made-up addresses, so nothing real can check them (the
// press server runs with PLATFORM_UPTIME_OFF=1). Each tick adds the answer its checks would give,
// like the rest of the sample, so the uptime pages stay current instead of going stale.
func (s *Service) sampleChecks(ctx context.Context, now time.Time) {
	c, ok := s.Events.(interface {
		AppendChecks(context.Context, []store.UptimeCheck) error
	})
	if !ok {
		return
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT m.id, m.project_id, coalesce(s.last_ms, 120) FROM monitors m JOIN monitor_state s ON s.monitor_id = m.id
		WHERE m.id LIKE 'mon_sample%' AND m.paused = 0`)
	if err != nil {
		return
	}
	type mon struct {
		id  string
		pid int64
		ms  int
	}
	var ms []mon
	for rows.Next() {
		var m mon
		rows.Scan(&m.id, &m.pid, &m.ms)
		ms = append(ms, m)
	}
	rows.Close()
	r := newRand(now.Unix())
	var out []store.UptimeCheck
	for _, m := range ms {
		next := m.ms + int(r.NormFloat64()*6) // close to the last answer
		if next < 40 {
			next = 40
		}
		out = append(out, store.UptimeCheck{ProjectID: m.pid, MonitorID: m.id, ProbeID: "home", TS: now.UTC(), OK: true, Status: "up", HTTPStatus: 200, TotalMs: next})
		s.DB.ExecContext(ctx, `UPDATE monitor_state SET last_check_at = ?, last_ms = ? WHERE monitor_id = ?`, now.UTC().Format(time.RFC3339Nano), next, m.id)
	}
	if len(out) > 0 {
		c.AppendChecks(ctx, out)
	}
}

// renameSampleCheck: the sample check watches this install, so it is named after it, not "Tandem".
func (s *Service) renameSampleCheck(ctx context.Context) {
	if host := hostOf(s.BaseURL); host != "" {
		s.DB.ExecContext(ctx, `UPDATE monitors SET name = ? WHERE name = 'Tandem website' AND project_id IN (SELECT id FROM projects WHERE json_extract(settings, '$.demo') IS NOT NULL)`, host)
	}
}

func hostOf(u string) string {
	u = strings.TrimPrefix(strings.TrimPrefix(u, "https://"), "http://")
	if i := strings.IndexAny(u, "/:"); i >= 0 {
		u = u[:i]
	}
	return u
}

func (s *Service) topUpAll(ctx context.Context, now time.Time) {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, organisation_id, coalesce(json_extract(settings, '$.demo.filled_to'), ''), coalesce(json_extract(settings, '$.demo.returns'), 0), coalesce(json_extract(settings, '$.demo.after'), 0), coalesce(json_extract(settings, '$.demo.clean_at'), '') FROM projects WHERE json_extract(settings, '$.demo.status') = 'ready'`)
	if err != nil {
		return
	}
	type p struct {
		id, org int64
		to      string
		returns int    // 1 once past weeks' return visits were filled in
		after   int    // 1 once the sample's link clickers visited the site
		clean   string // when a calm sample was made (Service.Clean), else empty
	}
	var todo []p
	for rows.Next() {
		var x p
		rows.Scan(&x.id, &x.org, &x.to, &x.returns, &x.after, &x.clean)
		todo = append(todo, x)
	}
	rows.Close()
	for _, x := range todo {
		from, err := time.Parse(time.RFC3339Nano, x.to)
		if err != nil {
			from = s.lastEvent(ctx, x.id)
		}
		if from.IsZero() || (now.Sub(from) < topUpEvery-time.Minute && x.returns == 1 && x.after == 1) || !s.claim(x.id) {
			continue
		}
		if now.Sub(from) > 14*24*time.Hour {
			from = now.Add(-14 * 24 * time.Hour) // a long stop: refill two weeks, not the whole gap
		}
		key, err := s.sampleKey(ctx, x.id, x.org)
		if err == nil {
			var n int
			anchor, _ := time.Parse(time.RFC3339Nano, x.clean)
			n, err = TopUp(ctx, s.Handler, s.Events, x.id, key, from, now, x.returns == 0, anchor)
			slog.Info("demo: topped up", "project", x.id, "from", from.Format(time.RFC3339), "requests", n)
		}
		if err == nil && x.after == 0 {
			if err = s.afterClicks(ctx, x.id, key); err == nil {
				s.DB.ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.demo.after', 1) WHERE id = ?`, x.id)
			}
		}
		if err == nil {
			s.DB.ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.demo.filled_to', ?, '$.demo.returns', 1) WHERE id = ?`, now.UTC().Format(time.RFC3339Nano), x.id)
		} else {
			slog.Warn("demo: top up", "project", x.id, "err", err)
		}
		s.release(x.id)
	}
}

// lastEvent: where an older sample, made before filled_to was kept, stops.
func (s *Service) lastEvent(ctx context.Context, pid int64) time.Time {
	d, ok := s.Events.(interface{ DB() *sql.DB })
	if !ok {
		return time.Time{}
	}
	var t sql.NullTime
	d.DB().QueryRowContext(ctx, `SELECT max(timestamp) FROM events WHERE project_id = ?`, uint64(pid)).Scan(&t)
	if !t.Valid {
		return time.Time{}
	}
	return t.Time.UTC()
}

// sampleKey: a write key for the sample, made once per process (only hashes are kept).
func (s *Service) sampleKey(ctx context.Context, pid, org int64) (string, error) {
	s.mu.Lock()
	if s.keys == nil {
		s.keys = map[int64]string{}
	}
	key := s.keys[pid]
	s.mu.Unlock()
	if key != "" {
		return key, nil
	}
	key = auth.NewWriteKey()
	s.DB.ExecContext(ctx, `UPDATE api_keys SET revoked_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE project_id = ? AND name = 'Sample data' AND revoked_at IS NULL`, pid)
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO api_keys (project_id, organisation_id, kind, prefix, key_hash, name) VALUES (?, ?, 'write', ?, ?, 'Sample data')`, pid, org, key[:12], auth.Sha(key)); err != nil {
		return "", err
	}
	s.mu.Lock()
	s.keys[pid] = key
	s.mu.Unlock()
	return key, nil
}

// TopUp sends the sample's visitors between from and now, and return visits from earlier sign-ups.
// backfill also fills return visits for weeks before from (once, for samples made before this).
// anchor is when a calm sample was made (zero for the usual one): its errors keep its releases.
func TopUp(ctx context.Context, h http.Handler, events any, pid int64, key string, from, now time.Time, backfill bool, anchor time.Time) (int, error) {
	g := &gen{r: rand.New(rand.NewPCG(uint64(pid), uint64(from.Unix()))), h: h, pid: pid, key: key, now: now, from: from, taken: map[string]bool{}, clean: !anchor.IsZero(), anchor: anchor}
	release := now.AddDate(0, 0, -6)
	if g.clean {
		release = cleanReleases(anchor)[3].at
	}
	const rate = 38 + 70*1.05 // visitors a weekday, where the ten weeks ended
	for day := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC); day.Before(now); day = day.AddDate(0, 0, 1) {
		n := rate
		if wd := day.Weekday(); wd == time.Saturday || wd == time.Sunday {
			n *= 0.55
		}
		n *= 0.85 + g.r.Float64()*0.3
		for i := 0; i < int(n); i++ {
			if err := ctx.Err(); err != nil {
				return g.sent, err
			}
			if err := g.visitor(ctx, day, g.pickSource(), release); err != nil {
				return g.sent, err
			}
		}
	}
	// earlier sign-ups: each has one chance per week they enter, at that week's rate
	d, ok := events.(interface{ DB() *sql.DB })
	if !ok {
		return g.sent, nil
	}
	rows, err := d.DB().QueryContext(ctx, `SELECT user_id, any_value(device_id), min(timestamp) FROM events WHERE project_id = ? AND user_id <> '' GROUP BY user_id`, uint64(pid))
	if err != nil {
		return g.sent, err
	}
	type back struct {
		u      *user
		device string
	}
	var people []back
	for rows.Next() {
		var id, device string
		var since time.Time
		if rows.Scan(&id, &device, &since) != nil {
			continue
		}
		co := companies[0]
		if at := strings.LastIndex(id, "@"); at >= 0 {
			for _, c := range companies {
				if strings.HasPrefix(id[at+1:], c.id+".") {
					co = c
				}
			}
		}
		people = append(people, back{&user{id: id, email: id, co: co, plan: "Free", since: since.UTC()}, device})
	}
	rows.Close()
	for _, p := range people {
		for w := 1; ; w++ {
			t := p.u.since.Add(time.Duration(w) * 7 * 24 * time.Hour)
			if !t.Before(now) {
				break
			}
			if t.Before(from) && !backfill {
				continue
			}
			if g.r.Float64() < stayRate(w) {
				ag, co := g.pickAgent(), g.pickCountry()
				var evs []map[string]any
				g.appSession(t, p.u, p.device, ag, &evs)
				ip := fmt.Sprintf("23.%d.%d.%d", g.r.IntN(255), g.r.IntN(255), 1+g.r.IntN(254))
				if err := g.capture(ctx, evs, ag, co.cc, ip); err != nil {
					return g.sent, err
				}
			}
		}
	}
	return g.sent, nil
}

// afterClicks: most people who click a sample link land on the site and look around, and a few
// sign up, so a link's "After the click" card has something to show. The visits carry the click's
// visitor id, as a real landing would (30.8).
func (s *Service) afterClicks(ctx context.Context, pid int64, key string) error {
	d, ok := s.Events.(interface{ DB() *sql.DB })
	if !ok {
		return nil
	}
	dest := map[string]string{}
	lr, err := s.DB.QueryContext(ctx, `SELECT id, destination FROM links WHERE project_id = ? AND deleted_at IS NULL`, pid)
	if err != nil {
		return err
	}
	for lr.Next() {
		var id, to string
		lr.Scan(&id, &to)
		dest[id] = to
	}
	lr.Close()
	rows, err := d.DB().QueryContext(ctx, `SELECT device_id, timestamp, json_extract_string(properties, '$."$link_id"'), utm_source, utm_medium, utm_campaign FROM events WHERE project_id = ? AND event = '$link_click' AND NOT is_bot ORDER BY timestamp`, uint64(pid))
	if err != nil {
		return err
	}
	type click struct {
		device, link, src, med, camp string
		at                           time.Time
	}
	var clicks []click
	for rows.Next() {
		var c click
		if rows.Scan(&c.device, &c.at, &c.link, &c.src, &c.med, &c.camp) == nil {
			clicks = append(clicks, c)
		}
	}
	rows.Close()
	g := &gen{r: rand.New(rand.NewPCG(uint64(pid), 3030)), h: s.Handler, pid: pid, key: key, now: time.Now(), taken: map[string]bool{}}
	for _, c := range clicks {
		to, ok := dest[c.link]
		if !ok || g.r.Float64() > 0.64 {
			continue
		}
		u, err := url.Parse(to)
		if err != nil {
			continue
		}
		q := u.Query()
		for k, v := range map[string]string{"utm_source": c.src, "utm_medium": c.med, "utm_campaign": c.camp} {
			if v != "" {
				q.Set(k, v)
			}
		}
		u.RawQuery = q.Encode()
		ag, co := g.pickAgent(), g.pickCountry()
		t := c.at.Add(time.Duration(1+g.r.IntN(3)) * time.Second)
		sid := uuid7(g.r, t.UnixMilli())
		path := u.Path
		if path == "" {
			path = "/"
		}
		var evs []map[string]any
		ref := ""
		for p, n := 0, 1+int(g.r.ExpFloat64()*1.6); p < n && p < 6 && t.Before(g.now); p++ {
			cur := Site + path
			if p == 0 {
				cur = u.String()
			}
			evs = append(evs, g.event("$pageview", t, c.device, sid, nil, map[string]any{"$current_url": cur, "$pathname": path, "$referrer": ref, "$title": titles[path], "$viewport_width": ag.w, "$viewport_height": ag.h}))
			ref = Site + path
			t = t.Add(time.Duration(10+g.r.IntN(60)) * time.Second)
			if nx, ok := next[path]; ok {
				path = pick(g.r, nx)
			}
			if path == "/signup" && g.r.Float64() < 0.4 {
				evs = append(evs, g.event("$pageview", t, c.device, sid, nil, map[string]any{"$current_url": Site + "/signup", "$pathname": "/signup", "$referrer": ref, "$title": titles["/signup"], "$viewport_width": ag.w, "$viewport_height": ag.h}),
					g.event("signed_up", t.Add(40*time.Second), c.device, sid, nil, map[string]any{"method": pick(g.r, []string{"google", "email"})}))
				break
			}
		}
		if err := g.capture(ctx, evs, ag, co.cc, "23.9.9.9"); err != nil {
			return err
		}
	}
	return nil
}
