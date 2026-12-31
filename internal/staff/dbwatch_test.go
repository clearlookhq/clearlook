package staff

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestDBWatch(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	db := meta.DB()
	var sent []string
	g := &Gate{DB: db, Emails: map[string]bool{"boss@clearlook.dev": true}, Mail: func(_ context.Context, _ []string, subject, body string) error {
		sent = append(sent, subject+" | "+body)
		return nil
	}}
	clock := time.Date(2026, 12, 17, 19, 35, 0, 0, time.UTC)
	w := &DBWatch{Alerts: &Alerts{Gate: g}, Now: func() time.Time { return clock }}
	step := func(n int) {
		for i := 0; i < n; i++ {
			w.Tick(ctx)
			clock = clock.Add(30 * time.Second)
		}
	}
	step(3)
	if len(sent) != 0 {
		t.Fatalf("healthy database alerted: %v", sent)
	}
	// reads start failing (the table can't be found: the same as reads cut short)
	if _, err := db.Exec(`ALTER TABLE users RENAME TO users_gone`); err != nil {
		t.Fatal(err)
	}
	step(2)
	if len(sent) != 0 {
		t.Fatalf("alerted before 3 failed checks: %v", sent)
	}
	step(1)
	if len(sent) != 1 || !strings.Contains(sent[0], "database is failing reads") || !strings.Contains(sent[0], "since 17 Dec 19:36 UTC") || !strings.Contains(sent[0], "systemctl restart platform") {
		t.Fatalf("red alert not sent once with the start time and the fix: %v", sent)
	}
	step(20) // 10 minutes more: no repeat inside the hour
	if len(sent) != 1 {
		t.Fatalf("repeated inside the hour: %d", len(sent))
	}
	clock = clock.Add(time.Hour)
	step(1)
	if len(sent) != 2 {
		t.Fatalf("no hourly reminder: %d", len(sent))
	}
	db.Exec(`ALTER TABLE users_gone RENAME TO users`)
	step(1)
	if len(sent) != 3 || !strings.Contains(sent[2], "Back to normal") {
		t.Fatalf("no back to normal: %v", sent)
	}
	step(5)
	if len(sent) != 3 {
		t.Fatalf("mail after recovery: %d", len(sent))
	}
}
