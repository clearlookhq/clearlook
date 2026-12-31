package links

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * FIREBASE LONG LINKS + THE DEBUG PAGE (Deep Links PRD DL-2..DL-4)
 *   long link   https://go.app.com/?link=…&apn=…&ibi=… works as it did
 *               on page.link: the same parameters, mapped one to one
 *               (FDL "create a Dynamic Link manually"). Each distinct
 *               long link is kept once as a link of its own (slug
 *               ~<hash>, tag firebase), so its clicks, installs and
 *               opens are counted like any other
 *   safety      a long link can be written by anyone, so every address
 *               in it must be one the project already sends people to
 *               (S1); anything else gets a page naming where it goes
 *   auth        /__/auth/* belongs to Firebase Auth: never handled here
 *   d=1         a page that shows where the link goes on each platform,
 *               never counted as a click (S4)
 * ───────────────────────────────────────────────────────── */

// the FDL parameters we read; anything else on a long link is passed on to the web page
var fdlParams = map[string]bool{
	"link": true, "apn": true, "afl": true, "amv": true, "ibi": true, "ifl": true, "ius": true, "ipfl": true, "ipbi": true,
	"isi": true, "imv": true, "efr": true, "ofl": true, "st": true, "sd": true, "si": true, "d": true,
	"at": true, "ct": true, "mt": true, "pt": true,
}

// what Apple's App Store reads from its own address for campaign reports
var storeParams = []string{"at", "ct", "mt", "pt"}

var schemeRe = regexp.MustCompile(`^[a-z][a-z0-9+.-]{1,30}$`)

// a cap on long links kept per project: beyond it they still work, without their own counts
const maxLongLinks = 50000

func isLongLink(r *http.Request) bool {
	return (r.URL.Path == "/" || r.URL.Path == "") && r.URL.Query().Get("link") != ""
}

func isAuthPath(p string) bool { return strings.HasPrefix(p, "/__/auth/") || p == "/__/auth" }

// authNotHere: Firebase Auth email links live on the project's Firebase Hosting domain, never here
func authNotHere(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNotFound)
	w.Write([]byte("Firebase Auth links are not handled by Clearlook. Send them to your Firebase Hosting domain (ActionCodeSettings.linkDomain).\n"))
}

func httpsURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil
}

func hostOf(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

/* ── where the project sends people (S1) ── */

type hostSet struct {
	hosts map[string]bool
	at    time.Time
}

var (
	allowedMu    sync.Mutex
	allowedCache = map[int64]*hostSet{}
)

// alwaysOK: the stores, which every app link may send people to
var alwaysOK = map[string]bool{"play.google.com": true, "apps.apple.com": true, "itunes.apple.com": true}

// allowedHosts: hosts the project lists, its own link domains, and the hosts its own links go to,
// read at most once a minute
func (s *Service) allowedHosts(ctx context.Context, p int64) map[string]bool {
	allowedMu.Lock()
	c := allowedCache[p]
	allowedMu.Unlock()
	if c != nil && time.Since(c.at) < time.Minute {
		return c.hosts
	}
	m := map[string]bool{}
	failed := false
	add := func(q string, args ...any) {
		rows, err := s.db().QueryContext(ctx, q, args...)
		if err != nil {
			failed = true // never remembered: a database that's away doesn't mean "nowhere is allowed"
			return
		}
		defer rows.Close()
		for rows.Next() {
			var v string
			if rows.Scan(&v) == nil && v != "" {
				if h := hostOf(v); h != "" {
					m[h] = true
				} else {
					m[strings.ToLower(v)] = true
				}
			}
		}
	}
	add(`SELECT pattern FROM allowed_destinations WHERE project_id = ?`, p)
	add(`SELECT hostname FROM link_domains WHERE project_id = ?`, p)
	add(`SELECT DISTINCT destination FROM links WHERE project_id = ? AND deleted_at IS NULL AND status = 'active' AND slug NOT LIKE '~%' LIMIT 5000`, p)
	if failed {
		return m
	}
	allowedMu.Lock()
	allowedCache[p] = &hostSet{m, time.Now()}
	allowedMu.Unlock()
	return m
}

func forgetAllowed(p int64) {
	allowedMu.Lock()
	delete(allowedCache, p)
	allowedMu.Unlock()
}

// hostAllowed: an exact host, or a "*.example.com" pattern, or a subdomain of an allowed host
func hostAllowed(set map[string]bool, h string) bool {
	if h == "" {
		return false
	}
	if alwaysOK[h] || set[h] {
		return true
	}
	for parent := h; strings.Contains(parent, "."); {
		_, parent, _ = strings.Cut(parent, ".")
		if set["*."+parent] || set[parent] {
			return true
		}
	}
	return false
}

/* ── the long link ── */

// fromLong reads FDL's parameters into a link of the project that owns this domain and keeps it.
// bad names an address the project never listed (S1); then nothing is kept
func (s *Service) fromLong(ctx context.Context, host string, project int64, q url.Values) (l *Link, app *App, bad string) {
	dest, la, utm, app, bad := s.checkLong(ctx, host, project, q)
	if bad != "" || dest == "" {
		return nil, nil, bad
	}
	l = s.keepLongLink(ctx, host, project, dest, utm, la, q)
	if l == nil {
		// over the cap (or the database is away): followed, without counts of its own
		l = &Link{ProjectID: project, Domain: host, Destination: dest, UTM: utm, App: la, RedirectType: 302, Status: "active"}
	}
	return l, app, ""
}

// checkLong reads a long link's parameters and checks every address in it (S1, S8): the page it
// opens, its app part and tags; bad names the first address that isn't allowed
func (s *Service) checkLong(ctx context.Context, host string, project int64, q url.Values) (dest string, la *LinkApp, utm map[string]string, app *App, bad string) {
	dest = q.Get("link")
	if !httpsURL(dest) {
		return "", nil, nil, nil, first(dest, "(no link)")
	}
	// every address in the link, checked before anything is kept or followed (S1, S8)
	allowed := s.allowedHosts(ctx, project)
	for _, k := range []string{"link", "afl", "ifl", "ipfl", "ofl"} {
		v := q.Get(k)
		if v == "" {
			continue
		}
		if !httpsURL(v) || !hostAllowed(allowed, hostOf(v)) {
			return "", nil, nil, nil, v
		}
	}
	// the app it names, among the apps on this domain; a link naming none gets the domain's only app
	var mine []*App
	for _, a := range s.appsNow().on(host) {
		if a.ProjectID == project {
			mine = append(mine, a)
		}
	}
	for _, a := range mine {
		if (q.Get("apn") != "" && a.AndroidPackage == q.Get("apn")) || (q.Get("ibi") != "" && a.IOSBundleID == q.Get("ibi")) || (q.Get("ipbi") != "" && a.IOSBundleID == q.Get("ipbi")) {
			app = a
			break
		}
	}
	if app == nil && len(mine) == 1 && q.Get("apn") == "" && q.Get("ibi") == "" {
		app = mine[0]
	}
	la, utm = linkAppFrom(q, "fdl_long")
	if app == nil {
		// no app here by that name: the link still goes somewhere useful (P5)
		la = nil
	} else {
		la.AppID = app.ID
	}
	return dest, la, utm, app, ""
}

// linkAppFrom reads FDL's parameters (long link, REST body or export row) into a link's app part
func linkAppFrom(q url.Values, source string) (*LinkApp, map[string]string) {
	la := &LinkApp{
		Android:         AppPlatform{Fallback: q.Get("afl"), MinVersion: q.Get("amv")},
		IOS:             AppPlatform{Fallback: q.Get("ifl"), MinVersion: q.Get("imv")},
		IPadFallback:    q.Get("ipfl"),
		DesktopFallback: q.Get("ofl"),
		SkipPreview:     q.Get("efr") == "1",
		Social:          Social{Title: clip(q.Get("st"), 120), Description: clip(q.Get("sd"), 300)},
		Source:          source,
	}
	if httpsURL(q.Get("si")) {
		la.Social.Image = q.Get("si")
	}
	if v := strings.ToLower(q.Get("ius")); schemeRe.MatchString(v) && v != "http" && v != "https" && v != "javascript" && v != "data" {
		la.IOS.Scheme = v
	}
	for _, k := range storeParams {
		if v := q.Get(k); v != "" && len(v) <= 100 {
			if la.StoreParams == nil {
				la.StoreParams = map[string]string{}
			}
			la.StoreParams[k] = v
		}
	}
	utm := map[string]string{}
	for k, vs := range q {
		if strings.HasPrefix(k, "utm_") && len(vs) > 0 && len(vs[0]) <= 200 {
			utm[strings.TrimPrefix(k, "utm_")] = vs[0]
		}
	}
	return la, utm
}

// longLink answers a long link opened on a phone or computer
func (s *Service) longLink(w http.ResponseWriter, r *http.Request, host string, project int64) {
	q := r.URL.Query()
	l, app, bad := s.fromLong(r.Context(), host, project, q)
	if l == nil {
		if httpsURL(bad) {
			s.unknownPlace(w, bad)
		} else {
			notFound(w)
		}
		return
	}
	if q.Get("d") == "1" {
		s.debugPage(w, r, l, app, host)
		return
	}
	if l.App != nil && app != nil {
		// the phone sees the short form, so the app is handed /~… and asks the server what it is
		if l.Slug != "" {
			r.URL.Path = "/" + l.Slug
			r.URL.RawQuery = ""
		}
		s.openApp(w, r, l, app)
		return
	}
	s.follow(w, r, l)
}

// keepLongLink stores each distinct long link once and returns it from the cache after that
func (s *Service) keepLongLink(ctx context.Context, host string, project int64, dest string, utm map[string]string, la *LinkApp, q url.Values) *Link {
	keys := make([]string, 0, len(q))
	for k := range q {
		if k != "d" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k + "=" + strings.Join(q[k], ",") + "&"))
	}
	slug := "~" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(h.Sum(nil)))[:14]
	if l := s.lookup(ctx, host, slug); l != nil {
		return l
	}
	var n int
	s.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM links WHERE project_id = ? AND slug LIKE '~%' AND deleted_at IS NULL`, project).Scan(&n)
	if n >= maxLongLinks {
		return nil
	}
	app := []byte("{}")
	if la != nil {
		app, _ = json.Marshal(la)
	}
	u, _ := json.Marshal(utm)
	t := iso(now())
	title := ""
	if la != nil {
		title = la.Social.Title
	}
	_, err := s.db().ExecContext(ctx, `INSERT OR IGNORE INTO links (id, project_id, domain, slug, destination, title, tags, utm, app, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, '["firebase"]', ?, ?, ?, ?)`, newID("lnk_"), project, host, slug, dest, title, string(u), string(app), t, t)
	if err != nil {
		return nil
	}
	s.forget(host, slug)
	return s.lookup(ctx, host, slug)
}

var unknownTmpl = template.Must(template.New("u").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex">
<title>Check where this goes</title><style>
body{margin:0;min-height:100dvh;display:grid;place-items:center;background:#f6f6f7;color:#18181b;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;-webkit-font-smoothing:antialiased}
main{width:min(420px,calc(100% - 32px));background:#fff;border-radius:16px;padding:24px;box-shadow:0 0 0 1px rgba(0,0,0,.06),0 8px 24px -8px rgba(0,0,0,.08)}
h1{font-size:19px;margin:0 0 8px}p{margin:0 0 14px;color:#52525b}code{display:block;padding:10px 12px;background:#f4f4f5;border-radius:8px;word-break:break-all;font-size:13px;margin:0 0 16px}
a{display:flex;align-items:center;justify-content:center;min-height:44px;border-radius:10px;background:#f4f4f5;color:#18181b;text-decoration:none;font-weight:500}
</style></head><body><main><h1>Check where this goes</h1><p>This link sends you to a site its owner hasn't listed. Only continue if you trust it.</p><code>{{.}}</code><a href="{{.}}" rel="noreferrer nofollow">Continue</a></main></body></html>`))

// unknownPlace: a long link to a host the project never listed (S1). Never a silent redirect
func (s *Service) unknownPlace(w http.ResponseWriter, dest string) {
	nocache(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if !httpsURL(dest) {
		dest = ""
	}
	unknownTmpl.Execute(w, dest)
}

/* ── d=1: where the link goes, on every platform (S4) ── */

type route struct {
	Who   string `json:"who"`
	What  string `json:"what"`
	Where string `json:"to,omitempty"`
}

var debugTmpl = template.Must(template.New("d").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex">
<title>Where this link goes</title><style>
*{box-sizing:border-box}body{margin:0;background:#f6f6f7;color:#18181b;font:14px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;-webkit-font-smoothing:antialiased;padding:32px 16px}
main{max-width:640px;margin:0 auto}h1{font-size:20px;margin:0 0 4px;letter-spacing:-.01em}.sub{color:#71717a;margin:0 0 20px;word-break:break-all}
.start{background:#18181b;color:#fff;border-radius:12px;padding:12px 14px;font-weight:500;word-break:break-all}
.line{width:2px;height:16px;background:#d4d4d8;margin:0 0 0 22px}
.row{display:grid;grid-template-columns:150px 1fr;gap:12px;background:#fff;border-radius:12px;padding:12px 14px;box-shadow:0 0 0 1px rgba(0,0,0,.06),0 1px 2px rgba(0,0,0,.04);margin-bottom:8px}
.who{font-weight:600}.what{color:#3f3f46}.where{display:block;color:#71717a;font:12px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace;word-break:break-all;margin-top:2px}
h2{font-size:14px;margin:24px 0 8px}
</style></head><body><main><h1>Where this link goes</h1><p class="sub">{{.Short}}</p>
<div class="start">Someone opens the link</div><div class="line"></div>
{{range .Routes}}<div class="row"><div class="who">{{.Who}}</div><div><div class="what">{{.What}}</div>{{if .Where}}<span class="where">{{.Where}}</span>{{end}}</div></div>{{end}}
{{if .Preview}}<h2>Link preview</h2><div class="row"><div class="who">WhatsApp, Slack, X</div><div><div class="what">{{.Preview}}</div></div></div>{{end}}
<h2>The page</h2><div class="row"><div class="who">Full address</div><div><span class="where">{{.Web}}</span></div></div>
<p class="sub" style="margin-top:20px">This page is not counted as a click.</p></main></body></html>`))

func (s *Service) debugPage(w http.ResponseWriter, r *http.Request, l *Link, a *App, host string) {
	web := finalURL(l, url.Values{})
	short := "https://" + host + "/" + l.Slug
	rs := routes(l, a, web)
	prev := ""
	if l.App != nil {
		prev = strings.TrimSpace(first(l.App.Social.Title, l.Title) + " " + l.App.Social.Description)
	}
	nocache(w)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	debugTmpl.Execute(w, map[string]any{"Short": short, "Routes": rs, "Web": web, "Preview": prev})
}

// routes: where a link sends each kind of visitor (the ?d=1 page, the API and explain_link)
func routes(l *Link, a *App, web string) []route {
	var rs []route
	if l.App == nil || a == nil {
		rs = append(rs, route{"Every device", "Goes to the page", web})
	} else {
		path := pathOf(l.Destination)
		if a.android() {
			rs = append(rs, route{"Android, has the app", "Opens " + a.Name + " at " + path, ""})
			store := first(l.App.Android.Fallback, playURL(a.AndroidPackage, "cl_link="+l.ID+".<click>"))
			what := "Google Play, then " + path + " on first launch"
			if l.App.Android.Fallback != "" {
				what = "Its own page instead of the store"
			}
			if l.App.Android.MinVersion != "" {
				what += ". Apps older than version " + l.App.Android.MinVersion + " are sent to update"
			}
			rs = append(rs, route{"Android, no app", what, store})
		} else {
			rs = append(rs, route{"Android", "Goes to the page (no Android app)", web})
		}
		if a.ios() {
			rs = append(rs, route{"iPhone, has the app", "Opens " + a.Name + " at " + path, ""})
			store := first(l.App.IOS.Fallback, appStoreURL(a.IOSAppStoreID, l.App.StoreParams))
			what := "A page with the App Store button"
			if l.App.SkipPreview {
				what = "Straight to the App Store"
			}
			if store == "" {
				what = "A page with Continue on the web (no App Store ID)"
			}
			rs = append(rs, route{"iPhone, no app", what, store})
			if l.App.IPadFallback != "" {
				rs = append(rs, route{"iPad, no app", "Its own iPad page", l.App.IPadFallback})
			}
		} else {
			rs = append(rs, route{"iPhone", "Goes to the page (no iOS app)", web})
		}
		rs = append(rs, route{"Instagram, TikTok and other in-app browsers", "A page with Open in the app", ""})
		if l.App.DesktopFallback != "" {
			rs = append(rs, route{"Computer", "Goes to the desktop page", l.App.DesktopFallback})
		} else {
			rs = append(rs, route{"Computer", "A QR code to scan with a phone", ""})
		}
	}
	return rs
}

/* ── createLink() in the SDKs: a long link, made short (DL-7) ── */

// shortenForApp: POST /api/mobile/v1/links {"long_link": "https://go.app.com/?link=…"} with the
// project key. The same rules as a long link opened in a browser (S1), plus the hourly limit (S5)
func (a *API) shortenForApp(w http.ResponseWriter, r *http.Request) {
	p, ok := a.keyProject(w, r)
	if !ok {
		return
	}
	var in struct {
		LongLink string `json:"long_link"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in)
	u, err := url.Parse(strings.TrimSpace(in.LongLink))
	if err != nil || u.Scheme != "https" || u.Query().Get("link") == "" {
		send(w, 400, problem("invalid_link", "Send long_link: https://<your link domain>/?link=<the page in your app>.", "long_link"))
		return
	}
	host := strings.ToLower(u.Hostname())
	a.S.mu.RLock()
	owner, live := a.S.domains[host]
	a.S.mu.RUnlock()
	if !live || owner != p {
		send(w, 400, problem("invalid_link", host+" is not a live link domain of this project. Add it under Links › Domains.", "long_link"))
		return
	}
	var n int
	a.db().QueryRowContext(r.Context(), `SELECT COUNT(*) FROM links WHERE project_id = ? AND slug LIKE '~%' AND created_at > ?`, p, iso(now().Add(-time.Hour))).Scan(&n)
	if n >= perHour() {
		send(w, 429, problem("rate_limited", "This app made "+strconv.Itoa(n)+" links in the last hour, the most for now. Try again later."))
		return
	}
	l, _, bad := a.S.fromLong(r.Context(), host, p, u.Query())
	if l == nil {
		send(w, 400, problem("not_allowed", bad+" isn't one of this project's sites. Add its site under Links › App links › Where links may go.", "long_link"))
		return
	}
	if l.Slug == "" {
		send(w, 503, problem("unavailable", "Couldn't keep the link right now. Share the long link instead.", "long_link"))
		return
	}
	// 200, not 201: the SDKs (0.1.x) read only 200, and a 201 left every link in its long form
	send(w, 200, map[string]any{"short_url": "https://" + host + "/" + l.Slug, "link_id": l.ID, "long_link": u.String(), "debug_url": "https://" + host + "/" + l.Slug + "?d=1"})
}
