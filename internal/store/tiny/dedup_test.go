package tiny

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// HasIDs and RecentIDs are what keep an event from being stored twice (ingest dedup); both once
// asked for a column the table does not have, failed, and the failure read as "not stored".
func TestHasIDsAndRecentIDs(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev, _, err := OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()
	now := time.Now().UnixMilli()
	s := store.Scope{ProjectID: 7, Environment: "production"}
	id := "0193a0b0-0000-7000-8000-000000000001"
	if _, err := ev.Append(ctx, "b1", s, []store.Event{{ID: id, Event: "$pageview", Timestamp: now - 86400000*20, ReceivedAt: now, DeviceID: "d", Properties: map[string]any{}, AccountIDs: map[string]string{}}}); err != nil {
		t.Fatal(err)
	}
	got, err := ev.HasIDs(ctx, s, []string{id, "0193a0b0-0000-7000-8000-000000000002"}, time.Now().Add(-24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if !got[id] || len(got) != 1 {
		t.Fatalf("HasIDs = %v, want only the stored id", got)
	}
	var seen []string
	if err := ev.RecentIDs(ctx, time.Now().Add(-24*time.Hour), func(x string) { seen = append(seen, x) }); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != id {
		t.Fatalf("RecentIDs = %v", seen)
	}
}
