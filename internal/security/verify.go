package security

// Domain verification (PRD 31.5): permission, not technique, decides what may be checked. Before
// a site is proven, only the lightning tier runs (one TLS handshake set and one GET of /). Once
// the organisation proves it controls the domain, the verified passive checks run too.
//
//	dns    TXT "platform-verification=<token>" at the base domain or _platform-verification.<base>;
//	       three resolvers must all return it (spoofing defence); covers every subdomain
//	file   https://<host>/.well-known/platform-verification.txt, token on the first line; that host only
//	meta   <meta name="platform-verification" content="<token>"> in the head of https://<host>/; that host only
//
// An installed snippet is never evidence: anyone can paste one onto a lookalike page.

import (
	"bufio"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/publicsuffix"
)

const (
	pendingEvery  = 5 * time.Minute // a pending domain is looked at again this often
	pendingFor    = 72 * time.Hour  // and for this long after it was asked for
	recheckEvery  = 24 * time.Hour  // a verified domain is re-checked daily
	lapseAfter    = 3               // consecutive failed re-checks before it lapses
	txtPrefix     = "clearlook-verification="
	wellKnownPath = "/.well-known/clearlook-verification.txt"
	metaName      = "clearlook-verification"
	// the names before Clearlook had its own: records people already added keep working
	oldTxtPrefix     = "platform-verification="
	oldWellKnownPath = "/.well-known/platform-verification.txt"
	oldMetaName      = "platform-verification"
	maxMetaBytes     = 64 << 10
	maxFileBytes     = 1 << 10
)

// LockedChecks are the verified passive checks a site gets once its domain is proven.
var LockedChecks = []string{"SPF (who may send your email)", "DMARC (blocking fake email in your name)", "CAA (who may issue your certificates)", "DNSSEC (signed DNS answers)"}

// Resolver is one recursive resolver the DNS proof asks.
type Resolver struct {
	Name   string
	Lookup func(ctx context.Context, name string) ([]string, error)
}

// DefaultResolvers: the system resolver, Cloudflare and Quad9 (PRD 31.5.1, tunable)
func DefaultResolvers() []Resolver {
	at := func(addr string) func(ctx context.Context, name string) ([]string, error) {
		r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, network, addr)
		}}
		return r.LookupTXT
	}
	return []Resolver{{"system", net.DefaultResolver.LookupTXT}, {"1.1.1.1", at("1.1.1.1:53")}, {"9.9.9.9", at("9.9.9.9:53")}}
}

func newToken() string {
	b := make([]byte, 32)
	rand.Read(b)
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
}

// baseOf: "shop.example.co.uk" → "example.co.uk"
func baseOf(host string) string {
	if b, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return b
	}
	return host
}

func hostOf(site string) string {
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(site)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// Proof is what a verification attempt found.
type Proof struct {
	OK       bool
	Method   string // dns | file | meta
	Domain   string // what it covers: the base domain (dns) or the host
	Evidence string
	Problem  string // in plain words, when not OK
}

// proveDNS: every resolver must return the token at the base domain or under _clearlook-verification
// (or the old _platform-verification)
func (c *Checker) proveDNS(ctx context.Context, base, token string) Proof {
	want, old := txtPrefix+token, oldTxtPrefix+token
	rs := c.Resolvers
	if rs == nil {
		rs = DefaultResolvers()
	}
	// every resolver and every name at once, so one slow resolver costs 4 seconds, not 36
	found := make([]bool, len(rs))
	var wg sync.WaitGroup
	var mu sync.Mutex
	for i, r := range rs {
		for _, name := range []string{base, "_clearlook-verification." + base, "_platform-verification." + base} {
			wg.Add(1)
			go func(i int, r Resolver, name string) {
				defer wg.Done()
				lc, cancel := context.WithTimeout(ctx, 4*time.Second)
				defer cancel()
				txts, _ := r.Lookup(lc, name)
				for _, t := range txts {
					if t = strings.TrimSpace(t); t == want || t == old {
						mu.Lock()
						found[i] = true
						mu.Unlock()
					}
				}
			}(i, r, name)
		}
	}
	wg.Wait()
	var seen, missing []string
	for i, r := range rs {
		if found[i] {
			seen = append(seen, r.Name)
		} else {
			missing = append(missing, r.Name)
		}
	}
	if len(missing) == 0 {
		return Proof{OK: true, Method: "dns", Domain: base, Evidence: "TXT seen by " + strings.Join(seen, ", ")}
	}
	if len(seen) > 0 {
		return Proof{Method: "dns", Domain: base, Problem: fmt.Sprintf("Some DNS servers see the TXT record (%s) and some do not yet (%s). New records can take up to an hour to reach everyone.", strings.Join(seen, ", "), strings.Join(missing, ", "))}
	}
	return Proof{Method: "dns", Domain: base, Problem: "We could not find the TXT record yet. DNS changes can take up to an hour."}
}

// sameHost: follow redirects only within the host being proven (http to https on it is fine)
func (c *Checker) sameHostClient(host string) *http.Client {
	cl := c.client(true, c.TLS)
	cl.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("too many redirects")
		}
		if !strings.EqualFold(req.URL.Hostname(), host) {
			return fmt.Errorf("it redirects to another site (%s)", req.URL.Hostname())
		}
		return nil
	}
	return cl
}

func (c *Checker) fetch(ctx context.Context, host, path string, limit int64) (string, int, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", c.scheme()+"://"+host+c.port()+path, nil)
	req.Header.Set("User-Agent", userAgent)
	res, err := c.sameHostClient(host).Do(req)
	if err != nil {
		return "", 0, err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, limit+1))
	return string(b), res.StatusCode, nil
}

func (c *Checker) proveFile(ctx context.Context, host, token string) Proof {
	p := Proof{Method: "file", Domain: host}
	body, status, err := c.fetch(ctx, host, wellKnownPath, maxFileBytes)
	if err != nil || status != 200 {
		if b, st, e := c.fetch(ctx, host, oldWellKnownPath, maxFileBytes); e == nil && st == 200 {
			body, status, err = b, st, nil
		}
	}
	switch {
	case err != nil:
		p.Problem = "We could not open https://" + host + wellKnownPath + ": " + shortErr(err)
	case status != 200:
		p.Problem = fmt.Sprintf("https://%s%s answered %d. Upload the file so that address shows it.", host, wellKnownPath, status)
	case len(body) > maxFileBytes:
		p.Problem = "The file is bigger than 1 KB. It should hold only the token."
	default:
		line, _ := bufio.NewReader(strings.NewReader(body)).ReadString('\n')
		if strings.TrimSpace(line) == token {
			p.OK, p.Evidence = true, "https://"+host+wellKnownPath
		} else {
			p.Problem = "The file is there, but its first line is not the token. Copy it again."
		}
	}
	return p
}

func (c *Checker) proveMeta(ctx context.Context, host, token string) Proof {
	p := Proof{Method: "meta", Domain: host}
	body, status, err := c.fetch(ctx, host, "/", maxMetaBytes)
	if err != nil {
		p.Problem = "We could not open https://" + host + "/: " + shortErr(err)
		return p
	}
	if status != 200 {
		p.Problem = fmt.Sprintf("https://%s/ answered %d.", host, status)
		return p
	}
	if len(body) > maxMetaBytes {
		body = body[:maxMetaBytes]
	}
	switch metaToken(body) {
	case token:
		p.OK, p.Evidence = true, "meta tag on https://"+host+"/"
	case "":
		p.Problem = "We could not find the meta tag in the <head> of your home page. It must be in the page as served, not added later by a script."
	default:
		p.Problem = "The meta tag is there, but its content is not the token. Copy it again."
	}
	return p
}

// metaToken reads the platform-verification meta tag from the head only
func metaToken(page string) string {
	z := html.NewTokenizer(strings.NewReader(page))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return ""
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			switch t.Data {
			case "body":
				return ""
			case "meta":
				var name, content string
				for _, a := range t.Attr {
					switch strings.ToLower(a.Key) {
					case "name":
						name = a.Val
					case "content":
						content = a.Val
					}
				}
				if strings.EqualFold(name, metaName) || strings.EqualFold(name, oldMetaName) {
					return strings.TrimSpace(content)
				}
			}
		case html.EndTagToken:
			if z.Token().Data == "head" {
				return ""
			}
		}
	}
}

// Prove tries DNS on the base domain, then the file and the meta tag on the host; the first that
// works wins. With method set, only that one is tried.
func (c *Checker) Prove(ctx context.Context, host, token, method string) Proof {
	if method != "" {
		switch method {
		case "dns":
			return c.proveDNS(ctx, baseOf(host), token)
		case "file":
			return c.proveFile(ctx, host, token)
		default:
			return c.proveMeta(ctx, host, token)
		}
	}
	dns := c.proveDNS(ctx, baseOf(host), token)
	if dns.OK {
		return dns
	}
	if p := c.proveFile(ctx, host, token); p.OK {
		return p
	}
	if p := c.proveMeta(ctx, host, token); p.OK {
		return p
	}
	return dns // the preferred method's message, the one the screen leads with
}

/* ── the service side: records, the screen's API, the schedule ── */

type domainRow struct {
	ID         int64
	Org        int64
	Domain     string
	Token      string
	Method     sql.NullString
	State      string
	CreatedAt  string
	VerifiedAt sql.NullString
	LastCheck  sql.NullString
	Fails      int
	LastError  sql.NullString
}

func (s *Service) orgOf(ctx context.Context, projectID int64) int64 {
	var org int64
	s.DB.QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, projectID).Scan(&org)
	return org
}

// Covering returns the verified record that covers host for org, if any.
func (s *Service) Covering(ctx context.Context, org int64, host string) (domain, method string, ok bool) {
	rows, err := s.DB.QueryContext(ctx, `SELECT domain, method FROM verified_domains WHERE organisation_id = ? AND state = 'verified'`, org)
	if err != nil {
		return "", "", false
	}
	defer rows.Close()
	for rows.Next() {
		var d, m string
		rows.Scan(&d, &m)
		if host == d || (m == "dns" && strings.HasSuffix(host, "."+d)) {
			return d, m, true
		}
	}
	return "", "", false
}

// tokenFor: the organisation's token for host's base domain, made on first use
func (s *Service) tokenFor(ctx context.Context, org int64, host string) (string, error) {
	base := baseOf(host)
	var tok string
	err := s.DB.QueryRowContext(ctx, `SELECT token FROM verified_domains WHERE organisation_id = ? AND domain = ?`, org, base).Scan(&tok)
	if err == nil {
		return tok, nil
	}
	tok = newToken()
	_, err = s.DB.ExecContext(ctx, `INSERT INTO verified_domains (organisation_id, domain, token, created_at) VALUES (?, ?, ?, ?) ON CONFLICT (organisation_id, domain) DO NOTHING`,
		org, base, tok, stamp(time.Now()))
	if err != nil {
		return "", err
	}
	s.DB.QueryRowContext(ctx, `SELECT token FROM verified_domains WHERE organisation_id = ? AND domain = ?`, org, base).Scan(&tok)
	return tok, nil
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// verification: GET /api/projects/{id}/security/verification
func (s *Service) verification(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	host := hostOf(s.siteOf(ctx, pid(r)))
	if host == "" {
		send(w, 400, map[string]string{"code": "no_site", "message": "Add your site's address first, under Connect your site."})
		return
	}
	org := s.orgOf(ctx, pid(r))
	out := map[string]any{"host": host, "base": baseOf(host), "locked": LockedChecks}
	if d, m, ok := s.Covering(ctx, org, host); ok {
		var at, last string
		s.DB.QueryRowContext(ctx, `SELECT coalesce(verified_at, ''), coalesce(last_check_at, '') FROM verified_domains WHERE organisation_id = ? AND domain = ?`, org, d).Scan(&at, &last)
		out["verified"] = map[string]any{"domain": d, "method": m, "at": at, "last_check": last}
		send(w, 200, out)
		return
	}
	tok, err := s.tokenFor(ctx, org, host)
	if err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "Try again."})
		return
	}
	var row domainRow
	s.DB.QueryRowContext(ctx, `SELECT state, coalesce(last_error, ''), coalesce(last_check_at, ''), created_at FROM verified_domains WHERE organisation_id = ? AND domain = ?`, org, baseOf(host)).
		Scan(&row.State, &row.LastError.String, &row.LastCheck.String, &row.CreatedAt)
	out["state"] = row.State // pending | lapsed
	out["token"] = tok
	out["txt"] = map[string]string{"type": "TXT", "name": baseOf(host), "alt_name": "_clearlook-verification." + baseOf(host), "value": txtPrefix + tok}
	out["file"] = map[string]string{"url": "https://" + host + wellKnownPath, "body": tok}
	out["meta"] = map[string]string{"tag": fmt.Sprintf(`<meta name="%s" content="%s">`, metaName, tok)}
	if row.LastError.String != "" {
		out["problem"] = row.LastError.String
		out["last_check"] = row.LastCheck.String
	}
	send(w, 200, out)
}

// verifyNow: POST /api/projects/{id}/security/verification/check {method?}
func (s *Service) verifyNow(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := pid(r)
	host := hostOf(s.siteOf(ctx, p))
	if host == "" {
		send(w, 400, map[string]string{"code": "no_site", "message": "Add your site's address first, under Connect your site."})
		return
	}
	var in struct {
		Method string `json:"method"`
	}
	readJSON(r, &in)
	if in.Method != "" && in.Method != "dns" && in.Method != "file" && in.Method != "meta" {
		send(w, 400, map[string]string{"code": "invalid_method", "message": "Pick DNS, file or meta tag."})
		return
	}
	org := s.orgOf(ctx, p)
	if !s.allow("verify", p, 10*time.Second) {
		send(w, 429, map[string]string{"code": "too_soon", "message": "We looked a few seconds ago. Try again shortly."})
		return
	}
	tok, err := s.tokenFor(ctx, org, host)
	if err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "Try again."})
		return
	}
	pc, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	proof := s.Checker.Prove(pc, host, tok, in.Method)
	s.record(ctx, org, host, tok, proof)
	if proof.OK {
		// the verified checks run now, so their results are on the page within the minute
		go func() {
			c, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			s.run(c, p, s.siteOf(c, p), true) // the first verified run includes the file list
		}()
		send(w, 200, map[string]any{"verified": true, "method": proof.Method, "domain": proof.Domain})
		return
	}
	send(w, 200, map[string]any{"verified": false, "problem": proof.Problem + " We will keep checking every 5 minutes for 3 days."})
}

// record keeps what a proof attempt found on the base domain's row (and the host's own row for
// file and meta proofs, which cover only that host)
func (s *Service) record(ctx context.Context, org int64, host, tok string, p Proof) {
	now := stamp(time.Now())
	if p.OK {
		s.DB.ExecContext(ctx, `INSERT INTO verified_domains (organisation_id, domain, token, method, state, created_at, verified_at, last_check_at, fails, last_error, evidence)
			VALUES (?, ?, ?, ?, 'verified', ?, ?, ?, 0, NULL, ?)
			ON CONFLICT (organisation_id, domain) DO UPDATE SET method = excluded.method, state = 'verified', verified_at = coalesce(verified_domains.verified_at, excluded.verified_at),
			  last_check_at = excluded.last_check_at, fails = 0, last_error = NULL, evidence = excluded.evidence`,
			org, p.Domain, tok, p.Method, now, now, now, p.Evidence)
		slog.Info("domain verified", "organisation_id", org, "domain", p.Domain, "method", p.Method, "evidence", p.Evidence)
		// resolves a "no longer verified" alert, if one is open
		s.tell(ctx, org, p.Domain, p.Method, "info", p.Domain+" is verified again", "We found your verification, so its email and DNS checks run again.")
		return
	}
	s.DB.ExecContext(ctx, `UPDATE verified_domains SET last_check_at = ?, last_error = ? WHERE organisation_id = ? AND domain = ? AND state <> 'verified'`, now, p.Problem, org, baseOf(host))
}

func (s *Service) allow(kind string, id int64, every time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last == nil {
		s.last = map[string]time.Time{}
	}
	k := fmt.Sprintf("%s:%d", kind, id)
	if t, ok := s.last[k]; ok && time.Since(t) < every {
		return false
	}
	s.last[k] = time.Now()
	return true
}

// verifyDue: pending domains every 5 minutes for 3 days; verified ones daily, lapsing after 3
// failures in a row. Projects whose site a domain covers are told when it verifies or lapses.
func (s *Service) verifyDue(ctx context.Context) {
	now := time.Now()
	rows, err := s.DB.QueryContext(ctx, `SELECT id, organisation_id, domain, token, method, state, created_at, coalesce(last_check_at, ''), fails FROM verified_domains
		WHERE (state = 'pending' AND created_at > ? AND coalesce(last_check_at, '') < ?)
		   OR (state = 'verified' AND coalesce(last_check_at, '') < ?)`,
		stamp(now.Add(-pendingFor)), stamp(now.Add(-pendingEvery)), stamp(now.Add(-recheckEvery)))
	if err != nil {
		return
	}
	var due []domainRow
	for rows.Next() {
		var d domainRow
		rows.Scan(&d.ID, &d.Org, &d.Domain, &d.Token, &d.Method, &d.State, &d.CreatedAt, &d.LastCheck.String, &d.Fails)
		due = append(due, d)
	}
	rows.Close()
	for _, d := range due {
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		if d.State == "pending" {
			// a pending row is a base domain; any site under it may hold the file or meta tag
			hosts := s.hostsUnder(c, d.Org, d.Domain)
			if len(hosts) == 0 {
				hosts = []string{d.Domain}
			}
			for _, h := range hosts {
				if _, _, ok := s.Covering(c, d.Org, h); ok {
					continue // already proven (by a file or meta tag on this host)
				}
				if p := s.Checker.Prove(c, h, d.Token, ""); p.OK {
					s.record(c, d.Org, h, d.Token, p)
					break
				} else {
					s.record(c, d.Org, h, d.Token, p)
				}
			}
		} else {
			var p Proof
			switch d.Method.String {
			case "dns":
				p = s.Checker.proveDNS(c, d.Domain, d.Token)
			case "file":
				p = s.Checker.proveFile(c, d.Domain, d.Token)
			case "meta":
				p = s.Checker.proveMeta(c, d.Domain, d.Token)
			}
			if p.OK {
				s.DB.ExecContext(c, `UPDATE verified_domains SET last_check_at = ?, fails = 0, last_error = NULL WHERE id = ?`, stamp(now), d.ID)
			} else if d.Fails+1 >= lapseAfter {
				s.DB.ExecContext(c, `UPDATE verified_domains SET state = 'lapsed', last_check_at = ?, fails = ?, last_error = ? WHERE id = ?`, stamp(now), d.Fails+1, p.Problem, d.ID)
				s.tell(c, d.Org, d.Domain, d.Method.String, "warning", d.Domain+" is no longer verified",
					"We could not find your verification for 3 days in a row ("+p.Problem+"), so its email and DNS checks are paused. Put it back to restart them.")
			} else {
				s.DB.ExecContext(c, `UPDATE verified_domains SET last_check_at = ?, fails = ?, last_error = ? WHERE id = ?`, stamp(now), d.Fails+1, p.Problem, d.ID)
			}
		}
		cancel()
		pause := s.pause
		if pause == 0 {
			pause = time.Second // politeness between domains
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

// hostsUnder: the sites of the organisation's projects that sit on base
func (s *Service) hostsUnder(ctx context.Context, org int64, base string) []string {
	rows, err := s.DB.QueryContext(ctx, `SELECT coalesce(json_extract(settings, '$.site_url'), '') FROM projects WHERE organisation_id = ?`, org)
	if err != nil {
		return nil
	}
	defer rows.Close()
	seen := map[string]bool{}
	var out []string
	for rows.Next() {
		var site string
		rows.Scan(&site)
		if h := hostOf(site); h != "" && baseOf(h) == base && !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

// tell each project whose site the domain covers, through the project's alert places
func (s *Service) tell(ctx context.Context, org int64, domain, method, severity, title, summary string) {
	if s.Notice == nil {
		return
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, coalesce(json_extract(settings, '$.site_url'), '') FROM projects WHERE organisation_id = ?`, org)
	if err != nil {
		return
	}
	type pr struct {
		id   int64
		host string
	}
	var ps []pr
	for rows.Next() {
		var p pr
		var site string
		rows.Scan(&p.id, &site)
		p.host = hostOf(site)
		ps = append(ps, p)
	}
	rows.Close()
	for _, p := range ps {
		if p.host == domain || (method == "dns" && strings.HasSuffix(p.host, "."+domain)) || (method == "" && baseOf(p.host) == domain) {
			s.Notice(ctx, p.id, "domain:"+domain, severity, title, summary)
		}
	}
}
