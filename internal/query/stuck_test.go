package query

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/clearlookhq/clearlook/internal/store"
)

// Where people got stuck: A → B → A within 10 s is a quick back, 30 s is not, and two visits never
// join up; rage and dead clicks rank by visitors, name the element, pick up a nearby error and list
// up to 3 recorded visits.
func TestWebStuck(t *testing.T) {
	es := seed(t)
	ctx := context.Background()
	sc := store.Scope{ProjectID: 1, Environment: "production"}
	// at(day 3, 9:00) plus seconds
	sec := func(min, s int) int64 { return at(3, 9, min) + int64(s)*1000 }
	page := func(name string, ts int64, device, path string, props map[string]any) store.Event {
		if props == nil {
			props = map[string]any{}
		}
		props["$pathname"] = path
		return ev(name, ts, device, "", props, nil, "Chrome")
	}
	var rows []store.Event
	// q1, q2: /pricing → /plans → back to /pricing after 4 s and 9 s (a reload of /plans is one step)
	for i, d := range []string{"q1", "q2"} {
		rows = append(rows,
			page("$pageview", sec(i, 0), d, "/pricing", nil),
			page("$pageview", sec(i, 5), d, "/plans", nil),
			page("$pageview", sec(i, 6), d, "/plans", nil),
			page("$pageview", sec(i, 5+4+5*i), d, "/pricing", nil))
	}
	// slow: back after 30 s, not a quick back
	rows = append(rows,
		page("$pageview", sec(10, 0), "slow", "/pricing", nil),
		page("$pageview", sec(10, 5), "slow", "/plans", nil),
		page("$pageview", sec(10, 35), "slow", "/pricing", nil))
	// split: /pricing, /plans on one day, /pricing again the next: two visits, nothing joins them
	split1 := page("$pageview", at(4, 23, 59)+50_000, "split", "/pricing", nil)
	split2 := page("$pageview", at(4, 23, 59)+55_000, "split", "/plans", nil)
	split3 := page("$pageview", at(5, 0, 0)+1_000, "split", "/pricing", nil)
	rows = append(rows, split1, split2, split3)
	// rage clicks on the pay button from three visitors, a dead click on a plain link from one
	for i, d := range []string{"r1", "r2", "r3"} {
		rows = append(rows,
			page("$pageview", sec(20+i, 0), d, "/checkout", nil),
			page("rage_click", sec(20+i, 3), d, "/checkout", map[string]any{"$el": `[data-testid="pay-now"]`, "$clicks": 3}))
	}
	rows = append(rows,
		page("$pageview", sec(30, 0), "d1", "/blog", nil),
		page("dead_click", sec(30, 8), "d1", "/blog", map[string]any{"$el": "div:nth-child(2) > a:nth-child(1)"}))
	if _, err := es.Append(ctx, uuid.NewString(), sc, rows); err != nil {
		t.Fatal(err)
	}
	// r1 and r2 were recorded; r1 hit an error 2 s after its rage click
	for _, d := range []string{"r1", "r2"} {
		sid := d + fmt.Sprint(at(3, 0, 0)/86_400_000)
		ts := time.UnixMilli(sec(20, 0)).UTC()
		if _, err := es.DB().ExecContext(ctx, `INSERT INTO replay_chunks (project_id, session_id, window_id, seq, file, first_ts, last_ts, received_at, bytes, raw_bytes, events)
			VALUES (1, ?, 'w', 0, 'f', ?, ?, ?, 1, 1, 1)`, sid, ts, ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	if err := es.AppendErrors(ctx, uuid.NewString(), []store.ErrorRow{{ID: uuid.NewString(), ProjectID: 1, Environment: "production",
		Timestamp: time.UnixMilli(sec(20, 5)).UTC(), ReceivedAt: time.UnixMilli(sec(20, 5)).UTC(), IssueID: "i1", Frames: "[]", Properties: "{}", SessionID: "r1" + fmt.Sprint(at(3, 0, 0)/86_400_000), Occurrences: 1}}); err != nil {
		t.Fatal(err)
	}

	got := ask(t, es, `{"kind":"web_stuck",`+rng+`}`)[0]
	if len(got) != 3 {
		t.Fatalf("want 3 rows (rage, quick back, dead), got %d: %v", len(got), got)
	}
	rage, back, dead := got[0], got[1], got[2]
	if rage["kind"] != "rage" || rage["page"] != "/checkout" || num(rage["visitors"]) != 3 || rage["what"] != `Rage clicks on "Pay now", with an error` || num(rage["errors"]) != 1 {
		t.Errorf("rage row: %v", rage)
	}
	if ids, _ := rage["replays"].([]any); len(ids) != 2 {
		t.Errorf("rage replays: %v", rage["replays"])
	}
	if back["kind"] != "quick_back" || back["page"] != "/plans" || back["target"] != "/pricing" || num(back["visitors"]) != 2 || back["what"] != "Went back to /pricing within 10 seconds" {
		t.Errorf("quick back row (30 s and across visits must not count): %v", back)
	}
	if ids, _ := back["replays"].([]any); len(ids) != 0 {
		t.Errorf("quick backs without recordings list none: %v", back["replays"])
	}
	if dead["kind"] != "dead" || dead["what"] != "Clicks that did nothing on a link" || num(dead["visitors"]) != 1 {
		t.Errorf("dead row: %v", dead)
	}
}
