package insights

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/migrate"
	_ "modernc.org/sqlite"
)

func setup(t *testing.T) (*API, *http.ServeMux) {
	db, err := sql.Open("sqlite", "file:"+t.TempDir()+"/m.db?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	if _, err := migrate.Run(context.Background(), db, "sqlite"); err != nil {
		t.Fatal(err)
	}
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name, timezone) VALUES (1, 1, 'acme.dev', 'Europe/London'), (2, 1, 'other', 'UTC')`)
	db.Exec(`INSERT INTO users (id, email, name) VALUES (7, 'ada@example.test', 'Ada')`)
	a := &API{DB: db, BaseURL: "https://stats.example.test", Who: func(*http.Request) int64 { return 7 }}
	mux := http.NewServeMux()
	rank := map[string]int{"viewer": 1, "editor": 2, "admin": 3}
	a.Mount(mux, func(need string, h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if rank[r.Header.Get("X-Role")] < rank[need] {
				send(w, 403, problem("forbidden", "no"))
				return
			}
			h(w, r)
		}
	})
	return a, mux
}

func call(t *testing.T, mux *http.ServeMux, role, method, path string, body any) (int, map[string]any) {
	t.Helper()
	var rd *strings.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = strings.NewReader(string(b))
	} else {
		rd = strings.NewReader("")
	}
	req := httptest.NewRequest(method, path, rd)
	req.Header.Set("X-Role", role)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	out := map[string]any{}
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func TestInsightsAndDashboards(t *testing.T) {
	_, mux := setup(t)
	code, d := call(t, mux, "editor", "POST", "/api/projects/1/dashboards", map[string]any{"name": "  Growth  "})
	if code != 200 {
		t.Fatalf("create dashboard: %d %v", code, d)
	}
	did := int(d["id"].(float64))
	code, ins := call(t, mux, "editor", "POST", "/api/projects/1/insights", map[string]any{"name": "Signups", "kind": "trends", "def": map[string]any{"preset": "7d"}, "dashboard_id": did})
	if code != 200 {
		t.Fatalf("create insight: %d %v", code, ins)
	}
	iid := int(ins["id"].(float64))
	if c, _ := call(t, mux, "editor", "POST", "/api/projects/1/insights", map[string]any{"name": "x", "kind": "sql", "def": map[string]any{}}); c != 400 {
		t.Fatal("unknown kind must be refused")
	}
	if c, _ := call(t, mux, "editor", "POST", "/api/projects/1/insights", map[string]any{"name": "x", "kind": "trends", "def": map[string]any{}, "dashboard_id": 999}); c != 404 {
		t.Fatal("missing dashboard must roll back with 404")
	}
	if c, _ := call(t, mux, "viewer", "POST", "/api/projects/1/insights", map[string]any{"name": "x", "kind": "trends", "def": map[string]any{}}); c != 403 {
		t.Fatal("viewer must not create")
	}
	_, list := call(t, mux, "viewer", "GET", "/api/projects/1/insights", nil)
	items := list["insights"].([]any)
	if len(items) != 1 {
		t.Fatalf("insights: %v (the 404 one must have rolled back)", items)
	}
	first := items[0].(map[string]any)
	if first["dashboards"].([]any)[0] != "Growth" || first["def"].(map[string]any)["preset"] != "7d" {
		t.Fatalf("insight row: %v", first)
	}
	// edit, then the dashboard shows it with its tile
	if c, _ := call(t, mux, "editor", "PATCH", "/api/projects/1/insights/"+itoa(iid), map[string]any{"name": "Sign ups"}); c != 200 {
		t.Fatal("patch insight")
	}
	_, dash := call(t, mux, "viewer", "GET", "/api/projects/1/dashboards/"+itoa(did), nil)
	if dash["name"] != "Growth" || dash["owner"] != "Ada" || len(dash["layout"].([]any)) != 1 || dash["insights"].([]any)[0].(map[string]any)["name"] != "Sign ups" {
		t.Fatalf("dashboard: %v", dash)
	}
	// layout, tags, filters, timezone
	c, e := call(t, mux, "editor", "PATCH", "/api/projects/1/dashboards/"+itoa(did), map[string]any{
		"layout":   []any{map[string]any{"type": "heading", "text": "Top"}, map[string]any{"type": "insight", "insight_id": iid, "w": 2, "preset": "30d"}},
		"tags":     []any{"growth", " growth ", "", "kpi"},
		"filters":  map[string]any{"preset": "30d"},
		"timezone": "America/New_York", "certified": true,
	})
	if c != 200 {
		t.Fatalf("patch dashboard: %d %v", c, e)
	}
	_, dash = call(t, mux, "viewer", "GET", "/api/projects/1/dashboards/"+itoa(did), nil)
	lay := dash["layout"].([]any)
	if len(lay) != 2 || lay[0].(map[string]any)["w"].(float64) != 3 || dash["timezone"] != "America/New_York" || len(dash["tags"].([]any)) != 2 || dash["certified"] != true {
		t.Fatalf("after patch: %v", dash)
	}
	for _, bad := range []map[string]any{
		{"layout": []any{map[string]any{"type": "chart"}}},
		{"filters": map[string]any{"preset": "5y"}},
		{"timezone": "Mars/Base"},
		{"name": "  "},
	} {
		if c, _ := call(t, mux, "editor", "PATCH", "/api/projects/1/dashboards/"+itoa(did), bad); c != 400 {
			t.Fatalf("bad patch %v gave %d", bad, c)
		}
	}
	// tiles: add one; another project cannot see this dashboard
	if c, tl := call(t, mux, "editor", "POST", "/api/projects/1/dashboards/"+itoa(did)+"/tiles", map[string]any{"type": "text", "text": "note"}); c != 200 || tl["tile"].(map[string]any)["id"] == "" {
		t.Fatalf("add tile: %d %v", c, tl)
	}
	if c, _ := call(t, mux, "viewer", "GET", "/api/projects/2/dashboards/"+itoa(did), nil); c != 404 {
		t.Fatal("other project must not see it")
	}
	// soft delete keeps the insight for the tile, with who did it
	call(t, mux, "editor", "DELETE", "/api/projects/1/insights/"+itoa(iid), nil)
	_, dash = call(t, mux, "viewer", "GET", "/api/projects/1/dashboards/"+itoa(did), nil)
	gone := dash["insights"].([]any)[0].(map[string]any)
	if gone["deleted_at"] == nil || gone["deleted_by"] != "Ada" {
		t.Fatalf("deleted insight: %v", gone)
	}
	if c, _ := call(t, mux, "editor", "DELETE", "/api/projects/1/insights/"+itoa(iid), nil); c != 404 {
		t.Fatal("second delete must 404")
	}
	call(t, mux, "editor", "DELETE", "/api/projects/1/dashboards/"+itoa(did), nil)
	_, dl := call(t, mux, "viewer", "GET", "/api/projects/1/dashboards", nil)
	if len(dl["dashboards"].([]any)) != 0 {
		t.Fatal("deleted dashboard still listed")
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestTemplates(t *testing.T) {
	a, mux := setup(t)
	_, l := call(t, mux, "viewer", "GET", "/api/projects/1/dashboard-templates", nil)
	ts := l["templates"].([]any)
	if len(ts) != 7 || ts[0].(map[string]any)["id"] != "product-overview" {
		t.Fatalf("templates: %d first %v", len(ts), ts[0])
	}
	if c, e := call(t, mux, "editor", "POST", "/api/projects/1/dashboards/from-template", map[string]any{"template": "activation", "mapping": map[string]any{"signup": "signed_up"}}); c != 400 || e["field"] != "setup" {
		t.Fatalf("missing mapping: %d %v", c, e)
	}
	c, d := call(t, mux, "editor", "POST", "/api/projects/1/dashboards/from-template", map[string]any{"template": "activation", "mapping": map[string]any{"signup": `signed "up"`, "setup": "project_created", "activated": "insight_created"}})
	if c != 200 {
		t.Fatalf("from template: %d %v", c, d)
	}
	_, dash := call(t, mux, "viewer", "GET", "/api/projects/1/dashboards/"+itoa(int(d["id"].(float64))), nil)
	if dash["template"] != "activation" || len(dash["insights"].([]any)) != 3 || len(dash["layout"].([]any)) != 4 {
		t.Fatalf("template dashboard: %v", dash)
	}
	var spec string
	a.DB.QueryRow(`SELECT query_spec FROM insights WHERE name = 'Sign up to activation'`).Scan(&spec)
	if !strings.Contains(spec, `signed \"up\"`) || strings.Contains(spec, "{{") {
		t.Fatalf("placeholders not filled safely: %s", spec)
	}
	if c, _ := call(t, mux, "editor", "POST", "/api/projects/1/dashboards/from-template", map[string]any{"template": "nope"}); c != 404 {
		t.Fatal("unknown template")
	}
}

func TestNextRun(t *testing.T) {
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	cases := []struct {
		s      Sched
		tz     string
		after  string
		expect string
	}{
		{Sched{"daily", 9, 1, 1}, "Europe/London", "2026-11-21T08:00:00Z", "2026-11-21T09:00:00Z"},
		{Sched{"daily", 9, 1, 1}, "Europe/London", "2026-11-21T09:00:00Z", "2026-11-22T09:00:00Z"},
		{Sched{"daily", 9, 1, 1}, "Europe/London", "2026-07-01T07:30:00Z", "2026-07-01T08:00:00Z"}, // summer time
		{Sched{"weekly", 8, 1, 1}, "UTC", "2026-11-21T10:00:00Z", "2026-11-23T08:00:00Z"},          // Saturday → Monday
		{Sched{"weekly", 23, 7, 1}, "America/New_York", "2026-11-21T10:00:00Z", "2026-11-23T04:00:00Z"},
		{Sched{"monthly", 6, 1, 28}, "Asia/Tokyo", "2026-11-28T00:00:00Z", "2026-12-27T21:00:00Z"}, // 06:00 on the 28th JST passed
		{Sched{"daily", 1, 1, 1}, "Europe/London", "2026-03-29T00:30:00Z", "2026-03-29T01:00:00Z"}, // 01:00 does not exist that day: sent at 02:00 BST, not skipped
	}
	for _, c := range cases {
		got, err := NextRun(c.s, c.tz, at(c.after))
		if err != nil || !got.Equal(at(c.expect)) {
			t.Errorf("NextRun(%+v, %s, %s) = %s, want %s", c.s, c.tz, c.after, got.Format(time.RFC3339), c.expect)
		}
	}
}

func TestRangeFor(t *testing.T) {
	at, _ := time.Parse(time.RFC3339, "2026-11-21T15:00:00Z")
	r := RangeFor("7d", "America/New_York", at)
	if r.From != "2026-11-15T05:00:00.000Z" || r.To != "2026-11-22T05:00:00.000Z" {
		t.Fatalf("7d: %+v", r)
	}
	if r := RangeFor("mtd", "UTC", at); r.From != "2026-11-01T00:00:00.000Z" {
		t.Fatalf("mtd: %+v", r)
	}
	if r := RangeFor("custom:2026-01-01:2026-01-31", "UTC", at); r.To != "2026-02-01T00:00:00.000Z" {
		t.Fatalf("custom: %+v", r)
	}
}

func TestSubscriptions(t *testing.T) {
	a, mux := setup(t)
	var mu sync.Mutex
	var mails []string
	a.EmailReady = true
	a.Mail = func(ctx context.Context, to []string, subject, text, html string) error {
		mu.Lock()
		mails = append(mails, strings.Join(to, ",")+"|"+subject+"|"+text)
		mu.Unlock()
		return nil
	}
	a.Run = func(ctx context.Context, p int64, spec json.RawMessage) (any, error) {
		// trends with no breakdown: one series row list, then the total
		return []any{[]any{map[string]any{"t": "x", "value": 3}, map[string]any{"t": "y", "value": 4}}, []any{map[string]any{"value": 1234}}}, nil
	}
	_, ins := call(t, mux, "editor", "POST", "/api/projects/1/insights", map[string]any{"name": "Signups", "kind": "trends", "def": map[string]any{"series": []any{map[string]any{"event": "signup", "math": "total"}}, "preset": "7d"}})
	iid := ins["id"].(float64)
	for _, bad := range []map[string]any{
		{"target_type": "insight", "target_id": iid, "frequency": "hourly", "hour": 9, "channel": "email", "recipients": []any{"a@b.co"}},
		{"target_type": "insight", "target_id": iid, "frequency": "daily", "hour": 24, "channel": "email", "recipients": []any{"a@b.co"}},
		{"target_type": "insight", "target_id": iid, "frequency": "daily", "hour": 9, "channel": "email", "recipients": []any{"not an email"}},
		{"target_type": "insight", "target_id": iid, "frequency": "daily", "hour": 9, "channel": "slack", "webhook_url": "https://evil.example/hook"},
	} {
		if c, _ := call(t, mux, "editor", "POST", "/api/projects/1/subscriptions", bad); c != 400 {
			t.Fatalf("bad sub %v gave %d", bad, c)
		}
	}
	c, s := call(t, mux, "editor", "POST", "/api/projects/1/subscriptions", map[string]any{"target_type": "insight", "target_id": iid, "frequency": "daily", "hour": 9, "channel": "email", "recipients": []any{" Ada@Example.test ", "ada@example.test"}})
	if c != 200 || len(s["recipients"].([]any)) != 1 || s["next_run_at"] == "" {
		t.Fatalf("create sub: %d %v", c, s)
	}
	sid := int(s["id"].(float64))
	c, sl := call(t, mux, "editor", "POST", "/api/projects/1/subscriptions", map[string]any{"target_type": "insight", "target_id": iid, "frequency": "weekly", "weekday": 3, "hour": 9, "channel": "slack", "webhook_url": "https://hooks.slack.com/services/T000/B000/secretsecret"})
	if c != 200 || sl["webhook_url"] != "https://hooks.slack.com/services/T000/B000/…" {
		t.Fatalf("slack sub masks the secret: %d %v", c, sl)
	}
	_, l := call(t, mux, "viewer", "GET", "/api/projects/1/subscriptions?target_type=insight&target_id="+itoa(int(iid)), nil)
	if len(l["subscriptions"].([]any)) != 2 || l["email_ready"] != true {
		t.Fatalf("list: %v", l)
	}
	// send one now
	if c, e := call(t, mux, "editor", "POST", "/api/projects/1/subscriptions/"+itoa(sid)+"/test", nil); c != 200 {
		t.Fatalf("test send: %d %v", c, e)
	}
	if len(mails) != 1 || !strings.Contains(mails[0], "ada@example.test|Signups, ") || !strings.Contains(mails[0], "Signups: 1,234, signup, the last 7 days") || !strings.Contains(mails[0], "/p/1/insights?insight=") {
		t.Fatalf("mail: %v", mails)
	}
	// the scheduler sends a due one once, and moves it on before sending
	a.DB.Exec(`UPDATE subscriptions SET next_run_at = '2000-01-01T00:00:00.000Z' WHERE id = ?`, sid)
	first := a.tick(context.Background(), time.Now())
	again := a.tick(context.Background(), time.Now())
	if len(first) != 1 || len(again) != 0 {
		t.Fatalf("tick sent %v then %v", first, again)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		n := len(mails)
		mu.Unlock()
		if n == 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(mails) != 2 {
		t.Fatalf("scheduled send: %v", mails)
	}
	var next string
	a.DB.QueryRow(`SELECT next_run_at FROM subscriptions WHERE id = ?`, sid).Scan(&next)
	if next <= iso(time.Now()) {
		t.Fatalf("next_run_at not moved on: %s", next)
	}
	// preview is a picture; a dashboard report reads its numbers
	req := httptest.NewRequest("GET", "/api/projects/1/report-preview?target_type=insight&target_id="+itoa(int(iid)), nil)
	req.Header.Set("X-Role", "viewer")
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(w.Body.String(), "1,234") {
		t.Fatalf("preview: %d %s", w.Code, w.Body.String()[:min(200, w.Body.Len())])
	}
	_, d := call(t, mux, "editor", "POST", "/api/projects/1/dashboards", map[string]any{"name": "Growth", "tiles": []any{map[string]any{"type": "insight", "insight_id": iid}}})
	_, rep := call(t, mux, "viewer", "GET", "/api/projects/1/dashboards/"+itoa(int(d["id"].(float64)))+"/report?range=7d", nil)
	if rep["title"] != "Growth: a steady period." || !strings.Contains(rep["key"].(string), "two percent") || len(rep["items"].([]any)) != 1 {
		t.Fatalf("report: %v", rep)
	}
	// email not set up: the test send says so in words
	a.EmailReady = false
	if c, e := call(t, mux, "editor", "POST", "/api/projects/1/subscriptions/"+itoa(sid)+"/test", nil); c != 502 || !strings.Contains(e["message"].(string), "Email is not set up") {
		t.Fatalf("no email: %d %v", c, e)
	}
	if c, _ := call(t, mux, "viewer", "DELETE", "/api/projects/1/subscriptions/"+itoa(sid), nil); c != 403 {
		t.Fatal("viewer must not delete")
	}
	if c, _ := call(t, mux, "editor", "DELETE", "/api/projects/1/subscriptions/"+itoa(sid), nil); c != 200 {
		t.Fatal("delete sub")
	}
}

func TestHeadlines(t *testing.T) {
	at := time.Now()
	h := HeadlineOf("funnels", json.RawMessage(`{"steps":[{"events":["a"]},{"events":["b","c"]}]}`), Results{{{"steps": []any{200.0, 50.0}}}}, "", at)
	if h.Value != "25%" || h.Steps[1].Name != "b or c" || !strings.Contains(h.Label, "200 → 50") {
		t.Fatalf("funnel: %+v", h)
	}
	old := at.AddDate(0, 0, -60).UTC().Format("2006-01-02")
	h = HeadlineOf("retention", json.RawMessage(`{"count":"2"}`), Results{{{"cohort": old, "size": 10.0, "kept": []any{4.0, 2.0}}}}, "", at)
	if h.Value != "40%" || h.Series[1] != 20 {
		t.Fatalf("retention: %+v", h)
	}
	if commas(1234567) != "1,234,567" || commas(12.5) != "12.5" || commas(0) != "0" {
		t.Fatal("commas")
	}
}
