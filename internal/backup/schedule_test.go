package backup

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	"github.com/minio/minio-go/v7"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestNextJob(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	cases := []struct{ now, at, job string }{
		{"2026-11-29T13:20:00Z", "2026-11-29T14:17:00Z", "hourly"},
		{"2026-11-29T02:30:00Z", "2026-11-29T03:00:00Z", "weekly"}, // a Sunday
		{"2026-11-30T02:30:00Z", "2026-11-30T03:00:00Z", "daily"},
		{"2026-11-30T03:00:00Z", "2026-11-30T04:17:00Z", "hourly"},       // no hourly at 03:17
		{"2026-11-30T04:20:00Z", "2026-11-30T04:30:00Z", "restore-test"}, // a Monday
		{"2026-12-01T04:20:00Z", "2026-12-01T05:17:00Z", "hourly"},
	}
	for _, c := range cases {
		got, job := nextJob(at(c.now))
		if !got.Equal(at(c.at)) || job != c.job {
			t.Errorf("after %s: got %s %s, want %s %s", c.now, got.Format(time.RFC3339), job, c.at, c.job)
		}
	}
}

func TestHourlyAndRestoreTest(t *testing.T) {
	ctx := context.Background()
	fake := httptest.NewServer(gofakes3.New(s3mem.New()).Server())
	defer fake.Close()
	cfg := Config{URL: "s3://backups/main", Endpoint: fake.URL, Region: "us-east-1", AccessKey: "k", SecretKey: "s"}
	cl, bucket, _, _ := cfg.bucket()
	if err := cl.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	op, _ := age.GenerateX25519Identity() // the operator's key, kept off the server
	cfg.Recipient = op.Recipient().String()

	dir := t.TempDir()
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	meta.DB().Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	if _, err := meta.DB().Exec(`INSERT INTO users (email, is_instance_admin) VALUES ('ops@example.com', 1)`); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()
	ev.DB().Exec(`INSERT INTO events (id, project_id, event, timestamp, device_id) VALUES (uuid(), 1, 'a', now(), 'd'), (uuid(), 1, 'b', now(), 'd'), (uuid(), 1, 'c', now(), 'd')`)
	os.WriteFile(filepath.Join(dir, "instance.key"), []byte("sealing key"), 0o600)

	var mails []string
	clock := time.Date(2026, 11, 30, 3, 0, 0, 0, time.UTC)
	s := &Service{Cfg: cfg, DataDir: dir, Meta: meta.DB(), Events: ev.DB(), now: func() time.Time { return clock },
		Mail: func(_ context.Context, to []string, subject, _ string) error {
			mails = append(mails, subject)
			return nil
		}}

	if r := s.Take(ctx, "daily"); r.Error != "" {
		t.Fatal(r.Error)
	}
	// a setting changes after the nightly copy; the hourly copy has it and no event store
	meta.DB().Exec(`UPDATE organisations SET name = 'Acme Two' WHERE id = 1`)
	clock = clock.Add(time.Hour + 17*time.Minute)
	h := s.Take(ctx, "hourly")
	if h.Error != "" || !strings.Contains(h.Name, "/hourly/") {
		t.Fatalf("hourly %+v", h)
	}
	if last, _ := Last(ctx, meta.DB()); last.Kind != "daily" {
		t.Fatalf("the hourly copy replaced the nightly one in Last: %+v", last)
	}

	// the operator's key restores the nightly copy with the hourly settings on top
	to := filepath.Join(t.TempDir(), "restored")
	note, err := Restore(ctx, cfg, op, "", to, func(exp string) error {
		if _, err := os.Stat(filepath.Join(exp, "events.parquet")); err != nil {
			t.Error("nightly copy has no events")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(note, "/daily/") || !strings.Contains(note, "settings from") {
		t.Fatalf("note: %s", note)
	}
	m2, _, err := tiny.OpenMeta(ctx, to)
	if err != nil {
		t.Fatal(err)
	}
	var org string
	m2.DB().QueryRow(`SELECT name FROM organisations WHERE id = 1`).Scan(&org)
	m2.Close()
	if org != "Acme Two" {
		t.Fatalf("hourly settings not laid on top: %q", org)
	}
	if _, err := os.Stat(filepath.Join(to, testKeyFile)); err == nil {
		t.Fatal("the test key was backed up")
	}

	// the server's own restore test passes, and fails loudly once the copy is broken
	r := s.RestoreTest(ctx)
	if !r.OK || r.Events != 3 || r.Users != 1 {
		t.Fatalf("restore test %+v", r)
	}
	if lt, ok := LastTest(ctx, meta.DB()); !ok || !lt.OK {
		t.Fatalf("last test %+v", lt)
	}
	os.WriteFile(filepath.Join(dir, "instance.key"), []byte("a different key"), 0o600)
	if r := s.RestoreTest(ctx); r.OK || !strings.Contains(r.Error, "instance key") {
		t.Fatalf("broken copy passed: %+v", r)
	}
	if len(mails) != 1 || !strings.Contains(mails[0], "restore test failed") {
		t.Fatalf("mails %v", mails)
	}
}
