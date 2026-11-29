package query

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// PRD 10.8 acceptance: "first seen in the last 30 days and purchased 3 or more times" returns the
// fixture's expected members; then a cohort filters and breaks down a trend.
func TestCohorts(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o755)
	es, _, err := tiny.OpenEvents(context.Background(), dir, 256, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer es.Close()
	now := time.Now().UTC()
	ago := func(d int) int64 { return now.Add(-time.Duration(d) * 24 * time.Hour).UnixMilli() }
	var rows []store.Event
	buy := func(dev, user string, first int, buys ...int) {
		rows = append(rows, ev("$pageview", ago(first), dev, user, map[string]any{"$pathname": "/"}, nil, "Chrome"))
		for _, d := range buys {
			rows = append(rows, ev("purchase", ago(d), dev, user, nil, nil, "Chrome"))
		}
	}
	buy("dA", "ana", 10, 9, 5, 2)      // new, 3 purchases: in
	buy("dB", "ben", 60, 20, 10, 5, 1) // old, 4 purchases: out
	buy("dC", "cy", 5, 4, 3)           // new, 2 purchases: out
	buy("dD", "", 3, 3, 2, 1)          // new and anonymous, 3 purchases: in
	buy("dE", "eve", 12, 11, 10, 9, 8) // new, 4 purchases: in
	sc := store.Scope{ProjectID: 1, Environment: "production"}
	if _, err := es.Append(context.Background(), "b", sc, rows); err != nil {
		t.Fatal(err)
	}
	def, _ := ParseCohortDef([]byte(`{"match":"all","rules":[{"type":"first","op":"within","days":30},{"type":"did","event":"purchase","op":"at_least","count":3}]}`))
	sql, args, err := CohortSQL(def, sc, now)
	if err != nil {
		t.Fatal(err)
	}
	res, err := es.Query(context.Background(), []store.Plan{{SQL: sql, Args: args}}, store.Limits{Timeout: 10 * time.Second, MaxRows: 100})
	if err != nil {
		t.Fatalf("%v\n%s", err, sql)
	}
	var got []string
	for _, r := range res[0] {
		got = append(got, fmt.Sprint(r["person"]))
	}
	sort.Strings(got)
	if fmt.Sprint(got) != "[ana dD eve]" {
		t.Fatalf("members %v, want [ana dD eve]", got)
	}

	// "any": either rule is enough; "did not" excludes
	any, _ := ParseCohortDef([]byte(`{"match":"any","rules":[{"type":"did","event":"purchase","op":"at_least","count":4},{"type":"first","op":"within","days":4}]}`))
	sql, args, _ = CohortSQL(any, sc, now)
	res, _ = es.Query(context.Background(), []store.Plan{{SQL: sql, Args: args}}, store.Limits{Timeout: 10 * time.Second, MaxRows: 100})
	if len(res[0]) != 3 { // ben, eve (4 buys), dD (new)
		t.Fatalf("any: %v", res[0])
	}

	// the members, stored, filter and break down a trend
	db := es.DB()
	for _, m := range got {
		if _, err := db.Exec(`INSERT INTO cohort_members (project_id, cohort_id, person) VALUES (1, 7, ?)`, m); err != nil {
			t.Fatal(err)
		}
	}
	rng := fmt.Sprintf(`"range":{"from":%q,"to":%q,"timezone":"UTC"}`, now.Add(-90*24*time.Hour).Format(time.RFC3339), now.Add(time.Hour).Format(time.RFC3339))
	sum := func(rs []store.Row) (n float64) {
		for _, r := range rs {
			n += float64(num(r["value"]))
		}
		return
	}
	in := ask(t, es, `{"kind":"trends",`+rng+`,"interval":"month","series":[{"event":"purchase","math":"total"}],"filters":[{"dimension":"cohort","op":"in","value":"7"}]}`)
	if n := sum(in[0]); n != 10 { // ana 3 + dD 3 + eve 4
		t.Fatalf("filtered purchases %v, want 10", n)
	}
	out := ask(t, es, `{"kind":"trends",`+rng+`,"interval":"month","series":[{"event":"purchase","math":"total"}],"filters":[{"dimension":"cohort","op":"not_in","value":"7"}]}`)
	if n := sum(out[0]); n != 6 { // ben 4 + cy 2
		t.Fatalf("not-in purchases %v, want 6", n)
	}
	bd := ask(t, es, `{"kind":"trends",`+rng+`,"interval":"month","series":[{"event":"purchase","math":"unique_users"}],"breakdown":"cohort:7"}`)
	by := map[string]float64{}
	for _, r := range bd[0] {
		by[fmt.Sprint(r["key"])] += float64(num(r["value"]))
	}
	if by["In the cohort"] < 3 || by["Everyone else"] < 2 {
		t.Fatalf("breakdown %v", by)
	}
}
