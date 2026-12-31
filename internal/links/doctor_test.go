package links

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// doctorNet stands in for the internet: the link domains answer from this server, Apple's and
// Google's copies say what this server says, and other hosts answer as each case sets
func doctorNet(e *v1Env, outside map[string]func(w http.ResponseWriter, r *http.Request)) {
	appleCDN, googleLinks = "https://apple.test/a/v1/", "https://google.test/v1/statements:list"
	h := e.s.Redirect(http.NotFoundHandler())
	e.s.CheckClient = &http.Client{Transport: rtErr(func(r *http.Request) (*http.Response, error) {
		w := httptest.NewRecorder()
		switch {
		case outside[r.URL.Host] != nil:
			outside[r.URL.Host](w, r)
		case r.URL.Host == "apple.test":
			req := httptest.NewRequest("GET", "https://"+strings.TrimPrefix(r.URL.Path, "/a/v1/")+"/.well-known/apple-app-site-association", nil)
			h.ServeHTTP(w, req)
		case r.URL.Host == "google.test":
			var st []map[string]any
			for _, a := range e.s.appsNow().on(strings.TrimPrefix(r.URL.Query().Get("source.web.site"), "https://")) {
				for _, f := range a.AndroidSHA256 {
					st = append(st, map[string]any{"target": map[string]any{"androidApp": map[string]any{"packageName": a.AndroidPackage, "certificate": map[string]any{"sha256Fingerprint": f}}}})
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"statements": st})
		default:
			h.ServeHTTP(w, r)
		}
		return w.Result(), nil
	}), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// DL-39: the doctor diagnoses 20 seeded failures, each with the right cause and its receipts
func TestLinkDoctorSeededCases(t *testing.T) {
	e := v1Setup(t, "go.shop.example", "go.two.example", "plain.shop.example")
	app := e.app()
	doctorNet(e, map[string]func(http.ResponseWriter, *http.Request){
		"bad.example": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) },
		"live.page.link": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "https://shop.example/sale")
			w.WriteHeader(302)
		},
	})
	ctx := context.Background()
	db := e.s.db()
	mk := func(domain, slug, path, app, extra string) string {
		body := `{"domain":"` + domain + `","slug":"` + slug + `","destination":"https://shop.example` + path + `"`
		if app != "" {
			body += `,"app":{"app_id":"` + app + `"` + extra + `}`
		}
		w, out := e.do("POST", "/api/projects/1/links", body+`}`)
		if w.Code != 201 {
			t.Fatalf("link %s: %d %s", slug, w.Code, w.Body)
		}
		return out["id"].(string)
	}
	mk("go.shop.example", "shoes", "/product/42", app, "")
	gone := mk("go.shop.example", "gone", "/product/1", app, "")
	e.do("DELETE", "/api/projects/1/links/"+gone, "")
	paused := mk("go.shop.example", "paused", "/product/2", app, "")
	db.Exec(`UPDATE links SET status = 'paused' WHERE id = ?`, paused)
	flagged := mk("go.shop.example", "flagged", "/product/3", app, "")
	db.Exec(`UPDATE links SET status = 'flagged', flag_reason = 'phishing' WHERE id = ?`, flagged)
	mk("plain.shop.example", "sale", "/sale", "", "")
	mk("go.shop.example", "insta", "/product/5", app, "")
	mk("go.shop.example", "old", "/product/6", app, `,"android":{"min_version":"50"}`)
	mk("go.shop.example", "checkout", "/checkout", app, "")
	mk("go.shop.example", "bare", "/product/7", app, "")
	withPreview := mk("go.shop.example", "card", "/product/8", app, `,"social":{"title":"New shoes","image":"https://shop.example/s.png"}`)
	_ = withPreview
	// a second app, Android only, on its own domain
	w, out := e.do("POST", "/api/projects/1/link-apps", `{"name":"Two","domain":"go.two.example","android_package":"com.two.app","android_sha256":["`+fp+`"]}`, "X-Role", "admin")
	if w.Code != 201 {
		t.Fatalf("app two: %d %s", w.Code, w.Body)
	}
	two := out["id"].(string)
	mk("go.two.example", "two", "/home", two, "")
	// a third app, removed after its link was made
	w, out = e.do("POST", "/api/projects/1/link-apps", `{"name":"Three","domain":"go.two.example","android_package":"com.three.app","android_sha256":["`+fp+`"]}`, "X-Role", "admin")
	if w.Code != 201 {
		t.Fatalf("app three: %d %s", w.Code, w.Body)
	}
	three := out["id"].(string)
	mk("go.two.example", "three", "/home", three, "")
	db.Exec(`UPDATE link_apps SET deleted_at = ? WHERE id = ?`, iso(time.Now()), three)
	e.s.reloadApps(ctx)
	// a domain added but not pointed here yet
	db.Exec(`INSERT INTO link_domains (hostname, project_id, state, verify_method, verify_token, created_at) VALUES ('go.new.example', 1, 'pending', 'cname', 't', '2026-12-01')`)
	// the screens: /checkout isn't one (it was made before the map)
	if w, _ := e.do("PUT", "/api/projects/1/link-apps/"+app+"/routes", `{"source":"go_router","routes":[{"path":"/"},{"path":"/product/:id"}]}`); w.Code != 200 {
		t.Fatalf("routes: %d %s", w.Code, w.Body)
	}

	// events: iPhone taps from the link's own domain on "bare", and Android installs signed with an unlisted key
	var rows []store.Event
	at := time.Now().Add(-time.Hour).UnixMilli()
	ev := func(name string, props map[string]any, ref string) {
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", len(rows)), Event: name, Timestamp: at, ReceivedAt: at, DeviceID: fmt.Sprint("d", len(rows)),
			Properties: props, AccountIDs: map[string]string{}, ReferrerDomain: ref})
	}
	var bareID string
	db.QueryRow(`SELECT id FROM links WHERE slug = 'bare'`).Scan(&bareID)
	for i := 0; i < 4; i++ {
		ev("$link_click", map[string]any{"$link_id": bareID, "$link_platform": "ios", "$link_to": "landing"}, "go.shop.example")
	}
	ev("$install", map[string]any{"$app_package": "com.shop.app", "$app_signing_sha256": strings.ToUpper(strings.ReplaceAll(fp, "14:6d", "99:99"))}, "")
	if _, err := e.ev.Append(ctx, "b", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		name, link, said string
		public           bool
		want             string
		fixHas           string
	}{
		{"typo", "go.shop.example/shoez", "it says the link doesn't exist", false, "not_found", "/shoes"},
		{"typo, public", "https://go.shop.example/shoez", "404", true, "not_found", "typo"},
		{"deleted", "go.shop.example/gone", "page not found on iPhone", false, "deleted", "same name"},
		{"paused", "go.shop.example/paused", "not found", false, "paused", "Turn it back on"},
		{"flagged", "go.shop.example/flagged", "shows a warning", false, "flagged", "safe page"},
		{"domain not live", "go.new.example/abc", "nothing opens", false, "domain_not_live", "DNS record"},
		{"firebase auth", "go.shop.example/__/auth/action?mode=signIn", "sign in email link is broken", false, "firebase_auth", "linkDomain"},
		{"plain link", "plain.shop.example/sale", "on iPhone it opened the website, not the app", false, "plain_link", "app link"},
		{"instagram iphone", "go.shop.example/insta", "opened the website in Instagram on iPhone", false, "in_app_browser_ios", "URL scheme"},
		{"instagram iphone, public", "go.shop.example/insta", "opened the website in Instagram on iPhone", true, "in_app_browser_ios", "URL scheme"},
		{"no ios app", "go.two.example/two", "on my iPhone it opened the website", false, "no_ios_app", "Team ID"},
		{"same domain", "go.shop.example/bare", "on iPhone it opened Safari instead of the app", false, "same_domain", "another domain"},
		{"android signing", "go.shop.example/shoes", "Android phone with the app installed opened Chrome", false, "android_signing", "App signing key"},
		{"min version", "go.shop.example/old", "on Android it goes to the Play Store even though the app is installed", false, "min_version", "Minimum version"},
		{"ios install", "go.shop.example/shoes", "after installing from the link on iPhone it opened the home screen", false, "ios_deferral_off", "Open the link after an install"},
		{"screen missing", "go.shop.example/checkout", "the app opens on the home screen on Android", false, "screen_missing", "platform links routes"},
		{"computer", "go.shop.example/shoes", "on my laptop it shows a QR code", false, "desktop_qr", "On computers"},
		{"no preview", "go.shop.example/shoes", "the WhatsApp preview has no image or title", false, "no_preview", "Fill from the page"},
		{"preview cached", "go.shop.example/card", "WhatsApp still shows the old preview", false, "preview_cached", "new chat"},
		{"app removed", "go.two.example/three", "opens the website on Android", false, "app_removed", "Add the app again"},
		{"firebase link unknown", "https://shop.page.link/abc", "the link is dead", true, "fdl_unknown", "Firebase console"},
		{"firebase shutting down", "https://live.page.link/abc", "opened the website on Android", true, "fdl_shutdown", "before then"},
	}
	for _, c := range cases {
		path, role := "/api/projects/1/links/doctor", "viewer"
		if c.public {
			path = "/api/links/doctor"
		}
		b, _ := json.Marshal(map[string]string{"link": c.link, "said": c.said})
		w, _ := e.do("POST", path, string(b), "X-Role", role)
		var d diagnosis
		json.Unmarshal(w.Body.Bytes(), &d)
		if w.Code != 200 || d.Answer.ID != c.want {
			var ids []string
			for _, f := range d.Also {
				ids = append(ids, f.ID)
			}
			t.Errorf("%s: %d answer %q (also %v), want %q\n%s", c.name, w.Code, d.Answer.ID, ids, c.want, w.Body)
			continue
		}
		if !strings.Contains(d.Answer.Fix, c.fixHas) {
			t.Errorf("%s: fix %q has no %q", c.name, d.Answer.Fix, c.fixHas)
		}
		// receipts: every finding points at real ones, and the answer has at least one
		if len(d.Answer.Receipts) == 0 {
			t.Errorf("%s: no receipts", c.name)
		}
		for _, f := range append([]finding{d.Answer}, d.Also...) {
			for _, i := range f.Receipts {
				if i < 0 || i >= len(d.Receipts) {
					t.Errorf("%s: %s points at receipt %d of %d", c.name, f.ID, i, len(d.Receipts))
				}
			}
		}
		if c.public && strings.Contains(w.Body.String(), "/shoes") {
			t.Errorf("%s: the public page named another link", c.name)
		}
	}

	// the replays recorded nothing
	if n := len(e.s.clicks); n != 0 {
		t.Fatalf("replays recorded %d taps", n)
	}
	// the reading is said back
	_, out = e.do("POST", "/api/projects/1/links/doctor", `{"link":"go.shop.example/insta","said":"opened the website in Instagram on iPhone"}`, "X-Role", "viewer")
	if r := out["read"].(map[string]any); r["device"] != "iphone" || r["from"] != "instagram" || r["symptom"] != "web" || r["summary"] != "On an iPhone, from Instagram: it opened the website." {
		t.Fatalf("read: %v", r)
	}
	// a link from another project, or another service, isn't read in the app
	if w, out := e.do("POST", "/api/projects/1/links/doctor", `{"link":"https://bad.example/x","said":""}`, "X-Role", "viewer"); w.Code != 404 || !strings.Contains(out["message"].(string), "free link doctor") {
		t.Fatalf("not ours: %d %v", w.Code, out)
	}
	// the public page reads no events: the same-domain case falls back to the file checks
	_, out = e.do("POST", "/api/links/doctor", `{"link":"go.shop.example/bare","said":"on iPhone it opened Safari instead of the app"}`)
	if out["answer"].(map[string]any)["id"] == "same_domain" || strings.Contains(fmt.Sprint(out["receipts"]), "events") {
		t.Fatalf("public read events: %v", out)
	}
}

// the public page: per-network limit, and CORS for clearlook.dev
func TestLinkDoctorPublicLimit(t *testing.T) {
	doctorLimit.Lock()
	doctorLimit.hits = nil
	doctorLimit.Unlock()
	s := &Service{}
	n := 0
	for i := 0; i < 40; i++ {
		if s.doctorAllow("203.0.113."+fmt.Sprint(i), time.Now()) {
			n++
		}
	}
	if n != 30 {
		t.Fatalf("allowed %d from one /24, want 30", n)
	}
	if !s.doctorAllow("198.51.100.1", time.Now()) {
		t.Fatal("another network was refused")
	}
}

func TestReadSaid(t *testing.T) {
	for said, want := range map[string]string{
		"opened the website in Instagram on iPhone":           "iphone instagram web ",
		"Android, app installed, went to the play store":      "android  store yes",
		"after install it opened the home screen on my pixel": "android  home no",
		"WhatsApp preview is wrong":                           " messages preview ",
		"tapped it in TikTok on a Samsung and got your page":  "android tiktok landing ",
		"": "   ",
	} {
		r := readSaid(said)
		if got := r.Device + " " + r.From + " " + r.Symptom + " " + r.Installed; got != want {
			t.Errorf("%q: %q want %q", said, got, want)
		}
	}
}
