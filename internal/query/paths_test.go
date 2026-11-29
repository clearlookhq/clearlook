package query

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

// A fixture of known visits yields the expected paths (PRD 10, user paths): from the visit's start,
// from a start point, up to an end point, with repeats collapsed, exclusions and drill-to-people.
func TestPaths(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o755)
	es, _, err := tiny.OpenEvents(context.Background(), dir, 256, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer es.Close()
	visits := map[string][]string{
		"v1": {"/", "/pricing", "/signup", "/app"},
		"v2": {"/", "/pricing", "/pricing", "/signup"}, // a reload is one step
		"v3": {"/", "/blog", "/pricing"},
		"v4": {"/blog", "/"},
		"v5": {"/", "#identify", "/pricing", "/signup"}, // bookkeeping events are never steps
	}
	var rows []store.Event
	for dev, pages := range visits {
		for i, pg := range pages {
			ts := at(0, 10, i)
			if pg == "#identify" {
				rows = append(rows, ev("$identify", ts, dev, "u-"+dev, nil, nil, "Chrome"))
				continue
			}
			rows = append(rows, ev("$pageview", ts, dev, "", map[string]any{"$pathname": pg}, nil, "Chrome"))
		}
	}
	if _, err := es.Append(context.Background(), "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	rng := fmt.Sprintf(`"range":{"from":%q,"to":%q,"timezone":"UTC"}`, day0.Add(-time.Hour).Format(time.RFC3339), day0.Add(48*time.Hour).Format(time.RFC3339))
	edges := func(spec string) map[string]int {
		out := map[string]int{}
		for _, r := range ask(t, es, `{"kind":"paths",`+rng+spec+`}`)[0] {
			out[fmt.Sprintf("%v %v>%v", r["step"], r["node"], r["next"])] = int(num(r["visits"]))
		}
		return out
	}
	want := func(name string, got map[string]int, exp map[string]int) {
		t.Helper()
		for k, v := range exp {
			if got[k] != v {
				t.Errorf("%s: %q = %d, want %d (all: %v)", name, k, got[k], v, got)
			}
		}
	}

	all := edges(``)
	want("from the start", all, map[string]int{
		"1 />/pricing": 3, "1 />/blog": 1, "1 /blog>/": 1,
		"2 /pricing>/signup": 3, "2 /blog>/pricing": 1, "2 />": 1,
		"3 /signup>/app": 1, "3 /signup>": 2, "3 /pricing>": 1,
		"4 /app>": 1,
	})
	if all["2 /pricing>/pricing"] != 0 {
		t.Error("a repeated page counted as two steps")
	}

	want("starting at /pricing", edges(`,"startAt":"/pricing"`), map[string]int{"1 /pricing>/signup": 3, "1 /pricing>": 1, "2 /signup>/app": 1})
	want("ending at /signup", edges(`,"endAt":"/signup","length":3`), map[string]int{"1 />/pricing": 3, "2 /pricing>/signup": 3, "3 /signup>": 3})
	ex := edges(`,"exclude":["/pricing"]`)
	want("without /pricing", ex, map[string]int{"1 />/signup": 3, "1 />/blog": 1, "2 /blog>": 1, "2 /signup>/app": 1})
	if ex["1 />/pricing"] != 0 {
		t.Error("an excluded page still appears")
	}

	people := ask(t, es, `{"kind":"paths",`+rng+`,"drillStep":2,"drillNode":"/pricing"}`)[0]
	if len(people) != 3 {
		t.Fatalf("drill: %d people at step 2 on /pricing, want 3: %v", len(people), people)
	}
}
