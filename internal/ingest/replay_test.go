package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/klauspost/compress/zstd"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// AR-07: truncate one hour of a project's events, replay it, and the ids come back exactly, with no duplicates.
func TestReplayRestoresLostHour(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "events"), 0o755)
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	log, err := tiny.OpenBatchLog(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { log.Close(); ev.Close(); meta.Close() })
	meta.DB().Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	meta.DB().Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'Site')`)
	q := tiny.NewQueue(100)
	w := &Worker{Meta: meta, Events: ev, Log: log, Queue: q}
	w.dec, _ = zstd.NewReader(nil)
	w.seen = newDedup()
	w.sessions = map[string]*session{}
	enc, _ := zstd.NewWriter(nil)

	// three hourly batches of 4 events, received 2 days ago (outside the 24-hour dedup window)
	base := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Hour)
	var all []string
	for h := 0; h < 3; h++ {
		at := base.Add(time.Duration(h) * time.Hour)
		var buf bytes.Buffer
		for i := 0; i < 4; i++ {
			id := uuid.NewString()
			all = append(all, id)
			e := store.Event{ID: id, Event: "$pageview", Timestamp: at.UnixMilli() + int64(i), ReceivedAt: at.UnixMilli() + int64(i), DeviceID: fmt.Sprintf("d%d", i), TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{}}
			b, _ := json.Marshal(e)
			buf.Write(append(b, '\n'))
		}
		bid := uuid.NewString()
		hdr := store.BatchHeader{BatchID: bid, ProjectID: 1, Environment: "production", Kind: "events", ReceivedAt: at.Format(time.RFC3339Nano), ItemCount: 4, Encoding: "ndjson+zstd"}
		loc, err := log.Append(ctx, hdr, enc.EncodeAll(buf.Bytes(), nil))
		if err != nil {
			t.Fatal(err)
		}
		meta.DB().Exec(`INSERT INTO batch_log_index (batch_id, project_id, environment, kind, location, item_count, received_at) VALUES (?, 1, 'production', 'events', ?, 4, ?)`, bid, loc, at.Format(time.RFC3339Nano))
		if err := w.process(ctx, store.QueueMessage{BatchID: bid, ProjectID: 1, Environment: "production", Kind: "events", Location: loc, Count: 4}); err != nil {
			t.Fatal(err)
		}
	}
	ids := func() []string {
		rows, _ := ev.DB().Query(`SELECT CAST(id AS VARCHAR) FROM events WHERE project_id = 1 ORDER BY 1`)
		defer rows.Close()
		var out []string
		for rows.Next() {
			var s string
			rows.Scan(&s)
			out = append(out, s)
		}
		return out
	}
	sort.Strings(all)
	if got := ids(); strings.Join(got, ",") != strings.Join(all, ",") {
		t.Fatalf("before: %d events", len(got))
	}

	// a bug loses the middle hour
	lost := base.Add(time.Hour)
	if _, err := ev.DB().Exec(`DELETE FROM events WHERE received_at >= ? AND received_at < ?`, lost, lost.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if n := len(ids()); n != 8 {
		t.Fatalf("after the loss: %d", n)
	}

	// replay the whole range, lost hour and the two intact ones
	meta.DB().Exec(`UPDATE batch_log_index SET replay = 1, processed_at = NULL`)
	if n := w.QueueReplays(ctx); n != 3 {
		t.Fatalf("queued %d", n)
	}
	if n := w.QueueReplays(ctx); n != 0 {
		t.Fatal("queued twice")
	}
	for i := 0; i < 3; i++ {
		m, _ := q.Pop(ctx)
		if !m.Replay {
			t.Fatal("not marked as a replay")
		}
		if err := w.process(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	if got := ids(); strings.Join(got, ",") != strings.Join(all, ",") {
		t.Fatalf("after replay: %d events, want the same %d ids with no duplicates", len(got), len(all))
	}
	var waiting int
	meta.DB().QueryRow(`SELECT count(*) FROM batch_log_index WHERE replay > 0 OR processed_at IS NULL`).Scan(&waiting)
	if waiting != 0 {
		t.Fatalf("%d batches left marked", waiting)
	}
	// replaying again changes nothing
	meta.DB().Exec(`UPDATE batch_log_index SET replay = 1, processed_at = NULL`)
	w.QueueReplays(ctx)
	for i := 0; i < 3; i++ {
		m, _ := q.Pop(ctx)
		w.process(ctx, m)
	}
	if n := len(ids()); n != 12 {
		t.Fatalf("a second replay changed the count: %d", n)
	}
}
