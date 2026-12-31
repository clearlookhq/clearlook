package links

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"
)

// DL-8: Play's referrer brings the link back once per click; reuse still opens it, counted once
func TestResolveInstall(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	out := e.makeAppLink(app, `,"android":{"min_version":"42"}`)
	id := out["id"].(string)
	e.s.KeyProject = func(r *http.Request, key string) (int64, error) {
		map1 := map[string]int64{"pk_shop": 1, "pk_other": 2}
		if p, ok := map1[key]; ok {
			return p, nil
		}
		return 0, errors.New("no")
	}
	post := func(key, body string) (int, map[string]any) {
		r := httptest.NewRequest("POST", "/api/mobile/v1/links/resolve-install", strings.NewReader(body))
		r.Header.Set("X-Clearlook-Key", key)
		r.Header.Set("X-Clearlook-Sdk", "android/flutter-0.0.3")
		w := httptest.NewRecorder()
		e.api.ServeHTTP(w, r)
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}
	ts := strconv.FormatInt(time.Now().Add(-10*time.Second).Unix(), 10)
	// the whole referrer string, as Play hands it over, works as well as the token
	code, m := post("pk_shop", `{"referrer":"cl_link=`+id+`.abcdefgh12&utm_source=instagram","click_ts":`+ts+`}`)
	if code != 200 || m["path"] != "/product/42" || m["first"] != true || m["deferred"] != true || m["min_version"] != "42" || m["click_id"] != "abcdefgh12" {
		t.Fatalf("first install: %d %v", code, m)
	}
	code, m = post("pk_shop", `{"referrer":"`+id+`.abcdefgh12","click_ts":`+ts+`}`)
	if code != 200 || m["first"] != false || m["path"] != "/product/42" {
		t.Fatalf("replay: %d %v", code, m)
	}
	var uses int
	e.s.db().QueryRow(`SELECT uses FROM link_installs WHERE click_id = 'abcdefgh12'`).Scan(&uses)
	if uses != 2 {
		t.Fatalf("uses: %d", uses)
	}
	old := strconv.FormatInt(time.Now().Add(-91*24*time.Hour).Unix(), 10)
	for _, c := range []struct {
		key, body string
		code      int
	}{
		{"pk_other", `{"referrer":"` + id + `.abcdefgh12"}`, 404},                       // another project's link
		{"pk_nope", `{"referrer":"` + id + `.abcdefgh12"}`, 401},                        // no key
		{"pk_shop", `{"referrer":"lnk_x"}`, 400},                                        // no click
		{"pk_shop", `{"referrer":"` + id + `.x'; drop"}`, 400},                          // not a click id
		{"pk_shop", `{"referrer":"` + id + `.abcdefgh13","click_ts":` + old + `}`, 410}, // over 90 days
	} {
		if code, m := post(c.key, c.body); code != c.code {
			t.Fatalf("%s %s: %d %v", c.key, c.body, code, m)
		}
	}
}

// DL-9: iPhone deferral is off until the app turns it on; then only the person's tap copies the link
func TestIOSDeferralIsOptIn(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	out := e.makeAppLink(app, ``)
	id := out["id"].(string)
	e.s.KeyProject = func(r *http.Request, key string) (int64, error) { return 1, nil }
	ios := func(body string) (int, map[string]any) {
		r := httptest.NewRequest("POST", "/api/mobile/v1/links/resolve-install", strings.NewReader(body))
		r.Header.Set("X-Clearlook-Key", "pk_shop")
		r.Header.Set("X-Clearlook-Sdk", "ios/flutter-0.0.3")
		w := httptest.NewRecorder()
		e.api.ServeHTTP(w, r)
		var m map[string]any
		json.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m
	}

	// off: the plain App Store button, no copying, and the server says how to turn it on
	w := e.visit("go.shop.example", "/shoes", "User-Agent", iphone)
	if b := w.Body.String(); strings.Contains(b, "cl_link=") || strings.Contains(b, "clipboard") || !strings.Contains(b, "Get it on the App Store") {
		t.Fatalf("off page: %s", b)
	}
	e.drain()
	if code, m := ios(`{"referrer":"` + id + `.abcdefgh12"}`); code != 403 || m["code"] != "ios_deferral_off" {
		t.Fatalf("off: %d %v", code, m)
	}

	// on: the page copies this click's link on tap
	if w, out := e.call("admin", "PATCH", "/api/projects/1/link-apps/"+app, `{"ios_deferral":true}`); w.Code != 200 || out["ios_deferral"] != true {
		t.Fatalf("turn on: %d %v", w.Code, out)
	}
	w = e.visit("go.shop.example", "/shoes", "User-Agent", iphone)
	b := w.Body.String()
	evs := e.drain()
	click, _ := evs[0].Properties["$click_id"].(string)
	want := `writeText("https://go.shop.example/shoes?cl_link=` + id + `.` + click + `")`
	if click == "" || !strings.Contains(b, "Copy and open the App Store") || !strings.Contains(b, want) || !strings.Contains(b, `href="?cl_to=store"`) {
		t.Fatalf("on page (want %s): %s", want, b)
	}
	// what the app reads back from the clipboard on its first launch
	if code, m := ios(`{"referrer":"https://go.shop.example/shoes?cl_link=` + id + `.` + click + `"}`); code != 200 || m["first"] != true || m["path"] != "/product/42" {
		t.Fatalf("on: %d %v", code, m)
	}
	// Android never needed it
	e.s.db().Exec(`UPDATE link_apps SET ios_deferral = 0`)
	e.s.reloadApps(context.Background())
	r := httptest.NewRequest("POST", "/api/mobile/v1/links/resolve-install", strings.NewReader(`{"referrer":"`+id+`.zzzzzzzz12"}`))
	r.Header.Set("X-Clearlook-Key", "pk_shop")
	r.Header.Set("X-Clearlook-Sdk", "android/1.0.0")
	rw := httptest.NewRecorder()
	e.api.ServeHTTP(rw, r)
	if rw.Code != 200 {
		t.Fatalf("android: %d %s", rw.Code, rw.Body)
	}
}
