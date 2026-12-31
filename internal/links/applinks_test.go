package links

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

const (
	android = "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Mobile Safari/537.36"
	iphone  = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/17.0 Mobile/15E148 Safari/604.1"
	desktop = "Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Safari/537.36"
	insta   = "Mozilla/5.0 (Linux; Android 14; Pixel 8; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/130.0 Mobile Safari/537.36 Instagram 300.0.0.0"
	fp      = "14:6d:e9:83:c5:73:06:50:d8:ee:b9:95:2f:34:fc:64:16:a0:83:42:e6:1d:be:a8:8a:04:96:b2:3f:cf:44:e5"
	fpUpper = "14:6D:E9:83:C5:73:06:50:D8:EE:B9:95:2F:34:FC:64:16:A0:83:42:E6:1D:BE:A8:8A:04:96:B2:3F:CF:44:E5"
)

func appSetup(t *testing.T) *bioEnv {
	e := bioSetup(t)
	db := e.s.db()
	for _, q := range []string{
		`INSERT INTO link_domains (hostname, project_id, state, verify_method, verify_token, created_at) VALUES ('go.shop.example', 1, 'live', 'cname', 't', '2026-12-01'), ('go.other.example', 2, 'live', 'cname', 't', '2026-12-01'), ('plain.shop.example', 1, 'live', 'cname', 't', '2026-12-01')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	e.s.reloadDomains(context.Background())
	e.s.reloadApps(context.Background())
	return e
}

const shopApp = `{"name":"Shop","domain":"go.shop.example","android_package":"com.shop.app","android_sha256":["` + fp + `"],"ios_bundle_id":"com.shop.app","ios_team_id":"a1b2c3d4e5","ios_app_store_id":"id1234567890"}`

func (e *bioEnv) makeApp() string {
	w, out := e.call("admin", "POST", "/api/projects/1/link-apps", shopApp)
	if w.Code != 201 {
		e.t.Fatalf("app: %d %s", w.Code, w.Body)
	}
	return out["id"].(string)
}

func (e *bioEnv) makeAppLink(app, extra string) map[string]any {
	w, out := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/product/42","slug":"shoes","utm":{"source":"instagram","campaign":"drop"},"app":{"app_id":"`+app+`"`+extra+`}}`)
	if w.Code != 201 {
		e.t.Fatalf("link: %d %s", w.Code, w.Body)
	}
	return out
}

func TestLinkAppFieldsAreChecked(t *testing.T) {
	e := appSetup(t)
	for _, c := range []struct{ body, field string }{
		{`{"name":"Shop","domain":"go.shop.example","android_package":"shop","android_sha256":["` + fp + `"]}`, "android_package"},
		{`{"name":"Shop","domain":"go.shop.example","android_package":"com.shop.app","android_sha256":["12:34"]}`, "android_sha256"},
		{`{"name":"Shop","domain":"go.shop.example","android_package":"com.shop.app"}`, "android_sha256"},
		{`{"name":"Shop","domain":"go.shop.example","ios_bundle_id":"com.shop.app","ios_team_id":"ABC"}`, "ios_team_id"},
		{`{"name":"Shop","domain":"go.shop.example","ios_bundle_id":"com.shop.app"}`, "ios_team_id"},
		{`{"name":"Shop","domain":"go.shop.example","ios_bundle_id":"com.shop.app","ios_team_id":"A1B2C3D4E5","ios_app_store_id":"shop"}`, "ios_app_store_id"},
		{`{"name":"Shop","domain":"go.shop.example"}`, "android_package"},
		{`{"name":"Shop","domain":"go.other.example","ios_bundle_id":"com.shop.app","ios_team_id":"A1B2C3D4E5"}`, "domain"},
		{`{"name":"Shop","subdomain":"shop","ios_bundle_id":"com.shop.app","ios_team_id":"A1B2C3D4E5"}`, "domain"}, // no free domain here
	} {
		w, out := e.call("admin", "POST", "/api/projects/1/link-apps", c.body)
		if w.Code != 400 || out["field"] != c.field {
			t.Errorf("%s: %d %v, want field %s", c.body, w.Code, out, c.field)
		}
	}
	if w, _ := e.call("editor", "POST", "/api/projects/1/link-apps", shopApp); w.Code != 403 {
		t.Fatalf("an editor added an app: %d", w.Code)
	}
	w, out := e.call("admin", "POST", "/api/projects/1/link-apps", shopApp)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	if got := out["android_sha256"].([]any)[0]; got != fpUpper || out["ios_team_id"] != "A1B2C3D4E5" || out["ios_app_store_id"] != "1234567890" {
		t.Fatalf("not normalised: %v", out)
	}
	// another project can't see or change it
	if w, _ := e.call("admin", "PATCH", "/api/projects/2/link-apps/"+out["id"].(string), `{"name":"Mine"}`); w.Code != 404 {
		t.Fatalf("other project edited the app: %d", w.Code)
	}
}

func TestFreeAppDomain(t *testing.T) {
	e := appSetup(t)
	e.s.AppDomain = "clrlk.app"
	w, out := e.call("admin", "POST", "/api/projects/1/link-apps", `{"name":"Shop","subdomain":"shop","ios_bundle_id":"com.shop.app","ios_team_id":"A1B2C3D4E5"}`)
	if w.Code != 201 || out["domain"] != "shop.clrlk.app" {
		t.Fatalf("free domain: %d %v", w.Code, out)
	}
	if w := e.visit("shop.clrlk.app", "/.well-known/apple-app-site-association"); w.Code != 200 {
		t.Fatalf("free domain doesn't serve the file: %d", w.Code)
	}
	if w, out := e.call("admin", "POST", "/api/projects/2/link-apps", `{"name":"Other","subdomain":"shop","ios_bundle_id":"com.o.app","ios_team_id":"A1B2C3D4E5"}`); w.Code != 400 || out["field"] != "subdomain" {
		t.Fatalf("a taken name was given away: %d %v", w.Code, out)
	}
	if w, out := e.call("admin", "POST", "/api/projects/2/link-apps", `{"name":"Other","subdomain":"www","ios_bundle_id":"com.o.app","ios_team_id":"A1B2C3D4E5"}`); w.Code != 400 || out["field"] != "subdomain" {
		t.Fatalf("a reserved name was given: %d %v", w.Code, out)
	}
}

func TestWellKnownFiles(t *testing.T) {
	e := appSetup(t)
	e.makeApp()
	w := e.visit("go.shop.example", "/.well-known/assetlinks.json")
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("assetlinks: %d %s", w.Code, w.Header().Get("Content-Type"))
	}
	var al []map[string]any
	json.Unmarshal(w.Body.Bytes(), &al)
	tg := al[0]["target"].(map[string]any)
	if tg["package_name"] != "com.shop.app" || tg["sha256_cert_fingerprints"].([]any)[0] != fpUpper {
		t.Fatalf("assetlinks body: %s", w.Body)
	}
	for _, p := range []string{"/.well-known/apple-app-site-association", "/apple-app-site-association"} {
		w = e.visit("go.shop.example", p)
		if w.Code != 200 || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Location") != "" {
			t.Fatalf("%s: %d", p, w.Code)
		}
		body := w.Body.String()
		for _, want := range []string{`"appIDs":["A1B2C3D4E5.com.shop.app"]`, `"/_pl/*"`, `"cl_to":"*"`} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s lacks %s: %s", p, want, body)
			}
		}
	}
	// a domain with no app says so; the instance host never serves an app's files
	if w := e.visit("plain.shop.example", "/.well-known/assetlinks.json"); w.Code != 404 {
		t.Fatalf("plain domain: %d", w.Code)
	}
	if w := e.visit("app.example", "/.well-known/assetlinks.json"); w.Code != 299 {
		t.Fatalf("instance host answered for an app: %d", w.Code)
	}
}

func TestLinkMustLiveOnTheAppsDomain(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	// no domain given: the app's own is used
	out := e.makeAppLink(app, "")
	if out["domain"] != "go.shop.example" || out["short_url"] != "https://go.shop.example/shoes" {
		t.Fatalf("domain: %v", out)
	}
	if w, o := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/","domain":"plain.shop.example","app":{"app_id":"`+app+`"}}`); w.Code != 400 || o["field"] != "domain" {
		t.Fatalf("link on another domain: %d %v", w.Code, o)
	}
	e.s.db().Exec(`INSERT INTO tls_status (hostname, state, updated_at) VALUES ('go.shop.example', 'issuing', '2026-12-15')`)
	if w, o := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/","app":{"app_id":"`+app+`"}}`); w.Code != 400 || !strings.Contains(o["message"].(string), "certificate") {
		t.Fatalf("link before HTTPS: %d %v", w.Code, o)
	}
	e.s.db().Exec(`UPDATE tls_status SET state = 'ready'`)
	if w, o := e.call("editor", "POST", "/api/projects/2/links", `{"destination":"https://shop.example/","app":{"app_id":"`+app+`"}}`); w.Code != 400 || o["field"] != "app" {
		t.Fatalf("another project used the app: %d %v", w.Code, o)
	}
	if w, o := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/","app":{"app_id":"`+app+`","desktop_fallback":"javascript:alert(1)"}}`); w.Code != 400 || o["field"] != "desktop_fallback" {
		t.Fatalf("bad fallback: %d %v", w.Code, o)
	}
}

func TestOpenAppByPlatform(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	link := e.makeAppLink(app, `,"social":{"title":"New shoes","description":"Made in Lagos","image":"https://shop.example/s.jpg"}`)
	e.drain()

	// Android: the app opens, or Play with the link in the install referrer
	w := e.visit("go.shop.example", "/shoes", "User-Agent", android)
	loc := w.Header().Get("Location")
	if w.Code != 302 || !strings.HasPrefix(loc, "intent://go.shop.example/shoes#Intent;scheme=https;package=com.shop.app;S.browser_fallback_url=") {
		t.Fatalf("android: %d %s", w.Code, loc)
	}
	fb, _ := url.QueryUnescape(loc[strings.Index(loc, "S.browser_fallback_url=")+len("S.browser_fallback_url=") : strings.LastIndex(loc, ";end")])
	pu, _ := url.Parse(fb)
	ref, _ := url.ParseQuery(pu.Query().Get("referrer"))
	evs := e.drain()
	if len(evs) != 1 || evs[0].Event != "$link_click" || evs[0].Properties["$link_to"] != "app_or_store" || evs[0].Properties["$link_platform"] != "android" {
		t.Fatalf("android event: %+v", evs)
	}
	if pu.Host != "play.google.com" || pu.Query().Get("id") != "com.shop.app" || ref.Get("cl_link") != link["id"].(string)+"."+evs[0].Properties["$click_id"].(string) || ref.Get("utm_source") != "instagram" {
		t.Fatalf("play fallback: %s", fb)
	}

	// Android inside Instagram: a page that shows the way to Chrome, since Instagram blocks intent:// (DL-25)
	w = e.visit("go.shop.example", "/shoes", "User-Agent", insta)
	if w.Code != 200 || strings.Contains(w.Body.String(), `intent://`) || !strings.Contains(w.Body.String(), "Open in Chrome") || !strings.Contains(w.Body.String(), "Continue on the web") {
		t.Fatalf("in-app: %d %s", w.Code, w.Body)
	}
	e.drain()

	// iPhone: Apple's banner, the App Store, the web
	w = e.visit("go.shop.example", "/shoes", "User-Agent", iphone)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `content="app-id=1234567890, app-argument=https://go.shop.example/shoes"`) || !strings.Contains(body, `href="?cl_to=store"`) || !strings.Contains(body, "New shoes") {
		t.Fatalf("ios page: %d %s", w.Code, body)
	}
	w = e.visit("go.shop.example", "/shoes?cl_to=store", "User-Agent", iphone)
	if w.Code != 302 || w.Header().Get("Location") != "https://apps.apple.com/app/id1234567890" {
		t.Fatalf("ios store: %d %s", w.Code, w.Header().Get("Location"))
	}
	evs = e.drain()
	if len(evs) != 2 || evs[0].Properties["$link_to"] != "landing" || evs[1].Event != "$link_store" || evs[1].Properties["$link_to"] != "app_store" {
		t.Fatalf("ios events: %+v", evs)
	}

	// desktop with no desktop page: a QR code to scan
	w = e.visit("go.shop.example", "/shoes", "User-Agent", desktop)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "<svg") || !strings.Contains(w.Body.String(), "utm_source=instagram") {
		t.Fatalf("desktop: %d %s", w.Code, w.Body)
	}
	// a preview bot gets the link's own card
	w = e.visit("go.shop.example", "/shoes", "User-Agent", "facebookexternalhit/1.1")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `<meta property="og:image" content="https://shop.example/s.jpg">`) {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	evs = e.drain()
	if !evs[len(evs)-1].IsBot {
		t.Fatalf("a preview counted as a click")
	}

	// "On computers: go straight to the website": no QR page, the link's own web address
	if w, _ := e.call("editor", "PATCH", "/api/projects/1/links/"+link["id"].(string), `{"app":{"app_id":"`+app+`","desktop_web":true}}`); w.Code != 200 {
		t.Fatalf("edit: %d", w.Code)
	}
	if w := e.visit("go.shop.example", "/shoes", "User-Agent", desktop); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "https://shop.example/product/42") {
		t.Fatalf("desktop web: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := e.visit("go.shop.example", "/shoes", "User-Agent", iphone); w.Code != 200 {
		t.Fatalf("desktop_web changed the iPhone page: %d", w.Code)
	}
	// a link that doesn't exist on a customer's domain: the button goes to their site, reporting is quiet
	if b := e.visit("go.shop.example", "/nothing-here", "User-Agent", desktop).Body.String(); !strings.Contains(b, `href="https://shop.example"`) || !strings.Contains(b, "Go to shop.example") || !strings.Contains(b, "Report a problem") {
		t.Fatalf("not found: %s", b)
	}
	// a desktop page set: straight there
	if w, _ := e.call("editor", "PATCH", "/api/projects/1/links/"+link["id"].(string), `{"app":{"app_id":"`+app+`","desktop_fallback":"https://shop.example/desktop"}}`); w.Code != 200 {
		t.Fatalf("edit: %d", w.Code)
	}
	if w := e.visit("go.shop.example", "/shoes", "User-Agent", desktop); w.Code != 302 || w.Header().Get("Location") != "https://shop.example/desktop" {
		t.Fatalf("desktop fallback: %d %s", w.Code, w.Header().Get("Location"))
	}

	// renamed: the old name keeps opening it, for good, and no other link can take it
	if w, _ := e.call("editor", "PATCH", "/api/projects/1/links/"+link["id"].(string), `{"slug":"boots"}`); w.Code != 200 {
		t.Fatalf("rename: %d", w.Code)
	}
	for _, p := range []string{"/boots", "/shoes"} {
		if w := e.visit("go.shop.example", p, "User-Agent", desktop); w.Code != 302 || w.Header().Get("Location") != "https://shop.example/desktop" {
			t.Fatalf("after rename %s: %d %s", p, w.Code, w.Header().Get("Location"))
		}
	}
	if w, _ := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/x","domain":"go.shop.example","slug":"shoes"}`); w.Code == 200 || w.Code == 201 {
		t.Fatalf("an old name was given to another link")
	}
	if w, _ := e.call("editor", "PATCH", "/api/projects/1/links/"+link["id"].(string), `{"slug":"shoes"}`); w.Code != 200 {
		t.Fatalf("rename back: %d", w.Code)
	}
	e.drain()
	// back to a plain link: every phone goes to the web page
	e.call("editor", "PATCH", "/api/projects/1/links/"+link["id"].(string), `{"app":{"app_id":""}}`)
	if w := e.visit("go.shop.example", "/shoes", "User-Agent", android); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "https://shop.example/product/42") {
		t.Fatalf("plain again: %d %s", w.Code, w.Header().Get("Location"))
	}
}

func TestRemovedAppLeavesPlainLinks(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	e.makeAppLink(app, "")
	if w, _ := e.call("admin", "DELETE", "/api/projects/1/link-apps/"+app, ""); w.Code != 200 {
		t.Fatalf("delete: %d", w.Code)
	}
	if w := e.visit("go.shop.example", "/shoes", "User-Agent", android); w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "https://shop.example/product/42") {
		t.Fatalf("after delete: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := e.visit("go.shop.example", "/.well-known/assetlinks.json"); w.Code != 404 {
		t.Fatalf("file still served: %d", w.Code)
	}
}

func TestSDKResolvesItsOwnLinks(t *testing.T) {
	e := appSetup(t)
	e.s.KeyProject = func(r *http.Request, key string) (int64, error) {
		return map[string]int64{"pk_shop": 1, "pk_other": 2}[key], nil
	}
	app := e.makeApp()
	link := e.makeAppLink(app, `,"android":{"min_version":"42"}`)
	ask := func(key, q, sdk string) (int, map[string]any) {
		r := httptest.NewRequest("GET", "/api/mobile/v1/link?"+q, nil)
		r.Header.Set("X-Clearlook-Key", key)
		r.Header.Set("X-Clearlook-Sdk", sdk)
		w := httptest.NewRecorder()
		e.api.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	code, out := ask("pk_shop", "url="+url.QueryEscape("https://go.shop.example/Shoes/"), "flutter/0.0.3+android/0.0.2")
	if code != 200 || out["path"] != "/product/42" || out["min_version"] != "42" || out["link_id"] != link["id"] {
		t.Fatalf("by url: %d %v", code, out)
	}
	code, out = ask("pk_shop", "token="+url.QueryEscape("cl_link="+link["id"].(string)+".abc&utm_source=instagram"), "ios/0.0.2")
	if code != 200 || out["click_id"] != "abc" || out["min_version"] != nil {
		t.Fatalf("by token: %d %v", code, out)
	}
	if code, _ := ask("pk_other", "url="+url.QueryEscape("https://go.shop.example/shoes"), "android/0.0.2"); code != 404 {
		t.Fatalf("another project's key read the link: %d", code)
	}
	if code, _ := ask("", "url=x", "android/0.0.2"); code != 401 {
		t.Fatalf("no key: %d", code)
	}
}

// rt answers requests in the test: the link domain from the server itself, Google and Apple
// from fakes
type rt func(*http.Request) *http.Response

func (f rt) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }

func TestSetupCheck(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	appleCDN, googleLinks = "https://apple.test/a/v1/", "https://google.test/v1/statements:list"
	appleKnows := false
	redirect := false
	e.s.CheckClient = &http.Client{Transport: rt(func(r *http.Request) *http.Response {
		w := httptest.NewRecorder()
		switch r.URL.Host {
		case "go.shop.example":
			if redirect {
				w.Header().Set("Location", "https://www.go.shop.example"+r.URL.Path)
				w.WriteHeader(301)
				break
			}
			e.pub.ServeHTTP(w, r)
		case "google.test":
			w.Write([]byte(`{"statements":[{"target":{"androidApp":{"packageName":"com.shop.app","certificate":{"sha256Fingerprint":"` + fpUpper + `"}}}}]}`))
		case "apple.test":
			if appleKnows {
				w.Write([]byte(`{"applinks":{"details":[{"appIDs":["A1B2C3D4E5.com.shop.app"]}]}}`))
			} else {
				w.WriteHeader(404)
			}
		}
		return w.Result()
	}), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	state := func(cs []checkResult) map[string]string {
		m := map[string]string{}
		for _, c := range cs {
			m[c.ID] = c.State
		}
		return m
	}
	x := e.s.appsNow().get(app)
	got := state(e.s.setupChecks(context.Background(), x, nil))
	want := map[string]string{"android_file": "ok", "android_google": "ok", "android_signing": "tip", "apple_file": "ok", "apple_cdn": "wait", "app_store_id": "ok"}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %s, want %s (%v)", k, got[k], v, got)
		}
	}
	appleKnows = true
	if got := state(e.s.setupChecks(context.Background(), x, []string{fpUpper})); got["apple_cdn"] != "ok" || got["android_signing"] != "ok" {
		t.Fatalf("all good: %v", got)
	}
	// Play signs with its own key: installs report a fingerprint nobody listed
	other := strings.Replace(fpUpper, "14:6D", "99:6D", 1)
	cs := e.s.setupChecks(context.Background(), x, []string{other})
	if state(cs)["android_signing"] != "fail" || !strings.Contains(cs[2].Detail, "99:6D") || !strings.Contains(cs[2].Detail, "App integrity") {
		t.Fatalf("play key: %+v", cs[2])
	}
	redirect = true
	cs = e.s.setupChecks(context.Background(), x, nil)
	if state(cs)["android_file"] != "fail" || !strings.Contains(cs[0].Detail, "redirect") {
		t.Fatalf("redirect: %+v", cs[0])
	}
	// the endpoint answers for the project's members
	redirect = false
	w, out := e.call("viewer", "POST", "/api/projects/1/link-apps/"+app+"/test", "")
	if w.Code != 200 || len(out["checks"].([]any)) != 6 {
		t.Fatalf("endpoint: %d %s", w.Code, w.Body)
	}
	_ = io.Discard
}

func TestFingerprintForms(t *testing.T) {
	for _, in := range []string{fp, strings.ReplaceAll(fp, ":", ""), strings.ReplaceAll(fpUpper, ":", " ")} {
		if got, ok := Fingerprint(in); !ok || got != fpUpper {
			t.Errorf("%q → %q %v", in, got, ok)
		}
	}
	if _, ok := Fingerprint("SHA256: 14:6D"); ok {
		t.Error("a short one passed")
	}
}
