package leads

import (
	"context"
	"encoding/json"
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

type env struct {
	t   *testing.T
	api *API
	mux *http.ServeMux
	ev  *tiny.Events
}

func setup(t *testing.T) *env {
	ctx := context.Background()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "events"), 0o750)
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	ev, _, err := tiny.OpenEvents(ctx, dir, 128, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ev.Close() })
	for _, q := range []string{
		`INSERT INTO organisations (id, name, slug) VALUES (1, 'Shop', 'shop')`,
		`INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'Shop'), (2, 1, 'Other')`,
	} {
		if _, err := meta.DB().Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	a := &API{DB: meta.DB(), Events: ev}
	mux := http.NewServeMux()
	rank := map[string]int{"viewer": 1, "editor": 2, "admin": 3}
	a.Mount(mux, func(need string, h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if rank[r.Header.Get("X-Role")] < rank[need] {
				w.WriteHeader(403)
				return
			}
			h(w, r)
		}
	})
	return &env{t, a, mux, ev}
}

func (e *env) call(role, method, path, body string) (int, map[string]any) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("X-Role", role)
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

const ref = "ld_0123456789abcdef01234567"

func TestLeadJoinsItsVisit(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	now := time.Now().Truncate(time.Millisecond)
	ms := func(d time.Duration) int64 { return now.Add(d).UnixMilli() }
	visit := []store.Event{
		{ID: "0193a0b0-0000-7000-8000-000000000001", AccountIDs: map[string]string{}, Event: "$pageview", Timestamp: ms(-5 * time.Minute), DeviceID: "d1", SessionID: "s1", UTMSource: "instagram", Properties: map[string]any{"$pathname": "/"}},
		{ID: "0193a0b0-0000-7000-8000-000000000002", AccountIDs: map[string]string{}, Event: "$pageleave", Timestamp: ms(-4 * time.Minute), DeviceID: "d1", SessionID: "s1", Properties: map[string]any{"$pathname": "/", "$scroll_depth": 80, "$engaged_ms": 42000}},
		{ID: "0193a0b0-0000-7000-8000-000000000003", AccountIDs: map[string]string{}, Event: "$pageview", Timestamp: ms(-3 * time.Minute), DeviceID: "d1", SessionID: "s1", Properties: map[string]any{"$pathname": "/pricing"}},
		{ID: "0193a0b0-0000-7000-8000-000000000004", AccountIDs: map[string]string{}, Event: "$lead", Timestamp: ms(-time.Minute), DeviceID: "d1", SessionID: "s1", Properties: map[string]any{"$pathname": "/pricing", "reference": ref}},
	}
	for i := range visit {
		visit[i].ReceivedAt = visit[i].Timestamp
	}
	if _, err := e.ev.Append(ctx, "b1", store.Scope{ProjectID: 1, Environment: "production"}, visit); err != nil {
		t.Fatal(err)
	}
	// the event first, then the answers: both orders end linked
	if err := Link(ctx, e.api.DB, 1, visit); err != nil {
		t.Fatal(err)
	}
	if _, out := e.call("editor", "GET", "/api/projects/1/leads", ""); len(out["leads"].([]any)) != 0 {
		t.Fatalf("a visit without answers listed: %v", out)
	}
	saved, err := Save(ctx, e.api.DB, 1, ref, "contact", "/pricing", []Field{
		{"Name", "Ada Obi"}, {"Email", "Ada@Example.com"}, {"Password", "hunter2"}, {"Message", "Card 4242 4242 4242 4242 please call"}, {"", "x"}, {"Phone", ""},
	}, now)
	if !saved || err != nil {
		t.Fatalf("save: %v %v", saved, err)
	}
	// a retried send keeps the first answers
	if again, _ := Save(ctx, e.api.DB, 1, ref, "contact", "/pricing", []Field{{"Name", "Someone else"}}, now); again {
		t.Fatal("a second send replaced the answers")
	}

	code, out := e.call("viewer", "GET", "/api/projects/1/leads", "")
	if code != 403 {
		t.Fatalf("a viewer read leads: %d", code)
	}
	_, out = e.call("editor", "GET", "/api/projects/1/leads", "")
	ls := out["leads"].([]any)
	if len(ls) != 1 {
		t.Fatalf("leads: %v", out)
	}
	l := ls[0].(map[string]any)
	if l["name"] != "Ada Obi" || l["email"] != "ada@example.com" || l["source"] != "instagram" || l["pages"].(float64) != 2 || l["linked"] != true {
		t.Fatalf("lead: %v", l)
	}
	b, _ := json.Marshal(l["fields"])
	if strings.Contains(string(b), "hunter2") || strings.Contains(string(b), "4242 4242") || len(l["fields"].([]any)) != 3 {
		t.Fatalf("fields kept what they shouldn't: %s", b)
	}

	// the visit, page by page
	_, out = e.call("editor", "GET", "/api/projects/1/leads/"+l["id"].(string), "")
	steps := out["steps"].([]any)
	if len(steps) != 3 {
		t.Fatalf("steps: %v", steps)
	}
	first := steps[0].(map[string]any)
	if first["path"] != "/" || first["depth"].(float64) != 80 || first["seconds"].(float64) != 42 || steps[2].(map[string]any)["kind"] != "lead" {
		t.Fatalf("steps: %v", steps)
	}
	// another project can't see it
	if code, _ := e.call("editor", "GET", "/api/projects/2/leads/"+l["id"].(string), ""); code != 404 {
		t.Fatalf("another project read the lead: %d", code)
	}

	// deleted on request, by email
	if code, out := e.call("editor", "POST", "/api/projects/1/leads/forget", `{"email":" ADA@example.com "}`); code != 200 || out["deleted"].(float64) != 1 {
		t.Fatalf("forget: %d %v", code, out)
	}
	if _, out := e.call("editor", "GET", "/api/projects/1/leads", ""); len(out["leads"].([]any)) != 0 {
		t.Fatalf("still listed after forget")
	}
}

func TestLeadWithoutVisitAndDelete(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	if ok, _ := Save(ctx, e.api.DB, 1, "ld_bad", "f", "/", []Field{{"Email", "a@b.co"}}, time.Now()); ok {
		t.Fatal("a bad reference saved")
	}
	if ok, _ := Save(ctx, e.api.DB, 1, ref, "f", "/", []Field{{"Password", "x"}}, time.Now()); ok {
		t.Fatal("a lead of only secrets saved")
	}
	Save(ctx, e.api.DB, 1, ref, "f", "/", []Field{{"Your email", "a@b.co"}}, time.Now())
	_, out := e.call("editor", "GET", "/api/projects/1/leads", "")
	l := out["leads"].([]any)[0].(map[string]any)
	if l["linked"] != false || l["email"] != "a@b.co" {
		t.Fatalf("lead: %v", l)
	}
	if code, _ := e.call("editor", "DELETE", "/api/projects/1/leads/"+l["id"].(string), ""); code != 200 {
		t.Fatalf("delete: %d", code)
	}
	if code, _ := e.call("editor", "DELETE", "/api/projects/1/leads/"+l["id"].(string), ""); code != 404 {
		t.Fatalf("second delete: %d", code)
	}
	// the daily cap
	old := PerDay
	PerDay = 1
	defer func() { PerDay = old }()
	Save(ctx, e.api.DB, 1, "ld_aaaaaaaaaaaaaaaaaaaaaaaa", "f", "/", []Field{{"Name", "A"}}, time.Now())
	if _, err := Save(ctx, e.api.DB, 1, "ld_bbbbbbbbbbbbbbbbbbbbbbbb", "f", "/", []Field{{"Name", "B"}}, time.Now()); err != ErrFull {
		t.Fatalf("cap: %v", err)
	}
}
