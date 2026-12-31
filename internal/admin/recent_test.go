package admin

import (
	"context"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// the Revenue page's "Clearlook is installed" tick: events ever arrived (has_data) is not enough,
// one must have arrived in the last 7 days (recent_data)
func TestConnectRecentData(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	sc := store.Scope{ProjectID: 1, Environment: "production"}
	ev := func(id string, at time.Time) store.Event {
		return store.Event{ID: id, Event: "$pageview", Timestamp: at.UnixMilli(), ReceivedAt: at.UnixMilli(), DeviceID: "d1", TsStatus: "ok", TrackingMode: "anonymous", Properties: map[string]any{}}
	}
	e.ev.Append(ctx, "b1", sc, []store.Event{ev("00000000-0000-0000-0000-0000000000a1", time.Now().AddDate(0, 0, -12))})
	_, out := e.do("GET", "/api/projects/1/connect", 2, "", nil)
	if out["has_data"] != true || out["recent_data"] != false {
		t.Fatalf("12 days ago only: %v", out)
	}
	e.ev.Append(ctx, "b2", sc, []store.Event{ev("00000000-0000-0000-0000-0000000000a2", time.Now().Add(-time.Hour))})
	_, out = e.do("GET", "/api/projects/1/connect", 2, "", nil)
	if out["recent_data"] != true {
		t.Fatalf("an hour ago: %v", out)
	}
}
