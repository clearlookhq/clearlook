package admin

import (
	"context"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// TestPurgeSamples: sample projects go with their rows and events; real sites stay
func TestPurgeSamples(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	db := e.api.Meta.DB()
	e.api.EventsDB = e.ev.DB()
	e.api.DataDir = t.TempDir()
	if _, err := db.Exec(`INSERT INTO projects (id, organisation_id, name, settings) VALUES (9, 1, 'Demo', '{"demo":{"status":"ready"}}')`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO insights (project_id, name, query_spec) VALUES (9, 'Sample insight', '{}')`); err != nil {
		t.Fatal(err)
	}
	ev := func(id string, pid int64) {
		at := time.Now().Add(-time.Hour)
		if _, err := e.ev.Append(ctx, "b"+id, store.Scope{ProjectID: pid, Environment: "production"}, []store.Event{{ID: id, Event: "$pageview", Timestamp: at.UnixMilli(), ReceivedAt: at.UnixMilli(),
			DeviceID: "d1", TsStatus: "ok", TrackingMode: "consent_free", AccountIDs: map[string]string{}, Properties: map[string]any{}}}); err != nil {
			t.Fatal(err)
		}
	}
	ev("00000000-0000-0000-0000-0000000000b1", 1)
	ev("00000000-0000-0000-0000-0000000000b9", 9)
	count := func(q string, args ...any) (n int) {
		db.QueryRow(q, args...).Scan(&n)
		return
	}
	evCount := func(pid int64) (n int) {
		e.ev.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = $1`, pid).Scan(&n)
		return
	}
	e.api.PurgeSamples(ctx)
	if count(`SELECT count(*) FROM projects WHERE id = 9`) != 0 || count(`SELECT count(*) FROM insights WHERE project_id = 9`) != 0 {
		t.Fatal("sample rows left")
	}
	if count(`SELECT count(*) FROM projects WHERE id = 1`) != 1 || evCount(1) != 1 {
		t.Fatal("a real site was touched")
	}
	if evCount(9) != 0 || count(`SELECT passes FROM purge_queue WHERE project_id = 9`) != 1 {
		t.Fatalf("sample events %d", evCount(9))
	}
	e.api.PurgeSamples(ctx) // again: nothing to do
	if count(`SELECT count(*) FROM projects`) < 1 {
		t.Fatal("second run removed something")
	}
}
