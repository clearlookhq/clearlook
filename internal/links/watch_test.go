package links

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/notify"
	"github.com/clearlookhq/clearlook/internal/store"
)

// DL-43: an open-rate drop from one app's browser is found, dated and explained; a fall in taps is
// found; both close when things recover; the weekly summary goes once, in words
func TestWatcher(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	ctx := context.Background()
	app := e.app()
	_, out := e.do("POST", "/api/v1/links", `{"app_id":"`+app+`","deep_link":"https://shop.example/product/42","slug":"sale"}`)
	id, _ := out["id"].(string)
	if id == "" {
		t.Fatalf("link: %v", out)
	}
	now := time.Date(2026, 12, 17, 15, 30, 0, 0, time.UTC) // a Thursday
	dropAt := time.Date(2026, 12, 16, 21, 0, 0, 0, time.UTC)
	var rows []store.Event
	tap := func(at time.Time, src, to string) {
		p := map[string]any{"$link_id": id, "$link_platform": "ios", "$link_to": to, "$visitor_class": "human"}
		browser := "Mobile Safari"
		if src == "instagram" {
			p["$link_in_app"], browser = "instagram", "Instagram"
		}
		ms := at.UnixMilli()
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", len(rows)), Event: "$link_click", Timestamp: ms, ReceivedAt: ms,
			DeviceID: fmt.Sprint("d", len(rows)), OS: "iOS", Browser: browser, Properties: p, AccountIDs: map[string]string{}, UTMSource: map[string]string{"instagram": "instagram"}[src]})
	}
	// eight days: every hour five taps from Instagram (three opened the app) and five from Safari
	// (four did); from Wednesday 21:00 Instagram stops handing taps to the app
	for at := now.Truncate(time.Hour).Add(-8 * 24 * time.Hour); at.Before(now); at = at.Add(time.Hour) {
		for i := 0; i < 5; i++ {
			to := "landing"
			if i < 3 && at.Before(dropAt) {
				to = "app_or_store"
			}
			tap(at.Add(time.Duration(i)*time.Minute), "instagram", to)
			to = "landing"
			if i < 4 {
				to = "app_or_store"
			}
			tap(at.Add(time.Duration(i)*time.Minute+30*time.Second), "safari", to)
		}
	}
	if _, err := e.ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	hub := &notify.Hub{Meta: e.s.Meta}
	var got []notify.Signal
	clock := now
	w := &Watch{A: &API{S: e.s, Events: e.ev}, Now: func() time.Time { return clock }, Emit: func(ctx context.Context, s notify.Signal) {
		got = append(got, s)
		hub.Emit(ctx, s)
	}}

	// 1. the open-rate drop, from Instagram on iPhone only
	w.openRates(ctx, 1)
	var fired []notify.Signal
	for _, s := range got {
		if s.Firing {
			fired = append(fired, s)
		}
	}
	if len(fired) != 1 {
		t.Fatalf("one drop, Instagram only: %+v", got)
	}
	s := fired[0]
	if s.Title != "Open rate from Instagram on iPhone fell from 60% to 0%" || !strings.Contains(s.Summary, "since Wednesday 21:00 UTC") ||
		!strings.Contains(s.Summary, "likely an update to Instagram.") || s.Severity != "warning" {
		t.Fatalf("drop: %+v", s)
	}
	var open int
	e.s.db().QueryRow(`SELECT count(*) FROM alerts WHERE project_id = 1 AND source = 'links' AND status = 'triggered'`).Scan(&open)
	if open != 1 {
		t.Fatalf("the alert is open in the bell: %d", open)
	}
	// the daily check failing for the app names that as the likely cause instead
	if _, err := e.s.db().Exec(`INSERT INTO link_health_checks (project_id, subject, state, checks_json, checked_at) VALUES (1, ?, 'fail', '[]', ?)`, "app:"+app, iso(now)); err != nil {
		t.Fatal(err)
	}
	if why := w.likely(ctx, 1, segKey{"ios", "instagram"}, "Instagram"); !strings.Contains(why, "daily check is failing") {
		t.Errorf("likely, with a failing check: %q", why)
	}
	e.s.db().Exec(`DELETE FROM link_health_checks`)

	// 2. taps: a day later nothing came in for six hours, against about 60 at those hours
	got = nil
	clock = now.Add(24 * time.Hour)
	w.taps(ctx, 1)
	if len(got) != 1 || !got[0].Firing || got[0].Title != "Link taps fell to 0 in the last 6 hours" || !strings.Contains(got[0].Summary, "about 60") {
		t.Fatalf("tap drop: %+v", got)
	}
	// taps come back: the alert closes
	rows = rows[:0]
	for i := 0; i < 40; i++ {
		tap(clock.Truncate(time.Hour).Add(-time.Duration(i+1)*time.Minute), "safari", "app_or_store")
	}
	for i := range rows {
		rows[i].ID = fmt.Sprintf("0193a0b0-0000-7000-9000-%012d", i)
	}
	e.ev.Append(ctx, "c", store.Scope{ProjectID: 1, Environment: "production"}, rows)
	got = nil
	w.taps(ctx, 1)
	if len(got) != 1 || got[0].Firing {
		t.Fatalf("taps back: %+v", got)
	}

	// 3. the week, in numbers and words
	clock = now
	week := w.Week(ctx, 1)
	if week.Taps != 7*24*10 || week.OpenRate == nil || len(week.TopLinks) != 1 || week.TopLinks[0].Name != "go.shop.example/sale" || len(week.Alerts) != 1 {
		t.Fatalf("week: %+v", week)
	}
	e.s.db().Exec(`INSERT INTO link_installs (click_id, link_id, project_id, first_at, last_at) VALUES ('c1', ?, 1, ?, ?)`, id, iso(now.Add(-26*time.Hour)), iso(now.Add(-26*time.Hour)))
	if wk := w.Week(ctx, 1); wk.Installs != 1 || wk.Days[5].Installs != 1 {
		t.Fatalf("installs: %d %+v", wk.Installs, wk.Days[5])
	}
	e.s.db().Exec(`DELETE FROM link_installs`)
	if len(week.Days) != 7 || week.Days[6].Taps == 0 || week.OpenBefore == nil || week.Days[0].App+week.Days[0].Landing != week.Days[0].Taps {
		t.Fatalf("days: %+v before %v", week.Days, week.OpenBefore)
	}
	if !strings.HasPrefix(week.Text, "Your links were tapped 1,680 times") || !strings.Contains(week.Text, "Still open: Open rate from Instagram") || strings.ContainsAny(week.Text, "—–") {
		t.Fatalf("words: %s", week.Text)
	}
	if want := "From: instagram 840, direct 840."; !strings.Contains(week.Text, want) {
		t.Errorf("sources: %s", week.Text)
	}

	// 4. the weekly summary: Mondays from 08:00, once, to every chat and email Place
	e.s.db().Exec(`INSERT INTO notify_channels (id, project_id, kind, name, config_json, min_severity, created_at, updated_at) VALUES ('ch_1', 1, 'email', 'Team', '{}', 'critical', '2026-01-01', '2026-01-01')`)
	got = nil
	clock = time.Date(2026, 12, 21, 7, 0, 0, 0, time.UTC)
	w.Project(ctx, 1)
	for _, s := range got {
		if s.Digest {
			t.Fatal("not before 08:00")
		}
	}
	clock = clock.Add(2 * time.Hour)
	w.Project(ctx, 1)
	w.Project(ctx, 1)
	var digests []notify.Signal
	for _, s := range got {
		if s.Digest {
			digests = append(digests, s)
		}
	}
	if len(digests) != 1 || digests[0].DedupKey != "links.week:2026-52" || !strings.Contains(digests[0].Title, "links this week") {
		t.Fatalf("one summary: %+v", digests)
	}
	var queued int
	e.s.db().QueryRow(`SELECT count(*) FROM notifications WHERE event = 'digest' AND channel_id = 'ch_1'`).Scan(&queued)
	if queued != 1 {
		t.Fatalf("sent to the Place whatever its lowest severity: %d", queued)
	}

	// 5. turned off, no summary; the API says so
	if w2, m := e.do("PUT", "/api/projects/1/links/week", `{"weekly":false}`, "X-Role", "admin"); w2.Code != 200 || m["weekly"] != false {
		t.Fatalf("off: %d %v", w2.Code, m)
	}
	if w2, _ := e.do("PUT", "/api/projects/1/links/week", `{"weekly":false}`); w2.Code != 403 {
		t.Fatalf("an editor can't: %d", w2.Code)
	}
	if w2, m := e.do("GET", "/api/projects/1/links/week", ``); w2.Code != 200 || m["weekly"] != false || m["week"] == nil {
		t.Fatalf("get: %d %v", w2.Code, m)
	}
	got = nil
	clock = clock.Add(7 * 24 * time.Hour)
	w.Weekly(ctx, 1)
	if len(got) != 0 {
		t.Fatalf("off means off: %+v", got)
	}
}
