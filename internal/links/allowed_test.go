package links

import (
	"strings"
	"testing"
)

// S2: one link may not show each phone a different site
func TestNoCloaking(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	for _, c := range []struct{ extra, field string }{
		{`,"android":{"fallback":"https://evil.example/x"}`, "android_fallback"},
		{`,"ios":{"fallback":"https://evil.example/x"}`, "ios_fallback"},
		{`,"ipad_fallback":"https://evil.example/x"`, "ipad_fallback"},
		{`,"desktop_fallback":"https://evil.example/x"`, "desktop_fallback"},
	} {
		w, out := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/a","app":{"app_id":"`+app+`"`+c.extra+`}}`)
		if w.Code != 400 || out["field"] != c.field || !strings.Contains(out["message"].(string), "evil.example") {
			t.Fatalf("%s: %d %v", c.extra, w.Code, out)
		}
	}
	// the same site, a store, or a listed place is fine
	for _, extra := range []string{`,"desktop_fallback":"https://www.shop.example/d"`, `,"android":{"fallback":"https://play.google.com/store/apps/details?id=x"}`} {
		if w, out := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/a","app":{"app_id":"`+app+`"`+extra+`}}`); w.Code != 201 {
			t.Fatalf("%s: %d %v", extra, w.Code, out)
		}
	}
	if w, _ := e.call("editor", "POST", "/api/projects/1/link-allowed", `{"pattern":"partner.example"}`); w.Code != 403 {
		t.Fatalf("an editor changed the list: %d", w.Code)
	}
	if w, out := e.call("admin", "POST", "/api/projects/1/link-allowed", `{"pattern":"https://Partner.example/path"}`); w.Code != 201 || out["pattern"] != "partner.example" {
		t.Fatalf("add: %d %v", w.Code, out)
	}
	if w, _ := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/a","app":{"app_id":"`+app+`","desktop_fallback":"https://partner.example/d"}}`); w.Code != 201 {
		t.Fatalf("listed place refused: %d", w.Code)
	}
	for _, bad := range []string{"com", "co.uk", "*.com", "not a host", ""} {
		if w, _ := e.call("admin", "POST", "/api/projects/1/link-allowed", `{"pattern":"`+bad+`"}`); w.Code != 400 {
			t.Fatalf("%q accepted: %d", bad, w.Code)
		}
	}
	w, out := e.call("viewer", "GET", "/api/projects/1/link-allowed", "")
	if w.Code != 200 || len(out["allowed"].([]any)) != 1 {
		t.Fatalf("list: %d %v", w.Code, out)
	}
	if w, _ := e.call("admin", "DELETE", "/api/projects/1/link-allowed/partner.example", ""); w.Code != 200 {
		t.Fatalf("remove: %d", w.Code)
	}
	if w, _ := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/a","app":{"app_id":"`+app+`","desktop_fallback":"https://partner.example/d"}}`); w.Code != 400 {
		t.Fatalf("removed place still allowed: %d", w.Code)
	}
}

// S5, S7: creation is limited, clicks never are (S10)
func TestLinkCreationLimit(t *testing.T) {
	e := appSetup(t)
	t.Setenv("PLATFORM_LINK_CREATE_PER_HOUR", "3")
	for i := 0; i < 3; i++ {
		if w, out := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/`+string(rune('a'+i))+`"}`); w.Code != 201 {
			t.Fatalf("link %d: %d %v", i, w.Code, out)
		}
	}
	w, out := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/z"}`)
	if w.Code != 429 || out["code"] != "rate_limited" {
		t.Fatalf("over the limit: %d %v", w.Code, out)
	}
	// with neither a domain of its own nor an app, a project gets 100 at most
	t.Setenv("PLATFORM_LINK_CREATE_PER_HOUR", "5000")
	e.s.db().Exec(`UPDATE link_domains SET verify_token = 'managed'`)
	e.s.db().Exec(`UPDATE links SET created_at = ? WHERE project_id = 1`, iso(now()))
	for i := 0; i < 100; i++ {
		e.s.db().Exec(`INSERT INTO links (id, project_id, domain, slug, destination, created_at, updated_at) VALUES (?, 1, '', ?, 'https://shop.example/', ?, ?)`, newID("lnk_"), randomSlug(10), iso(now()), iso(now()))
	}
	if w, out := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/z"}`); w.Code != 429 || !strings.Contains(out["message"].(string), "own domain") {
		t.Fatalf("new project: %d %v", w.Code, out)
	}
}

// S5: an app link nobody named has 12 random characters; S4, S6: its pages name where it goes and
// carry Report this link
func TestAppLinksAreUnguessableAndReportable(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	w, out := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/p/1","app":{"app_id":"`+app+`"}}`)
	if w.Code != 201 || len(out["slug"].(string)) != 12 {
		t.Fatalf("slug: %d %v", w.Code, out["slug"])
	}
	body := e.visit("go.shop.example", "/"+out["slug"].(string)).Body.String()
	if !strings.Contains(body, "Goes to shop.example") || !strings.Contains(body, "/_pl/report?link=https%3a%2f%2fgo.shop.example%2f"+out["slug"].(string)) {
		t.Fatalf("iphone page: %s", body)
	}
}
