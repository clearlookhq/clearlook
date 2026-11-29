package status

import (
	"context"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// IN-4: a window that has started moves to in progress and puts its components in maintenance
// (left out of uptime); one that has ended completes; one in the future changes nothing yet
func TestMaintenanceClock(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	db.ExecContext(ctx, `INSERT INTO organisations (id, name, slug) VALUES (1, 'o', 'o')`)
	db.ExecContext(ctx, `INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'p')`)
	if _, err := db.ExecContext(ctx, `INSERT INTO status_pages (id, project_id, name, slug, created_at, updated_at) VALUES ('sp', 1, 'Site', 'site', '2026-01-01', '2026-01-01')`); err != nil {
		t.Fatal(err)
	}
	win := func(id, comps string, from, to time.Duration) {
		t.Helper()
		if _, err := db.ExecContext(ctx, `INSERT INTO status_incidents (id, page_id, title, impact, state, components, starts_at, ends_at, created_at) VALUES (?, 'sp', 'Upgrade', 'maintenance', 'scheduled', ?, ?, ?, ?)`,
			id, comps, iso(now().Add(from)), iso(now().Add(to)), iso(now())); err != nil {
			t.Fatal(err)
		}
	}
	win("running", `["api"]`, -time.Hour, time.Hour)
	win("over", `["web"]`, -3*time.Hour, -2*time.Hour)
	win("later", `[]`, time.Hour, 2*time.Hour)
	under := maintenanceNow(ctx, db, "sp")
	if !under["api"] || under["web"] || under["*"] {
		t.Fatalf("under %v", under)
	}
	state := func(id string) string {
		var s string
		db.QueryRowContext(ctx, `SELECT state FROM status_incidents WHERE id = ?`, id).Scan(&s)
		return s
	}
	if state("running") != "in_progress" || state("over") != "completed" || state("later") != "scheduled" {
		t.Fatalf("states %s %s %s", state("running"), state("over"), state("later"))
	}
	// the clock again: no second "started" update
	maintenanceNow(ctx, db, "sp")
	var n int
	db.QueryRowContext(ctx, `SELECT count(*) FROM status_incident_updates WHERE incident_id = 'running'`).Scan(&n)
	if n != 1 {
		t.Fatalf("updates %d", n)
	}
}
