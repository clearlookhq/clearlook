// Package security answers "Am I safe?" for a project's website (PRD 31, SEC-02, SEC-03, SEC-07,
// SEC-29). Nothing here probes or attacks. Two tiers (PRD 31.5.2):
//
//	lightning         any site the team adds: one TLS handshake set and one GET of /, as a browser would
//	verified passive  only once the organisation has proven the domain (verify.go): DNS and email checks
//
//	https     a working certificate and how long it has left, old protocol versions, the
//	          http-to-https redirect, HSTS
//	headers   the security headers browsers act on
//	cookies   Secure, HttpOnly and SameSite on cookies the home page sets
//	software  version banners that tell attackers what to try
//	email     SPF and DMARC, so nobody can send mail as the domain (verified)
//	dns       CAA (who may issue certificates) and DNSSEC (verified)
//
// Each finding says what is wrong, why it matters and how to fix it, in plain words.
package security

import (
	"context"
	"crypto/tls"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/publicsuffix"
)

// Finding is one result. Severity "pass" findings are the checks that passed.
type Finding struct {
	ID       string `json:"id"`
	Area     string `json:"area"`     // https | headers | cookies | software | email | dns | files
	Severity string `json:"severity"` // high | medium | low | info (could not tell) | pass
	Title    string `json:"title"`
	Why      string `json:"why,omitempty"`
	Fix      string `json:"fix,omitempty"`
	Evidence string `json:"evidence,omitempty"`
}

// Report is one run.
type Report struct {
	URL      string    `json:"url"`
	Host     string    `json:"host"`
	Domain   string    `json:"domain"`
	At       time.Time `json:"at"`
	Score    int       `json:"score"`
	Grade    string    `json:"grade"`
	Findings []Finding `json:"findings"`
	Error    string    `json:"error,omitempty"`
	Verified bool      `json:"verified"`          // the verified passive checks ran
	Locked   []string  `json:"locked,omitempty"`  // the checks proving the domain would add
	FilesAt  time.Time `json:"files_at,omitzero"` // when the exposed-file list was last requested
}

// Checker holds what the checks need from outside; zero values work.
type Checker struct {
	AllowLocal bool                                                           // development: allow private addresses
	DoH        func(ctx context.Context, name, typ string) (dohAnswer, error) // DNS over HTTPS (tests replace it)
	Resolver   *net.Resolver
	Resolvers  []Resolver                                               // the resolvers a DNS verification asks; nil = DefaultResolvers
	TLS        *tls.Config                                              // tests: trust a test server's certificate
	Port       string                                                   // tests: the port verification fetches use (":8443"); empty = 443
	Transport  http.RoundTripper                                        // tests: replaces the network; nil = the real one
	Gap        time.Duration                                            // between exposed-file requests; 0 = one second
	TXT        func(ctx context.Context, name string) ([]string, error) // tests: DKIM lookups; nil = the resolver
}

// Options say what a run may do (PRD 31.5.2): the verified checks only on a proven domain.
type Options struct {
	Verified bool
	Files    bool     // also request the exposed-file list (weekly, and on "Check again")
	DKIM     []string // selectors the owner named, tried before the usual ones
}

const userAgent = "Mozilla/5.0 (compatible; Clearlook-security/0.1; +https://clearlook.dev/scanner-info)"

func (c *Checker) scheme() string { return "https" }
func (c *Checker) port() string   { return c.Port }

var errPrivate = errors.New("that address is on a private network")

func (c *Checker) dialer() *net.Dialer {
	return &net.Dialer{Timeout: 6 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil {
			return err
		}
		if !c.AllowLocal && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsUnspecified() || ip.IsMulticast() || !ip.IsGlobalUnicast()) {
			return errPrivate
		}
		return nil
	}}
}

func (c *Checker) client(follow bool, tc *tls.Config) *http.Client {
	tr := &http.Transport{DialContext: c.dialer().DialContext, TLSHandshakeTimeout: 6 * time.Second, ResponseHeaderTimeout: 8 * time.Second, Proxy: nil, TLSClientConfig: tc}
	cl := &http.Client{Transport: tr, Timeout: 15 * time.Second}
	if c.Transport != nil {
		cl.Transport = c.Transport
	}
	if !follow {
		cl.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	} else {
		cl.CheckRedirect = func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			return nil
		}
	}
	return cl
}

func get(ctx context.Context, cl *http.Client, u string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "text/html,*/*")
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	return resp, nil
}

// Check runs the lightning tier on a site's address, and with verified (the organisation has
// proven the domain, PRD 31.5) the verified passive checks too.
func (c *Checker) Check(ctx context.Context, raw string, o Options) Report {
	r := Report{URL: raw, At: time.Now().UTC(), Verified: o.Verified}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		r.Error = "That is not a web address."
		return r
	}
	r.Host = strings.ToLower(u.Hostname())
	r.Domain, _ = publicsuffix.EffectiveTLDPlusOne(r.Host)
	if r.Domain == "" {
		r.Domain = r.Host
	}
	add := func(f Finding) { r.Findings = append(r.Findings, f) }

	// https: does it work at all, and the page we read headers from
	page, err := get(ctx, c.client(true, nil), "https://"+r.Host+"/")
	if err != nil {
		var cv *tls.CertificateVerificationError
		switch {
		case errors.Is(err, errPrivate):
			r.Error = "That address is on a private network, so it cannot be checked from here."
			return r
		case errors.As(err, &cv):
			add(Finding{ID: "tls_invalid", Area: "https", Severity: "high", Title: "Your certificate is not trusted",
				Why: "Browsers show a full-page warning, and most visitors leave.", Fix: "Renew the certificate, or turn on automatic HTTPS at your host (Let's Encrypt is free).", Evidence: shortErr(err)})
		default:
			if _, herr := get(ctx, c.client(true, nil), "http://"+r.Host+"/"); herr == nil {
				add(Finding{ID: "no_https", Area: "https", Severity: "high", Title: "Your site does not work over HTTPS",
					Why: "Everything visitors send, like passwords and forms, travels in the open, and browsers mark the site Not secure.", Fix: "Turn on HTTPS at your host. Most hosts do it in one click with a free certificate."})
			} else {
				r.Error = "We could not reach " + r.Host + ": " + shortErr(err)
				return r
			}
		}
	}
	c.checkTLS(ctx, r.Host, add)
	c.checkRedirect(ctx, r.Host, add)
	if page != nil {
		checkHeaders(page.Header, add)
		checkCookies(page.Header, add)
		checkBanners(page.Header, add)
	}
	if o.Verified {
		c.checkEmail(ctx, r.Domain, add)
		c.checkDKIM(ctx, r.Domain, o.DKIM, add)
		c.checkDNS(ctx, r.Domain, add)
		if o.Files && page != nil {
			c.checkFiles(ctx, r.Host, add)
			r.FilesAt = time.Now().UTC()
		}
	} else {
		r.Locked = LockedChecks
	}
	r.Score, r.Grade = grade(r.Findings)
	sort.SliceStable(r.Findings, func(i, j int) bool { return rank[r.Findings[i].Severity] < rank[r.Findings[j].Severity] })
	return r
}

var rank = map[string]int{"high": 0, "medium": 1, "low": 2, "info": 3, "pass": 4}

func grade(fs []Finding) (int, string) {
	score, high := 100, false
	for _, f := range fs {
		switch f.Severity {
		case "high":
			score -= 25
			high = true
		case "medium":
			score -= 8
		case "low":
			score -= 2
		}
	}
	score = max(score, 0)
	g := "F"
	switch {
	case score >= 90:
		g = "A"
	case score >= 80:
		g = "B"
	case score >= 65:
		g = "C"
	case score >= 50:
		g = "D"
	}
	if high && (g == "A" || g == "B") {
		g = "C" // a serious problem never grades well
	}
	return score, g
}

func shortErr(err error) string {
	s := err.Error()
	if i := strings.LastIndex(s, ": "); i >= 0 && len(s) > 120 {
		s = s[i+2:]
	}
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

/* ── https ── */

func (c *Checker) checkTLS(ctx context.Context, host string, add func(Finding)) {
	d := &tls.Dialer{NetDialer: c.dialer(), Config: &tls.Config{ServerName: host}}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
	if err == nil {
		st := conn.(*tls.Conn).ConnectionState()
		conn.Close()
		if len(st.PeerCertificates) > 0 {
			left := int(time.Until(st.PeerCertificates[0].NotAfter).Hours() / 24)
			ev := "Expires " + st.PeerCertificates[0].NotAfter.UTC().Format("2 January 2006")
			switch {
			case left < 7:
				add(Finding{ID: "cert_expiring", Area: "https", Severity: "high", Title: fmt.Sprintf("Your certificate expires in %d days", max(left, 0)),
					Why: "When it expires, browsers block the site with a warning.", Fix: "Renew it now. If your host renews automatically, check that renewal is not failing.", Evidence: ev})
			case left < 21:
				add(Finding{ID: "cert_expiring", Area: "https", Severity: "medium", Title: fmt.Sprintf("Your certificate expires in %d days", left),
					Why: "Automatic renewal usually happens 30 days ahead; this one has not renewed yet.", Fix: "Check your host's certificate settings, or renew by hand.", Evidence: ev})
			default:
				add(Finding{ID: "cert_ok", Area: "https", Severity: "pass", Title: "Your certificate is valid", Evidence: ev})
			}
		}
	}
	// old protocol versions: TLS 1.0 and 1.1 are broken and browsers dropped them in 2020
	old := &tls.Dialer{NetDialer: c.dialer(), Config: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11, InsecureSkipVerify: true}}
	if oc, err := old.DialContext(ctx, "tcp", net.JoinHostPort(host, "443")); err == nil {
		v := oc.(*tls.Conn).ConnectionState().Version
		oc.Close()
		add(Finding{ID: "old_tls", Area: "https", Severity: "medium", Title: "Your server still accepts old, broken TLS versions",
			Why: "TLS 1.0 and 1.1 have known weaknesses. No current browser needs them.", Fix: "Turn off TLS 1.0 and 1.1 in your server or CDN settings; keep TLS 1.2 and 1.3.", Evidence: "Accepted " + tls.VersionName(v)})
	} else {
		add(Finding{ID: "tls_modern", Area: "https", Severity: "pass", Title: "Only modern TLS versions are accepted"})
	}
}

func (c *Checker) checkRedirect(ctx context.Context, host string, add func(Finding)) {
	resp, err := get(ctx, c.client(false, nil), "http://"+host+"/")
	if err != nil {
		return // port 80 closed: nothing to redirect
	}
	loc := resp.Header.Get("Location")
	if resp.StatusCode >= 300 && resp.StatusCode < 400 && strings.HasPrefix(strings.ToLower(loc), "https://") {
		add(Finding{ID: "redirect_ok", Area: "https", Severity: "pass", Title: "Plain http sends visitors to https"})
		return
	}
	add(Finding{ID: "no_redirect", Area: "https", Severity: "medium", Title: "Plain http does not send visitors to https",
		Why: "People who type your address without https stay on an unencrypted page.", Fix: "Turn on 'Always use HTTPS' (Cloudflare) or 'Force HTTPS' at your host.", Evidence: fmt.Sprintf("http://%s/ answered %d", host, resp.StatusCode)})
}

/* ── headers ── */

func checkHeaders(h http.Header, add func(Finding)) {
	hsts := h.Get("Strict-Transport-Security")
	switch {
	case hsts == "":
		add(Finding{ID: "no_hsts", Area: "headers", Severity: "medium", Title: "Browsers are not told to always use HTTPS",
			Why: "Without HSTS, someone on the same Wi-Fi can catch the first, unencrypted visit.", Fix: "Send Strict-Transport-Security: max-age=31536000; includeSubDomains.", Evidence: "No Strict-Transport-Security header"})
	case maxAge(hsts) < 15552000:
		add(Finding{ID: "short_hsts", Area: "headers", Severity: "low", Title: "HTTPS is only remembered for a short time",
			Why: "A short HSTS age protects visitors for days, not months.", Fix: "Raise max-age to 31536000 (one year).", Evidence: hsts})
	default:
		add(Finding{ID: "hsts_ok", Area: "headers", Severity: "pass", Title: "Browsers are told to always use HTTPS"})
	}
	csp := h.Get("Content-Security-Policy")
	if csp == "" {
		add(Finding{ID: "no_csp", Area: "headers", Severity: "low", Title: "No Content-Security-Policy",
			Why: "A policy limits what scripts can run, which blunts most cross-site scripting.", Fix: "Start with Content-Security-Policy-Report-Only to see what would break, then enforce it.", Evidence: "No Content-Security-Policy header"})
	} else {
		add(Finding{ID: "csp_ok", Area: "headers", Severity: "pass", Title: "A Content-Security-Policy is set"})
	}
	if !strings.EqualFold(strings.TrimSpace(h.Get("X-Content-Type-Options")), "nosniff") {
		add(Finding{ID: "no_nosniff", Area: "headers", Severity: "low", Title: "Browsers may guess file types",
			Why: "Guessing lets an uploaded file run as a script.", Fix: "Send X-Content-Type-Options: nosniff.", Evidence: "No X-Content-Type-Options: nosniff"})
	} else {
		add(Finding{ID: "nosniff_ok", Area: "headers", Severity: "pass", Title: "Browsers do not guess file types"})
	}
	if h.Get("X-Frame-Options") == "" && !strings.Contains(strings.ToLower(csp), "frame-ancestors") {
		add(Finding{ID: "no_frame", Area: "headers", Severity: "low", Title: "Other sites can show yours in a frame",
			Why: "Framing lets a fake page trick visitors into clicking your buttons (clickjacking).", Fix: "Send Content-Security-Policy: frame-ancestors 'self' (or X-Frame-Options: SAMEORIGIN).", Evidence: "No X-Frame-Options or frame-ancestors"})
	} else {
		add(Finding{ID: "frame_ok", Area: "headers", Severity: "pass", Title: "Other sites cannot frame yours"})
	}
	if h.Get("Referrer-Policy") == "" {
		add(Finding{ID: "no_referrer", Area: "headers", Severity: "low", Title: "Full page addresses leak to other sites",
			Why: "Links out send the whole address, which can hold tokens or private paths.", Fix: "Send Referrer-Policy: strict-origin-when-cross-origin.", Evidence: "No Referrer-Policy header"})
	} else {
		add(Finding{ID: "referrer_ok", Area: "headers", Severity: "pass", Title: "Page addresses do not leak to other sites"})
	}
}

var maxAgeRe = regexp.MustCompile(`(?i)max-age\s*=\s*"?(\d+)`)

func maxAge(v string) int {
	m := maxAgeRe.FindStringSubmatch(v)
	if m == nil {
		return 0
	}
	var n int
	fmt.Sscan(m[1], &n)
	return n
}

/* ── cookies ── */

var sessionish = regexp.MustCompile(`(?i)sess|sid|auth|token|login|jwt|remember`)

func checkCookies(h http.Header, add func(Finding)) {
	set := h.Values("Set-Cookie")
	if len(set) == 0 {
		return
	}
	var noSecure, noHTTPOnly, noSameSite []string
	for _, c := range set {
		name, _, _ := strings.Cut(strings.Split(c, ";")[0], "=")
		name = strings.TrimSpace(name)
		low := strings.ToLower(c)
		if !strings.Contains(low, "; secure") && !strings.Contains(low, ";secure") {
			noSecure = append(noSecure, name)
		}
		if sessionish.MatchString(name) && !strings.Contains(low, "httponly") {
			noHTTPOnly = append(noHTTPOnly, name)
		}
		if !strings.Contains(low, "samesite") {
			noSameSite = append(noSameSite, name)
		}
	}
	if len(noSecure) > 0 {
		add(Finding{ID: "cookie_secure", Area: "cookies", Severity: "medium", Title: "Cookies can be sent without encryption",
			Why: "A cookie without Secure can leak over plain http, and with it a signed-in session.", Fix: "Add Secure to every cookie.", Evidence: strings.Join(noSecure, ", ")})
	}
	if len(noHTTPOnly) > 0 {
		add(Finding{ID: "cookie_httponly", Area: "cookies", Severity: "medium", Title: "Sign-in cookies can be read by scripts",
			Why: "If any script is injected, it can steal the session.", Fix: "Add HttpOnly to session cookies.", Evidence: strings.Join(noHTTPOnly, ", ")})
	}
	if len(noSameSite) > 0 {
		add(Finding{ID: "cookie_samesite", Area: "cookies", Severity: "low", Title: "Cookies do not say when other sites may send them",
			Why: "SameSite stops other sites from making requests in your visitors' name.", Fix: "Add SameSite=Lax (or Strict) to cookies.", Evidence: strings.Join(noSameSite, ", ")})
	}
	if len(noSecure)+len(noHTTPOnly)+len(noSameSite) == 0 {
		add(Finding{ID: "cookies_ok", Area: "cookies", Severity: "pass", Title: "Cookies are set safely"})
	}
}

/* ── software banners ── */

var versioned = regexp.MustCompile(`\d+\.\d+`)

func checkBanners(h http.Header, add func(Finding)) {
	var shown []string
	for _, k := range []string{"Server", "X-Powered-By", "X-AspNet-Version", "X-Generator"} {
		if v := h.Get(k); v != "" && versioned.MatchString(v) {
			shown = append(shown, k+": "+v)
		}
	}
	if len(shown) > 0 {
		add(Finding{ID: "banner", Area: "software", Severity: "low", Title: "Your server says exactly which software it runs",
			Why: "Version numbers tell attackers which known holes to try.", Fix: "Hide versions: server_tokens off (nginx), ServerTokens Prod (Apache), expose_php = Off (PHP).", Evidence: strings.Join(shown, "; ")})
		return
	}
	add(Finding{ID: "banner_ok", Area: "software", Severity: "pass", Title: "Software versions are not shown"})
}

/* ── email: SPF and DMARC ── */

func (c *Checker) resolver() *net.Resolver {
	if c.Resolver != nil {
		return c.Resolver
	}
	return net.DefaultResolver
}

func (c *Checker) checkEmail(ctx context.Context, domain string, add func(Finding)) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	mx, _ := c.resolver().LookupMX(ctx, domain)
	txt, _ := c.resolver().LookupTXT(ctx, domain)
	var spf string
	for _, t := range txt {
		if strings.HasPrefix(strings.ToLower(t), "v=spf1") {
			spf = t
		}
	}
	sendsMail := len(mx) > 0
	switch {
	case spf == "":
		fix := "Add a TXT record on " + domain + ` listing who sends your mail, like "v=spf1 include:_spf.google.com ~all".`
		if !sendsMail {
			fix = "This domain receives no mail, so add the TXT record \"v=spf1 -all\" to say it sends none."
		}
		add(Finding{ID: "no_spf", Area: "email", Severity: "medium", Title: "Anyone can send email that looks like it is from " + domain,
			Why: "Without SPF, mail servers cannot tell your real mail from fakes, so phishing in your name gets through.", Fix: fix, Evidence: "No SPF record"})
	case strings.Contains(spf, "+all") || strings.Contains(spf, "?all"):
		add(Finding{ID: "weak_spf", Area: "email", Severity: "medium", Title: "Your SPF record lets any server send as " + domain,
			Why: `"+all" or "?all" means every server is allowed.`, Fix: `End the record with "~all" or "-all".`, Evidence: spf})
	default:
		add(Finding{ID: "spf_ok", Area: "email", Severity: "pass", Title: "SPF says who may send your email", Evidence: spf})
	}
	dm, _ := c.resolver().LookupTXT(ctx, "_dmarc."+domain)
	var dmarc string
	for _, t := range dm {
		if strings.HasPrefix(strings.ToLower(t), "v=dmarc1") {
			dmarc = t
		}
	}
	policy := ""
	if m := regexp.MustCompile(`(?i)\bp\s*=\s*(\w+)`).FindStringSubmatch(dmarc); m != nil {
		policy = strings.ToLower(m[1])
	}
	switch {
	case dmarc == "":
		add(Finding{ID: "no_dmarc", Area: "email", Severity: "medium", Title: "Fake email in your name is not blocked",
			Why: "DMARC tells mail servers to reject mail that fails SPF and DKIM. Without it, fakes are delivered.", Fix: `Add a TXT record on _dmarc.` + domain + ` with "v=DMARC1; p=quarantine". Move to p=reject once reports look clean.`, Evidence: "No DMARC record"})
	case policy == "none":
		add(Finding{ID: "dmarc_none", Area: "email", Severity: "low", Title: "DMARC only watches; it does not block fakes",
			Why: "p=none reports fake mail but still delivers it.", Fix: "Change p=none to p=quarantine, then p=reject.", Evidence: dmarc})
	default:
		add(Finding{ID: "dmarc_ok", Area: "email", Severity: "pass", Title: "Fake email in your name is blocked", Evidence: dmarc})
	}
}

/* ── dns: CAA and DNSSEC, over DNS-over-HTTPS (the standard library cannot ask for them) ── */

type dohAnswer struct {
	Status int  `json:"Status"`
	AD     bool `json:"AD"`
	Answer []struct {
		Type int    `json:"type"`
		Data string `json:"data"`
	} `json:"Answer"`
}

func (c *Checker) doh(ctx context.Context, name, typ string) (dohAnswer, error) {
	if c.DoH != nil {
		return c.DoH(ctx, name, typ)
	}
	var a dohAnswer
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://cloudflare-dns.com/dns-query?name="+url.QueryEscape(name)+"&type="+typ+"&do=1", nil)
	req.Header.Set("Accept", "application/dns-json")
	cl := &http.Client{Timeout: 6 * time.Second}
	resp, err := cl.Do(req)
	if err != nil {
		return a, err
	}
	defer resp.Body.Close()
	return a, json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&a)
}

func (c *Checker) checkDNS(ctx context.Context, domain string, add func(Finding)) {
	if a, err := c.doh(ctx, domain, "CAA"); err == nil {
		has := false
		for _, x := range a.Answer {
			if x.Type == 257 {
				has = true
			}
		}
		if has {
			add(Finding{ID: "caa_ok", Area: "dns", Severity: "pass", Title: "Only your chosen authorities can issue certificates"})
		} else {
			add(Finding{ID: "no_caa", Area: "dns", Severity: "low", Title: "Any certificate authority may issue certificates for " + domain,
				Why: "A CAA record narrows who can issue one, so a mistake or attack elsewhere cannot.", Fix: `Add a CAA record: 0 issue "letsencrypt.org" (and any other authority you use).`, Evidence: "No CAA record"})
		}
	}
	if a, err := c.doh(ctx, domain, "SOA"); err == nil && a.Status == 0 {
		if a.AD {
			add(Finding{ID: "dnssec_ok", Area: "dns", Severity: "pass", Title: "DNSSEC protects your DNS answers"})
		} else {
			add(Finding{ID: "no_dnssec", Area: "dns", Severity: "low", Title: "Your DNS answers are not signed",
				Why: "DNSSEC stops attackers from forging where your domain points.", Fix: "Turn on DNSSEC where your domain's DNS is hosted (one switch at Cloudflare), then add the DS record at your registrar.", Evidence: "No DNSSEC signature"})
		}
	}
}

/* ── DKIM: selectors cannot be listed, so the usual ones are tried (PRD 31.6.4) ── */

var dkimSelectors = []string{"default", "google", "selector1", "selector2", "k1", "s1", "s2", "dkim", "mail"}

func (c *Checker) checkDKIM(ctx context.Context, domain string, extra []string, add func(Finding)) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	seen := map[string]bool{}
	var sels []string
	for _, s := range append(append([]string{}, extra...), dkimSelectors...) {
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" && !seen[s] && len(sels) < 20 {
			seen[s] = true
			sels = append(sels, s)
		}
	}
	type key struct {
		sel  string
		bits int // 0 = not RSA or could not be read
		kind string
	}
	keys := make([]*key, len(sels))
	var wg sync.WaitGroup
	for i, sel := range sels {
		wg.Add(1)
		go func(i int, sel string) {
			defer wg.Done()
			lookup := c.TXT
			if lookup == nil {
				lookup = c.resolver().LookupTXT
			}
			txts, err := lookup(ctx, sel+"._domainkey."+domain)
			if err != nil {
				return
			}
			rec := strings.Join(txts, "")
			if !strings.Contains(rec, "p=") {
				return
			}
			tags := dkimTags(rec)
			if tags["p"] == "" {
				return // an emptied key: the selector was retired
			}
			k := &key{sel: sel, kind: strings.ToLower(tags["k"])}
			if k.kind == "" {
				k.kind = "rsa"
			}
			if k.kind == "rsa" {
				k.bits = rsaBits(tags["p"])
			}
			keys[i] = k
		}(i, sel)
	}
	wg.Wait()
	var found []string
	var short []string
	for _, k := range keys {
		if k == nil {
			continue
		}
		label := k.sel
		if k.bits > 0 {
			label += fmt.Sprintf(" (%d-bit)", k.bits)
		} else if k.kind != "rsa" {
			label += " (" + k.kind + ")"
		}
		found = append(found, label)
		if k.bits > 0 && k.bits < 1024 {
			short = append(short, label)
		}
	}
	switch {
	case len(found) == 0:
		add(Finding{ID: "dkim_unknown", Area: "email", Severity: "info", Title: "We could not find your DKIM keys",
			Why: "DKIM keys live under names we have to guess, and yours may use one we did not try. This is not a problem by itself.",
			Fix: "If you send mail from " + domain + ", your mail provider's DNS settings name the selector (like google or selector1).", Evidence: "Tried " + strings.Join(sels, ", ")})
	case len(short) > 0:
		add(Finding{ID: "dkim_short", Area: "email", Severity: "medium", Title: "Your DKIM key is too short to trust",
			Why: "Keys under 1024 bits can be broken, letting others sign mail as you.", Fix: "Make a new 2048-bit key at your mail provider, publish it, then remove the old one.", Evidence: strings.Join(short, ", ")})
	default:
		add(Finding{ID: "dkim_ok", Area: "email", Severity: "pass", Title: "Your mail is signed with DKIM", Evidence: strings.Join(found, ", ")})
	}
}

func dkimTags(rec string) map[string]string {
	out := map[string]string{}
	for _, part := range strings.Split(rec, ";") {
		k, v, ok := strings.Cut(part, "=")
		if ok {
			out[strings.ToLower(strings.TrimSpace(k))] = strings.Join(strings.Fields(v), "")
		}
	}
	return out
}

// rsaBits reads an RSA public key's size from its ASN.1, without crypto/rsa: Go refuses to parse
// keys under 1024 bits, and those are exactly the ones to report.
func rsaBits(p string) int {
	der, err := base64.StdEncoding.DecodeString(p)
	if err != nil {
		return 0
	}
	var spki struct {
		Algo asn1.RawValue
		Key  asn1.BitString
	}
	key := der
	if rest, err := asn1.Unmarshal(der, &spki); err == nil && len(rest) == 0 {
		key = spki.Key.Bytes // SubjectPublicKeyInfo, the usual form
	}
	var pk struct {
		N *big.Int
		E int
	}
	if rest, err := asn1.Unmarshal(key, &pk); err != nil || len(rest) != 0 || pk.N == nil {
		return 0
	}
	return pk.N.BitLen()
}
