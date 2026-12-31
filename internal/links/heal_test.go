package links

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/clearlookhq/clearlook/internal/routemap"
)

// DL-42: five seeded breakages are each diagnosed with a fix proposed; nothing changes until a
// person applies it; an applied fix can be undone; a fix nobody applied closes when the check passes
func TestSelfHealing(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	shoes := e.makeAppLink(app, "")["id"].(string) // https://shop.example/product/42, no fallbacks
	w, out := e.call("editor", "POST", "/api/projects/1/links", `{"destination":"https://old.shop.example/sale","slug":"sale","app":{"app_id":"`+app+`","android":{"fallback":"https://shop.example/sale"}}}`)
	if w.Code != 201 {
		t.Fatalf("sale link: %d %s", w.Code, w.Body)
	}
	sale := out["id"].(string)

	var mu sync.Mutex
	code := map[string]int{}         // url or host → status (200 when missing)
	certExpired := map[string]bool{} // host → its certificate expired
	aasa := ""                       // what something in front of the domain serves instead
	set := func(k string, c int) { mu.Lock(); code[k] = c; mu.Unlock() }
	answer := func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		if certExpired[r.URL.Host] {
			return nil, &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Reason: x509.Expired}}
		}
		w := httptest.NewRecorder()
		c, ok := code[r.URL.String()]
		if !ok {
			c, ok = code[r.URL.Host]
		}
		if !ok {
			c = 200
		}
		w.WriteHeader(c)
		return w.Result(), nil
	}
	e.s.CheckClient = &http.Client{Transport: rtErr(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if strings.HasSuffix(r.URL.Path, "apple-app-site-association") && aasa != "" {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(aasa))
			return w.Result(), nil
		}
		e.pub.ServeHTTP(w, r)
		return w.Result(), nil
	})}
	h := &Health{S: e.s, Client: &http.Client{Transport: rtErr(answer)}}
	api := &API{S: e.s, Health: h}
	mux := http.NewServeMux()
	api.Mount(mux, func(_ string, f http.HandlerFunc) http.HandlerFunc { return f })
	call := func(method, path, body string) (int, map[string]any) {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, r)
		var m map[string]any
		json.Unmarshal(rec.Body.Bytes(), &m)
		return rec.Code, m
	}
	ctx := context.Background()
	run := func() { h.Project(ctx, 1, false) }
	open := func(subject, check string) *Repair {
		t.Helper()
		list, err := h.Repairs(ctx, 1, "open")
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range list {
			if r.Subject == subject && r.Check == check {
				return &r
			}
		}
		return nil
	}
	act := func(id, action string) (int, map[string]any) {
		return call("POST", "/api/projects/1/link-repairs/"+id, `{"action":"`+action+`"}`)
	}
	dest := func(id string) *Link {
		l, _ := e.s.linkByID(ctx, 1, id)
		return l
	}

	run()
	if list, _ := h.Repairs(ctx, 1, "open"); len(list) != 0 {
		t.Fatalf("a healthy project has no fixes: %+v", list)
	}

	// 1. destination down: the page was removed, the site is up, so its home page
	set("https://shop.example/product/42", 404)
	run()
	r := open("link:"+shoes, "destination")
	if r == nil || r.Cause != "page_missing" || r.Fix.Kind != "switch_page" || r.Fix.To != "https://shop.example/" || r.Name != "go.shop.example/shoes" || len(r.Evidence) < 2 {
		t.Fatalf("destination down: %+v", r)
	}
	if d := dest(shoes).Destination; d != "https://shop.example/product/42" {
		t.Fatalf("nothing changes before a person applies: %s", d)
	}
	if c, m := act(r.ID, "apply"); c != 200 || dest(shoes).Destination != "https://shop.example/" || !strings.Contains(m["message"].(string), "https://shop.example/") {
		t.Fatalf("apply: %d %v", c, m)
	}
	if c, _ := act(r.ID, "apply"); c != 409 {
		t.Errorf("applied twice: %d", c)
	}
	// the old page is back: offered to switch back, and undo does it
	set("https://shop.example/product/42", 200)
	run()
	if b := open("link:"+shoes, "destination"); b == nil || !b.Back || b.State != "applied" {
		t.Fatalf("back again: %+v", b)
	}
	if c, _ := act(r.ID, "undo"); c != 200 || dest(shoes).Destination != "https://shop.example/product/42" {
		t.Fatalf("undo: %d %s", c, dest(shoes).Destination)
	}

	// 2. expired certificate on the destination: the link's own Android fallback opens
	certExpired["old.shop.example"] = true
	run()
	r = open("link:"+sale, "destination")
	if r == nil || r.Cause != "cert_expired" || r.Fix.Kind != "switch_page" || r.Fix.To != "https://shop.example/sale" || !strings.Contains(r.Title, "certificate") {
		t.Fatalf("expired cert: %+v", r)
	}
	// nobody applies it and the certificate is renewed: it closes on its own
	certExpired["old.shop.example"] = false
	run()
	if open("link:"+sale, "destination") != nil {
		t.Fatalf("a fixed cause still proposes")
	}

	// 3. store listing removed: links without an Android fallback get their web page
	set("play.google.com", 404)
	run()
	if open("app:"+app, "play_store") != nil {
		t.Fatalf("one missing store page proposed a fix")
	}
	run() // missing twice in a row: now it is gone
	r = open("app:"+app, "play_store")
	if r == nil || r.Cause != "store_removed" || r.Fix.Kind != "add_fallbacks" || r.Fix.Links != 1 || r.Name != "Shop" {
		t.Fatalf("store removed: %+v", r)
	}
	if c, m := act(r.ID, "apply"); c != 200 || dest(shoes).App.Android.Fallback != "https://shop.example/product/42" || dest(sale).App.Android.Fallback != "https://shop.example/sale" {
		t.Fatalf("add fallbacks: %d %v %+v", c, m, dest(shoes).App)
	}
	if c, _ := act(r.ID, "undo"); c != 200 || dest(shoes).App.Android.Fallback != "" || dest(sale).App.Android.Fallback != "https://shop.example/sale" {
		t.Fatalf("undo fallbacks: %d %+v", c, dest(shoes).App)
	}
	set("play.google.com", 200)

	// 4. changed apple-app-site-association: something in front of the domain serves an old file
	aasa = `{"applinks":{"details":[{"appIDs":["ZZZZZ99999.com.shop.old"]}]}}`
	run()
	r = open("app:"+app, "apple_file")
	if r == nil || r.Cause != "file_mismatch" || r.Fix.Kind != "recheck" || !strings.Contains(r.Title, "changed") || !strings.Contains(r.Diagnosis, "CDN") {
		t.Fatalf("aasa: %+v", r)
	}
	if c, m := act(r.ID, "apply"); c != 409 || m["code"] != "still_failing" {
		t.Fatalf("recheck while broken: %d %v", c, m)
	}
	aasa = ""
	if c, m := act(r.ID, "apply"); c != 200 || m["repair"].(map[string]any)["state"] != "resolved" {
		t.Fatalf("recheck once fixed: %d %v", c, m)
	}

	// 5. route deleted: the app's screen is now /products/:id
	if w, _ := e.call("editor", "PUT", "/api/projects/1/link-apps/"+app+"/routes", `{"source":"go_router","routes":[{"path":"/products/:id"},{"path":"/sale"}]}`); w.Code != 200 {
		t.Fatalf("routes: %d %s", w.Code, w.Body)
	}
	run()
	r = open("link:"+shoes, "route")
	if r == nil || r.Cause != "route_missing" || r.Fix.Kind != "switch_route" || r.Fix.To != "https://shop.example/products/42" {
		t.Fatalf("route deleted: %+v", r)
	}
	if c, _ := act(r.ID, "apply"); c != 200 || dest(shoes).Destination != "https://shop.example/products/42" {
		t.Fatalf("switch route: %d %s", c, dest(shoes).Destination)
	}
	run()
	if open("link:"+shoes, "route") != nil {
		t.Errorf("the switched link passes")
	}

	// a manual fix can't be applied here; dismiss closes it; other projects can't act on it
	set("https://shop.example/products/42", 410)
	set("https://shop.example/", 500)
	set("https://shop.example/sale", 500)
	run()
	r = open("link:"+shoes, "destination")
	if r == nil || r.Fix.Kind != "manual" || r.Fix.Applies {
		t.Fatalf("nothing to switch to: %+v", r)
	}
	if c, m := act(r.ID, "apply"); c != 409 || m["code"] != "manual_fix" {
		t.Errorf("manual apply: %d %v", c, m)
	}
	if c, _ := call("POST", "/api/projects/2/link-repairs/"+r.ID, `{"action":"dismiss"}`); c != 404 {
		t.Errorf("other project: %d", c)
	}
	if c, _ := act(r.ID, "dismiss"); c != 200 || open("link:"+shoes, "destination") != nil {
		t.Errorf("dismiss: %d", c)
	}
	if c, m := call("GET", "/api/projects/1/link-repairs?state=closed", ""); c != 200 || len(m["repairs"].([]any)) < 3 {
		t.Errorf("closed list: %d %v", c, m)
	}
}

func TestNearestRoute(t *testing.T) {
	m := mapOf("/products/:id", "/sale", "/u/:user/posts/:post", "/settings/profile")
	for path, want := range map[string]string{
		"/product/42": "/products/42", "/sales": "/sale", "/u/ann/post/9": "/u/ann/posts/9", "/settings/profil": "/settings/profile",
		"/checkout": "", "/x/y": "",
	} {
		if got := nearestRoute(m, path); got != want {
			t.Errorf("%s: %q, want %q", path, got, want)
		}
	}
}

func mapOf(paths ...string) routemap.Map {
	m := routemap.Map{Source: "manual"}
	for _, p := range paths {
		m.Routes = append(m.Routes, routemap.Route{Path: p})
	}
	return m
}
