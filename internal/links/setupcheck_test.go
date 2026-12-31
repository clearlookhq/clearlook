package links

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

type rtErr func(*http.Request) (*http.Response, error)

func (f rtErr) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// DL-14: the five mistakes people make most, each caught with the fix named
func TestFiveCommonMistakes(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	x := e.s.appsNow().get(app)
	appleCDN, googleLinks = "https://apple.test/a/v1/", "https://google.test/v1/statements:list"
	var serve func(w http.ResponseWriter, r *http.Request) error
	e.s.CheckClient = &http.Client{Transport: rtErr(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		if r.URL.Host != "go.shop.example" {
			w.WriteHeader(404)
			return w.Result(), nil
		}
		if err := serve(w, r); err != nil {
			return nil, err
		}
		return w.Result(), nil
	}), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	find := func(cs []checkResult, id string) checkResult {
		for _, c := range cs {
			if c.ID == id {
				return c
			}
		}
		return checkResult{}
	}
	for _, c := range []struct {
		name  string
		serve func(w http.ResponseWriter, r *http.Request) error
		seen  []string
		id    string
		says  []string
	}{
		{"a CDN redirect on the well-known files", func(w http.ResponseWriter, r *http.Request) error {
			w.Header().Set("Location", "https://www.shop.example"+r.URL.Path)
			w.WriteHeader(301)
			return nil
		}, nil, "apple_file", []string{"redirect to https://www.shop.example/.well-known/apple-app-site-association", "Turn off"}},
		{"the Play App Signing key left out", func(w http.ResponseWriter, r *http.Request) error { e.pub.ServeHTTP(w, r); return nil },
			[]string{strings.Replace(fpUpper, "14:6D", "99:6D", 1)}, "android_signing", []string{"99:6D", "App integrity"}},
		{"the domain points at the website", func(w http.ResponseWriter, r *http.Request) error {
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html>shop</html>"))
			return nil
		}, nil, "android_file", []string{"text/html, not JSON"}},
		{"another server's file names another app", func(w http.ResponseWriter, r *http.Request) error {
			w.Header().Set("Content-Type", "application/json")
			w.Write([]byte(`{"applinks":{"details":[{"appIDs":["ZZZZZ99999.com.shop.old"]}]}}`))
			return nil
		}, nil, "apple_file", []string{"lists ZZZZZ99999.com.shop.old but your app is A1B2C3D4E5.com.shop.app"}},
		{"the certificate is for another name", func(w http.ResponseWriter, r *http.Request) error {
			return &tls.CertificateVerificationError{Err: x509.HostnameError{Certificate: &x509.Certificate{DNSNames: []string{"www.shop.example", "shop.example"}}, Host: "go.shop.example"}}
		}, nil, "android_file", []string{"is for www.shop.example, shop.example, not go.shop.example"}},
		{"an expired certificate", func(w http.ResponseWriter, r *http.Request) error {
			return &tls.CertificateVerificationError{Err: x509.CertificateInvalidError{Reason: x509.Expired}}
		}, nil, "apple_file", []string{"has expired"}},
	} {
		serve = c.serve
		got := find(e.s.setupChecks(context.Background(), x, c.seen), c.id)
		if got.State != "fail" {
			t.Errorf("%s: %s is %q, want fail (%s)", c.name, c.id, got.State, got.Detail)
			continue
		}
		for _, s := range c.says {
			if !strings.Contains(got.Detail, s) {
				t.Errorf("%s: %q doesn't say %q", c.name, got.Detail, s)
			}
		}
	}
	// the answer carries the phone commands
	serve = func(w http.ResponseWriter, r *http.Request) error { e.pub.ServeHTTP(w, r); return nil }
	w, out := e.call("viewer", "POST", "/api/projects/1/link-apps/"+app+"/test", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), "adb shell pm verify-app-links --re-verify com.shop.app") || !strings.Contains(w.Body.String(), "mode=developer") {
		t.Fatalf("commands: %d %v", w.Code, out["commands"])
	}
}

// the live test: one link to tap on real phones; it says where the app opened it and where not
func TestLiveTest(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	app := e.app()
	base := "/api/projects/1/link-apps/" + app + "/live-test"
	if w, out := e.do("POST", base, `{}`); w.Code != 400 || out["field"] != "deep_link" {
		t.Fatalf("no page: %d %v", w.Code, out)
	}
	if w, _ := e.do("GET", base, ""); w.Code != 404 {
		t.Fatalf("before: %d", w.Code)
	}
	w, out := e.do("POST", base, `{"deep_link":"https://shop.example/product/42"}`)
	if w.Code != 201 || !strings.HasPrefix(out["short_url"].(string), "https://go.shop.example/") || !strings.Contains(out["summary"].(string), "Scan the code") {
		t.Fatalf("start: %d %v", w.Code, out)
	}
	id := out["link_id"].(string)
	// the same test again within a day reuses the link
	if w, again := e.do("POST", base, `{"deep_link":"https://shop.example/product/42"}`); w.Code != 200 || again["link_id"] != id {
		t.Fatalf("reuse: %d %v", w.Code, again)
	}
	at := time.Now().UnixMilli()
	rows := []store.Event{
		{ID: "0193a0b0-0000-7000-8000-000000000001", Event: "$deep_link", Timestamp: at, ReceivedAt: at, DeviceID: "a", OS: "Android", Properties: map[string]any{"$link_id": id}, AccountIDs: map[string]string{}},
		{ID: "0193a0b0-0000-7000-8000-000000000002", Event: "$link_click", Timestamp: at, ReceivedAt: at, DeviceID: "i", OS: "iOS", Properties: map[string]any{"$link_id": id, "$link_platform": "ios"}, AccountIDs: map[string]string{}},
	}
	if _, err := e.ev.Append(context.Background(), "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	w, out = e.do("GET", base, "")
	if w.Code != 200 || out["summary"] != "The test link opened in the app on Android, not yet on iPhone." {
		t.Fatalf("after: %d %v", w.Code, out)
	}
	ios := out["platforms"].(map[string]any)["ios"].(map[string]any)
	if ios["tapped"] != true || !strings.Contains(ios["fix"].(string), "went to the web or the store") {
		t.Fatalf("ios: %v", ios)
	}
	// DL-25: the matrix, by app and platform: an Android open with no tap, an iPhone tap that stayed on the page
	row := func(out map[string]any, plat, src string) string {
		for _, r := range out["matrix"].([]any) {
			x := r.(map[string]any)
			if x["platform"] == plat && x["source"] == src {
				return fmt.Sprintf("%v taps:%v opened:%v rate:%v", x["name"], x["taps"], x["opened"], x["rate"])
			}
		}
		m, _ := json.Marshal(out["matrix"])
		return "missing in " + string(m)
	}
	if g := row(out, "android", "direct"); g != "Straight from the tap taps:1 opened:1 rate:100" {
		t.Fatalf("android: %s", g)
	}
	if g := row(out, "ios", "other"); g != "another browser taps:1 opened:0 rate:0" {
		t.Fatalf("ios: %s", g)
	}
	// a tap inside Instagram on iPhone, then the app opening a minute later
	later := at + 1000
	rows = []store.Event{
		{ID: "0193a0b0-0000-7000-8000-000000000003", Event: "$link_click", Timestamp: later, ReceivedAt: later, DeviceID: "i", OS: "iOS", Browser: "Instagram app", Properties: map[string]any{"$link_id": id, "$link_platform": "ios", "$link_to": "landing", "$link_in_app": "instagram"}, AccountIDs: map[string]string{}},
		{ID: "0193a0b0-0000-7000-8000-000000000004", Event: "$deep_link", Timestamp: later + 60000, ReceivedAt: later + 60000, DeviceID: "i2", OS: "iOS", Properties: map[string]any{"$link_id": id}, AccountIDs: map[string]string{}},
	}
	if _, err := e.ev.Append(context.Background(), "c", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	_, out = e.do("GET", base, "")
	if g := row(out, "ios", "instagram"); g != "Instagram taps:1 opened:1 rate:100" {
		t.Fatalf("instagram: %s", g)
	}
	// viewers can watch, not start
	if w, _ := e.do("POST", base, `{"deep_link":"https://shop.example/x"}`, "X-Role", "viewer"); w.Code != 403 {
		t.Fatalf("viewer: %d", w.Code)
	}
}
