package diskguard

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestLevelsAndGate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	meta.DB().Exec(`INSERT INTO users (id, email, name, password_hash, is_instance_admin) VALUES (1, 'owner@example.test', 'Owner', 'x', 1), (2, 'member@example.test', 'M', 'x', 0)`)
	pct := uint64(50)
	var mails []string
	g := &Guard{DataDir: dir, Meta: meta.DB(), Statfs: func(string) (uint64, uint64, bool) { return pct, 100, true },
		Mail: func(_ context.Context, to []string, subject, _ string) error {
			mails = append(mails, strings.Join(to, ",")+": "+subject)
			return nil
		}}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	h := g.Gate(ok)
	post := func(path string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", path, strings.NewReader("{}")))
		return w.Code
	}
	steps := []struct {
		pct     uint64
		level   int
		mails   int
		capture int
	}{
		{50, LevelOK, 0, 204},
		{80, LevelWarn, 1, 204},
		{82, LevelWarn, 1, 204}, // no second email at the same level
		{78, LevelWarn, 1, 204}, // stays until 3 points under the mark
		{91, LevelCritical, 2, 204},
		{95, LevelBlock, 3, 429},
		{93, LevelBlock, 3, 429},    // still blocked at 93: down only under 92
		{91, LevelCritical, 3, 204}, // capture opens again; no email for going down
		{70, LevelOK, 3, 204},
		{81, LevelWarn, 4, 204}, // a new rise after recovering emails again
	}
	for i, s := range steps {
		pct = s.pct
		g.Check(ctx)
		if g.Level() != s.level || len(mails) != s.mails || post("/v1/b") != s.capture {
			t.Fatalf("step %d (%d%%): level %d mails %d capture %d; want %d %d %d", i, s.pct, g.Level(), len(mails), post("/v1/b"), s.level, s.mails, s.capture)
		}
	}
	if !strings.HasPrefix(mails[0], "owner@example.test:") || strings.Contains(strings.Join(mails, " "), "member@") {
		t.Fatalf("emails went to the wrong people: %v", mails)
	}

	// at 95% only capture is refused; the app, the API and GETs keep working
	pct = 96
	g.Check(ctx)
	for path, want := range map[string]int{"/v1/b": 429, "/v1/r": 429, "/v1/h": 429, "/api/12/envelope/": 429, "/api/12/store/": 429, "/api/projects/1/query": 204, "/api/auth/login": 204} {
		if got := post(path); got != want {
			t.Errorf("POST %s: %d, want %d", path, got, want)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("POST", "/v1/b", nil))
	if w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "disk_full") {
		t.Fatalf("429 without Retry-After or code: %v %s", w.Header(), w.Body.String())
	}
}

func TestLimits(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	meta, _, _ := tiny.OpenMeta(ctx, dir)
	defer meta.Close()
	os.MkdirAll(filepath.Join(dir, "replays"), 0o755)
	os.WriteFile(filepath.Join(dir, "replays", "r1"), make([]byte, 5000), 0o600)
	g := &Guard{DataDir: dir, Meta: meta.DB(), Statfs: func(string) (uint64, uint64, bool) { return 40, 100, true }}
	g.Check(ctx)
	w := httptest.NewRecorder()
	g.Limits(w, httptest.NewRequest("GET", "/api/instance/limits", nil))
	var out struct {
		Disk   map[string]any `json:"disk"`
		Stores []size         `json:"stores"`
		Marks  map[string]int `json:"marks"`
	}
	json.Unmarshal(w.Body.Bytes(), &out)
	if out.Disk["used_pct"].(float64) != 40 || out.Marks["block"] != 95 {
		t.Fatalf("limits: %s", w.Body.String())
	}
	found := false
	for _, s := range out.Stores {
		if s.Name == "replays" && s.Bytes == 5000 {
			found = true
		}
	}
	if !found {
		t.Fatalf("stores: %+v", out.Stores)
	}
}
