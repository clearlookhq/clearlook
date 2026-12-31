package links

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func tap(h http.Handler, url, agent string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", url, nil)
	r.Header.Set("User-Agent", agent)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// DL-17 chaos (P4, P5): the database stops. Links already in memory keep working, the files phones
// fetch are still served, and a link we can't read gets a page that retries and offers the stores,
// never a 404.
func TestDatabaseDown(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	e.makeAppLink(app, ``)
	e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/sale","slug":"sale","domain":"plain.shop.example"}`)
	// one link was opened before (in memory), one link is new since the start
	if w := tap(e.pub, "https://go.shop.example/shoes", android); w.Code != 302 {
		t.Fatalf("before: %d", w.Code)
	}
	e.s.cache = map[string]*cached{}
	e.s.warm(context.Background()) // what a restart reads in
	e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/late","slug":"late","domain":"go.shop.example","app":{"app_id":"`+app+`"}}`)

	e.s.db().Close() // the database is gone

	if w := tap(e.pub, "https://go.shop.example/shoes", android); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "intent://") {
		t.Errorf("a warm app link on Android: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := tap(e.pub, "https://go.shop.example/shoes", iphone); w.Code != 200 || !strings.Contains(w.Body.String(), "App Store") {
		t.Errorf("a warm app link on iPhone: %d", w.Code)
	}
	if w := tap(e.pub, "https://plain.shop.example/sale", desktop); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "https://shop.example/sale") {
		t.Errorf("a warm plain link: %d %s", w.Code, w.Header().Get("Location"))
	}
	for _, f := range []string{"/.well-known/assetlinks.json", "/.well-known/apple-app-site-association"} {
		if w := tap(e.pub, "https://go.shop.example"+f, android); w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "json") {
			t.Errorf("%s: %d", f, w.Code)
		}
	}
	w := tap(e.pub, "https://go.shop.example/late", android)
	if w.Code != 503 || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "Google Play") || !strings.Contains(w.Body.String(), "location.reload") {
		t.Errorf("a link not in memory: %d %s", w.Code, w.Header())
	}
	// and the failure wasn't remembered as "no such link"
	if c, ok := e.s.cache["go.shop.example/late"]; ok {
		t.Errorf("a database error was cached: %+v", c)
	}
	// a Firebase long link carries its own destination: still answered
	if w := tap(e.pub, "https://go.shop.example/?link=https%3A%2F%2Fshop.example%2Fp%2F1&apn=com.shop.app", android); w.Code >= 500 {
		t.Errorf("long link: %d", w.Code)
	}
}

// DL-17 portability (P2): links made on one server, exported, imported into a fresh one; after the
// domain points there, the same short addresses open the same app the same way.
func TestPortability(t *testing.T) {
	a := v1Setup(t, "go.shop.example")
	app := a.app()
	if w, out := a.do("POST", "/api/v1/links", `{"app_id":"`+app+`","deep_link":"https://shop.example/product/42","slug":"shoes","android":{"min_version":"42"}}`); w.Code != 201 {
		t.Fatalf("make: %d %v", w.Code, out)
	}
	w, _ := a.do("GET", "/api/v1/links/export", "")
	file := w.Body.String()
	before := tap(a.s.Redirect(http.NotFoundHandler()), "https://go.shop.example/shoes", android).Header().Get("Location")

	b := v1Setup(t, "go.shop.example") // the new server, its DNS step done
	if w, res := b.do("POST", "/api/v1/links/import", file); w.Code != 200 || res["links"].(map[string]any)["created"] != 1.0 {
		t.Fatalf("import: %d %v", w.Code, res)
	}
	after := tap(b.s.Redirect(http.NotFoundHandler()), "https://go.shop.example/shoes", android).Header().Get("Location")
	strip := func(s string) string { // the click id and the app id differ by server; the rest must not
		i := strings.Index(s, "cl_link")
		if i < 0 {
			return s
		}
		return s[:i]
	}
	if before == "" || strip(before) != strip(after) {
		t.Fatalf("the link changed on its way:\n%s\n%s", before, after)
	}
	for _, f := range []string{"/.well-known/assetlinks.json", "/.well-known/apple-app-site-association"} {
		x := tap(a.s.Redirect(http.NotFoundHandler()), "https://go.shop.example"+f, android).Body.String()
		y := tap(b.s.Redirect(http.NotFoundHandler()), "https://go.shop.example"+f, android).Body.String()
		if x == "" || x != y {
			t.Errorf("%s differs:\n%s\n%s", f, x, y)
		}
	}
}
