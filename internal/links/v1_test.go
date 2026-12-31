package links

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/capture"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// v1Env is one Clearlook server: its meta store, its events and the public API on a mux
type v1Env struct {
	t   *testing.T
	s   *Service
	ev  store.EventStore
	mux *http.ServeMux
}

func v1Setup(t *testing.T, domains ...string) *v1Env {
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
	db := meta.DB()
	for _, q := range []string{
		`INSERT INTO organisations (id, name, slug) VALUES (1, 'Shop', 'shop'), (2, 'Other', 'other')`,
		`INSERT INTO projects (id, organisation_id, name) VALUES (1, 1, 'Shop'), (2, 2, 'Other')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	for _, h := range domains {
		if _, err := db.Exec(`INSERT INTO link_domains (hostname, project_id, state, verify_method, verify_token, created_at) VALUES (?, 1, 'live', 'cname', 't', '2026-12-01')`, h); err != nil {
			t.Fatal(err)
		}
	}
	s := &Service{Meta: meta, Salts: capture.NewSalts(db), BaseURL: "https://app.example", AppDomain: "clk.example"}
	s.cache, s.domains, s.clicks = map[string]*cached{}, map[string]int64{}, make(chan click, 100)
	s.reloadDomains(ctx)
	s.reloadApps(ctx)
	mux := http.NewServeMux()
	guard := func(need string, h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if roleRank[r.Header.Get("X-Role")] < roleRank[need] {
				send(w, 403, problem("forbidden", "Not allowed."))
				return
			}
			h(w, r)
		}
	}
	api := &API{S: s, Events: ev, KeyProjects: func(r *http.Request) []int64 {
		if r.Header.Get("Authorization") == "Bearer svc_one" {
			return []int64{1}
		}
		if r.Header.Get("Authorization") == "Bearer svc_two" {
			return []int64{1, 2}
		}
		return nil
	}}
	api.Mount(mux, guard)
	return &v1Env{t, s, ev, mux}
}

func (e *v1Env) do(method, path, body string, hdr ...string) (*httptest.ResponseRecorder, map[string]any) {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Header.Set("X-Role", "editor")
	r.Header.Set("X-Clearlook-Project", "1")
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i+1] == "" {
			r.Header.Del(hdr[i])
		} else {
			r.Header.Set(hdr[i], hdr[i+1])
		}
	}
	w := httptest.NewRecorder()
	e.mux.ServeHTTP(w, r)
	var out map[string]any
	json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

func (e *v1Env) app() string {
	w, out := e.do("POST", "/api/projects/1/link-apps", shopApp, "X-Role", "admin")
	if w.Code != 201 {
		e.t.Fatalf("app: %d %s", w.Code, w.Body)
	}
	return out["id"].(string)
}

// DL-11: the PRD's create body works as written, and the answer carries the short, QR and debug addresses
func TestV1CreateDeepLink(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	app := e.app()
	w, out := e.do("POST", "/api/v1/links", `{"app_id":"`+app+`","deep_link":"https://shop.example/product/42",
		"android":{"fallback":"","min_version":"42"},"ios":{"fallback":"","app_store_id":"1234567890","min_version":"3.1"},
		"desktop_fallback":"https://shop.example/desktop","social":{"title":"New shoes","description":"Size 9","image":"https://shop.example/s.png"},
		"utm":{"source":"api","campaign":"drop"}}`)
	if w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	short, _ := out["short_url"].(string)
	if !strings.HasPrefix(short, "https://go.shop.example/") || len(strings.TrimPrefix(short, "https://go.shop.example/")) != 12 {
		t.Fatalf("short_url: %q (an unnamed app link has 12 random characters)", short)
	}
	if out["debug_url"] != short+"?d=1" || !strings.HasPrefix(out["qr_url"].(string), "https://app.example/api/v1/links/lnk_") || out["deep_link"] != "https://shop.example/product/42" {
		t.Fatalf("addresses: %v", out)
	}
	la := out["app"].(map[string]any)
	if la["source"] != "api" || la["android"].(map[string]any)["min_version"] != "42" || la["social"].(map[string]any)["title"] != "New shoes" {
		t.Fatalf("app part: %v", la)
	}
	id := out["id"].(string)
	if w, got := e.do("GET", "/api/v1/links/"+id, ""); w.Code != 200 || got["short_url"] != short {
		t.Fatalf("get: %d %v", w.Code, got)
	}
	if w, _ := e.do("GET", "/api/v1/links/"+id+"/qr", ""); w.Code != 200 || !strings.Contains(w.Body.String(), "<svg") {
		t.Fatalf("qr: %d", w.Code)
	}
	// another project can't see it
	if w, _ := e.do("GET", "/api/v1/links/"+id, "", "X-Clearlook-Project", "2"); w.Code != 404 {
		t.Fatalf("other project: %d", w.Code)
	}
	// a plain link: no app_id, just the page
	if w, out := e.do("POST", "/api/v1/links", `{"destination":"https://shop.example/sale","slug":"sale","domain":"go.shop.example"}`); w.Code != 201 || out["short_url"] != "https://go.shop.example/sale" {
		t.Fatalf("plain: %d %v", w.Code, out)
	}
}

// P7: each mistake names the field and the fix
func TestV1ErrorsSayWhatToFix(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	app := e.app()
	for _, c := range []struct {
		body, field string
		code        int
		hdr         []string
		says        string
	}{
		{`{"deep_link":"https://shop.example/a"}`, "project", 400, []string{"X-Clearlook-Project", ""}, "X-Clearlook-Project"},
		{`{"deep_link":"https://shop.example/a"}`, "project", 400, []string{"X-Clearlook-Project", "", "Authorization", "Bearer svc_two"}, "more than one project"},
		{`{"deep_link":"https://shop.example/a"}`, "project", 400, []string{"X-Clearlook-Project", "shop"}, "number"},
		{`{"deeplink":"https://shop.example/a"}`, "", 400, nil, "deeplink is not a link field"},
		{`{}`, "deep_link", 400, nil, "deep_link"},
		{`{"deep_link":"https://shop.example/a","android":{"min_version":"2"}}`, "app_id", 400, nil, "app_id"},
		{`{"app_id":"` + app + `","deep_link":"https://shop.example/a","ios":{"app_store_id":"999"}}`, "ios.app_store_id", 400, nil, "1234567890"},
		{`{"app_id":"app_nope","deep_link":"https://shop.example/a"}`, "app", 400, nil, "not in this project"},
		{`{"deep_link":"javascript:alert(1)"}`, "destination", 400, nil, ""},
	} {
		w, out := e.do("POST", "/api/v1/links", c.body, c.hdr...)
		if w.Code != c.code || (c.field != "" && out["field"] != c.field) || !strings.Contains(fmt.Sprint(out["message"]), c.says) {
			t.Errorf("%s %v: %d %v", c.body, c.hdr, w.Code, out)
		}
	}
	// a project key needs no header
	if w, out := e.do("POST", "/api/v1/links", `{"deep_link":"https://shop.example/b"}`, "X-Clearlook-Project", "", "Authorization", "Bearer svc_one"); w.Code != 201 {
		t.Fatalf("project key: %d %v", w.Code, out)
	}
	// viewers read but don't make
	if w, _ := e.do("POST", "/api/v1/links", `{"deep_link":"https://shop.example/c"}`, "X-Role", "viewer"); w.Code != 403 {
		t.Fatalf("viewer: %d", w.Code)
	}
}

func TestV1ListPages(t *testing.T) {
	e := v1Setup(t)
	for i := 0; i < 5; i++ {
		if w, out := e.do("POST", "/api/v1/links", fmt.Sprintf(`{"destination":"https://shop.example/%d","slug":"p%d"}`, i, i)); w.Code != 201 {
			t.Fatalf("make: %d %v", w.Code, out)
		}
		time.Sleep(2 * time.Millisecond)
	}
	seen := map[string]bool{}
	path := "/api/v1/links?limit=2"
	for pages := 0; pages < 5; pages++ {
		w, out := e.do("GET", path, "")
		if w.Code != 200 {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		for _, l := range out["links"].([]any) {
			seen[l.(map[string]any)["slug"].(string)] = true
		}
		c, _ := out["next_cursor"].(string)
		if c == "" {
			break
		}
		path = "/api/v1/links?limit=2&cursor=" + c
	}
	if len(seen) != 5 {
		t.Fatalf("pages saw %d links: %v", len(seen), seen)
	}
}

// stats split by platform; previews and replays stay out of the counts
func TestV1Stats(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	app := e.app()
	_, out := e.do("POST", "/api/v1/links", `{"app_id":"`+app+`","deep_link":"https://shop.example/product/42"}`)
	id := out["id"].(string)
	at := time.Now().Add(-time.Hour).UnixMilli()
	var rows []store.Event
	add := func(name, os string, bot bool, props map[string]any) {
		props["$link_id"] = id
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", len(rows)), Event: name, Timestamp: at, ReceivedAt: at,
			DeviceID: fmt.Sprint("d", len(rows)), OS: os, IsBot: bot, Properties: props, AccountIDs: map[string]string{}})
	}
	add("$link_click", "Android", false, map[string]any{"$link_platform": "android", "$link_to": "app_or_store"})
	add("$link_click", "Android", false, map[string]any{"$link_platform": "android", "$link_to": "app_or_store"})
	add("$link_click", "iOS", false, map[string]any{"$link_platform": "ios", "$link_to": "landing"})
	add("$link_click", "", true, map[string]any{"$link_platform": "other", "$link_to": "preview"})
	add("$link_store", "iOS", false, map[string]any{"$link_platform": "ios", "$link_to": "app_store"})
	add("$install", "Android", false, map[string]any{})
	add("$install", "Android", false, map[string]any{"$link_replay": true})
	add("$deep_link", "iOS", false, map[string]any{})
	if _, err := e.ev.Append(context.Background(), "b1", store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
		t.Fatal(err)
	}
	e.s.db().Exec(`INSERT INTO link_installs (click_id, link_id, project_id, uses, first_at, last_at) VALUES ('abcdefgh12', ?, 1, 2, ?, ?)`, id, iso(now()), iso(now()))
	w, st := e.do("GET", "/api/v1/links/"+id+"/stats", "")
	if w.Code != 200 {
		t.Fatalf("stats: %d %s", w.Code, w.Body)
	}
	tot := st["totals"].(map[string]any)
	want := map[string]float64{"clicks": 3, "previews": 1, "store_redirects": 1, "installs": 1, "first_opens": 1, "reopens": 1}
	for k, v := range want {
		if tot[k] != v {
			t.Errorf("totals %s = %v, want %v (%v)", k, tot[k], v, tot)
		}
	}
	pl := st["platforms"].(map[string]any)
	if a := pl["android"].(map[string]any); a["clicks"] != 2.0 || a["first_opens"] != 1.0 || a["installs"] != 1.0 {
		t.Errorf("android: %v", a)
	}
	if i := pl["ios"].(map[string]any); i["clicks"] != 1.0 || i["store_redirects"] != 1.0 || i["reopens"] != 1.0 {
		t.Errorf("ios: %v", i)
	}
	w, _ = e.do("GET", "/api/v1/links/export?format=csv&what=events", "")
	if w.Code != 200 || strings.Count(w.Body.String(), "\n") != 9 || !strings.Contains(w.Body.String(), ",first_open,android,") {
		t.Fatalf("events csv: %d\n%s", w.Code, w.Body)
	}
}

// P2: what one server exports, another imports one for one; the same file twice adds nothing
func TestV1ExportReimportsCleanly(t *testing.T) {
	a := v1Setup(t, "go.shop.example")
	app := a.app()
	a.do("POST", "/api/projects/1/link-allowed", `{"pattern":"shop.example"}`, "X-Role", "admin")
	for _, b := range []string{
		`{"app_id":"` + app + `","deep_link":"https://shop.example/product/42","slug":"shoes","android":{"min_version":"42"},"social":{"title":"Shoes"},"utm":{"source":"x"}}`,
		`{"app_id":"` + app + `","deep_link":"https://shop.example/product/7"}`,
		`{"destination":"https://shop.example/=sum(1)","title":"=HYPERLINK()","tags":["a","b"]}`,
	} {
		if w, out := a.do("POST", "/api/v1/links", b); w.Code != 201 {
			t.Fatalf("make: %d %v", w.Code, out)
		}
	}
	// a paused link stays paused
	_, l := a.do("GET", "/api/v1/links?limit=1", "")
	pausedID := l["links"].([]any)[0].(map[string]any)["id"].(string)
	a.do("PATCH", "/api/projects/1/links/"+pausedID, `{"status":"paused"}`)

	w, _ := a.do("GET", "/api/v1/links/export", "")
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), "clearlook-links-export-v1") {
		t.Fatalf("export: %d %v", w.Code, w.Header())
	}
	file := w.Body.String()
	var doc ExportDoc
	if err := json.Unmarshal([]byte(file), &doc); err != nil || doc.Format != ExportFormat || len(doc.Links) != 3 || len(doc.Apps) != 1 || len(doc.Allowed) != 1 {
		t.Fatalf("doc: %v %+v", err, doc)
	}
	csvW, _ := a.do("GET", "/api/v1/links/export?format=csv", "")
	if !strings.Contains(csvW.Body.String(), "'=HYPERLINK()") {
		t.Fatalf("a spreadsheet would run that title:\n%s", csvW.Body)
	}

	// a fresh server: its domain isn't live yet, so the import says what to do and waits
	b := v1Setup(t)
	w, res := b.do("POST", "/api/v1/links/import?dry_run=1", file)
	if w.Code != 200 || res["dry_run"] != true {
		t.Fatalf("dry run: %d %v", w.Code, res)
	}
	var n int
	b.s.db().QueryRow(`SELECT count(*) FROM link_domains`).Scan(&n)
	if n != 0 {
		t.Fatalf("a dry run changed %d domains", n)
	}
	w, res = b.do("POST", "/api/v1/links/import", file)
	d0 := res["domains"].([]any)[0].(map[string]any)
	if w.Code != 200 || d0["status"] != "waiting" || !strings.Contains(fmt.Sprint(d0["fix"]), "Links › Domains") || d0["record"] == nil {
		t.Fatalf("first import: %d %v", w.Code, res)
	}
	if c := res["links"].(map[string]any); c["waiting"] != 2.0 || c["created"] != 1.0 {
		t.Fatalf("first import links: %v", c)
	}
	// the DNS step is done: the same file again brings the rest
	b.s.db().Exec(`UPDATE link_domains SET state = 'live' WHERE hostname = 'go.shop.example'`)
	b.s.reloadDomains(context.Background())
	w, res = b.do("POST", "/api/v1/links/import", file)
	if c := res["links"].(map[string]any); w.Code != 200 || c["created"] != 2.0 || c["exists"] != 1.0 {
		t.Fatalf("second import: %d %v", w.Code, res)
	}
	w, res = b.do("POST", "/api/v1/links/import", file)
	if c := res["links"].(map[string]any); c["exists"] != 3.0 || c["created"] != nil {
		t.Fatalf("third import added again: %v", res)
	}
	// and what came in exports the same as what went out, but for ids and times
	w, _ = b.do("GET", "/api/v1/links/export", "")
	var back ExportDoc
	json.Unmarshal(w.Body.Bytes(), &back)
	norm := func(d ExportDoc) string {
		for i := range d.Links {
			d.Links[i].ID, d.Links[i].CreatedAt = "", ""
			if d.Links[i].App != nil {
				c := *d.Links[i].App
				c.AppID, c.Source = "", ""
				d.Links[i].App = &c
			}
		}
		for i := range d.Apps {
			d.Apps[i].ID = ""
		}
		for i := range d.Allowed {
			d.Allowed[i].VerifiedBy = ""
		}
		d.ExportedAt, d.Source = "", ExportSource{}
		x, _ := json.Marshal(d)
		return string(x)
	}
	sortLinks := func(d *ExportDoc) {
		sort.Slice(d.Links, func(i, j int) bool {
			return d.Links[i].Domain+"/"+d.Links[i].Slug < d.Links[j].Domain+"/"+d.Links[j].Slug
		})
	}
	sortLinks(&doc)
	sortLinks(&back)
	if norm(doc) != norm(back) {
		t.Fatalf("round trip changed something:\n%s\n%s", norm(doc), norm(back))
	}
}

func TestV1ImportRefusesOtherFiles(t *testing.T) {
	e := v1Setup(t)
	if w, out := e.do("POST", "/api/v1/links/import", `{"format":"firebase","version":1}`); w.Code != 400 || !strings.Contains(fmt.Sprint(out["message"]), "isn't a Clearlook links export") {
		t.Fatalf("%d %v", w.Code, out)
	}
	if w, _ := e.do("POST", "/api/v1/links/import", `{"format":"clearlook-links-export","version":1}`, "X-Role", "viewer"); w.Code != 403 {
		t.Fatalf("viewer import: %d", w.Code)
	}
}
