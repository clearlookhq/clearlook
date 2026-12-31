package uptime

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestBetween(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	s := &Service{Meta: meta}
	db := s.db()
	db.Exec(`INSERT OR IGNORE INTO organisations (id, name, slug) VALUES (1, 'O', 'o')`)
	db.Exec(`INSERT OR IGNORE INTO projects (id, organisation_id, name) VALUES (1, 1, 'P')`)
	end := now()
	from := end.AddDate(0, 0, -10)
	add := func(id, kind string, began time.Time, paused int) {
		if _, err := db.Exec(`INSERT INTO monitors (id, project_id, name, type, target, paused, created_at, updated_at) VALUES (?1, 1, ?2, ?3, 'https://x.example', ?4, ?5, ?5)`, id, id, kind, paused, iso(began)); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO monitor_state (monitor_id, status, since) VALUES (?, 'up', ?)`, id, iso(began)); err != nil {
			t.Fatal(err)
		}
	}
	out := func(id, m string, a, b time.Time, wrong int) {
		if _, err := db.Exec(`INSERT INTO uptime_outages (id, monitor_id, started_at, confirmed_at, ended_at, cause, summary, false_alarm) VALUES (?, ?, ?, ?, ?, 'timeout', '', ?)`, id, m, iso(a), iso(a), iso(b), wrong); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Between(ctx, 1, "", from, end, time.UTC); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("nothing watched: %v", err)
	}
	add("site", "http", from.AddDate(0, 0, -20), 0)
	add("late", "tcp", end.AddDate(0, 0, -5), 0)
	add("cert", "ssl", from, 0) // says nothing about being up
	add("off", "http", from, 1)
	day := end.AddDate(0, 0, -3)
	out("a", "site", day, day.Add(36*time.Minute), 0)
	out("b", "site", day.Add(-24*time.Hour), day.Add(-20*time.Hour), 1) // a false alarm
	out("c", "site", from.Add(-time.Hour), from.Add(time.Hour), 0)      // only what falls inside counts
	out("d", "off", day, day.Add(9*time.Hour), 0)

	r, err := s.Between(ctx, 1, "", from, end, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if r.Checks != 2 || r.Down != 96*time.Minute || r.Name != "" {
		t.Errorf("%+v", r)
	}
	want := 1 - 1.6/(15*24)
	if d := r.Up - want; d > 1e-6 || d < -1e-6 {
		t.Errorf("up %v, want %v", r.Up, want)
	}
	if !r.Since.Equal(day.Add(36*time.Minute).Truncate(time.Millisecond)) && r.Since.Sub(day.Add(36*time.Minute)).Abs() > time.Second {
		t.Errorf("since %v", r.Since)
	}
	var down time.Duration
	for _, d := range r.Days {
		down += d.Down
	}
	if len(r.Days) != 11 || down != 96*time.Minute {
		t.Errorf("%d days, %v", len(r.Days), down)
	}
	if one, err := s.Between(ctx, 1, "late", from, end, time.UTC); err != nil || one.Up != 1 || one.Name != "late" || one.From.Before(end.AddDate(0, 0, -5).Add(-time.Second)) {
		t.Errorf("%+v %v", one, err)
	}
	if ids, _ := s.Checks(ctx, 1); len(ids) != 2 {
		t.Errorf("%v", ids)
	}
	if _, err := s.Between(ctx, 2, "site", from, end, time.UTC); err == nil {
		t.Error("another project's check")
	}
}
