package query

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/clearlookhq/clearlook/internal/store"
)

func TestWebContactsAndReading(t *testing.T) {
	es := seed(t)
	page := func(name string, min int, device, path string, props map[string]any) store.Event {
		if props == nil {
			props = map[string]any{}
		}
		props["$pathname"] = path
		return ev(name, at(3, 9, min), device, "", props, nil, "Chrome")
	}
	ig := page("$pageview", 0, "cA", "/pricing", nil)
	ig.ReferrerDomain = "instagram.com"
	more := []store.Event{
		ig,
		page("$contact", 1, "cA", "/pricing", map[string]any{"channel": "whatsapp", "link_host": "wa.me"}),
		page("$contact", 2, "cA", "/pricing", map[string]any{"channel": "phone"}),
		page("$pageview", 10, "cB", "/about", nil),
		page("$contact", 11, "cB", "/about", map[string]any{"channel": "whatsapp", "link_host": "wa.me"}),
	}
	// /guide: 6 reads, 2 to the end (one reached the end too fast to count)
	for i, r := range []struct {
		depth, ms float64
	}{{100, 60000}, {95, 20000}, {92, 3000}, {60, 30000}, {30, 9000}, {10, 2000}} {
		d := "r" + string(rune('a'+i))
		more = append(more, page("$pageview", 20+i, d, "/guide", nil), page("$pageleave", 21+i, d, "/guide", map[string]any{"$scroll_depth": r.depth, "$engaged_ms": r.ms}))
	}
	if _, err := es.Append(context.Background(), uuid.NewString(), store.Scope{ProjectID: 1, Environment: "production"}, more); err != nil {
		t.Fatal(err)
	}
	r := ask(t, es, `{"kind":"web_contacts",`+rng+`}`)
	if num(r[0][0]["contacts"]) != 3 || num(r[0][0]["contacted"]) != 2 || num(r[0][0]["visitors"]) < 8 {
		t.Errorf("totals: %v", r[0])
	}
	if r[1][0]["key"] != "whatsapp" || num(r[1][0]["contacts"]) != 2 || num(r[1][0]["visitors"]) != 2 {
		t.Errorf("by channel: %v", r[1])
	}
	if r[2][0]["key"] != "/pricing" || num(r[2][0]["contacts"]) != 2 {
		t.Errorf("by page: %v", r[2])
	}
	got := map[string]int64{}
	for _, row := range r[3] {
		got[row["key"].(string)] = num(row["contacts"])
	}
	if got["Instagram"] != 2 || got["Direct"] != 1 {
		t.Errorf("by source: %v", r[3])
	}
	r = ask(t, es, `{"kind":"web_reading",`+rng+`}`)
	if num(r[0][0]["reads"]) != 6 {
		t.Errorf("reads: %v", r[0])
	}
	if len(r[1]) != 1 || r[1][0]["key"] != "/guide" || r[1][0]["read_to_end"].(float64) != 33.3 || r[1][0]["d50"].(float64) != 66.7 {
		t.Errorf("by page: %v", r[1])
	}
}

func TestWebContactsLeaveOutAppTaps(t *testing.T) {
	es := seed(t)
	app := ev("$contact", at(3, 9, 0), "phone1", "", map[string]any{"channel": "whatsapp", "$screen": "Home"}, nil, "")
	if _, err := es.Append(context.Background(), uuid.NewString(), store.Scope{ProjectID: 1, Environment: "production"}, []store.Event{app}); err != nil {
		t.Fatal(err)
	}
	r := ask(t, es, `{"kind":"web_contacts",`+rng+`}`)
	if num(r[0][0]["contacts"]) != 0 || len(r[1]) != 0 {
		t.Errorf("an app tap counted as a website contact: %v %v", r[0], r[1])
	}
}
