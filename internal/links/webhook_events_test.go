package links

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// drain hands queued events to Emit, as RunWebhooks' writer does
func drain(s *Service) {
	for {
		select {
		case q := <-s.subs.queue():
			s.Emit(context.Background(), q.project, q.event, q.data)
		default:
			return
		}
	}
}

// DL-22: all six link events reach a webhook, signed, once each
func TestLinkWebhooksSixEvents(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	ctx := context.Background()
	app := e.app()
	_, out := e.do("POST", "/api/v1/links", `{"app_id":"`+app+`","deep_link":"https://shop.example/product/42"}`)
	id := out["id"].(string)

	var mu sync.Mutex
	got := map[string][]map[string]any{}
	var raw []*http.Request
	var bodies []string
	recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m map[string]any
		json.Unmarshal(b, &m)
		mu.Lock()
		got[fmt.Sprint(m["type"])] = append(got[fmt.Sprint(m["type"])], m)
		raw, bodies = append(raw, r), append(bodies, string(b))
		mu.Unlock()
		w.WriteHeader(204)
	}))
	defer recv.Close()
	e.s.HookClient = recv.Client()

	if w, m := e.do("POST", "/api/v1/webhooks", `{"url":"https://hooks.example/in"}`, "X-Role", "admin"); w.Code != 400 || m["field"] != "events" {
		t.Fatalf("no events: %d %v", w.Code, m)
	}
	w, hook := e.do("POST", "/api/v1/webhooks", `{"url":"https://hooks.example/in","events":["link.click","link.install","link.first_open","link.conversion","referral.qualified","link.health_failed","link.click"]}`, "X-Role", "admin")
	if w.Code != 201 || len(hook["events"].([]any)) != 6 {
		t.Fatalf("add: %d %v", w.Code, hook)
	}
	wid, secret := hook["id"].(string), hook["secret"].(string)
	e.s.db().Exec(`UPDATE link_webhooks SET url = ?`, recv.URL) // the test server speaks http

	// clicks and first opens, as capture stores them: only people, only a first, linked open
	link := func(m map[string]any) map[string]any { m["$link_id"] = id; m["$click_id"] = "c1"; return m }
	at := time.Now().UnixMilli()
	batch := []store.Event{
		{Event: "$link_click", Timestamp: at, DeviceID: "d1", OS: "iOS", CountryCode: "GB", Properties: link(map[string]any{"$visitor_class": "human", "$link_slug": "x", "$link_via": "app_or_store"})},
		{Event: "$link_click", Timestamp: at, DeviceID: "p", IsBot: true, Properties: link(map[string]any{"$visitor_class": "preview", "$link_to": "preview"})},
		{Event: "$link_click", Timestamp: at, DeviceID: "g", IsBot: true, Properties: link(map[string]any{"$visitor_class": "ai_agent"})},
		{Event: "$install", Timestamp: at, DeviceID: "d1", UserID: "", OS: "Android", Properties: link(map[string]any{})},
		{Event: "$install", Timestamp: at, DeviceID: "d2", Properties: link(map[string]any{"$link_replay": true})},
		{Event: "$install", Timestamp: at, DeviceID: "d3", Properties: map[string]any{}},
		{Event: "$pageview", Timestamp: at, DeviceID: "d1", Properties: map[string]any{}},
	}
	e.s.Observe(1, batch)
	e.s.Observe(2, batch) // another project, no webhook
	drain(e.s)

	// an install the store credited, once per tap
	e.s.KeyProject = func(r *http.Request, key string) (int64, error) { return 1, nil }
	install := func() int {
		r := httptest.NewRequest("POST", "/api/mobile/v1/links/resolve-install", strings.NewReader(`{"referrer":"cl_link=`+id+`.abcdefgh12","click_ts":`+strconv.FormatInt(time.Now().Unix(), 10)+`}`))
		r.Header.Set("X-Clearlook-Key", "pk_shop")
		r.Header.Set("X-Clearlook-Sdk", "android/flutter-0.2.0")
		w := httptest.NewRecorder()
		e.mux.ServeHTTP(w, r)
		return w.Code
	}
	if c := install(); c != 200 {
		t.Fatalf("resolve-install: %d", c)
	}
	install() // the same tap again: opened, not a second install
	drain(e.s)

	// conversions: x tapped 3 hours ago, signed up an hour ago and paid; y was signed in before
	t0 := time.Now().Add(-3 * time.Hour)
	ms := func(d time.Duration) int64 { return t0.Add(d).UnixMilli() }
	var rows []store.Event
	ev := func(name, device, user string, at int64, props map[string]any) {
		if props == nil {
			props = map[string]any{}
		}
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", len(rows)), Event: name, Timestamp: at, ReceivedAt: at,
			DeviceID: device, UserID: user, Properties: props, AccountIDs: map[string]string{}})
	}
	lk := func() map[string]any { return map[string]any{"$link_id": id, "$visitor_class": "human"} }
	ev("$link_click", "x", "", ms(0), lk())
	ev("$identify", "x", "u_x", ms(2*time.Hour), nil)
	ev("$pageview", "y", "u_y", ms(-time.Hour), nil)
	ev("$link_click", "y", "", ms(0), lk())
	ev("$screen", "y", "u_y", ms(2*time.Hour), nil)
	if _, err := e.ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	e.s.db().Exec(`INSERT INTO payments (project_id, provider, external_id, amount_minor, refunded_minor, currency, visitor_id, user_id, paid_at) VALUES (1, 'stripe', 'pi_1', 1999, 0, 'usd', 'x', 'u_x', ?)`,
		time.Now().Add(-30*time.Minute).UTC().Format(time.RFC3339Nano))
	api := &API{S: e.s, Events: e.ev}
	if n := api.SweepConversions(ctx, 1); n != 2 {
		t.Fatalf("conversions: %d, want 2 (x signed in, x paid)", n)
	}
	if n := api.SweepConversions(ctx, 1); n != 0 {
		t.Fatalf("conversions are sent once: %d again", n)
	}

	e.s.HealthFailed(ctx, 1, &Link{ID: id, Slug: "x"}, map[string]string{"store": "The App Store page answered 404."})
	e.s.Emit(ctx, 1, "referral.qualified", map[string]any{"referral_id": "ref_1"})
	e.s.DeliverDue(ctx)

	mu.Lock()
	defer mu.Unlock()
	want := map[string]int{"link.click": 1, "link.install": 1, "link.first_open": 1, "link.conversion": 2, "referral.qualified": 1, "link.health_failed": 1}
	for k, n := range want {
		if len(got[k]) != n {
			t.Errorf("%s: %d deliveries, want %d", k, len(got[k]), n)
		}
	}
	if len(got) != len(want) {
		t.Errorf("unexpected events: %v", got)
	}
	if d := got["link.click"][0]["data"].(map[string]any); d["link_id"] != id || d["os"] != "iOS" || d["country"] != "GB" || d["ip"] != nil {
		t.Errorf("click data: %v", d)
	}
	if d := got["link.first_open"][0]["data"].(map[string]any); d["device_id"] != "d1" {
		t.Errorf("first open data: %v", d)
	}
	if d := got["link.install"][0]["data"].(map[string]any); d["click_id"] != "abcdefgh12" || d["platform"] != "android" {
		t.Errorf("install data: %v", d)
	}
	kinds := ""
	for _, c := range got["link.conversion"] {
		d := c["data"].(map[string]any)
		kinds += fmt.Sprint(d["kind"], ":", d["device_id"], " ")
		if d["link_id"] != id {
			t.Errorf("conversion link: %v", d)
		}
	}
	if !strings.Contains(kinds, "signed_in:x") || !strings.Contains(kinds, "paid:x") {
		t.Errorf("conversions: %s", kinds)
	}
	// each is signed with the secret (Standard Webhooks)
	for i, r := range raw {
		key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(r.Header.Get("webhook-id") + "." + r.Header.Get("webhook-timestamp") + "." + bodies[i]))
		if r.Header.Get("webhook-signature") != "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)) {
			t.Fatalf("delivery %d is not signed right", i)
		}
	}
	_ = wid
}

// the form's buttons: test send, send a failed one again, change the events
func TestLinkWebhookTestRetryChange(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	var mu sync.Mutex
	var got []map[string]any
	recv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		got = append(got, m)
		mu.Unlock()
		w.WriteHeader(200)
	}))
	defer recv.Close()
	e.s.HookClient = recv.Client()
	_, hook := e.do("POST", "/api/v1/webhooks", `{"url":"https://hooks.example/in","events":["link.click","link.first_open"]}`, "X-Role", "admin")
	wid := hook["id"].(string)
	e.s.db().Exec(`UPDATE link_webhooks SET url = ?`, recv.URL)

	// a viewer can't send tests
	if w, _ := e.do("POST", "/api/v1/webhooks/"+wid+"/test", `{}`, "X-Role", "viewer"); w.Code != 403 {
		t.Fatalf("viewer test: %d", w.Code)
	}
	w, d := e.do("POST", "/api/v1/webhooks/"+wid+"/test", `{"event":"link.conversion"}`, "X-Role", "admin")
	if w.Code != 200 || d["status"] != "delivered" || d["last_code"] != 200.0 {
		t.Fatalf("test: %d %v", w.Code, d)
	}
	if len(got) != 1 || got[0]["test"] != true || got[0]["type"] != "link.conversion" || got[0]["data"].(map[string]any)["kind"] != "paid" {
		t.Fatalf("test body: %v", got)
	}
	if w, m := e.do("POST", "/api/v1/webhooks/"+wid+"/test", `{"event":"link.nope"}`, "X-Role", "admin"); w.Code != 400 || !strings.Contains(fmt.Sprint(m["message"]), "link.click") {
		t.Fatalf("bad test event: %d %v", w.Code, m)
	}

	// a failed delivery is sent again on request; a delivered one is not
	did := d["id"].(string)
	if w, _ := e.do("POST", "/api/v1/webhooks/"+wid+"/deliveries/"+did+"/retry", ``, "X-Role", "admin"); w.Code != 404 {
		t.Fatalf("retry a delivered one: %d", w.Code)
	}
	e.s.db().Exec(`UPDATE link_webhook_deliveries SET status = 'failed', attempts = 6, last_error = '503' WHERE id = ?`, did)
	if w, d := e.do("POST", "/api/v1/webhooks/"+wid+"/deliveries/"+did+"/retry", ``, "X-Role", "admin"); w.Code != 200 || d["status"] != "delivered" || d["attempts"] != 1.0 {
		t.Fatalf("retry: %d %v", w.Code, d)
	}

	// a test to a server that is down fails at once, in words that say what to fix
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	e.s.db().Exec(`UPDATE link_webhooks SET url = ?`, gone.URL)
	if w, d := e.do("POST", "/api/v1/webhooks/"+wid+"/test", `{}`, "X-Role", "admin"); w.Code != 200 || d["status"] != "failed" || !strings.Contains(fmt.Sprint(d["last_error"]), "Nothing is listening") {
		t.Fatalf("test to a closed port: %d %v", w.Code, d)
	}
	e.s.db().Exec(`UPDATE link_webhooks SET url = ?`, recv.URL)

	// change the events: first opens stop
	if w, m := e.do("PATCH", "/api/v1/webhooks/"+wid, `{"events":["link.click"]}`, "X-Role", "admin"); w.Code != 200 || len(m["events"].([]any)) != 1 {
		t.Fatalf("change: %d %v", w.Code, m)
	}
	if e.s.wants(1, "link.first_open") || !e.s.wants(1, "link.click") {
		t.Fatal("the cache follows the change")
	}
	if w, m := e.do("PATCH", "/api/v1/webhooks/"+wid, `{"events":[]}`, "X-Role", "admin"); w.Code != 400 || m["field"] != "events" {
		t.Fatalf("no events: %d %v", w.Code, m)
	}
	if w, _ := e.do("PATCH", "/api/v1/webhooks/wh_nope", `{"events":["link.click"]}`, "X-Role", "admin"); w.Code != 404 {
		t.Fatalf("unknown webhook: %d", w.Code)
	}
	// removed: nothing is wanted any more
	e.do("DELETE", "/api/v1/webhooks/"+wid, ``, "X-Role", "admin")
	if e.s.wants(1, "link.click") {
		t.Fatal("a removed webhook wants nothing")
	}
}
