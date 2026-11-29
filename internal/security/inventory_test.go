package security

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

type invEnv struct {
	t     *testing.T
	s     *Service
	ev    *tiny.Events
	mux   *http.ServeMux
	n     int
	pages []string
}

func newInv(t *testing.T) *invEnv {
	ctx := context.Background()
	dir := t.TempDir()
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "events"), 0o755)
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev.Close(); meta.Close() })
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name, settings) VALUES (1, 1, 'Shop', '{"site_url":"https://shop.example.com"}')`)
	db.Exec(`INSERT INTO users (id, email, name, password_hash) VALUES (5, 'ada@example.test', 'Ada', 'x')`)
	e := &invEnv{t: t, ev: ev}
	e.s = &Service{DB: db, Events: ev.DB(), Checker: &Checker{AllowLocal: true}, UserID: func(*http.Request) int64 { return 5 }}
	e.s.Notice = func(_ context.Context, _ int64, _, _, title, _ string) { e.pages = append(e.pages, title) }
	e.mux = http.NewServeMux()
	e.s.Mount(e.mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	return e
}

func (e *invEnv) call(method, path string, body any) (int, map[string]any) {
	var b bytes.Buffer
	if body != nil {
		json.NewEncoder(&b).Encode(body)
	}
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, httptest.NewRequest(method, path, &b))
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

// send stores one $script_inventory event received now, and runs the processor
func (e *invEnv) send(path string, scripts []map[string]any, connect ...string) {
	e.t.Helper()
	e.n++
	now := time.Now().UnixMilli()
	props := map[string]any{"$pathname": path, "scripts": scripts, "frames": []string{}, "connect": connect}
	_, err := e.ev.Append(context.Background(), fmt.Sprintf("b%d", e.n), store.Scope{ProjectID: 1, Environment: "production"}, []store.Event{{
		ID: fmt.Sprintf("00000000-0000-0000-0000-%012d", e.n), Event: "$script_inventory", Timestamp: now, ReceivedAt: now, DeviceID: "d", TsStatus: "ok",
		TrackingMode: "consent_free", IsBot: true, Properties: props}})
	if err != nil {
		e.t.Fatal(err)
	}
	e.s.ProcessInventory(context.Background())
}

func (e *invEnv) alerts() []string {
	_, out := e.call("GET", "/api/projects/1/security/scripts", nil)
	var kinds []string
	for _, a := range out["alerts"].([]any) {
		m := a.(map[string]any)
		kinds = append(kinds, m["kind"].(string)+"@"+m["group"].(string))
	}
	return kinds
}

func TestInventory(t *testing.T) {
	e := newInv(t)
	// off: nothing is recorded
	e.send("/", []map[string]any{{"u": "https://cdn.example.com/app.js"}})
	if _, out := e.call("GET", "/api/projects/1/security/scripts", nil); len(out["scripts"].([]any)) != 0 || out["on"] != false {
		t.Fatalf("recorded while off: %v", out)
	}

	_, out := e.call("PATCH", "/api/projects/1/security/scripts", map[string]any{"on": true})
	if out["on"] != true || out["learning_until"] == nil {
		t.Fatalf("switch: %v", out)
	}
	if code, _ := e.call("PUT", "/api/projects/1/security/scripts/groups", []map[string]any{{"name": "Checkout", "pattern": "checkout"}}); code != 400 {
		t.Fatalf("a pattern without / accepted: %d", code)
	}
	e.call("PUT", "/api/projects/1/security/scripts/groups", []map[string]any{{"name": "Checkout", "pattern": "/checkout/*", "payment": true}})

	// learning: the site's existing scripts are recorded without alerts
	e.send("/", []map[string]any{{"u": "https://cdn.example.com/app.js", "i": 1}, {"h": strings.Repeat("a", 64)}, {"u": "chrome-extension://abc/x.js"}}, "https://api.example.com")
	e.send("/checkout/pay", []map[string]any{{"u": "https://js.stripe.com/v3/"}})
	if a := e.alerts(); len(a) != 0 {
		t.Fatalf("alerts while learning: %v", a)
	}
	_, out = e.call("GET", "/api/projects/1/security/scripts", nil)
	var urls []string
	for _, s := range out["scripts"].([]any) {
		urls = append(urls, s.(map[string]any)["group"].(string)+":"+s.(map[string]any)["url"].(string))
	}
	got := strings.Join(urls, " ")
	if strings.Contains(got, "extension") || !strings.Contains(got, "All pages:https://cdn.example.com/app.js") || !strings.Contains(got, "Checkout:https://js.stripe.com/v3/") || !strings.Contains(got, "All pages:https://api.example.com") {
		t.Fatalf("inventory: %s", got)
	}

	// after learning: a new origin on checkout pages someone; on other pages it waits; http always alerts
	e.s.DB.Exec(`UPDATE projects SET settings = json_set(settings, '$.script_inventory.since', ?)`, stamp(time.Now().Add(-25*time.Hour)))
	e.send("/checkout/pay", []map[string]any{{"u": "https://js.stripe.com/v3/"}, {"u": "https://evil.example/skim.js"}})
	e.send("/blog", []map[string]any{{"u": "https://cdn.example.com/app.js"}, {"u": "https://widget.example/chat.js"}, {"u": "http://old.example/x.js"}}, "https://api.example.com", "https://collector.example")
	a := strings.Join(e.alerts(), " ")
	for _, want := range []string{"new_origin@Checkout", "new_origin@All pages", "http_script@All pages", "new_connect@All pages"} {
		if !strings.Contains(a, want) {
			t.Fatalf("missing %s in %s", want, a)
		}
	}
	if len(e.pages) != 1 || !strings.Contains(e.pages[0], "Checkout") {
		t.Fatalf("only the checkout alert should page: %v", e.pages)
	}
	// a script already known (same origin, new path) is not a new origin
	before := len(e.alerts())
	e.send("/blog", []map[string]any{{"u": "https://cdn.example.com/other.js"}})
	if len(e.alerts()) != before {
		t.Fatal("a known origin raised an alert")
	}
}

func TestApprovalAndHashChange(t *testing.T) {
	e := newInv(t)
	body := "console.log(1)"
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) }))
	defer srv.Close()
	e.s.Checker.TLS = srv.Client().Transport.(*http.Transport).TLSClientConfig // trust the test server
	e.call("PATCH", "/api/projects/1/security/scripts", map[string]any{"on": true})
	e.send("/", []map[string]any{{"u": srv.URL + "/app.js"}})
	e.s.Refetch(context.Background())

	_, out := e.call("GET", "/api/projects/1/security/scripts", nil)
	sc := out["scripts"].([]any)[0].(map[string]any)
	if len(sc["sha256"].(string)) != 64 {
		t.Fatalf("not hashed: %v", sc)
	}
	id := int(sc["id"].(float64))
	if code, _ := e.call("POST", fmt.Sprintf("/api/projects/1/security/scripts/%d/approve", id), map[string]any{"justification": "short"}); code != 400 {
		t.Fatalf("a short justification accepted: %d", code)
	}
	if code, _ := e.call("POST", fmt.Sprintf("/api/projects/1/security/scripts/%d/approve", id), map[string]any{"justification": "Our own app bundle"}); code != 200 {
		t.Fatalf("approve: %d", code)
	}
	// the file changes: an approved script with a new hash alerts
	body = "console.log('skimmed')"
	e.s.DB.Exec(`UPDATE scripts SET fetched_at = '2000-01-01T00:00:00Z'`)
	e.s.Refetch(context.Background())
	if a := strings.Join(e.alerts(), " "); !strings.Contains(a, "hash_changed") {
		t.Fatalf("no hash alert: %s", a)
	}
	// resolve it; then mark the origin as versioned: a further change does not alert
	_, out = e.call("GET", "/api/projects/1/security/scripts", nil)
	aid := int(out["alerts"].([]any)[0].(map[string]any)["id"].(float64))
	if code, _ := e.call("POST", fmt.Sprintf("/api/projects/1/security/scripts/alerts/%d/resolve", aid), map[string]any{"resolution": "Deploy of 24 Nov"}); code != 200 {
		t.Fatalf("resolve: %d", code)
	}
	e.call("POST", "/api/projects/1/security/scripts/origins", map[string]any{"origin": srv.URL, "versioned": true})
	body = "console.log(3)"
	e.s.DB.Exec(`UPDATE scripts SET fetched_at = '2000-01-01T00:00:00Z'`)
	e.s.Refetch(context.Background())
	if a := e.alerts(); len(a) != 0 {
		t.Fatalf("a versioned origin alerted: %v", a)
	}

	// the evidence export lists the script with its approver and the resolved alert
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/projects/1/security/scripts/export.csv", nil))
	csv := w.Body.String()
	if !strings.Contains(csv, "Our own app bundle") || !strings.Contains(csv, "Ada") || !strings.Contains(csv, "Deploy of 24 Nov") || !strings.Contains(csv, "does not replace") {
		t.Fatalf("export:\n%s", csv)
	}
}
