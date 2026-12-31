package shared

import (
	"context"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestSiteGate(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	disk, busy := 50, false
	var admitted []string
	g := &SiteGate{DB: db, Shared: true, now: func() time.Time { return now },
		diskPct: func() (int, bool) { return disk, true }, Busy: func() bool { return busy },
		Admit: func(_ context.Context, w Waiting) (int64, error) {
			admitted = append(admitted, w.Name)
			return int64(100 + len(admitted)), nil
		}}
	tick := func(d time.Duration) { now = now.Add(d); g.Tick(ctx) }

	tick(0)
	if c, _ := g.Closed(); c {
		t.Fatal("open at 50%")
	}
	disk = 85
	tick(time.Minute)
	if c, _ := g.Closed(); c {
		t.Fatal("a signal must hold 15 minutes first")
	}
	tick(15 * time.Minute)
	if c, why := g.Closed(); !c || len(why) != 1 || why[0] != "disk" {
		t.Fatalf("closed for disk: %v %v", c, why)
	}
	a, _ := g.Join(ctx, Waiting{OrgID: 1, UserID: 7, Name: "a.test", Domain: "https://a.test"})
	b, _ := g.Join(ctx, Waiting{OrgID: 2, Name: "b.test", Domain: "https://b.test"})
	if a.Place != 1 || b.Place != 2 {
		t.Fatalf("places: %d %d", a.Place, b.Place)
	}
	// disk clears but ingest is now busy: stays closed, nobody let in
	disk, busy = 50, true
	tick(time.Minute)
	if c, _ := g.Closed(); !c || len(admitted) != 0 {
		t.Fatal("still closed while any signal holds")
	}
	busy = false
	tick(time.Minute)
	if c, _ := g.Closed(); c || len(admitted) != 2 || admitted[0] != "a.test" {
		t.Fatalf("open again: oldest first: %v", admitted)
	}
	l := g.List(ctx, 1)
	if len(l) != 1 || l[0].ProjectID != 101 || l[0].AdmittedAt == "" || g.Waiting(ctx) != 0 {
		t.Fatalf("list: %+v", l)
	}
	g.Shared = false
	disk = 99
	if c, _ := g.Closed(); c {
		t.Fatal("self-hosted: never closed")
	}
}
