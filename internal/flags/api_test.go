package flags

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

type env struct {
	t   *testing.T
	mux *http.ServeMux
	s   *Store
}

func setup(t *testing.T) *env {
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	s := &Store{DB: meta.DB()}
	a := &API{Store: s, UserID: func(*http.Request) int64 { return 0 },
		Project: func(_ *http.Request, key string) (int64, error) {
			if key == "pk_ok" {
				return 1, nil
			}
			return 0, nil
		}}
	mux := http.NewServeMux()
	a.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	return &env{t, mux, s}
}

func (e *env) do(method, path, body string, hdr ...string) (*httptest.ResponseRecorder, map[string]any) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for i := 0; i+1 < len(hdr); i += 2 {
		r.Header.Set(hdr[i], hdr[i+1])
	}
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func TestFlagLifecycle(t *testing.T) {
	e := setup(t)
	w, f := e.do("POST", "/api/projects/1/flags", `{"key":"new-checkout","kind":"multivariate"}`)
	if w.Code != 201 || f["enabled"] != false {
		t.Fatalf("create: %d %v", w.Code, f)
	}
	id := f["id"].(string)
	if w, _ := e.do("POST", "/api/projects/1/flags", `{"key":"new-checkout","kind":"boolean"}`); w.Code != 409 {
		t.Fatalf("duplicate key: %d", w.Code)
	}
	if w, _ := e.do("POST", "/api/projects/1/flags", `{"key":"Bad Key","kind":"boolean"}`); w.Code != 400 {
		t.Fatalf("bad key: %d", w.Code)
	}

	// the ruleset is published in the save, with an ETag and a 304
	w, _ = e.do("GET", "/v1/flags?key=pk_ok", "")
	etag := w.Header().Get("ETag")
	if w.Code != 200 || etag == "" || !strings.Contains(w.Body.String(), `"new-checkout"`) {
		t.Fatalf("ruleset: %d %s", w.Code, w.Body)
	}
	if w, _ := e.do("GET", "/v1/flags?key=pk_ok", "", "If-None-Match", etag); w.Code != 304 {
		t.Fatalf("304: %d", w.Code)
	}
	if w, _ := e.do("GET", "/v1/flags?key=pk_bad", ""); w.Code != 401 {
		t.Fatalf("bad key: %d", w.Code)
	}

	// switched off: the default; on: a split
	_, res := e.do("POST", "/v1/flags/evaluate", `{"key":"pk_ok","device_id":"d1","flags":["new-checkout"]}`)
	if got := res["flags"].(map[string]any)["new-checkout"].(map[string]any); got["reason"] != Disabled || got["variant"] != "control" {
		t.Fatalf("off: %v", got)
	}
	w, f = e.do("PUT", "/api/projects/1/flags/"+id, `{"enabled":true,"comment":"launch"}`, "If-Match", "1")
	if w.Code != 200 || f["version"] != float64(2) {
		t.Fatalf("enable: %d %v", w.Code, f)
	}
	// someone else's stale save is refused
	if w, _ := e.do("PUT", "/api/projects/1/flags/"+id, `{"enabled":false}`, "If-Match", "1"); w.Code != 412 {
		t.Fatalf("stale save: %d", w.Code)
	}
	w2, _ := e.do("GET", "/v1/flags?key=pk_ok", "", "If-None-Match", etag)
	if w2.Code != 200 {
		t.Fatal("the ETag didn't change after a save")
	}
	_, res = e.do("POST", "/v1/flags/evaluate", `{"key":"pk_ok","device_id":"d1"}`)
	if got := res["flags"].(map[string]any)["new-checkout"].(map[string]any); got["reason"] != Split {
		t.Fatalf("on: %v", got)
	}

	// a rename keeps everyone's variant (the salt doesn't change)
	before := map[string]string{}
	pub, _ := e.s.Ruleset(context.Background(), 1)
	for i := 0; i < 200; i++ {
		before[fmt.Sprint("u", i)] = Evaluate(pub.Ruleset, "new-checkout", Context{DeviceID: fmt.Sprint("u", i)}).Variant
	}
	e.do("PUT", "/api/projects/1/flags/"+id, `{"key":"checkout-v2","enabled":true}`, "If-Match", "2")
	pub, _ = e.s.Ruleset(context.Background(), 1)
	for u, v := range before {
		if Evaluate(pub.Ruleset, "checkout-v2", Context{DeviceID: u}).Variant != v {
			t.Fatalf("%s changed variant after a rename", u)
		}
	}

	// weights must add up; a kill needs a reason and turns it off everywhere
	if w, _ := e.do("PUT", "/api/projects/1/flags/"+id, `{"enabled":true,"variants":[{"key":"control","weight":5000},{"key":"test","weight":4000}]}`, "If-Match", "3"); w.Code != 400 {
		t.Fatalf("weights: %d", w.Code)
	}
	if w, _ := e.do("POST", "/api/projects/1/flags/"+id+"/kill", `{}`); w.Code != 400 {
		t.Fatalf("kill without a reason: %d", w.Code)
	}
	e.do("POST", "/api/projects/1/flags/"+id+"/kill", `{"reason":"checkout errors"}`)
	_, res = e.do("POST", "/v1/flags/evaluate", `{"key":"pk_ok","device_id":"d1"}`)
	if got := res["flags"].(map[string]any)["checkout-v2"].(map[string]any); got["reason"] != Disabled {
		t.Fatalf("killed: %v", got)
	}

	// history, newest first, and revert
	_, h := e.do("GET", "/api/projects/1/flags/"+id+"/history", "")
	changes := h["changes"].([]any)
	if len(changes) != 4 || changes[0].(map[string]any)["summary"] != "Killed" || changes[0].(map[string]any)["comment"] != "checkout errors" {
		t.Fatalf("history: %v", changes)
	}
	// archived flags leave the list and the ruleset
	e.do("POST", "/api/projects/1/flags/"+id+"/archive", `{}`)
	_, l := e.do("GET", "/api/projects/1/flags", "")
	if len(l["flags"].([]any)) != 0 {
		t.Fatalf("archived flag still listed: %v", l)
	}
	w, _ = e.do("GET", "/v1/flags?key=pk_ok", "")
	if strings.Contains(w.Body.String(), "checkout-v2") {
		t.Fatal("archived flag still in the ruleset")
	}
}

func TestPrerequisiteCycleRefused(t *testing.T) {
	e := setup(t)
	_, a := e.do("POST", "/api/projects/1/flags", `{"key":"a","kind":"boolean"}`)
	_, b := e.do("POST", "/api/projects/1/flags", `{"key":"b","kind":"boolean","prerequisites":[{"flag":"a","variant":"true"}]}`)
	if b["id"] == nil {
		t.Fatalf("b: %v", b)
	}
	w, out := e.do("PUT", "/api/projects/1/flags/"+a["id"].(string), `{"prerequisites":[{"flag":"b","variant":"true"}]}`, "If-Match", "1")
	if w.Code != 400 || !strings.Contains(out["message"].(string), "circle") {
		t.Fatalf("cycle: %d %v", w.Code, out)
	}
}

func TestBudget(t *testing.T) {
	e := setup(t)
	big := strings.Repeat("x", 15<<10)
	for i := 0; i < 40; i++ {
		w, out := e.do("POST", "/api/projects/1/flags", fmt.Sprintf(`{"key":"cfg-%d","kind":"config","variants":[{"key":"on","payload":{"blob":"%s"}}]}`, i, big))
		if w.Code == 413 {
			if i < 30 {
				t.Fatalf("refused too early at %d", i)
			}
			if !strings.Contains(out["message"].(string), "500 KB") {
				t.Fatalf("message: %v", out)
			}
			return
		}
	}
	t.Fatal("never refused over 500 KB")
}

// target groups (FX-6): a rules group compiles into the ruleset; a cohort group's members stay on
// the server and come back from /v1/flags/groups; a group in use can't be deleted
func TestTargetGroups(t *testing.T) {
	e := setup(t)
	e.s.Members = func(_ context.Context, _, cohort int64, _ int) ([]string, error) {
		if cohort == 7 {
			return []string{"usr_paid", "dev-anon"}, nil
		}
		return nil, nil
	}
	e.s.DB.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	e.s.DB.Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'Site')`)
	if _, err := e.s.DB.Exec(`INSERT INTO cohorts (id, project_id, name, kind, def, status, members, created_at, updated_at) VALUES (7, 1, 'Paying', 'static', '{}', 'ready', 2, '2026-11-28T00:00:00Z', '2026-11-28T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	if w, _ := e.do("POST", "/api/projects/1/flag-groups", `{"name":"","kind":"rules"}`); w.Code != 400 {
		t.Fatalf("nameless group: %d", w.Code)
	}
	w, team := e.do("POST", "/api/projects/1/flag-groups", `{"name":"Team","kind":"rules","conditions":[{"scope":"person","property":"email","op":"ends_with","value":"@shop.example"}]}`)
	if w.Code != 201 {
		t.Fatalf("rules group: %d %v", w.Code, team)
	}
	w, paid := e.do("POST", "/api/projects/1/flag-groups", `{"name":"Paying","kind":"cohort","cohort_id":7}`)
	if w.Code != 201 || paid["cohort_name"] != "Paying" || paid["people"] != 2.0 {
		t.Fatalf("cohort group: %d %v", w.Code, paid)
	}
	if w, _ := e.do("POST", "/api/projects/1/flag-groups", `{"name":"Nope","kind":"cohort","cohort_id":99}`); w.Code != 400 {
		t.Fatalf("unknown cohort: %d", w.Code)
	}
	tid, pid := team["id"].(string), paid["id"].(string)

	// a flag pointing at both (in the team, or paying and not in the team)
	body := fmt.Sprintf(`{"key":"perk","kind":"boolean","enabled":true,"rules":[{"id":"a","rollout":10000,"variant":"true","conditions":[{"scope":"group","property":%q,"op":"in_group"}]},{"id":"b","rollout":10000,"variant":"true","conditions":[{"scope":"group","property":%q,"op":"in_group"},{"scope":"group","property":%q,"op":"not_in_group"}]}]}`, tid, pid, tid)
	if w, f := e.do("POST", "/api/projects/1/flags", body); w.Code != 201 {
		t.Fatalf("flag with groups: %d %v", w.Code, f)
	}
	if w, _ := e.do("POST", "/api/projects/1/flags", `{"key":"ghost","kind":"boolean","rules":[{"id":"a","rollout":10000,"variant":"true","conditions":[{"scope":"group","property":"tg_gone","op":"in_group"}]}]}`); w.Code != 400 {
		t.Fatalf("unknown group: %d", w.Code)
	}
	w, _ = e.do("GET", "/v1/flags?key=pk_ok", "")
	if !strings.Contains(w.Body.String(), `"@shop.example"`) || !strings.Contains(w.Body.String(), `"cohort":true`) || strings.Contains(w.Body.String(), "usr_paid") {
		t.Fatalf("ruleset groups (members must never ship): %s", w.Body)
	}
	_, g := e.do("GET", "/v1/flags/groups?key=pk_ok&u=usr_paid&d=x", "")
	if fmt.Sprint(g["groups"]) != "["+pid+"]" {
		t.Fatalf("visitor groups: %v", g)
	}
	_, g = e.do("GET", "/v1/flags/groups?key=pk_ok&u=&d=nobody", "")
	if fmt.Sprint(g["groups"]) != "[]" {
		t.Fatalf("visitor in no group: %v", g)
	}
	for _, c := range []struct{ ctx, want string }{
		{`"device_id":"d1","properties":{"person":{"email":"ada@shop.example"}}`, "true"},
		{`"device_id":"d1","user_id":"usr_paid"`, "true"},
		{`"device_id":"d1","user_id":"usr_free"`, "false"},
	} {
		_, res := e.do("POST", "/v1/flags/evaluate", `{"key":"pk_ok",`+c.ctx+`,"flags":["perk"]}`)
		if v := res["flags"].(map[string]any)["perk"].(map[string]any)["variant"]; v != c.want {
			t.Fatalf("%s: got %v", c.ctx, res)
		}
	}
	// in use: no delete; the list says who uses it
	if w, out := e.do("DELETE", "/api/projects/1/flag-groups/"+tid, ""); w.Code != 409 || !strings.Contains(fmt.Sprint(out["message"]), "perk") {
		t.Fatalf("delete in use: %d %v", w.Code, out)
	}
	_, list := e.do("GET", "/api/projects/1/flag-groups", "")
	if len(list["groups"].([]any)) != 2 {
		t.Fatalf("list: %v", list)
	}
	// editing a group republishes: the team domain changes for every flag at once
	if w, _ := e.do("PUT", "/api/projects/1/flag-groups/"+tid, `{"name":"Team","kind":"rules","conditions":[{"scope":"person","property":"email","op":"ends_with","value":"@clearlook.dev"}]}`); w.Code != 200 {
		t.Fatalf("edit group: %d", w.Code)
	}
	_, res := e.do("POST", "/v1/flags/evaluate", `{"key":"pk_ok","device_id":"d1","properties":{"person":{"email":"ada@clearlook.dev"}},"flags":["perk"]}`)
	if v := res["flags"].(map[string]any)["perk"].(map[string]any)["variant"]; v != "true" {
		t.Fatalf("after editing the group: %v", res)
	}
}

// templates (FX-9) lean on two server facts: a boolean flag keeps a payload given at creation (the
// maintenance banner's message), and the visitor endpoint answers the country for country rules
func TestTemplateFacts(t *testing.T) {
	e := setup(t)
	w, f := e.do("POST", "/api/projects/1/flags", `{"key":"maintenance-banner","kind":"boolean","variants":[{"key":"true","weight":0,"payload":{"message":"Back at 23:00"}},{"key":"false","weight":0}],"rules":[{"id":"a","rollout":10000,"variant":"true","conditions":[]}]}`)
	if w.Code != 201 || !strings.Contains(fmt.Sprint(f["variants"]), "Back at 23:00") {
		t.Fatalf("banner payload: %d %v", w.Code, f)
	}
	if w, f := e.do("POST", "/api/projects/1/flags", `{"key":"country-launch","kind":"boolean","rules":[{"id":"a","rollout":10000,"variant":"true","conditions":[{"scope":"device","property":"country","op":"in","value":["NG"]}]}]}`); w.Code != 201 {
		t.Fatalf("country flag: %d %v", w.Code, f)
	}
	_, g := e.do("GET", "/v1/flags/groups?key=pk_ok", "")
	if _, ok := g["country"]; ok {
		t.Fatalf("no lookup wired, no country: %v", g)
	}
	setupCountry := func(r *http.Request) string { return "NG" }
	a := &API{Store: e.s, UserID: func(*http.Request) int64 { return 0 }, Country: setupCountry, Project: func(*http.Request, string) (int64, error) { return 1, nil }}
	mux := http.NewServeMux()
	a.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	rw := httptest.NewRecorder()
	mux.ServeHTTP(rw, httptest.NewRequest("GET", "/v1/flags/groups?key=pk_ok", nil))
	if !strings.Contains(rw.Body.String(), `"country":"NG"`) || rw.Header().Get("Cache-Control") != "private, max-age=60" {
		t.Fatalf("country: %s %v", rw.Body, rw.Header())
	}
	_, res := e.do("POST", "/v1/flags/evaluate", `{"key":"pk_ok","device_id":"d","properties":{"device":{"country":"NG"}},"flags":["country-launch","maintenance-banner"]}`)
	fl := res["flags"].(map[string]any)
	if fl["country-launch"].(map[string]any)["variant"] != "false" { // created off
		t.Fatalf("off until turned on: %v", fl)
	}
}
