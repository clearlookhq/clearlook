package scripts

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// The archive is complete: every version in published.json is there with its exact hash. CI runs
// this, so a missing or changed file fails the build before any site can lose its script.
func TestArchiveComplete(t *testing.T) {
	if err := Check(); err != nil {
		t.Fatal(err)
	}
}

func TestServesEveryVersion(t *testing.T) {
	m, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	h := Handler(m, nil)
	get := func(path string) (int, string, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Code, w.Body.String(), w.Header().Get("Cache-Control")
	}
	for v, list := range m {
		for name, sum := range list {
			code, body, cache := get("/s/" + v + "/" + name)
			if code != 200 || SRI([]byte(body)) != sum {
				t.Errorf("/s/%s/%s: %d, hash ok %v", v, name, code, SRI([]byte(body)) == sum)
			}
			want := "public, max-age=31536000, immutable"
			if name == "w.js" {
				want = "public, max-age=3600"
			}
			if cache != want {
				t.Errorf("/s/%s/%s cache: %q", v, name, cache)
			}
		}
	}
	latest := m.Latest()
	code, body, cache := get("/s/latest/w.js")
	if code != 200 || SRI([]byte(body)) != m[latest]["w.js"] || cache != "public, max-age=3600" {
		t.Errorf("latest: %d %q", code, cache)
	}
	if !strings.Contains(body, "/s/") || !strings.Contains(body, "r.js") {
		t.Error("latest w.js doesn't load a versioned r.js")
	}
	if _, body, _ := get("/s/latest/integrity.json"); !strings.Contains(body, `"version":"`+latest+`"`) {
		t.Errorf("latest integrity: %s", body)
	}
	for _, p := range []string{"/s/9.9.9/w.js", "/s/latest/r.js", "/s/0.1.0/../published.json", "/s/0.1.0/x.js", "/s/w.js"} {
		if code, _, _ := get(p); code != 404 {
			t.Errorf("%s: %d", p, code)
		}
	}
}

func TestLess(t *testing.T) {
	if !Less("0.9.0", "0.10.0") || Less("1.0.0", "0.10.0") || Less("0.2.0", "0.2.0") {
		t.Fatal("version order")
	}
}
