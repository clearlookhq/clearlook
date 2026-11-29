package query

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// a small shop: alice signs up on day 1 and buys on day 2, bob signs up and leaves, carol signs up
// and buys on day 2, dave only browses. Alice and carol belong to accounts.
var day0 = time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)

func at(day, h, m int) int64 {
	return day0.Add(time.Duration(day)*24*time.Hour + time.Duration(h)*time.Hour + time.Duration(m)*time.Minute).UnixMilli()
}

func ev(name string, ts int64, device, user string, props map[string]any, accts map[string]string, browser string) store.Event {
	if props == nil {
		props = map[string]any{}
	}
	if accts == nil {
		accts = map[string]string{}
	}
	mode := "identified"
	if user == "" {
		mode = "consent_free"
	}
	return store.Event{ID: uuid.NewString(), Event: name, Timestamp: ts, DeviceID: device, UserID: user, SessionID: device + fmt.Sprint(ts/86_400_000),
		TrackingMode: mode, Properties: props, AccountIDs: accts, Browser: browser, CountryCode: "GB", DeviceType: "Desktop"}
}

func seed(t *testing.T) *tiny.Events {
	t.Helper()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o755)
	es, _, err := tiny.OpenEvents(context.Background(), dir, 256, 2)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { es.Close() })
	acme := map[string]string{"company": "acme"}
	rows := []store.Event{
		ev("$pageview", at(0, 10, 0), "dA", "", map[string]any{"$pathname": "/"}, nil, "Chrome"),
		ev("$identify", at(0, 10, 5), "dA", "alice", map[string]any{"$set": map[string]any{"email": "alice@shop.test", "name": "Alice"}}, nil, "Chrome"),
		ev("signup", at(0, 10, 10), "dA", "alice", nil, acme, "Chrome"),
		ev("purchase", at(1, 9, 0), "dA", "alice", nil, acme, "Chrome"),
		ev("$pageview", at(2, 9, 0), "dA", "alice", map[string]any{"$pathname": "/"}, acme, "Chrome"),
		ev("$groupidentify", at(0, 10, 11), "dA", "alice", map[string]any{"$group_type": "company", "$group_key": "acme", "$group_set": map[string]any{"name": "Acme Inc"}}, nil, "Chrome"),
		ev("$pageview", at(0, 11, 0), "dB", "bob", map[string]any{"$pathname": "/"}, nil, "Safari"),
		ev("signup", at(0, 11, 5), "dB", "bob", nil, nil, "Safari"),
		ev("signup", at(1, 8, 0), "dC", "carol", map[string]any{"$set": map[string]any{"email": "same@shop.test"}}, map[string]string{"company": "globex"}, "Firefox"),
		ev("purchase", at(1, 8, 30), "dC", "carol", nil, map[string]string{"company": "globex"}, "Firefox"),
		ev("$pageview", at(1, 12, 0), "dD", "dave", map[string]any{"$pathname": "/", "$set": map[string]any{"email": "SAME@shop.test"}}, nil, "Chrome"),
	}
	bot := ev("$pageview", at(1, 12, 0), "dBot", "", nil, nil, "Chrome")
	bot.IsBot = true
	rows = append(rows, bot)
	if _, err := es.Append(context.Background(), uuid.NewString(), store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	now = func() time.Time { return day0.AddDate(0, 0, 7) }
	t.Cleanup(func() { now = func() time.Time { return time.Now().UTC() } })
	return es
}

func ask(t *testing.T, es *tiny.Events, spec string) [][]store.Row {
	t.Helper()
	s, err := Parse([]byte(spec))
	if err != nil {
		t.Fatal(err)
	}
	plans, err := Compile(s, store.Scope{ProjectID: 1, Environment: "production"})
	if err != nil {
		t.Fatalf("%s: compile: %v", s.Kind, err)
	}
	res, err := es.Query(context.Background(), plans, store.Limits{Timeout: 20 * time.Second, MaxRows: 10000})
	if err != nil {
		for i, p := range plans {
			t.Logf("plan %d: %s", i, p.SQL)
		}
		t.Fatalf("%s: query: %v", s.Kind, err)
	}
	// every answer must survive the trip to JSON, as the handler sends it
	if _, err := json.Marshal(res); err != nil {
		t.Fatalf("%s: json: %v", s.Kind, err)
	}
	return res
}

func ints(v any) []int64 {
	var out []int64
	for _, x := range v.([]any) {
		out = append(out, num(x))
	}
	return out
}

func num(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int32:
		return int64(x)
	case float64:
		return int64(x)
	case uint64:
		return int64(x)
	case bool:
		if x {
			return 1
		}
		return 0
	}
	return -1
}

const rng = `"range":{"from":"2026-11-01T00:00:00Z","to":"2026-11-08T00:00:00Z","timezone":"UTC"}`

func TestTrends(t *testing.T) {
	es := seed(t)
	r := ask(t, es, `{"kind":"trends",`+rng+`,"interval":"day","series":[{"event":"$pageview","math":"total"},{"event":"signup","math":"unique_users"}]}`)
	if len(r) != 4 || len(r[0]) != 7 {
		t.Fatalf("plans/buckets: %d %d", len(r), len(r[0]))
	}
	if num(r[0][0]["value"]) != 2 || num(r[0][1]["value"]) != 1 || num(r[0][2]["value"]) != 1 {
		t.Errorf("pageviews per day (bot left out): %v", r[0][:3])
	}
	if num(r[2][0]["value"]) != 4 || num(r[3][0]["value"]) != 3 {
		t.Errorf("totals: %v %v", r[2], r[3])
	}
	r = ask(t, es, `{"kind":"trends",`+rng+`,"interval":"day","series":[{"event":"$pageview","math":"unique_users"}],"breakdown":"browser"}`)
	got := map[string]int64{}
	for _, row := range r[0] {
		got[fmt.Sprint(row["key"])] += num(row["value"])
	}
	if got["Chrome"] != 3 || got["Safari"] != 1 {
		t.Errorf("breakdown: %v", got)
	}
}

func TestFunnel(t *testing.T) {
	es := seed(t)
	f := `"steps":[{"events":["signup"]},{"events":["purchase"]}],"window":604800,"order":"sequential","unit":"person"`
	r := ask(t, es, `{"kind":"funnel",`+rng+`,`+f+`,"breakdown":"browser"}`)
	if s := ints(r[0][0]["steps"]); s[0] != 3 || s[1] != 2 {
		t.Errorf("steps: %v", s)
	}
	if len(r) != 4 {
		t.Fatalf("plans: %d", len(r))
	}
	// pageview (anonymous, then identified on the same device) then signup: alice counts once
	r = ask(t, es, `{"kind":"funnel",`+rng+`,"steps":[{"events":["$pageview"]},{"events":["signup"]}],"window":3600,"order":"sequential","unit":"person"}`)
	if s := ints(r[0][0]["steps"]); s[0] != 3 || s[1] != 2 {
		t.Errorf("pageview → signup: %v", s)
	}
	r = ask(t, es, `{"kind":"funnel_people",`+rng+`,`+f+`,"step":2,"outcome":"dropped"}`)
	if len(r[0]) != 1 || r[0][0]["id"] != "bob" {
		t.Errorf("dropped: %v", r[0])
	}
	r = ask(t, es, `{"kind":"funnel",`+rng+`,"steps":[{"events":["purchase"]},{"events":["signup"]}],"window":604800,"order":"any","unit":"person"}`)
	if s := ints(r[0][0]["steps"]); s[0] != 2 || s[1] != 2 {
		t.Errorf("any order: %v", s)
	}
	r = ask(t, es, `{"kind":"funnel",`+rng+`,`+f+`,"exclusions":[{"events":["$groupidentify"],"from":1,"to":2}]}`)
	if s := ints(r[0][0]["steps"]); s[0] != 2 || s[1] != 1 {
		t.Errorf("exclusion: %v", s)
	}
	r = ask(t, es, `{"kind":"funnel",`+rng+`,`+f+`,"conversions":"every"}`)
	if s := ints(r[0][0]["steps"]); s[0] != 3 || s[1] != 2 {
		t.Errorf("every: %v", s)
	}
	r = ask(t, es, `{"kind":"funnel",`+rng+`,"steps":[{"events":["signup"]},{"events":["purchase"]}],"window":604800,"order":"sequential","unit":"account","accountType":"company"}`)
	if s := ints(r[0][0]["steps"]); s[0] != 2 || s[1] != 2 {
		t.Errorf("accounts: %v", s)
	}
	r = ask(t, es, `{"kind":"funnel_correlation",`+rng+`,`+f+`}`)
	if num(r[0][0]["finished"]) != 2 || num(r[0][0]["others"]) != 1 {
		t.Errorf("correlation: %v", r[0])
	}
}

func TestRetention(t *testing.T) {
	es := seed(t)
	r := ask(t, es, `{"kind":"retention",`+rng+`,"start":{"events":["signup"]},"back":{"events":[]},"period":"day","periods":3,"entry":"first","mode":"bounded","breakdown":"browser"}`)
	if len(r[0]) != 2 {
		t.Fatalf("cohorts: %v", r[0])
	}
	if r[0][0]["cohort"] != "2026-11-01 00:00:00" || num(r[0][0]["size"]) != 2 || fmt.Sprint(ints(r[0][0]["kept"])) != "[1 1 0]" {
		t.Errorf("day 1: %v", r[0][0])
	}
	if num(r[0][1]["size"]) != 1 || fmt.Sprint(ints(r[0][1]["kept"])) != "[0 0 0]" {
		t.Errorf("day 2: %v", r[0][1])
	}
	r = ask(t, es, `{"kind":"retention",`+rng+`,"start":{"events":["signup"]},"back":{"events":[]},"period":"day","periods":3,"entry":"recurring","mode":"unbounded"}`)
	if fmt.Sprint(ints(r[0][0]["kept"])) != "[1 1 0]" {
		t.Errorf("unbounded: %v", r[0])
	}
	r = ask(t, es, `{"kind":"retention_people",`+rng+`,"start":{"events":["signup"]},"back":{"events":[]},"period":"day","periods":3,"entry":"first","mode":"bounded","cohort":"2026-11-01 00:00:00","index":2}`)
	if len(r[0]) != 1 || r[0][0]["id"] != "alice" {
		t.Errorf("retention people: %v", r[0])
	}
}

func TestPeople(t *testing.T) {
	es := seed(t)
	r := ask(t, es, `{"kind":"persons"}`)
	if num(r[1][0]["total"]) != 4 || len(r[0]) != 4 {
		t.Fatalf("persons: %v", r)
	}
	r = ask(t, es, `{"kind":"persons","search":"ALICE@"}`)
	if len(r[0]) != 1 || r[0][0]["id"] != "alice" || fmt.Sprint(r[0][0]["accounts"]) != "[Acme Inc]" {
		t.Errorf("search: %v", r[0])
	}
	r = ask(t, es, `{"kind":"persons","filter":{"account":"none","countries":["GB"]}}`)
	if num(r[1][0]["total"]) != 2 {
		t.Errorf("filter: %v", r)
	}
	// identified and session filters work on both the light path and the search path
	for _, spec := range []string{`{"kind":"persons","filter":{"identified":"yes"}}`, `{"kind":"persons","search":"a","filter":{"identified":"yes"}}`} {
		r = ask(t, es, spec)
		for _, row := range r[0] {
			if num(row["identified"]) != 1 {
				t.Errorf("%s: an anonymous person: %v", spec, row)
			}
		}
	}
	all := ask(t, es, `{"kind":"persons"}`)
	one := ask(t, es, `{"kind":"persons","filter":{"sessions":"1"}}`)
	more := ask(t, es, `{"kind":"persons","filter":{"sessions":"2+"}}`)
	if num(one[1][0]["total"])+num(more[1][0]["total"]) != num(all[1][0]["total"]) {
		t.Errorf("sessions 1 and 2+ don't add up: %v + %v != %v", one[1], more[1], all[1])
	}
	if _, ok := all[0][0]["sessions"]; !ok {
		t.Errorf("no sessions column: %v", all[0][0])
	}
	r = ask(t, es, `{"kind":"person","id":"alice"}`)
	if num(r[0][0]["events"]) != 6 || r[0][0]["first_page"] != "/" {
		t.Errorf("person summary (anonymous page view included): %v", r[0])
	}
	if len(r[2]) < 2 || len(r[3]) != 1 || r[3][0]["device_id"] != "dA" || len(r[4]) != 1 || r[4][0]["name"] != "Acme Inc" {
		t.Errorf("person profile/devices/accounts: %v | %v | %v", r[2], r[3], r[4])
	}
	r = ask(t, es, `{"kind":"people_overview",`+rng+`}`)
	if num(r[0][0]["total"]) != 4 || num(r[1][0]["active_7d"]) != 4 || len(r[2]) != 7 {
		t.Errorf("overview: %v %v", r[0], r[1])
	}
	r = ask(t, es, `{"kind":"person_countries"}`)
	if r[0][0]["country"] != "GB" || num(r[0][0]["n"]) != 4 {
		t.Errorf("countries: %v", r[0])
	}
	r = ask(t, es, `{"kind":"duplicates"}`)
	if len(r[0]) != 1 || r[0][0]["email"] != "same@shop.test" {
		t.Errorf("duplicates: %v", r[0])
	}
}

func TestAccounts(t *testing.T) {
	es := seed(t)
	r := ask(t, es, `{"kind":"account_types"}`)
	if len(r[0]) != 1 || r[0][0]["type"] != "company" || num(r[0][0]["accounts"]) != 2 {
		t.Errorf("types: %v", r[0])
	}
	r = ask(t, es, `{"kind":"accounts","type":"company","sort":"name","desc":false}`)
	if num(r[1][0]["total"]) != 2 || r[0][0]["name"] != "Acme Inc" || num(r[0][0]["members"]) != 1 {
		t.Errorf("accounts: %v", r)
	}
	r = ask(t, es, `{"kind":"accounts","type":"company","search":"acme inc"}`)
	if num(r[1][0]["total"]) != 1 {
		t.Errorf("account search: %v", r)
	}
	r = ask(t, es, `{"kind":"account","type":"company","id":"acme"}`)
	if r[0][0]["name"] != "Acme Inc" || num(r[0][0]["events"]) != 3 || len(r[1]) != 1 || r[1][0]["id"] != "alice" || len(r[3]) != 13 {
		t.Errorf("account: %v | %v | %d weeks", r[0], r[1], len(r[3]))
	}
}

func TestRejects(t *testing.T) {
	for _, spec := range []string{
		`{"kind":"trends",` + rng + `,"interval":"day","series":[{"event":"x","math":"median"}]}`,
		`{"kind":"funnel",` + rng + `,"steps":[{"events":["a"]}],"window":600}`,
		`{"kind":"funnel",` + rng + `,"steps":[{"events":["a"]},{"events":["b"]}],"window":10}`,
		`{"kind":"accounts","type":"bad type"}`,
		`{"kind":"persons","filter":{"countries":["gb'"]}}`,
		`{"kind":"retention",` + rng + `,"start":{"events":["a"]},"period":"year","periods":3}`,
		`{"kind":"trends","range":{"from":"2026-11-01","to":"2026-11-02","timezone":"x'; DROP"},"interval":"day","series":[{"event":"x","math":"total"}]}`,
	} {
		s, _ := Parse([]byte(spec))
		if _, err := Compile(s, store.Scope{ProjectID: 1, Environment: "production"}); err == nil {
			t.Errorf("accepted: %s", spec)
		}
	}
}

func TestWebStillAnswers(t *testing.T) {
	es := seed(t)
	r := ask(t, es, `{"kind":"web_overview",`+rng+`,"filters":[{"dimension":"browser","op":"is","value":"Chrome"}]}`)
	if num(r[0][0]["visitors"]) < 1 {
		t.Errorf("web_overview: %v", r)
	}
	for _, k := range []string{`{"kind":"web_series",` + rng + `,"metric":"visitors","interval":"day"}`, `{"kind":"web_buckets",` + rng + `,"interval":"day"}`,
		`{"kind":"web_breakdown",` + rng + `,"dimension":"entry_page"}`, `{"kind":"web_live"}`, `{"kind":"event_names"}`} {
		ask(t, es, k)
	}
}
