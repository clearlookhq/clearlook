package export

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/query"
	"github.com/clearlookhq/clearlook/internal/store"
)

// the same questions, before and after the window moves to the copy: the same answers
func TestOffloadAndReadBack(t *testing.T) {
	en := setup(t)
	// more events: three visits over two pages
	at := time.Date(2026, 11, 20, 10, 30, 0, 0, time.UTC).UnixMilli()
	var rows []store.Event
	for i := 0; i < 6; i++ {
		rows = append(rows, store.Event{ID: fmt.Sprintf("00000000-0000-0000-0001-%012d", i), Event: "$pageview", Timestamp: at + int64(i)*60000, ReceivedAt: at + int64(i)*60000,
			DeviceID: fmt.Sprintf("v%d", i%3), SessionID: fmt.Sprintf("s%d", i%3), TsStatus: "ok", TrackingMode: "identified",
			Browser: "Chrome", BrowserVersion: "131", Properties: map[string]any{"$pathname": []string{"/", "/pricing"}[i%2]}})
	}
	if _, err := en.events.Append(en.ctx, "b2", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	en.events.ReadBack = en.e.ReadBack
	ask := func(spec string) string {
		var s query.Spec
		json.Unmarshal([]byte(spec), &s)
		plans, err := query.Compile(s, store.Scope{ProjectID: 1, Environment: "production"})
		if err != nil {
			t.Fatal(err)
		}
		res, err := en.events.Query(en.ctx, plans, store.Limits{Timeout: 20 * time.Second, MaxRows: 100})
		if err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
		b, _ := json.Marshal(res)
		return string(b)
	}
	overview := `{"kind":"web_overview","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"}}`
	pages := `{"kind":"web_breakdown","dimension":"pathname","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"},"limit":10}`
	browsers := `{"kind":"web_breakdown","dimension":"browser","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"},"limit":10}`
	before := []string{ask(overview), ask(pages), ask(browsers)}
	if !strings.Contains(before[1], "/pricing") {
		t.Fatalf("no data to start with: %s", before[1])
	}

	en.addBucket("secret-1234")
	en.tick() // the windows are copied
	// 40 days later the November 20 windows are past the hot window
	en.e.HotDays = 30
	en.now = en.now.Add(40 * 24 * time.Hour)
	en.e.Offload(en.ctx)
	var left int
	en.events.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = 1`).Scan(&left)
	if left != 0 {
		t.Fatalf("%d events still here after offload", left)
	}
	var moved int
	en.meta.QueryRow(`SELECT count(*) FROM offloaded_windows`).Scan(&moved)
	if moved == 0 {
		t.Fatal("nothing recorded as offloaded")
	}

	after := []string{ask(overview), ask(pages), ask(browsers)}
	for i := range before {
		if before[i] != after[i] {
			t.Fatalf("answer %d changed after offload:\nbefore %s\nafter  %s", i, before[i], after[i])
		}
	}
	// a second question is answered from the local cache, not the copy
	en.s3.Close()
	if again := ask(pages); again != before[1] {
		t.Fatalf("cached read-back changed: %s", again)
	}
}

func TestOffloadWaitsForLateRows(t *testing.T) {
	en := setup(t)
	en.addBucket("secret-1234")
	en.tick()
	// an event lands in an already copied window (a slow queue)
	at := time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC).UnixMilli()
	en.events.Append(en.ctx, "late", store.Scope{ProjectID: 1, Environment: "production"}, []store.Event{{ID: "00000000-0000-0000-0002-000000000001", Event: "late", Timestamp: at, ReceivedAt: at, DeviceID: "d", TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{}}})
	en.e.HotDays = 30
	en.now = en.now.Add(40 * 24 * time.Hour)
	en.e.Offload(en.ctx)
	var here int
	en.events.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = 1`).Scan(&here)
	if here != 4 {
		t.Fatalf("the window with a late row was deleted: %d left", here)
	}
	// the window was copied again with the late row; the next pass lets it go
	en.e.Offload(en.ctx)
	en.events.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = 1`).Scan(&here)
	if here != 0 {
		t.Fatalf("after the fresh copy: %d left", here)
	}
}

// after offload, headline numbers come from the daily rollups: same answers with the copy gone
func TestRollupsAnswerOldDays(t *testing.T) {
	en := setup(t)
	// the same three people come back on three days: three visitors, never nine
	var rows []store.Event
	for i := 0; i < 18; i++ {
		at := time.Date(2026, 11, 18+i/6, 10, 30, 0, 0, time.UTC).UnixMilli() + int64(i%6)*60000
		rows = append(rows, store.Event{ID: fmt.Sprintf("00000000-0000-0000-0003-%012d", i), Event: "$pageview", Timestamp: at, ReceivedAt: time.Date(2026, 11, 20, 10, 40, 0, 0, time.UTC).UnixMilli() + int64(i)*1000,
			DeviceID: fmt.Sprintf("v%d", i%3), SessionID: fmt.Sprintf("s%d-%d", i/6, i%3), TsStatus: "ok", TrackingMode: "identified",
			Browser: "Chrome", Properties: map[string]any{"$pathname": []string{"/", "/pricing"}[i%2]}})
	}
	if _, err := en.events.Append(en.ctx, "b3", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	ask := func(spec string, rolled bool) string {
		var s query.Spec
		json.Unmarshal([]byte(spec), &s)
		if rolled {
			s.RolledUntil, s.RolledTZ = query.Rolled(en.meta, 1, "production")
		}
		plans, err := query.Compile(s, store.Scope{ProjectID: 1, Environment: "production"})
		if err != nil {
			t.Fatal(err)
		}
		res, err := en.events.Query(en.ctx, plans, store.Limits{Timeout: 20 * time.Second, MaxRows: 100})
		if err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
		b, _ := json.Marshal(res)
		return string(b)
	}
	qs := []string{
		`{"kind":"web_overview","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"}}`,
		`{"kind":"web_series","metric":"visitors","interval":"day","range":{"from":"2026-11-18","to":"2026-11-22","timezone":"UTC"}}`,
		`{"kind":"web_series","metric":"visitors","interval":"month","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"}}`,
		`{"kind":"web_overview","range":{"from":"2026-11-19","to":"2026-11-30","timezone":"UTC"}}`,
		`{"kind":"web_breakdown","dimension":"pathname","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"},"limit":10}`,
		`{"kind":"web_breakdown","dimension":"browser","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"},"limit":10}`,
		`{"kind":"web_breakdown","dimension":"entry_page","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"},"limit":10}`,
	}
	var before []string
	for _, q := range qs {
		before = append(before, ask(q, false))
	}
	en.addBucket("secret-1234")
	en.tick()
	en.e.HotDays = 30
	en.now = en.now.Add(40 * 24 * time.Hour)
	en.e.Offload(en.ctx)
	var left int
	en.events.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = 1`).Scan(&left)
	if left != 0 {
		t.Fatalf("%d events still here", left)
	}
	if u, _ := query.Rolled(en.meta, 1, "production"); u == "" {
		t.Fatal("no rollup state")
	}
	en.events.ReadBack = nil // the copy is out of reach: only the rollups can answer
	if !strings.Contains(before[0], `"visitors":3,`) {
		t.Fatalf("setup: %s", before[0])
	}
	for i, q := range qs {
		if got := noApprox(ask(q, true)); got != noApprox(before[i]) {
			t.Fatalf("%s\nbefore %s\nafter  %s", q, before[i], got)
		}
	}
	// a filtered question still needs the raw events: with the copy out of reach it finds none
	if got := ask(`{"kind":"web_overview","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"},"filters":[{"dimension":"browser","op":"is","value":"Chrome"}]}`, true); strings.Contains(got, `"visitors":3`) {
		t.Fatalf("filtered answer came from somewhere unexpected: %s", got)
	}
}

func noApprox(s string) string {
	for _, v := range []string{`"approx":true,`, `"approx":false,`, `,"approx":true`, `,"approx":false`} {
		s = strings.ReplaceAll(s, v, "")
	}
	return s
}

// late events fold into their day; a retry of an event already in the copy counts once; an event
// more than 7 days late is dropped and counted
func TestLateEventsReachRolledDays(t *testing.T) {
	en := setup(t)
	recv := time.Date(2026, 11, 20, 10, 40, 0, 0, time.UTC).UnixMilli()
	var rows []store.Event
	for i := 0; i < 18; i++ {
		at := time.Date(2026, 11, 18+i/6, 10, 30, 0, 0, time.UTC).UnixMilli() + int64(i%6)*60000
		rows = append(rows, store.Event{ID: fmt.Sprintf("00000000-0000-0000-0004-%012d", i), Event: "$pageview", Timestamp: at, ReceivedAt: recv + int64(i)*1000,
			DeviceID: fmt.Sprintf("v%d", i%3), SessionID: fmt.Sprintf("s%d-%d", i/6, i%3), TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{"$pathname": "/"}})
	}
	scope := store.Scope{ProjectID: 1, Environment: "production"}
	en.events.Append(en.ctx, "b4", scope, rows)
	en.addBucket("secret-1234")
	en.tick()
	en.e.HotDays = 1
	en.now = time.Date(2026, 11, 22, 13, 0, 0, 0, time.UTC)
	en.e.Offload(en.ctx)
	var here int
	en.events.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = 1 AND received_at < '2026-11-21'`).Scan(&here)
	if here != 0 {
		t.Fatalf("%d copied events still here", here)
	}
	overview := func() string {
		var s query.Spec
		json.Unmarshal([]byte(`{"kind":"web_overview","range":{"from":"2026-11-01","to":"2026-11-21","timezone":"UTC"}}`), &s)
		s.RolledUntil, s.RolledTZ = query.Rolled(en.meta, 1, "production")
		plans, _ := query.Compile(s, scope)
		res, err := en.events.Query(en.ctx, plans, store.Limits{Timeout: 20 * time.Second, MaxRows: 10})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(res)
		return string(b)
	}
	if got := overview(); !strings.Contains(got, `"pageviews":18,`) || !strings.Contains(got, `"visitors":3`) {
		t.Fatalf("before: %s", got)
	}
	late := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC).UnixMilli()
	en.events.Append(en.ctx, "b5", scope, []store.Event{
		// two days late, a new person on 20 Nov
		{ID: "00000000-0000-0000-0005-000000000001", Event: "$pageview", Timestamp: time.Date(2026, 11, 20, 11, 0, 0, 0, time.UTC).UnixMilli(), ReceivedAt: late,
			DeviceID: "v9", SessionID: "s9", TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{"$pathname": "/late"}},
		// a retry of an event the copy already holds
		{ID: "00000000-0000-0000-0004-000000000013", Event: "$pageview", Timestamp: time.Date(2026, 11, 20, 10, 31, 0, 0, time.UTC).UnixMilli(), ReceivedAt: late + 1,
			DeviceID: "v1", SessionID: "s2-1", TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{"$pathname": "/"}},
		// twelve days late
		{ID: "00000000-0000-0000-0005-000000000003", Event: "$pageview", Timestamp: time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC).UnixMilli(), ReceivedAt: late + 2,
			DeviceID: "v8", SessionID: "s8", TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{"$pathname": "/"}},
	})
	en.e.Late(en.ctx)
	got := overview()
	if !strings.Contains(got, `"pageviews":19,`) || !strings.Contains(got, `"visitors":4`) {
		t.Fatalf("after late events: %s", got)
	}
	var dropped int
	en.meta.QueryRow(`SELECT coalesce(sum(n), 0) FROM data_quality WHERE project_id = 1 AND kind = 'too_late'`).Scan(&dropped)
	if dropped != 1 {
		t.Fatalf("too late counted %d", dropped)
	}
	// a second pass finds nothing new and changes nothing
	en.e.Late(en.ctx)
	if again := overview(); again != got {
		t.Fatalf("second pass changed it: %s", again)
	}
}

// a team with no copy keeps FreeDays of raw events; older days are rolled up first, so the
// headline numbers, charts and breakdowns answer the same after the raw events have gone
func TestExpireWithoutCopy(t *testing.T) {
	en := setup(t)
	var rows []store.Event
	for i := 0; i < 18; i++ {
		at := time.Date(2026, 11, 18+i/6, 10, 30, 0, 0, time.UTC).UnixMilli() + int64(i%6)*60000
		rows = append(rows, store.Event{ID: fmt.Sprintf("00000000-0000-0000-0009-%012d", i), Event: "$pageview", Timestamp: at, ReceivedAt: at + 1000,
			DeviceID: fmt.Sprintf("v%d", i%3), SessionID: fmt.Sprintf("s%d-%d", i/6, i%3), TsStatus: "ok", TrackingMode: "identified",
			Browser: "Chrome", Properties: map[string]any{"$pathname": []string{"/", "/pricing"}[i%2]}})
	}
	if _, err := en.events.Append(en.ctx, "b9", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	ask := func(spec string, rolled bool) string {
		var s query.Spec
		json.Unmarshal([]byte(spec), &s)
		if rolled {
			s.RolledUntil, s.RolledTZ = query.Rolled(en.meta, 1, "production")
		}
		plans, err := query.Compile(s, store.Scope{ProjectID: 1, Environment: "production"})
		if err != nil {
			t.Fatal(err)
		}
		res, err := en.events.Query(en.ctx, plans, store.Limits{Timeout: 20 * time.Second, MaxRows: 100})
		if err != nil {
			t.Fatalf("%s: %v", spec, err)
		}
		b, _ := json.Marshal(res)
		return string(b)
	}
	qs := []string{
		`{"kind":"web_overview","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"}}`,
		`{"kind":"web_series","metric":"visitors","interval":"day","range":{"from":"2026-11-18","to":"2026-11-22","timezone":"UTC"}}`,
		`{"kind":"web_breakdown","dimension":"pathname","range":{"from":"2026-11-01","to":"2026-11-30","timezone":"UTC"},"limit":10}`,
	}
	var before []string
	for _, q := range qs {
		before = append(before, ask(q, false))
	}
	// a week later nothing has gone yet
	en.e.FreeDays = 7
	en.now = time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	en.e.Expire(en.ctx)
	var left int
	en.events.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = 1 AND event = '$pageview' AND device_id LIKE 'v%'`).Scan(&left)
	if left != 18 {
		t.Fatalf("within the free days %d of 18 events are left", left)
	}
	// forty days on, the raw events have gone and the answers have not changed
	en.now = time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)
	en.e.Expire(en.ctx)
	en.events.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = 1`).Scan(&left)
	if left != 0 {
		t.Fatalf("%d raw events still here", left)
	}
	for i, q := range qs {
		if got := noApprox(ask(q, true)); got != noApprox(before[i]) {
			t.Fatalf("%s\nbefore %s\nafter  %s", q, before[i], got)
		}
	}
	// totals are kept 13 months, then they go too
	var totals, sketches int
	en.events.DB().QueryRow(`SELECT count(*) FROM imported_daily WHERE import_id = ?`, query.RolledImportID).Scan(&totals)
	if totals == 0 {
		t.Fatal("no daily totals were made")
	}
	en.e.RollupMonths = 13
	en.now = time.Date(2027, 12, 1, 12, 0, 0, 0, time.UTC) // 12 months on: kept
	en.e.Expire(en.ctx)
	en.events.DB().QueryRow(`SELECT count(*) FROM imported_daily WHERE import_id = ?`, query.RolledImportID).Scan(&totals)
	if totals == 0 {
		t.Fatal("totals went before 13 months")
	}
	en.now = time.Date(2028, 1, 15, 12, 0, 0, 0, time.UTC)
	en.e.Expire(en.ctx)
	// nothing older than 13 months is left (December's empty days, inside the 13 months, stay)
	en.events.DB().QueryRow(`SELECT count(*) FROM imported_daily WHERE import_id = ? AND date < DATE '2026-12-15'`, query.RolledImportID).Scan(&totals)
	en.events.DB().QueryRow(`SELECT count(*) FROM visitor_sketch WHERE date < DATE '2026-12-15'`).Scan(&sketches)
	if totals != 0 || sketches != 0 {
		t.Fatalf("after 13 months: %d totals and %d sketch rows older than 13 months left", totals, sketches)
	}
}

// a team with a copy is Offload's: Expire leaves its events alone
func TestExpireLeavesCopiedTeams(t *testing.T) {
	en := setup(t)
	en.addBucket("secret-1234")
	var before int
	en.events.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = 1`).Scan(&before)
	en.e.FreeDays = 7
	en.now = en.now.Add(60 * 24 * time.Hour)
	en.e.Expire(en.ctx)
	var after int
	en.events.DB().QueryRow(`SELECT count(*) FROM events WHERE project_id = 1`).Scan(&after)
	if before == 0 || after != before {
		t.Fatalf("events before %d, after %d", before, after)
	}
}
