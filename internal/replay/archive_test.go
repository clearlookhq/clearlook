package replay

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type memBucket struct {
	mu   sync.Mutex
	objs map[string][]byte
	puts int
}

func (m *memBucket) Put(_ context.Context, k string, b []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.objs == nil {
		m.objs = map[string][]byte{}
	}
	m.objs[k] = append([]byte(nil), b...)
	m.puts++
	return nil
}
func (m *memBucket) Get(_ context.Context, k string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.objs[k]
	if !ok {
		return nil, errors.New("no such key")
	}
	return b, nil
}
func (m *memBucket) Delete(_ context.Context, k string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.objs, k)
	return nil
}

func TestPackRoundTrip(t *testing.T) {
	in := map[string][]byte{"b.json.zst": []byte("BBB"), "a.json.zst": []byte("A"), "c.json.zst": {}}
	p, err := decodePack(encodePack(in))
	if err != nil {
		t.Fatal(err)
	}
	for f, want := range in {
		got, ok := p.chunk(f)
		if !ok || !bytes.Equal(got, want) {
			t.Fatalf("%s: %q", f, got)
		}
	}
	if _, err := decodePack([]byte("nope")); err == nil {
		t.Fatal("garbage accepted")
	}
	bad := encodePack(in)
	if _, err := decodePack(bad[:len(bad)-2]); err == nil {
		t.Fatal("cut-short pack accepted")
	}
}

func TestArchiveOnePutPerRecording(t *testing.T) {
	s, mux := setup(t)
	if _, err := s.Meta.Exec(`CREATE TABLE replay_archive (project_id INTEGER NOT NULL, session_id TEXT NOT NULL, key TEXT NOT NULL, bytes INTEGER NOT NULL, chunks INTEGER NOT NULL, archived_at TEXT NOT NULL, PRIMARY KEY (project_id, session_id))`); err != nil {
		t.Fatal(err)
	}
	bucket := &memBucket{}
	var classA, classB int
	s.Archive = &Archive{Bucket: bucket, Idle: time.Hour, Ops: func(_ context.Context, a, b int, _ int64) { classA += a; classB += b }}
	do(t, mux, "PATCH", "/api/projects/1/replay-settings", strings.NewReader(`{"enabled":true}`))
	now := time.Now().UnixMilli()
	post := func(seq string, ts int64) {
		raw, _ := json.Marshal([]map[string]any{{"type": 4, "timestamp": ts, "data": map[string]any{"href": "https://a.test/", "width": 800, "height": 600}}, {"type": 2, "timestamp": ts + 1, "data": map[string]any{}}})
		url := "/v1/r?k=pk_test&s=" + sid + "&w=win1&q=" + seq + "&t=" + time.Now().UTC().Format(time.RFC3339Nano)
		if code, b := do(t, mux, "POST", url, bytes.NewReader(raw)); code != 200 {
			t.Fatalf("chunk %s: %d %s", seq, code, b)
		}
	}
	for i, seq := range []string{"0", "1", "2"} {
		post(seq, now+int64(i)*1000)
	}
	ctx := context.Background()
	// still recording: nothing packed
	if n, _ := s.ArchivePass(ctx); n != 0 || bucket.puts != 0 {
		t.Fatalf("packed too early: %d", n)
	}
	s.Archive.Idle = time.Nanosecond
	if n, err := s.ArchivePass(ctx); n != 1 || err != nil {
		t.Fatalf("pass: %d %v", n, err)
	}
	if bucket.puts != 1 || classA != 1 {
		t.Fatalf("one PUT for three chunks: puts %d, class A %d", bucket.puts, classA)
	}
	dir := filepath.Join(s.Dir, "1", sid)
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("local chunks should be gone")
	}
	// playback still works, from the one object, read once
	code, b := do(t, mux, "GET", "/api/projects/1/replays/"+sid, nil)
	if code != 200 {
		t.Fatalf("detail: %d %s", code, b)
	}
	var d struct {
		Chunks []struct {
			File string `json:"file"`
		} `json:"chunks"`
	}
	json.Unmarshal(b, &d)
	if len(d.Chunks) != 3 {
		t.Fatalf("chunks: %s", b)
	}
	for _, c := range d.Chunks {
		if code, b := do(t, mux, "GET", "/api/projects/1/replays/"+sid+"/chunks/"+c.File, nil); code != 200 || !strings.Contains(string(b), `"type":4`) {
			t.Fatalf("chunk from pack: %d %s", code, b)
		}
	}
	if classB != 1 {
		t.Fatalf("the object is read once and cached: %d reads", classB)
	}
	// the visitor comes back: a late chunk lands locally, the next pass repacks all four
	post("3", now+60_000)
	if n, _ := s.ArchivePass(ctx); n != 1 || bucket.puts != 2 {
		t.Fatalf("repack: %d puts %d", n, bucket.puts)
	}
	p, _ := decodePack(bucket.objs[archiveKey(1, sid)])
	if len(p.index) != 4 {
		t.Fatalf("repacked chunks: %d", len(p.index))
	}
	// deleting the recording removes the object too
	if n, err := s.Delete(ctx, 1, []string{sid}); n != 1 || err != nil {
		t.Fatal(n, err)
	}
	if len(bucket.objs) != 0 || s.archived(ctx, 1, sid) != "" {
		t.Fatal("object and row should be gone")
	}
}
