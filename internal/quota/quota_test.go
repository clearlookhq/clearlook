package quota

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestSiteCaps(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'A', 'a'), (2, 'B', 'b')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (10, 1, 's1'), (11, 1, 's2'), (20, 2, 'other')`)
	Enabled = true
	defer func() { Enabled = false }()
	db.Exec(`INSERT INTO tenant_quotas (organisation_id, events_month) VALUES (1, 1000)`) // a grant: 1,000 per site

	now := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	m := &Meter{DB: db, now: func() time.Time { return now }}
	m.Add(ctx, 10, Events, 800)
	m.Add(ctx, 11, Events, 300) // caps are per site: s2 is not near its cap
	m.Flush(ctx)
	site := func(u Usage, pid int64, f string) FeatureUsage {
		for _, s := range u.Sites {
			if s.ProjectID == pid {
				for _, x := range s.Features {
					if x.Feature == f {
						return x
					}
				}
			}
		}
		t.Fatalf("no %s for %d", f, pid)
		return FeatureUsage{}
	}
	u := m.UsageOf(ctx, 1)
	if f := site(u, 10, Events); f.Used != 800 || f.State != "warn" || f.Cap != 1000 {
		t.Fatalf("80%%: %+v", f)
	}
	if f := site(u, 11, Events); f.State != "ok" {
		t.Fatalf("s2 is its own meter: %+v", f)
	}
	if u.State != "warn" || u.Upsell != Upsell {
		t.Fatalf("team state is the worst site: %+v", u)
	}
	m.Add(ctx, 10, Events, 250)
	m.Flush(ctx)
	if m.Mode(ctx, 10, Events) != Totals || m.Mode(ctx, 11, Events) != Store || m.Mode(ctx, 10, Errors) != Store {
		t.Fatal("at the cap: s1 events count totals only; s2 and s1's errors carry on")
	}
	if f := site(m.UsageOf(ctx, 1), 10, Events); f.State != "totals" || f.Until == "" {
		t.Fatalf("totals: %+v", f)
	}
	// totals are counted per day and name, never stored as detail
	m.Count(ctx, 10, Events, "signup", 3)
	m.Count(ctx, 10, Events, "signup", 2)
	m.Flush(ctx)
	var n int
	db.QueryRow(`SELECT n FROM site_totals WHERE project_id = 10 AND feature = 'events' AND day = '2026-11-10' AND name = 'signup'`).Scan(&n)
	if n != 5 {
		t.Fatalf("totals: %d", n)
	}
	now = now.Add(7*24*time.Hour + time.Minute)
	m.Flush(ctx)
	if m.Allow(ctx, 10, Events) || !m.Allow(ctx, 11, Events) || !m.Allow(ctx, 20, Events) || !m.Allow(ctx, 10, Replays) {
		t.Fatal("after 7 days: only s1's events pause")
	}
	if f := site(m.UsageOf(ctx, 1), 10, Events); f.State != "paused" || f.Until != "2026-12-01T00:00:00Z" {
		t.Fatalf("paused: %+v", f)
	}
	// replays and errors use their own defaults (1,000 and 10,000)
	m.Add(ctx, 20, Replays, 1000)
	m.Add(ctx, 20, Errors, 9999)
	m.Flush(ctx)
	if m.Mode(ctx, 20, Replays) != Totals || m.Mode(ctx, 20, Errors) != Store {
		t.Fatal("replay cap 1,000; errors under 10,000")
	}
	// a new month starts clean
	now = time.Date(2026, 12, 1, 0, 5, 0, 0, time.UTC)
	m.Flush(ctx)
	if !m.Allow(ctx, 10, Events) || m.Mode(ctx, 20, Replays) != Store || m.UsageOf(ctx, 1).State != "ok" {
		t.Fatal("new month should allow again")
	}

	// team counts: 3 sites by default (team 2 has 1); a grant raises it
	db.Exec(`INSERT INTO projects (organisation_id, name) VALUES (2, 'x'), (2, 'y')`)
	if ok, msg := Room(ctx, db, 2, "projects"); ok || msg == "" {
		t.Fatalf("4th site should be refused: %v %q", ok, msg)
	}
	db.Exec(`INSERT INTO tenant_quotas (organisation_id, projects) VALUES (2, 5)`)
	if ok, _ := Room(ctx, db, 2, "projects"); !ok {
		t.Fatal("grant should allow a 4th site")
	}
	// monitors: 5 per site, every 5 minutes at most
	if MinInterval(ctx, db, 20) != 300 {
		t.Fatal("monitors every 5 minutes at most")
	}
	for i := 0; i < 5; i++ {
		if _, err := db.Exec(`INSERT INTO monitors (id, project_id, name, type, target, interval_s, created_at, updated_at) VALUES (?, 20, 'm', 'http', 'https://x.test', 300, 'x', 'x')`, fmt.Sprint("mon_", i)); err != nil {
			t.Fatal(err)
		}
	}
	if ok, msg := RoomInProject(ctx, db, 20, "monitors"); ok || msg == "" {
		t.Fatal("6th monitor on a site should be refused")
	}
	if ok, _ := RoomInProject(ctx, db, 10, "monitors"); !ok {
		t.Fatal("another site has its own 5")
	}
	if ok, _ := RoomInProject(ctx, db, 10, "experiments"); !ok {
		t.Fatal("no experiments table yet: room")
	}
	if p := Public(); p.EventsMonth != 100_000 || p.ReplaysMonth != 1000 || p.ErrorsMonth != 10_000 || p.Monitors != 5 || p.MonitorMinutes != 5 || p.Experiments != 10 {
		t.Fatalf("public caps: %+v", p)
	}
	Enabled = false
	if ok, _ := Room(ctx, db, 1, "projects"); !ok || MinInterval(ctx, db, 20) != 0 || !m.Allow(ctx, 10, Events) {
		t.Fatal("self-hosted: no limits")
	}
	if comma(1234567) != "1,234,567" {
		t.Fatal(comma(1234567))
	}
}
