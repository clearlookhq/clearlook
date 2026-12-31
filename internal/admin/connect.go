package admin

// Connect (onboarding): the person types their site's address, the server opens the page and
// says what it is built with, so the app can show the few steps for that platform, and whether
// our script with one of this project's write keys is already on it.
//
//   GET  /api/projects/{id}/connect          the saved site address
//   POST /api/projects/{id}/connect/check    {url} → platform, installed, ...
//
// The fetch is made from the server, so it refuses private, loopback, link-local and other
// internal addresses at dial time (each redirect is dialled again), unless this install itself
// runs on localhost. On a cloud machine that keeps the metadata service out of reach.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/quota"
	"github.com/clearlookhq/clearlook/internal/shared"
	"github.com/clearlookhq/clearlook/internal/store"
)

type siteCheck struct {
	URL        string `json:"url"`
	Host       string `json:"host"`
	Reachable  bool   `json:"reachable"`
	Error      string `json:"error,omitempty"`
	Platform   string `json:"platform"` // wordpress shopify webflow framer wix squarespace ghost nextjs nuxt astro spa html
	GTM        bool   `json:"gtm"`
	Cloudflare bool   `json:"cloudflare"`
	Installed  bool   `json:"installed"` // our script with one of this project's live write keys
	OtherKey   bool   `json:"other_key"` // our script, but a key this project does not have
	// what would stop it working (PRD 34.5.5)
	Blocked []string    `json:"blocked,omitempty"` // the site's security policy refuses "script" and/or "connect"
	Consent string      `json:"consent,omitempty"` // a consent manager that may hold the script back
	Hosts   []hostCount `json:"hosts,omitempty"`   // where page views came from in the last day
}

// connectInfo: the saved address, the key the snippet uses, and whether any event has ever
// arrived (pages show a setup card until one does). Write keys are public (they only send
// events), so the snippet's key is kept readable in the project's settings; an admin who opens
// this for a project without one gets a new key made for it.
func (a *API) connectInfo(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	var site, key, currency string
	a.db().QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.site_url'), ''), coalesce(json_extract(settings, '$.snippet_key'), ''), coalesce(json_extract(settings, '$.currency'), 'USD') FROM projects WHERE id = ?`, pid).Scan(&site, &key, &currency)
	if key != "" {
		var live int
		a.db().QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE project_id = ? AND kind = 'write' AND revoked_at IS NULL AND key_hash = ?`, pid, auth.Sha(key)).Scan(&live)
		if live == 0 {
			key = ""
		}
	}
	if key == "" && auth.ProjectRole(ctx, a.db(), a.who(r), pid) == "admin" {
		key, _ = a.snippetKey(ctx, pid, a.who(r).UserID)
	}
	send(w, 200, map[string]any{"site_url": site, "key": key, "currency": currency, "has_data": a.hasData(ctx, pid), "recent_data": a.recentData(ctx, pid), "flags": a.hasFlags(ctx, pid)})
}

// recentData: did any event arrive in the last 7 days? "Installed" ticks use this, so a site
// whose script was removed (or never really added) stops claiming it is set up.
func (a *API) recentData(ctx context.Context, pid int64) bool {
	var cf int
	if a.db().QueryRowContext(ctx, `SELECT 1 FROM projects p JOIN project_collectors c ON c.project_id = p.id WHERE p.id = ? AND p.data_mode = 'cloudflare'`, pid).Scan(&cf) == nil {
		return true
	}
	d, ok := a.Events.(interface{ DB() *sql.DB })
	if !ok {
		return true
	}
	var one int
	since := time.Now().UTC().AddDate(0, 0, -7).Format("2006-01-02 15:04:05")
	return d.DB().QueryRowContext(ctx, `SELECT 1 FROM events WHERE project_id = ? AND event <> '$verify' AND timestamp >= CAST(? AS TIMESTAMP) LIMIT 1`, uint64(pid), since).Scan(&one) == nil
}

// snippetKey makes the write key the snippet shows and keeps it on the project.
func (a *API) snippetKey(ctx context.Context, pid, uid int64) (string, error) {
	var org int64
	if err := a.db().QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, pid).Scan(&org); err != nil {
		return "", err
	}
	key := auth.NewWriteKey()
	var by any
	if uid != 0 {
		by = uid
	}
	if _, err := a.db().ExecContext(ctx, `INSERT INTO api_keys (project_id, organisation_id, kind, name, prefix, key_hash, created_by) VALUES (?, ?, 'write', 'Website', ?, ?, ?)`,
		pid, org, key[:12], auth.Sha(key), by); err != nil {
		return "", err
	}
	_, err := a.db().ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.snippet_key', ?), updated_at = ? WHERE id = ?`, key, now(), pid)
	return key, err
}

func (a *API) hasData(ctx context.Context, pid int64) bool {
	// a Cloudflare site keeps its page views in its own account: connected is enough
	var cf int
	if a.db().QueryRowContext(ctx, `SELECT 1 FROM projects p JOIN project_collectors c ON c.project_id = p.id WHERE p.id = ? AND p.data_mode = 'cloudflare'`, pid).Scan(&cf) == nil {
		return true
	}
	d, ok := a.Events.(interface{ DB() *sql.DB })
	if !ok {
		return true
	}
	var one int
	return d.DB().QueryRowContext(ctx, `SELECT 1 FROM events WHERE project_id = ? AND event <> '$verify' LIMIT 1`, uint64(pid)).Scan(&one) == nil
}

// addSite: POST /api/orgs/{oid}/projects {url} makes a project for another website, named after
// its address, in the organisation's time zone, with a snippet key ready.
func (a *API) addSite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	oid := intPath(r, "oid")
	who := a.who(r)
	if role := auth.OrgRole(ctx, a.db(), who, oid); role != "owner" && role != "admin" {
		send(w, 403, bad("forbidden", "Only an owner or admin can add a website."))
		return
	}
	var b struct {
		URL      string `json:"url"`
		Name     string `json:"name"`
		DataMode string `json:"data_mode"` // hosted (default) | cloudflare
	}
	read(r, &b)
	u, err := siteURL(b.URL)
	if err != nil {
		send(w, 400, bad("invalid_url", "Type the site's address, like example.com.", "url"))
		return
	}
	if b.DataMode != "" && b.DataMode != "hosted" && b.DataMode != "cloudflare" {
		send(w, 400, bad("invalid_value", "Pick where the analytics live: hosted or cloudflare.", "data_mode"))
		return
	}
	name := strings.TrimSpace(b.Name)
	if name == "" {
		name = strings.TrimPrefix(u.Hostname(), "www.")
	}
	if len([]rune(name)) > 120 {
		name = string([]rune(name)[:120])
	}
	// the safety switch (PRD 7.5): a hosted site waits while the server is short of room; a site
	// on the team's own Cloudflare never does
	if closed, _ := a.SiteGate.Closed(); closed && b.DataMode != "cloudflare" {
		if ok, msg := quota.Room(ctx, a.db(), oid, "projects"); !ok {
			send(w, 403, bad("quota_reached", msg))
			return
		}
		wt, err := a.SiteGate.Join(ctx, shared.Waiting{OrgID: oid, UserID: who.UserID, Name: name, Domain: u.Scheme + "://" + u.Host})
		if err != nil {
			send(w, 500, bad("internal", "The website could not be added to the waitlist."))
			return
		}
		send(w, 202, map[string]any{"waitlist": true, "id": wt.ID, "place": wt.Place, "name": name,
			"message": "New hosted sites are on a short waitlist while the free server makes room. We'll email you when yours is ready. Your own Cloudflare has no wait."})
		return
	}
	pid, err := a.newSiteProject(ctx, oid, name, u)
	if err == nil && b.DataMode == "cloudflare" {
		a.db().ExecContext(ctx, `UPDATE projects SET data_mode = 'cloudflare' WHERE id = ?`, pid)
	}
	var full errFull
	if errors.As(err, &full) {
		send(w, 403, bad("quota_reached", full.msg))
		return
	}
	if err != nil {
		send(w, 500, bad("internal", "The website could not be added."))
		return
	}
	a.setUpSite(pid, u.Scheme+"://"+u.Host, who.UserID)
	key, err := a.snippetKey(ctx, pid, who.UserID)
	if err != nil {
		send(w, 500, bad("internal", "The website was added, but its key could not be made."))
		return
	}
	send(w, 201, map[string]any{"project_id": pid, "name": name, "key": key})
}

// setUpSite runs NewSite in the background, so adding a site answers at once.
func (a *API) setUpSite(pid int64, site string, uid int64) {
	if a.NewSite == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		a.NewSite(ctx, pid, site, uid)
	}()
}

func (a *API) siteWaitlist(w http.ResponseWriter, r *http.Request) {
	oid := intPath(r, "oid")
	if auth.OrgRole(r.Context(), a.db(), a.who(r), oid) == "" {
		send(w, 404, bad("not_found", "That team does not exist."))
		return
	}
	closed, _ := a.SiteGate.Closed()
	list := []shared.Waiting{}
	if a.SiteGate != nil {
		list = a.SiteGate.List(r.Context(), oid)
	}
	send(w, 200, map[string]any{"closed": closed, "sites": list})
}

// AdmitSite makes a waiting site once the gate opens, sets it up and tells whoever asked.
func (a *API) AdmitSite(ctx context.Context, wt shared.Waiting) (int64, error) {
	u, err := siteURL(wt.Domain)
	if err != nil {
		return 0, err
	}
	pid, err := a.newSiteProject(ctx, wt.OrgID, wt.Name, u)
	if err != nil {
		return 0, err
	}
	audit("project_create", "project_id", pid, "via", "site_waitlist", "user_id", wt.UserID)
	a.setUpSite(pid, u.Scheme+"://"+u.Host, wt.UserID)
	var email string
	a.db().QueryRowContext(ctx, `SELECT email FROM users WHERE id = ?`, wt.UserID).Scan(&email)
	if email != "" {
		a.mail(ctx, email, wt.Name+" is ready on Clearlook", mailtpl.Email{Preheader: "Add the script and you're live.", Label: "Waitlist",
			Title: wt.Name + " is ready", Art: "invite",
			Body:   []string{"The free server has room again, so your site is set up. Add the script to start counting visits."},
			Button: &mailtpl.Button{Label: "Open " + wt.Name, URL: fmt.Sprintf("%s/p/%d", a.appURL(), pid)}})
	}
	return pid, nil
}

// errFull: the shared instance's site limit (PRD 34.4.3)
type errFull struct{ msg string }

func (e errFull) Error() string { return e.msg }

// newSiteProject makes a project for a website in the team's time zone, named after its address
// unless a name is given.
func (a *API) newSiteProject(ctx context.Context, oid int64, name string, u *url.URL) (int64, error) {
	if ok, msg := quota.Room(ctx, a.db(), oid, "projects"); !ok {
		return 0, errFull{msg}
	}
	if name == "" {
		name = strings.TrimPrefix(u.Hostname(), "www.")
	}
	tz := "UTC"
	// the team's first site takes the time zone the browser gave at sign-up
	a.db().QueryRowContext(ctx, `SELECT coalesce((SELECT timezone FROM projects WHERE organisation_id = ? ORDER BY id LIMIT 1),
		(SELECT json_extract(settings, '$.timezone') FROM organisations WHERE id = ?), 'UTC')`, oid, oid).Scan(&tz)
	tx, err := a.db().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `INSERT INTO projects (id, organisation_id, name, timezone, settings) VALUES (`+store.NextSite+`, ?, ?, ?, json_object('site_url', ?))`, oid, name, tz, u.Scheme+"://"+u.Host)
	if err != nil {
		return 0, err
	}
	pid, _ := res.LastInsertId()
	for _, env := range []string{"production", "staging", "development"} {
		tx.ExecContext(ctx, `INSERT INTO environments (project_id, name) VALUES (?, ?)`, pid, env)
	}
	return pid, tx.Commit()
}

func (a *API) connectCheck(w http.ResponseWriter, r *http.Request) {
	var b struct {
		URL string `json:"url"`
	}
	read(r, &b)
	u, err := siteURL(b.URL)
	if err != nil {
		send(w, 400, bad("invalid_url", "Type your site's address, like example.com.", "url"))
		return
	}
	pid := intPath(r, "id")
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	res := siteCheck{URL: u.String(), Host: u.Hostname(), Platform: "html"}
	html, hdr, final, err := fetchSite(ctx, u, localBase(a.BaseURL))
	if err != nil {
		res.Error = err.Error()
	} else {
		res.Reachable = true
		res.URL, res.Host = final.String(), final.Hostname()
		res.Platform, res.GTM, res.Cloudflare = detect(html, hdr)
		for _, k := range ourKeys(html) {
			var n int
			a.db().QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE project_id = ? AND kind = 'write' AND revoked_at IS NULL AND key_hash = ?`, pid, auth.Sha(k)).Scan(&n)
			if n > 0 {
				res.Installed = true
			} else {
				res.OtherKey = true
			}
		}
		if res.Installed {
			res.OtherKey = false
		}
		res.Blocked = cspBlocks(hdr, html, res.URL, a.BaseURL)
		res.Consent = consentManager(html)
	}
	res.Hosts = a.recentHosts(ctx, pid)
	// remember the address so the next visit starts from it
	a.db().ExecContext(r.Context(), `UPDATE projects SET settings = json_set(settings, '$.site_url', ?), updated_at = ? WHERE id = ?`, res.URL, now(), pid)
	send(w, 200, res)
}

// siteURL accepts "example.com", "www.example.com/page" or a full http(s) address.
func siteURL(s string) (*url.URL, error) {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 2048 {
		return nil, errors.New("empty")
	}
	if !strings.Contains(s, "://") {
		s = "https://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return nil, errors.New("bad url")
	}
	if !strings.Contains(u.Hostname(), ".") && u.Hostname() != "localhost" {
		return nil, errors.New("no dot")
	}
	u.Fragment = ""
	return u, nil
}

func localBase(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "localhost" || h == "127.0.0.1" || h == "::1" || strings.HasSuffix(h, ".localhost")
}

// publicOnly refuses any address that is not on the public internet.
func publicOnly(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	for _, p := range []string{"100.64.0.0/10", "0.0.0.0/8", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "64:ff9b::/96", "fc00::/7"} {
		if netip.MustParsePrefix(p).Contains(ip) {
			return false
		}
	}
	return true
}

var errInternal = errors.New("That address points inside a private network.")

func fetchSite(ctx context.Context, u *url.URL, allowLocal bool) (string, http.Header, *url.URL, error) {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || (!allowLocal && !publicOnly(ip)) {
			return errInternal
		}
		return nil
	}}
	tr := &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 6 * time.Second, Proxy: nil}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return errors.New("bad redirect")
		}
		return nil
	}}
	req, _ := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; platform-connect/0.1)")
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	resp, err := c.Do(req)
	if err != nil {
		return "", nil, nil, plainFetchErr(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if resp.StatusCode >= 400 && len(body) == 0 {
		return "", nil, nil, errors.New("The site answered " + resp.Status + ".")
	}
	return string(body), resp.Header, resp.Request.URL, nil
}

func plainFetchErr(err error) error {
	var dns *net.DNSError
	switch {
	case errors.Is(err, errInternal):
		return errInternal
	case errors.As(err, &dns):
		return errors.New("That address does not exist yet.")
	case errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "timeout"):
		return errors.New("The site took too long to answer.")
	case strings.Contains(err.Error(), "certificate"):
		return errors.New("The site's HTTPS certificate is not valid.")
	}
	return errors.New("The site could not be reached.")
}

var (
	reScript    = regexp.MustCompile(`(?is)<script\b[^>]*>`)
	reKey       = regexp.MustCompile(`(?i)data-key\s*=\s*["']?([A-Za-z0-9_\-]{8,128})`)
	reGenerator = regexp.MustCompile(`(?i)<meta[^>]+name=["']generator["'][^>]+content=["']([^"']+)`)
)

// ourKeys: the write keys on every script tag that loads our w.js.
func ourKeys(html string) []string {
	var keys []string
	for _, tag := range reScript.FindAllString(html, 200) {
		if !strings.Contains(tag, "/w.js") {
			continue
		}
		if m := reKey.FindStringSubmatch(tag); m != nil {
			keys = append(keys, m[1])
		}
	}
	return keys
}

// detect names what the page is built with, from its markup and headers. Hosted builders first:
// they are the ones where the steps differ most.
func detect(html string, h http.Header) (platform string, gtm, cloudflare bool) {
	l := strings.ToLower(html)
	gen := ""
	if m := reGenerator.FindStringSubmatch(html); m != nil {
		gen = strings.ToLower(m[1])
	}
	has := func(s ...string) bool {
		for _, x := range s {
			if strings.Contains(l, x) {
				return true
			}
		}
		return false
	}
	hdr := func(k string) string { return strings.ToLower(h.Get(k)) }
	gtm = has("googletagmanager.com/gtm.js", "googletagmanager.com/ns.html")
	cloudflare = h.Get("Cf-Ray") != "" || hdr("Server") == "cloudflare"
	switch {
	case strings.HasPrefix(gen, "webflow") || has("data-wf-site", "data-wf-page", "assets.website-files.com", "cdn.prod.website-files.com"):
		return "webflow", gtm, cloudflare
	case strings.HasPrefix(gen, "framer") || has("framerusercontent.com", "data-framer-"):
		return "framer", gtm, cloudflare
	case strings.HasPrefix(gen, "wix") || has("static.wixstatic.com", "static.parastorage.com") || h.Get("X-Wix-Request-Id") != "":
		return "wix", gtm, cloudflare
	case has("static1.squarespace.com", "squarespace-cdn.com", "<!-- this is squarespace"):
		return "squarespace", gtm, cloudflare
	case h.Get("X-Shopid") != "" || h.Get("X-Shopify-Stage") != "" || strings.Contains(html, "Shopify.theme") || has("cdn.shopify.com/s/files/"):
		return "shopify", gtm, cloudflare
	case strings.HasPrefix(gen, "ghost") || has("/ghost/api/content", "ghost-portal"):
		return "ghost", gtm, cloudflare
	case strings.HasPrefix(gen, "wordpress") || has("/wp-content/", "/wp-includes/", "/wp-json/"):
		return "wordpress", gtm, cloudflare
	case has("/_next/static", "__next_data__", "self.__next_f") || strings.Contains(hdr("X-Powered-By"), "next.js"):
		return "nextjs", gtm, cloudflare
	case has("/_nuxt/", "window.__nuxt__", "id=\"__nuxt\""):
		return "nuxt", gtm, cloudflare
	case strings.HasPrefix(gen, "astro") || has("<astro-island", "/_astro/"):
		return "astro", gtm, cloudflare
	case has(`id="root"></div>`, `id="app"></div>`, `id="root"/>`) && has(`type="module"`):
		return "spa", gtm, cloudflare
	}
	return "html", gtm, cloudflare
}

// renameOrg: PATCH /api/orgs/{oid} {name}: owners and admins rename their team.
func (a *API) renameOrg(w http.ResponseWriter, r *http.Request) {
	oid := intPath(r, "oid")
	if role := auth.OrgRole(r.Context(), a.db(), a.who(r), oid); role != "owner" && role != "admin" {
		send(w, 403, bad("forbidden", "Only an owner or admin can rename the team."))
		return
	}
	var b struct {
		Name string `json:"name"`
	}
	read(r, &b)
	name := strings.TrimSpace(b.Name)
	if name == "" || len([]rune(name)) > 80 {
		send(w, 400, bad("invalid_name", "Give the team a name, up to 80 characters.", "name"))
		return
	}
	a.db().ExecContext(r.Context(), `UPDATE organisations SET name = ? WHERE id = ?`, name, oid)
	send(w, 200, map[string]any{"id": oid, "name": name})
}

// hasFlags: the project has a switched-on, unarchived feature flag, so its snippet carries
// data-flags and the script loads the flags module at startup (feature flags PRD, FX-8)
func (a *API) hasFlags(ctx context.Context, pid int64) bool {
	var n int
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM flags WHERE project_id = ? AND enabled = 1 AND archived_at IS NULL`, pid).Scan(&n)
	return n > 0
}

// flagAttrs: the snippet's extra attributes for a project with live flags
func (a *API) flagAttrs(ctx context.Context, pid int64) []string {
	if a.hasFlags(ctx, pid) {
		return []string{"data-flags", "true"}
	}
	return nil
}
