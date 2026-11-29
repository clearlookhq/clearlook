package vercel

import (
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func sign(secret, body string) string {
	m := hmac.New(sha1.New, []byte(secret))
	m.Write([]byte(body))
	return hex.EncodeToString(m.Sum(nil))
}

func TestWebhook(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (name, slug) VALUES ('T', 't')`)
	db.Exec(`INSERT INTO projects (organisation_id, name) VALUES (1, 'Shop')`)
	db.Exec(`INSERT INTO vercel_installations (configuration_id, user_id, organisation_id, token_sealed, created_at) VALUES ('icfg_1', 1, 1, x'00', ?)`, now())
	db.Exec(`INSERT INTO vercel_links (configuration_id, vercel_project_id, vercel_project, project_id, created_at) VALUES ('icfg_1', 'prj_v', 'shop', 1, ?)`, now())
	a := &API{DB: db, ClientID: "id", ClientSecret: "secret"}
	mux := http.NewServeMux()
	a.Mount(mux, func(h http.HandlerFunc) http.HandlerFunc { return h })
	post := func(body, sig string) int {
		req := httptest.NewRequest("POST", "/api/integrations/vercel/webhook", strings.NewReader(body))
		req.Header.Set("x-vercel-signature", sig)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code
	}
	ev := func(id, typ string, at time.Time) string {
		return fmt.Sprintf(`{"id":%q,"type":%q,"createdAt":%d,"payload":{"target":"production","project":{"id":"prj_v"},"deployment":{"id":"dpl_1","url":"shop-abc.vercel.app","meta":{"githubCommitSha":"a1b2c3d4e5f6","githubCommitMessage":"new signup form\nmore","githubCommitRef":"main","githubCommitAuthorName":"Ada <ada@example.com>"}}}}`, id, typ, at.UnixMilli())
	}
	good := ev("evt_1", "deployment.succeeded", time.Now())
	if c := post(good, "deadbeef"); c != 401 {
		t.Fatalf("a bad signature: %d", c)
	}
	if c := post(ev("evt_0", "deployment.succeeded", time.Now().Add(-10*time.Minute)), sign("secret", ev("evt_0", "deployment.succeeded", time.Now().Add(-10*time.Minute)))); c != 400 {
		t.Fatalf("a stale event: %d", c)
	}
	if c := post(good, sign("secret", good)); c != 200 {
		t.Fatalf("a good event: %d", c)
	}
	var version, env, provider, status, author, msg, url string
	if err := db.QueryRow(`SELECT version, environment, provider, status, coalesce(author,''), coalesce(commit_message,''), coalesce(url,'') FROM releases WHERE project_id = 1`).Scan(&version, &env, &provider, &status, &author, &msg, &url); err != nil {
		t.Fatal(err)
	}
	if version != "a1b2c3d" || env != "production" || provider != "vercel" || status != "ready" || strings.Contains(author, "@") || msg != "new signup form" || url != "https://shop-abc.vercel.app" {
		t.Fatalf("release: %s %s %s %s %q %q %s", version, env, provider, status, author, msg, url)
	}
	// a replay is a no-op
	if c := post(good, sign("secret", good)); c != 200 {
		t.Fatalf("replay: %d", c)
	}
	var n int
	db.QueryRow(`SELECT count(*) FROM releases WHERE project_id = 1`).Scan(&n)
	if n != 1 {
		t.Fatalf("releases after replay: %d", n)
	}
	// removing the integration drops its links
	rm := fmt.Sprintf(`{"id":"evt_2","type":"integration-configuration.removed","createdAt":%d,"payload":{"configuration":{"id":"icfg_1"}}}`, time.Now().UnixMilli())
	if c := post(rm, sign("secret", rm)); c != 200 {
		t.Fatalf("removed: %d", c)
	}
	db.QueryRow(`SELECT count(*) FROM vercel_links`).Scan(&n)
	if n != 0 {
		t.Fatalf("links left: %d", n)
	}
}

// drains: a log drain Vercel accepts is kept with its secret and carries the write key; a trace
// drain Vercel refuses comes back in Vercel's words, and nothing is kept for it.
func TestDrains(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (name, slug) VALUES ('T', 't')`)
	db.Exec(`INSERT INTO projects (organisation_id, name) VALUES (1, 'Shop')`)
	db.Exec(`INSERT INTO vercel_links (configuration_id, vercel_project_id, vercel_project, project_id, created_at) VALUES ('icfg_1', 'prj_v', 'shop', 1, ?)`, now())
	var seen []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 4096)
		n, _ := r.Body.Read(b)
		seen = append(seen, r.Method+" "+r.URL.String()+" "+r.Header.Get("Authorization")+" "+string(b[:n]))
		if strings.Contains(string(b[:n]), `"trace"`) {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"code":"bad_request","message":"Invalid delivery type"}}`))
			return
		}
		w.Write([]byte(`{"id":"drn_logs1","status":"enabled"}`))
	}))
	defer fake.Close()
	a := &API{DB: db, BaseURL: "https://app.example", Vercel: fake.URL}
	r := httptest.NewRequest("POST", "/", nil)
	out := a.drains(r, "tok", "team_1", "icfg_1", "prj_v", "shop", "pk_live_k", 1, true, true)
	if out["logs"] != "on" || !strings.Contains(out["traces"], "Invalid delivery type") {
		t.Fatalf("out %v", out)
	}
	all := strings.Join(seen, "\n")
	for _, want := range []string{"/v1/drains?teamId=team_1", "Bearer tok", `"endpoint":"https://app.example/v1/logs"`, `"Authorization":"Bearer pk_live_k"`, `"projectIds":["prj_v"]`, `"log":{"version":"v1"}`} {
		if !strings.Contains(all, want) {
			t.Errorf("request lacks %s:\n%s", want, all)
		}
	}
	var logID, traceID, secret string
	db.QueryRow(`SELECT log_drain_id, trace_drain_id, drain_secret FROM vercel_links WHERE vercel_project_id = 'prj_v'`).Scan(&logID, &traceID, &secret)
	if logID != "drn_logs1" || traceID != "" || len(secret) != 48 || !strings.Contains(all, `"secret":"`+secret+`"`) {
		t.Fatalf("kept %q %q %q", logID, traceID, secret)
	}
}

// Clearlook Logs: the drains-only integration answers on its own paths with its own secret, and
// linking makes drains without touching the project's environment variables.
func TestLogsIntegration(t *testing.T) {
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (name, slug) VALUES ('T', 't')`)
	db.Exec(`INSERT INTO projects (organisation_id, name) VALUES (1, 'Shop')`)
	db.Exec(`INSERT INTO users (email, name) VALUES ('a@t.test', 'A')`)
	var owner int64
	db.QueryRow(`SELECT id FROM roles WHERE name = 'owner' AND organisation_id IS NULL`).Scan(&owner)
	db.Exec(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (1, 1, ?)`, owner)
	db.Exec(`INSERT INTO vercel_installations (configuration_id, user_id, organisation_id, token_sealed, created_at) VALUES ('icfg_logs', 1, 1, x'746f6b', ?)`, now())
	var seen []string
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		w.Write([]byte(`{"id":"drn_1","status":"enabled"}`))
	}))
	defer fake.Close()
	app := http.NewServeMux()
	app.HandleFunc("GET /api/projects/1/connect", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{"key":"pk_live_k"}`)) })
	a := &API{DB: db, ClientID: "lid", ClientSecret: "logs-secret", Slug: "vercel-logs", Logs: true, BaseURL: "https://app.example", Vercel: fake.URL, App: app,
		Open: func(b []byte) (string, error) { return string(b), nil }, Who: func(*http.Request) int64 { return 1 }}
	mux := http.NewServeMux()
	a.Mount(mux, func(h http.HandlerFunc) http.HandlerFunc { return h })
	call := func(path, body, sig string) (int, string) {
		req := httptest.NewRequest("POST", path, strings.NewReader(body))
		req.Header.Set("x-vercel-signature", sig)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	rm := fmt.Sprintf(`{"id":"evt_9","type":"deployment.created","createdAt":%d,"payload":{}}`, time.Now().UnixMilli())
	if c, _ := call("/api/integrations/vercel-logs/webhook", rm, sign("secret", rm)); c != 401 {
		t.Errorf("the main integration's secret was taken: %d", c)
	}
	if c, _ := call("/api/integrations/vercel-logs/webhook", rm, sign("logs-secret", rm)); c != 200 {
		t.Errorf("its own secret: %d", c)
	}
	if c, _ := call("/api/integrations/vercel/webhook", rm, sign("logs-secret", rm)); c != 404 {
		t.Errorf("the main path answered for the logs integration: %d", c)
	}
	if c, b := call("/api/integrations/vercel-logs/links", `{"configuration_id":"icfg_logs","links":[{"vercel_project_id":"prj_v","vercel_project":"shop","project_id":1}]}`, ""); c != 400 {
		t.Errorf("linking with neither logs nor traces: %d %s", c, b)
	}
	c, b := call("/api/integrations/vercel-logs/links", `{"configuration_id":"icfg_logs","links":[{"vercel_project_id":"prj_v","vercel_project":"shop","project_id":1}],"logs":true,"traces":true}`, "")
	if c != 200 || !strings.Contains(b, `"logs":"on"`) || !strings.Contains(b, `"traces":"on"`) {
		t.Fatalf("link: %d %s", c, b)
	}
	all := strings.Join(seen, "\n")
	if strings.Contains(all, "/env") || !strings.Contains(all, "POST /v1/drains") {
		t.Errorf("calls to Vercel:\n%s", all)
	}
}
