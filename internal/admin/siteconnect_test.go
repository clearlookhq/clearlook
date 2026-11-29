package admin

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/auth"
)

func TestSiteConnect(t *testing.T) {
	e := setup(t)
	verifier := strings.Repeat("v", 50)
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	q := func(extra url.Values) string {
		v := url.Values{"app": {"wordpress"}, "site": {"https://www.shop.example"}, "return": {"https://shop.example/wp-admin/options-general.php?page=x"}, "state": {"s1"}, "challenge": {challenge}}
		for k, x := range extra {
			v[k] = x
		}
		return "/api/site-connect?" + v.Encode()
	}
	post := func(path string, uid int64, origin string, body any) (int, map[string]any) {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", path, bytes.NewReader(b))
		if uid > 0 {
			r.AddCookie(&http.Cookie{Name: auth.Cookie, Value: e.tok[uid]})
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		e.mux.ServeHTTP(w, r)
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return w.Code, out
	}
	const origin = "https://stats.example.test"

	// the page: an admin sees the project and the team they may add to
	code, info := e.do("GET", q(nil), 2, "", nil)
	if code != 200 || info["host"] != "shop.example" || len(info["projects"].([]any)) != 1 || len(info["orgs"].([]any)) != 1 {
		t.Fatalf("info %d %v", code, info)
	}
	// a member administers nothing
	if _, info := e.do("GET", q(nil), 3, "", nil); len(info["projects"].([]any)) != 0 || len(info["orgs"].([]any)) != 0 {
		t.Fatalf("member sees %v", info)
	}
	// bad asks are stopped
	for _, bad := range []url.Values{
		{"return": {"https://evil.example/cb"}},
		{"app": {"joomla"}},
		{"challenge": {"short"}},
		{"return": {"javascript:alert(1)"}},
	} {
		if c, _ := e.do("GET", q(bad), 2, "", nil); c != 400 {
			t.Fatalf("%v accepted: %d", bad, c)
		}
	}
	// only from our own page, and only for a project you administer
	if c, _ := post(q(nil), 2, "https://evil.example", map[string]any{"approve": true, "project_id": 1}); c != 403 {
		t.Fatalf("cross-site approve %d", c)
	}
	if c, _ := post(q(nil), 3, origin, map[string]any{"approve": true, "project_id": 1}); c != 403 {
		t.Fatalf("member approve %d", c)
	}
	// cancel goes back with an error and the state
	_, out := post(q(nil), 2, origin, map[string]any{"approve": false})
	if r := out["redirect"].(string); !strings.Contains(r, "error=access_denied") || !strings.Contains(r, "state=s1") {
		t.Fatalf("cancel %v", out)
	}
	// approve a shop into a new project
	c, out := post(q(url.Values{"woo": {"1"}, "currency": {"eur"}}), 2, origin, map[string]any{"approve": true, "org_id": 1})
	if c != 200 {
		t.Fatalf("approve %d %v", c, out)
	}
	ru, _ := url.Parse(out["redirect"].(string))
	got := ru.Query().Get("code")
	if ru.Host != "shop.example" || ru.Query().Get("page") != "x" || got == "" {
		t.Fatalf("redirect %v", ru)
	}
	// the wrong verifier fails; the right one works once
	if c, _ := post("/api/site-connect/token", 0, "", map[string]any{"code": got, "code_verifier": strings.Repeat("w", 50)}); c != 400 {
		t.Fatalf("wrong verifier %d", c)
	}
	c, tok := post("/api/site-connect/token", 0, "", map[string]any{"code": got, "code_verifier": verifier})
	if c != 200 || !strings.HasPrefix(tok["key"].(string), "pk_live_") || tok["project_name"] != "shop.example" || tok["host"] != origin {
		t.Fatalf("token %d %v", c, tok)
	}
	if c, _ := post("/api/site-connect/token", 0, "", map[string]any{"code": got, "code_verifier": verifier}); c != 400 {
		t.Fatalf("code reused %d", c)
	}
	// the key is the project's website key, the site is saved, and a Purchases goal in EUR exists
	pid := int64(tok["project_id"].(float64))
	var key, site, cur string
	e.api.db().QueryRow(`SELECT json_extract(settings, '$.snippet_key'), json_extract(settings, '$.site_url') FROM projects WHERE id = ?`, pid).Scan(&key, &site)
	e.api.db().QueryRow(`SELECT currency FROM web_goals WHERE project_id = ? AND match = 'purchase' AND revenue_prop = 'revenue'`, pid).Scan(&cur)
	if key != tok["key"] || site != "https://www.shop.example" || cur != "EUR" {
		t.Fatalf("project %q %q %q", key, site, cur)
	}
	// connecting again reuses the key and makes no second goal
	_, out = post(q(url.Values{"woo": {"1"}}), 2, origin, map[string]any{"approve": true, "project_id": pid})
	ru, _ = url.Parse(out["redirect"].(string))
	_, tok2 := post("/api/site-connect/token", 0, "", map[string]any{"code": ru.Query().Get("code"), "code_verifier": verifier})
	var goals int
	e.api.db().QueryRow(`SELECT count(*) FROM web_goals WHERE project_id = ?`, pid).Scan(&goals)
	if tok2["key"] != tok["key"] || goals != 1 {
		t.Fatalf("again: %v goals=%d", tok2, goals)
	}
	// the page now puts the shop's project first
	if _, info := e.do("GET", q(nil), 2, "", nil); info["projects"].([]any)[0].(map[string]any)["match"] != true {
		t.Fatalf("match not first %v", info["projects"])
	}
}

func TestWordPressZip(t *testing.T) {
	e := setup(t)
	r := httptest.NewRequest("GET", "/downloads/wordpress.zip", nil)
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Content-Type") != "application/zip" {
		t.Fatalf("%d %s", w.Code, w.Header())
	}
	z, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]string{}
	for _, f := range z.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		names[f.Name] = string(b)
	}
	if !strings.Contains(names["platform-analytics/host.php"], "'https://stats.example.test'") || names["platform-analytics/platform-analytics.php"] == "" || names["platform-analytics/assets/admin.js"] == "" {
		t.Fatalf("zip has %v", len(names))
	}
	for n := range names {
		if strings.Contains(n, "/.") {
			t.Fatalf("dotfile shipped: %s", n)
		}
	}
}
