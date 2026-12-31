package diagnosis

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/safehttp"
)

func local(t *testing.T) *Fetcher {
	was := safehttp.AllowPrivate
	safehttp.AllowPrivate = true
	t.Cleanup(func() { safehttp.AllowPrivate = was })
	return &Fetcher{Gap: time.Millisecond}
}

func TestRobots(t *testing.T) {
	r := ParseRobots(200, "\ufeffUser-agent: *\nDisallow: /private\nAllow: /private/open\nDisallow: /*.pdf$\n\nUser-agent: OAI-SearchBot\nUser-agent: PerplexityBot\nDisallow: / # keep out\n\nUser-Agent: perplexitybot\nAllow: /docs\n\n# BEGIN Cloudflare Managed content\nUser-agent: GPTBot\nDisallow: /\n# END Cloudflare Managed Content\nUser-agent: ClaudeBot\nDisallow:\nSitemap: https://x.com/s.xml\n")
	for _, c := range []struct {
		bot, path string
		ok        bool
		line      int
	}{
		{"Googlebot", "/", true, 0}, {"Googlebot", "/private/a", false, 2}, {"Googlebot", "/private/open/a", true, 3},
		{"Googlebot", "/a/b.pdf", false, 4}, {"Googlebot", "/a/b.pdf?x", true, 0},
		{"OAI-SearchBot", "/", false, 8}, {"PerplexityBot", "/", false, 8}, {"PerplexityBot", "/docs/a", true, 11},
		{"GPTBot", "/", false, 15}, {"ClaudeBot", "/private", true, 0},
	} {
		d := r.Check(c.bot, c.path)
		if d.Allowed != c.ok || d.Line != c.line {
			t.Errorf("%s %s: %+v, want %v line %d", c.bot, c.path, d, c.ok, c.line)
		}
	}
	if !r.Check("GPTBot", "/").Cloudflare || r.Check("OAI-SearchBot", "/").Cloudflare {
		t.Error("only Cloudflare's own block is Cloudflare's")
	}
	if len(r.Sitemaps) != 1 {
		t.Error("sitemap missed")
	}
	if !ParseRobots(404, "").Check("Googlebot", "/").Allowed {
		t.Error("no robots.txt allows everything")
	}
	if d := ParseRobots(503, "").Check("Googlebot", "/"); d.Allowed || d.Reason != "unreachable" {
		t.Errorf("a broken robots.txt: %+v", d)
	}
	if !ParseRobots(200, "<!DOCTYPE html><p>User-agent: *\nDisallow: /").Check("Googlebot", "/").Allowed {
		t.Error("a page is not a robots.txt")
	}
	if !ParseRobots(200, "User-agent: *\nDisallow: /a\nAllow: /a").Check("x", "/a").Allowed {
		t.Error("allow wins a tie")
	}
}

// the SSRF list: none of these may ever be reached, whatever name or redirect leads there
func TestNeverInside(t *testing.T) {
	was := safehttp.AllowPrivate
	safehttp.AllowPrivate = true // even where a self-hoster may watch private addresses
	defer func() { safehttp.AllowPrivate = was }()
	hit := false
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer inside.Close()
	f := &Fetcher{PublicOnly: true, Gap: time.Millisecond, Timeout: 3 * time.Second}
	for _, u := range []string{inside.URL, "http://127.0.0.1/", "http://[::1]/", "http://[::ffff:127.0.0.1]/", "http://[::ffff:169.254.169.254]/latest/meta-data/",
		"http://169.254.169.254/latest/meta-data/", "http://10.0.0.1/", "http://192.168.1.1/", "http://172.16.0.1/", "http://100.64.0.1/", "http://2130706433/", "http://0x7f.1/", "http://0.0.0.0/",
		"http://localhost/", "http://[fd00::1]/", "http://[fe80::1]/", "http://224.0.0.1/", "http://example.com:22/", "http://user:pw@example.com/", "ftp://example.com/", "file:///etc/passwd", "gopher://x/"} {
		if got := f.Get(context.Background(), u); got.Problem == "" {
			t.Errorf("%s was fetched: %d", u, got.Status)
		}
	}
	if hit {
		t.Fatal("a private server was reached")
	}
	// metadata is refused even when private addresses are allowed, and through a redirect
	f2 := &Fetcher{Gap: time.Millisecond, Timeout: 3 * time.Second}
	hop := httptest.NewServer(http.RedirectHandler("http://169.254.169.254/latest/", 302))
	defer hop.Close()
	if got := f2.Get(context.Background(), hop.URL); got.Problem != "private" || len(got.Chain) != 1 {
		t.Fatalf("redirect to metadata: %+v", got)
	}
}

func TestFetch(t *testing.T) {
	f := local(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.UserAgent(), Mark) || r.Header.Get("Cookie") != "" {
			t.Errorf("ua %q cookie %q", r.UserAgent(), r.Header.Get("Cookie"))
		}
		http.SetCookie(w, &http.Cookie{Name: "a", Value: "b"})
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, "<h1>Hi</h1>")
	})
	mux.Handle("/a", http.RedirectHandler("/b", 301))
	mux.Handle("/b", http.RedirectHandler("/ok", 302))
	mux.Handle("/loop", http.RedirectHandler("/loop2", 302))
	mux.Handle("/loop2", http.RedirectHandler("/loop", 302))
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, 3<<20)) })
	s := httptest.NewServer(mux)
	defer s.Close()
	ctx := context.Background()
	if g := f.Get(ctx, s.URL+"/a"); !g.OK() || len(g.Chain) != 3 || g.Chain[0].Status != 301 || !strings.HasSuffix(g.URL, "/ok") {
		t.Fatalf("chain: %+v", g)
	}
	if g := f.As(ctx, s.URL+"/ok", "GPTBot/1.2"); !g.OK() {
		t.Fatal("as a crawler")
	}
	if g := f.Get(ctx, s.URL+"/loop"); !g.Loop {
		t.Fatalf("loop: %+v", g)
	}
	if g := f.Get(ctx, s.URL+"/big"); !g.Cut || len(g.Body) != maxBody {
		t.Fatalf("big: %d", len(g.Body))
	}
	tls := httptest.NewTLSServer(mux)
	defer tls.Close()
	if g := f.Get(ctx, tls.URL+"/ok"); g.Problem != "certificate" {
		t.Fatalf("self-signed: %+v", g.Problem)
	}
	if g := f.Get(ctx, "http://no-such-name.invalid/"); g.Problem != "dns" {
		t.Fatalf("no such name: %q", g.Problem)
	}
	polite := &Fetcher{Gap: 150 * time.Millisecond}
	t0 := time.Now()
	polite.Get(ctx, s.URL+"/ok")
	polite.Get(ctx, s.URL+"/ok")
	if time.Since(t0) < 140*time.Millisecond {
		t.Fatal("two requests at once to one site")
	}
}

const spa = `<!doctype html><html><head><title>Shop</title><script type="module" src="/assets/index-Ab12Cd34.js"></script></head><body><noscript>You need to enable JavaScript to run this app and see the many words here.</noscript><div id="root"></div></body></html>`

func TestPage(t *testing.T) {
	h := http.Header{"Content-Type": {"text/html"}}
	p := ReadPage([]byte(spa), h, "https://shop.example/")
	if e, sure := p.Empty(50, false); !e || !sure || p.Words != 0 || p.Container != "#root" {
		t.Fatalf("client-rendered: %+v", p)
	}
	if Platform(h, p, "shop.example") != "vite" || Platform(h, p, "x.lovable.app") != "lovable" {
		t.Fatal("platform")
	}
	ssr := `<html><head><title>Bakery</title><meta name=description content="Fresh"><meta name="robots" content="index, NoIndex"><link rel=canonical href="/home"><link rel="shortcut icon" href="/f.ico"><meta name=viewport content="width=device-width">
	<meta property="og:title" content="Bakery"><script type="application/ld+json">{"@graph":[{"@type":"Bakery","name":"B","address":"1 St"}]}</script><script type="application/ld+json">{oops</script></head>
	<body><div id="__next"><h1>Bread <b>daily</b></h1><p>` + strings.Repeat("word ", 60) + `</p><img src="http://x.com/a.png"><a href="/menu/?a=1#b">Menu</a><a href="https://www.shop.example/about">About</a><a href="https://other.com/x">x</a></div><script src="/_next/static/a.js"></script></body></html>`
	p = ReadPage([]byte(ssr), h, "https://shop.example/")
	if e, _ := p.Empty(50, true); e || p.Container != "" {
		t.Fatalf("server-rendered read as empty: %+v", p)
	}
	if p.H1[0] != "Bread daily" || p.Canonical != "https://shop.example/home" || p.NoIndex != "tag" || p.Icon == "" || !p.Viewport || len(p.Links) != 2 || len(p.Mixed) != 1 || p.JSONLDBroken != 1 || !p.Local || len(p.LocalMissing) != 2 {
		t.Fatalf("%+v links %v", p, p.Links)
	}
	if Platform(h, p, "shop.example") != "nextjs" {
		t.Fatal("next.js")
	}
	// a picture-only page with a title isn't called empty, and a page without spaces isn't either
	if e, _ := ReadPage([]byte(`<title>Art</title><img src=a.png>`), h, "https://a.b/").Empty(50, false); e {
		t.Fatal("a picture page")
	}
	if w := countWords(strings.Repeat("東京のパン屋", 20)); w < 50 {
		t.Fatalf("Japanese: %d", w)
	}
	// headers: for Google or everyone, not for another crawler
	if ReadPage(nil, http.Header{"X-Robots-Tag": {"otherbot: noindex"}}, "https://a.b/").NoIndex != "" || ReadPage(nil, http.Header{"X-Robots-Tag": {"googlebot: noindex"}}, "https://a.b/").NoIndex != "header" ||
		ReadPage(nil, http.Header{"X-Robots-Tag": {"noindex, nofollow"}}, "https://a.b/").NoIndex != "header" {
		t.Fatal("X-Robots-Tag")
	}
}

func TestAccess(t *testing.T) {
	now := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	agent := func(n string) Agent {
		for _, a := range R.Agents {
			if a.Name == n {
				return a
			}
		}
		t.Fatal(n)
		return Agent{}
	}
	open := ParseRobots(404, "")
	page := &Fetched{Status: 200, Header: http.Header{}}
	no := &Fetched{Status: 403, Header: http.Header{}}
	challenge := &Fetched{Status: 503, Header: http.Header{"Cf-Mitigated": {"challenge"}}}
	visited := Seen{Reports: true, Last: map[string]time.Time{"OAI-SearchBot": now.Add(-48 * time.Hour)}}
	for _, c := range []struct {
		name  string
		a     string
		r     *Robots
		bot   *Fetched
		seen  Seen
		want  string
		hides bool
	}{
		{"a passed test is never Allowed", "OAI-SearchBot", open, page, Seen{}, Unknown, false},
		{"a real visit is", "OAI-SearchBot", open, page, visited, Allowed, false},
		{"a real visit beats a refused test", "OAI-SearchBot", open, no, visited, Allowed, false},
		{"refused by the host", "PerplexityBot", open, no, Seen{}, BlockedHost, true},
		{"challenged by the host", "PerplexityBot", open, challenge, Seen{}, BlockedHost, true},
		{"training blocked is not a problem", "GPTBot", open, no, Seen{}, BlockedHost, false},
		{"search engines are checked by address", "Googlebot", open, no, Seen{}, Unknown, false},
		{"no visit in a month", "PerplexityBot", open, page, visited, Probably, false},
		{"robots.txt", "OAI-SearchBot", ParseRobots(200, "User-agent: OAI-SearchBot\nDisallow: /"), page, visited, BlockedRobots, true},
	} {
		got := AccessFor(agent(c.a), c.r, c.bot, page, c.seen, now)
		if got.Status != c.want || got.Hidden() != c.hides {
			t.Errorf("%s: %+v", c.name, got)
		}
		if c.want == BlockedRobots && (got.Line != 2 || got.Text != "Disallow: /") {
			t.Errorf("the exact line: %+v", got)
		}
	}
	// the whole site down is not the host blocking crawlers
	if got := AccessFor(agent("PerplexityBot"), open, no, no, Seen{}, now); got.Status != Unknown {
		t.Errorf("down for everyone: %+v", got)
	}
	r := &Ranges{nets: map[string][]netip.Prefix{"GPTBot": {netip.MustParsePrefix("132.196.86.0/24")}}}
	if !r.Verify("GPTBot", "132.196.86.9") || !r.Verify("GPTBot", "::ffff:132.196.86.9") || r.Verify("GPTBot", "1.2.3.4") || r.Verify("ClaudeBot", "132.196.86.9") || r.Verify("GPTBot", "x") {
		t.Error("published addresses")
	}
}
