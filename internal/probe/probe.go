// Package probe runs uptime checks (PRD 26.3). A probe holds no data: it is given a monitor, runs
// one check, and returns a result with timings and a plain-language cause. In tiny mode the main
// process runs one built-in probe, "home"; remote probes (v0.2) run the same code.
package probe

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/safehttp"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Monitor is what a probe needs to run one check.
type Monitor struct {
	ID        string          `json:"id"`
	Type      string          `json:"type"`
	Target    string          `json:"target"`
	Config    json.RawMessage `json:"config"`
	TimeoutMs int             `json:"timeout_ms"`
	DegradeMs int             `json:"degraded_ms"`
}

// Config is the per-type settings stored on a monitor.
type Config struct {
	Method      string            `json:"method"`
	Headers     map[string]string `json:"headers"`
	Body        string            `json:"body"`
	Keyword     string            `json:"keyword"`
	KeywordMode string            `json:"keyword_mode"` // contains (default) | absent
	Assertions  []Assertion       `json:"assertions"`
	TLS         bool              `json:"tls"` // tcp: also do a TLS handshake
	MinDays     int               `json:"min_days"`
	ExpiresOn   string            `json:"expires_on"` // domain: typed by the person when the registry has no RDAP
}

type Assertion struct {
	Source   string `json:"source"` // status | header | json | body | response_time_ms | cert_days
	Path     string `json:"path"`
	Operator string `json:"operator"`
	Value    any    `json:"value"`
}

// Result is one check.
type Result struct {
	At          time.Time  `json:"ts"`
	OK          bool       `json:"ok"`
	Status      string     `json:"status"` // up | degraded | fail
	Cause       string     `json:"cause"`  // timeout | dns | connect | tls | status | assertion | keyword | cert | expiry | missed_ping | job_failed
	Summary     string     `json:"summary"`
	HTTPStatus  int        `json:"http_status"`
	DNSMs       *int       `json:"dns_ms"`
	ConnectMs   *int       `json:"connect_ms"`
	TLSMs       *int       `json:"tls_ms"`
	TTFBMs      *int       `json:"ttfb_ms"`
	TotalMs     int        `json:"total_ms"`
	ResolvedIP  string     `json:"resolved_ip"`
	Error       string     `json:"error"`
	BodyExcerpt string     `json:"body_excerpt"`
	CertExpires *time.Time `json:"cert_expires_at,omitempty"`
	DomainExp   *time.Time `json:"domain_expires_at,omitempty"`
}

// UserAgent is sent on every HTTP check (26.3).
var UserAgent = "platform-uptime/0.1"

// Run runs one check. It never panics on a bad target; it reports it.
func Run(ctx context.Context, m Monitor) Result {
	var c Config
	if len(m.Config) > 0 {
		json.Unmarshal(m.Config, &c)
	}
	timeout := time.Duration(m.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var r Result
	switch m.Type {
	case "http", "api":
		r = checkHTTP(ctx, m, c, timeout)
	case "tcp":
		r = checkTCP(ctx, m, c)
	case "ssl":
		r = checkSSL(ctx, m, c)
	case "domain":
		r = checkDomain(ctx, m, c)
	case "ping":
		r = checkPing(ctx, m)
	default:
		r = Result{At: time.Now().UTC(), Cause: "unsupported", Summary: fmt.Sprintf("This build cannot run %s checks yet.", m.Type)}
	}
	if r.OK && r.Status == "degraded" { // ping with lost packets
		return r
	}
	if r.OK {
		r.Status = "up"
		if m.DegradeMs > 0 && r.TotalMs > m.DegradeMs {
			r.Status = "degraded"
			r.Summary = fmt.Sprintf("Slow: it answered in %s, over your limit of %s.", secs(r.TotalMs), secs(m.DegradeMs))
		}
	} else {
		r.Status = "fail"
	}
	return r
}

func ms(d time.Duration) *int {
	v := int(d.Milliseconds())
	return &v
}

func secs(ms int) string {
	if ms < 1000 {
		return fmt.Sprintf("%d ms", ms)
	}
	return strconv.FormatFloat(float64(ms)/1000, 'f', 1, 64) + " seconds"
}

/* ── http and api ── */

func checkHTTP(ctx context.Context, m Monitor, c Config, timeout time.Duration) Result {
	start := time.Now()
	r := Result{At: start.UTC()}
	method := strings.ToUpper(c.Method)
	if method == "" {
		method = "GET"
	}
	var body io.Reader
	if c.Body != "" {
		body = strings.NewReader(c.Body)
	}
	req, err := http.NewRequestWithContext(ctx, method, m.Target, body)
	if err != nil {
		r.Cause, r.Summary, r.Error = "connect", "That address is not a web address we can check.", err.Error()
		return r
	}
	req.Header.Set("User-Agent", UserAgent)
	for k, v := range c.Headers {
		req.Header.Set(k, v)
	}

	var dnsStart, connStart, tlsStart time.Time
	trace := &httptrace.ClientTrace{
		DNSStart:     func(httptrace.DNSStartInfo) { dnsStart = time.Now() },
		DNSDone:      func(httptrace.DNSDoneInfo) { r.DNSMs = ms(time.Since(dnsStart)) },
		ConnectStart: func(_, _ string) { connStart = time.Now() },
		ConnectDone: func(_, addr string, err error) {
			r.ConnectMs = ms(time.Since(connStart))
			r.ResolvedIP, _, _ = net.SplitHostPort(addr)
		},
		TLSHandshakeStart:    func() { tlsStart = time.Now() },
		TLSHandshakeDone:     func(tls.ConnectionState, error) { r.TLSMs = ms(time.Since(tlsStart)) },
		GotFirstResponseByte: func() { r.TTFBMs = ms(time.Since(start)) },
	}
	req = req.WithContext(httptrace.WithClientTrace(ctx, trace))
	client := &http.Client{
		Timeout: timeout,
		// a fresh connection each check, so timings are real and a dead server is noticed
		// every connection goes through the address guard (no cloud metadata, no private network on
		// the shared server), checked again on each redirect
		Transport: safehttp.Transport(safehttp.Options{Timeout: timeout, DisableKeepAlive: true}),
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("more than 10 redirects")
			}
			return safehttp.CheckURL(req.URL, false)
		},
	}
	resp, err := client.Do(req)
	r.TotalMs = int(time.Since(start).Milliseconds())
	if err != nil {
		r.Cause, r.Summary = explain(err, timeout)
		r.Error = err.Error()
		return r
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	r.TotalMs = int(time.Since(start).Milliseconds())
	r.HTTPStatus = resp.StatusCode
	if resp.TLS != nil && len(resp.TLS.PeerCertificates) > 0 {
		exp := resp.TLS.PeerCertificates[0].NotAfter.UTC()
		r.CertExpires = &exp
	}
	fail := func(cause, summary string) Result {
		r.Cause, r.Summary = cause, summary
		r.BodyExcerpt = excerpt(raw)
		return r
	}
	if len(c.Assertions) == 0 && (resp.StatusCode < 200 || resp.StatusCode > 399) {
		return fail("status", statusSentence(resp.StatusCode))
	}
	if c.Keyword != "" {
		found := strings.Contains(string(raw), c.Keyword)
		if c.KeywordMode == "absent" && found {
			return fail("keyword", fmt.Sprintf("The page shows \"%s\", which you asked us to watch for.", short(c.Keyword)))
		}
		if c.KeywordMode != "absent" && !found {
			return fail("keyword", fmt.Sprintf("The page no longer shows \"%s\".", short(c.Keyword)))
		}
	}
	for _, a := range c.Assertions {
		if ok, why := assert(a, resp, raw, r); !ok {
			return fail("assertion", why)
		}
	}
	r.OK = true
	r.Summary = fmt.Sprintf("Up. It answered in %s.", secs(r.TotalMs))
	return r
}

func statusSentence(code int) string {
	switch {
	case code == 404:
		return "The page was not found (404)."
	case code == 401 || code == 403:
		return fmt.Sprintf("The site refused us (%d). It may need a password or block monitors.", code)
	case code >= 500:
		return fmt.Sprintf("Your site has a server error (%d).", code)
	case code >= 400:
		return fmt.Sprintf("Your site answered with an error (%d).", code)
	}
	return fmt.Sprintf("Your site answered with an unexpected code (%d).", code)
}

// explain turns a network error into a cause and a sentence a shop owner can read.
func explain(err error, timeout time.Duration) (string, string) {
	var dnsErr *net.DNSError
	var certErr *tls.CertificateVerificationError
	var hostErr x509.HostnameError
	var unknownCA x509.UnknownAuthorityError
	var invalid x509.CertificateInvalidError
	switch {
	case errors.Is(err, context.DeadlineExceeded) || os.IsTimeout(err):
		return "timeout", fmt.Sprintf("Your site did not answer within %s.", secs(int(timeout.Milliseconds())))
	case errors.As(err, &dnsErr):
		return "dns", "The address does not lead anywhere. Check the domain name and its DNS settings."
	case errors.As(err, &hostErr):
		return "tls", "The security certificate is for a different address."
	case errors.As(err, &unknownCA):
		return "tls", "The security certificate is not trusted (it may be self-signed or missing a chain)."
	case errors.As(err, &invalid):
		if invalid.Reason == x509.Expired {
			return "tls", "The security certificate has expired. Visitors see a warning."
		}
		return "tls", "The security certificate is not valid."
	case errors.As(err, &certErr):
		return "tls", "The security certificate could not be checked."
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connect", "Your server refused the connection. The web server may be stopped."
	case strings.Contains(err.Error(), "redirects"):
		return "status", "The page redirects more than 10 times."
	}
	return "connect", "We could not reach your site."
}

var jsonPath = regexp.MustCompile(`^\$\.?`)

func assert(a Assertion, resp *http.Response, body []byte, r Result) (bool, string) {
	var got any
	switch a.Source {
	case "status":
		got = float64(resp.StatusCode)
	case "header":
		got = resp.Header.Get(a.Path)
	case "body":
		got = string(body)
	case "response_time_ms":
		got = float64(r.TotalMs)
	case "cert_days":
		if r.CertExpires == nil {
			return false, "There is no certificate to check."
		}
		got = time.Until(*r.CertExpires).Hours() / 24
	case "json":
		var doc any
		if err := json.Unmarshal(body, &doc); err != nil {
			return false, "The answer is not JSON."
		}
		v, ok := lookup(doc, jsonPath.ReplaceAllString(a.Path, ""))
		if !ok {
			if a.Operator == "not_exists" {
				return true, ""
			}
			return false, fmt.Sprintf("The answer has no %s.", a.Path)
		}
		got = v
	default:
		return false, fmt.Sprintf("Unknown check source %q.", a.Source)
	}
	if compare(got, a.Operator, a.Value) {
		return true, ""
	}
	return false, fmt.Sprintf("Expected %s %s %v, got %v.", label(a), words[a.Operator], a.Value, short(fmt.Sprint(got)))
}

var words = map[string]string{"eq": "to be", "neq": "not to be", "lt": "under", "lte": "at most", "gt": "over", "gte": "at least",
	"contains": "to contain", "not_contains": "not to contain", "matches": "to match", "exists": "to exist", "not_exists": "not to exist"}

func label(a Assertion) string {
	switch a.Source {
	case "status":
		return "the status"
	case "response_time_ms":
		return "the time in ms"
	case "header", "json":
		return a.Path
	}
	return a.Source
}

// lookup reads a dotted path (data.0.id, or $.data[0].id) from decoded JSON.
func lookup(doc any, path string) (any, bool) {
	path = strings.NewReplacer("[", ".", "]", "").Replace(path)
	cur := doc
	for _, part := range strings.Split(path, ".") {
		if part == "" {
			continue
		}
		switch x := cur.(type) {
		case map[string]any:
			v, ok := x[part]
			if !ok {
				return nil, false
			}
			cur = v
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil, false
			}
			cur = x[i]
		default:
			return nil, false
		}
	}
	return cur, true
}

func compare(got any, op string, want any) bool {
	gs, ws := fmt.Sprint(got), fmt.Sprint(want)
	gf, gerr := strconv.ParseFloat(gs, 64)
	wf, werr := strconv.ParseFloat(ws, 64)
	num := gerr == nil && werr == nil
	switch op {
	case "eq":
		return gs == ws || (num && gf == wf)
	case "neq":
		return !(gs == ws || (num && gf == wf))
	case "lt":
		return num && gf < wf
	case "lte":
		return num && gf <= wf
	case "gt":
		return num && gf > wf
	case "gte":
		return num && gf >= wf
	case "contains":
		return strings.Contains(gs, ws)
	case "not_contains":
		return !strings.Contains(gs, ws)
	case "matches":
		re, err := regexp.Compile(ws)
		return err == nil && re.MatchString(gs)
	case "exists":
		return true
	case "not_exists":
		return false
	}
	return false
}

func excerpt(b []byte) string {
	if len(b) > 2048 {
		b = b[:2048]
	}
	return strings.ToValidUTF8(string(b), "")
}

func short(s string) string {
	if len(s) > 60 {
		return s[:57] + "…"
	}
	return s
}

/* ── tcp ── */

func checkTCP(ctx context.Context, m Monitor, c Config) Result {
	start := time.Now()
	r := Result{At: start.UTC()}
	conn, err := safehttp.DialContext(ctx, "tcp", m.Target, time.Duration(m.TimeoutMs)*time.Millisecond)
	r.TotalMs = int(time.Since(start).Milliseconds())
	if err != nil {
		r.Cause, r.Summary = explain(err, time.Duration(m.TimeoutMs)*time.Millisecond)
		if r.Cause == "connect" {
			r.Summary = "Nothing is answering on that port."
		}
		r.Error = err.Error()
		return r
	}
	defer conn.Close()
	r.ConnectMs = ms(time.Since(start))
	r.ResolvedIP, _, _ = net.SplitHostPort(conn.RemoteAddr().String())
	if c.TLS {
		host, _, _ := net.SplitHostPort(m.Target)
		t0 := time.Now()
		tc := tls.Client(conn, &tls.Config{ServerName: host})
		if err := tc.HandshakeContext(ctx); err != nil {
			r.Cause, r.Summary = explain(err, time.Duration(m.TimeoutMs)*time.Millisecond)
			r.Error = err.Error()
			return r
		}
		r.TLSMs = ms(time.Since(t0))
		r.TotalMs = int(time.Since(start).Milliseconds())
	}
	r.OK, r.Summary = true, fmt.Sprintf("Up. The port answered in %s.", secs(r.TotalMs))
	return r
}

/* ── ssl: the chain, the name and the days left ── */

func checkSSL(ctx context.Context, m Monitor, c Config) Result {
	start := time.Now()
	r := Result{At: start.UTC()}
	host := hostOf(m.Target)
	addr := net.JoinHostPort(host, "443")
	if _, _, err := net.SplitHostPort(strings.TrimPrefix(strings.TrimPrefix(m.Target, "https://"), "http://")); err == nil {
		addr = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(m.Target, "https://"), "http://"), "/")
	}
	d := tls.Dialer{Config: &tls.Config{ServerName: host}}
	conn, err := d.DialContext(ctx, "tcp", addr)
	r.TotalMs = int(time.Since(start).Milliseconds())
	if err != nil {
		r.Cause, r.Summary = explain(err, time.Duration(m.TimeoutMs)*time.Millisecond)
		r.Error = err.Error()
		return r
	}
	defer conn.Close()
	cert := conn.(*tls.Conn).ConnectionState().PeerCertificates[0]
	exp := cert.NotAfter.UTC()
	r.CertExpires = &exp
	days := int(time.Until(exp).Hours() / 24)
	min := c.MinDays
	if min == 0 {
		min = 14
	}
	if days < min {
		r.Cause, r.Summary = "expiry", fmt.Sprintf("Your security certificate expires in %d days (%s). Renew it soon.", days, exp.Format("2 January 2006"))
		return r
	}
	r.OK, r.Summary = true, fmt.Sprintf("Valid for %d more days, until %s.", days, exp.Format("2 January 2006"))
	return r
}

/* ── domain expiry over RDAP (RFC 7484 bootstrap, RFC 7483 response) ── */

var (
	bootMu  sync.Mutex
	bootAt  time.Time
	bootTLD map[string]string
)

// registry answers RDAP lookups; the servers come from IANA's list, but go through the guard too
var registry = safehttp.Client(safehttp.Options{Timeout: 15 * time.Second})

func rdapBase(ctx context.Context, tld string) (string, error) {
	bootMu.Lock()
	defer bootMu.Unlock()
	if bootTLD == nil || time.Since(bootAt) > 24*time.Hour {
		req, _ := http.NewRequestWithContext(ctx, "GET", "https://data.iana.org/rdap/dns.json", nil)
		req.Header.Set("User-Agent", UserAgent)
		resp, err := registry.Do(req)
		if err != nil {
			return "", err
		}
		defer resp.Body.Close()
		var boot struct {
			Services [][][]string `json:"services"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&boot); err != nil {
			return "", err
		}
		m := map[string]string{}
		for _, s := range boot.Services {
			if len(s) == 2 && len(s[1]) > 0 {
				for _, t := range s[0] {
					m[strings.ToLower(t)] = s[1][0]
				}
			}
		}
		bootTLD, bootAt = m, time.Now()
	}
	return bootTLD[tld], nil
}

func checkDomain(ctx context.Context, m Monitor, c Config) Result {
	start := time.Now()
	r := Result{At: start.UTC()}
	host := strings.TrimPrefix(hostOf(m.Target), "www.")
	parts := strings.Split(host, ".")
	if len(parts) < 2 {
		r.Cause, r.Summary = "dns", "That is not a domain name."
		return r
	}
	domain := strings.Join(parts[len(parts)-2:], ".")
	base, err := rdapBase(ctx, parts[len(parts)-1])
	if (err != nil || base == "") && c.ExpiresOn != "" {
		return typedExpiry(r, domain, c)
	}
	if err != nil || base == "" {
		r.Cause, r.Summary = "unsupported", "We can't read this domain's expiry date automatically."
		if err != nil {
			r.Error = err.Error()
		}
		return r
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(base, "/")+"/domain/"+url.PathEscape(domain), nil)
	req.Header.Set("Accept", "application/rdap+json")
	req.Header.Set("User-Agent", UserAgent)
	resp, err := registry.Do(req)
	r.TotalMs = int(time.Since(start).Milliseconds())
	if err != nil {
		r.Cause, r.Summary, r.Error = "connect", "The domain registry did not answer. We will try again.", err.Error()
		return r
	}
	defer resp.Body.Close()
	var doc struct {
		Events []struct {
			Action string `json:"eventAction"`
			Date   string `json:"eventDate"`
		} `json:"events"`
	}
	json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc)
	for _, e := range doc.Events {
		if e.Action != "expiration" {
			continue
		}
		t, err := time.Parse(time.RFC3339, e.Date)
		if err != nil {
			continue
		}
		t = t.UTC()
		r.DomainExp = &t
		days := int(time.Until(t).Hours() / 24)
		min := c.MinDays
		if min == 0 {
			min = 30
		}
		if days < min {
			r.Cause, r.Summary = "expiry", fmt.Sprintf("Your domain %s expires in %d days (%s). Renew it with your registrar.", domain, days, t.Format("2 January 2006"))
			return r
		}
		r.OK, r.Summary = true, fmt.Sprintf("%s is registered until %s (%d days).", domain, t.Format("2 January 2006"), days)
		return r
	}
	if c.ExpiresOn != "" {
		return typedExpiry(r, domain, c)
	}
	r.Cause, r.Summary = "unsupported", "We can't read this domain's expiry date automatically."
	return r
}

// typedExpiry uses the date the person typed in when the registry will not say.
func typedExpiry(r Result, domain string, c Config) Result {
	t, err := time.Parse("2006-01-02", c.ExpiresOn)
	if err != nil {
		r.Cause, r.Summary = "unsupported", "The renewal date you typed is not a date."
		return r
	}
	r.DomainExp = &t
	days := int(time.Until(t).Hours() / 24)
	min := c.MinDays
	if min == 0 {
		min = 30
	}
	if days < min {
		r.Cause, r.Summary = "expiry", fmt.Sprintf("Your domain %s expires in %d days (%s). Renew it with your registrar.", domain, days, t.Format("2 January 2006"))
		return r
	}
	r.OK, r.Summary = true, fmt.Sprintf("%s is registered until %s (%d days), from the date you typed.", domain, t.Format("2 January 2006"), days)
	return r
}

func hostOf(target string) string {
	if u, err := url.Parse(target); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	h := strings.TrimSuffix(target, "/")
	if host, _, err := net.SplitHostPort(h); err == nil {
		return host
	}
	return h
}

// Guess reads what a person typed into "What should we watch?" and picks a type and target (26.6).
func Guess(input string) (typ, target string, err error) {
	s := strings.TrimSpace(input)
	if s == "" {
		return "", "", errors.New("Type a website address, a host and port, a server's IP, or a domain.")
	}
	// "ping host", or a bare IP address: a server, not a website
	if rest, ok := strings.CutPrefix(strings.ToLower(s), "ping "); ok && strings.TrimSpace(rest) != "" {
		return "ping", pingHost(strings.TrimSpace(s[5:])), nil
	}
	if net.ParseIP(strings.Trim(s, "[]")) != nil {
		return "ping", strings.Trim(s, "[]"), nil
	}
	if strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://") {
		u, err := url.Parse(s)
		if err != nil || u.Hostname() == "" {
			return "", "", errors.New("That web address is not complete.")
		}
		return "http", s, nil
	}
	if host, port, err := net.SplitHostPort(s); err == nil && host != "" {
		if _, err := strconv.Atoi(port); err == nil {
			if port == "443" || port == "80" {
				scheme := map[string]string{"443": "https", "80": "http"}[port]
				return "http", scheme + "://" + host + "/", nil
			}
			return "tcp", s, nil
		}
	}
	if !strings.Contains(s, ".") || strings.ContainsAny(s, " /") {
		return "", "", errors.New("That does not look like a website address. Try example.com.")
	}
	return "http", "https://" + strings.TrimSuffix(s, "/") + "/", nil
}
