// Package links is short links and click attribution (PRD 30).
//
//	redirect   the hot path answers from memory: host → domain table, slug → link cache (misses read
//	           the meta store once, and "not found" is cached for 30 s). It never waits on a store or
//	           the event queue: clicks go to a buffer flushed every 2 s as $link_click events
//	safety     the destination is only ever the stored one; only utm_* and the link's passthrough
//	           keys are copied from the short URL, encoded, so nothing can steer a link elsewhere
//	bots       HEAD requests, bots and link-preview fetchers get the redirect but are not counted
//	writes     every change drops the link from the cache before the API answers
package links

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/clientip"
	"github.com/clearlookhq/clearlook/internal/errpage"
	"github.com/clearlookhq/clearlook/internal/trusted"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/capture"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/ua"
	"github.com/google/uuid"
)

type Link struct {
	ID           string            `json:"id"`
	ProjectID    int64             `json:"project_id"`
	Domain       string            `json:"domain"`
	Slug         string            `json:"slug"`
	Destination  string            `json:"destination"`
	Title        string            `json:"title"`
	Tags         []string          `json:"tags"`
	Campaign     string            `json:"campaign"`
	UTM          map[string]string `json:"utm"`
	RedirectType int               `json:"redirect_type"`
	Passthrough  []string          `json:"passthrough"`
	Status       string            `json:"status"`
	FlagReason   string            `json:"flag_reason,omitempty"`
	QRStyle      map[string]any    `json:"qr_style"`
	App          *LinkApp          `json:"app,omitempty"` // opens an app (deep link); nil for a plain link
	CreatedAt    string            `json:"created_at"`
	UpdatedAt    string            `json:"updated_at"`
}

type Service struct {
	Meta    store.MetaStore
	Capture *capture.Handler
	Salts   *capture.Salts
	BaseURL string // the instance's own address; its links live under /l/
	RiskKey string // PLATFORM_WEBRISK_KEY (Google Web Risk); scanning is off without it
	RiskURL string // tests point Web Risk elsewhere
	// Screen checks each new destination site before its links open (DL-41); nil = off
	Screen *Screening
	// taps: running tests and applied winners, by app, phone and source (DL-44)
	taps tapRoutes
	// actions: each app domain's action list for AI assistants, from memory (DL-45)
	actions actionsCache
	// PageFor names the status page at an address, so reports about pages land too (PRD 34.4.7)
	PageFor func(u *url.URL) string

	// AppDomain is the shared parent of free app-link domains (PLATFORM_APP_LINK_DOMAIN, like
	// "clearlook.link" gives yourapp.clearlook.link); empty means apps use their own domains only
	AppDomain string
	// CheckClient fetches for "Test my setup"; nil uses the guarded outbound client
	CheckClient *http.Client
	// KeyProject names the project of an SDK key; nil uses Capture.ProjectForKey
	KeyProject func(r *http.Request, key string) (int64, error)
	// FairUse: the hosted server's tap budget per project (fairuse.go); zero when self-hosted
	FairUse FairUse
	fair    fairState
	// Seal and Open keep link webhook signing secrets sealed at rest (DL-21); nil keeps them as is
	Seal func(string) []byte
	Open func([]byte) (string, error)
	// HookClient sends link webhooks; nil uses the guarded outbound client
	HookClient *http.Client
	hookPoke   chan struct{}
	subs       hookSubs // which projects want which link events, kept 30 s (DL-22)

	sites sync.Map // link domain → siteEntry, for the not-found page

	mu      sync.RWMutex
	cache   map[string]*cached // domain + "/" + slug
	domains map[string]int64   // live hostnames → project
	apps    *appIndex          // link apps by id and by domain (applinks.go)
	clicks  chan click
}

type cached struct {
	link *Link
	at   time.Time
}

type click struct {
	pid int64
	ev  store.Event
}

const negativeTTL = 30 * time.Second

// HostedAppDomain: the free app-link domain on Clearlook's hosted server (yourapp.clearlook.link), kept
// apart from clearlook.dev so spam on free links can't hurt the main site's name
const HostedAppDomain = "clearlook.link"

func now() time.Time         { return time.Now().UTC() }
func iso(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func newID(prefix string) string {
	b := make([]byte, 10)
	rand.Read(b)
	return prefix + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:16]
}

func (s *Service) db() *sql.DB { return s.Meta.DB() }

func (s *Service) instanceHost() string {
	u, err := url.Parse(s.BaseURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

// Start loads the domain table and begins flushing clicks.
func (s *Service) Start(ctx context.Context) {
	s.cache = map[string]*cached{}
	s.clicks = make(chan click, 2048) // flushed every 2 s; beyond this, clicks are written directly
	s.reloadDomains(ctx)
	s.reloadApps(ctx)
	s.loadBlocked(ctx)
	s.loadRoutes(ctx) // DL-44: running tests and applied winners
	s.warm(ctx)
	go s.flush(ctx)
	go s.rescans(ctx)
}

func (s *Service) reloadDomains(ctx context.Context) {
	rows, err := s.db().QueryContext(ctx, `SELECT hostname, project_id FROM link_domains WHERE state = 'live'`)
	if err != nil {
		return
	}
	m := map[string]int64{}
	for rows.Next() {
		var h string
		var p int64
		rows.Scan(&h, &p)
		m[h] = p
	}
	rows.Close()
	s.mu.Lock()
	s.domains = m
	s.mu.Unlock()
}

// forget drops a link from the cache; called before any write returns (30.6).
// ForgetAll drops every cached link, after a team is suspended or restored.
func (s *Service) ForgetAll() {
	s.mu.Lock()
	s.cache = map[string]*cached{}
	s.mu.Unlock()
}

func (s *Service) forget(domain, slug string) {
	s.mu.Lock()
	delete(s.cache, domain+"/"+slug)
	s.mu.Unlock()
}

func scanLink(sc interface{ Scan(...any) error }) (*Link, error) {
	var l Link
	var tags, utm, pass, qr, app string
	var flag sql.NullString
	err := sc.Scan(&l.ID, &l.ProjectID, &l.Domain, &l.Slug, &l.Destination, &l.Title, &tags, &l.Campaign, &utm, &l.RedirectType, &pass, &l.Status, &flag, &qr, &l.CreatedAt, &l.UpdatedAt, &app)
	if err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(tags), &l.Tags)
	json.Unmarshal([]byte(utm), &l.UTM)
	json.Unmarshal([]byte(pass), &l.Passthrough)
	json.Unmarshal([]byte(qr), &l.QRStyle)
	var la LinkApp
	if json.Unmarshal([]byte(app), &la) == nil && la.AppID != "" {
		l.App = &la
	}
	l.FlagReason = flag.String
	if l.Tags == nil {
		l.Tags = []string{}
	}
	if l.UTM == nil {
		l.UTM = map[string]string{}
	}
	if l.QRStyle == nil {
		l.QRStyle = map[string]any{}
	}
	return &l, nil
}

const linkCols = `id, project_id, domain, slug, destination, title, tags, campaign, utm, redirect_type, passthrough, status, flag_reason, qr_style, created_at, updated_at, app`

func (s *Service) lookup(ctx context.Context, domain, slug string) *Link {
	l, _ := s.lookupOrBusy(ctx, domain, slug)
	return l
}

// lookupOrBusy also says when the database couldn't answer (P5): that is never remembered as
// "no such link", and a link already in memory keeps working however long the database is away.
func (s *Service) lookupOrBusy(ctx context.Context, domain, slug string) (*Link, bool) {
	k := domain + "/" + slug
	s.mu.RLock()
	c, ok := s.cache[k]
	s.mu.RUnlock()
	if ok && (c.link != nil || time.Since(c.at) < negativeTTL) {
		return c.link, false
	}
	l, err := scanLink(s.db().QueryRowContext(ctx, `SELECT `+linkCols+` FROM links WHERE domain = ? AND slug = ? AND deleted_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM projects pr JOIN organisations o ON o.id = pr.organisation_id WHERE pr.id = links.project_id AND o.suspended_at IS NOT NULL)`, domain, slug))
	if err != nil && err != sql.ErrNoRows { // QueryRow hands ErrNoRows back unwrapped
		slog.Warn("links: lookup failed; not remembered", "domain", domain, "err", err)
		return nil, true
	}
	if err == sql.ErrNoRows {
		// a renamed link answers on its old names for good
		l, err = scanLink(s.db().QueryRowContext(ctx, `SELECT `+linkCols+` FROM links WHERE id = (SELECT link_id FROM link_old_names WHERE domain = ? AND slug = ?) AND deleted_at IS NULL
			AND NOT EXISTS (SELECT 1 FROM projects pr JOIN organisations o ON o.id = pr.organisation_id WHERE pr.id = links.project_id AND o.suspended_at IS NOT NULL)`, domain, slug))
		if err != nil && err != sql.ErrNoRows {
			slog.Warn("links: lookup failed; not remembered", "domain", domain, "err", err)
			return nil, true
		}
	}
	if err != nil {
		l = nil
	}
	s.mu.Lock()
	if len(s.cache) > 200000 {
		s.cache = map[string]*cached{} // simple bound; the hot links come straight back
	}
	s.cache[k] = &cached{link: l, at: time.Now()}
	s.mu.Unlock()
	return l, false
}

/* ── the redirect ─────────────────────────────────────── */

// Redirect answers link domains and /l/ on the instance host, before anything else.
func (s *Service) Redirect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		s.mu.RLock()
		_, isLinkDomain := s.domains[host]
		s.mu.RUnlock()
		var domain, slug string
		switch {
		case s.AppDomain != "" && host == s.AppDomain:
			// the bare free app domain: who runs it, how to report abuse, security.txt (DL-46)
			s.suffixHome(w, r)
			return
		case strings.HasPrefix(r.URL.Path, "/@") && (isLinkDomain || host == s.instanceHost()):
			// a bio page and its buttons (link-in-bio): on this server and on the project's own domains
			s.bio(w, r, host, isLinkDomain)
			return
		case isLinkDomain && isAuthPath(r.URL.Path):
			// Firebase Auth's email links are never proxied (Deep Links PRD: what we must not break)
			authNotHere(w)
			return
		case isLinkDomain && isLongLink(r):
			// a Firebase long link, ?link=…&apn=… (DL-4)
			s.mu.RLock()
			p := s.domains[host]
			s.mu.RUnlock()
			s.longLink(w, r, host, p)
			return
		case isLinkDomain && isActionsPath(r.URL.Path):
			// DL-45: the action list for AI assistants, from memory, like the association files
			s.serveActions(w, r, host)
			return
		case isLinkDomain && isWellKnown(r.URL.Path):
			// the files phones fetch to trust the domain for an app (MP-2): never redirected
			s.wellKnown(w, r, host)
			return
		case isLinkDomain:
			if strings.HasPrefix(r.URL.Path, "/_pl/") {
				s.platformPath(w, r, host)
				return
			}
			domain, slug = host, normalise(r.URL.Path)
		case strings.HasPrefix(r.URL.Path, "/l/"):
			domain, slug = "", normalise(strings.TrimPrefix(r.URL.Path, "/l"))
		case strings.HasPrefix(r.URL.Path, "/_pl/"):
			s.platformPath(w, r, "")
			return
		default:
			next.ServeHTTP(w, r)
			return
		}
		if slug == "" {
			notFoundTo(w, s.siteOf(r.Context(), domain))
			return
		}
		l, busy := s.lookupOrBusy(r.Context(), domain, slug)
		if busy {
			s.busy(w, domain)
			return
		}
		if l == nil || l.Status == "paused" {
			notFoundTo(w, s.siteOf(r.Context(), domain))
			return
		}
		if l.App != nil && l.Status != "flagged" {
			if a := s.apps.get(l.App.AppID); a != nil && a.ProjectID == l.ProjectID {
				s.openApp(w, r, l, a)
				return
			}
		}
		if r.URL.Query().Get("d") == "1" && l.Status != "flagged" {
			s.debugPage(w, r, l, nil, first(domain, s.instanceHost()))
			return
		}
		s.follow(w, r, l)
	})
}

// follow sends a visitor on to a link's destination and records the click without waiting. A bio
// page's contact button also records a $contact with its channel and the page's path, never the
// number, address or message it opens.
func (s *Service) follow(w http.ResponseWriter, r *http.Request, l *Link) {
	if l.Status == "flagged" {
		// a Web Risk answer counts as unsafe only while it is fresh; an older one is asked again first
		if isThreat(l.FlagReason) && !s.threatFresh(r.Context(), l.ID) {
			switch s.recheckThreat(r.Context(), l.ID, l.Destination) {
			case "clean":
				l.Status, l.FlagReason = "active", ""
			case "unknown":
				beingChecked(w)
				return
			}
		}
		if l.Status == "flagged" {
			http.Redirect(w, r, "/_pl/warning/"+l.ID, http.StatusFound)
			return
		}
	}
	dest := finalURL(l, r.URL.Query())
	agent := ua.Parse(r.UserAgent())
	preview := isPreview(r.UserAgent())
	via := viaOf(r)
	bot := preview || r.Method == http.MethodHead
	ev := s.event(r, l, via, agent, bot, dest)
	s.record(l.ProjectID, ev)
	if ch := contactChannel(l); ch != "" && !ev.IsBot {
		s.record(l.ProjectID, s.contactEvent(r, l, ch, agent, ev))
	}
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	w.Header().Set("X-Robots-Tag", "noindex")
	if l.RedirectType == 301 {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	} else {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	w.Header().Set("Location", dest)
	w.WriteHeader(l.RedirectType)
}

// record queues one event for the 2 s flush; a full buffer never blocks a redirect
func (s *Service) record(pid int64, ev store.Event) {
	if ev.Properties["$doctor_replay"] == true {
		return // the link doctor's replay of a tap (doctor.go) is never a tap
	}
	if !s.keep(pid, &ev) {
		return
	}
	select {
	case s.clicks <- click{pid, ev}:
	default:
		slog.Warn("links: click buffer full; writing directly")
		go s.Capture.Store(context.Background(), pid, []store.Event{ev})
	}
}

// normalise: strip slashes at the ends, lower-case (printed links typed by hand still work)
func normalise(p string) string {
	return strings.ToLower(strings.Trim(p, "/"))
}

// finalURL: the stored destination, then the link's UTMs (the destination's own win), then
// allow-listed passthrough keys. Values are encoded; nothing can change scheme, host or path.
func finalURL(l *Link, q url.Values) string {
	if contactChannel(l) != "" {
		return l.Destination // wa.me, tel:, mailto: and the like take no tags
	}
	u, err := url.Parse(l.Destination)
	if err != nil {
		return l.Destination
	}
	dq := u.Query()
	for k, v := range l.UTM {
		key := "utm_" + k
		if v != "" && dq.Get(key) == "" {
			dq.Set(key, v)
		}
	}
	// the exact post (revenue PRD 5.4): a link with no campaign names itself as the campaign, and
	// always as utm_content, so a sale can be traced to this one link
	if dq.Get("utm_campaign") == "" && l.UTM["campaign"] == "" && l.Campaign == "" && l.Slug != "" {
		dq.Set("utm_campaign", l.Slug)
	} else if dq.Get("utm_campaign") == "" && l.Campaign != "" {
		dq.Set("utm_campaign", l.Campaign)
	}
	if dq.Get("utm_content") == "" && l.Slug != "" {
		dq.Set("utm_content", l.Slug)
	}
	for k, vs := range q {
		lk := strings.ToLower(k)
		if strings.HasPrefix(lk, "utm_") || contains(l.Passthrough, k) {
			if dq.Get(k) == "" && len(vs) > 0 {
				dq.Set(k, vs[0])
			}
		}
	}
	u.RawQuery = dq.Encode()
	return u.String()
}

var previewAgents = []string{"facebookexternalhit", "twitterbot", "linkedinbot", "slackbot", "discordbot", "whatsapp", "telegrambot", "pinterest", "applebot", "skypeuripreview", "iframely"}

func isPreview(agent string) bool {
	a := strings.ToLower(agent)
	for _, p := range previewAgents {
		if strings.Contains(a, p) {
			return true
		}
	}
	return false
}

func (s *Service) event(r *http.Request, l *Link, via string, agent ua.Agent, bot bool, dest string) store.Event {
	ip := clientIP(r)
	at := trusted.Now(r.Context()).UTC() // the sample project dates its clicks; otherwise now
	// the visitor hash uses the destination's root domain, so a click and the landing pageview share
	// a visitor id on the same day (30.8)
	device, _ := s.Salts.VisitorHash(r.Context(), l.ProjectID, l.Destination, ip, r.UserAgent(), at)
	b := make([]byte, 16)
	rand.Read(b)
	destHost := ""
	if u, err := url.Parse(dest); err == nil {
		destHost = u.Hostname()
	}
	ref := ""
	if u, err := url.Parse(r.Referer()); err == nil {
		ref = strings.TrimPrefix(u.Hostname(), "www.")
	}
	country := countryOf(r)
	class := visitorClass(r.UserAgent(), agent, r.Method == http.MethodHead)
	if bot && class == "human" {
		class = "bot"
	}
	ev := store.Event{
		ID: uuid.Must(uuid.NewV7()).String(), Event: "$link_click", Timestamp: at.UnixMilli(), ClientTimestamp: at.UnixMilli(), ReceivedAt: at.UnixMilli(), TsStatus: "ok",
		DeviceID: device, TrackingMode: "consent_free", AccountIDs: map[string]string{},
		Properties: map[string]any{"$link_id": l.ID, "$link_domain": first(l.Domain, s.instanceHost()), "$link_slug": l.Slug, "$link_via": via,
			"$click_id": strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)), "$destination_host": destHost, "$visitor_class": class},
		CountryCode: country, Browser: agent.Browser, BrowserVersion: agent.BrowserVersion, OS: agent.OS, OSVersion: agent.OSVersion, DeviceType: agent.DeviceType,
		IsBot: bot || agent.IsBot || class != "human", ReferrerDomain: ref, UTMSource: l.UTM["source"], UTMMedium: l.UTM["medium"], UTMCampaign: l.UTM["campaign"], Lib: "links",
	}
	if replaying(r.Context()) {
		ev.Properties["$doctor_replay"] = true
	}
	// DL-45: a person an AI assistant sent (its referrer, or the utm_source assistants add); still a click
	if class == "human" {
		if name := aiReferrer(ref, r.URL.Query().Get("utm_source")); name != "" {
			ev.Properties["$ai_referrer"] = name
		}
	}
	return ev
}

// flush writes buffered clicks every 2 s, one batch per project.
func (s *Service) flush(ctx context.Context) {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	pending := map[int64][]store.Event{}
	write := func() {
		for pid, evs := range pending {
			if err := s.Capture.Store(context.Background(), pid, evs); err != nil {
				slog.Error("links: clicks not stored", "project", pid, "n", len(evs), "err", err)
			}
		}
		pending = map[int64][]store.Event{}
	}
	for {
		select {
		case <-ctx.Done():
			write()
			return
		case c := <-s.clicks:
			pending[c.pid] = append(pending[c.pid], c.ev)
			if len(pending[c.pid]) >= 500 {
				write()
			}
		case <-t.C:
			write()
			s.saveUsage(ctx)
		}
	}
}

/* ── /_pl/: warning, report ── */

var page = template.Must(template.New("p").Funcs(template.FuncMap{"css": func() template.CSS { return template.CSS(lookCSS) }}).Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light dark"><title>{{.Title}}</title>
<style>{{css}}
main .body h1+p{margin-top:6px}main .body p{color:var(--fg3);margin:12px 0 0;text-wrap:pretty}
main .body a.btn,main .body button{display:flex;align-items:center;justify-content:center;width:100%;min-height:46px;margin-top:16px;border:0;border-radius:13px;background:var(--ink);color:var(--ink-fg);font:inherit;font-weight:550;text-decoration:none;cursor:pointer;transition:scale .15s cubic-bezier(.2,0,0,1)}
main .body a.btn:active,main .body button:active{scale:.96}main .body a.quiet{display:block;text-align:center;margin-top:12px;color:var(--fg3)}
main .body .foot{border:0;padding:16px 0 0;margin-top:16px}.host{font-weight:550;color:var(--fg)}</style></head>
<body><main class="rim"><article class="card"><div class="body">{{.Body}}</div></article></main></body></html>`))

func render(w http.ResponseWriter, status int, title string, body template.HTML) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	page.Execute(w, map[string]any{"Title": title, "Body": body})
}

func notFound(w http.ResponseWriter) { notFoundTo(w, "") }

// notFoundTo: a link that doesn't exist has nothing to report, so reporting is a quiet text line.
// On a customer's domain the button goes to their website; elsewhere it makes your own link.
func notFoundTo(w http.ResponseWriter, site string) {
	const own = "https://clearlook.dev/links"
	report := `<p style="margin-top:16px;font-size:13px"><a href="/_pl/report" style="color:inherit">Report a problem</a></p>`
	pg := errpage.Page{Art: errpage.NotFound, Title: "This link does not exist", Body: "It may have been mistyped, or removed by its owner.",
		Button: &errpage.Button{Label: "Make your own link", Href: own},
		Extra:  template.HTML(report)}
	if u, err := url.Parse(site); err == nil && u.Host != "" {
		pg.Button = &errpage.Button{Label: "Go to " + strings.TrimPrefix(u.Hostname(), "www."), Href: site}
		pg.Extra = template.HTML(report + `<p style="margin-top:20px;font-size:13px">Make your own link with <a href="` + own + `" style="color:inherit;font-weight:550">Clearlook</a></p>`)
	}
	errpage.Write(w, 404, pg)
}

// siteOf is the website a customer's link domain sends people to: the site most of its live
// links point at, kept for 10 minutes. "" for the instance's own /l/ links or a domain with none.
func (s *Service) siteOf(ctx context.Context, domain string) string {
	if domain == "" {
		return ""
	}
	if v, ok := s.sites.Load(domain); ok {
		if e := v.(siteEntry); time.Since(e.at) < 10*time.Minute {
			return e.site
		}
	}
	n := map[string]int{}
	best := ""
	if rows, err := s.db().QueryContext(ctx, `SELECT destination FROM links WHERE domain = ? AND status = 'active' AND deleted_at IS NULL ORDER BY created_at DESC LIMIT 100`, domain); err == nil {
		for rows.Next() {
			var d string
			if rows.Scan(&d) != nil {
				continue
			}
			if u, err := url.Parse(d); err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http") {
				o := u.Scheme + "://" + u.Host
				if n[o]++; n[o] > n[best] {
					best = o
				}
			}
		}
		rows.Close()
	}
	s.sites.Store(domain, siteEntry{best, time.Now()})
	return best
}

type siteEntry struct {
	site string
	at   time.Time
}

func (s *Service) platformPath(w http.ResponseWriter, r *http.Request, host string) {
	p := strings.TrimPrefix(r.URL.Path, "/_pl/")
	switch {
	case strings.HasPrefix(p, "warning/"):
		id := strings.TrimPrefix(p, "warning/")
		var dest, reason string
		var status string
		if s.db().QueryRowContext(r.Context(), `SELECT destination, coalesce(flag_reason,''), status FROM links WHERE id = ? AND deleted_at IS NULL`, id).Scan(&dest, &reason, &status) != nil || status != "flagged" {
			notFound(w)
			return
		}
		if reason == "taken_down" {
			render(w, 410, "Taken down", template.HTML(`<h1>This link was taken down</h1><p>It broke the rules of this server.</p><p><a class="btn" href="/">Go back</a></p>`))
			return
		}
		if reason == "in_review" {
			// DL-41: a new site is checked before its links open
			w.Header().Set("Retry-After", "600")
			render(w, 503, "Being checked", template.HTML(`<h1>This link is being checked</h1><p>It goes to a site this server hasn't seen before, so it is checked before it opens. Try again a little later.</p><p><a class="btn" href="/">Go back</a></p>`))
			return
		}
		if isThreat(reason) && !s.threatFresh(r.Context(), id) {
			// an old Web Risk answer is never shown as a warning: tap the link again to check now
			beingChecked(w)
			return
		}
		u, _ := url.Parse(dest)
		said := map[string]string{"reports": "Several people reported it as possibly unsafe.", "blocked": "This server's owner marked the site as possibly unsafe."}[reason]
		if isThreat(reason) {
			said = "Google's Web Risk lists the page as " + threatWords(reason) + ". That is advice, not certain."
		} else if said == "" {
			said = "It was reported as possibly unsafe."
		}
		body := template.HTML(fmt.Sprintf(`<h1>This link may be unsafe</h1><p>%s It leads to <span class="host">%s</span>.</p>%s<p><a class="btn" href="/">Go back</a><a class="quiet" href="/_pl/report?link=%s">Report a mistake</a></p>`,
			template.HTMLEscapeString(said), template.HTMLEscapeString(u.Hostname()), map[bool]string{true: `<p style="font-size:13px">Advisory provided by Google.</p>`, false: ""}[isThreat(reason)], template.URLQueryEscaper(id)))
		render(w, 200, "Warning", body)
	case strings.HasPrefix(p, "icon/"):
		s.serveIcon(w, r, strings.TrimPrefix(p, "icon/"))
	case p == "report":
		s.report(w, r, host)
	default:
		notFound(w)
	}
}

func (s *Service) report(w http.ResponseWriter, r *http.Request, host string) {
	if r.Method != http.MethodPost {
		render(w, 200, "Report abuse", template.HTML(`<h1>Report a link or page</h1><p>Tell us about a short link or status page on this server that is harmful.</p>
<form method="post"><input name="short_url" placeholder="The link or page address" required value="`+template.HTMLEscapeString(r.URL.Query().Get("link"))+`"><select name="reason"><option value="phishing">Phishing</option><option value="malware">Malware</option><option value="spam">Spam</option><option value="illegal">Illegal content</option><option value="other">Something else</option></select>
<textarea name="details" rows="3" maxlength="2000" placeholder="What is wrong (optional)"></textarea>
<input name="email" type="email" placeholder="Your email, if we may ask you more (optional)"><button type="submit">Send report</button></form>`))
		return
	}
	short := strings.TrimSpace(r.FormValue("short_url"))
	reason := r.FormValue("reason")
	if !contains([]string{"phishing", "malware", "spam", "illegal", "other"}, reason) {
		reason = "other"
	}
	u, err := url.Parse(short)
	if err != nil || short == "" {
		errpage.Write(w, 400, errpage.Page{Art: errpage.Search, Title: "That is not a link", Body: "Go back and paste the short link you want to report."})
		return
	}
	d := strings.ToLower(u.Hostname())
	path := u.Path
	if d == s.instanceHost() || d == "" {
		d, path = "", strings.TrimPrefix(path, "/l")
	}
	var linkID, pageID any
	kind := "link"
	if l := s.lookup(r.Context(), d, normalise(path)); l != nil {
		linkID = l.ID
	} else if s.PageFor != nil {
		if id := s.PageFor(u); id != "" {
			pageID, kind = id, "status_page"
		}
	}
	details := strings.TrimSpace(r.FormValue("details"))
	if len(details) > 2000 {
		details = details[:2000]
	}
	visitor, _ := s.Salts.VisitorHash(r.Context(), 0, "https://"+host, clientIP(r), r.UserAgent(), now())
	var recent int
	s.db().QueryRowContext(r.Context(), `SELECT count(*) FROM abuse_reports WHERE visitor = ? AND created_at > ?`, visitor, iso(now().Add(-time.Hour))).Scan(&recent)
	if recent >= 5 {
		render(w, 429, "Too many reports", `<h1>Thank you</h1><p>We already have several reports from you this hour.</p>`)
		return
	}
	s.db().ExecContext(r.Context(), `INSERT INTO abuse_reports (id, link_id, status_page_id, kind, short_url, reason, details, email, visitor, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		newID("abr_"), linkID, pageID, kind, short, reason, nullIf(details), nullIf(r.FormValue("email")), visitor, iso(now()))
	// three people within a day put the link behind the warning until someone reviews it
	if linkID != nil {
		var distinct int
		s.db().QueryRowContext(r.Context(), `SELECT count(DISTINCT visitor) FROM abuse_reports WHERE link_id = ? AND created_at > ?`, linkID, iso(now().Add(-24*time.Hour))).Scan(&distinct)
		if distinct >= 3 {
			s.setFlag(r.Context(), linkID.(string), "reports")
		}
	}
	render(w, 200, "Thank you", `<h1>Thank you</h1><p>We will look at it within a day.</p>`)
}

// beingChecked: the link's safety answer is old and Web Risk didn't answer now, so it neither opens
// nor calls the page unsafe
func beingChecked(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "120")
	render(w, 503, "Being checked", template.HTML(`<h1>This link is being checked</h1><p>Its safety check is being run again. Try again in a minute or two.</p><p><a class="btn" href="/">Go back</a></p>`))
}

func (s *Service) setFlag(ctx context.Context, id, reason string) {
	var domain, slug string
	s.db().QueryRowContext(ctx, `SELECT domain, slug FROM links WHERE id = ?`, id).Scan(&domain, &slug)
	s.db().ExecContext(ctx, `UPDATE links SET status = 'flagged', flag_reason = ?, updated_at = ? WHERE id = ?`, reason, iso(now()), id)
	s.forget(domain, slug)
}

/* ── small things ── */

func countryOf(r *http.Request) string {
	c := strings.ToUpper(first(r.Header.Get("CF-IPCountry"), r.Header.Get("X-Country")))
	if len(c) != 2 {
		return ""
	}
	return c
}

// clientIP is the address the request came from; forwarding headers count only from a trusted proxy
func clientIP(r *http.Request) string { return clientip.Of(r) }

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func first(xs ...string) string {
	for _, x := range xs {
		if x != "" {
			return x
		}
	}
	return ""
}

func nullIf(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}
