package diagnosis

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/safehttp"
)

func TestPublicHost(t *testing.T) {
	for in, want := range map[string]string{
		"Clearlook.dev": "clearlook.dev", " https://www.Clearlook.dev/pricing?x=1#a ": "clearlook.dev", "http://shop.co.uk:80/": "shop.co.uk",
		"www.com": "www.com", "müller.de": "xn--mller-kva.de", "a.b.c.dev.": "a.b.c.dev",
	} {
		if got, why := PublicHost(in); got != want || why != "" {
			t.Errorf("%q: %q %q, want %q", in, got, why, want)
		}
	}
	for in, want := range map[string]string{
		"": "address", "hello": "address", "ftp://a.com": "address", "javascript:alert(1)": "address", "https://user:pw@a.com": "address", "a b.com": "address", "a..com": "address", "-a.com": "address",
		"127.0.0.1": "not_public", "http://[::1]/": "not_public", "http://[::ffff:169.254.169.254]/": "not_public", "169.254.169.254": "not_public", "localhost": "not_public", "localhost:8100": "not_public",
		"printer.local": "not_public", "db.internal": "not_public", "a.com:8080": "not_public", "a.com:22": "not_public", "127.1": "not_public", "0x7f.1": "not_public", "metadata.google.internal": "not_public", "x.home.arpa": "not_public",
		strings.Repeat("a.", 200) + "com": "address", "a.com/" + strings.Repeat("x", 3000): "address",
	} {
		if got, why := PublicHost(in); why != want {
			t.Errorf("%q: %q %q, want refused as %q", in, got, why, want)
		}
	}
}

// a public check never reaches inside, even where a self-hoster lets their own checks in
func TestPublicNeverInside(t *testing.T) {
	was := safehttp.AllowPrivate
	safehttp.AllowPrivate = true
	defer func() { safehttp.AllowPrivate = was }()
	var hit atomic.Int32
	in := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit.Add(1) }))
	defer in.Close()
	s, _, _ := newService(t)
	s.Fetch = &Fetcher{PublicOnly: true, Gap: time.Microsecond}
	for _, to := range []string{in.URL, "http://localtest.me", "http://127.0.0.1", "http://[::1]", "http://169.254.169.254"} {
		p := &Public{DB: s.DB, Check: s, On: true, origin: func(string) string { return to }, room: func() bool { return true }}
		p.init()
		p.start(context.Background(), "inside.dev", "1.1.1.1", "", false)
		v := settle(t, p, "inside.dev")
		if v.State == "ok" && v.Report.Verdict.State != "unreachable" {
			t.Errorf("%s: looked inside: %+v", to, v.Report.Verdict)
		}
	}
	if hit.Load() != 0 {
		t.Fatal("reached a private address")
	}
}

func settle(t *testing.T, p *Public, host string) PublicView {
	t.Helper()
	for i := 0; i < 1500; i++ {
		if v := p.view(context.Background(), host); v.State != "checking" {
			return v
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never finished")
	return PublicView{}
}

func newPublic(t *testing.T) (*Public, *shop, *http.ServeMux) {
	s, x, mux := newService(t)
	p := &Public{DB: s.DB, Check: s, On: true, origin: func(string) string { return x.srv.URL }, ended: func(string) (string, string) { return "127.0.0.1", "" }, room: func() bool { return true }, Operator: func(r *http.Request) bool { return r.Header.Get("X-Op") != "" }}
	p.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h }, func(h http.HandlerFunc) http.HandlerFunc { return h })
	return p, x, mux
}

func TestPublicCheck(t *testing.T) {
	p, x, mux := newPublic(t)
	x.home = strings.Replace(spaHome, "</head>", `<script src="https://app.clearlook.dev/s/latest/w.js" data-key="pk_live_secretish"></script></head>`, 1)
	code, out := call(mux, "POST", "/api/check", `{"url":"https://www.shop.dev/menu"}`)
	if code != 200 || out["host"] != "shop.dev" || out["state"] != "checking" {
		t.Fatalf("%d %v", code, out)
	}
	v := settle(t, p, "shop.dev")
	if v.State != "ok" || !v.Fresh || v.Report.Verdict.State != "problem" || v.Report.Verdict.Cause != "A6" {
		t.Fatalf("%+v %+v", v, v.Report)
	}
	if v.Report.Script != "elsewhere" || v.Report.Installed || len(v.Report.Tracker) != 0 || len(v.Report.Stages) != 4 {
		t.Errorf("an outside report: %+v", v.Report)
	}
	for _, s := range v.Report.Stages[1:] {
		if s.Number != "" || !strings.Contains(s.Note, "Clearlook") {
			t.Errorf("%s says %q %q", s.ID, s.Number, s.Note)
		}
	}
	// from outside nobody's visits are known, so nothing may count them or speak of them
	for _, i := range append(append([]Issue{}, v.Report.Issues...), v.Report.Possible...) {
		if i.Affected != 0 || i.Source == SrcVisitors || strings.Contains(i.ConfidenceWhy, "your visits") || strings.Contains(i.PromptAgent, "site's analytics") {
			t.Errorf("%s claims visits: %d %s %q", i.ID, i.Affected, i.Source, i.ConfidenceWhy)
		}
	}
	b, _ := json.Marshal(v)
	if bytes.Contains(b, []byte("pk_live")) {
		t.Error("another site's key is in a public report")
	}
	// a robots.txt and headers written to fill the disk
	x.set(func() {
		x.robots = "User-agent: *\nDisallow: /nothing\nUser-agent: GPTBot\nUser-agent: ClaudeBot\nDisallow: / #" + strings.Repeat("x", 400<<10)
	})
	p.start(context.Background(), "wide.dev", "3.3.3.3", "", false)
	if v := settle(t, p, "wide.dev"); v.State != "ok" || len(p.row(context.Background(), "wide.dev").report) > 200<<10 {
		t.Errorf("%s %d", v.State, len(p.row(context.Background(), "wide.dev").report))
	}
	x.set(func() { x.robots = "" })
	// asked again within a day: the same report, and nobody's limit is touched
	n := x.asked["/"]
	for i := 0; i < 8; i++ {
		if code, out := call(mux, "POST", "/api/check", `{"url":"shop.dev"}`); code != 200 || out["state"] != "ok" {
			t.Fatalf("%d %v", code, out)
		}
	}
	if x.asked["/"] != n {
		t.Error("a kept report was checked again")
	}
	// the picture a shared link shows
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("GET", "/api/check/shop.dev/card.png", nil))
	if m, err := png.Decode(rec.Body); err != nil || m.Bounds().Dx() != 1200 || m.Bounds().Dy() != 630 {
		t.Errorf("card: %v", err)
	}
	// nothing about who asked is written down
	var cols string
	p.DB.QueryRow(`SELECT group_concat(name) FROM pragma_table_info('public_checks')`).Scan(&cols)
	if cols != "host,final_host,first_at,ran_at,state,runs,report,hidden" {
		t.Error(cols)
	}
}

// a page written to hurt: deep nesting, endless attributes, no end, a tarpit of redirects
func TestPublicHostilePages(t *testing.T) {
	for name, body := range map[string]string{
		"nested":     strings.Repeat("<div><b><i>", 180000),
		"table":      strings.Repeat("<table><a>", 190000),
		"attributes": "<html " + strings.Repeat("a=b ", 500000) + ">",
		"ld":         "<script type=application/ld+json>" + strings.Repeat("[", 1900000) + "</script>",
		"bytes":      strings.Repeat("\x00\xff<", 600000),
		"roots":      strings.Repeat(`<div id=root>`, 500) + strings.Repeat(`<p id=root>a</p>`, 110000),
		"headings":   strings.Repeat("<h1>", 450000),
		"styling": func() string { // each open tag is repeated inside every paragraph after it
			var b strings.Builder
			for i := 0; i < 480; i++ {
				fmt.Fprintf(&b, "<b x=%d>", i)
			}
			return b.String() + strings.Repeat("<p>a", 400000)
		}(),
		"rejoined": "<p>" + func() string {
			var b strings.Builder
			for i := 0; i < 400; i++ {
				fmt.Fprintf(&b, "<<b>b a%d>", i)
			}
			return b.String()
		}() + strings.Repeat("<p>a", 100000),
		"svg": "<svg><title>" + func() string {
			var b strings.Builder
			for i := 0; i < 400; i++ {
				fmt.Fprintf(&b, "<b a%d>", i)
			}
			return b.String()
		}() + strings.Repeat("<p>a", 100000),
		"meta": strings.Repeat(`<meta name=description content="`+strings.Repeat("d", 1<<19)+`"><meta name=robots content="`+strings.Repeat("r", 1<<19)+`">`, 2) + strings.Repeat(`<meta property="og:x" content=y>`, 100),
	} {
		p, x, _ := newPublic(t)
		x.home = body
		was := time.Now()
		p.start(context.Background(), "bad.dev", "1.1.1.1", "", false)
		v := settle(t, p, "bad.dev")
		if took := time.Since(was); took > 8*time.Second || v.State != "ok" {
			t.Errorf("%s: %s after %v", name, v.State, took)
		} else {
			t.Log(name, took)
		}
		if b, _ := json.Marshal(v); len(b) > 200<<10 {
			t.Errorf("%s: a report of %d KB", name, len(b)>>10)
		}
	}
}

func TestPublicHealthyAndDown(t *testing.T) {
	p, x, _ := newPublic(t)
	p.start(context.Background(), "fine.dev", "1.1.1.1", "", false)
	if v := settle(t, p, "fine.dev"); v.State != "ok" || v.Report.Verdict.State == "not_installed" {
		t.Errorf("%+v", v.Report.Verdict)
	}
	x.srv.Close()
	p.start(context.Background(), "down.dev", "1.1.1.1", "", false)
	v := settle(t, p, "down.dev")
	if v.State != "ok" || v.Report.Verdict.State != "unreachable" {
		t.Fatalf("%+v", v)
	}
	// a site that was down is looked at again soon, not a day later
	p.Check.Now = func() time.Time { return at.Add(16 * time.Minute) }
	if v := p.view(context.Background(), "down.dev"); v.Fresh {
		t.Error("an outage is kept a day")
	}
}

func TestPublicLimits(t *testing.T) {
	p, _, _ := newPublic(t)
	ctx := context.Background()
	for i := 0; i < perIPHour; i++ {
		if r := p.start(ctx, fmt.Sprintf("a%d.dev", i), "1.1.1.1", "", false); r != nil {
			t.Fatal(i, r)
		}
	}
	if r := p.start(ctx, "b.dev", "1.1.1.1", "", false); r == nil || r.Code != "too_many" {
		t.Fatal(r)
	}
	if r := p.start(ctx, "b.dev", "2.2.2.2", "", false); r != nil {
		t.Fatal("someone else is held up", r)
	}
	for i := 0; i < 5; i++ {
		settle(t, p, fmt.Sprintf("a%d.dev", i))
	}
	settle(t, p, "b.dev")
	var clock atomic.Pointer[time.Time]
	set := func(x time.Time) time.Time { clock.Store(&x); return x }
	now := set(at)
	p.Check.Now = func() time.Time { return *clock.Load() }
	// 20 a day
	p.mu.Lock()
	for i := 0; i < 15; i++ {
		p.hits["ip|1.1.1.1"] = append(p.hits["ip|1.1.1.1"], now.Add(-time.Minute))
	}
	p.mu.Unlock()
	now = set(now.Add(2 * time.Hour))
	if r := p.start(ctx, "c.dev", "1.1.1.1", "", false); r == nil || !strings.Contains(r.Message, "tomorrow") {
		t.Fatal(r)
	}
	now = set(now.Add(23 * time.Hour))
	if r := p.start(ctx, "c.dev", "1.1.1.1", "", false); r != nil {
		t.Fatal(r)
	}
	// 3 an hour a site, whoever asks
	p.mu.Lock()
	p.hits["host|d.dev"] = []time.Time{now, now, now}
	p.mu.Unlock()
	if r := p.start(ctx, "d.dev", "9.9.9.9", "", false); r == nil || r.Code != "site_busy" {
		t.Fatal(r)
	}
	if r := p.start(ctx, "made-up.d.dev", "9.9.9.9", "", false); r == nil || r.Code != "site_busy" {
		t.Fatal("a subdomain gets round the site's limit", r)
	}
	if owner("a.vercel.app") == owner("b.vercel.app") || owner("x.shop.co.uk") != "shop.co.uk" {
		t.Error("owner")
	}
	p.Hourly = 1
	if r := p.start(ctx, "e.dev", "9.9.9.9", "", false); r == nil || r.Code != "busy" {
		t.Fatal(r)
	}
	p.Hourly, p.room = 0, func() bool { return false }
	if r := p.start(ctx, "e.dev", "9.9.9.9", "", false); r == nil || r.Code != "busy" {
		t.Fatal(r)
	}
	settle(t, p, "c.dev")
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "[2001:db8:1:2:aaaa::1]:5"
	if network(r) != "2001:db8:1:2::/64" {
		t.Error(network(r))
	}
}

func TestPublicPersonAndUnsafe(t *testing.T) {
	p, _, mux := newPublic(t)
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "POST":
			r.ParseForm()
			if r.PostForm.Get("remoteip") != "" {
				t.Error("who is asking was sent")
			}
			fmt.Fprintf(w, `{"success":%v,"hostname":%q}`, r.PostForm.Get("secret") == "s" && strings.HasPrefix(r.PostForm.Get("response"), "good"), strings.TrimPrefix(r.PostForm.Get("response"), "good@"))
		case strings.Contains(r.URL.Query().Get("uri"), "bad.dev"):
			fmt.Fprint(w, `{"threat":{"threatTypes":["SOCIAL_ENGINEERING"]}}`)
		default:
			fmt.Fprint(w, `{}`)
		}
	}))
	defer google.Close()
	p.Secret, p.VerifyURL, p.Sites, p.RiskKey, p.RiskURL = "s", google.URL, []string{"https://clearlook.dev"}, "k", google.URL
	for _, tok := range []string{"", "nope", "good@evil.dev"} {
		if code, out := call(mux, "POST", "/api/check", `{"url":"shop.dev","token":"`+tok+`"}`); code != 403 || out["code"] != "person" {
			t.Errorf("%q: %d %v", tok, code, out)
		}
	}
	if code, _ := call(mux, "POST", "/api/check", `{"url":"shop.dev","token":"good@clearlook.dev"}`); code != 200 {
		t.Error(code)
	}
	if v := settle(t, p, "shop.dev"); v.State != "ok" {
		t.Errorf("%+v", v)
	}
	call(mux, "POST", "/api/check", `{"url":"bad.dev","token":"good@clearlook.dev"}`)
	if v := settle(t, p, "bad.dev"); v.State != "refused" || v.Refused.Code != "flagged" || v.Report != nil {
		t.Errorf("%+v", v)
	}
}

func TestPublicOwner(t *testing.T) {
	p, x, mux := newPublic(t)
	ctx := context.Background()
	p.start(ctx, "shop.dev", "1.1.1.1", "", false)
	if v := settle(t, p, "shop.dev"); v.State != "ok" {
		t.Fatal(v)
	}
	// not theirs until the homepage carries their key
	put := func(script string) {
		p.DB.Exec(`DELETE FROM diagnosis_runs`)
		if _, err := p.DB.Exec(`INSERT INTO diagnosis_runs (project_id, ran_at, rules_version, state, report) VALUES (1, '2026-12-01T00:00:00Z', '1', 'healthy', json_object('site', 'https://www.shop.dev', 'script', ?))`, script); err != nil {
			t.Fatal(err)
		}
	}
	put("elsewhere")
	if code, _ := call(mux, "POST", "/api/projects/1/diagnosis/public", `{"hidden":true}`); code != 403 {
		t.Error("someone else hid it", code)
	}
	put("here")
	if code, out := call(mux, "POST", "/api/projects/1/diagnosis/public", `{"hidden":true}`); code != 200 || out["hidden"] != true {
		t.Error(code, out)
	}
	if _, out := call(mux, "GET", "/api/check/shop.dev", ""); out["state"] != "refused" || out["report"] != nil {
		t.Error(out)
	}
	if code, _ := call(mux, "POST", "/api/check", `{"url":"shop.dev"}`); code != 403 {
		t.Error("a hidden site was checked", code)
	}
	if code, _ := call(mux, "GET", "/api/check/shop.dev/card.png", ""); code != 404 {
		t.Error("the picture still shows", code)
	}
	call(mux, "POST", "/api/projects/1/diagnosis/public", `{"hidden":false}`)
	if _, out := call(mux, "GET", "/api/check/shop.dev", ""); out["state"] != "none" {
		t.Error(out)
	}
	// two lines in robots.txt do the same, with no account, and take the old report away
	p.start(ctx, "again.dev", "1.1.1.1", "", false)
	settle(t, p, "again.dev")
	p.DB.Exec(`UPDATE public_checks SET ran_at = '2020-01-01T00:00:00Z' WHERE host = 'again.dev'`)
	x.set(func() { x.robots = "User-agent: Clearlook-Check\nDisallow: /\n" })
	p.start(ctx, "again.dev", "1.1.1.1", "", false)
	if v := settle(t, p, "again.dev"); v.State != "refused" || v.Refused.Code != "private" {
		t.Errorf("%+v", v)
	}
	if r := p.row(ctx, "again.dev"); r.report != "{}" {
		t.Error("the old report is still there")
	}
	// a report under a day old goes at once when the site says so, and only then
	x.set(func() { x.robots = "" })
	p.mu.Lock()
	delete(p.failed, "again.dev")
	p.mu.Unlock()
	p.start(ctx, "again.dev", "1.1.1.1", "", false)
	if v := settle(t, p, "again.dev"); v.State != "ok" || !v.Fresh {
		t.Fatalf("%+v", v)
	}
	if code, out := call(mux, "POST", "/api/check/again.dev/private", ""); code != 409 || p.view(ctx, "again.dev").State != "ok" {
		t.Error("a stranger took a report down", code, out)
	}
	x.set(func() { x.robots = "User-agent: Clearlook-Check\nDisallow: /\n" })
	if code, out := call(mux, "POST", "/api/check/again.dev/private", ""); code != 200 || out["state"] != "refused" {
		t.Error(code, out)
	}
	if p.row(ctx, "again.dev").report != "{}" {
		t.Error("still kept")
	}
	// the owner may have it made again early
	x.set(func() { x.robots = "" })
	if code, out := call(mux, "POST", "/api/projects/1/diagnosis/public", `{"refresh":true}`); code != 200 || out["refreshing"] != true {
		t.Error(code, out)
	}
	if v := settle(t, p, "shop.dev"); v.State != "ok" {
		t.Error(v)
	}
	// the * group is for crawlers in general, not for this
	if ParseRobots(200, "User-agent: *\nDisallow: /").Refuses("Clearlook-Check") {
		t.Error("* counted as a refusal")
	}
	if code, _ := call(mux, "GET", "/api/instance/public-check", ""); code != 403 {
		t.Error("anyone can read the numbers", code)
	}
	req := httptest.NewRequest("GET", "/api/instance/public-check", nil)
	req.Header.Set("X-Op", "1")
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	var n map[string]any
	json.Unmarshal(rec.Body.Bytes(), &n)
	if rec.Code != 200 || n["sites"] != 2.0 {
		t.Error(rec.Code, n)
	}
}

// a site the owner hid stays hidden however another site's redirect spells it
func TestPublicHiddenUnderAnotherSpelling(t *testing.T) {
	p, _, _ := newPublic(t)
	for _, host := range []string{"victim.com", "victim.com.", "WWW.Victim.com.", "victim.com:443"} {
		if got, why := PublicHost(host); got != "victim.com" || why != "" {
			t.Errorf("%q is read as %q %q", host, got, why)
		}
	}
	p.hide(context.Background(), "victim.com", "owner")
	was := p.ended
	p.ended = func(string) (string, string) { return PublicHost("www.VICTIM.com.") }
	p.start(context.Background(), "evil.dev", "1.1.1.1", "", false)
	if v := settle(t, p, "evil.dev"); v.State != "refused" || v.Report != nil {
		t.Errorf("a hidden site shows under another name: %+v", v)
	}
	p.ended = was
	// a check that didn't finish leaves the earlier report up
	ctx := context.Background()
	p.start(ctx, "shop.dev", "1.1.1.1", "", false)
	settle(t, p, "shop.dev")
	p.mu.Lock()
	p.failed["shop.dev"] = refusals["failed"]
	p.mu.Unlock()
	if v := p.view(ctx, "shop.dev"); v.State != "ok" {
		t.Error(v.State)
	}
}
