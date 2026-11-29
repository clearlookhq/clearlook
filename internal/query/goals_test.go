package query

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/webgoals"
)

func TestWebGoals(t *testing.T) {
	es := seed(t)
	more := []store.Event{
		ev("$pageview", at(2, 10, 0), "dE", "", map[string]any{"$pathname": "/blog/hello"}, nil, "Chrome"),
		ev("$pageview", at(2, 10, 1), "dE", "", map[string]any{"$pathname": "/blog/world"}, nil, "Chrome"),
		ev("$pageview", at(2, 11, 0), "dF", "", map[string]any{"$pathname": "/blogx"}, nil, "Safari"),
		ev("$pageview", at(2, 11, 1), "dF", "", map[string]any{"$pathname": "/a_b"}, nil, "Safari"),
		ev("$pageview", at(2, 11, 2), "dG", "", map[string]any{"$pathname": "/axb"}, nil, "Safari"),
		ev("checkout", at(2, 12, 0), "dE", "", map[string]any{"plan": "pro", "amount": "49.5"}, nil, "Chrome"),
		ev("checkout", at(2, 12, 5), "dE", "", map[string]any{"plan": "pro", "amount": 20}, nil, "Chrome"),
		ev("checkout", at(2, 12, 9), "dF", "", map[string]any{"plan": "free", "amount": "x"}, nil, "Safari"),
	}
	if _, err := es.Append(context.Background(), uuid.NewString(), store.Scope{ProjectID: 1, Environment: "production"}, more); err != nil {
		t.Fatal(err)
	}
	goals := `"goals":[
		{"id":"g1","kind":"path","match":"/blog/*"},
		{"id":"g2","kind":"path","match":"/a_b"},
		{"id":"g3","kind":"event","match":"checkout","revenue_prop":"amount"},
		{"id":"g4","kind":"event","match":"checkout","prop_key":"plan","prop_value":"pro","revenue_prop":"amount"},
		{"id":"g5","kind":"event","match":"signup"}]`
	r := ask(t, es, `{"kind":"web_goals",`+rng+`,`+goals+`}`)
	want := map[string][2]int64{"g1": {1, 2}, "g2": {1, 1}, "g3": {2, 3}, "g4": {1, 2}, "g5": {3, 3}}
	for i, row := range r[0] {
		id := row["id"].(string)
		if w := want[id]; num(row["uniques"]) != w[0] || num(row["total"]) != w[1] {
			t.Errorf("%s: uniques %v total %v, want %v", id, row["uniques"], row["total"], w)
		}
		if i == 0 && id != "g1" {
			t.Errorf("goals must come back in the order sent, got %s first", id)
		}
	}
	rev := map[string]float64{}
	for _, row := range r[0] {
		if v, ok := row["revenue"].(float64); ok {
			rev[row["id"].(string)] = v
		}
	}
	if rev["g3"] != 69.5 || rev["g4"] != 69.5 {
		t.Errorf("revenue (a non-number is skipped): %v", rev)
	}
	if _, ok := rev["g1"]; ok {
		t.Error("a goal without a revenue property has no revenue")
	}
	if num(r[1][0]["visitors"]) < 7 {
		t.Errorf("visitors: %v", r[1])
	}
	// filters apply: only Safari
	r = ask(t, es, `{"kind":"web_goals",`+rng+`,"filters":[{"dimension":"browser","op":"is","value":"Safari"}],`+goals+`}`)
	for _, row := range r[0] {
		if row["id"] == "g1" && num(row["uniques"]) != 0 {
			t.Errorf("filtered g1: %v", row)
		}
	}
	// bad definitions are refused
	for _, bad := range []string{`"goals":[]`, `"goals":[{"id":"x","kind":"path","match":"no-slash"}]`, `"goals":[{"id":"x","kind":"event","match":"e","revenue_prop":"a'b"}]`} {
		if _, err := Compile(mustParse(t, `{"kind":"web_goals",`+rng+`,`+bad+`}`), store.Scope{ProjectID: 1, Environment: "production"}); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func mustParse(t *testing.T, s string) Spec {
	t.Helper()
	sp, err := Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return sp
}

func TestWebFunnel(t *testing.T) {
	es := seed(t)
	// one visit per device-day (seed's session id); dE does all three in order, dF skips the middle,
	// dG does step 2 before step 1 (so only step 1 counts for it)
	more := []store.Event{
		ev("$pageview", at(3, 9, 0), "dE", "", map[string]any{"$pathname": "/pricing"}, nil, "Chrome"),
		ev("$pageview", at(3, 9, 1), "dE", "", map[string]any{"$pathname": "/signup"}, nil, "Chrome"),
		ev("signup_done", at(3, 9, 2), "dE", "", nil, nil, "Chrome"),
		ev("$pageview", at(3, 10, 0), "dF", "", map[string]any{"$pathname": "/pricing"}, nil, "Safari"),
		ev("signup_done", at(3, 10, 2), "dF", "", nil, nil, "Safari"),
		ev("$pageview", at(3, 11, 0), "dG", "", map[string]any{"$pathname": "/signup"}, nil, "Chrome"),
		ev("$pageview", at(3, 11, 1), "dG", "", map[string]any{"$pathname": "/pricing"}, nil, "Chrome"),
	}
	if _, err := es.Append(context.Background(), uuid.NewString(), store.Scope{ProjectID: 1, Environment: "production"}, more); err != nil {
		t.Fatal(err)
	}
	steps := `"goals":[{"id":"a","kind":"path","match":"/pricing"},{"id":"b","kind":"path","match":"/signup"},{"id":"c","kind":"event","match":"signup_done"}]`
	r := ask(t, es, `{"kind":"web_funnel",`+rng+`,`+steps+`}`)
	got := []int64{}
	for _, row := range r[0] {
		got = append(got, num(row["visits"]))
	}
	if fmt.Sprint(got) != "[3 1 1]" {
		t.Errorf("funnel visits by step: %v, want [3 1 1]", got)
	}
	r = ask(t, es, `{"kind":"web_funnel",`+rng+`,"filters":[{"dimension":"browser","op":"is","value":"Safari"}],`+steps+`}`)
	got = got[:0]
	for _, row := range r[0] {
		got = append(got, num(row["visits"]))
	}
	if fmt.Sprint(got) != "[1 0 0]" {
		t.Errorf("filtered funnel: %v, want [1 0 0]", got)
	}
	if _, err := Compile(mustParse(t, `{"kind":"web_funnel",`+rng+`,"goals":[{"id":"a","kind":"path","match":"/x"}]}`), store.Scope{ProjectID: 1, Environment: "production"}); err == nil {
		t.Error("a one-step funnel was accepted")
	}
}

func TestPathCleaning(t *testing.T) {
	es := seed(t)
	more := []store.Event{
		ev("$pageview", at(3, 9, 0), "dX", "", map[string]any{"$pathname": "/orders/123"}, nil, "Chrome"),
		ev("$pageview", at(3, 9, 1), "dY", "", map[string]any{"$pathname": "/orders/456"}, nil, "Chrome"),
		ev("$pageview", at(3, 9, 2), "dZ", "", map[string]any{"$pathname": "/orders/new"}, nil, "Chrome"),
	}
	if _, err := es.Append(context.Background(), uuid.NewString(), store.Scope{ProjectID: 1, Environment: "production"}, more); err != nil {
		t.Fatal(err)
	}
	run := func(spec string) [][]store.Row {
		sp := mustParse(t, spec)
		sp.PathRules = []webgoals.PathRule{{Pattern: `/orders/\d+`, Alias: "/orders/:id"}}
		plans, err := Compile(sp, store.Scope{ProjectID: 1, Environment: "production"})
		if err != nil {
			t.Fatal(err)
		}
		res, err := es.Query(context.Background(), plans, store.Limits{Timeout: 10 * time.Second, MaxRows: 1000})
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	pages := map[string]int64{}
	for _, row := range run(`{"kind":"web_breakdown",` + rng + `,"dimension":"pathname","limit":20}`)[0] {
		pages[row["key"].(string)] = num(row["visitors"])
	}
	if pages["/orders/:id"] != 2 || pages["/orders/new"] != 1 || pages["/orders/123"] != 0 {
		t.Errorf("cleaned pages: %v", pages)
	}
	// a filter on the cleaned path, and entry pages, see the alias too
	r := run(`{"kind":"web_overview",` + rng + `,"filters":[{"dimension":"pathname","op":"is","value":"/orders/:id"}]}`)
	if num(r[0][0]["visitors"]) != 2 {
		t.Errorf("filter on alias: %v", r[0])
	}
	found := false
	for _, row := range run(`{"kind":"web_breakdown",` + rng + `,"dimension":"entry_page","limit":20}`)[0] {
		found = found || row["key"] == "/orders/:id"
	}
	if !found {
		t.Error("entry pages should show the alias")
	}
	// people questions (the "FROM events e" form) still compile and run with rules on
	run(`{"kind":"persons"}`)
}
