package diagnosis

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/gsc"
	"github.com/clearlookhq/clearlook/internal/safehttp"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

// shop is a website whose pages a test can change
type shop struct {
	mu     sync.Mutex
	robots string
	home   string
	refuse string // a crawler the host turns away
	asked  map[string]int
	srv    *httptest.Server
}

func (x *shop) set(f func()) { x.mu.Lock(); f(); x.mu.Unlock() }

func (x *shop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.asked[r.URL.Path]++
	if x.refuse != "" && strings.Contains(r.UserAgent(), x.refuse) {
		w.WriteHeader(403)
		return
	}
	switch r.URL.Path {
	case "/":
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, strings.ReplaceAll(x.home, "https://shop.example", x.srv.URL))
	case "/menu":
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, strings.ReplaceAll(doc("Menu", "", long), "https://shop.example", x.srv.URL))
	case "/robots.txt":
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, x.robots)
	case "/sitemap.xml":
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprintf(w, `<?xml version="1.0"?><urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9"><url><loc>%[1]s/</loc></url><url><loc>%[1]s/menu</loc></url><url><loc>https://elsewhere.example/x</loc></url></urlset>`, x.srv.URL)
	case "/i.png", "/f.ico":
		w.Header().Set("Content-Type", "image/png")
		w.Write([]byte("\x89PNG\r\n\x1a\nnot much of a picture"))
	default:
		http.NotFound(w, r)
	}
}

type fakeSearch struct {
	site string
	err  error
	n    int
	days []gsc.DayRow
}

func (f *fakeSearch) Connection(context.Context, int64) gsc.Connection {
	return gsc.Connection{Connected: f.site != "", Site: f.site, Since: at.AddDate(0, 0, -40)}
}
func (f *fakeSearch) Read(context.Context, int64, string, time.Time, time.Time) (gsc.Numbers, error) {
	f.n++
	return gsc.Numbers{Total: gsc.Row{Impressions: 5000, Clicks: 200}, Pages: map[string]gsc.Row{"/": {Impressions: 5000, Clicks: 200, Position: 4}}}, f.err
}
func (f *fakeSearch) Days(_ context.Context, _ int64, _ string, from, to time.Time) ([]gsc.DayRow, error) {
	return f.days, f.err
}
func (f *fakeSearch) Split(_ context.Context, _ int64, _, dim string, from, _ time.Time) ([]gsc.Row, error) {
	return nil, f.err
}
func (f *fakeSearch) Inspect(context.Context, int64, string) (gsc.Inspection, error) {
	return gsc.Inspection{Verdict: "NEUTRAL", CoverageState: "Crawled - currently not indexed"}, f.err
}
func (f *fakeSearch) Sitemaps(context.Context, int64) (int, time.Time, error) { return 1, at, f.err }

const spaHome = `<html><head><title>Shop</title><meta name=viewport content=x></head><body><div id=root></div></body></html>`

func newService(t *testing.T) (*Service, *shop, *http.ServeMux) {
	was := safehttp.AllowPrivate
	safehttp.AllowPrivate = true
	ctx := context.Background()
	meta, _, err := tiny.OpenMeta(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	x := &shop{asked: map[string]int{}, home: doc("Ada's Bakery", "", long)}
	x.srv = httptest.NewServer(x)
	t.Cleanup(func() { x.srv.Close(); meta.Close(); safehttp.AllowPrivate = was })
	s := &Service{DB: meta.DB(), Fetch: &Fetcher{Gap: time.Microsecond}, Retry: time.Millisecond, Now: func() time.Time { return at }, PerDay: 50,
		Registered: func(context.Context, string) time.Time { return at.AddDate(-3, 0, 0) }}
	if _, err := s.DB.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'a', 'a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`INSERT INTO projects (id, organisation_id, name, settings) VALUES (1, 1, 's', json_object('site_url', ?)), (2, 1, 'd', json_object('site_url', ?, 'demo', json('{}'))), (3, 1, 'n', '{}')`, x.srv.URL, x.srv.URL); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	s.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	return s, x, mux
}

func call(mux http.Handler, method, path, body string) (int, map[string]any) {
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(method, path, bytes.NewBufferString(body)))
	out := map[string]any{}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestFindFixReturn(t *testing.T) {
	s, x, mux := newService(t)
	ctx := context.Background()
	x.home = spaHome
	if err := s.Check(ctx, 1); err != nil {
		t.Fatal(err)
	}
	a := s.Latest(ctx, 1)
	if a.State != "ok" || a.Report.Verdict.State != "not_installed" || a.Report.Verdict.Cause != "A6" || !strings.Contains(a.Report.Verdict.Text, "arrives empty") && !strings.Contains(a.Report.Verdict.Text, "arrive empty") {
		t.Fatalf("%+v", a.Report.Verdict)
	}
	if len(a.Report.Bots) != 2 || a.Report.Bots[1].Path != "/menu" || a.Report.Rules != R.Version {
		t.Fatalf("pages: %+v", a.Report.Bots)
	}
	// "this isn't why" and hiding answer at once, without looking again
	n := x.asked["/"]
	if c, _ := call(mux, "POST", "/api/projects/1/diagnosis/wrong", `{"cause":"A6","note":"no"}`); c != 200 {
		t.Fatal(c)
	}
	if a = s.Latest(ctx, 1); a.Report.Verdict.Cause == "A6" || x.asked["/"] != n || a.Report.Issues[0].Hidden != "wrong" {
		t.Fatalf("still says it: %+v", a.Report.Verdict)
	}
	call(mux, "POST", "/api/projects/1/diagnosis/issues/A6", `{"action":"show"}`)
	if a = s.Latest(ctx, 1); a.Report.Verdict.Cause != "A6" {
		t.Fatal("shown again, it is the verdict again")
	}
	// marked fixed while it isn't
	if c, _ := call(mux, "POST", "/api/projects/1/diagnosis/issues/A6", `{"action":"fixed","by":"agent"}`); c != 200 {
		t.Fatal(c)
	}
	if c, v := call(mux, "POST", "/api/projects/1/diagnosis/issues/A6/verify", ``); c != 200 || v["status"] != "still_there" {
		t.Fatal(c, v)
	}
	if a = s.Latest(ctx, 1); a.Report.Issues[0].MarkedBy != "agent" || a.Report.Verdict.Cause != "A6" {
		t.Fatalf("%+v", a.Report.Issues[0])
	}
	// the page can't be read: that proves nothing
	x.set(func() { x.refuse = "Clearlook" })
	if _, v := call(mux, "POST", "/api/projects/1/diagnosis/issues/A6/verify", ``); v["status"] == "fixed" {
		t.Fatal(v)
	}
	// really fixed
	x.set(func() { x.refuse, x.home = "", doc("Ada's Bakery", "", long) })
	if c, v := call(mux, "POST", "/api/projects/1/diagnosis/issues/A6/verify", ``); c != 200 || v["status"] != "fixed" {
		t.Fatal(c, v)
	}
	if a = s.Latest(ctx, 1); a.Report.Verdict.Cause == "A6" || len(a.Fixed) != 1 || a.Fixed[0].ID != "A6" {
		t.Fatalf("%+v %+v", a.Report.Verdict, a.Fixed)
	}
	// and back
	x.set(func() { x.home = spaHome })
	s.Check(ctx, 1)
	if a = s.Latest(ctx, 1); a.Report.Verdict.Cause != "A6" || a.Report.Issues[0].ReopenedAt == "" || a.Report.Issues[0].MarkedAt != "" {
		t.Fatalf("not reopened: %+v", a.Report.Issues[0])
	}
	var rules string
	s.DB.QueryRow(`SELECT DISTINCT rules_version FROM diagnosis_runs`).Scan(&rules)
	if rules != R.Version {
		t.Fatal("the rules version goes with every verdict")
	}
	if c, _ := call(mux, "POST", "/api/projects/1/diagnosis/issues/Z9", `{"action":"fixed"}`); c != 404 {
		t.Fatal(c)
	}
	if a = s.Latest(ctx, 3); a.State != "no_site" {
		t.Fatal(a.State)
	}
	s.PerDay = 1
	if c, _ := call(mux, "POST", "/api/projects/1/diagnosis/check", ``); c != 429 {
		t.Fatal("no limit", c)
	}
}

func TestGoogleStates(t *testing.T) {
	s, x, _ := newService(t)
	ctx := context.Background()
	f := &fakeSearch{site: "https://other.example/"}
	s.Search = f
	state := func() string { s.Check(ctx, 1); return s.Latest(ctx, 1).Report.Google }
	if g := state(); g != "wrong_site" {
		t.Fatal(g)
	}
	f.site = x.srv.URL + "/"
	if g := state(); g != "ok" || f.n != 2 {
		t.Fatal(g, f.n)
	}
	if state(); f.n != 2 {
		t.Fatal("Google asked twice in a day")
	}
	later := at.AddDate(0, 0, 1)
	s.Now = func() time.Time { return later }
	f.err = fmt.Errorf("503")
	if g := state(); g != "stale" || !strings.Contains(strings.Join(s.Latest(ctx, 1).Report.Notes, " "), "showing 12 December's") {
		t.Fatal(g, s.Latest(ctx, 1).Report.Notes)
	}
	f.err = gsc.ErrReconnect
	if g := state(); g != "reconnect" {
		t.Fatal(g)
	}
	f.site = ""
	s.ForgetGoogle(ctx, 1)
	var n int
	s.DB.QueryRow(`SELECT count(*) FROM diagnosis_cache WHERE key LIKE 'gsc%'`).Scan(&n)
	if n != 0 {
		t.Fatal("Google's figures outlived the connection")
	}
}

func TestAlerts(t *testing.T) {
	s, x, _ := newService(t)
	ctx := context.Background()
	now := at
	s.Now = func() time.Time { return now }
	var got []Alert
	s.Tell = func(_ context.Context, a Alert) { got = append(got, a) }
	look := func(after time.Duration) { now = now.Add(after); s.Watch(ctx, 1, x.srv.URL) }
	x.robots = "User-agent: GPTBot\nDisallow: /\n" // as it always was
	look(0)
	look(6 * time.Hour)
	if len(got) != 0 {
		t.Fatalf("told about how things were: %+v", got)
	}
	// a flap: there once, gone the next look
	ok := x.home
	bad := doc("Ada's Bakery", "<meta name=robots content=noindex>", long)
	x.set(func() { x.home = bad })
	look(6 * time.Hour)
	x.set(func() { x.home = ok })
	look(30 * time.Minute)
	if len(got) != 0 {
		t.Fatalf("a flap: %+v", got)
	}
	// it holds: told once
	x.set(func() { x.home = bad })
	look(6 * time.Hour)
	look(30 * time.Minute)
	look(6 * time.Hour)
	if len(got) != 1 || got[0].Key != "noindex" || !got[0].Firing {
		t.Fatalf("%+v", got)
	}
	// three assistants shut out by one change: one alert, and training never counts
	x.set(func() {
		x.robots = "User-agent: *\nAllow: /\nUser-agent: OAI-SearchBot\nUser-agent: Claude-SearchBot\nUser-agent: PerplexityBot\nUser-agent: ClaudeBot\nDisallow: /\n"
	})
	look(6 * time.Hour)
	look(30 * time.Minute)
	if len(got) != 2 || !strings.HasPrefix(got[1].Title, "ChatGPT, Claude and Perplexity can no longer read") {
		t.Fatalf("%+v", got)
	}
	// the day's two are used: a third change waits for the page to show it
	x.set(func() { x.robots += "User-agent: Googlebot\nDisallow: /\n" })
	look(6 * time.Hour)
	look(30 * time.Minute)
	if len(got) != 2 {
		t.Fatalf("more than two a day: %+v", got)
	}
	s.Check(ctx, 1)
	if c := s.Latest(ctx, 1).Changes; len(c) < 2 {
		t.Fatalf("%+v", c)
	}
	// fine again: resolved
	x.set(func() { x.home = ok })
	look(6 * time.Hour)
	look(30 * time.Minute)
	if len(got) != 3 || got[2].Firing || got[2].Key != "noindex" {
		t.Fatalf("%+v", got)
	}
	// on purpose: silent from then on
	s.DB.Exec(`UPDATE diagnosis_watch SET intended = 1 WHERE key = 'noindex'`)
	x.set(func() { x.home = bad })
	look(48 * time.Hour)
	look(30 * time.Minute)
	if len(got) != 3 {
		t.Fatalf("%+v", got[3:])
	}
	// the site down: nothing from here
	x.srv.CloseClientConnections()
	x.set(func() { x.refuse = "Clearlook" })
	look(48 * time.Hour)
	look(30 * time.Minute)
	if len(got) != 3 {
		t.Fatal("down is Uptime's to tell")
	}
}

func TestDue(t *testing.T) {
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	n := 0
	last := day.Add(-20 * time.Hour)
	for m := 0; m < 24*60; m += 3 {
		if now := day.Add(time.Duration(m) * time.Minute); due(now, last, 5) {
			n++
			last = now
			if now.Hour() >= 6 {
				t.Fatal("outside the quiet hours", now)
			}
		}
	}
	if n != 1 || !due(day.Add(15*time.Hour), day.Add(-20*time.Hour), 5) {
		t.Fatal("once a day, and late when it was missed", n)
	}
}

func TestUpdates(t *testing.T) {
	s, _, _ := newService(t)
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"a1","begin":"2026-12-04T10:00:00+00:00","external_desc":"December 2026 core update.","service_name":"Ranking","uri":"incidents/a1"},{"id":"b","begin":"2026-11-01T10:00:00+00:00","end":"2026-11-09T10:00:00+00:00","external_desc":"November spam update","service_name":"Ranking","uri":"incidents/b"},{"id":"","begin":""}]`)
	}))
	defer g.Close()
	for i := 0; i < 2; i++ {
		if err := readUpdates(context.Background(), s.DB, g.Client(), g.URL); err != nil {
			t.Fatal(err)
		}
	}
	u := Updates(context.Background(), s.DB, at.AddDate(0, -2, 0))
	if len(u) != 2 || u[0].Title != "December 2026 core update" || u[0].Ended != "" || u[1].Ended == "" || u[0].URL != "https://status.search.google.com/incidents/a1" {
		t.Fatalf("%+v", u)
	}
}

func TestPageSpeed(t *testing.T) {
	s, _, _ := newService(t)
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Goog-Api-Key") != "k" || strings.Contains(r.URL.String(), "key=") || r.URL.Query().Get("strategy") != "mobile" {
			t.Error("the key goes in a header", r.URL)
		}
		fmt.Fprint(w, `{"lighthouseResult":{"fullPageScreenshot":{"screenshot":{"data":"data:image/webp;base64,AAAA"}},"audits":{"total-byte-weight":{"numericValue":3400000},"largest-contentful-paint":{"numericValue":5200.5}}}}`)
	}))
	defer g.Close()
	s.PageSpeedKey, s.PageSpeedURL = "k", g.URL
	l, shot, err := s.pagespeed(context.Background(), "https://x.example/")
	if err != nil || l.Weight != 3400000 || !l.Seen || !l.Shot || shot == "" {
		t.Fatal(l, err)
	}
	if k, _ := picture("data:text/html;base64,AAAA"); k != "" {
		t.Fatal("only pictures")
	}
}
