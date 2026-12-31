package links

// App links: deep links that open an iOS or Android app, the free replacement for Firebase
// Dynamic Links (Master Plan Now 1, MP-1 to MP-3).
//
//	link app   one app (iOS and/or Android) on one link domain: package, signing fingerprints,
//	           bundle id, Team ID, App Store id
//	files      the domain serves apple-app-site-association and assetlinks.json from memory, as
//	           JSON, never through a redirect (Apple fetches them through its CDN and refuses those)
//	resolver   a link made for an app: an installed app opens straight from the phone and never
//	           reaches us. When we are reached, the app is missing (or the link was opened inside
//	           another app's browser):
//	             Android  → intent:// with Google Play as the fallback; Play carries the link token
//	                        in its install referrer, so the first open after install finds the link
//	             iOS      → a small page: Apple's own app banner (Open or Get), the App Store
//	                        button, and the web. Apple ignores taps on links to the page's own
//	                        domain, so an "Open" button here could never open the app
//	             desktop  → the desktop page if set, else a QR code to open on a phone
//	             previews → a page with the link's own title, description and image
//	events     a visit is a $link_click (with $link_platform and $link_to); a tap through to a
//	           store is a $link_store; the app sends $install and $deep_link with the
//	           link id, so sign-ups and revenue per link come from the usual session join

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/clearlookhq/clearlook/internal/ua"
)

type App struct {
	ID             string   `json:"id"`
	ProjectID      int64    `json:"project_id"`
	Name           string   `json:"name"`
	Domain         string   `json:"domain"`
	AndroidPackage string   `json:"android_package"`
	AndroidSHA256  []string `json:"android_sha256"`
	IOSBundleID    string   `json:"ios_bundle_id"`
	IOSTeamID      string   `json:"ios_team_id"`
	IOSAppStoreID  string   `json:"ios_app_store_id"`
	IOSDeferral    bool     `json:"ios_deferral"` // DL-9: opt in, off by default
	CreatedAt      string   `json:"created_at"`
	UpdatedAt      string   `json:"updated_at"`
	IconAt         string   `json:"-"` // when the owner's icon was uploaded; "" = none (icon.go)
}

func (a *App) android() bool { return a.AndroidPackage != "" && len(a.AndroidSHA256) > 0 }
func (a *App) ios() bool     { return a.IOSBundleID != "" && a.IOSTeamID != "" }

// LinkApp is what one link does for an app (stored on the link as JSON).
type LinkApp struct {
	AppID           string            `json:"app_id"`
	Android         AppPlatform       `json:"android"`
	IOS             AppPlatform       `json:"ios"`
	IPadFallback    string            `json:"ipad_fallback,omitempty"` // FDL ipfl
	DesktopFallback string            `json:"desktop_fallback,omitempty"`
	DesktopWeb      bool              `json:"desktop_web,omitempty"`  // computers skip the QR page: straight to desktop_fallback, else the website
	SkipPreview     bool              `json:"skip_preview,omitempty"` // FDL efr=1: iPhones go straight to the App Store
	StoreParams     map[string]string `json:"store_params,omitempty"` // App Store campaign tags: at, ct, mt, pt
	Social          Social            `json:"social"`
	Source          string            `json:"source,omitempty"` // "" (made here) | fdl_long | fdl_import | fdl_shim
}

type AppPlatform struct {
	Fallback   string `json:"fallback,omitempty"`    // instead of the store
	MinVersion string `json:"min_version,omitempty"` // older apps are sent to the store to update
	Scheme     string `json:"scheme,omitempty"`      // iOS only (FDL ius): the app's own scheme, for an Open in the app button
}

type Social struct {
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
	Image       string `json:"image,omitempty"`
}

/* ── the index: apps by id and by domain, read from memory on the hot path ── */

type appIndex struct {
	byID     map[string]*App
	byDomain map[string][]*App
}

func (x *appIndex) get(id string) *App {
	if x == nil {
		return nil
	}
	return x.byID[id]
}

func (x *appIndex) on(domain string) []*App {
	if x == nil {
		return nil
	}
	return x.byDomain[domain]
}

// all: every app, oldest first
func (x *appIndex) all() []*App {
	if x == nil {
		return nil
	}
	out := make([]*App, 0, len(x.byID))
	for _, a := range x.byID {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt+out[i].ID < out[j].CreatedAt+out[j].ID })
	return out
}

const appCols = `id, project_id, name, domain, android_package, android_sha256, ios_bundle_id, ios_team_id, ios_app_store_id, ios_deferral, created_at, updated_at, COALESCE(icon_at, '')`

func scanApp(sc interface{ Scan(...any) error }) (*App, error) {
	var a App
	var fp string
	if err := sc.Scan(&a.ID, &a.ProjectID, &a.Name, &a.Domain, &a.AndroidPackage, &fp, &a.IOSBundleID, &a.IOSTeamID, &a.IOSAppStoreID, &a.IOSDeferral, &a.CreatedAt, &a.UpdatedAt, &a.IconAt); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(fp), &a.AndroidSHA256)
	if a.AndroidSHA256 == nil {
		a.AndroidSHA256 = []string{}
	}
	return &a, nil
}

func (s *Service) reloadApps(ctx context.Context) {
	rows, err := s.db().QueryContext(ctx, `SELECT `+appCols+` FROM link_apps WHERE deleted_at IS NULL ORDER BY created_at`)
	if err != nil {
		return
	}
	x := &appIndex{byID: map[string]*App{}, byDomain: map[string][]*App{}}
	for rows.Next() {
		if a, err := scanApp(rows); err == nil {
			x.byID[a.ID] = a
			x.byDomain[a.Domain] = append(x.byDomain[a.Domain], a)
		}
	}
	rows.Close()
	s.mu.Lock()
	s.apps = x
	s.mu.Unlock()
}

func (s *Service) appsNow() *appIndex {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.apps
}

/* ── the two files (MP-2) ── */

func isWellKnown(p string) bool {
	return p == "/.well-known/apple-app-site-association" || p == "/apple-app-site-association" || p == "/.well-known/assetlinks.json"
}

func (s *Service) wellKnown(w http.ResponseWriter, r *http.Request, host string) {
	apps := s.appsNow().on(host)
	var body []byte
	if strings.HasSuffix(r.URL.Path, "assetlinks.json") {
		body = assetLinks(apps)
	} else {
		body = appleAssociation(apps)
	}
	if body == nil {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"no app uses this domain"}`))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Write(body)
}

// appleAssociation: every iOS app on the domain opens every link, except this server's own pages
// (warnings, reports, bio pages) and a tap through to the store or the web.
func appleAssociation(apps []*App) []byte {
	var ids []string
	for _, a := range apps {
		if a.ios() {
			ids = append(ids, a.IOSTeamID+"."+a.IOSBundleID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	sort.Strings(ids)
	comps := []map[string]any{
		{"/": "/__/auth/*", "exclude": true}, // Firebase Auth email links: never ours
		{"/": "/_pl/*", "exclude": true},
		{"/": "/@*", "exclude": true},
		{"?": map[string]string{"cl_to": "*"}, "exclude": true},
		{"/": "*"},
	}
	b, _ := json.Marshal(map[string]any{
		"applinks": map[string]any{"details": []map[string]any{{"appIDs": ids, "components": comps}}},
	})
	return b
}

func assetLinks(apps []*App) []byte {
	out := []map[string]any{}
	for _, a := range apps {
		if !a.android() {
			continue
		}
		out = append(out, map[string]any{
			"relation": []string{"delegate_permission/common.handle_all_urls"},
			"target":   map[string]any{"namespace": "android_app", "package_name": a.AndroidPackage, "sha256_cert_fingerprints": a.AndroidSHA256},
		})
	}
	if len(out) == 0 {
		return nil
	}
	b, _ := json.Marshal(out)
	return b
}

/* ── the resolver (MP-3) ── */

func phoneOf(agent string) string {
	a := strings.ToLower(agent)
	switch {
	case strings.Contains(a, "android"):
		return "android"
	case strings.Contains(a, "iphone"), strings.Contains(a, "ipad"), strings.Contains(a, "ipod"):
		return "ios"
	}
	return "desktop"
}

func playURL(pkg, referrer string) string {
	q := url.Values{"id": {pkg}}
	if referrer != "" {
		q.Set("referrer", referrer)
	}
	return "https://play.google.com/store/apps/details?" + q.Encode()
}

func appStoreURL(id string, tags map[string]string) string {
	if id == "" {
		return ""
	}
	u := "https://apps.apple.com/app/id" + id
	q := url.Values{}
	for _, k := range storeParams {
		if v := tags[k]; v != "" {
			q.Set(k, v)
		}
	}
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

// referrer is what Google Play hands the app on first launch: the link and this click, plus the
// link's tags so Play's own reports agree
func referrer(l *Link, click string) string {
	q := url.Values{"cl_link": {l.ID + "." + click}}
	for _, k := range []string{"source", "medium", "campaign"} {
		if v := l.UTM[k]; v != "" {
			q.Set("utm_"+k, v)
		}
	}
	return q.Encode()
}

// intentURL opens the app at this very link, or Play (with the referrer) when it isn't installed
func intentURL(host, path, rawQuery, pkg, fallback string) string {
	u := "intent://" + host + path
	if rawQuery != "" {
		u += "?" + rawQuery
	}
	return u + "#Intent;scheme=https;package=" + pkg + ";S.browser_fallback_url=" + url.QueryEscape(fallback) + ";end"
}

func withoutOurs(q url.Values) string {
	c := url.Values{}
	for k, v := range q {
		if !strings.HasPrefix(k, "cl_") {
			c[k] = v
		}
	}
	return c.Encode()
}

func (s *Service) openApp(w http.ResponseWriter, r *http.Request, l *Link, a *App) {
	agent := ua.Parse(r.UserAgent())
	plat := phoneOf(r.UserAgent())
	// previews, bots and AI assistants get the link's card, never a jump into a store or an app
	bot := visitorClass(r.UserAgent(), agent, r.Method == http.MethodHead) != "human"
	via := viaOf(r)
	host := strings.ToLower(r.Host)
	if h, _, err := splitHost(host); err == nil {
		host = h
	}
	short := "https://" + host + r.URL.Path
	// DL-25: which app's browser this is, if any; each has its own rule (inapp.go)
	rule := inAppOf(r)
	// DL-44: a running test or an applied winner for this app, phone and source (Android only)
	var route tapRoute
	if plat == "android" {
		src, _ := sourceOf(rule, agent.Browser)
		route = s.routeFor(r, l, a.ID, plat, src)
	}
	rec := func(name, to string) string {
		ev := s.event(r, l, via, agent, bot, l.Destination)
		ev.Event = name
		ev.Properties["$link_platform"] = plat
		ev.Properties["$link_to"] = to
		ev.Properties["$link_app"] = a.ID
		if rule != nil {
			ev.Properties["$link_in_app"] = rule.ID
		}
		if route.test != "" {
			ev.Properties["$link_test"], ev.Properties["$link_arm"] = route.test, route.arm
		}
		s.record(l.ProjectID, ev)
		c, _ := ev.Properties["$click_id"].(string)
		return c
	}
	if r.URL.Query().Get("d") == "1" {
		s.debugPage(w, r, l, a, host)
		return
	}
	nocache(w)
	if bot {
		rec("$link_click", "preview")
		s.appPage(w, l, a, pageData{Kind: "preview", Web: finalURL(l, r.URL.Query())})
		return
	}
	web := finalURL(l, r.URL.Query())
	step := r.URL.Query().Get("cl_to") // a tap on one of our page's buttons
	inApp := rule != nil && rule.landing
	// LINE opens this address in the phone's own browser, where the normal path runs
	external := ""
	if rule != nil && rule.external {
		q := r.URL.Query()
		q.Del("cl_to")
		q.Set("openExternalBrowser", "1")
		external = short + "?" + q.Encode()
	}
	switch plat {
	case "android":
		if !a.android() {
			break
		}
		if step == "store" {
			c := rec("$link_store", "play")
			http.Redirect(w, r, first(l.App.Android.Fallback, playURL(a.AndroidPackage, referrer(l, c))), http.StatusFound)
			return
		}
		if step == "web" {
			break
		}
		landing := inApp
		if route.path != "" {
			landing = route.path == "landing"
		}
		if landing {
			c := rec("$link_click", "landing")
			store := first(l.App.Android.Fallback, playURL(a.AndroidPackage, referrer(l, c)))
			d := pageData{Kind: "android", Store: "?cl_to=store", Web: web, InApp: inApp}
			if rule != nil && inApp {
				d.How, d.From = rule.how("android"), rule.Name
			}
			switch {
			case external != "":
				d.Open = template.URL(external)
			case rule == nil || rule.intentOK:
				d.Open = template.URL(intentURL(host, r.URL.EscapedPath(), withoutOurs(r.URL.Query()), a.AndroidPackage, store))
			}
			// Instagram, TikTok, Threads: intent:// is blocked there, so no Open button; the way to Chrome comes first
			s.appPage(w, l, a, d)
			return
		}
		if inApp && !rule.intentOK {
			// DL-44: straight on from an app whose browser blocks intent://: Google Play's own address
			c := rec("$link_click", "app_or_store")
			http.Redirect(w, r, first(l.App.Android.Fallback, playURL(a.AndroidPackage, referrer(l, c))), http.StatusFound)
			return
		}
		c := rec("$link_click", "app_or_store")
		store := first(l.App.Android.Fallback, playURL(a.AndroidPackage, referrer(l, c)))
		http.Redirect(w, r, intentURL(host, r.URL.EscapedPath(), withoutOurs(r.URL.Query()), a.AndroidPackage, store), http.StatusFound)
		return
	case "ios":
		if !a.ios() {
			break
		}
		store := first(l.App.IOS.Fallback, appStoreURL(a.IOSAppStoreID, l.App.StoreParams))
		if l.App.IPadFallback != "" && strings.Contains(strings.ToLower(r.UserAgent()), "ipad") {
			store = l.App.IPadFallback
		}
		if step == "store" && store != "" {
			rec("$link_store", "app_store")
			http.Redirect(w, r, store, http.StatusFound)
			return
		}
		if step == "web" {
			break
		}
		if l.App.SkipPreview && store != "" && !inApp {
			// efr=1: no page, straight to the store (an installed app has already caught the link)
			rec("$link_click", "app_or_store")
			http.Redirect(w, r, store, http.StatusFound)
			return
		}
		c := rec("$link_click", "landing")
		d := pageData{Kind: "ios", Web: web, InApp: inApp, Banner: a.IOSAppStoreID, BannerArg: short}
		if inApp {
			d.How = rule.how("ios")
			d.From = rule.Name
		}
		if store != "" {
			d.Store = "?cl_to=store"
			// Instagram, TikTok, Facebook: the App Store link can stay put; after 2 s the page says what to do
			d.StoreWatch = inApp && rule.storeWatch
			if a.IOSDeferral && c != "" && l.App.IOS.Fallback == "" {
				// DL-9: only on the person's tap; the app reads it once, on its first launch
				d.Copy = short + "?cl_link=" + l.ID + "." + c
			}
		}
		if l.App.IOS.Scheme != "" {
			// a tap on a Universal Link on its own domain never opens the app; the app's own scheme does
			d.Open = template.URL(l.App.IOS.Scheme + "://" + strings.TrimPrefix(pathOf(l.Destination), "/"))
		} else if external != "" {
			d.Open = template.URL(external)
		}
		s.appPage(w, l, a, d)
		return
	default:
		if l.App.DesktopFallback != "" || l.App.DesktopWeb {
			rec("$link_click", "desktop")
			http.Redirect(w, r, first(l.App.DesktopFallback, web), http.StatusFound)
			return
		}
		rec("$link_click", "qr")
		qr, _ := SVG(short, QROptions{Level: "M"})
		s.appPage(w, l, a, pageData{Kind: "desktop", Web: web, QR: template.HTML(qr)})
		return
	}
	// the app isn't on this platform (or the person chose the web): the page itself
	rec("$link_click", "web")
	http.Redirect(w, r, web, http.StatusFound)
}

func splitHost(h string) (string, string, error) {
	i := strings.LastIndex(h, ":")
	if i < 0 || strings.Contains(h[i:], "]") {
		return h, "", errors.New("no port")
	}
	return h[:i], h[i+1:], nil
}

func nocache(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
}

type pageData struct {
	Kind       string       // preview | android | ios | desktop
	Open       template.URL // android: the intent, built here from the escaped path (html/template refuses intent: otherwise)
	Store      string
	Web        string
	InApp      bool
	How        howTo  // DL-25: how to open the link in the phone's own browser, in that app's words
	From       string // the app whose browser this is: Instagram
	StoreWatch bool   // iPhone: show how after 2 s when the App Store didn't open
	Banner     string // App Store id for Apple's app banner
	BannerArg  string
	Copy       string // DL-9: what the App Store button copies, when the app opted in
	QR         template.HTML
	Host       string // where the link really goes (S4)
	Short      string // for Report this link (S6)

	Title, Description, Image, AppName string
	App, Icon, ShortLabel              string // the scene: the app's name, its first letter, the short link without https://
	IconURL                            string // the owner's own icon, when uploaded
}

var appTmpl = template.Must(template.New("a").Funcs(template.FuncMap{"css": func() template.CSS { return template.CSS(lookCSS) }, "link": func() template.HTML { return linkGlyph }, "arrow": func() template.HTML { return arrowGlyph }}).Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}}</title>
<meta property="og:title" content="{{.Title}}">{{if .Description}}<meta property="og:description" content="{{.Description}}"><meta name="description" content="{{.Description}}">{{end}}
{{if .Image}}<meta property="og:image" content="{{.Image}}"><meta name="twitter:card" content="summary_large_image">{{else}}<meta name="twitter:card" content="summary">{{end}}
{{if .Banner}}<meta name="apple-itunes-app" content="app-id={{.Banner}}, app-argument={{.BannerArg}}">{{end}}
<meta name="color-scheme" content="light dark"><style>{{css}}</style></head><body><main class="rim"><article class="card">
<div class="poster{{if eq .Kind "desktop"}} col{{end}}">{{if eq .Kind "desktop"}}<div class="tile qrwrap rise">{{.QR}}<span class="scan" aria-hidden="true"></span></div><span class="tile chip cam rise">Point your phone's camera here</span>
{{else if .Image}}<div class="cover rise"><img src="{{.Image}}" alt="">{{template "icon" .}}</div>
{{else}}<span class="tile chip rise">{{link}}{{.ShortLabel}}</span><span class="rise">{{arrow}}</span><div class="tile app rise">{{template "icon" .}}<span>{{.App}}</span><small>{{if eq .Kind "android"}}Android{{else if eq .Kind "ios"}}iPhone{{else}}App{{end}}</small></div>{{end}}</div>
<div class="body">{{if .AppName}}<p class="eyebrow">{{.AppName}}</p>{{end}}
<h1>{{.Title}}</h1>{{if .Description}}<p>{{.Description}}</p>{{else if eq .Kind "desktop"}}<p>Scan it to open this in the app on your phone.</p>{{else if or (eq .Kind "ios") (eq .Kind "android")}}<p>Opens in the {{.App}} app.</p>{{end}}
<div class="acts">{{if eq .Kind "android"}}{{if .Open}}<a class="btn go" href="{{.Open}}">Open in the app</a>{{else if .How.Menu}}{{template "how" .}}{{end}}<a class="btn quiet" href="{{.Store}}">Get it on Google Play</a>{{if .Web}}<a class="btn quiet" href="{{.Web}}">Continue on the web</a>{{end}}
{{else if eq .Kind "ios"}}{{if .Open}}<a class="btn go" href="{{.Open}}">Open in the app</a>{{end}}{{if .Store}}<a class="btn {{if .Open}}quiet{{else}}go{{end}}" href="{{.Store}}" id="store">{{if .Copy}}Copy and open the App Store{{else}}Get it on the App Store{{end}}</a>{{end}}<a class="btn quiet" href="{{.Web}}">Continue on the web</a>
{{else if eq .Kind "desktop"}}<a class="btn quiet" href="{{.Web}}">Continue on the web</a>
{{else}}<a class="btn quiet" href="{{.Web}}">Open</a>{{end}}</div>
{{if and (eq .Kind "ios") .Copy}}<p class="note">This copies the link, so the app can open this page once it is installed. When the app asks, allow the paste.</p>{{end}}{{if and (eq .Kind "ios") .Banner (not .InApp)}}<p class="note">Already have the app? Tap Open in the banner at the top.</p>{{end}}
{{if .InApp}}{{if .How.Menu}}{{if .Open}}<p class="note">Didn't open? {{.How.Sentence}}</p>{{else if eq .Kind "ios"}}<p class="note" id="have">Have the app? {{.How.Sentence}} Then tap the link again.</p>{{end}}{{else if not .Open}}<p class="note">Links open apps best from your phone's own browser. Tap the menu and choose to open in {{if eq .Kind "ios"}}Safari{{else}}Chrome{{end}}.</p>{{end}}{{end}}
{{if .StoreWatch}}<div class="how" id="stuck" hidden><b>The App Store didn't open inside {{.From}}</b>{{template "pic" .How}}<p>{{.How.Sentence}} Then tap Get it on the App Store there.</p></div>{{end}}
</div>
{{if or .Copy .StoreWatch}}<script>
(function(){var s=document.getElementById("store");if(!s)return;{{if .StoreWatch}}
function watch(){var gone=false;function g(){gone=true}addEventListener("pagehide",g);document.addEventListener("visibilitychange",function(){if(document.hidden)g()});
setTimeout(function(){if(!gone&&!document.hidden){var k=document.getElementById("stuck"),h=document.getElementById("have");k.hidden=false;if(h)h.hidden=true;k.scrollIntoView({block:"nearest"})}},2000)}
s.addEventListener("click",watch);{{end}}{{if .Copy}}
s.addEventListener("click",function(e){var a=this;if(!navigator.clipboard)return;e.preventDefault();navigator.clipboard.writeText({{.Copy}}).catch(function(){}).then(function(){location.href=a.href})});{{end}}
})()
</script>{{end}}
<p class="foot">Goes to {{.Host}} · <a href="/_pl/report?link={{.Short}}">Report this link</a></p>
</article></main></body></html>`))

var _ = template.Must(appTmpl.New("icon").Parse(`{{if .IconURL}}<img class="icon" src="{{.IconURL}}" alt="" width="44" height="44">{{else}}<span class="icon" aria-hidden="true">{{.Icon}}</span>{{end}}`))

// DL-25: the way out of an in-app browser, as a sentence and a small picture of that app's menu
var _ = template.Must(appTmpl.New("how").Parse(`<div class="how"><b>To open it in the app, use {{if eq .Kind "ios"}}Safari{{else}}Chrome{{end}}</b>{{template "pic" .How}}<p>{{.How.Sentence}} Then tap the link again there.</p></div>`))
var _ = template.Must(appTmpl.New("pic").Parse(`<div class="pics{{if eq .Where "bottom" "bottom right"}} bottom{{end}}" aria-hidden="true"><div class="pic{{if eq .Where "bottom" "bottom right"}} bottom{{end}}"><span class="url"></span><span class="menu">{{.Menu}}</span><span class="item">{{.Item}}</span></div></div>`))

func (s *Service) appPage(w http.ResponseWriter, l *Link, a *App, d pageData) {
	// which page this is, for the link doctor's replay (doctor.go) and anyone debugging
	w.Header().Set("X-Link-Page", d.Kind+map[bool]string{true: "/in_app", false: ""}[d.InApp])
	d.Title = first(l.App.Social.Title, l.Title, a.Name)
	d.Description = l.App.Social.Description
	d.Image = l.App.Social.Image
	d.Host = hostOf(l.Destination)
	d.Short = "https://" + l.Domain + "/" + l.Slug
	if d.Kind != "preview" && d.Title != a.Name {
		d.AppName = a.Name
	}
	d.App = first(a.Name, "App")
	if rs := []rune(strings.TrimSpace(d.App)); len(rs) > 0 {
		d.Icon = strings.ToUpper(string(rs[0]))
	}
	d.ShortLabel = l.Domain + "/" + l.Slug
	if a.IconAt != "" {
		d.IconURL = "/_pl/icon/" + a.ID + "?v=" + url.QueryEscape(a.IconAt)
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	appTmpl.Execute(w, d)
}

/* ── the SDK asks what a link is (MP-4) ── */

// resolveForApp answers the app's SDK: GET /api/mobile/v1/link?url=… (an opened link) or ?token=…
// (the install referrer). Only links of the key's own project are answered.
// keyProject: the project of the app's key in X-Clearlook-Key
func (a *API) keyProject(w http.ResponseWriter, r *http.Request) (int64, bool) {
	key := r.Header.Get("X-Clearlook-Key")
	find := a.S.KeyProject
	if find == nil && a.S.Capture != nil {
		find = a.S.Capture.ProjectForKey
	}
	if key == "" || find == nil {
		send(w, 401, problem("invalid_key", "Send the project key in X-Clearlook-Key."))
		return 0, false
	}
	p, err := find(r, key)
	if err != nil || p == 0 {
		send(w, 401, problem("invalid_key", "This project key is unknown or revoked."))
		return 0, false
	}
	return p, true
}

func (a *API) resolveForApp(w http.ResponseWriter, r *http.Request) {
	p, ok := a.keyProject(w, r)
	if !ok {
		return
	}
	var l *Link
	click := ""
	q := r.URL.Query()
	if tok := q.Get("token"); tok != "" {
		v, _ := url.ParseQuery(tok) // the whole referrer string, or just its cl_link value
		if c := v.Get("cl_link"); c != "" {
			tok = c
		}
		id, c, _ := strings.Cut(tok, ".")
		click = c
		l, _ = scanLink(a.db().QueryRowContext(r.Context(), `SELECT `+linkCols+` FROM links WHERE id = ? AND deleted_at IS NULL`, id))
	} else if raw := q.Get("url"); raw != "" {
		u, err := url.Parse(raw)
		if err == nil {
			h := strings.ToLower(u.Hostname())
			if h == a.S.instanceHost() {
				l = a.S.lookup(r.Context(), "", normalise(strings.TrimPrefix(u.Path, "/l")))
			} else {
				l = a.S.lookup(r.Context(), h, normalise(u.Path))
			}
		}
	}
	if l == nil || l.ProjectID != p || l.Status == "paused" {
		send(w, 404, problem("not_found", "That link is not one of this app's links."))
		return
	}
	out := a.linkAnswer(r, l)
	if click != "" {
		out["click_id"] = click
	}
	send(w, 200, out)
}

// linkAnswer: what an app's SDK is told about one of its links
func (a *API) linkAnswer(r *http.Request, l *Link) map[string]any {
	plat := "android"
	if strings.Contains(r.Header.Get("X-Clearlook-Sdk"), "ios/") {
		plat = "ios"
	}
	out := map[string]any{"link_id": l.ID, "url": l.Destination, "path": pathOf(l.Destination), "utm": l.UTM, "campaign": first(l.Campaign, l.UTM["campaign"])}
	// DL-21: someone's invite link; the SDK keeps it for setUserId and qualifyReferral
	if a.isInvite(r.Context(), l.ID) {
		out["invite"] = true
	}
	if l.App != nil {
		mv := l.App.Android.MinVersion
		if plat == "ios" {
			mv = l.App.IOS.MinVersion
		}
		if mv != "" {
			out["min_version"] = mv
		}
	}
	return out
}

func pathOf(dest string) string {
	u, err := url.Parse(dest)
	if err != nil {
		return "/"
	}
	p := u.EscapedPath()
	if p == "" {
		p = "/"
	}
	if u.RawQuery != "" {
		p += "?" + u.RawQuery
	}
	return p
}

/* ── link apps in the project (MP-1) ── */

var (
	packageRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]*(\.[a-zA-Z][a-zA-Z0-9_]*)+$`)
	bundleRe  = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)
	teamRe    = regexp.MustCompile(`^[A-Z0-9]{10}$`)
	storeIDRe = regexp.MustCompile(`^[0-9]{6,12}$`)
	labelRe   = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)
	hexRe     = regexp.MustCompile(`^[0-9A-F]{64}$`)
)

// Fingerprint turns "aa:bb:…", "AABB…" or "AA BB …" into the form Android expects: AA:BB:…
func Fingerprint(s string) (string, bool) {
	h := strings.ToUpper(strings.NewReplacer(":", "", " ", "", "-", "").Replace(strings.TrimSpace(s)))
	if !hexRe.MatchString(h) {
		return "", false
	}
	parts := make([]string, 32)
	for i := range parts {
		parts[i] = h[i*2 : i*2+2]
	}
	return strings.Join(parts, ":"), true
}

type appInput struct {
	Name           *string   `json:"name"`
	Domain         *string   `json:"domain"`
	Subdomain      *string   `json:"subdomain"` // a free name under AppDomain
	AndroidPackage *string   `json:"android_package"`
	AndroidSHA256  *[]string `json:"android_sha256"`
	IOSBundleID    *string   `json:"ios_bundle_id"`
	IOSTeamID      *string   `json:"ios_team_id"`
	IOSAppStoreID  *string   `json:"ios_app_store_id"`
	IOSDeferral    *bool     `json:"ios_deferral"`
}

type fieldError struct{ field, msg string }

func (e *fieldError) Error() string { return e.msg }

// apply checks every field it is given and writes them onto a; a field left out keeps its value
func (in *appInput) apply(a *App) error {
	if in.Name != nil {
		a.Name = strings.TrimSpace(*in.Name)
	}
	if a.Name == "" || len(a.Name) > 80 {
		return &fieldError{"name", "Give the app a name, up to 80 letters."}
	}
	if in.AndroidPackage != nil {
		a.AndroidPackage = strings.TrimSpace(*in.AndroidPackage)
		if a.AndroidPackage != "" && !packageRe.MatchString(a.AndroidPackage) {
			return &fieldError{"android_package", "A package name looks like com.yourcompany.app."}
		}
	}
	if in.AndroidSHA256 != nil {
		a.AndroidSHA256 = []string{}
		seen := map[string]bool{}
		for _, f := range *in.AndroidSHA256 {
			if strings.TrimSpace(f) == "" {
				continue
			}
			n, ok := Fingerprint(f)
			if !ok {
				return &fieldError{"android_sha256", "A SHA-256 fingerprint is 64 letters and numbers, often written in pairs like 14:6D:E9:…"}
			}
			if !seen[n] {
				seen[n] = true
				a.AndroidSHA256 = append(a.AndroidSHA256, n)
			}
		}
		if len(a.AndroidSHA256) > 10 {
			return &fieldError{"android_sha256", "Add at most 10 fingerprints."}
		}
	}
	if in.IOSBundleID != nil {
		a.IOSBundleID = strings.TrimSpace(*in.IOSBundleID)
		if a.IOSBundleID != "" && !bundleRe.MatchString(a.IOSBundleID) {
			return &fieldError{"ios_bundle_id", "A bundle ID looks like com.yourcompany.app."}
		}
	}
	if in.IOSTeamID != nil {
		a.IOSTeamID = strings.ToUpper(strings.TrimSpace(*in.IOSTeamID))
		if a.IOSTeamID != "" && !teamRe.MatchString(a.IOSTeamID) {
			return &fieldError{"ios_team_id", "A Team ID is 10 letters and numbers, like A1B2C3D4E5. It is in your Apple developer account under Membership."}
		}
	}
	if in.IOSAppStoreID != nil {
		a.IOSAppStoreID = strings.TrimPrefix(strings.TrimSpace(*in.IOSAppStoreID), "id")
		if a.IOSAppStoreID != "" && !storeIDRe.MatchString(a.IOSAppStoreID) {
			return &fieldError{"ios_app_store_id", "The App Store ID is the number in your app's store address, after id."}
		}
	}
	if in.IOSDeferral != nil {
		a.IOSDeferral = *in.IOSDeferral
	}
	if a.AndroidPackage != "" && len(a.AndroidSHA256) == 0 {
		return &fieldError{"android_sha256", "Add the app's SHA-256 signing fingerprint, so Android trusts the domain."}
	}
	if len(a.AndroidSHA256) > 0 && a.AndroidPackage == "" {
		return &fieldError{"android_package", "Add the Android package name for these fingerprints."}
	}
	if (a.IOSBundleID == "") != (a.IOSTeamID == "") {
		if a.IOSTeamID == "" {
			return &fieldError{"ios_team_id", "Add the Team ID too. iOS needs both to trust the domain."}
		}
		return &fieldError{"ios_bundle_id", "Add the bundle ID too. iOS needs both to trust the domain."}
	}
	if !a.android() && !a.ios() {
		return &fieldError{"android_package", "Fill in the Android app, the iOS app, or both."}
	}
	return nil
}

var reservedLabels = map[string]bool{"www": true, "app": true, "api": true, "admin": true, "mail": true, "status": true, "docs": true, "link": true, "links": true, "go": true, "help": true}

func (a *API) mountApps(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/link-apps"
	mux.HandleFunc("GET "+p, guard("viewer", a.listApps))
	mux.HandleFunc("POST "+p, guard("admin", a.createApp))
	mux.HandleFunc("PATCH "+p+"/{aid}", guard("admin", a.editApp))
	mux.HandleFunc("DELETE "+p+"/{aid}", guard("admin", a.removeApp))
	mux.HandleFunc("POST "+p+"/{aid}/test", guard("viewer", a.testApp))
	mux.HandleFunc("POST "+p+"/{aid}/live-test", guard("editor", a.startLiveTest))
	mux.HandleFunc("GET "+p+"/{aid}/live-test", guard("viewer", a.liveTest))
	mux.HandleFunc("GET "+p+"/{aid}/health", guard("viewer", a.appHealth))
	mux.HandleFunc("POST "+p+"/{aid}/health", guard("viewer", a.checkAppHealth))
	mux.HandleFunc("GET /api/mobile/v1/link", a.resolveForApp)
	mux.HandleFunc("POST /api/mobile/v1/links", a.shortenForApp)
	mux.HandleFunc("POST /api/mobile/v1/links/resolve-install", a.resolveInstall)
	a.mountAllowed(mux, guard)
	a.mountReferrals(mux, guard)
	a.mountWebhooks(mux, guard)
	a.mountRoutes(mux, guard)
	a.mountRepairs(mux, guard) // DL-42
	a.mountWeek(mux, guard)    // DL-43
	a.mountTests(mux, guard)   // DL-44
	a.mountActions(mux, guard) // DL-45
	a.mountIcons(mux, guard)
	a.mountGuard(mux, guard)
	a.mountDoctor(mux, guard)
	mux.HandleFunc("POST /api/projects/{id}/links/compose", guard("editor", a.composeHTTP))
	mux.HandleFunc("POST /api/projects/{id}/links/preview-draft", guard("editor", a.previewDraftHTTP))
}

func (a *API) appOut(x *App) map[string]any {
	b, _ := json.Marshal(x)
	var m map[string]any
	json.Unmarshal(b, &m)
	files := map[string]string{}
	if x.ios() {
		files["apple"] = "https://" + x.Domain + "/.well-known/apple-app-site-association"
	}
	if x.android() {
		files["android"] = "https://" + x.Domain + "/.well-known/assetlinks.json"
	}
	m["files"] = files
	m["icon"] = ""
	if x.IconAt != "" {
		m["icon"] = "/api/projects/" + strconv.FormatInt(x.ProjectID, 10) + "/link-apps/" + x.ID + "/icon?v=" + url.QueryEscape(x.IconAt)
	}
	return m
}

func (a *API) ownedApp(w http.ResponseWriter, r *http.Request) *App {
	x, err := scanApp(a.db().QueryRowContext(r.Context(), `SELECT `+appCols+` FROM link_apps WHERE id = ? AND deleted_at IS NULL`, r.PathValue("aid")))
	if err != nil || x.ProjectID != pid(r) {
		send(w, 404, problem("not_found", "That app does not exist."))
		return nil
	}
	return x
}

func (a *API) listApps(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db().QueryContext(r.Context(), `SELECT `+appCols+` FROM link_apps WHERE project_id = ? AND deleted_at IS NULL ORDER BY created_at`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Apps could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		if x, err := scanApp(rows); err == nil {
			out = append(out, a.appOut(x))
		}
	}
	domains := []string{}
	if dr, err := a.db().QueryContext(r.Context(), `SELECT hostname FROM link_domains WHERE project_id = ? AND state = 'live' ORDER BY created_at`, pid(r)); err == nil {
		for dr.Next() {
			var h string
			dr.Scan(&h)
			domains = append(domains, h)
		}
		dr.Close()
	}
	// came from Firebase (imported or long links): setup offers iPhone installs that open the link,
	// which Firebase did; it stays the owner's choice (P1)
	var one int
	fromFirebase := a.db().QueryRowContext(r.Context(), `SELECT 1 FROM links WHERE project_id = ? AND app LIKE '%"source":"fdl_%' LIMIT 1`, pid(r)).Scan(&one) == nil
	send(w, 200, map[string]any{"apps": out, "domains": domains, "free_domain": a.S.AppDomain, "from_firebase": fromFirebase})
}

func (a *API) appProblem(w http.ResponseWriter, err error) {
	var fe *fieldError
	if errors.As(err, &fe) {
		send(w, 400, problem("invalid_app", fe.msg, fe.field))
		return
	}
	send(w, 400, problem("invalid_app", err.Error()))
}

// pickDomain: one of the project's live link domains, or a free name under AppDomain (made live
// at once: the server answers for every name under it)
func (a *API) pickDomain(ctx context.Context, p int64, in appInput) (string, error) {
	if in.Subdomain != nil && strings.TrimSpace(*in.Subdomain) != "" {
		if a.S.AppDomain == "" {
			return "", &fieldError{"domain", "This server has no free app-link domain. Add your own domain under Domains."}
		}
		label := strings.ToLower(strings.TrimSpace(*in.Subdomain))
		if !labelRe.MatchString(label) || reservedLabels[label] {
			return "", &fieldError{"subdomain", "Use 1 to 32 small letters, numbers or dashes."}
		}
		h := label + "." + a.S.AppDomain
		var owner int64
		if a.db().QueryRowContext(ctx, `SELECT project_id FROM link_domains WHERE hostname = ?`, h).Scan(&owner) == nil {
			if owner != p {
				return "", &fieldError{"subdomain", h + " is taken. Try another name."}
			}
			return h, nil
		}
		if _, err := a.db().ExecContext(ctx, `INSERT INTO link_domains (hostname, project_id, state, verify_method, verify_token, created_at) VALUES (?, ?, 'live', 'cname', 'managed', ?)`, h, p, iso(now())); err != nil {
			return "", &fieldError{"subdomain", h + " is taken. Try another name."}
		}
		a.S.reloadDomains(ctx)
		return h, nil
	}
	d := ""
	if in.Domain != nil {
		d = strings.ToLower(strings.TrimSpace(*in.Domain))
	}
	if d == "" {
		return "", &fieldError{"domain", "Pick the domain your app's links will use."}
	}
	if !a.domainOK(ctx, p, d) {
		return "", &fieldError{"domain", "That domain is not live on this project yet. Add it under Domains first."}
	}
	return d, nil
}

func (a *API) createApp(w http.ResponseWriter, r *http.Request) {
	var in appInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "The app could not be read."))
		return
	}
	ctx := r.Context()
	var n int
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM link_apps WHERE project_id = ? AND deleted_at IS NULL`, pid(r)).Scan(&n)
	if n >= 20 {
		send(w, 403, problem("quota_reached", "A project can have 20 apps."))
		return
	}
	x := &App{ProjectID: pid(r), AndroidSHA256: []string{}}
	if err := in.apply(x); err != nil {
		a.appProblem(w, err)
		return
	}
	d, err := a.pickDomain(ctx, pid(r), in)
	if err != nil {
		a.appProblem(w, err)
		return
	}
	x.Domain = d
	x.ID = newID("app_")
	fp, _ := json.Marshal(x.AndroidSHA256)
	if _, err := a.db().ExecContext(ctx, `INSERT INTO link_apps (id, project_id, name, domain, android_package, android_sha256, ios_bundle_id, ios_team_id, ios_app_store_id, ios_deferral, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, x.ID, x.ProjectID, x.Name, x.Domain, x.AndroidPackage, string(fp), x.IOSBundleID, x.IOSTeamID, x.IOSAppStoreID, x.IOSDeferral, iso(now()), iso(now())); err != nil {
		send(w, 500, problem("internal", "The app could not be saved."))
		return
	}
	a.S.reloadApps(ctx)
	x, _ = scanApp(a.db().QueryRowContext(ctx, `SELECT `+appCols+` FROM link_apps WHERE id = ?`, x.ID))
	send(w, 201, a.appOut(x))
}

func (a *API) editApp(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	var in appInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "The change could not be read."))
		return
	}
	ctx := r.Context()
	if err := in.apply(x); err != nil {
		a.appProblem(w, err)
		return
	}
	if (in.Domain != nil && strings.ToLower(strings.TrimSpace(*in.Domain)) != x.Domain) || (in.Subdomain != nil && *in.Subdomain != "") {
		d, err := a.pickDomain(ctx, pid(r), in)
		if err != nil {
			a.appProblem(w, err)
			return
		}
		var used int
		a.db().QueryRowContext(ctx, `SELECT count(*) FROM links WHERE deleted_at IS NULL AND json_extract(app, '$.app_id') = ?`, x.ID).Scan(&used)
		if used > 0 && d != x.Domain {
			send(w, 400, problem("invalid_app", "This app already has links on "+x.Domain+". Make a new app for another domain.", "domain"))
			return
		}
		x.Domain = d
	}
	fp, _ := json.Marshal(x.AndroidSHA256)
	a.db().ExecContext(ctx, `UPDATE link_apps SET name = ?, domain = ?, android_package = ?, android_sha256 = ?, ios_bundle_id = ?, ios_team_id = ?, ios_app_store_id = ?, ios_deferral = ?, updated_at = ? WHERE id = ?`,
		x.Name, x.Domain, x.AndroidPackage, string(fp), x.IOSBundleID, x.IOSTeamID, x.IOSAppStoreID, x.IOSDeferral, iso(now()), x.ID)
	a.S.reloadApps(ctx)
	x, _ = scanApp(a.db().QueryRowContext(ctx, `SELECT `+appCols+` FROM link_apps WHERE id = ?`, x.ID))
	send(w, 200, a.appOut(x))
}

// removeApp: its links keep working as plain links to their web page
func (a *API) removeApp(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	a.db().ExecContext(r.Context(), `UPDATE link_apps SET deleted_at = ? WHERE id = ?`, iso(now()), x.ID)
	a.S.reloadApps(r.Context())
	a.S.ForgetAll()
	send(w, 200, map[string]bool{"ok": true})
}

// checkLinkApp validates what a link does for an app; domain is the link's own domain ("" fills
// it in with the app's)
func (a *API) checkLinkApp(ctx context.Context, p int64, domain, dest string, in *LinkApp) (*LinkApp, string, error) {
	if in == nil || strings.TrimSpace(in.AppID) == "" {
		return nil, domain, nil
	}
	x := a.S.appsNow().get(strings.TrimSpace(in.AppID))
	if x == nil || x.ProjectID != p {
		return nil, "", &fieldError{"app", "That app is not in this project."}
	}
	if domain == "" {
		domain = x.Domain
	}
	if domain != x.Domain {
		return nil, "", &fieldError{"domain", "Links for " + x.Name + " live on " + x.Domain + "."}
	}
	// phones only trust the domain over HTTPS: while this server is still getting its certificate,
	// a link would fail on every phone (when HTTPS is done in front of the server, there's no row)
	var tlsState string
	if a.db().QueryRowContext(ctx, `SELECT state FROM tls_status WHERE hostname = ?`, domain).Scan(&tlsState) == nil && tlsState != "ready" {
		msg := domain + " is still getting its HTTPS certificate. Try again in a few minutes."
		if tlsState == "failed" {
			msg = domain + " couldn't get an HTTPS certificate. Check its DNS record under Domains."
		}
		return nil, "", &fieldError{"domain", msg}
	}
	out := &LinkApp{AppID: x.ID, Social: in.Social}
	for _, f := range []struct {
		v     *string
		field string
	}{{&in.Android.Fallback, "android_fallback"}, {&in.IOS.Fallback, "ios_fallback"}, {&in.DesktopFallback, "desktop_fallback"}, {&in.IPadFallback, "ipad_fallback"}, {&in.Social.Image, "social_image"}} {
		v := strings.TrimSpace(*f.v)
		if v == "" {
			continue
		}
		u, err := url.Parse(v)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
			return nil, "", &fieldError{f.field, "Use a full web address starting with https://."}
		}
	}
	out.Android = AppPlatform{Fallback: strings.TrimSpace(in.Android.Fallback), MinVersion: strings.TrimSpace(in.Android.MinVersion)}
	out.IOS = AppPlatform{Fallback: strings.TrimSpace(in.IOS.Fallback), MinVersion: strings.TrimSpace(in.IOS.MinVersion)}
	if sc := strings.ToLower(strings.TrimSpace(in.IOS.Scheme)); sc != "" {
		if !schemeRe.MatchString(sc) || sc == "http" || sc == "https" || sc == "javascript" || sc == "data" {
			return nil, "", &fieldError{"ios_scheme", "Use your app's own URL scheme, like tandem (letters, numbers, + . -)."}
		}
		out.IOS.Scheme = sc
	}
	out.IPadFallback = strings.TrimSpace(in.IPadFallback)
	out.SkipPreview = in.SkipPreview
	for k, v := range in.StoreParams {
		if !contains(storeParams, k) || len(v) > 100 {
			return nil, "", &fieldError{"store_params", "App Store tags are at, ct, mt and pt, each up to 100 characters."}
		}
		if out.StoreParams == nil {
			out.StoreParams = map[string]string{}
		}
		out.StoreParams[k] = strings.TrimSpace(v)
	}
	out.DesktopFallback = strings.TrimSpace(in.DesktopFallback)
	out.DesktopWeb = in.DesktopWeb
	out.Social = Social{Title: clip(in.Social.Title, 120), Description: clip(in.Social.Description, 300), Image: strings.TrimSpace(in.Social.Image)}
	if err := a.S.noCloak(ctx, p, dest, out); err != nil {
		return nil, "", err
	}
	return out, domain, nil
}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
