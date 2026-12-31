package diagnosis

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

	"github.com/clearlookhq/clearlook/internal/clientip"
)

/* ─────────────────────────────────────────────────────────
 * THE PUBLIC CHECK (DX-14, DX-15): any website, no account
 *
 *   same eyes      the fetcher and the checks of the app, on an
 *                  Input with no visitors and no Search Console
 *   public only    private networks are refused even where a
 *                  self-hoster allows them for their own sites
 *   kept a day     one report a domain; asking again within 24
 *                  hours shows the one we have
 *   limits         a person's test (Turnstile), then 5 an hour and
 *                  20 a day a network, 3 an hour a website, and a
 *                  cap for everyone; nothing starts while the
 *                  machine is short of room
 *   who asked      counted in memory, never written down. How many asked,
 *                  and from which countries, is kept as daily totals that
 *                  say nothing of which site (tally.go)
 *   the owner      can hide it: from Diagnosis when the script on
 *                  the site is theirs, or with two lines in their
 *                  robots.txt, no account needed
 * ───────────────────────────────────────────────────────── */

var (
	errNotPublic = errors.New("not a public website")
	errOptedOut  = errors.New("the site asks not to be checked")
	errMoved     = errors.New("the homepage only sends people on")
)

// Refusal is an answer a person can act on
type Refusal struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	status  int
}

var refusals = map[string]Refusal{
	"not_public": {"not_public", "We can only check public websites.", 400},
	"address":    {"address", "That doesn't look like a website address. Try something like example.com.", 400},
	"private":    {"private", "The owner keeps this report private.", 403},
	"flagged":    {"flagged", "Google lists this site as unsafe, so we don't show a report for it.", 403},
	"person":     {"person", "We couldn't tell you're a person. Reload the page and try again.", 403},
	"too_many":   {"too_many", "You've run a few checks already. Try again in an hour.", 429},
	"too_many_d": {"too_many", "That's all the checks for today. Try again tomorrow.", 429},
	"site_busy":  {"site_busy", "This site was checked a few times just now. Try again in an hour.", 429},
	"busy":       {"busy", "A lot of people are checking sites right now. Try again in a few minutes.", 503},
	"off":        {"off", "The public check isn't switched on here.", 404},
	"failed":     {"failed", "The check didn't finish. Try again.", 502},
}

const (
	keepFor   = 24 * time.Hour
	downFor   = 15 * time.Minute // a site that was down may be back
	perIPHour = 5
	perIPDay  = 20
	perHost   = 3
	waiting   = 60 // checks waiting or running, at most
)

// Public answers /api/check for people with no account
type Public struct {
	DB *sql.DB
	// Check looks from outside. Its fetcher must be PublicOnly
	Check *Service
	On    bool
	// Turnstile (Cloudflare's test that someone is a person). Without a secret nobody is asked, which
	// only development may do
	SiteKey, Secret, VerifyURL string
	// Sites are the addresses the test may have been passed on; empty = any
	Sites []string
	// Web Risk: Google's list of unsafe sites. Without a key nothing is asked
	RiskKey, RiskURL string
	// Brave Search: what people find when they look the site up. Without a key it isn't offered
	BraveKey, BraveURL string
	// Hourly is the cap for everyone together; 0 = 1,000
	Hourly int
	// Loose lifts the limits on one person and one site: development
	Loose    bool
	UserID   userFn
	Operator func(*http.Request) bool
	// Country a request came from, two letters; nil = not known
	Country func(*http.Request) string

	mu      sync.Mutex
	running map[string]*look
	failed  map[string]Refusal
	hits    map[string][]time.Time
	swept   time.Time
	lookups map[string]*Lookup // never written down: search.go
	asked   []time.Time
	lanes   chan struct{}
	once    sync.Once
	cards   cards
	origin  func(host string) string                                 // tests
	ended   func(host string) (string, string)                       // tests: the name of the site a check ended on
	txt     func(ctx context.Context, name string) ([]string, error) // tests
	room    func() bool                                              // tests
}

type look struct {
	started time.Time
	from    string // page, or app: who asked
	steps   []string
}

func (p *Public) init() {
	p.once.Do(func() {
		p.running, p.failed, p.hits = map[string]*look{}, map[string]Refusal{}, map[string][]time.Time{}
		// a check mostly waits (one request a second a site), so a dozen at once is still little work
		p.lanes = make(chan struct{}, 12)
		p.Check.init()
		if p.origin == nil {
			p.origin = func(h string) string { return "https://" + h }
		}
		if p.ended == nil {
			p.ended = PublicHost
		}
		if p.room == nil {
			p.room = room
		}
	})
}

func (p *Public) now() time.Time { return p.Check.now() }

/* ── what may be checked ── */

var label = regexp.MustCompile(`^[a-z0-9_]([a-z0-9_-]{0,61}[a-z0-9_])?$`)

// names that never lead to a public website
var inside = map[string]bool{"local": true, "localhost": true, "internal": true, "intranet": true, "lan": true, "home": true, "corp": true, "private": true,
	"localdomain": true, "test": true, "example": true, "invalid": true, "onion": true, "arpa": true, "alt": true}

// PublicHost reads what a person typed as a domain: lower case, no www., no path
func PublicHost(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 2000 {
		return "", "address"
	}
	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", "address"
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.User != nil {
		return "", "address"
	}
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if _, err := netip.ParseAddr(h); err == nil || strings.Contains(h, ":") {
		return "", "not_public"
	}
	if q := u.Port(); q != "" && q != "80" && q != "443" {
		return "", "not_public"
	}
	if h, err = idna.Lookup.ToASCII(h); err != nil || len(h) > 253 {
		return "", "address"
	}
	parts := strings.Split(h, ".")
	last := parts[len(parts)-1]
	if inside[last] {
		return "", "not_public"
	}
	if len(parts) < 2 {
		return "", "address"
	}
	for _, l := range parts {
		if !label.MatchString(l) {
			return "", "address"
		}
	}
	// 127.1, 0x7f.1 and the like: some systems read them as addresses
	if last[0] >= '0' && last[0] <= '9' {
		return "", "not_public"
	}
	return bare(h), ""
}

// owner is the domain someone registered: shop.example.co.uk belongs to example.co.uk, so made-up
// subdomains share one limit. Sites on a shared host (name.vercel.app) are each their own
func owner(h string) string {
	if d, err := publicsuffix.EffectiveTLDPlusOne(h); err == nil {
		return d
	}
	return h
}

func bare(h string) string {
	if rest, ok := strings.CutPrefix(h, "www."); ok && strings.Contains(rest, ".") {
		return rest
	}
	return h
}

/* ── limits ── */

// network is who is asking, for counting: an address, or the /64 an IPv6 one sits in
func network(r *http.Request) string {
	h := clientip.Of(r)
	if x, _, err := net.SplitHostPort(h); err == nil {
		h = x
	}
	a, err := netip.ParseAddr(h)
	if err != nil {
		return h
	}
	if a = a.Unmap(); a.Is6() {
		if n, err := a.Prefix(64); err == nil {
			return n.String()
		}
	}
	return a.String()
}

func since(at []time.Time, from time.Time) int {
	n := 0
	for _, t := range at {
		if t.After(from) {
			n++
		}
	}
	return n
}

// forget drops counts older than a day. p.mu is held
func (p *Public) forget(now time.Time) {
	if now.Sub(p.swept) > 10*time.Minute {
		p.swept = now
		for k, at := range p.hits {
			if since(at, now.Add(-24*time.Hour)) == 0 {
				delete(p.hits, k)
			}
		}
	}
}

// allowed says why a new check can't start now; take counts it when it can. p.mu is held
func (p *Public) allowed(ip, site string, take bool) string {
	now := p.now()
	p.forget(now)
	hour, day := now.Add(-time.Hour), now.Add(-24*time.Hour)
	team := strings.HasPrefix(ip, "project ") // signed in: its allowance is counted in the database
	all := p.Hourly
	if all == 0 {
		all = 1000
	}
	switch {
	case p.Loose:
	case !team && since(p.hits["ip|"+ip], hour) >= perIPHour:
		return "too_many"
	case !team && since(p.hits["ip|"+ip], day) >= perIPDay:
		return "too_many_d"
	case since(p.hits["host|"+site], hour) >= perHost:
		return "site_busy"
	case since(p.hits["all"], hour) >= all, len(p.running) >= waiting:
		return "busy"
	}
	if take {
		for k, keep := range map[string]time.Time{"ip|" + ip: day, "host|" + site: hour, "all": hour} {
			var left []time.Time
			for _, t := range p.hits[k] {
				if t.After(keep) {
					left = append(left, t)
				}
			}
			p.hits[k] = append(left, now)
		}
	}
	return ""
}

// person asks Cloudflare whether the test was passed. Who is asking is not sent
func (p *Public) person(ctx context.Context, token string) bool {
	if p.Secret == "" {
		return true
	}
	if token == "" || len(token) > 2048 {
		return false
	}
	at := p.VerifyURL
	if at == "" {
		at = "https://challenges.cloudflare.com/turnstile/v0/siteverify"
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", at, strings.NewReader(url.Values{"secret": {p.Secret}, "response": {token}}.Encode()))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Warn("public check: turnstile", "err", err)
		return false
	}
	defer res.Body.Close()
	var out struct {
		Success  bool
		Hostname string
	}
	if json.NewDecoder(http.MaxBytesReader(nil, res.Body, 64<<10)).Decode(&out) != nil || !out.Success {
		return false
	}
	if len(p.Sites) == 0 {
		return true
	}
	for _, s := range p.Sites {
		if strings.EqualFold(hostOnly(hostName(s)), out.Hostname) {
			return true
		}
	}
	return false
}

// unsafe asks Google's Web Risk about a domain. When it doesn't answer we carry on: the report shows
// words, never the site itself
func (p *Public) unsafe(ctx context.Context, host string) bool {
	if p.RiskKey == "" {
		return false
	}
	at := p.RiskURL
	if at == "" {
		at = "https://webrisk.googleapis.com/v1/uris:search"
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	q := url.Values{"uri": {"https://" + host + "/"}, "threatTypes": {"MALWARE", "SOCIAL_ENGINEERING", "UNWANTED_SOFTWARE"}}
	req, err := http.NewRequestWithContext(ctx, "GET", at+"?"+q.Encode(), nil)
	if err != nil {
		return false
	}
	req.Header.Set("X-Goog-Api-Key", p.RiskKey) // in a header, so it never lands in an error or a log
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Warn("public check: web risk didn't answer")
		return false
	}
	defer res.Body.Close()
	var out struct {
		Threat *struct{ ThreatTypes []string }
	}
	if res.StatusCode != 200 {
		slog.Warn("public check: web risk", "status", res.StatusCode)
		return false
	}
	json.NewDecoder(http.MaxBytesReader(nil, res.Body, 64<<10)).Decode(&out)
	return out.Threat != nil && len(out.Threat.ThreatTypes) > 0
}

/* ── one report a domain ── */

// PublicView is what the page shows for a domain
type PublicView struct {
	State   string   `json:"state"` // none | checking | ok | refused
	Host    string   `json:"host"`
	Steps   []string `json:"steps,omitempty"`
	Refused *Refusal `json:"refused,omitempty"`
	// LedTo: the site sends visitors to another domain, and that is the one we looked at
	LedTo  string  `json:"led_to,omitempty"`
	Fresh  bool    `json:"fresh"` // under a day old: asking again shows this one
	Report *Report `json:"report,omitempty"`
	// Says is the answer in a sentence for someone who doesn't own the site (link previews)
	Says string `json:"says,omitempty"`
}

// theirs turns a sentence to the owner into one about the site
func theirs(s string) string {
	return strings.NewReplacer("Your site", "This site", "your site", "this site", "Your ", "Its ", "your ", "its ").Replace(s)
}

type row struct {
	final, ran, state, hidden, report string
	found                             bool
}

func (p *Public) row(ctx context.Context, host string) row {
	var r row
	r.found = p.DB.QueryRowContext(ctx, `SELECT final_host, ran_at, state, hidden, report FROM public_checks WHERE host = ?`, host).Scan(&r.final, &r.ran, &r.state, &r.hidden, &r.report) == nil
	return r
}

// hidden: the owner keeps it private, under this name or the one it leads to
func (p *Public) hidden(ctx context.Context, hosts ...string) bool {
	for _, h := range hosts {
		if h != "" && p.row(ctx, h).hidden != "" {
			return true
		}
	}
	return false
}

func (r row) fresh(now time.Time) bool {
	keep := keepFor
	if r.state == "unreachable" || r.state == "blocked_check" {
		keep = downFor
	}
	return r.report != "{}" && now.Sub(parseAt(r.ran)) < keep
}

func refuse(code string) *Refusal { x := refusals[code]; return &x }

func (p *Public) view(ctx context.Context, host string) PublicView {
	p.init()
	out := PublicView{State: "none", Host: host}
	// what is running is read before what is kept: a check that ends in between is then found kept
	p.mu.Lock()
	if l := p.running[host]; l != nil {
		out.State, out.Steps = "checking", append([]string{}, l.steps...)
	}
	bad, isBad := p.failed[host]
	p.mu.Unlock()
	r := p.row(ctx, host)
	if p.hidden(ctx, host, r.final) {
		return PublicView{State: "refused", Host: host, Refused: refuse("private")}
	}
	if out.State == "checking" {
		return out
	}
	// a check that didn't finish doesn't take an earlier report away
	if isBad && (r.report == "{}" || !r.found || (bad.Code != "busy" && bad.Code != "failed")) {
		out.State, out.Refused = "refused", &bad
		return out
	}
	rep := &Report{}
	if !r.found || r.report == "{}" || json.Unmarshal([]byte(r.report), rep) != nil {
		return out
	}
	out.State, out.Report, out.Fresh, out.Says = "ok", rep, r.fresh(p.now()), theirs(rep.Verdict.Title)
	if r.final != "" && r.final != host {
		out.LedTo = r.final
	}
	return out
}

// start begins a check unless one is kept or running
func (p *Public) start(ctx context.Context, host, ip, token string, again bool) *Refusal {
	p.init()
	r := p.row(ctx, host)
	if p.hidden(ctx, host, r.final) {
		return refuse("private")
	}
	if r.found && r.fresh(p.now()) && !again {
		return nil
	}
	ask := func(take bool) (bool, string) {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.running[host] != nil {
			return true, ""
		}
		if why := p.allowed(ip, owner(host), take); why != "" {
			return false, why
		}
		if take {
			p.running[host] = &look{started: p.now(), from: "page"}
			delete(p.failed, host)
		}
		return false, ""
	}
	on, why := ask(false)
	if on {
		return nil
	}
	if why == "" && !p.room() {
		why = "busy"
	}
	if why == "" && !p.person(ctx, token) {
		why = "person"
	}
	if why == "" {
		if on, why = ask(true); on {
			return nil
		}
	}
	if why != "" {
		return refuse(why)
	}
	go p.run(host)
	return nil
}

// begin checks a site again for its owner: no test and no kept report, the same limits
func (p *Public) begin(host, ip string) *Refusal {
	p.init()
	if !p.room() {
		return refuse("busy")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running[host] != nil {
		return nil
	}
	if why := p.allowed(ip, "theirs "+host, true); why != "" {
		return refuse(why)
	}
	p.running[host] = &look{started: p.now()}
	delete(p.failed, host)
	go p.run(host)
	return nil
}

// beginFor checks a site for someone signed in: their own allowance, and the site's and the server's limits
func (p *Public) beginFor(ctx context.Context, host, who string) *Refusal {
	p.init()
	if p.hidden(ctx, host, p.row(ctx, host).final) {
		return refuse("private")
	}
	if !p.room() {
		return refuse("busy")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.running[host] != nil {
		return nil
	}
	if why := p.allowed(who, owner(host), true); why != "" {
		return refuse(why)
	}
	p.running[host] = &look{started: p.now()}
	delete(p.failed, host)
	go p.run(host)
	return nil
}

// fell remembers why there is no report, for the page that asks next. p.mu is held
func (p *Public) fell(host, why string) {
	if len(p.failed) > 500 {
		p.failed = map[string]Refusal{}
	}
	p.failed[host] = refusals[why]
}

func (p *Public) run(host string) {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	defer cancel()
	why := ""
	defer func() {
		if x := recover(); x != nil { // a page we can't read must not take the server with it
			slog.Error("public check", "err", x)
			why = "failed"
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.running, host)
		if why != "" {
			p.fell(host, why)
			go p.count(tick{"ended", why})
		}
	}()
	select {
	case p.lanes <- struct{}{}:
		defer func() { <-p.lanes }()
	case <-ctx.Done():
		why = "busy"
		return
	}
	if err := p.look(ctx, host); err != nil {
		switch {
		case errors.Is(err, errOptedOut), errors.Is(err, errFlagged):
			// an older report goes too
			p.DB.ExecContext(ctx, `UPDATE public_checks SET report = '{}' WHERE host = ? OR final_host = ?`, host, host)
		}
		switch {
		case errors.Is(err, errNotPublic):
			why = "not_public"
		case errors.Is(err, errOptedOut):
			why = "private"
		case errors.Is(err, errFlagged):
			why = "flagged"
		default:
			why = "failed"
			slog.Info("public check not finished", "err", err)
		}
	}
}

var errFlagged = errors.New("listed as unsafe")

func (p *Public) look(ctx context.Context, host string) error {
	if p.unsafe(ctx, host) {
		return errFlagged
	}
	step := func(s string) {
		p.mu.Lock()
		if l := p.running[host]; l != nil && (len(l.steps) == 0 || l.steps[len(l.steps)-1] != s) {
			if found, ok := strings.CutPrefix(s, "\t"); ok && len(l.steps) > 0 {
				if last := &l.steps[len(l.steps)-1]; !strings.Contains(*last, "\t") {
					*last += "\t" + found
				}
			} else if !ok {
				l.steps = append(l.steps, publicStep(s))
			}
		}
		p.mu.Unlock()
	}
	who := "app"
	p.mu.Lock()
	if l := p.running[host]; l != nil && l.from != "" {
		who = l.from
	}
	p.mu.Unlock()
	began := time.Now()
	in, err := p.Check.gather(ctx, 0, p.origin(host), scope{outside: true}, step)
	if errors.Is(err, errMoved) { // "Redirecting...": a browser goes on, most often to www.
		if in, err = p.Check.gather(ctx, 0, p.origin("www."+host), scope{outside: true}, step); err != nil || !in.Pages[0].Browser.OK() {
			in, err = p.Check.gather(ctx, 0, p.origin(host), scope{outside: true, stub: true}, step)
		}
	}
	if err != nil {
		return err
	}
	// some sites only answer with www.
	if f := in.Pages[0].Browser; f.Problem != "" && f.Problem != "timeout" {
		if again, err := p.Check.gather(ctx, 0, p.origin("www."+host), scope{outside: true}, step); errors.Is(err, errOptedOut) || errors.Is(err, errNotPublic) {
			return err
		} else if err == nil && again.Pages[0].Browser.Problem == "" {
			in = again
		}
	}
	// the same spelling rules as a typed address, or victim.com. would pass for another site
	final, why := p.ended(in.Host)
	if why != "" {
		return errNotPublic
	}
	if final != host {
		if p.hidden(ctx, final) {
			return errOptedOut
		}
		if p.unsafe(ctx, final) {
			return errFlagged
		}
	}
	rep := Diagnose(in)
	rep.Face = faceOf(in)
	rep.Saw = &Saw{Address: short(in.Pages[0].URL), Listed: len(in.Sitemap), Seconds: int(time.Since(began).Seconds())}
	for _, l := range in.Pages {
		if l.Page != nil && l.Browser.OK() {
			rep.Saw.Pages++
		}
	}
	for _, a := range in.Access {
		if a.Name != "Google-Extended" && a.Name != "Applebot-Extended" {
			rep.Saw.Crawlers++
		}
	}
	if home := in.Pages[0].Page; home != nil {
		rep.Script = map[bool]string{true: "elsewhere"}[home.Key != ""] // someone already measures it with Clearlook
	}
	was := &Report{}
	if r := p.row(ctx, host); r.final == final && json.Unmarshal([]byte(r.report), was) == nil {
		rep.Since = sinceThen(was, rep, in)
	}
	rep.mask()
	b, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	if len(b) > 400<<10 { // the words of every page are the part we can do without
		for i := range rep.Read {
			rep.Read[i].Lines, rep.Read[i].Cut = rep.Read[i].Lines[:min(len(rep.Read[i].Lines), 12)], true
		}
		b, err = json.Marshal(rep)
	}
	if len(b) > 400<<10 { // a real site's report is about 60 KB
		return errors.New("the report is too large to keep")
	}
	at := in.Now.UTC().Format(time.RFC3339)
	var runs int
	p.DB.QueryRowContext(ctx, `SELECT runs FROM public_checks WHERE host = ?`, host).Scan(&runs)
	_, err = p.DB.ExecContext(ctx, `INSERT INTO public_checks (host, final_host, first_at, ran_at, state, runs, report) VALUES (?, ?, ?, ?, ?, 1, ?)
		ON CONFLICT (host) DO UPDATE SET final_host = excluded.final_host, ran_at = excluded.ran_at, state = excluded.state, runs = runs + 1, report = excluded.report,
			first_at = CASE WHEN first_at = '' THEN excluded.first_at ELSE first_at END`, host, final, at, at, rep.Verdict.State, string(b))
	if err == nil {
		p.tallyReport(rep, runs == 0, who)
	}
	p.sweep(ctx)
	return err
}

// publicStep: the same steps, said to someone who may not own the site
func publicStep(s string) string {
	s = strings.ReplaceAll(s, "your pages", "the pages")
	s = strings.ReplaceAll(s, "your homepage", "the homepage")
	s = strings.ReplaceAll(s, "your sitemap", "the sitemap")
	s = strings.ReplaceAll(s, "your link previews", "link previews")
	s = strings.ReplaceAll(s, "your links", "the links")
	return strings.ReplaceAll(s, "reach you", "get in")
}

// sweep drops reports after 30 days and the domain itself after 90; what an owner hid stays hidden
func (p *Public) sweep(ctx context.Context) {
	day := func(n int) string { return p.now().AddDate(0, 0, -n).Format(time.RFC3339) }
	p.DB.ExecContext(ctx, `UPDATE public_checks SET report = '{}' WHERE ran_at < ? AND report <> '{}'`, day(30))
	p.DB.ExecContext(ctx, `DELETE FROM public_checks WHERE ran_at < ? AND hidden = ''`, day(90))
	p.DB.ExecContext(ctx, `DELETE FROM public_check_cache WHERE at < ?`, day(30))
	p.DB.ExecContext(ctx, `UPDATE diagnosis_said SET host = '' WHERE day < ? AND host <> '' AND NOT EXISTS (SELECT 1 FROM diagnosis_said b WHERE b.day = diagnosis_said.day AND b.finding = diagnosis_said.finding AND b.said = diagnosis_said.said AND b.host = '')`, day(90)[:10])
}

/* ── the addresses ── */

func (p *Public) Mount(mux *http.ServeMux, guard Guard, person func(http.HandlerFunc) http.HandlerFunc) {
	p.init()
	// the page is on another address (clearlook.dev), and nothing here reads a cookie
	open := func(h http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Access-Control-Allow-Origin", "*")
			h(w, r)
		}
	}
	// a browser asks first, for every address that is sent something
	may := open(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		w.Header().Set("Access-Control-Max-Age", "86400")
		w.WriteHeader(204)
	})
	mux.HandleFunc("OPTIONS /api/check", may)
	mux.HandleFunc("OPTIONS /api/check/did", may)
	mux.HandleFunc("POST /api/check/did", open(p.did))
	mux.HandleFunc("OPTIONS /api/check/{host}/{what}", may)
	mux.HandleFunc("GET /api/check", open(p.config))
	mux.HandleFunc("POST /api/check", open(p.ask))
	mux.HandleFunc("GET /api/check/{host}", open(p.get))
	mux.HandleFunc("POST /api/check/{host}/private", open(p.leave))
	mux.HandleFunc("POST /api/check/{host}/said", open(p.said))
	mux.HandleFunc("POST /api/check/{host}/beside", open(p.beside))
	mux.HandleFunc("GET /api/check/{host}/lookup", open(p.lookup))
	mux.HandleFunc("GET /api/check/{host}/shot", open(p.shot))
	mux.HandleFunc("GET /api/check/{host}/card.png", open(p.card))
	mux.HandleFunc("GET /api/projects/{id}/diagnosis/public", guard("viewer", p.mine))
	mux.HandleFunc("POST /api/projects/{id}/diagnosis/public", guard("editor", p.setMine))
	mux.HandleFunc("POST /api/projects/{id}/diagnosis/claim", guard("editor", p.claim))
	mux.HandleFunc("GET /api/projects/{id}/diagnosis/clients", guard("viewer", p.clients))
	mux.HandleFunc("POST /api/projects/{id}/diagnosis/clients", guard("editor", p.addClients))
	mux.HandleFunc("DELETE /api/projects/{id}/diagnosis/clients/{host}", guard("editor", p.dropClient))
	mux.HandleFunc("GET /api/client/{token}", p.client)
	mux.HandleFunc("GET /api/client/{token}/shot", p.clientShot)
	if person != nil {
		mux.HandleFunc("GET /api/instance/public-check", person(p.numbers))
		mux.HandleFunc("POST /api/instance/public-check", person(p.takeDown))
	}
}

func (p *Public) config(w http.ResponseWriter, r *http.Request) {
	send(w, 200, map[string]any{"on": p.On, "site_key": p.SiteKey, "lookup": p.BraveKey != ""})
}

func no(w http.ResponseWriter, x *Refusal) { fail(w, x.status, x.Code, x.Message) }

func (p *Public) ask(w http.ResponseWriter, r *http.Request) {
	if !p.On {
		no(w, refuse("off"))
		return
	}
	var b struct {
		URL, Token string
		Again      bool   // a person pressed Check again: they fixed something, or don't believe us
		From       string // the site that sent them to the page
	}
	readJSON(r, &b)
	ticks := p.from(r, "asked", b.From)
	defer func() { p.count(ticks...) }()
	host, why := PublicHost(b.URL)
	if why != "" {
		ticks = append(ticks, tick{"refused", why})
		no(w, refuse(why))
		return
	}
	if x := p.start(r.Context(), host, network(r), b.Token, b.Again); x != nil {
		ticks = append(ticks, tick{"refused", x.Code})
		no(w, x)
		return
	}
	v := p.view(r.Context(), host)
	ticks = append(ticks, tick{"answered", map[bool]string{true: "kept", false: "new"}[v.State == "ok"]})
	if b.Again {
		ticks = append(ticks, tick{"again", ""})
	}
	send(w, 200, v)
}

// hostIn is the domain in the address, as we would have kept it
func (p *Public) hostIn(w http.ResponseWriter, r *http.Request) (string, bool) {
	host, why := PublicHost(r.PathValue("host"))
	if why != "" || !p.On {
		if why == "" {
			why = "off"
		}
		no(w, refuse(why))
		return "", false
	}
	return host, true
}

func (p *Public) get(w http.ResponseWriter, r *http.Request) {
	if host, ok := p.hostIn(w, r); ok {
		send(w, 200, p.view(r.Context(), host))
	}
}

// leave: someone says their robots.txt now asks us to stay out. We read that one file and, if it does,
// the report goes at once instead of when its day is up. Anyone may ask: only the site can say yes
func (p *Public) leave(w http.ResponseWriter, r *http.Request) {
	host, ok := p.hostIn(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	now, key := p.now(), "leave|"+network(r)
	p.mu.Lock()
	p.forget(now)
	// counted by who asks only: a limit on the site would let strangers use up its owner's turns
	full := !p.Loose && since(p.hits[key], now.Add(-time.Hour)) >= 10
	if !full {
		p.hits[key] = append(p.hits[key], now)
	}
	p.mu.Unlock()
	if full {
		no(w, refuse("too_many"))
		return
	}
	from := p.origin(host)
	if v := p.view(ctx, host); v.Report != nil {
		from = v.Report.Site
	}
	f := p.Check.Fetch.Get(ctx, strings.TrimSuffix(from, "/")+"/robots.txt")
	if f.Problem != "" || !ParseRobots(f.Status, string(f.Body)).Refuses("Clearlook-Check") {
		fail(w, 409, "not_yet", "We read robots.txt just now and the two lines aren't there yet.")
		return
	}
	if _, err := p.DB.ExecContext(ctx, `UPDATE public_checks SET report = '{}' WHERE host = ? OR final_host = ?`, host, host); err != nil {
		fail(w, 500, "internal", "That didn't save. Try again.")
		return
	}
	p.mu.Lock()
	p.fell(host, "private")
	p.mu.Unlock()
	send(w, 200, p.view(ctx, host))
}

func (p *Public) shot(w http.ResponseWriter, r *http.Request) {
	host, ok := p.hostIn(w, r)
	if !ok {
		return
	}
	v := p.view(r.Context(), host)
	if v.State != "ok" {
		http.NotFound(w, r)
		return
	}
	var d string
	if _, ok := p.Check.cached(r.Context(), 0, hostName(v.Report.Site)+"|shot:"+r.URL.Query().Get("path"), &d); !ok {
		http.NotFound(w, r)
		return
	}
	kind, b := picture(d)
	if kind == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Write(b)
}

/* ── the owner, and the person who runs the server ── */

// owns: the site's own homepage carries this project's key, which only its owner can put there
func (p *Public) owns(ctx context.Context, pid int64) (string, bool) {
	var script, site string
	p.DB.QueryRowContext(ctx, `SELECT coalesce(json_extract(report, '$.script'), ''), coalesce(json_extract(report, '$.site'), '') FROM diagnosis_runs WHERE project_id = ? AND report <> '{}' ORDER BY ran_at DESC, id DESC LIMIT 1`, pid).Scan(&script, &site)
	host, why := PublicHost(site)
	if why == "" && script == "here" {
		return host, true
	}
	return p.claimed(ctx, pid)
}

func (p *Public) mine(w http.ResponseWriter, r *http.Request) {
	host, ok := p.owns(r.Context(), pidOf(r))
	if !ok || !p.On {
		out := map[string]any{"on": false}
		if site, key := p.proof(r.Context(), pidOf(r)); p.On && site != "" && key != "" { // another way to say it is theirs
			out["claim"] = map[string]string{"host": site, "key": key}
		}
		send(w, 200, out)
		return
	}
	send(w, 200, map[string]any{"on": true, "host": host, "hidden": p.row(r.Context(), host).hidden != ""})
}

func (p *Public) hide(ctx context.Context, host, who string) error {
	at := p.now().Format(time.RFC3339)
	_, err := p.DB.ExecContext(ctx, `INSERT INTO public_checks (host, first_at, hidden) VALUES (?, ?, ?) ON CONFLICT (host) DO UPDATE SET hidden = excluded.hidden, report = CASE WHEN excluded.hidden = '' THEN report ELSE '{}' END`, host, at, who)
	return err
}

func (p *Public) setMine(w http.ResponseWriter, r *http.Request) {
	host, ok := p.owns(r.Context(), pidOf(r))
	if !ok {
		fail(w, 403, "not_yours", "We can only do this once we know the site is yours: put the script on your homepage, or prove it another way.")
		return
	}
	var b struct{ Hidden, Refresh bool }
	readJSON(r, &b)
	was := p.row(r.Context(), host).hidden
	if was == "operator" {
		fail(w, 403, "taken_down", "The people who run this server took this report down.")
		return
	}
	if b.Refresh { // the owner may have it made again before its day is up
		if was != "" {
			fail(w, 409, "hidden", "Show the report first.")
			return
		}
		if x := p.begin(host, network(r)); x != nil {
			no(w, x)
			return
		}
		send(w, 200, map[string]any{"on": true, "host": host, "hidden": false, "refreshing": true})
		return
	}
	if err := p.hide(r.Context(), host, map[bool]string{true: "owner"}[b.Hidden]); err != nil {
		fail(w, 500, "internal", "That didn't save. Try again.")
		return
	}
	p.mine(w, r)
}

func (p *Public) operator(w http.ResponseWriter, r *http.Request) bool {
	if p.Operator == nil || !p.Operator(r) {
		fail(w, 403, "forbidden", "Only the person who runs this server can do this.")
		return false
	}
	return true
}

// numbers: how the public check is doing (PRD, Measurement)
func (p *Public) numbers(w http.ResponseWriter, r *http.Request) {
	if !p.operator(w, r) {
		return
	}
	ctx := r.Context()
	var runs, sites, week, hid, installed int
	p.DB.QueryRowContext(ctx, `SELECT coalesce(sum(runs), 0), count(CASE WHEN runs > 0 THEN 1 END), count(CASE WHEN ran_at > ? THEN 1 END), count(CASE WHEN hidden <> '' THEN 1 END) FROM public_checks`, p.now().AddDate(0, 0, -7).Format(time.RFC3339)).Scan(&runs, &sites, &week, &hid)
	joined := p.joined(ctx)
	for _, j := range joined {
		if j.script {
			installed++
		}
	}
	p.mu.Lock()
	now := len(p.running)
	p.mu.Unlock()
	// what people said about a finding in the last 90 days, the most doubted first
	type said struct {
		Finding     string `json:"finding"`
		Title       string `json:"title"`
		Wrong       int    `json:"wrong"`
		Intentional int    `json:"intentional"`
		Helped      int    `json:"helped"`
	}
	list := []said{}
	if rows, err := p.DB.QueryContext(ctx, `SELECT finding, sum(CASE WHEN said = 'wrong' THEN n ELSE 0 END), sum(CASE WHEN said = 'intentional' THEN n ELSE 0 END), sum(CASE WHEN said = 'helped' THEN n ELSE 0 END)
		FROM diagnosis_said WHERE day >= ? GROUP BY finding ORDER BY 2 DESC, 3 DESC, 1 LIMIT 100`, p.now().AddDate(0, 0, -90).Format("2006-01-02")); err == nil {
		for rows.Next() {
			var x said
			rows.Scan(&x.Finding, &x.Wrong, &x.Intentional, &x.Helped)
			x.Title = R.Check(x.Finding).Title
			list = append(list, x)
		}
		rows.Close()
	}
	send(w, 200, map[string]any{"said": list, "on": p.On, "person_test": p.Secret != "", "unsafe_list": p.RiskKey != "", "runs": runs, "sites": sites, "week": week, "hidden": hid, "running": now, "added": len(joined), "installed": installed})
}

func (p *Public) takeDown(w http.ResponseWriter, r *http.Request) {
	if !p.operator(w, r) {
		return
	}
	var b struct {
		Host   string
		Hidden bool
	}
	readJSON(r, &b)
	host, why := PublicHost(b.Host)
	if why != "" {
		no(w, refuse(why))
		return
	}
	if err := p.hide(r.Context(), host, map[bool]string{true: "operator"}[b.Hidden]); err != nil {
		fail(w, 500, "internal", "That didn't save. Try again.")
		return
	}
	slog.Info("audit", "action", "public_check_hidden", "host", host, "hidden", b.Hidden)
	send(w, 200, map[string]any{"host": host, "hidden": b.Hidden})
}
