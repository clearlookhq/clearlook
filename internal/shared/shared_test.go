package shared

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

type rig struct {
	t    *testing.T
	s    *Service
	mux  *http.ServeMux
	code map[string]string
}

func newRig(t *testing.T, shared bool) *rig {
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	g := &rig{t: t, mux: http.NewServeMux(), code: map[string]string{}}
	g.s = &Service{DB: meta.DB(), Shared: shared, Dev: true, BaseURL: "https://stats.example.test"}
	g.s.sent = func(email, code string) { g.code[email] = code }
	pass := func(h http.HandlerFunc) http.HandlerFunc { return h }
	g.s.Mount(g.mux, pass, func(*http.Request) bool { return true })
	return g
}

func (g *rig) call(method, path, body string) (int, map[string]any, *http.Response) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "203.0.113.9:5000"
	w := httptest.NewRecorder()
	g.mux.ServeHTTP(w, r)
	out := map[string]any{}
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out, w.Result()
}

func TestSignUpWithCode(t *testing.T) {
	g := newRig(t, true)
	if _, st, _ := g.call("GET", "/api/signup/v1/state", ""); st["open"] != true {
		t.Fatalf("state %v", st)
	}
	n, out, _ := g.call("POST", "/api/signup/v1/start", `{"email":"Ada@Example.com","name":"Ada Lovelace","timezone":"Europe/London","accept_terms":true}`)
	// signing in by code with no account: a plain answer, not the sign-up form's terms box
	if n, out, _ := g.call("POST", "/api/signup/v1/start", `{"email":"nobody@example.com","intent":"signin"}`); n != 404 || out["code"] != "no_account" {
		t.Errorf("code sign-in, no account: %d %v", n, out)
	}
	if n, out, _ := g.call("POST", "/api/signup/v1/start", `{"email":"zed@example.com","name":"Zed"}`); n != 400 || out["code"] != "terms_needed" {
		t.Fatalf("sign-up without agreeing: %d %v", n, out)
	}
	if n != 200 || out["sent"] != true || len(g.code["ada@example.com"]) != 4 {
		t.Fatalf("start %d %v %v", n, out, g.code)
	}
	code := g.code["ada@example.com"]
	wrong := "0000"
	if code == wrong {
		wrong = "1111"
	}
	n, out, _ = g.call("POST", "/api/signup/v1/verify", `{"email":"ada@example.com","code":"`+wrong+`"}`)
	if n != 400 || out["code"] != "wrong_code" || !strings.Contains(out["message"].(string), "4 tries left") {
		t.Fatalf("wrong code %d %v", n, out)
	}
	n, out, res := g.call("POST", "/api/signup/v1/verify", `{"email":"ada@example.com","code":"`+code[:2]+` `+code[2:]+`"}`)
	if n != 200 || out["created"] != true {
		t.Fatalf("verify %d %v", n, out)
	}
	if len(res.Cookies()) == 0 {
		t.Fatal("no session cookie")
	}
	var org, role, tz string
	g.s.DB.QueryRow(`SELECT o.name, r.name, json_extract(o.settings, '$.timezone') FROM memberships m JOIN organisations o ON o.id = m.organisation_id
		JOIN roles r ON r.id = m.role_id JOIN users u ON u.id = m.user_id WHERE u.email = 'ada@example.com'`).Scan(&org, &role, &tz)
	if org != "Ada's team" || role != "owner" || tz != "Europe/London" {
		t.Fatalf("account %q %q %q", org, role, tz)
	}
	// a code works once
	if n, _, _ := g.call("POST", "/api/signup/v1/verify", `{"email":"ada@example.com","code":"`+code+`"}`); n != 400 {
		t.Fatalf("replayed code %d", n)
	}
	// next time the same email gets a sign-in code, and signs in to the same account
	g.call("POST", "/api/signup/v1/start", `{"email":"ada@example.com"}`)
	n, out, _ = g.call("POST", "/api/signup/v1/verify", `{"email":"ada@example.com","code":"`+g.code["ada@example.com"]+`"}`)
	if n != 200 || out["created"] != false {
		t.Fatalf("sign in %d %v", n, out)
	}
	var users int
	g.s.DB.QueryRow(`SELECT count(*) FROM users`).Scan(&users)
	if users != 1 {
		t.Fatalf("users %d", users)
	}
}

func TestCodeLimits(t *testing.T) {
	g := newRig(t, true)
	for i := 0; i < 3; i++ {
		if n, _, _ := g.call("POST", "/api/signup/v1/start", `{"email":"bo@example.com","name":"Bo","accept_terms":true}`); n != 200 {
			t.Fatalf("send %d: %d", i, n)
		}
	}
	if n, out, _ := g.call("POST", "/api/signup/v1/start", `{"email":"bo@example.com","name":"Bo","accept_terms":true}`); n != 429 || out["code"] != "too_many_codes" {
		t.Fatalf("fourth code %d %v", n, out)
	}
	// five wrong tries spend the code
	for i := 0; i < 5; i++ {
		g.call("POST", "/api/signup/v1/verify", `{"email":"bo@example.com","code":"9999"}`)
	}
	if c := g.code["bo@example.com"]; c != "9999" {
		if n, out, _ := g.call("POST", "/api/signup/v1/verify", `{"email":"bo@example.com","code":"`+c+`"}`); n != 400 || out["code"] != "code_expired" {
			t.Fatalf("after 5 wrong tries %d %v", n, out)
		}
	}
	// throwaway inboxes and bad addresses
	if n, out, _ := g.call("POST", "/api/signup/v1/start", `{"email":"x@mailinator.com","accept_terms":true}`); n != 400 || out["code"] != "disposable_email" {
		t.Fatalf("disposable %d %v", n, out)
	}
	if n, _, _ := g.call("POST", "/api/signup/v1/start", `{"email":"not an email"}`); n != 400 {
		t.Fatalf("bad email %d", n)
	}
	// an expired code
	g.call("POST", "/api/signup/v1/start", `{"email":"cy@example.com","accept_terms":true}`)
	g.s.now = func() time.Time { return time.Now().UTC().Add(16 * time.Minute) }
	if n, out, _ := g.call("POST", "/api/signup/v1/verify", `{"email":"cy@example.com","code":"`+g.code["cy@example.com"]+`"}`); n != 400 || out["code"] != "code_expired" {
		t.Fatalf("expired %d %v", n, out)
	}
}

func TestPausedGoesToWaitlist(t *testing.T) {
	g := newRig(t, true)
	g.call("PATCH", "/api/instance/signups", `{"paused":true}`)
	n, out, _ := g.call("POST", "/api/signup/v1/start", `{"email":"dee@example.com","name":"Dee","accept_terms":true}`)
	if n != 200 || out["waitlisted"] != true || out["place"] != float64(1) || g.code["dee@example.com"] != "" {
		t.Fatalf("paused start %d %v", n, out)
	}
	if _, st, _ := g.call("GET", "/api/signup/v1/state", ""); st["open"] != false {
		t.Fatalf("state while paused %v", st)
	}
	// reopen: the invite gives a 72-hour place that works even if sign-ups pause again
	g.call("PATCH", "/api/instance/signups", `{"paused":false}`)
	g.s.invite(context.Background())
	g.call("PATCH", "/api/instance/signups", `{"paused":true}`)
	if n, out, _ := g.call("POST", "/api/signup/v1/start", `{"email":"dee@example.com","name":"Dee","accept_terms":true}`); n != 200 || out["sent"] != true {
		t.Fatalf("invited start %d %v", n, out)
	}
	if n, _, _ := g.call("POST", "/api/signup/v1/verify", `{"email":"dee@example.com","code":"`+g.code["dee@example.com"]+`"}`); n != 200 {
		t.Fatalf("invited verify %d", n)
	}
	var joined string
	g.s.DB.QueryRow(`SELECT coalesce(joined_at, '') FROM waitlist WHERE email = 'dee@example.com'`).Scan(&joined)
	if joined == "" {
		t.Fatal("waitlist row not marked joined")
	}
}

func TestSelfHostedNoNewAccounts(t *testing.T) {
	g := newRig(t, false)
	n, out, _ := g.call("POST", "/api/signup/v1/start", `{"email":"eve@example.com","name":"Eve"}`)
	if n != 200 || out["sent"] != true || g.code["eve@example.com"] != "" {
		t.Fatalf("self-host unknown email %d %v %v", n, out, g.code)
	}
	if _, st, _ := g.call("GET", "/api/signup/v1/state", ""); st["open"] != false || st["codes"] != true {
		t.Fatalf("self-host state %v", st)
	}
}

func TestBudgetAndTriggers(t *testing.T) {
	g := newRig(t, true)
	g.s.PerDay = 10 // 6 for new-account codes
	for i := 0; i < 6; i++ {
		g.s.spend(context.Background(), "signup")
	}
	if paused, why := g.s.Paused(context.Background()); !paused || why[0] != "email" {
		t.Fatalf("budget spent: %v %v", paused, why)
	}
	// a trigger counts only after 15 minutes
	t0 := time.Now()
	g.s.settle(t0, map[string]bool{"disk": true})
	if len(g.s.reasons) != 0 {
		t.Fatal("paused at once")
	}
	g.s.settle(t0.Add(15*time.Minute), map[string]bool{"disk": true})
	if len(g.s.reasons) != 1 {
		t.Fatalf("not paused after 15 minutes: %v", g.s.reasons)
	}
	g.s.settle(t0.Add(16*time.Minute), map[string]bool{})
	if len(g.s.reasons) != 0 {
		t.Fatal("still paused after the trigger cleared")
	}
	if orgName("", "james@example.com") != "james' team" || slugOf("Ada's team!") != "ada-s-team" || !disposable("a@x.mailinator.com") {
		t.Fatal("helpers")
	}
}
