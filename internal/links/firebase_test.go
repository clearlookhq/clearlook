package links

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

// DL-12: an FDL backend changes only its host. Google's ?key= carries a Clearlook key, the body is
// Google's, unknown fields are reported and never refused, and errors come back in Google's shape.
func TestFDLShortLinks(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	e.app()
	noProject := []string{"X-Clearlook-Project", ""}
	body := `{"dynamicLinkInfo":{"domainUriPrefix":"https://go.shop.example","link":"https://shop.example/product/9",
		"androidInfo":{"androidPackageName":"com.shop.app","androidMinPackageVersionCode":"40","androidFallbackLink":"https://shop.example/android"},
		"iosInfo":{"iosBundleId":"com.shop.app","iosAppStoreId":"1234567890","iosCustomScheme":"shopapp","iosMinimumVersion":"3.0","iosIpadFallbackLink":"https://shop.example/ipad"},
		"navigationInfo":{"enableForcedRedirect":true},
		"analyticsInfo":{"googlePlayAnalytics":{"utmSource":"fdl","utmCampaign":"spring"},"itunesConnectAnalytics":{"ct":"spring-ct","pt":"999"}},
		"socialMetaTagInfo":{"socialTitle":"Nine","socialDescription":"A shoe","socialImageLink":"https://shop.example/9.jpg"},
		"desktopInfo":{"desktopFallbackLink":"https://shop.example/desk"},"somethingNew":1},
		"suffix":{"option":"UNGUESSABLE"},"sdkVersion":"1","extra":true}`
	w, out := e.do("POST", "/v1/shortLinks?key=svc_one", body, noProject...)
	if w.Code != 200 {
		t.Fatalf("shortLinks: %d %s", w.Code, w.Body)
	}
	short := fmt.Sprint(out["shortLink"])
	slug := strings.TrimPrefix(short, "https://go.shop.example/")
	if len(slug) != 17 || out["previewLink"] != short+"?d=1" {
		t.Fatalf("short link: %v", out)
	}
	if ws := fmt.Sprint(out["warning"]); !strings.Contains(ws, "UNRECOGNIZED_PARAM") || !strings.Contains(ws, "extra") || !strings.Contains(ws, "dynamicLinkInfo.somethingNew") {
		t.Errorf("warnings: %s", ws)
	}
	l := e.s.lookup(context.Background(), "go.shop.example", slug)
	if l == nil || l.App == nil {
		t.Fatal("not saved as an app link")
	}
	if a := l.App; a.Android.MinVersion != "40" || a.Android.Fallback != "https://shop.example/android" || a.IOS.Scheme != "shopapp" || a.IOS.MinVersion != "3.0" ||
		!a.SkipPreview || a.IPadFallback != "https://shop.example/ipad" || a.DesktopFallback != "https://shop.example/desk" || a.Social.Title != "Nine" ||
		a.StoreParams["ct"] != "spring-ct" || a.Source != "fdl_shim" || l.UTM["source"] != "fdl" || l.UTM["campaign"] != "spring" {
		t.Errorf("fields: %+v utm %v", l.App, l.UTM)
	}

	// the long form, with an old page.link prefix: the link moves to the app's own domain
	w, out = e.do("POST", "/v1/shortLinks?key=svc_one", `{"longDynamicLink":"https://shopapp.page.link/?link=https://shop.example/p/2&apn=com.shop.app","suffix":{"option":"SHORT"}}`, noProject...)
	if w.Code != 200 || !strings.HasPrefix(fmt.Sprint(out["shortLink"]), "https://go.shop.example/") || !strings.Contains(fmt.Sprint(out["warning"]), "LINK_DOMAIN_MOVED") {
		t.Fatalf("long form: %d %v", w.Code, out)
	}
	// a name of your own, and the managed call with a link name
	if w, out = e.do("POST", "/v1/shortLinks?key=svc_one", `{"dynamicLinkInfo":{"domainUriPrefix":"https://go.shop.example","link":"https://shop.example/n"},"suffix":{"option":"CUSTOM","customSuffix":"nine"}}`, noProject...); out["shortLink"] != "https://go.shop.example/nine" {
		t.Errorf("custom: %d %v", w.Code, out)
	}
	if w, out = e.do("POST", "/v1/managedShortLinks:create?key=svc_one", `{"name":"Spring mail","dynamicLinkInfo":{"domainUriPrefix":"https://go.shop.example","link":"https://shop.example/m"}}`, noProject...); w.Code != 200 || out["managedShortLink"] == nil {
		t.Errorf("managed: %d %v", w.Code, out)
	}
	// an app the project doesn't have: a web link and a warning, as Firebase warned
	if w, out = e.do("POST", "/v1/shortLinks?key=svc_one", `{"dynamicLinkInfo":{"domainUriPrefix":"https://go.shop.example","link":"https://shop.example/q","androidInfo":{"androidPackageName":"com.nope.app"}}}`, noProject...); w.Code != 200 || !strings.Contains(fmt.Sprint(out["warning"]), "NOT_IN_PROJECT_ANDROID_PACKAGE_NAME") {
		t.Errorf("unknown app: %d %v", w.Code, out)
	}

	// errors in Google's shape, saying what to fix
	for _, c := range []struct{ body, want string }{
		{`{}`, "dynamicLinkInfo.link"},
		{`{"dynamicLinkInfo":{"domainUriPrefix":"https://nope.example","link":"https://shop.example/q"}}`, "nope.example"},
		{`not json`, "JSON"},
	} {
		w, out = e.do("POST", "/v1/shortLinks?key=svc_one", c.body, noProject...)
		er, _ := out["error"].(map[string]any)
		if w.Code != 400 || er["status"] != "INVALID_ARGUMENT" || er["code"] != 400.0 || !strings.Contains(fmt.Sprint(er["message"]), c.want) {
			t.Errorf("%s: %d %s", c.body, w.Code, w.Body)
		}
	}
	w, out = e.do("POST", "/v1/shortLinks", `{}`, noProject...)
	if er, _ := out["error"].(map[string]any); w.Code != 400 || !strings.Contains(fmt.Sprint(er["message"]), "project") {
		t.Errorf("no key: %d %s", w.Code, w.Body)
	}

	// link stats, Google's shape: counts as strings, zeros left out
	at := time.Now().Add(-time.Hour).UnixMilli()
	var rows []store.Event
	for i, p := range []string{"android", "android", "ios"} {
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", i), Event: "$link_click", Timestamp: at, ReceivedAt: at, DeviceID: fmt.Sprint("d", i),
			Properties: map[string]any{"$link_id": l.ID, "$link_platform": p}, AccountIDs: map[string]string{}})
	}
	if _, err := e.ev.Append(context.Background(), "b1", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	w, out = e.do("GET", "/v1/"+url.PathEscape(short)+"/linkStats?durationDays=7&key=svc_one", "", noProject...)
	got := fmt.Sprint(out["linkEventStats"])
	if w.Code != 200 || !strings.Contains(got, "count:2 event:CLICK platform:ANDROID") || !strings.Contains(got, "count:1 event:CLICK platform:IOS") || strings.Contains(got, "count:0") {
		t.Fatalf("linkStats: %d %s", w.Code, w.Body)
	}
	if w, _ = e.do("GET", "/v1/"+url.PathEscape("https://go.shop.example/nothere")+"/linkStats?key=svc_one", "", noProject...); w.Code != 404 {
		t.Errorf("unknown link: %d", w.Code)
	}
}

func multipartBody(t *testing.T, files ...[]byte) (string, string) {
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	for i, f := range files {
		fw, _ := mw.CreateFormFile("file", fmt.Sprintf("domain-%d.csv", i))
		fw.Write(f)
	}
	mw.Close()
	return b.String(), mw.FormDataContentType()
}

// DL-13: Google's export (a test file in its documented shape: 29 columns, one CSV per domain)
func TestGoogleExportImport(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	e.app()
	sample, err := os.ReadFile("testdata/fdl-export-sample.csv")
	if err != nil {
		t.Fatal(err)
	}
	// Google gives one CSV per domain: split the sample in two, sent as one form
	lines := strings.SplitAfter(string(sample), "\n")
	one := []byte(lines[0] + lines[1] + lines[3] + lines[5])
	two := []byte(lines[0] + lines[2] + lines[4] + lines[6])
	body, ct := multipartBody(t, one, two)

	w, res := e.do("POST", "/api/v1/links/import?dry_run=1", body, "Content-Type", ct)
	if w.Code != 200 || res["links"].(map[string]any)["would_add"] != 4.0 {
		t.Fatalf("preview: %d %s", w.Code, w.Body)
	}
	if moves := fmt.Sprint(res["moves"]); !strings.Contains(moves, "from:shopapp.page.link") || !strings.Contains(moves, "to:go.shop.example") || !strings.Contains(moves, "to:shopapp.clk.example") {
		t.Errorf("moves: %s", moves)
	}
	if l := e.s.lookup(context.Background(), "go.shop.example", "summer"); l != nil {
		t.Fatal("a preview made a link")
	}

	w, res = e.do("POST", "/api/v1/links/import", body, "Content-Type", ct)
	got := res["links"].(map[string]any)
	if w.Code != 200 || got["created"] != 4.0 || got["waiting"] != 2.0 {
		t.Fatalf("import: %d %s", w.Code, w.Body)
	}
	if apps := fmt.Sprint(res["apps"]); !strings.Contains(apps, "com.other.app") || !strings.Contains(apps, "Links › App links") {
		t.Errorf("missing app: %s", apps)
	}
	if ws := fmt.Sprint(res["warnings"]); !strings.Contains(ws, "links.shop.example also carries Firebase Auth") {
		t.Errorf("auth warning: %s", ws)
	}
	ctx := context.Background()
	l := e.s.lookup(ctx, "go.shop.example", "summer")
	if l == nil || l.App == nil || l.Title != "Summer sale" || l.App.Android.MinVersion != "42" || l.App.IOS.Scheme != "shopapp" || !l.App.SkipPreview ||
		l.App.DesktopFallback != "https://desk.shopcdn.example/product/1" || l.App.StoreParams["ct"] != "winter-email" || l.UTM["source"] != "newsletter" || l.App.Source != "fdl_import" {
		t.Fatalf("summer: %+v %+v", l, l.App)
	}
	var created string
	e.s.db().QueryRow(`SELECT created_at FROM links WHERE id = ?`, l.ID).Scan(&created)
	if !strings.HasPrefix(created, "2023-05-01T10:00:00") {
		t.Errorf("creation time kept: %s", created)
	}
	if l := e.s.lookup(ctx, "go.shop.example", "abcd"); l == nil || l.App == nil || l.Destination != "https://shop.example/product/2" {
		t.Errorf("page.link app link moved to the app's domain: %+v", l)
	}
	if l := e.s.lookup(ctx, "shopapp.clk.example", "web1"); l == nil || l.App != nil {
		t.Errorf("page.link web link on the free domain: %+v", l)
	}
	if l := e.s.lookup(ctx, "go.shop.example", "old"); l == nil || l.Status != "paused" {
		t.Errorf("archived comes in switched off: %+v", l)
	}
	// it opens on a phone
	if w := tap(e.s.Redirect(http.NotFoundHandler()), "https://go.shop.example/summer", android); w.Code != 302 || !strings.Contains(w.Header().Get("Location"), "package=com.shop.app") {
		t.Errorf("android: %d %s", w.Code, w.Header().Get("Location"))
	}
	// again: nothing new
	w, res = e.do("POST", "/api/v1/links/import", body, "Content-Type", ct)
	if got := res["links"].(map[string]any); got["exists"] != 4.0 || got["created"] != nil {
		t.Errorf("twice: %s", w.Body)
	}
}

// the export: Google's 29 columns in Google's order, then Clearlook's six
func readCSV(t *testing.T, s string) [][]string {
	recs, err := csv.NewReader(strings.NewReader(s)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

func withoutTaps(recs [][]string) string {
	var b strings.Builder
	for _, r := range recs {
		b.WriteString(strings.Join(r[:len(r)-1], "|") + "\n")
	}
	return b.String()
}

// P2: export then import gives the same links, in CSV and in JSON Lines
func TestExportRoundTrip(t *testing.T) {
	a := v1Setup(t, "go.shop.example")
	app := a.app()
	for _, body := range []string{
		`{"app_id":"` + app + `","deep_link":"https://shop.example/product/42","slug":"shoes","title":"Shoes","android":{"min_version":"42","fallback":"https://shop.example/a"},
		  "ios":{"min_version":"3.1","scheme":"shopapp"},"ipad_fallback":"https://shop.example/ipad","desktop_fallback":"https://shop.example/desk","skip_preview":true,
		  "store_params":{"ct":"c1","pt":"9"},"social":{"title":"New shoes","description":"Out now","image":"https://shop.example/s.jpg"},"utm":{"source":"mail","campaign":"winter"}}`,
		`{"deep_link":"https://shop.example/blog","domain":"go.shop.example","slug":"blog","title":"=1+2 a formula"}`,
		`{"app_id":"` + app + `","deep_link":"https://shop.example/old","slug":"old"}`,
	} {
		if w, out := a.do("POST", "/api/v1/links", body); w.Code != 201 {
			t.Fatalf("make: %d %v", w.Code, out)
		}
	}
	_, out := a.do("GET", "/api/v1/links?limit=10", "")
	for _, x := range out["links"].([]any) {
		if m := x.(map[string]any); m["slug"] == "old" {
			a.do("PATCH", "/api/projects/1/links/"+m["id"].(string), `{"status":"paused"}`)
		}
	}
	w, _ := a.do("GET", "/api/v1/links/export?format=csv", "")
	first := readCSV(t, w.Body.String())
	if want := append(append([]string{}, fdlColumns...), ownColumns...); strings.Join(first[0], ",") != strings.Join(want, ",") {
		t.Fatalf("columns:\n%v\n%v", first[0], want)
	}
	if len(first) != 4 {
		t.Fatalf("rows: %d", len(first))
	}

	for _, format := range []string{"csv", "jsonl"} {
		w, _ := a.do("GET", "/api/v1/links/export?format="+format, "")
		b := v1Setup(t, "go.shop.example")
		b.app()
		if w, res := b.do("POST", "/api/v1/links/import", w.Body.String()); w.Code != 200 || res["links"].(map[string]any)["created"] != 3.0 {
			t.Fatalf("%s import: %d %s", format, w.Code, w.Body)
		}
		w, _ = b.do("GET", "/api/v1/links/export?format=csv", "")
		if x, y := withoutTaps(first), withoutTaps(readCSV(t, w.Body.String())); x != y {
			t.Fatalf("%s round trip changed something:\n%s\n%s", format, x, y)
		}
	}
}
