package links

import (
	"encoding/json"
	"errors"
	"flag"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// DL-2: the two files are compared byte for byte with reviewed copies
func TestWellKnownGolden(t *testing.T) {
	e := appSetup(t)
	e.makeApp()
	for path, file := range map[string]string{"/.well-known/apple-app-site-association": "testdata/aasa.golden.json", "/.well-known/assetlinks.json": "testdata/assetlinks.golden.json"} {
		got := e.visit("go.shop.example", path).Body.Bytes()
		if *update {
			os.WriteFile(file, got, 0o644)
		}
		want, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Fatalf("%s changed:\n got %s\nwant %s", path, got, want)
		}
	}
	if !strings.Contains(e.visit("go.shop.example", "/.well-known/apple-app-site-association").Body.String(), `{"/":"/__/auth/*","exclude":true}`) {
		t.Fatal("AASA doesn't leave Firebase Auth links alone")
	}
	// nothing else under /.well-known/ is answered on a link domain
	if w := e.visit("go.shop.example", "/.well-known/security.txt"); w.Code != 404 {
		t.Fatalf("other well-known file: %d", w.Code)
	}
}

func TestFirebaseAuthPathsAreNeverOurs(t *testing.T) {
	e := appSetup(t)
	e.makeApp()
	w := e.visit("go.shop.example", "/__/auth/links?link=https://shop.example", "User-Agent", android)
	if w.Code != 404 || !strings.Contains(w.Body.String(), "Firebase Hosting") || w.Header().Get("Location") != "" {
		t.Fatalf("auth path: %d %s", w.Code, w.Body)
	}
	if len(e.drain()) != 0 {
		t.Fatal("an auth path was counted")
	}
}

func long(q url.Values) string { return "/?" + q.Encode() }

// DL-4: every FDL parameter in the parity table
func TestFirebaseLongLinks(t *testing.T) {
	e := appSetup(t)
	e.makeApp()
	e.makeAppLink(e.appID(), "") // the project already sends people to shop.example
	e.drain()
	q := url.Values{
		"link": {"https://shop.example/product/7"}, "apn": {"com.shop.app"}, "amv": {"42"}, "ibi": {"com.shop.app"}, "isi": {"1234567890"},
		"ius": {"shopapp"}, "imv": {"3.1"}, "ofl": {"https://shop.example/desktop"}, "ipfl": {"https://shop.example/ipad"},
		"st": {"New shoes"}, "sd": {"Out now"}, "si": {"https://shop.example/s.jpg"},
		"utm_source": {"newsletter"}, "utm_campaign": {"winter"}, "ct": {"winter-email"}, "pt": {"12345"}, "mt": {"8"},
	}
	// Android: the app at the link's own short path, or Play with the referrer
	w := e.visit("go.shop.example", long(q), "User-Agent", android)
	loc := w.Header().Get("Location")
	if w.Code != 302 || !strings.HasPrefix(loc, "intent://go.shop.example/~") || !strings.Contains(loc, "package=com.shop.app") || !strings.Contains(loc, "cl_link%253Dlnk_") {
		t.Fatalf("android: %d %s %.400s", w.Code, loc, w.Body.String())
	}
	if ev := e.drain(); len(ev) != 1 || ev[0].Event != "$link_click" || ev[0].Properties["$link_to"] != "app_or_store" {
		t.Fatalf("android click: %+v", ev)
	}
	// kept once: the same long link again is the same link
	slug := strings.SplitN(strings.TrimPrefix(loc, "intent://go.shop.example/"), "#", 2)[0]
	e.visit("go.shop.example", long(q), "User-Agent", android)
	var n int
	e.s.db().QueryRow(`SELECT COUNT(*) FROM links WHERE slug LIKE '~%'`).Scan(&n)
	if n != 1 {
		t.Fatalf("long links kept: %d", n)
	}
	l := e.s.lookup(t.Context(), "go.shop.example", slug)
	if l == nil || l.App == nil || l.App.Android.MinVersion != "42" || l.App.IOS.MinVersion != "3.1" || l.App.IOS.Scheme != "shopapp" || l.App.Social.Title != "New shoes" || l.App.Source != "fdl_long" || l.UTM["campaign"] != "winter" || l.Tags[0] != "firebase" {
		t.Fatalf("kept link: %+v %+v", l, l.App)
	}
	// iPhone: the page, with the app's own scheme to open it and the App Store with Apple's campaign tags
	w = e.visit("go.shop.example", long(q))
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, `href="shopapp://product/7"`) || !strings.Contains(body, "New shoes") {
		t.Fatalf("iphone page: %d %s", w.Code, body)
	}
	// efr=1: no page, straight to the store, with ct, mt and pt
	q.Set("efr", "1")
	w = e.visit("go.shop.example", long(q))
	if loc := w.Header().Get("Location"); w.Code != 302 || !strings.HasPrefix(loc, "https://apps.apple.com/app/id1234567890?") || !strings.Contains(loc, "ct=winter-email") || !strings.Contains(loc, "pt=12345") {
		t.Fatalf("efr: %d %s", w.Code, loc)
	}
	// iPad: its own fallback
	w = e.visit("go.shop.example", long(q), "User-Agent", strings.Replace(iphone, "iPhone; CPU iPhone OS", "iPad; CPU OS", 1))
	if loc := w.Header().Get("Location"); loc != "https://shop.example/ipad" {
		t.Fatalf("ipad: %d %s", w.Code, loc)
	}
	// a computer: ofl
	w = e.visit("go.shop.example", long(q), "User-Agent", desktop)
	if loc := w.Header().Get("Location"); loc != "https://shop.example/desktop" {
		t.Fatalf("desktop: %d %s", w.Code, loc)
	}
}

// S1 on long links: anyone can write one, so it only goes where the project already sends people
func TestLongLinkToAStrangerShowsWhereItGoes(t *testing.T) {
	e := appSetup(t)
	e.makeApp()
	e.drain()
	for _, k := range []string{"link", "afl", "ofl"} {
		q := url.Values{"link": {"https://shop.example/"}, "apn": {"com.shop.app"}}
		q.Set(k, "https://evil.example/login")
		e.s.db().Exec(`INSERT OR IGNORE INTO allowed_destinations (project_id, pattern, created_at) VALUES (1, 'shop.example', '2026-12-16')`)
		forgetAllowed(1)
		w := e.visit("go.shop.example", long(q), "User-Agent", android)
		if w.Code != 200 || w.Header().Get("Location") != "" || !strings.Contains(w.Body.String(), "evil.example") || !strings.Contains(w.Body.String(), "hasn't listed") {
			t.Fatalf("%s to a stranger: %d %s", k, w.Code, w.Header().Get("Location"))
		}
	}
	for _, bad := range []string{"javascript:alert(1)", "data:text/html,hi", "https://user:pw@shop.example/"} {
		w := e.visit("go.shop.example", long(url.Values{"link": {bad}}), "User-Agent", android)
		if w.Header().Get("Location") != "" || strings.Contains(w.Body.String(), `href="`+bad) {
			t.Fatalf("%s followed: %d", bad, w.Code)
		}
	}
	var n int
	e.s.db().QueryRow(`SELECT COUNT(*) FROM links WHERE slug LIKE '~%'`).Scan(&n)
	if n != 0 || len(e.drain()) != 0 {
		t.Fatalf("a refused long link was kept (%d) or counted", n)
	}
	// a listed wildcard lets a subdomain through
	e.s.db().Exec(`INSERT INTO allowed_destinations (project_id, pattern, created_at) VALUES (1, '*.partner.example', '2026-12-16')`)
	forgetAllowed(1)
	w := e.visit("go.shop.example", long(url.Values{"link": {"https://m.partner.example/x"}}), "User-Agent", desktop)
	if strings.Contains(w.Body.String(), "hasn't listed") || (w.Code != 302 && w.Code != 200) {
		t.Fatalf("wildcard: %d", w.Code)
	}
}

// d=1 and efr on links made here; the debug page is never a click (S4)
func TestDebugPageAndSkipPreview(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	e.makeAppLink(app, `,"ios":{"scheme":"shopapp"},"skip_preview":false,"store_params":{"ct":"bio"},"desktop_fallback":"https://shop.example/d"`)
	e.drain()
	w := e.visit("go.shop.example", "/shoes?d=1", "User-Agent", android)
	body := w.Body.String()
	for _, want := range []string{"Where this link goes", "Android, no app", "play.google.com", "iPhone, no app", "apps.apple.com/app/id1234567890?ct=bio", "Computer", "https://shop.example/d", "not counted"} {
		if !strings.Contains(body, want) {
			t.Fatalf("debug page lacks %q: %s", want, body)
		}
	}
	if len(e.drain()) != 0 {
		t.Fatal("the debug page was counted")
	}
	// a plain link has one too
	e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/blog","slug":"blog"}`)
	if w := e.visit("app.example", "/l/blog?d=1"); !strings.Contains(w.Body.String(), "Every device") {
		t.Fatalf("plain debug: %s", w.Body)
	}
	// a bad scheme or store tag is refused with its field
	for _, c := range []struct{ extra, field string }{{`,"ios":{"scheme":"javascript"}`, "ios_scheme"}, {`,"store_params":{"xx":"1"}`, "store_params"}} {
		w, out := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://shop.example/a","app":{"app_id":"`+app+`"`+c.extra+`}}`)
		if w.Code != 400 || out["field"] != c.field {
			t.Fatalf("%s: %d %v", c.extra, w.Code, out)
		}
	}
}

func (e *bioEnv) appID() string {
	var id string
	e.s.db().QueryRow(`SELECT id FROM link_apps WHERE deleted_at IS NULL LIMIT 1`).Scan(&id)
	return id
}

// createLink() in the SDKs: a long link made short with the app's key, under the same rules
func TestSDKShortensLongLinks(t *testing.T) {
	e := appSetup(t)
	e.makeApp()
	e.makeAppLink(e.appID(), "")
	e.s.KeyProject = func(r *http.Request, key string) (int64, error) {
		if key == "pk_shop" {
			return 1, nil
		}
		return 0, errors.New("no")
	}
	post := func(key, body string) (int, map[string]any) {
		r := httptest.NewRequest("POST", "/api/mobile/v1/links", strings.NewReader(body))
		r.Header.Set("X-Clearlook-Key", key)
		w := httptest.NewRecorder()
		e.api.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	long := "https://go.shop.example/?link=" + url.QueryEscape("https://shop.example/p/9") + "&st=Nine"
	code, out := post("pk_shop", `{"long_link":"`+long+`"}`)
	short, _ := out["short_url"].(string)
	// 200: the SDKs read only 200
	if code != 200 || !strings.HasPrefix(short, "https://go.shop.example/~") {
		t.Fatalf("shorten: %d %v", code, out)
	}
	// the same long link is the same short link
	if _, again := post("pk_shop", `{"long_link":"`+long+`"}`); again["short_url"] != short {
		t.Fatalf("not kept once: %v", again)
	}
	// it opens the app like any other (the domain's only app, named by nobody)
	if w := e.visit("go.shop.example", strings.TrimPrefix(short, "https://go.shop.example"), "User-Agent", android); !strings.HasPrefix(w.Header().Get("Location"), "intent://") {
		t.Fatalf("short link: %d %s", w.Code, w.Header().Get("Location"))
	}
	for _, c := range []struct {
		key, body string
		code      int
	}{
		{"pk_bad", `{"long_link":"` + long + `"}`, 401},
		{"pk_shop", `{"long_link":"https://go.other.example/?link=https%3A%2F%2Fshop.example%2F"}`, 400},
		{"pk_shop", `{"long_link":"https://go.shop.example/?link=https%3A%2F%2Fevil.example%2F"}`, 400},
		{"pk_shop", `{"long_link":"https://go.shop.example/drop"}`, 400},
	} {
		if code, out := post(c.key, c.body); code != c.code {
			t.Fatalf("%s: %d %v", c.body, code, out)
		}
	}
}
