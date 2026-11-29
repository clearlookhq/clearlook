package admin

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

func (e *env_) get(path string) (int, string) {
	e.t.Helper()
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
	b, _ := io.ReadAll(w.Body)
	return w.Code, string(b)
}

func TestSetupByPrompt(t *testing.T) {
	e := setup(t)

	code, body := e.get("/SKILL.md")
	if code != 200 || !strings.Contains(body, "Server: https://stats.example.test") || strings.Contains(body, "{{") || strings.Contains(body, "## This project") {
		t.Fatalf("plain SKILL.md: %d\n%s", code, body)
	}
	for _, s := range skillNames {
		if c, b := e.get("/skills/" + s.Name + "/SKILL.md"); c != 200 || !strings.HasPrefix(b, "---\nname: clearlook-") || strings.Contains(b, "{{") {
			t.Errorf("skill %s: %d", s.Name, c)
		}
		if !strings.Contains(body, "/skills/"+s.Name+"/SKILL.md") {
			t.Errorf("SKILL.md does not list %s", s.Name)
		}
	}
	if c, b := e.get("/setup.md"); c != 200 || strings.Contains(b, "{{") || !strings.Contains(b, "https://stats.example.test/mcp") || !strings.Contains(b, "/skills/nextjs/SKILL.md") || !strings.Contains(b, "data-release") {
		t.Errorf("setup.md: %d\n%s", c, b)
	}
	if c, _ := e.get("/skills/../SKILL.md"); c == 200 {
		t.Error("path outside the list served")
	}
	if c, b := e.get("/llms.txt"); c != 200 || !strings.Contains(b, "/skills/nextjs/SKILL.md") {
		t.Fatalf("llms.txt: %d %s", c, b)
	}

	// a viewer cannot make a code; an editor (the admin here) can
	if c, _ := e.do("POST", "/api/projects/1/setup-code", 3, "", map[string]any{}); c != 403 {
		t.Fatalf("viewer made a code: %d", c)
	}
	c, out := e.do("POST", "/api/projects/1/setup-code", 2, "", map[string]any{})
	sc, _ := out["code"].(string)
	if c != 200 || len(sc) != 7 || sc[4] != '-' || !strings.HasSuffix(out["prompt"].(string), "/setup.md?code="+sc) {
		t.Fatalf("setup code: %d %v", c, out)
	}

	_, body = e.get("/SKILL.md?code=" + strings.ToLower(strings.Replace(sc, "-", "", 1)))
	if !strings.Contains(body, "**Site**") || !strings.Contains(body, "data-key=\"pk_") || !strings.Contains(body, "/api/install/") {
		t.Fatalf("code page:\n%s", body)
	}

	// expired codes say so and give no key
	e.api.db().Exec(`UPDATE setup_codes SET expires_at = '2000-01-01T00:00:00Z'`)
	if _, body = e.get("/SKILL.md?code=" + sc); !strings.Contains(body, "expired") || strings.Contains(body, "Write key: `pk_") {
		t.Fatalf("expired code:\n%s", body)
	}

	// guessing stops after 20 misses from one address
	for i := 0; i < badCodesPerIP; i++ {
		e.get("/SKILL.md?code=AAAA-AA")
	}
	if !codeBlocked("192.0.2.1", false) {
		t.Fatal("guessing not limited")
	}

	// the AI switch turns it all off
	e.api.AIEnabled = func(context.Context) bool { return false }
	for _, p := range []string{"/SKILL.md", "/skills/nextjs/SKILL.md", "/llms.txt"} {
		if c, _ := e.get(p); c != 404 {
			t.Errorf("%s with AI off: %d", p, c)
		}
	}
}
