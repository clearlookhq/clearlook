package admin

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
)

func TestDetect(t *testing.T) {
	cases := map[string]string{
		`<link href="/wp-content/themes/x/style.css">`:                            "wordpress",
		`<script src="https://cdn.shopify.com/s/files/1/x.js"></script>`:          "shopify",
		`<html data-wf-site="abc" data-wf-page="d">`:                              "webflow",
		`<meta name="generator" content="Framer 4b2">`:                            "framer",
		`<img src="https://static.wixstatic.com/media/a.png">`:                    "wix",
		`<link href="https://static1.squarespace.com/static/x.css">`:              "squarespace",
		`<meta name="generator" content="Ghost 5.80">`:                            "ghost",
		`<script src="/_next/static/chunks/main.js"></script>`:                    "nextjs",
		`<div id="__nuxt"></div><script src="/_nuxt/a.js"></script>`:              "nuxt",
		`<astro-island uid="1"></astro-island>`:                                   "astro",
		`<div id="root"></div><script type="module" src="/assets/i.js"></script>`: "spa",
		`<h1>Hello</h1>`: "html",
	}
	for html, want := range cases {
		if got, _, _ := detect(html, http.Header{}); got != want {
			t.Errorf("%q: got %s, want %s", html, got, want)
		}
	}
	if _, gtm, cf := detect(`<script src="https://www.googletagmanager.com/gtm.js?id=GTM-1"></script>`, http.Header{"Cf-Ray": {"x"}}); !gtm || !cf {
		t.Error("gtm and cloudflare not seen")
	}
}

func TestOurKeys(t *testing.T) {
	html := `<script defer src="https://a.b/s/0.1.0/w.js" data-key="pk_live_abcdefgh123"></script><script data-key="pk_other_zzzzzzzz" src="/x.js"></script>`
	k := ourKeys(html)
	if len(k) != 1 || k[0] != "pk_live_abcdefgh123" {
		t.Fatalf("keys %v", k)
	}
}

func TestSiteURLAndPrivate(t *testing.T) {
	for in, ok := range map[string]bool{"example.com": true, "https://a.example.com/x": true, "ftp://a.com": false, "nodot": false, "": false, "http://u:p@a.com": false} {
		if _, err := siteURL(in); (err == nil) != ok {
			t.Errorf("siteURL(%q) ok=%v", in, err == nil)
		}
	}
	for ip, pub := range map[string]bool{"8.8.8.8": true, "127.0.0.1": false, "10.1.2.3": false, "169.254.169.254": false, "100.64.1.1": false, "::1": false, "fd00::1": false, "::ffff:127.0.0.1": false, "2606:4700::1111": true} {
		if publicOnly(netip.MustParseAddr(ip)) != pub {
			t.Errorf("publicOnly(%s) != %v", ip, pub)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<meta name="generator" content="WordPress 6.6">`))
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	if _, _, _, err := fetchSite(context.Background(), u, false); err != errInternal {
		t.Errorf("loopback fetch allowed: %v", err)
	}
	html, _, _, err := fetchSite(context.Background(), u, true)
	if err != nil || html == "" {
		t.Fatalf("local fetch: %v", err)
	}
}
