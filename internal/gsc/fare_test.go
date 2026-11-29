package gsc

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestHowGoogleVisitorsFared(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer ev.Close()
	now := time.Now().UTC()
	var rows []store.Event
	add := func(i int, event, channel, path, session string, lcp int) {
		at := now.Add(-time.Duration(i) * time.Minute).UnixMilli()
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", i), Event: event, Timestamp: at, ReceivedAt: at, DeviceID: "d" + session,
			SessionID: session, Channel: channel, Properties: map[string]any{"$lcp": lcp, "$pathname": path}, AccountIDs: map[string]string{}})
	}
	for i := 0; i < 6; i++ {
		s := fmt.Sprint("g", i)
		add(i*3, "$pageview", "Organic Search", "/beans", s, 0)
		add(i*3+1, "$web_vitals", "Organic Search", "/beans", s, 2000+i*200)
	}
	// a visit from elsewhere to the same page doesn't count
	add(40, "$web_vitals", "Direct", "/beans", "x", 9000)
	if _, err := ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	if _, err := ev.DB().Exec(`INSERT INTO error_events (id, project_id, environment, timestamp, received_at, issue_id, session_id, occurrences) VALUES
		('0193a0b0-0000-7000-8000-000000000901', 1, 'production', ?, ?, 'i1', 'g2', 3),
		('0193a0b0-0000-7000-8000-000000000902', 1, 'production', ?, ?, 'i2', 'x', 5)`, now, now, now, now); err != nil {
		t.Fatal(err)
	}
	a := &API{Events: ev.DB()}
	f := a.fare(ctx, 1, now.Add(-24*time.Hour), now.Add(time.Hour))
	got := f["/beans"]
	if got.lcp < 2500 || got.lcp > 3000 || got.errors != 3 {
		t.Fatalf("/beans: %+v (all: %v)", got, f)
	}
}
