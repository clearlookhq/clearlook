package releases

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestGitHubHook(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	meta.DB().Exec(`INSERT INTO projects (id, name) VALUES (1, 'Shop')`)
	g := &GitHub{API: API{DB: meta.DB()}, BaseURL: "https://clearlook.test",
		Seal: func(s string) []byte { return []byte(s) }, Open: func(b []byte) (string, error) { return string(b), nil }}
	mux := http.NewServeMux()
	g.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/api/projects/1/github", nil))
	var conn struct{ WebhookURL, Secret string }
	json.Unmarshal(rec.Body.Bytes(), &struct {
		W *string `json:"webhook_url"`
		S *string `json:"secret"`
	}{&conn.WebhookURL, &conn.Secret})
	if !strings.HasPrefix(conn.Secret, "clgh_") {
		t.Fatalf("connect: %s", rec.Body.String())
	}
	path := strings.TrimPrefix(conn.WebhookURL, "https://clearlook.test")
	deliver := func(event, body, secret string) int {
		m := hmac.New(sha256.New, []byte(secret))
		m.Write([]byte(body))
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("X-GitHub-Event", event)
		req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(m.Sum(nil)))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	push := `{"ref":"refs/heads/main","repository":{"full_name":"acme/shop","default_branch":"main"},"head_commit":{"id":"a1b2c3d4e5f6","message":"Fix checkout\n\nmore","url":"https://github.com/acme/shop/commit/a1b2c3d","author":{"name":"Ada"}}}`
	if c := deliver("push", push, "wrong"); c != 401 {
		t.Fatalf("a bad signature: %d", c)
	}
	if c := deliver("push", push, conn.Secret); c != 200 {
		t.Fatalf("push: %d", c)
	}
	rel, ok := Get(ctx, meta.DB(), 1, "a1b2c3d")
	if !ok || rel.Status != "building" || rel.CommitMessage != "Fix checkout" || rel.Provider != "github" {
		t.Fatalf("after push: %+v", rel)
	}
	dep := `{"repository":{"full_name":"acme/shop","default_branch":"main"},"deployment":{"id":42,"sha":"a1b2c3d4e5f6","ref":"main","environment":"Production","creator":{"login":"ada"}},"deployment_status":{"state":"success","environment_url":"https://shop.example","updated_at":"2026-11-26T22:00:00Z"}}`
	if c := deliver("deployment_status", dep, conn.Secret); c != 200 {
		t.Fatalf("deployment: %d", c)
	}
	rel, _ = Get(ctx, meta.DB(), 1, "a1b2c3d")
	if rel.Status != "ready" || rel.Environment != "production" || rel.At != "2026-11-26T22:00:00Z" || rel.URL != "https://shop.example" {
		t.Fatalf("after deploy: %+v", rel)
	}
	// a late push leaves the ready release alone; other branches are ignored
	deliver("push", push, conn.Secret)
	deliver("push", strings.Replace(push, "refs/heads/main", "refs/heads/feature", 1), conn.Secret)
	rel, _ = Get(ctx, meta.DB(), 1, "a1b2c3d")
	if rel.Status != "ready" {
		t.Fatalf("a late push changed it: %+v", rel)
	}
	var n int
	meta.DB().QueryRow(`SELECT count(*) FROM releases WHERE project_id = 1`).Scan(&n)
	if n != 1 {
		t.Fatalf("releases: %d", n)
	}
}
