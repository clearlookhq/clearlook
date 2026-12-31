package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// DL-38: platform links guard finds the app from its code, sends the new build's screens, and
// fails (exit 1) when the server says live links lose their screen; on GitHub it writes the
// summary table and an ::error line
func TestLinksGuard(t *testing.T) {
	dir := t.TempDir()
	write := func(p, s string) {
		os.MkdirAll(filepath.Dir(filepath.Join(dir, p)), 0o755)
		os.WriteFile(filepath.Join(dir, p), []byte(s), 0o644)
	}
	write("pubspec.yaml", "name: tandem\ndependencies:\n  flutter:\n    sdk: flutter\n  go_router: ^14.0.0\n")
	write("android/app/build.gradle", "android {\n  defaultConfig {\n    applicationId \"com.tandem.shop\"\n  }\n}\n")
	write("android/app/src/main/AndroidManifest.xml", `<manifest xmlns:android="http://schemas.android.com/apk/res/android"><application><activity android:name=".MainActivity"/></application></manifest>`)
	write("lib/router.dart", "final r = GoRouter(routes: [\n  GoRoute(path: '/', builder: (c, s) => Home(), routes: [\n    GoRoute(path: 'item/:id', builder: (c, s) => Item()),\n  ]),\n]);\n")

	var sent struct {
		Source string `json:"source"`
		Routes []struct {
			Path string `json:"path"`
		} `json:"routes"`
		Allow []string `json:"allow"`
	}
	ok := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer key_test" {
			w.WriteHeader(401)
			return
		}
		switch r.Method + " " + r.URL.Path {
		case "GET /api/projects/7/link-apps":
			w.Write([]byte(`{"apps":[{"id":"app_other","name":"Other","android_package":"com.other"},{"id":"app_shop","name":"Tandem Shop","android_package":"com.tandem.shop"}]}`))
		case "POST /api/projects/7/link-apps/app_shop/routes/check":
			json.NewDecoder(r.Body).Decode(&sent)
			msg := "This release removes /product/:id, used by 340 live links with 2,100 taps last week. Keep the screen, or move the links to /item/:id: platform links move /product/:id /item/:id."
			json.NewEncoder(w).Encode(map[string]any{"ok": ok, "app": "Tandem Shop", "checked_links": 412, "saved_map": true, "message": msg, "added": []string{"/item/:id"},
				"removed": []map[string]any{{"route": "/product/:id", "file": "lib/router.dart:12", "links": 340, "taps_7d": 2100, "move_to": "/item/:id", "allowed": ok, "message": msg,
					"examples": []map[string]any{{"short_url": "https://go.tandem.test/a1", "path": "/product/42", "taps_7d": 900}}}}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	summary := filepath.Join(t.TempDir(), "summary.md")
	t.Setenv("CLEARLOOK_API_KEY", "key_test")
	t.Setenv("CLEARLOOK_PROJECT", "7")
	t.Setenv("CLEARLOOK_HOST", srv.URL)
	t.Setenv("CLEARLOOK_APP", "")
	t.Setenv("GITHUB_ACTIONS", "true")
	t.Setenv("GITHUB_STEP_SUMMARY", summary)

	out := captureStdout(t, func() {
		if err := linksGuard([]string{"--dir", dir}, "test"); !ErrFailed(err) {
			t.Fatalf("want a failed check, got %v", err)
		}
	})
	if sent.Source != "go_router" || len(sent.Routes) != 2 || sent.Routes[1].Path != "/item/:id" {
		t.Fatalf("sent: %+v", sent)
	}
	for _, want := range []string{"Release guard: Tandem Shop, 2 screens (from go_router), 412 live links checked", "✗ /product/:id: 340 live links, 2,100 taps last week   was at lib/router.dart:12",
		"https://go.tandem.test/a1 opens /product/42 (900 taps)", "Failed: this build drops 1 screen that live links open. Keep it", "::error title=Release guard::This release removes /product/:id"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	b, _ := os.ReadFile(summary)
	if !strings.Contains(string(b), "| `/product/:id` | 340 | 2,100 | Keep the screen, or `platform links move /product/:id /item/:id` |") {
		t.Errorf("summary:\n%s", b)
	}

	// allowed: passes, and sends the allow list
	ok = true
	out = captureStdout(t, func() {
		if err := linksGuard([]string{"--dir", dir, "--allow", "/product/:id, /old"}, "test"); err != nil {
			t.Fatalf("allowed: %v", err)
		}
	})
	if strings.Join(sent.Allow, ",") != "/product/:id,/old" || !strings.Contains(out, "~ /product/:id") || !strings.Contains(out, "Passed. The only screens this build drops are the ones you allowed.") {
		t.Errorf("allow: %v\n%s", sent.Allow, out)
	}

	// a wrong key says where keys come from
	t.Setenv("CLEARLOOK_API_KEY", "nope")
	if err := linksGuard([]string{"--dir", dir}, "test"); err == nil || !strings.Contains(err.Error(), "Settings › API keys") {
		t.Errorf("bad key: %v", err)
	}
}

func captureStdout(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stdout
	os.Stdout = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	defer func() { os.Stdout = old }()
	f()
	w.Close()
	os.Stdout = old
	return <-done
}
