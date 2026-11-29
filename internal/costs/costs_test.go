package costs

import (
	"context"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestReport(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	s := &Service{Meta: db, now: func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC) },
		Gate: func(context.Context) (bool, []string, int) { return true, []string{"disk"}, 4 }}
	db.Exec(`INSERT INTO site_usage (project_id, feature, month, used) VALUES (1, 'events', '2026-11', 70000), (2, 'events', '2026-11', 30000), (1, 'errors', '2026-11', 12), (1, 'replays', '2026-11', 40), (1, 'events', '2026-10', 5)`)
	db.Exec(`INSERT INTO site_totals (project_id, feature, day, name, n) VALUES (1, 'events', '2026-11-28', 'x', 9)`)
	db.Exec(`INSERT INTO replay_archive (project_id, session_id, key, bytes, chunks, archived_at) VALUES (1, 's', 'k', ?, 3, 'x')`, int64(12)<<30)
	db.Exec(`INSERT INTO email_budget (day, kind, sent) VALUES ('2026-11-02', 'code', 5), ('2026-11-20', 'alert', 2)`)
	s.CountR2(ctx, 3, 10, 100)
	s.CountR2(ctx, 1, 0, 50)
	r := s.Report(ctx)
	m := r.Months[0]
	if m.Month != "2026-11" || m.Events != 100000 || m.Errors != 12 || m.Replays != 40 || m.Totals != 9 || m.ClassA != 4 || m.ClassB != 10 || m.BytesIn != 150 || m.Emails != 7 {
		t.Fatalf("november: %+v", m)
	}
	if r.Months[1].Events != 5 || len(r.Months) != 6 {
		t.Fatalf("october: %+v", r.Months[1])
	}
	// 12 GB stored: 2 GB over the free 10, at $0.015
	if m.R2EstimateU != 0.03 || r.ReplayObjects != 1 {
		t.Fatalf("estimate: %v", m.R2EstimateU)
	}
	if Estimate(0, 2_000_000, 20_000_000) != 8.1 {
		t.Fatal(Estimate(0, 2_000_000, 20_000_000))
	}
	if r.Gate["closed"] != true || r.Gate["waiting"] != 4 {
		t.Fatalf("gate: %v", r.Gate)
	}
}
