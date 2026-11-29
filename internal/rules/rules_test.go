package rules

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/notify"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// A week of steady traffic, then a quiet hour: traffic_drop fires once, and resolves when visitors
// come back; tracking_stopped fires on an empty hour; an error burst trips error_spike; a switched
// off rule stays silent and a gate drops its signal but never a resolve.
func TestDetectors(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'O', 'o')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'Site')`)

	now := time.Date(2026, 11, 20, 15, 30, 0, 0, time.UTC)
	var sigs []notify.Signal
	s := &Service{Meta: db, Events: ev.DB(), Emit: func(_ context.Context, x notify.Signal) { sigs = append(sigs, x) }, Now: func() time.Time { return now }}

	sc := store.Scope{ProjectID: 1, Environment: "production"}
	n := 0
	add := func(at time.Time, devices int) {
		var rows []store.Event
		for i := 0; i < devices; i++ {
			n++
			rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", n), Event: "$pageview", Timestamp: at.UnixMilli(), ReceivedAt: at.UnixMilli(),
				DeviceID: fmt.Sprintf("d%d", i), Properties: map[string]any{}, AccountIDs: map[string]string{}})
		}
		if _, err := ev.Append(ctx, fmt.Sprint("b", n), sc, rows); err != nil {
			t.Fatal(err)
		}
	}
	// 9 days of 40 visitors in every hour, ending two hours ago
	for h := 9 * 24; h >= 2; h-- {
		add(now.Add(-time.Duration(h)*time.Hour+10*time.Minute), 40)
	}
	// the hour just ended: 5 visitors
	add(now.Add(-20*time.Minute), 5)

	s.CheckAll(ctx)
	if !fired(sigs, "rule:traffic_drop") {
		t.Fatalf("traffic drop did not fire: %+v", sigs)
	}
	if fired(sigs, "rule:tracking_stopped") {
		t.Fatal("tracking_stopped fired though 5 visitors arrived")
	}
	// visitors return: the next check resolves it
	add(now.Add(-5*time.Minute), 45)
	sigs = nil
	s.CheckAll(ctx)
	if !resolved(sigs, "rule:traffic_drop") {
		t.Fatalf("traffic drop did not resolve: %+v", sigs)
	}

	// an hour later with nothing at all: tracking stopped
	now = now.Add(70 * time.Minute)
	sigs = nil
	s.CheckAll(ctx)
	if !fired(sigs, "rule:tracking_stopped") {
		t.Fatalf("tracking_stopped did not fire: %+v", sigs)
	}

	// an error burst
	var errs []store.ErrorRow
	for i := 0; i < 30; i++ {
		errs = append(errs, store.ErrorRow{ID: fmt.Sprintf("0193a0b0-0000-7000-9000-%012d", i), ProjectID: 1, Environment: "production", IssueID: "iss", Level: "error",
			Timestamp: now.Add(-5 * time.Minute), ReceivedAt: now, Occurrences: 1, Properties: "{}", Frames: "[]"})
	}
	if err := ev.AppendErrors(ctx, "e1", errs); err != nil {
		t.Fatal(err)
	}
	sigs = nil
	s.CheckAll(ctx)
	if !fired(sigs, "rule:error_spike") {
		t.Fatalf("error spike did not fire: %+v", sigs)
	}

	// switching a rule off: no more checks, and the gate drops firing signals only
	db.Exec(`INSERT INTO alert_rules (project_id, kind, enabled, params, updated_at) VALUES (1, 'site_down', 0, '{}', 'x')`)
	sigs = nil
	s.Gate(ctx, "site_down", notify.Signal{ProjectID: 1, DedupKey: "uptime:m", Firing: true})
	s.Gate(ctx, "site_down", notify.Signal{ProjectID: 1, DedupKey: "uptime:m", Firing: false})
	if len(sigs) != 1 || sigs[0].Firing {
		t.Fatalf("gate: %+v", sigs)
	}

	// every check was recorded
	var checks int
	db.QueryRow(`SELECT count(*) FROM alert_rule_checks WHERE project_id = 1`).Scan(&checks)
	if checks == 0 {
		t.Fatal("no checks recorded")
	}
}

func fired(xs []notify.Signal, key string) bool {
	for _, x := range xs {
		if x.DedupKey == key && x.Firing {
			return true
		}
	}
	return false
}

func resolved(xs []notify.Signal, key string) bool {
	for _, x := range xs {
		if x.DedupKey == key && !x.Firing {
			return true
		}
	}
	return false
}
