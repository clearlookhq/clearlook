package backup

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"filippo.io/age"
	"github.com/johannesboyne/gofakes3"
	"github.com/johannesboyne/gofakes3/backend/s3mem"
	"github.com/minio/minio-go/v7"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestBackupAndRestore(t *testing.T) {
	ctx := context.Background()
	fake := httptest.NewServer(gofakes3.New(s3mem.New()).Server())
	defer fake.Close()
	cfg := Config{URL: "s3://backups/node-1", Endpoint: fake.URL, Region: "us-east-1", AccessKey: "k", SecretKey: "s"}
	cl, bucket, _, err := cfg.bucket()
	if err != nil {
		t.Fatal(err)
	}
	if err := cl.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
		t.Fatal(err)
	}
	id, _ := age.GenerateX25519Identity()
	cfg.Recipient = id.Recipient().String()

	// an install with a team, a secret key file, a recording and some events
	dir := t.TempDir()
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	meta.DB().Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ev.DB().Exec(`INSERT INTO events (id, project_id, event, timestamp, device_id) VALUES (uuid(), 1, 'signup', now(), 'd'), (uuid(), 1, '$pageview', now(), 'd')`); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "instance.key"), []byte("sealing key"), 0o600)
	os.MkdirAll(filepath.Join(dir, "replays", "1"), 0o750)
	os.WriteFile(filepath.Join(dir, "replays", "1", "chunk"), []byte("recording"), 0o600)

	clock := time.Date(2026, 11, 22, 3, 0, 0, 0, time.UTC) // a Sunday
	s := &Service{Cfg: cfg, DataDir: dir, Meta: meta.DB(), Events: ev.DB(), now: func() time.Time { return clock }}
	if r := s.Backup(ctx, true); r.Error != "" || r.Bytes == 0 {
		t.Fatalf("weekly: %+v", r)
	}
	// nine nightly runs: only 7 are kept
	for i := 1; i <= 9; i++ {
		clock = clock.Add(24 * time.Hour)
		if r := s.Backup(ctx, false); r.Error != "" {
			t.Fatalf("nightly %d: %+v", i, r)
		}
	}
	names, _ := List(ctx, cfg)
	if len(names) != 8 {
		t.Fatalf("want 7 nightly + 1 weekly, have %d: %v", len(names), names)
	}
	if last, ok := Last(ctx, meta.DB()); !ok || last.Weekly || last.Name == "" {
		t.Fatalf("last %+v", last)
	}
	ev.Close()
	meta.Close()

	// the wrong key opens nothing
	other, _ := age.GenerateX25519Identity()
	if _, err := Restore(ctx, cfg, other, "", t.TempDir(), nil); err == nil {
		t.Fatal("restored with the wrong key")
	}
	// the newest nightly copy, with events from the weekly one
	to := filepath.Join(t.TempDir(), "restored")
	note, err := Restore(ctx, cfg, id, "", to, func(exp string) error {
		os.MkdirAll(filepath.Join(to, "events"), 0o750)
		ev2, _, err := tiny.OpenEvents(ctx, to, 128, 1)
		if err != nil {
			return err
		}
		defer ev2.Close()
		return ImportEvents(ctx, ev2.DB(), exp)
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Log(note)
	meta2, _, err := tiny.OpenMeta(ctx, to)
	if err != nil {
		t.Fatal(err)
	}
	defer meta2.Close()
	var org string
	meta2.DB().QueryRow(`SELECT name FROM organisations WHERE id = 1`).Scan(&org)
	if org != "Acme" {
		t.Fatalf("settings not restored: %q", org)
	}
	if b, _ := os.ReadFile(filepath.Join(to, "instance.key")); string(b) != "sealing key" {
		t.Fatal("instance key not restored")
	}
	if b, _ := os.ReadFile(filepath.Join(to, "replays", "1", "chunk")); string(b) != "recording" {
		t.Fatal("recording not restored")
	}
	ev3, _, err := tiny.OpenEvents(ctx, to, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer ev3.Close()
	var n int
	ev3.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = 1`).Scan(&n)
	if n != 2 {
		t.Fatalf("events restored: %d", n)
	}
	// restoring over an install is refused
	if _, err := Restore(ctx, cfg, id, "", to, nil); err == nil {
		t.Fatal("restored over an existing install")
	}
}
