package links

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// DL-45: the app domain publishes its screens for AI assistants, valid against the schema, in the
// owner's words, and each action's link really opens
func TestActionList(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	e.makeAppLink(app, "") // goes to https://shop.example/product/42: the app's website
	if _, err := e.s.db().Exec(`INSERT INTO link_routes (app_id, project_id, source, routes_json, updated_at) VALUES (?, 1, 'go_router', ?, '2026-12-20T00:00:00Z')`, app,
		`[{"path":"/product/:id","file":"lib/router.dart:12"},{"path":"/help","prefix":true},{"path":"/"},{"path":"/orders/[orderId]","file":"app/orders/[orderId].tsx"},{"path":"/cart"}]`); err != nil {
		t.Fatal(err)
	}
	get := func(path string) (int, string) {
		w := e.visit("go.shop.example", path, "User-Agent", "Mozilla/5.0 (compatible; ChatGPT-User/1.0)")
		return w.Code, w.Body.String()
	}
	code, body := get("/.well-known/clearlook-links.json")
	if code != 200 {
		t.Fatalf("json: %d %s", code, body)
	}
	if probs := ValidateActions([]byte(body)); len(probs) != 0 {
		t.Fatalf("the published list must validate: %v\n%s", probs, body)
	}
	var doc ActionsDoc
	json.Unmarshal([]byte(body), &doc)
	ids := map[string]LinkAction{}
	for _, a := range doc.Actions {
		ids[a.ID] = a
	}
	if len(doc.Actions) != 5 || doc.App.Website != "https://shop.example" || doc.Domain != "go.shop.example" {
		t.Fatalf("actions (help opens with anything under it): %+v", doc)
	}
	p := ids["product_id"]
	if p.Title != "Open product (id)" || p.Path != "/product/{id}" || len(p.Params) != 1 || !p.Params[0].Required ||
		p.Link != "https://go.shop.example/?link=https%3A%2F%2Fshop.example%2Fproduct%2F{id}" || p.File != "" {
		t.Fatalf("product: %+v", p)
	}
	if ids["orders_orderid"].Path != "/orders/{orderId}" || ids["home"].Title != "Open the app's home screen" {
		t.Fatalf("expo-style params and home: %+v", ids)
	}
	if !strings.Contains(doc.How, "fill") || strings.ContainsAny(body, "—–") {
		t.Fatalf("how: %s", doc.How)
	}
	// the same list in words
	code, text := get("/llms.txt")
	if code != 200 || !strings.HasPrefix(text, "# Shop\n") || !strings.Contains(text, "- Open product (id): https://go.shop.example/?link=") {
		t.Fatalf("llms.txt: %d %s", code, text)
	}
	// an assistant's link from the list opens like any link (S1: the site is the app's own)
	ex := strings.TrimPrefix(p.Example, "https://go.shop.example")
	if w := e.visit("go.shop.example", ex); w.Code != 200 || !strings.Contains(w.Body.String(), "Shop") {
		t.Fatalf("the example link: %d", w.Code)
	}
	e.drain()

	// the owner names and hides screens; the published list follows at once
	w, m := e.call("editor", "PUT", "/api/projects/1/link-apps/"+app+"/actions", `{"actions":[{"path":"/product/:id","title":"See a product","description":"Pass the product number."},{"path":"/orders/[orderId]","hidden":true}]}`)
	if w.Code != 200 || m["published"] != 4.0 || len(m["problems"].([]any)) != 0 {
		t.Fatalf("put: %d %v", w.Code, m)
	}
	_, body = get("/.well-known/clearlook-links.json")
	if !strings.Contains(body, `"title": "See a product"`) || strings.Contains(body, "orders") || strings.Contains(body, "lib/router.dart") {
		t.Fatalf("published after the change: %s", body)
	}
	// the owner still sees the hidden one, with where it was found
	_, m = e.call("viewer", "GET", "/api/projects/1/link-apps/"+app+"/actions", ``)
	all := m["doc"].(map[string]any)["actions"].([]any)
	if len(all) != 5 || m["json_url"] != "https://go.shop.example/.well-known/clearlook-links.json" {
		t.Fatalf("owner view: %v", m)
	}
	// a path that isn't in the route map is named
	if w, m := e.call("editor", "PUT", "/api/projects/1/link-apps/"+app+"/actions", `{"actions":[{"path":"/nope","title":"x"}]}`); w.Code != 400 || m["field"] != "actions[0].path" {
		t.Fatalf("unknown path: %d %v", w.Code, m)
	}
	if w, _ := e.call("viewer", "PUT", "/api/projects/1/link-apps/"+app+"/actions", `{"actions":[]}`); w.Code != 403 {
		t.Fatalf("a viewer can't: %d", w.Code)
	}
	// the schema itself is public
	if w, _ := e.call("", "GET", "/schemas/clearlook-links/v1.json", ``); w.Code != 200 || !strings.Contains(w.Body.String(), ActionsSchemaURL) {
		t.Fatalf("schema: %d", w.Code)
	}
	// a domain with no app has no list
	if w := e.visit("plain.shop.example", "/.well-known/clearlook-links.json"); w.Code != 404 {
		t.Fatalf("no app: %d", w.Code)
	}
}

func TestValidateActions(t *testing.T) {
	good := `{"version":1,"app":{"name":"Shop"},"domain":"go.shop.example","how":"Give the link.","actions":[{"id":"product","title":"Open a product","path":"/product/{id}","params":[{"name":"id","required":true}],"link":"https://go.shop.example/?link=x{id}"}]}`
	if p := ValidateActions([]byte(good)); len(p) != 0 {
		t.Fatalf("good: %v", p)
	}
	for name, c := range map[string]struct{ doc, want string }{
		"not json":     {`{`, "isn't JSON"},
		"no how":       {`{"version":1,"app":{"name":"S"},"domain":"d","actions":[]}`, "how is missing"},
		"version":      {strings.Replace(good, `"version":1`, `"version":2`, 1), "version must be 1"},
		"bad id":       {strings.Replace(good, `"id":"product"`, `"id":"Product Page"`, 1), "actions[0].id"},
		"param count":  {strings.Replace(good, `"/product/{id}"`, `"/product/{id}/{size}"`, 1), "2 {params} in its path and 1"},
		"no hole":      {strings.Replace(good, `x{id}`, `x`, 1), "has no {id}"},
		"other domain": {strings.Replace(good, `https://go.shop.example/?link`, `https://evil.example/?link`, 1), "https address on go.shop.example"},
		"owner fields": {strings.Replace(good, `"title":"Open a product"`, `"title":"Open a product","hidden":true`, 1), "owner-only"},
	} {
		got := fmt.Sprint(ValidateActions([]byte(c.doc)))
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: %s, want %q", name, got, c.want)
		}
	}
}

// DL-45: people sent by an AI assistant are people (clicks), named by assistant; its fetches are not
func TestAIReferredTaps(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	e.makeAppLink(app, "")
	safari := "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
	for _, c := range []struct{ path, ref, want string }{
		{"/shoes", "https://chatgpt.com/", "ChatGPT"},
		{"/shoes", "https://gemini.google.com/app/abc", "Gemini"},
		{"/shoes", "https://claude.ai/chat/x", "Claude"},
		{"/shoes?utm_source=perplexity.ai", "", "Perplexity"},
		{"/shoes?utm_source=chatgpt.com", "", "ChatGPT"},
		{"/shoes", "https://www.google.com/", ""},
	} {
		hdr := []string{"User-Agent", safari}
		if c.ref != "" {
			hdr = append(hdr, "Referer", c.ref)
		}
		e.visit("go.shop.example", c.path, hdr...)
		evs := e.drain()
		if len(evs) == 0 {
			t.Fatalf("%s %s: no tap", c.path, c.ref)
		}
		ev := evs[0]
		got, _ := ev.Properties["$ai_referrer"].(string)
		if got != c.want || ev.IsBot || ev.Properties["$visitor_class"] != "human" {
			t.Errorf("%s %s: %q (bot %v), want %q", c.path, c.ref, got, ev.IsBot, c.want)
		}
	}
	// the assistant fetching the page itself is not a person, and not AI-referred
	e.visit("go.shop.example", "/shoes", "User-Agent", "Mozilla/5.0 (compatible; ChatGPT-User/1.0)", "Referer", "https://chatgpt.com/")
	if evs := e.drain(); len(evs) == 0 || evs[0].Properties["$ai_referrer"] != nil || evs[0].Properties["$visitor_class"] != "ai_agent" {
		t.Fatalf("assistant fetch: %v", evs)
	}
}
