package links

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// DL-21: an invite link credits its sharer when the invitee signs up, once, and the app's server
// hears it through a signed webhook
func TestReferralKit(t *testing.T) {
	e := appSetup(t)
	e.makeAppLink(e.makeApp(), "") // the project already sends people to shop.example
	e.s.KeyProject = func(r *http.Request, key string) (int64, error) {
		if p, ok := map[string]int64{"pk_shop": 1, "pk_other": 2}[key]; ok {
			return p, nil
		}
		return 0, errors.New("no")
	}
	mobile := func(key, path, body string) (int, map[string]any) {
		r := httptest.NewRequest("POST", path, strings.NewReader(body))
		r.Header.Set("X-Clearlook-Key", key)
		r.Header.Set("X-Clearlook-Sdk", "android/flutter-0.2.0")
		w := httptest.NewRecorder()
		e.api.ServeHTTP(w, r)
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	server := func(method, path, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("X-Role", "admin")
		r.Header.Set("X-Clearlook-Project", "1")
		w := httptest.NewRecorder()
		e.api.ServeHTTP(w, r)
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}

	// the app's server listens for referral.qualified
	var mu sync.Mutex
	var got []*http.Request
	var bodies []string
	fail := 1 // the first delivery fails, to see the retry
	recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		got, bodies = append(got, r), append(bodies, string(b))
		if fail > 0 {
			fail--
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer recv.Close()
	e.s.HookClient = recv.Client()
	code, hook := server("POST", "/api/v1/webhooks", `{"url":"`+strings.Replace(recv.URL, "http://", "https://", 1)+`","events":["referral.qualified"]}`)
	if code != 201 || !strings.HasPrefix(hook["secret"].(string), "whsec_") {
		t.Fatalf("webhook: %d %v", code, hook)
	}
	// the test server speaks http: point the stored address at it
	e.s.db().Exec(`UPDATE link_webhooks SET url = ?`, recv.URL)
	if code, m := server("POST", "/api/v1/webhooks", `{"url":"https://x.example/h","events":["link.nope"]}`); code != 400 || m["field"] != "events" {
		t.Fatalf("unknown event: %d %v", code, m)
	}

	// the inviter makes an invite link: the same one every time, with no user id inside it
	long := "https://go.shop.example/?link=" + url.QueryEscape("https://shop.example/invite") + "&st=Join"
	code, inv := mobile("pk_shop", "/api/mobile/v1/links/invite", `{"user_id":"u_ada","long_link":"`+long+`"}`)
	short, _ := inv["short_url"].(string)
	if code != 200 || !strings.HasPrefix(short, "https://go.shop.example/~r") || strings.Contains(short, "ada") {
		t.Fatalf("invite: %d %v", code, inv)
	}
	if _, again := mobile("pk_shop", "/api/mobile/v1/links/invite", `{"user_id":"u_ada","long_link":"`+long+`"}`); again["short_url"] != short {
		t.Fatalf("a second invite link for the same person: %v", again)
	}
	if code, m := mobile("pk_shop", "/api/mobile/v1/links/invite", `{"user_id":"ada@shop.example","long_link":"`+long+`"}`); code != 400 || m["field"] != "user_id" {
		t.Fatalf("an email as user id: %d %v", code, m)
	}
	if code, _ := mobile("pk_shop", "/api/mobile/v1/links/invite", `{"user_id":"+234 803 555 0101","long_link":"`+long+`"}`); code != 400 {
		t.Fatalf("a phone number as user id: %d", code)
	}
	linkID := inv["link_id"].(string)

	// the invitee's app resolves it and is told it is an invite
	slug := strings.TrimPrefix(short, "https://go.shop.example")
	r := httptest.NewRequest("GET", "/api/mobile/v1/link?url="+url.QueryEscape("https://go.shop.example"+slug), nil)
	r.Header.Set("X-Clearlook-Key", "pk_shop")
	w := httptest.NewRecorder()
	e.api.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), `"invite":true`) || !strings.Contains(w.Body.String(), `"path":"/invite"`) {
		t.Fatalf("resolve: %d %s", w.Code, w.Body)
	}

	// the inviter can't credit themselves; another project's key can't use the link
	if code, m := mobile("pk_shop", "/api/mobile/v1/referrals", `{"link_id":"`+linkID+`","user_id":"u_ada","event":"signup"}`); code != 409 || m["code"] != "self_referral" {
		t.Fatalf("self referral: %d %v", code, m)
	}
	if code, _ := mobile("pk_other", "/api/mobile/v1/referrals", `{"link_id":"`+linkID+`","user_id":"u_bo"}`); code != 404 {
		t.Fatalf("another project: %d", code)
	}

	// the invitee signs up: setUserId joins, qualifyReferral("signup") qualifies
	code, m := mobile("pk_shop", "/api/mobile/v1/referrals", `{"link_id":"`+linkID+`","click_id":"abcdefgh12","user_id":"u_bo"}`)
	if code != 200 || m["referral"].(map[string]any)["reward_status"] != "pending" {
		t.Fatalf("join: %d %v", code, m)
	}
	code, m = mobile("pk_shop", "/api/mobile/v1/referrals", `{"link_id":"`+linkID+`","click_id":"abcdefgh12","user_id":"u_bo","event":"signup"}`)
	ref := m["referral"].(map[string]any)
	if code != 200 || ref["qualified_by"] != "app" || ref["reward_status"] != "qualified" || ref["referrer_user_id"] != "u_ada" {
		t.Fatalf("qualify: %d %v", code, m)
	}
	// again from the app: nothing new
	mobile("pk_shop", "/api/mobile/v1/referrals", `{"link_id":"`+linkID+`","click_id":"abcdefgh12","user_id":"u_bo","event":"signup"}`)
	// the same tap signing up a second account doesn't count
	if code, m := mobile("pk_shop", "/api/mobile/v1/referrals", `{"link_id":"`+linkID+`","click_id":"abcdefgh12","user_id":"u_bo2","event":"signup"}`); code != 409 || m["code"] != "click_used" {
		t.Fatalf("second account from one tap: %d %v", code, m)
	}

	// the app's server confirms: source server, a second delivery
	code, m = server("POST", "/api/v1/referrals/qualify", `{"user_id":"u_bo","event":"signup"}`)
	if code != 200 || m["referral"].(map[string]any)["qualified_by"] != "server" || m["changed"] != true {
		t.Fatalf("server qualify: %d %v", code, m)
	}
	if code, m := server("POST", "/api/v1/referrals/qualify", `{"user_id":"u_nobody"}`); code != 404 || m["code"] != "not_referred" {
		t.Fatalf("not referred: %d %v", code, m)
	}

	// deliveries: two queued (app, server); the first try of the first fails and is retried later
	e.s.DeliverDue(context.Background())
	var pending, delivered int
	e.s.db().QueryRow(`SELECT COUNT(*) FROM link_webhook_deliveries WHERE status = 'pending'`).Scan(&pending)
	e.s.db().QueryRow(`SELECT COUNT(*) FROM link_webhook_deliveries WHERE status = 'delivered'`).Scan(&delivered)
	if pending != 1 || delivered != 1 {
		t.Fatalf("after the first round: %d pending, %d delivered", pending, delivered)
	}
	e.s.db().Exec(`UPDATE link_webhook_deliveries SET next_at = ? WHERE status = 'pending'`, iso(time.Now().Add(-time.Second)))
	e.s.DeliverDue(context.Background())
	e.s.db().QueryRow(`SELECT COUNT(*) FROM link_webhook_deliveries WHERE status = 'delivered'`).Scan(&delivered)
	if delivered != 2 {
		t.Fatalf("retry not delivered: %d", delivered)
	}
	mu.Lock()
	if len(got) != 3 || got[0].Header.Get("webhook-id") != got[2].Header.Get("webhook-id") && got[1].Header.Get("webhook-id") != got[2].Header.Get("webhook-id") {
		t.Fatalf("a retry must keep its webhook-id: %d requests", len(got))
	}
	// the signature checks out with the secret the API gave once
	h := got[2]
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(hook["secret"].(string), "whsec_"))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(h.Header.Get("webhook-id") + "." + h.Header.Get("webhook-timestamp") + "." + bodies[2]))
	if h.Header.Get("webhook-signature") != "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("signature does not verify")
	}
	var body struct {
		Type string         `json:"type"`
		Data map[string]any `json:"data"`
	}
	json.Unmarshal([]byte(bodies[0]), &body)
	if body.Type != "referral.qualified" || body.Data["referrer_user_id"] != "u_ada" || body.Data["invitee_user_id"] != "u_bo" || body.Data["event"] != "signup" {
		t.Fatalf("payload: %s", bodies[0])
	}
	mu.Unlock()

	// the dashboard: top referrers, then the reward is marked given
	code, m = server("GET", "/api/projects/1/referrals", "")
	top := m["top"].([]any)
	if code != 200 || len(top) != 1 || top[0].(map[string]any)["user_id"] != "u_ada" || top[0].(map[string]any)["qualified"] != float64(1) {
		t.Fatalf("list: %d %v", code, m)
	}
	rid := ref["id"].(string)
	if code, m := server("PATCH", "/api/v1/referrals/"+rid, `{"reward_status":"rewarded"}`); code != 200 || m["referral"].(map[string]any)["reward_status"] != "rewarded" {
		t.Fatalf("rewarded: %d %v", code, m)
	}
	if code, m := server("GET", "/api/v1/webhooks/"+hook["id"].(string)+"/deliveries", ""); code != 200 || len(m["deliveries"].([]any)) != 2 {
		t.Fatalf("delivery log: %d %v", code, m)
	}
}

// a webhook that answers 410 is not tried again
func TestWebhookGoneStops(t *testing.T) {
	e := appSetup(t)
	recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(410) }))
	defer recv.Close()
	e.s.HookClient = recv.Client()
	e.s.db().Exec(`INSERT INTO link_webhooks (id, project_id, url, events, secret, created_at) VALUES ('wh_1', 1, ?, '["referral.qualified"]', 'whsec_AAAA', '2026-12-01')`, recv.URL)
	e.s.Emit(context.Background(), 1, "referral.qualified", map[string]any{"x": 1})
	e.s.Emit(context.Background(), 2, "referral.qualified", map[string]any{"x": 1}) // another project: no hook
	e.s.DeliverDue(context.Background())
	var st string
	var n int
	e.s.db().QueryRow(`SELECT status, attempts FROM link_webhook_deliveries`).Scan(&st, &n)
	if st != "failed" || n != 1 {
		t.Fatalf("410: %s after %d", st, n)
	}
}
