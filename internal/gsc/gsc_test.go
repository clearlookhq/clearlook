package gsc

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// a fake Google: token exchange, the sites list and search analytics
func fakeGoogle(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/token":
			r.ParseForm()
			if r.Form.Get("code_verifier") == "" && r.Form.Get("grant_type") == "authorization_code" {
				w.WriteHeader(400)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"access_token": "at", "refresh_token": "rt_secret", "token_type": "Bearer", "expires_in": 3600})
		case r.URL.Path == "/sites":
			json.NewEncoder(w).Encode(map[string]any{"siteEntry": []map[string]string{{"siteUrl": "sc-domain:shop.example", "permissionLevel": "siteOwner"}, {"siteUrl": "https://other.example/", "permissionLevel": "siteUnverifiedUser"}}})
		case strings.HasSuffix(r.URL.Path, "/searchAnalytics/query"):
			var in struct {
				Dimensions []string `json:"dimensions"`
			}
			json.NewDecoder(r.Body).Decode(&in)
			rows := []map[string]any{{"clicks": 120, "impressions": 4000, "ctr": 0.03, "position": 9.1}}
			if len(in.Dimensions) > 0 && in.Dimensions[0] == "query" {
				rows = []map[string]any{
					{"keys": []string{"coffee beans lagos"}, "clicks": 3, "impressions": 400, "ctr": 0.0075, "position": 12.4},
					{"keys": []string{"clearlook coffee"}, "clicks": 90, "impressions": 300, "ctr": 0.3, "position": 1.2},
					{"keys": []string{"best espresso"}, "clicks": 1, "impressions": 900, "ctr": 0.0011, "position": 6.0},
				}
			}
			if len(in.Dimensions) > 0 && in.Dimensions[0] == "page" {
				rows = []map[string]any{{"keys": []string{"https://shop.example/beans"}, "clicks": 50, "impressions": 1200, "ctr": 0.04, "position": 7}}
			}
			json.NewEncoder(w).Encode(map[string]any{"rows": rows})
		default:
			w.WriteHeader(404)
		}
	}))
}

func TestConnectAndReport(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	g := fakeGoogle(t)
	defer g.Close()
	a := &API{DB: meta.DB(), BaseURL: "http://clearlook.test", ClientID: "cid", ClientSecret: "cs",
		Seal: func(s string) []byte { return []byte("sealed:" + s) }, Open: func(b []byte) (string, error) { return strings.TrimPrefix(string(b), "sealed:"), nil },
		UserID: func(*http.Request) int64 { return 7 }, AuthURL: g.URL + "/auth", TokenURL: g.URL + "/token", APIBase: g.URL}
	mux := http.NewServeMux()
	a.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	do := func(method, path, body string) (int, map[string]any) {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if c, _ := do("GET", "/api/projects/1/search", ""); c != 404 {
		t.Fatalf("report before connecting: %d", c)
	}
	c, out := do("POST", "/api/projects/1/search/connect", "")
	if c != 200 {
		t.Fatalf("connect: %d %v", c, out)
	}
	u, _ := url.Parse(out["url"].(string))
	state := u.Query().Get("state")
	if !strings.HasPrefix(state, "s_") || !strings.Contains(u.Query().Get("scope"), "webmasters.readonly") || u.Query().Get("code_challenge") == "" {
		t.Fatalf("consent url: %s", u)
	}
	// someone else's state is left for the other flows
	if a.Callback(httptest.NewRecorder(), httptest.NewRequest("GET", "/oauth/google/callback?state=g_x&code=c", nil)) {
		t.Fatal("took a sign-in state")
	}
	rec := httptest.NewRecorder()
	if !a.Callback(rec, httptest.NewRequest("GET", "/oauth/google/callback?state="+state+"&code=c", nil)) || !strings.Contains(rec.Body.String(), "connected") {
		t.Fatalf("callback: %s", rec.Body.String())
	}
	// a state works once
	rec = httptest.NewRecorder()
	a.Callback(rec, httptest.NewRequest("GET", "/oauth/google/callback?state="+state+"&code=c", nil))
	if !strings.Contains(rec.Body.String(), "run out") {
		t.Fatal("state reused")
	}
	var sealed string
	meta.DB().QueryRow(`SELECT refresh_sealed FROM gsc_connections WHERE project_id = 1`).Scan(&sealed)
	if sealed != "sealed:rt_secret" {
		t.Fatalf("token not sealed: %q", sealed)
	}
	if c, out := do("GET", "/api/projects/1/search/connection", ""); c != 200 || out["connected"] != true || len(out["sites"].([]any)) != 1 {
		t.Fatalf("connection: %v", out)
	}
	if c, _ := do("GET", "/api/projects/1/search", ""); c != 409 {
		t.Fatalf("report with no site: %d", c)
	}
	if c, _ := do("PUT", "/api/projects/1/search/site", `{"site":"https://other.example/"}`); c != 400 {
		t.Fatalf("an unverified site was accepted: %d", c)
	}
	if c, _ := do("PUT", "/api/projects/1/search/site", `{"site":"sc-domain:shop.example"}`); c != 200 {
		t.Fatalf("pick site: %d", c)
	}
	c, out = do("GET", "/api/projects/1/search", "")
	if c != 200 {
		t.Fatalf("report: %d %v", c, out)
	}
	near := out["nearly_page_one"].([]any)
	skip := out["seen_but_skipped"].([]any)
	if len(near) != 1 || near[0].(map[string]any)["key"] != "coffee beans lagos" {
		t.Fatalf("nearly page one: %v", near)
	}
	if len(skip) != 1 || skip[0].(map[string]any)["key"] != "best espresso" {
		t.Fatalf("seen but skipped: %v", skip)
	}
	if c, _ := do("DELETE", "/api/projects/1/search/connection", ""); c != 200 {
		t.Fatal("disconnect")
	}
	if c, _ := do("GET", "/api/projects/1/search/connection", ""); c != 200 {
		t.Fatal("connection after disconnect")
	}
}
