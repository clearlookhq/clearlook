package flags

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"
)

// published MurmurHash3 x86 32-bit values
func TestMurmur3Known(t *testing.T) {
	for _, c := range []struct {
		in   string
		seed uint32
		want uint32
	}{
		{"", 0, 0},
		{"", 1, 0x514e28b7},
		{"hello", 0, 0x248bfa47},
		{"test", 0, 0xba6bd213},
		{"The quick brown fox jumps over the lazy dog", 0, 0x2e4ff723},
	} {
		if got := Murmur3([]byte(c.in), c.seed); got != c.want {
			t.Errorf("murmur3(%q, %d) = %#x, want %#x", c.in, c.seed, got, c.want)
		}
	}
}

func flagWith(rules ...Rule) *Ruleset {
	return &Ruleset{Version: 1, HashVersion: 1, Flags: map[string]*Flag{
		"new-checkout": {Key: "new-checkout", Salt: "s1", Kind: "multivariate", Enabled: true, BucketBy: "device", DefaultVariant: "control",
			Variants: []Variant{{Key: "control", Weight: 5000}, {Key: "test", Weight: 5000, Payload: json.RawMessage(`{"color":"orange"}`)}}, Rules: rules},
	}}
}

func TestRulesInOrderAndMissing(t *testing.T) {
	rs := flagWith(
		Rule{ID: "team", Conditions: []Condition{{Scope: "person", Property: "email", Op: "ends_with", Value: "@shop.example"}}, Rollout: 10000, Variant: "test"},
		Rule{ID: "everyone", Rollout: 10000},
	)
	c := Context{DeviceID: "d1", Properties: map[string]map[string]any{"person": {"email": "ada@shop.example"}}}
	if r := Evaluate(rs, "new-checkout", c); r.Variant != "test" || r.Reason != TargetingMatch || r.RuleID != "team" || string(r.Payload) != `{"color":"orange"}` {
		t.Fatalf("team member: %+v", r)
	}
	// no email: the first rule fails, the property is reported, the split rule assigns
	r := Evaluate(rs, "new-checkout", Context{DeviceID: "d1"})
	if r.Reason != Split || r.RuleID != "everyone" || len(r.MissingProperties) != 1 || r.MissingProperties[0] != "person.email" {
		t.Fatalf("anonymous: %+v", r)
	}
	// the same unit gets the same variant every time
	for i := 0; i < 5; i++ {
		if again := Evaluate(rs, "new-checkout", Context{DeviceID: "d1"}); again.Variant != r.Variant {
			t.Fatal("not sticky")
		}
	}
	if r := Evaluate(rs, "nope", c); r.Reason != FlagNotFound {
		t.Fatalf("missing flag: %+v", r)
	}
}

func TestRolloutOnlyAdds(t *testing.T) {
	at := func(pct int) map[string]bool {
		rs := flagWith(Rule{ID: "r", Rollout: pct, Variant: "test"})
		in := map[string]bool{}
		for i := 0; i < 20000; i++ {
			u := fmt.Sprint("u", i)
			if Evaluate(rs, "new-checkout", Context{DeviceID: u}).Reason == TargetingMatch {
				in[u] = true
			}
		}
		return in
	}
	ten, fifty := at(1000), at(5000)
	for u := range ten {
		if !fifty[u] {
			t.Fatalf("%s was admitted at 10%% but not 50%%", u)
		}
	}
	if share := float64(len(fifty)) / 20000; share < 0.47 || share > 0.53 {
		t.Fatalf("50%% rollout admitted %.3f", share)
	}
}

func TestOperatorsAndSwitches(t *testing.T) {
	cond := func(op string, v any, prop any) bool {
		rs := flagWith(Rule{ID: "r", Rollout: 10000, Variant: "test", Conditions: []Condition{{Scope: "person", Property: "p", Op: op, Value: v}}})
		props := map[string]map[string]any{"person": {}}
		if prop != nil {
			props["person"]["p"] = prop
		}
		return Evaluate(rs, "new-checkout", Context{DeviceID: "d", Properties: props}).Variant == "test"
	}
	cases := []struct {
		op         string
		value, has any
		want       bool
	}{
		{"equals", "pro", "pro", true}, {"equals", "pro", "Pro", false}, {"not_equals", "pro", "free", true},
		{"in", []any{"NG", "GH"}, "GH", true}, {"not_in", []any{"NG"}, "GH", true},
		{"contains", "shop", "myshop.com", true}, {"starts_with", "my", "myshop", true}, {"ends_with", ".com", "a.com", true},
		{"regex", `^v\d+$`, "v12", true}, {"gt", 10.0, 11.0, true}, {"lte", 10.0, 10.0, true}, {"lt", "5", "7", false},
		{"before", "2026-12-01", "2026-11-27", true}, {"after", "2026-12-01", "2026-11-27", false},
		{"semver_gte", "1.10.0", "v1.9.3", false}, {"semver_gt", "1.9.0", "1.10.0", true},
		{"is_set", nil, "x", true}, {"is_set", nil, nil, false}, {"is_not_set", nil, nil, true},
		{"equals", "pro", nil, false},
	}
	for _, c := range cases {
		if got := cond(c.op, c.value, c.has); got != c.want {
			t.Errorf("%s %v on %v: %v, want %v", c.op, c.value, c.has, got, c.want)
		}
	}
	// ignoreCase
	rs := flagWith(Rule{ID: "r", Rollout: 10000, Variant: "test", Conditions: []Condition{{Scope: "person", Property: "plan", Op: "equals", Value: "pro", IgnoreCase: true}}})
	if Evaluate(rs, "new-checkout", Context{Properties: map[string]map[string]any{"person": {"plan": "PRO"}}}).Variant != "test" {
		t.Error("ignoreCase")
	}
	// switched off, a schedule not started, a failed prerequisite
	rs.Flags["new-checkout"].Enabled = false
	if r := Evaluate(rs, "new-checkout", Context{}); r.Reason != Disabled || r.Variant != "control" {
		t.Errorf("disabled: %+v", r)
	}
	later := time.Now().Add(time.Hour)
	rs = flagWith(Rule{ID: "r", Rollout: 10000, Variant: "test", StartsAt: &later})
	if r := Evaluate(rs, "new-checkout", Context{DeviceID: "d"}); r.Reason != Default {
		t.Errorf("schedule: %+v", r)
	}
	rs = flagWith(Rule{ID: "r", Rollout: 10000, Variant: "test"})
	rs.Flags["new-checkout"].Prerequisites = []Prerequisite{{Flag: "gate", Variant: "true"}}
	rs.Flags["gate"] = &Flag{Key: "gate", Salt: "g", Kind: "boolean", Enabled: true, DefaultVariant: "false", Variants: []Variant{{Key: "true"}, {Key: "false"}}}
	if r := Evaluate(rs, "new-checkout", Context{DeviceID: "d"}); r.Reason != PrerequisiteFailed {
		t.Errorf("prerequisite: %+v", r)
	}
	// a split with no unit to bucket on
	rs = flagWith(Rule{ID: "r", Rollout: 10000})
	if r := Evaluate(rs, "new-checkout", Context{}); r.Reason != TargetingKeyMissing {
		t.Errorf("no unit: %+v", r)
	}
}

// the shared vector file every SDK's CI runs (FF-07): 1,200 cases of salt, unit, seed and bucket
func TestHashVectors(t *testing.T) {
	type vec struct {
		Salt   string `json:"salt"`
		Unit   string `json:"unit"`
		Seed   uint32 `json:"seed"`
		Bucket int    `json:"bucket"`
	}
	var vs []vec
	units := []string{"", "a", "ab", "abc", "abcd", "0193a0b0-0000-7000-8000-000000000001", "ünïcødé", "user@example.com", "😀", "acct_42"}
	for i := 0; i < 60; i++ {
		salt := fmt.Sprintf("salt-%d", i*7919)
		for _, u := range units {
			for _, seed := range []uint32{0, 1} {
				vs = append(vs, vec{salt, u, seed, Bucket(salt, u, seed)})
			}
		}
	}
	path := "testdata/hash_vectors.json"
	if os.Getenv("UPDATE_VECTORS") == "1" {
		os.MkdirAll("testdata", 0o755)
		b, _ := json.MarshalIndent(vs, "", " ")
		os.WriteFile(path, append(b, '\n'), 0o644)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%s: %v (run with UPDATE_VECTORS=1 once)", path, err)
	}
	var want []vec
	json.Unmarshal(raw, &want)
	if len(want) < 1000 {
		t.Fatalf("only %d vectors", len(want))
	}
	for _, w := range want {
		if got := Bucket(w.Salt, w.Unit, w.Seed); got != w.Bucket {
			t.Fatalf("%+v: got %d", w, got)
		}
	}
}

// eval_cases.json: one ruleset, many contexts and Go's answer for every flag; the browser module
// must give the same variant and reason for each (the parity test in packages/flags-web)
func TestEvalCasesFile(t *testing.T) {
	ops := []struct {
		op    string
		value any
	}{
		{"equals", "pro"}, {"not_equals", "pro"}, {"in", []any{"NG", "GH"}}, {"not_in", []any{"NG"}}, {"contains", "shop"},
		{"not_contains", "shop"}, {"starts_with", "my"}, {"ends_with", ".com"}, {"regex", `^v\d+$`}, {"gt", 10.0}, {"gte", 10.0},
		{"lt", 10.0}, {"lte", 10.0}, {"before", "2026-12-01"}, {"after", "2026-12-01"}, {"semver_gt", "1.9.0"},
		{"semver_gte", "1.10.0"}, {"semver_lt", "2.0.0"}, {"semver_lte", "1.10.0"}, {"is_set", nil}, {"is_not_set", nil},
	}
	rs := &Ruleset{Version: 1, HashVersion: 1, Flags: map[string]*Flag{}}
	for i, o := range ops {
		k := fmt.Sprintf("op-%d-%s", i, o.op)
		rs.Flags[k] = &Flag{Key: k, Salt: fmt.Sprint("salt", i), Kind: "boolean", Enabled: true, DefaultVariant: "false", BucketBy: "device",
			Variants: []Variant{{Key: "true"}, {Key: "false"}}, Rules: []Rule{{ID: "r", Rollout: 10000, Variant: "true", Conditions: []Condition{{Scope: "person", Property: "p", Op: o.op, Value: o.value}}}}}
	}
	rs.Flags["split"] = &Flag{Key: "split", Salt: "abc", Kind: "multivariate", Enabled: true, DefaultVariant: "a", BucketBy: "device",
		Variants: []Variant{{Key: "a", Weight: 3333}, {Key: "b", Weight: 3333}, {Key: "c", Weight: 3334}}, Rules: []Rule{{ID: "half", Rollout: 5000}}}
	rs.Flags["acct"] = &Flag{Key: "acct", Salt: "acc", Kind: "boolean", Enabled: true, DefaultVariant: "false", BucketBy: "account",
		Variants: []Variant{{Key: "true"}, {Key: "false"}}, Rules: []Rule{{ID: "r", Rollout: 2500, Variant: "true"}}}
	rs.Flags["gated"] = &Flag{Key: "gated", Salt: "g", Kind: "boolean", Enabled: true, DefaultVariant: "false", BucketBy: "device",
		Variants: []Variant{{Key: "true"}, {Key: "false"}}, Prerequisites: []Prerequisite{{Flag: "split", Variant: "b"}}, Rules: []Rule{{ID: "r", Rollout: 10000, Variant: "true"}}}
	// target groups: a rules group, a cohort group (membership from the context), and not-in
	rs.Groups = map[string]*Group{
		"tg_pro":    {Conditions: []Condition{{Scope: "person", Property: "p", Op: "in", Value: []any{"pro", "PRO"}, IgnoreCase: true}}},
		"tg_cohort": {Cohort: true},
	}
	for _, g := range []struct{ key, group, op string }{{"grp-rules", "tg_pro", "in_group"}, {"grp-not", "tg_pro", "not_in_group"}, {"grp-cohort", "tg_cohort", "in_group"}, {"grp-missing", "tg_gone", "in_group"}} {
		rs.Flags[g.key] = &Flag{Key: g.key, Salt: g.key, Kind: "boolean", Enabled: true, DefaultVariant: "false", BucketBy: "device",
			Variants: []Variant{{Key: "true"}, {Key: "false"}}, Rules: []Rule{{ID: "r", Rollout: 7000, Variant: "true", Conditions: []Condition{{Scope: "group", Property: g.group, Op: g.op}}}}}
	}
	values := []any{"pro", "PRO", "myshop.com", "GH", "v12", "x", 9.0, 10.0, 11.0, "2026-11-27", "2026-12-25", "1.9.3", "1.10.0", "2.1.0", nil}
	type tc struct {
		Context Context              `json:"context"`
		Now     int64                `json:"now"`
		Want    map[string][2]string `json:"want"`
	}
	var cases []tc
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 90; i++ {
		c := Context{DeviceID: fmt.Sprint("dev-", i), AccountID: fmt.Sprint("acct-", i%17), Properties: map[string]map[string]any{"person": {}}, Now: now}
		if v := values[i%len(values)]; v != nil {
			c.Properties["person"]["p"] = v
		}
		if i%3 == 0 {
			c.Groups = []string{"tg_cohort"}
		}
		want := map[string][2]string{}
		for k := range rs.Flags {
			r := Evaluate(rs, k, c)
			want[k] = [2]string{r.Variant, r.Reason}
		}
		cases = append(cases, tc{c, now.UnixMilli(), want})
	}
	if os.Getenv("UPDATE_VECTORS") == "1" {
		b, _ := json.MarshalIndent(map[string]any{"ruleset": rs, "cases": cases}, "", " ")
		os.WriteFile("testdata/eval_cases.json", append(b, '\n'), 0o644)
	}
	raw, err := os.ReadFile("testdata/eval_cases.json")
	if err != nil {
		t.Fatalf("testdata/eval_cases.json: %v (run with UPDATE_VECTORS=1 once)", err)
	}
	var file struct {
		Ruleset *Ruleset `json:"ruleset"`
		Cases   []tc     `json:"cases"`
	}
	json.Unmarshal(raw, &file)
	for _, c := range file.Cases {
		c.Context.Now = time.UnixMilli(c.Now)
		for k, w := range c.Want {
			r := Evaluate(file.Ruleset, k, c.Context)
			if r.Variant != w[0] || r.Reason != w[1] {
				t.Fatalf("%s %+v: %s/%s, file says %v", k, c.Context, r.Variant, r.Reason, w)
			}
		}
	}
}
