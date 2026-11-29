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

// erasing a person reaches the copy's files, its index, and the rollups of days already gone
func TestErasureReachesTheCopy(t *testing.T) {
	en := setup(t)
	recv := time.Date(2026, 11, 20, 10, 40, 0, 0, time.UTC).UnixMilli()
	var rows []store.Event
	for i := 0; i < 18; i++ {
		at := time.Date(2026, 11, 18+i/6, 10, 30, 0, 0, time.UTC).UnixMilli() + int64(i%6)*60000
		rows = append(rows, store.Event{ID: fmt.Sprintf("00000000-0000-0000-0006-%012d", i), Event: "$pageview", Timestamp: at, ReceivedAt: recv + int64(i)*1000,
			DeviceID: fmt.Sprintf("v%d", i%3), SessionID: fmt.Sprintf("s%d-%d", i/6, i%3), TsStatus: "ok", TrackingMode: "identified", Properties: map[string]any{"$pathname": "/"}})
	}
	scope := store.Scope{ProjectID: 1, Environment: "production"}
	en.events.Append(en.ctx, "b6", scope, rows)
	en.events.ReadBack = en.e.ReadBack
	en.addBucket("secret-1234")
	en.tick()
	en.e.HotDays = 1
	en.now = time.Date(2026, 11, 22, 13, 0, 0, 0, time.UTC)
	en.e.Offload(en.ctx)
	ask := func(spec string) string {
		var s query.Spec
		json.Unmarshal([]byte(spec), &s)
		s.RolledUntil, s.RolledTZ = query.Rolled(en.meta, 1, "production")
		plans, _ := query.Compile(s, scope)
		res, err := en.events.Query(en.ctx, plans, store.Limits{Timeout: 20 * time.Second, MaxRows: 10})
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(res)
		return string(b)
	}
	rolled := `{"kind":"web_overview","range":{"from":"2026-11-01","to":"2026-11-21","timezone":"UTC"}}`
	exact := `{"kind":"web_overview","exact":true,"range":{"from":"2026-11-01","to":"2026-11-21","timezone":"UTC"}}`
	beforeRolled := ask(rolled)
	var before int
	en.meta.QueryRow(`SELECT coalesce(sum(rows), 0) FROM export_files WHERE key LIKE 'v1/events/%'`).Scan(&before)
	t.Logf("before: %s (%d rows copied)", beforeRolled, before)
	ask(exact) // fills the read-back cache, which must not answer for the old files afterwards

	// the person v1 asks to be forgotten
	if err := en.e.Erase(en.ctx, 1, "A person's data", `project_id = ? AND environment = ? AND ((user_id <> '' AND list_contains(?, user_id)) OR (device_id <> '' AND list_contains(?, device_id)))`,
		[]any{uint64(1), "production", []string{}, []string{"v1"}}, []string{"events", "error_events"}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		en.e.Erasures(en.ctx)
	}
	var status, errText string
	var removed int
	en.meta.QueryRow(`SELECT status, coalesce(error, ''), rows_removed FROM copy_erasures`).Scan(&status, &errText, &removed)
	if status != "done" || removed != 6 {
		t.Fatalf("erasure %s, removed %d: %s", status, removed, errText)
	}
	// the copy's files no longer hold the person
	files, err := en.e.ReadBack(en.ctx, 1, time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC))
	if err != nil || len(files) == 0 {
		t.Fatalf("read back: %v %v", files, err)
	}
	var left, all int
	en.events.DB().QueryRow(`SELECT count(*) FILTER (WHERE device_id = 'v1'), count(*) FROM read_parquet([`+quoteAll(files)+`])`).Scan(&left, &all)
	if left != 0 || all != before-removed {
		t.Fatalf("in the copy: v1 rows %d, rows %d", left, all)
	}
	var indexed int
	en.meta.QueryRow(`SELECT coalesce(sum(rows), 0) FROM export_files WHERE key LIKE 'v1/events/%'`).Scan(&indexed)
	if indexed != all {
		t.Fatalf("index says %d rows", indexed)
	}
	// the manifest agrees
	d, _ := en.e.load(en.ctx, 1)
	rd, _ := en.e.reader(en.ctx, d)
	mb, err := rd.Get(en.ctx, manifestKey("events", time.Date(2026, 11, 20, 6, 0, 0, 0, time.UTC)))
	if err != nil || !strings.Contains(string(mb), fmt.Sprintf(`"rows": %d`, all)) {
		t.Fatalf("manifest: %s %v", mb, err)
	}
	// both the rollups and the exact path now say two people
	// one person and their six pageviews are gone, from the rollups and from the exact path alike
	r, x := ask(rolled), ask(exact)
	t.Logf("after: rolled %s exact %s", r, x)
	var b0, r1, x1 struct{ Visitors, Pageviews int }
	var tmp [][]map[string]any
	pick := func(s string, into *struct{ Visitors, Pageviews int }) {
		json.Unmarshal([]byte(s), &tmp)
		into.Visitors, into.Pageviews = int(tmp[0][0]["visitors"].(float64)), int(tmp[0][0]["pageviews"].(float64))
	}
	pick(beforeRolled, &b0)
	pick(r, &r1)
	pick(x, &x1)
	if r1.Visitors != b0.Visitors-1 || r1.Pageviews != b0.Pageviews-6 || x1 != r1 {
		t.Fatalf("before %+v, rolled after %+v, exact after %+v", b0, r1, x1)
	}
}

func quoteAll(files []string) string {
	q := make([]string, len(files))
	for i, f := range files {
		q[i] = sqlString(f)
	}
	return strings.Join(q, ", ")
}

func TestInline(t *testing.T) {
	got, err := inline(`a = ? AND b = 'x?' AND list_contains(?, c) AND t >= ?`, []any{uint64(3), []string{"o'k"}, time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)})
	if err != nil {
		t.Fatal(err)
	}
	want := `a = 3 AND b = 'x?' AND list_contains(['o''k']::VARCHAR[], c) AND t >= TIMESTAMP '2026-01-02 03:04:05'`
	if got != want {
		t.Fatalf("\n%s\n%s", got, want)
	}
}
