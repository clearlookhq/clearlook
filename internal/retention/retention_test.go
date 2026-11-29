package retention

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func setup(t *testing.T) (*Service, context.Context) {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	// an install that already had project 1 before this release
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name, timezone) VALUES (1, 1, 'Site', 'UTC'), (2, 1, 'Other', 'UTC')`)
	// what migration 0029 does for projects that exist when it runs
	for _, kind := range []string{"errors", "bots"} {
		db.Exec(`INSERT INTO retention_rules (project_id, kind, days, updated_at) SELECT id, ?, NULL, 'now' FROM projects`, kind)
	}
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev.Close() })
	now := time.Now()
	add := func(pid int64, name string, age time.Duration, n int, props map[string]any) {
		var rows []store.Event
		for i := 0; i < n; i++ {
			rows = append(rows, store.Event{ID: uuid.NewString(), Event: name, Timestamp: now.Add(-age).UnixMilli() - int64(i), ReceivedAt: now.UnixMilli(),
				DeviceID: "d1", SessionID: "s1", TrackingMode: "consent_free", Properties: props, AccountIDs: map[string]string{}})
		}
		if _, err := ev.Append(ctx, uuid.NewString(), store.Scope{ProjectID: pid, Environment: "production"}, rows); err != nil {
			t.Fatal(err)
		}
	}
	add(1, "$pageview", time.Hour, 20, map[string]any{"$pathname": "/"})
	add(1, "$autocapture", time.Hour, 30, map[string]any{"tag": "button"})
	add(1, "$autocapture", 200*24*time.Hour, 10, map[string]any{"tag": "a"})
	add(1, "signed_up", 400*24*time.Hour, 5, map[string]any{"plan": "free", "secret": "sk_live_x"})
	add(2, "$autocapture", time.Hour, 7, nil) // another project: never touched
	return &Service{Meta: db, Events: ev.DB(), Who: func(*http.Request) (int64, string) { return 1, "Test" }}, ctx
}

func count(t *testing.T, s *Service, q string, args ...any) int64 {
	var n int64
	if err := s.Events.QueryRow(q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestFilterRules(t *testing.T) {
	for _, f := range []Filter{
		{},                  // nothing said: refused, never "delete everything"
		{From: "last week"}, // not a date
		{From: "2026-03-10", To: "2026-03-01"},
		{Events: []string{"x"}, Property: &struct {
			Key   string `json:"key"`
			Op    string `json:"op"`
			Value string `json:"value"`
		}{Key: `a'); DROP TABLE events; --`, Op: "is", Value: "1"}},
	} {
		if _, _, _, err := f.where(1, "UTC"); err == nil {
			t.Errorf("accepted %+v", f)
		} else {
			var b *badRequest
			if !errors.As(err, &b) {
				t.Errorf("%+v: %v is not a bad request", f, err)
			}
		}
	}
}

func TestBulkDeletion(t *testing.T) {
	s, ctx := setup(t)
	f := Filter{Events: []string{"$autocapture"}}
	p, err := s.preview(ctx, 1, f)
	if err != nil || p.Rows != 40 || len(p.Sample) != 8 || p.Says != "$autocapture" {
		t.Fatalf("preview %+v %v", p, err)
	}
	cond, args, _, _ := f.where(1, "UTC")
	res, _ := s.Meta.Exec(`INSERT INTO data_deletions (project_id, kind, description, created_at) VALUES (1, 'bulk', 'x', 'now')`)
	id, _ := res.LastInsertId()
	s.run(ctx, id, 1, "events", cond, args)
	var status, counts string
	s.Meta.QueryRow(`SELECT status, counts FROM data_deletions WHERE id = ?`, id).Scan(&status, &counts)
	if status != "verified" {
		t.Fatalf("status %s %s", status, counts)
	}
	if n := count(t, s, `SELECT count(*) FROM events WHERE project_id = 1`); n != 25 {
		t.Fatalf("project 1 kept %d events, want 25", n)
	}
	if n := count(t, s, `SELECT count(*) FROM events WHERE project_id = 2`); n != 7 {
		t.Fatalf("another project lost events: %d left, want 7", n)
	}
	// a leaked secret, by property
	f = Filter{Property: &struct {
		Key   string `json:"key"`
		Op    string `json:"op"`
		Value string `json:"value"`
	}{Key: "secret", Op: "is_set"}}
	if p, _ := s.preview(ctx, 1, f); p.Rows != 5 {
		t.Fatalf("property preview %d, want 5", p.Rows)
	}
}

func TestRules(t *testing.T) {
	s, ctx := setup(t)
	rules, _ := s.rules(ctx, 1)
	// a project that existed before this release keeps errors and bots forever until someone says
	if rules["errors"].Days != nil || rules["bots"].Days != nil || rules["events"].Days != nil {
		t.Fatalf("existing project defaults %+v", rules)
	}
	// a project made after it gets the PRD defaults
	s.Meta.Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (3, 1, 'New')`)
	if r, _ := s.rules(ctx, 3); r["errors"].Days == nil || *r["errors"].Days != 90 || r["events"].Days != nil {
		t.Fatalf("new project defaults %+v", r)
	}
	// keep events a year, and autocapture 90 days
	s.Meta.Exec(`INSERT INTO retention_rules (project_id, kind, days, events, updated_at) VALUES (1, 'events', 365, '[]', 'now'), (1, 'events_filter', 90, '["$autocapture"]', 'now')`)
	n, err := s.Apply(ctx, 1)
	if err != nil || n != 15 {
		t.Fatalf("applied %d (%v), want 15 (5 over a year old, 10 old autocapture)", n, err)
	}
	if got := count(t, s, `SELECT count(*) FROM events WHERE project_id = 1`); got != 50 {
		t.Fatalf("kept %d, want 50", got)
	}
	var verified int
	s.Meta.QueryRow(`SELECT count(*) FROM data_deletions WHERE project_id = 1 AND kind = 'retention' AND status = 'verified'`).Scan(&verified)
	if verified != 2 {
		t.Fatalf("%d verified retention records, want 2", verified)
	}
	if n, _ := s.Apply(ctx, 1); n != 0 {
		t.Fatalf("second run removed %d more", n)
	}
}
