package demo

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/trusted"
)

/* ─────────────────────────────────────────────────────────
 * EXTRAS: what the ingest endpoints cannot make
 *
 *   dashboard   Product overview, from the template, mapped
 *               to the sample's own events
 *   uptime      this install's own address, watched, with a
 *               week of checks behind it and one 25-minute
 *               outage two days ago
 *   links       three short links (newsletter, Instagram,
 *               printed flyer) with clicks over two weeks
 *
 * Made as the person who asked for the sample (their session
 * cookie), through the same APIs the app uses, so every rule
 * those APIs keep is kept here too.
 * ───────────────────────────────────────────────────────── */

// extras reports whether every piece was made; a failed one is retried the next time the person asks
func (s *Service) extras(ctx context.Context, pid int64, cookie string, now time.Time) (made bool) {
	if cookie == "" {
		return false // a resumed fill has nobody to act as
	}
	made = true
	call := func(method, path string, body any, out any) error {
		b, _ := json.Marshal(body)
		req := httptest.NewRequestWithContext(ctx, method, path, bytes.NewReader(b))
		req.Header.Set("Cookie", cookie)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		if s.BaseURL != "" {
			req.Header.Set("Origin", s.BaseURL)
		}
		rec := httptest.NewRecorder()
		s.Handler.ServeHTTP(rec, req)
		if rec.Code >= 300 {
			return fmt.Errorf("%s %s answered %d: %s", method, path, rec.Code, rec.Body.String())
		}
		if out != nil {
			return json.Unmarshal(rec.Body.Bytes(), out)
		}
		return nil
	}
	p := fmt.Sprintf("/api/projects/%d", pid)
	// each piece is made once: asking again fills only what is missing
	has := func(table string) bool {
		var n int
		s.DB.QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE project_id = ?`, pid).Scan(&n)
		return n > 0
	}

	// a dashboard from a template
	if has("dashboards") {
	} else if err := call("POST", p+"/dashboards/from-template", map[string]any{"template": "product-overview",
		"mapping": map[string]string{"signup": "signed_up", "key_action": "project_created"}}, nil); err != nil {
		slog.Warn("demo: dashboard", "err", err)
		made = false
	}

	// the calm sample watches the made-up site itself: three checks, a week of history, one past outage
	if s.Clean && !has("monitors") {
		if err := s.cleanMonitors(ctx, pid, now); err != nil {
			slog.Warn("demo: clean monitors", "err", err)
			made = false
		}
	}

	// a watched site with a week of history
	if !s.Clean && s.BaseURL != "" && !has("monitors") {
		var m struct {
			ID string `json:"id"`
		}
		if err := call("POST", p+"/monitors", map[string]any{"input": s.BaseURL, "name": hostOf(s.BaseURL)}, &m); err != nil {
			slog.Warn("demo: monitor", "err", err)
			made = false
		} else if c, ok := s.Events.(interface {
			AppendChecks(context.Context, []store.UptimeCheck) error
		}); ok && m.ID != "" {
			var rows []store.UptimeCheck
			outage := now.Add(-50 * time.Hour)
			for t := now.Add(-7 * 24 * time.Hour); t.Before(now.Add(-2 * time.Minute)); t = t.Add(3 * time.Minute) {
				ms := 120 + int(40*float64(t.Minute()%7)/7) + (t.Hour()%5)*6
				row := store.UptimeCheck{ProjectID: pid, MonitorID: m.ID, ProbeID: "home", TS: t.UTC(), OK: true, Status: "up", HTTPStatus: 200, TotalMs: ms}
				if t.After(outage) && t.Before(outage.Add(25*time.Minute)) {
					row.OK, row.Status, row.Cause, row.HTTPStatus, row.TotalMs, row.Error = false, "fail", "status", 502, 30, "The server answered 502 Bad Gateway."
				} else if ms > 330 {
					row.Status = "degraded"
				}
				rows = append(rows, row)
			}
			if err := c.AppendChecks(ctx, rows); err != nil {
				slog.Warn("demo: uptime history", "err", err)
				made = false
			}
			// the monitor "existed" all week, and its outage is on record like a real one
			iso := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
			end := outage.Add(25 * time.Minute)
			s.DB.ExecContext(ctx, `UPDATE monitors SET created_at = ? WHERE id = ?`, iso(now.Add(-7*24*time.Hour)), m.ID)
			s.DB.ExecContext(ctx, `INSERT INTO uptime_outages (id, monitor_id, started_at, confirmed_at, ended_at, cause, summary, evidence) VALUES (?, ?, ?, ?, ?, 'status', ?, '{}')`,
				"out_"+m.ID, m.ID, iso(outage), iso(outage.Add(2*time.Minute)), iso(end), "The server answered 502 Bad Gateway.")
			s.DB.ExecContext(ctx, `UPDATE monitor_state SET since = ? WHERE monitor_id = ? AND status = 'up'`, iso(end), m.ID)
		}
	}

	// short links, clicked over two weeks
	links := []struct{ dest, template string }{
		{Site + "/blog/tandem-1-5", "newsletter"},
		{Site + "/pricing", "instagram"},
		{Site + "/", "flyer"},
	}
	if has("links") {
		links = nil
	}
	for i, l := range links {
		var out struct {
			Slug string `json:"slug"`
		}
		body := map[string]any{"destination": l.dest, "template": l.template}
		if err := call("POST", p+"/links", body, &out); err != nil {
			delete(body, "template") // a template this build does not have
			if err = call("POST", p+"/links", body, &out); err != nil {
				slog.Warn("demo: link", "err", err)
				made = false
				continue
			}
		}
		if out.Slug == "" || s.Outer == nil {
			continue
		}
		g := &gen{r: newRand(pid + int64(i))}
		n := []int{140, 90, 210}[i]
		for k := 0; k < n; k++ {
			at := now.Add(-time.Duration(g.r.IntN(14*24*60)) * time.Minute)
			ag, co := g.pickAgent(), g.pickCountry()
			req := httptest.NewRequestWithContext(trusted.WithNow(ctx, at), "GET", "/l/"+out.Slug, nil)
			req.RemoteAddr = fmt.Sprintf("%d.%d.%d.%d:443", 23+g.r.IntN(180), g.r.IntN(255), g.r.IntN(255), 1+g.r.IntN(254))
			req.Header.Set("User-Agent", ag.ua)
			req.Header.Set("X-Country", co.cc)
			if g.r.Float64() < 0.2 {
				req.URL.RawQuery = "qr=1"
			}
			s.Outer.ServeHTTP(httptest.NewRecorder(), req)
		}
	}
	_ = http.StatusOK
	return made
}

// cleanMonitors: the calm sample's checks, written straight to the stores (the made-up addresses
// can't be checked for real; the press server runs with PLATFORM_UPTIME_OFF=1).
func (s *Service) cleanMonitors(ctx context.Context, pid int64, now time.Time) error {
	c, ok := s.Events.(interface {
		AppendChecks(context.Context, []store.UptimeCheck) error
	})
	if !ok {
		return fmt.Errorf("the event store can't take checks")
	}
	iso := func(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }
	outage := now.Add(-50 * time.Hour)
	for i, m := range []struct {
		name, target string
		base         int
	}{
		{"tandem.example", Site, 118},
		{"API", "https://api.tandem.example/health", 64},
		{"Sign in", Site + "/login", 142},
	} {
		id := fmt.Sprintf("mon_sample%d_%d", pid, i)
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO monitors (id, project_id, name, type, target, interval_s, created_at, updated_at) VALUES (?, ?, ?, 'http', ?, 180, ?, ?)`,
			id, pid, m.name, m.target, iso(now.Add(-7*24*time.Hour)), iso(now)); err != nil {
			return err
		}
		var rows []store.UptimeCheck
		last := 0
		r := newRand(pid*10 + int64(i))
		for t := now.Add(-7 * 24 * time.Hour); t.Before(now.Add(-2 * time.Minute)); t = t.Add(3 * time.Minute) {
			// busier in the afternoon, a little noise, and now and then a slow answer
			day := math.Sin(2 * math.Pi * (float64(t.Hour()) + float64(t.Minute())/60 - 9) / 24)
			ms := m.base + int(14*day+r.NormFloat64()*6)
			if r.Float64() < 0.01 {
				ms += 60 + r.IntN(120)
			}
			row := store.UptimeCheck{ProjectID: pid, MonitorID: id, ProbeID: "home", TS: t.UTC(), OK: true, Status: "up", HTTPStatus: 200, TotalMs: ms}
			if i == 0 && t.After(outage) && t.Before(outage.Add(25*time.Minute)) {
				row.OK, row.Status, row.Cause, row.HTTPStatus, row.TotalMs, row.Error = false, "fail", "status", 502, 30, "The server answered 502 Bad Gateway."
			}
			rows, last = append(rows, row), ms
		}
		if err := c.AppendChecks(ctx, rows); err != nil {
			return err
		}
		since := now.Add(-7 * 24 * time.Hour)
		if i == 0 {
			end := outage.Add(25 * time.Minute)
			s.DB.ExecContext(ctx, `INSERT INTO uptime_outages (id, monitor_id, started_at, confirmed_at, ended_at, cause, summary, evidence) VALUES (?, ?, ?, ?, ?, 'status', ?, '{}')`,
				"out_"+id, id, iso(outage), iso(outage.Add(2*time.Minute)), iso(end), "The server answered 502 Bad Gateway.")
			since = end
		}
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO monitor_state (monitor_id, status, since, last_check_at, last_ms) VALUES (?, 'up', ?, ?, ?)`,
			id, iso(since), iso(now.Add(-2*time.Minute)), last); err != nil {
			return err
		}
	}
	return nil
}
