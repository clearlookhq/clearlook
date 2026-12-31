package staff

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestAlerts(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	var sent []string
	g := &Gate{DB: db, Emails: map[string]bool{"boss@clearlook.dev": true}, Mail: func(_ context.Context, _ []string, subject, _ string) error {
		sent = append(sent, subject)
		return nil
	}}
	clock := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC) // 07:00 Lagos: before the digest
	a := &Alerts{Gate: g, Now: func() time.Time { return clock }}
	sample := func(metric string, v float64) {
		db.Exec(`INSERT OR REPLACE INTO admin_minute (time, metric, value) VALUES (?, ?, ?)`, clock.Format(time.RFC3339), metric, v)
	}
	// the disk at 5%: red, sent at once
	sample("disk_free_pct", 5)
	a.Tick(ctx)
	if len(sent) != 1 || !strings.Contains(sent[0], "disk is nearly full") {
		t.Fatalf("red not sent once: %v", sent)
	}
	// amber (email used its fallback) before 08:00 Lagos: no email of its own
	db.Exec(`INSERT INTO admin_daily (date, metric, dimension, value) VALUES (?, 'mail', 'sent_fallback', 3)`, clock.Format("2006-01-02"))
	a.Tick(ctx)
	if len(sent) != 1 {
		t.Fatalf("amber sent on its own: %v", sent)
	}
	// an hour later (08:00 Lagos), after a restart: the red one is not sent again; the digest goes
	clock = clock.Add(time.Hour)
	sample("disk_free_pct", 5)
	(&Alerts{Gate: g, Now: func() time.Time { return clock }}).Tick(ctx)
	if len(sent) != 2 || !strings.Contains(sent[1], "this morning") {
		t.Fatalf("want only the morning digest after the red one: %v", sent)
	}
	a.Tick(ctx)
	if len(sent) != 2 {
		t.Fatalf("digest sent twice in a day: %v", sent)
	}
	// the disk recovers: one "back to normal"
	clock = clock.Add(10 * time.Minute)
	sample("disk_free_pct", 60)
	a.Tick(ctx)
	if len(sent) != 3 || !strings.HasPrefix(sent[2], "Back to normal") {
		t.Fatalf("no back to normal: %v", sent)
	}
}

func TestRestartsSkipCleanStops(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	var to []string
	g := &Gate{DB: db, Emails: map[string]bool{"boss@clearlook.dev": true}, MailTo: []string{"alerts@clearlook.dev"}, Mail: func(_ context.Context, rcpt []string, _, _ string) error {
		to = rcpt
		return nil
	}}
	clock := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	a := &Alerts{Gate: g, Now: func() time.Time { return clock }}
	at := func(min int, metric string, v float64) {
		db.Exec(`INSERT OR REPLACE INTO admin_minute (time, metric, value) VALUES (?, ?, ?)`, clock.Add(time.Duration(min-600)*time.Minute).Format(time.RFC3339), metric, v)
	}
	has := func() bool {
		for _, f := range a.Check(ctx) {
			if f.Key == "restarts" {
				return true
			}
		}
		return false
	}
	// two deploys: each stop is clean, one restart lands in the stop's own minute
	at(0, "uptime_seconds", 5000)
	at(1, "clean_stop", 1)
	at(2, "uptime_seconds", 30)
	at(100, "uptime_seconds", 6000)
	at(101, "clean_stop", 1)
	at(101, "uptime_seconds", 10)
	if has() {
		t.Fatal("deploys counted as restarts")
	}
	// two crashes: no clean stop before either
	at(200, "uptime_seconds", 6000)
	at(201, "uptime_seconds", 20)
	at(300, "uptime_seconds", 6000)
	at(301, "uptime_seconds", 20)
	if !has() {
		t.Fatal("crashes not counted")
	}
	a.Tick(ctx)
	if len(to) != 1 || to[0] != "alerts@clearlook.dev" {
		t.Fatalf("alert went to %v, want PLATFORM_ADMIN_MAIL_TO", to)
	}
}

// TestMachineMemory: free memory under 150 MB (or swap over 200 MB) for every reading of 5 minutes
// pages at once; a single low reading does not
func TestMachineMemory(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	clock := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	a := &Alerts{Gate: &Gate{DB: db}, Now: func() time.Time { return clock }}
	at := func(ago time.Duration, metric string, mb float64) {
		db.Exec(`INSERT OR REPLACE INTO admin_minute (time, metric, value) VALUES (?, ?, ?)`, clock.Add(-ago).Format(time.RFC3339), metric, mb*1048576)
	}
	has := func() (Finding, bool) {
		for _, f := range a.Check(ctx) {
			if f.Key == "machine_memory" {
				return f, true
			}
		}
		return Finding{}, false
	}
	at(time.Minute, "mem_available_bytes", 120)
	if _, ok := has(); ok {
		t.Fatal("one low reading paged")
	}
	at(2*time.Minute, "mem_available_bytes", 300)
	if _, ok := has(); ok {
		t.Fatal("paged although memory was fine 2 minutes ago")
	}
	at(2*time.Minute, "mem_available_bytes", 140)
	at(3*time.Minute, "mem_available_bytes", 130)
	f, ok := has()
	if !ok || f.Level != "red" || f.Number != "120 MB available" {
		t.Fatalf("low memory: %+v %v", f, ok)
	}
	at(time.Minute, "mem_available_bytes", 400)
	at(2*time.Minute, "mem_available_bytes", 400)
	at(3*time.Minute, "mem_available_bytes", 400)
	at(time.Minute, "swap_used_bytes", 230)
	at(2*time.Minute, "swap_used_bytes", 210)
	if f, ok := has(); !ok || f.Number != "230 MB of swap in use" {
		t.Fatalf("swap: %+v %v", f, ok)
	}
}
