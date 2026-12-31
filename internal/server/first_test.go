package server

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func firstServer(t *testing.T) *Server {
	t.Helper()
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := meta.DB().Exec(q, args...); err != nil {
			t.Fatal(q, err)
		}
	}
	must(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	must(`INSERT INTO users (id, email, name) VALUES (1, 'a@x.com', '</script><b>A')`)
	must(`INSERT INTO sessions (id, user_id, method, last_seen_at, expires_at) VALUES (?, 1, 'password', ?, '2999-01-01T00:00:00Z')`, auth.Sha("tok"), time.Now().UTC().Format(time.RFC3339Nano))
	return &Server{Meta: meta, UI: fstest.MapFS{
		"index.html": {Data: []byte("<html><head></head><body></body></html>")},
		"pages.json": {Data: []byte(`{
			"index.html": {"file": "assets/index.js", "isEntry": true, "imports": ["_libs.js"], "css": ["assets/index.css"]},
			"_libs.js": {"file": "assets/libs.js"},
			"_shared.js": {"file": "assets/shared.js", "imports": ["_libs.js"]},
			"_Auth-x1.js": {"file": "assets/Auth-x1.js", "imports": ["index.html"]},
			"pages/Web.tsx": {"file": "assets/Web.js", "imports": ["index.html", "_shared.js"], "css": ["assets/Web.css"]}}`)},
	}}
}

func TestFirstAnswer(t *testing.T) {
	s := firstServer(t)
	get := func(path, cookie string) (string, string) {
		r := httptest.NewRequest("GET", path, nil)
		if cookie != "" {
			r.Header.Set("Cookie", auth.Cookie+"="+cookie)
		}
		w := httptest.NewRecorder()
		s.ui().ServeHTTP(w, r)
		return w.Body.String(), w.Header().Get("Cache-Control")
	}

	in, cache := get("/p/1/web", "tok")
	if cache != "no-store" {
		t.Errorf("a page that names someone may be kept: %q", cache)
	}
	for _, f := range []string{"assets/Web.js", "assets/shared.js", "assets/Web.css"} {
		if !strings.Contains(in, `href="/`+f+`"`) {
			t.Errorf("%s is not asked for early", f)
		}
	}
	if strings.Contains(in, "libs.js") || strings.Contains(in, "index.js") {
		t.Error("the app's own files are asked for twice")
	}
	_, rest, _ := strings.Cut(in, `id="first">`)
	data, _, _ := strings.Cut(rest, "</script>")
	var got struct {
		Boot struct{ Setup any }
		Me   struct{ User struct{ Email, Name string } }
	}
	if err := json.Unmarshal([]byte(data), &got); err != nil || got.Me.User.Email != "a@x.com" || got.Me.User.Name != "</script><b>A" {
		t.Errorf("%v %+v in %q", err, got, data)
	}

	out, cache := get("/signup", "")
	if !strings.Contains(out, `"me":"out"`) || !strings.Contains(out, "assets/Auth-x1.js") || cache != "no-cache" {
		t.Errorf("signed out: %q %s", cache, out)
	}
	// pages for people who are not signed in here never carry who is
	for _, p := range []string{"/share/abc", "/client/abc", "/legal/terms", "/install/abc"} {
		if b, _ := get(p, "tok"); strings.Contains(b, "a@x.com") || strings.Contains(b, `id="first"`) {
			t.Errorf("%s says who is signed in", p)
		}
	}
}

// the list here and the app's own (App.tsx) name the same pages
func TestPageFilesMatchTheApp(t *testing.T) {
	app, err := os.ReadFile(filepath.Join("..", "..", "apps", "app", "web", "App.tsx"))
	if err != nil {
		t.Skip("no app source here")
	}
	_, nav, _ := strings.Cut(string(app), "export const NAV = [")
	nav, _, _ = strings.Cut(nav, "] as const")
	var ids []string
	for _, l := range strings.Split(strings.ReplaceAll(nav, `"`, "'"), "\n") {
		if _, r, ok := strings.Cut(l, "id: '"); ok {
			id, _, _ := strings.Cut(r, "'")
			ids = append(ids, id)
			if pageFiles[id] == "" {
				t.Errorf("section %q has no page in first.go", id)
			}
		}
	}
	for id, f := range pageFiles {
		if _, err := os.Stat(filepath.Join("..", "..", "apps", "app", "web", "pages", f+".tsx")); err != nil {
			t.Errorf("%s: %v", id, err)
		}
		if !slices.Contains(ids, id) && id != "settings" && id != "connect" {
			t.Errorf("%q is not a section of the app", id)
		}
	}
}
