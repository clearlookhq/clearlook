package sqlq

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func setup(t *testing.T) (*Service, *tiny.Events) {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev.Close() })
	now := time.Now().UnixMilli()
	add := func(pid int64, user, name string, n int) {
		var rows []store.Event
		for i := 0; i < n; i++ {
			rows = append(rows, store.Event{ID: uuid.NewString(), Event: name, Timestamp: now - int64(i)*1000, ReceivedAt: now, DeviceID: "d-" + user, UserID: user,
				SessionID: "s-" + user, TrackingMode: "identified", Properties: map[string]any{"plan": "Pro"}, AccountIDs: map[string]string{}})
		}
		if _, err := ev.Append(ctx, uuid.NewString(), store.Scope{ProjectID: pid, Environment: "production"}, rows); err != nil {
			t.Fatal(err)
		}
	}
	add(1, "ana", "$pageview", 3)
	add(1, "ben", "signed_up", 2)
	add(2, "secret", "$pageview", 50) // another project: never readable from project 1
	return &Service{Events: ev.DB(), Who: func(*http.Request) int64 { return 1 }}, ev
}

func TestRunsWithinTheProject(t *testing.T) {
	s, ev := setup(t)
	ctx := context.Background()
	res, err := s.Run(ctx, 1, "SELECT event, count(*) AS n, count(DISTINCT person) AS people FROM events GROUP BY 1 ORDER BY 1")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 2 || fmt.Sprint(res.Rows[0][1]) != "3" || res.Columns[0].Name != "event" {
		t.Fatalf("rows %v cols %v", res.Rows, res.Columns)
	}
	res, err = s.Run(ctx, 1, "WITH p AS (SELECT * FROM persons) SELECT count(*) FROM p")
	if err != nil || fmt.Sprint(res.Rows[0][0]) != "2" {
		t.Fatalf("persons: %v %v", res, err)
	}
	res, err = s.Run(ctx, 1, "SELECT properties->>'plan' AS plan FROM events LIMIT 1")
	if err != nil || fmt.Sprint(res.Rows[0][0]) != "Pro" {
		t.Fatalf("json: %v %v", res, err)
	}
	// the views never outlive the run: the app's own events table still holds every project
	var all int
	ev.DB().QueryRow(`SELECT count(*) FROM events`).Scan(&all)
	if all != 55 {
		t.Fatalf("after a run, events has %d rows for the app, want 55", all)
	}
}

func TestRefused(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	for _, q := range []string{
		"SELECT * FROM main.events",
		"SELECT * FROM memory.main.events",
		"SELECT count(*) FROM error_events",
		"SELECT * FROM device_owner",
		"SELECT * FROM 'secrets.csv'",
		"SELECT * FROM read_csv('/etc/passwd')",
		"SELECT * FROM duckdb_tables()",
		"SELECT getenv('HOME')",
		"SELECT current_setting('memory_limit')",
		"SELECT * FROM information_schema.tables",
		"WITH heatmap_events AS (SELECT * FROM heatmap_events) SELECT * FROM heatmap_events",
		"WITH x AS (SELECT * FROM main.events) SELECT * FROM x",
		"SELECT * FROM events; DROP TABLE events",
		"DROP TABLE events",
		"ATTACH 'x.db'",
		"COPY (SELECT 1) TO 'out.csv'",
		"INSERT INTO cohort_members VALUES (1, 1, 'x', now())",
		"SELECT * FROM (SELECT * FROM glob('*'))",
		"SELECT query('SELECT 1')",
	} {
		_, err := s.Run(ctx, 1, q)
		var qe *QueryError
		if err == nil || !errors.As(err, &qe) {
			t.Errorf("not refused: %s (%v)", q, err)
		}
	}
	// nothing from project 2 ever shows
	res, err := s.Run(ctx, 1, "SELECT count(*) FROM events WHERE user_id = 'secret'")
	if err != nil || fmt.Sprint(res.Rows[0][0]) != "0" {
		t.Fatalf("leak: %v %v", res, err)
	}
}

func TestErrorsSayWhere(t *testing.T) {
	s, _ := setup(t)
	ctx := context.Background()
	_, err := s.Run(ctx, 1, "SELECT event\nFROM events\nWHERE nope = 1")
	var qe *QueryError
	if !errors.As(err, &qe) || qe.Line != 3 || !strings.Contains(strings.ToLower(qe.Message), "nope") {
		t.Fatalf("binder error: %#v", err)
	}
	_, err = s.Run(ctx, 1, "SELECT event\nFROMM events")
	if !errors.As(err, &qe) || qe.Line != 2 {
		t.Fatalf("parse error: %#v", err)
	}
	_, err = s.Run(ctx, 1, "SELECT 1\nFROM nothing_here")
	if !errors.As(err, &qe) || qe.Line != 2 || qe.Column != 6 {
		t.Fatalf("unknown view: %#v", err)
	}
}
