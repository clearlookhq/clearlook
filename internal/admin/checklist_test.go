package admin

import (
	"context"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

func TestSetupChecklist(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	sc := store.Scope{ProjectID: 1, Environment: "production"}
	base := time.Date(2026, 11, 23, 10, 0, 0, 0, time.UTC)
	ev := func(id, name, user string, at time.Time) store.Event {
		return store.Event{ID: id, Event: name, Timestamp: at.UnixMilli(), ReceivedAt: at.UnixMilli(), DeviceID: "d1", UserID: user, TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{}}
	}
	item := func(out map[string]any, k string) map[string]any { m, _ := out[k].(map[string]any); return m }
	const path = "/api/projects/1/setup-checklist"

	code, out := e.do("GET", path, 3, "", nil)
	if code != 200 || item(out, "event")["done"] == true {
		t.Fatalf("empty project: %d %v", code, out)
	}

	e.ev.Append(ctx, "b1", sc, []store.Event{ev("00000000-0000-0000-0000-000000000001", "$pageview", "", base)})
	_, out = e.do("GET", path, 3, "", nil)
	if item(out, "event")["done"] != true || item(out, "identified")["done"] == true || item(out, "custom")["done"] == true {
		t.Fatalf("after a page view: %v", out)
	}

	e.ev.Append(ctx, "b2", sc, []store.Event{
		ev("00000000-0000-0000-0000-000000000002", "Signed up", "ada", base.Add(2*time.Minute)),
		ev("00000000-0000-0000-0000-000000000003", "Paid", "ada", base.Add(time.Minute)),
	})
	_, out = e.do("GET", path, 3, "", nil)
	if item(out, "identified")["done"] != true || item(out, "custom")["event"] != "Paid" {
		t.Fatalf("after identify and custom events: %v", out)
	}

	// a viewer cannot hide it; an editor (the admin here) can, and it stays hidden
	if code, _ := e.do("POST", path+"/dismiss", 3, "", nil); code != 403 {
		t.Fatalf("viewer dismissed: %d", code)
	}
	if code, out := e.do("POST", path+"/dismiss", 2, "", nil); code != 200 || out["dismissed"] != true {
		t.Fatalf("dismiss: %d %v", code, out)
	}
	if _, out = e.do("GET", path, 3, "", nil); out["dismissed"] != true || item(out, "custom")["done"] != true {
		t.Fatalf("after dismiss: %v", out)
	}
}
