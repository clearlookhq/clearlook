package links

import (
	"context"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/ua"
)

func TestVisitorClass(t *testing.T) {
	for in, want := range map[string]string{
		iphone: "human",
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot": "ai_agent",
		"Mozilla/5.0 (compatible; Claude-User/1.0; +Claude-User@anthropic.com)":                                     "ai_agent",
		"Mozilla/5.0 (compatible; Perplexity-User/1.0)":                                                             "ai_agent",
		"WhatsApp/2.23.20.0":                         "preview",
		"facebookexternalhit/1.1":                    "preview",
		"Googlebot/2.1 (+http://www.google.com/bot)": "bot",
		"curl/8.4.0":                                 "bot",
	} {
		if got := visitorClass(in, ua.Parse(in), false); got != want {
			t.Errorf("%q: %s, want %s", in, got, want)
		}
	}
}

// an AI assistant fetching an app link gets the card, is kept out of clicks and is named as one
func TestAIAgentTapIsNotAClick(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	e.makeAppLink(app, ``)
	r := httptest.NewRequest("GET", "https://go.shop.example/shoes", nil)
	r.Header.Set("User-Agent", "Mozilla/5.0 (compatible; ChatGPT-User/1.0; +https://openai.com/bot)")
	w := httptest.NewRecorder()
	e.pub.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "og:title") {
		t.Fatalf("an assistant gets the card: %d %s", w.Code, w.Body.String()[:min(200, w.Body.Len())])
	}
	select {
	case c := <-e.s.clicks:
		if !c.ev.IsBot || c.ev.Properties["$visitor_class"] != "ai_agent" {
			t.Fatalf("recorded as %v %v", c.ev.IsBot, c.ev.Properties["$visitor_class"])
		}
	case <-time.After(time.Second):
		t.Fatal("nothing recorded")
	}
}

// DL-16: people reached, first sign-ins and payments after the link, each joined on real ids
func TestOutcomes(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	app := e.app()
	_, out := e.do("POST", "/api/v1/links", `{"app_id":"`+app+`","deep_link":"https://shop.example/product/42"}`)
	id := out["id"].(string)
	t0 := time.Now().Add(-48 * time.Hour)
	ms := func(d time.Duration) int64 { return t0.Add(d).UnixMilli() }
	var rows []store.Event
	ev := func(name, device, user string, at int64, bot bool, props map[string]any) {
		if props == nil {
			props = map[string]any{}
		}
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", len(rows)), Event: name, Timestamp: at, ReceivedAt: at,
			DeviceID: device, UserID: user, IsBot: bot, Properties: props, AccountIDs: map[string]string{}})
	}
	link := func(m map[string]any) map[string]any { m["$link_id"] = id; return m }
	// a: taps on the web, signs up an hour later, pays the next day
	ev("$link_click", "a", "", ms(0), false, link(map[string]any{"$visitor_class": "human"}))
	ev("$identify", "a", "u_a", ms(time.Hour), false, nil)
	// b: an app install from the link, then a sign-in; it was already signed in before (not new)
	ev("$pageview", "b", "u_b", ms(-time.Hour), false, nil)
	ev("$install", "b", "", ms(0), false, link(map[string]any{}))
	ev("$screen", "b", "u_b", ms(2*time.Hour), false, nil)
	// c: the same install again (replay): not a new person; and a preview and an assistant
	ev("$install", "c", "", ms(0), false, link(map[string]any{"$link_replay": true}))
	ev("$link_click", "p", "", ms(0), true, link(map[string]any{"$visitor_class": "preview"}))
	ev("$link_click", "g", "", ms(0), true, link(map[string]any{"$visitor_class": "ai_agent"}))
	// d: taps, signs up 40 days later (outside the window)
	ev("$link_click", "d", "", ms(0), false, link(map[string]any{"$visitor_class": "human"}))
	ev("$identify", "d", "u_d", ms(40*24*time.Hour), false, nil)
	if _, err := e.ev.Append(context.Background(), "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	pay := func(ext, visitor, user, cur string, amount, refunded int64, at time.Time) {
		if _, err := e.s.db().Exec(`INSERT INTO payments (project_id, provider, external_id, amount_minor, refunded_minor, currency, visitor_id, user_id, paid_at) VALUES (1, 'stripe', ?, ?, ?, ?, ?, ?, ?)`,
			ext, amount, refunded, cur, visitor, user, at.UTC().Format(time.RFC3339Nano)); err != nil {
			t.Fatal(err)
		}
	}
	pay("p1", "", "u_a", "usd", 5000, 1000, t0.Add(24*time.Hour)) // a, by user id: counts, less the refund
	pay("p2", "b", "", "NGN", 150000, 0, t0.Add(3*time.Hour))     // b, by device: counts
	pay("p3", "b", "u_b", "NGN", 9900, 0, t0.Add(-2*time.Hour))   // b, before the link: no
	pay("p4", "zz", "u_zz", "USD", 777, 0, t0.Add(time.Hour))     // someone else: no
	w, got := e.do("GET", "/api/projects/1/links/"+id+"/outcomes", "")
	if w.Code != 200 {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got["reached"] != 3.0 || got["signed_in"] != 1.0 || got["paying"] != 2.0 {
		t.Fatalf("reached 3 (a, b, d), signed in 1 (a), paying 2 (a, b): %v", got)
	}
	rev := fmt.Sprint(got["revenue"])
	if !strings.Contains(rev, "currency:NGN payments:1") || !strings.Contains(rev, "amount_minor:150000") || !strings.Contains(rev, "amount_minor:4000 currency:USD payments:1") {
		t.Fatalf("revenue: %s", rev)
	}
	v := got["visitors"].(map[string]any)
	if v["human"] != 2.0 || v["preview"] != 1.0 || v["ai_agent"] != 1.0 {
		t.Fatalf("visitors: %v", v)
	}
	// the public stats carry the same outcomes
	if _, st := e.do("GET", "/api/v1/links/"+id+"/stats", ""); st["outcomes"].(map[string]any)["signed_in"] != 1.0 {
		t.Fatalf("stats outcomes: %v", st["outcomes"])
	}
}

// explain: the ?d=1 page as data, with what stops a link working
func TestExplain(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	app := e.app()
	_, out := e.do("POST", "/api/v1/links", `{"app_id":"`+app+`","deep_link":"https://shop.example/product/42","android":{"min_version":"7"}}`)
	id := out["id"].(string)
	w, ex := e.do("GET", "/api/v1/links/"+id+"/explain", "")
	if w.Code != 200 || !strings.Contains(fmt.Sprint(ex["routes"]), "Apps older than version 7") || len(ex["warnings"].([]any)) != 0 {
		t.Fatalf("explain: %d %v", w.Code, ex)
	}
	e.do("PATCH", "/api/projects/1/links/"+id, `{"status":"paused"}`)
	if _, ex = e.do("GET", "/api/v1/links/"+id+"/explain", ""); !strings.Contains(fmt.Sprint(ex["warnings"]), "paused") {
		t.Fatalf("paused: %v", ex["warnings"])
	}
}
