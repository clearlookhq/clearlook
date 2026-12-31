package links

/* ─────────────────────────────────────────────────────────
 * LINK DOCTOR (Deep Links PRD A7, DL-39)
 *
 * Paste a link and say what happened ("opened the website in Instagram on iPhone"). The doctor
 * reads the device, the app it was tapped in and what went wrong from the words, then:
 *
 *   link      finds the link, also when it is paused, stopped, deleted or mistyped
 *   replay    runs the real resolve path as that phone would ask (nothing is recorded)
 *   files     what this server serves at /.well-known, and what phones get from the internet
 *   app       the app's setup: Team ID, signing keys, store IDs, the scheme, the screens
 *   events    (in the app only) that device's taps on this link, and whether the app reported
 *             opening it, over the last 7 days
 *
 * and says the cause and the fix in plain words. Every finding points at its receipts: the
 * checks, events and files it used. Plain code: no model is asked.
 *
 *   POST /api/projects/{id}/links/doctor   viewer  {link, said}       with the project's events
 *   POST /api/links/doctor                 anyone  {link, said}       the free public page:
 *        no events, no project details, a mistyped name is never matched to another link;
 *        links on other services get their files and redirects checked from outside
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type replayKey struct{}

// replaying: this request is the doctor's replay, so it records nothing
func replaying(ctx context.Context) bool { return ctx.Value(replayKey{}) != nil }

type receipt struct {
	Kind  string `json:"kind"`  // link | replay | file | app | screens | events
	Title string `json:"title"` // what was looked at
	Saw   string `json:"saw"`   // what came back
	OK    bool   `json:"ok"`
}

type finding struct {
	ID       string `json:"id"`
	Cause    string `json:"cause"`
	Fix      string `json:"fix"`
	Sure     bool   `json:"sure"`     // the receipts prove it; false: the likeliest reading
	Expected bool   `json:"expected"` // working as designed (Apple's or the app's rules)
	Receipts []int  `json:"receipts"` // indexes into the diagnosis's receipts
	Where    string `json:"where,omitempty"`
	rank     int
}

type reading struct {
	Device    string `json:"device"`    // iphone | ipad | android | computer | ""
	From      string `json:"from"`      // instagram … | browser | messages | same_site | ""
	FromName  string `json:"from_name"` // Instagram
	Symptom   string `json:"symptom"`   // web | landing | store | home | not_found | warning | preview | qr | ""
	Installed string `json:"installed"` // yes | no | ""
	Summary   string `json:"summary"`   // the reading in words, to check we understood
}

type diagnosis struct {
	Link     string    `json:"link"`
	Said     string    `json:"said"`
	Read     reading   `json:"read"`
	Answer   finding   `json:"answer"`
	Also     []finding `json:"also"`
	Receipts []receipt `json:"receipts"`
	Public   bool      `json:"public"`
	LinkID   string    `json:"link_id,omitempty"`
}

/* ── what they said ── */

var (
	wordsIPhone   = regexp.MustCompile(`\b(iphone|ios|apple phone)\b`)
	wordsIPad     = regexp.MustCompile(`\bipad\b`)
	wordsAndroid  = regexp.MustCompile(`\b(android|pixel|samsung|galaxy|xiaomi|redmi|tecno|infinix|oppo|huawei|motorola)\b`)
	wordsComputer = regexp.MustCompile(`\b(computer|desktop|laptop|mac|macbook|windows|pc|chromebook)\b`)

	wordsNotFound = regexp.MustCompile(`\b(not found|404|does ?n.?t exist|does not exist|no such|dead|broken|error page|page not found)\b`)
	wordsWarning  = regexp.MustCompile(`\b(warning|unsafe|dangerous|blocked|phishing)\b`)
	wordsPreview  = regexp.MustCompile(`\b(preview|thumbnail|link card|card|og image|no image|wrong image|wrong title)\b`)
	wordsQR       = regexp.MustCompile(`\b(qr|qr code)\b`)
	wordsHome     = regexp.MustCompile(`\b(home ?screen|home page of the app|main screen|first screen|start screen|wrong screen|wrong page in the app|not the (right )?(screen|product|page)|opens? the app but|app opened but|just opens? the app)\b`)
	wordsStore    = regexp.MustCompile(`\b(app ?store|play ?store|google play|the store|store page|asked to update|update the app)\b`)
	wordsLanding  = regexp.MustCompile(`\b(open in (the )?app|a page with|landing page|button|your page)\b`)
	wordsWeb      = regexp.MustCompile(`\b(website|web ?site|web ?page|webpage|browser|safari|chrome|the site|our site|in the web|on the web)\b`)

	wordsHasApp = regexp.MustCompile(`\b(has the app|have the app|app (is )?installed|already installed|with the app)\b`)
	wordsNoApp  = regexp.MustCompile(`\b(no app|without the app|do ?n.?t have the app|does ?n.?t have the app|not installed|new user|fresh install|after (installing|install|they installed|downloading)|first (launch|open))\b`)
	wordsSafari = regexp.MustCompile(`\b(safari|chrome|firefox|browser|brave|edge)\b`)
	wordsMsgs   = regexp.MustCompile(`\b(imessage|messages app|sms|text message|whatsapp|email|mail app|notes)\b`)
	wordsSame   = regexp.MustCompile(`\b(from our (web ?site|site|page)|on our (web ?site|site|page)|same (domain|site))\b`)
)

func readSaid(text string) reading {
	t := " " + strings.ToLower(strings.TrimSpace(text)) + " "
	var r reading
	switch {
	case wordsIPad.MatchString(t):
		r.Device = "ipad"
	case wordsIPhone.MatchString(t):
		r.Device = "iphone"
	case wordsAndroid.MatchString(t):
		r.Device = "android"
	case wordsComputer.MatchString(t):
		r.Device = "computer"
	}
	for _, rule := range inAppRules {
		if rule.ID == "webview" {
			continue
		}
		if regexp.MustCompile(`\b`+regexp.QuoteMeta(strings.ToLower(rule.Name))+`\b`).MatchString(t) || rule.ID == "x" && strings.Contains(t, "twitter") {
			r.From, r.FromName = rule.ID, rule.Name
			break
		}
	}
	if r.From == "" {
		switch {
		case strings.Contains(t, "gmail"):
			r.From, r.FromName = "gmail", "Gmail"
		case wordsSame.MatchString(t):
			r.From, r.FromName = "same_site", "a page on the link's own domain"
		case wordsMsgs.MatchString(t):
			r.From, r.FromName = "messages", "a message"
		case wordsSafari.MatchString(t):
			r.From, r.FromName = "browser", "the phone's browser"
		}
	}
	switch {
	case wordsNoApp.MatchString(t):
		r.Installed = "no"
	case wordsHasApp.MatchString(t):
		r.Installed = "yes"
	}
	switch {
	case wordsWarning.MatchString(t):
		r.Symptom = "warning"
	case wordsNotFound.MatchString(t):
		r.Symptom = "not_found"
	case wordsPreview.MatchString(t):
		r.Symptom = "preview"
	case wordsQR.MatchString(t):
		r.Symptom = "qr"
	case wordsHome.MatchString(t):
		r.Symptom = "home"
	case wordsStore.MatchString(t):
		r.Symptom = "store"
	case wordsLanding.MatchString(t):
		r.Symptom = "landing"
	case wordsWeb.MatchString(t):
		r.Symptom = "web"
	}
	r.Summary = r.words()
	return r
}

var deviceWords = map[string]string{"iphone": "an iPhone", "ipad": "an iPad", "android": "an Android phone", "computer": "a computer"}
var symptomWords = map[string]string{"web": "opened the website", "landing": "showed a page instead of the app", "store": "went to the store", "home": "opened the app, but not at the right screen",
	"not_found": "said the link doesn't exist", "warning": "showed a warning", "preview": "showed the wrong preview", "qr": "showed a QR code"}

func (r reading) words() string {
	var b []string
	if r.Device != "" {
		b = append(b, "on "+deviceWords[r.Device])
	}
	if r.FromName != "" {
		b = append(b, "from "+r.FromName)
	}
	switch r.Installed {
	case "yes":
		b = append(b, "with the app installed")
	case "no":
		b = append(b, "without the app")
	}
	s := strings.Join(b, ", ")
	if r.Symptom != "" {
		if s != "" {
			s += ": "
		}
		s += "it " + symptomWords[r.Symptom]
	}
	if s == "" {
		return "Nothing about the phone or what happened. We checked every kind of phone."
	}
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

/* ── the replay ── */

// agents: what each phone and app sends, so the replay takes the same path a tap would
var agents = map[string]string{
	"iphone":            "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1",
	"ipad":              "Mozilla/5.0 (iPad; CPU OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1",
	"android":           "Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36",
	"computer":          "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36",
	"iphone/instagram":  "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 Instagram 357.0.0.25.101",
	"iphone/facebook":   "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 [FBAN/FBIOS;FBAV/490.0.0.38.107]",
	"iphone/tiktok":     "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 musical_ly_37.5.0 BytedanceWebview/d8a21c6",
	"iphone/x":          "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 Twitter for iPhone/10.70",
	"android/instagram": "Mozilla/5.0 (Linux; Android 14; Pixel 8 Build/AP2A; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0.0.0 Mobile Safari/537.36 Instagram 357.0.0.25.101 Android",
	"android/facebook":  "Mozilla/5.0 (Linux; Android 14; Pixel 8 Build/AP2A; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0.0.0 Mobile Safari/537.36 [FB_IAB/FB4A;FBAV/490.0.0.38.107;]",
	"android/tiktok":    "Mozilla/5.0 (Linux; Android 14; Pixel 8 Build/AP2A; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/131.0.0.0 Mobile Safari/537.36 musical_ly_2023705030 BytedanceWebview/d8a21c6",
	"preview":           "WhatsApp/2.24.25.78 A",
}

func agentFor(device, from string) string {
	if from != "" && from != "browser" && from != "messages" && from != "same_site" && from != "gmail" {
		if a, ok := agents[device+"/"+from]; ok {
			return a
		}
		// another app's browser: the generic Android web view, or the iPhone's (no Safari version)
		switch device {
		case "android":
			return strings.Replace(agents["android"], "Pixel 8)", "Pixel 8 Build/AP2A; wv)", 1) + " " + from
		case "iphone", "ipad":
			return strings.Replace(agents[device], "Version/18.1 ", "", 1) + " " + from
		}
	}
	return agents[device]
}

type replayed struct {
	status int
	to     string // Location
	page   string // the page we served: ios | android | desktop | preview, with /in_app
	gone   bool   // not found
}

func (s *Service) replay(ctx context.Context, short, agent string) replayed {
	req := httptest.NewRequest("GET", short, nil).WithContext(context.WithValue(ctx, replayKey{}, true))
	req.Header.Set("User-Agent", agent)
	req.RemoteAddr = "192.0.2.1:1"
	rec := httptest.NewRecorder()
	s.Redirect(http.NotFoundHandler()).ServeHTTP(rec, req)
	out := replayed{status: rec.Code, to: rec.Header().Get("Location"), page: rec.Header().Get("X-Link-Page")}
	out.gone = rec.Code == 404
	return out
}

// said: the replay in words
func (r replayed) said(app string) string {
	to := r.to
	switch {
	case r.gone:
		return "a page saying the link does not exist (404)"
	case strings.HasPrefix(to, "intent://"):
		return "a request to Android to open " + first(app, "the app") + ", and Google Play when it isn't installed"
	case strings.Contains(to, "apps.apple.com"):
		return "the App Store"
	case strings.Contains(to, "play.google.com"):
		return "Google Play"
	case strings.HasPrefix(to, "/_pl/warning"):
		return "the safety warning page"
	case r.status >= 300 && r.status < 400:
		return "the web page " + clip(to, 120)
	}
	switch strings.TrimSuffix(r.page, "/in_app") {
	case "ios":
		if strings.HasSuffix(r.page, "/in_app") {
			return "our page with Open in the app, made for in-app browsers"
		}
		return "our page with the App Store button (the phone shows it only when " + first(app, "the app") + " didn't take the link)"
	case "android":
		return "our page with the way out to Chrome, made for in-app browsers"
	case "desktop":
		return "our page with a QR code to scan with a phone"
	case "preview":
		return "the link's preview card (title, text and picture)"
	}
	return fmt.Sprintf("an answer %d", r.status)
}

/* ── the doctor ── */

type doctor struct {
	a       *API
	r       *http.Request
	public  bool
	project int64
	read    reading
	d       *diagnosis
	link    *Link
	app     *App
	short   string
	host    string
	slug    string
}

func (x *doctor) add(kind, title, saw string, ok bool) int {
	x.d.Receipts = append(x.d.Receipts, receipt{kind, title, saw, ok})
	return len(x.d.Receipts) - 1
}

func (x *doctor) find(rank int, id, cause, fix string, sure, expected bool, rs ...int) {
	for _, f := range x.d.Also {
		if f.ID == id {
			return
		}
	}
	x.d.Also = append(x.d.Also, finding{ID: id, Cause: cause, Fix: fix, Sure: sure, Expected: expected, Receipts: rs, rank: rank})
}

type doctorProblem struct {
	status        int
	code, message string
}

// diagnose runs the doctor. project 0 is the public page.
func (a *API) diagnose(r *http.Request, project int64, linkText, said string) (*diagnosis, *doctorProblem) {
	linkText = strings.TrimSpace(linkText)
	if linkText == "" {
		return nil, &doctorProblem{400, "link_needed", "Paste the link that went wrong, like https://go.yourapp.com/abc."}
	}
	if len(said) > 600 {
		said = said[:600]
	}
	if !strings.Contains(linkText, "://") {
		linkText = "https://" + linkText
	}
	u, err := url.Parse(linkText)
	if err != nil || u.Host == "" {
		return nil, &doctorProblem{400, "invalid_link", "That isn't a link. Paste the whole address, like https://go.yourapp.com/abc."}
	}
	x := &doctor{a: a, r: r, public: project == 0, project: project, read: readSaid(said)}
	x.d = &diagnosis{Link: u.String(), Said: said, Read: x.read, Public: x.public, Receipts: []receipt{}, Also: []finding{}}
	x.host = strings.ToLower(u.Hostname())
	s := a.S
	if x.host == s.instanceHost() && strings.HasPrefix(u.Path, "/l/") {
		x.host, x.slug = "", normalise(strings.TrimPrefix(u.Path, "/l"))
	} else {
		x.slug = normalise(u.Path)
	}
	x.short = u.Scheme + "://" + u.Host + u.EscapedPath()
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()

	if !x.ours(ctx, u) {
		if !x.public {
			return nil, &doctorProblem{404, "not_our_link", x.host + " isn't one of this project's link domains. Paste a link made in this project, or use the free link doctor on clearlook.dev for links made elsewhere."}
		}
		x.outside(ctx, u)
		return x.finish(), nil
	}
	if x.link != nil {
		x.checkApp(ctx)
		x.events(ctx)
		x.rules()
	}
	return x.finish(), nil
}

// ours: the link's domain is served here; reads the link, also paused, stopped or deleted
func (x *doctor) ours(ctx context.Context, u *url.URL) bool {
	s := x.a.S
	db := x.a.db()
	var pid int64
	if x.host != "" {
		s.mu.RLock()
		p, live := s.domains[x.host]
		s.mu.RUnlock()
		if !live {
			var state string
			if db.QueryRowContext(ctx, `SELECT project_id, state FROM link_domains WHERE hostname = ?`, x.host).Scan(&pid, &state) != nil {
				return false
			}
			if !x.public && pid != x.project {
				return false
			}
			rc := x.add("link", "The domain "+x.host, "added to Clearlook, but not live yet ("+state+"): its DNS record isn't pointing here, so phones can't reach it", false)
			x.find(0, "domain_not_live", x.host+" isn't live yet, so no link on it can open: phones never reach Clearlook.",
				"Point the domain at Clearlook with the DNS record shown under Links › Domains, then press Check. It turns live on its own once the record is seen.", true, false, rc)
			return true
		}
		pid = p
	}
	if !x.public && x.host != "" && pid != x.project {
		return false
	}
	if isAuthPath(u.Path) {
		rc := x.add("link", "The path "+u.Path, "a Firebase Auth email link (/__/auth/…), which Clearlook never handles", false)
		x.find(0, "firebase_auth", "This is a Firebase Auth email link. Clearlook never handles those, so sign-in emails keep working through Firebase.",
			"Send auth emails to your Firebase Hosting domain: set ActionCodeSettings.linkDomain (or the hosting URL in the email template) to yourapp.web.app or your own hosting domain, not the link domain.", true, false, rc)
		return true
	}
	if x.slug == "" {
		rc := x.add("link", "The address", "no link name after the domain", false)
		x.find(0, "no_slug", "The address has no link name after the domain, so there is nothing to open.", "Paste the whole link, like https://"+first(x.host, "go.yourapp.com")+"/abc.", true, false, rc)
		return true
	}
	var deleted string
	row := db.QueryRowContext(ctx, `SELECT `+linkCols+`, coalesce(deleted_at, '') FROM links WHERE domain = ? AND slug = ? ORDER BY deleted_at IS NULL DESC, created_at DESC LIMIT 1`, x.host, x.slug)
	l, err := scanLinkPlus(row, &deleted)
	if err != nil {
		rc := x.add("link", "Links named /"+x.slug+" on "+first(x.host, "this server"), "none", false)
		fix := "Check the address for a typo. Links are matched letter for letter, without the case."
		if !x.public {
			if near := x.nearest(ctx); near != "" {
				fix = "Check the address for a typo: this project has /" + near + ", one or two letters away. Links are matched letter for letter."
				x.d.Receipts[rc].Saw = "none; the closest name is /" + near
			}
		}
		x.find(0, "not_found", "No link is called /"+x.slug+" on "+first(x.host, "this server")+", so everyone gets the not-found page.", fix, true, false, rc)
		return true
	}
	if !x.public && l.ProjectID != x.project {
		return false
	}
	x.link = l
	x.d.LinkID = l.ID
	switch {
	case deleted != "":
		rc := x.add("link", "The link /"+x.slug, "deleted on "+day(deleted), false)
		x.find(0, "deleted", "The link was deleted on "+day(deleted)+", so it shows the not-found page. Its name is held for 30 days so nobody else takes it.",
			"Make it again with the same name under Links once you need it; within 30 days only this project can.", true, false, rc)
		x.link = nil
	case l.Status == "paused":
		rc := x.add("link", "The link /"+x.slug, "paused", false)
		x.find(0, "paused", "The link is paused, so everyone gets the not-found page.", "Turn it back on under Links (open the link, then Status).", true, false, rc)
		x.link = nil
	case l.Status == "flagged" && l.FlagReason == "in_review":
		rc := x.add("link", "The link /"+x.slug, "held: its site is being checked", false)
		x.find(0, "in_review", "The link goes to a site this server hasn't seen before, so it is held until the site is checked. Visitors see a \"being checked\" page meanwhile.",
			"Wait: most sites clear in under a minute, and the rest are looked at by a person within a day. Nothing to change.", false, false, rc)
		x.link = nil
	case l.Status == "flagged":
		why := "its page may be unsafe"
		if !x.public && l.FlagReason != "" {
			why = flagWords(l.FlagReason)
		}
		rc := x.add("link", "The link /"+x.slug, "stopped by the safety check: "+why, false)
		x.find(0, "flagged", "The safety check stopped the link ("+why+"), so it shows a warning instead of opening.",
			"Change where the link goes to a safe page, or report a mistake from the link's page under Links.", true, false, rc)
		x.link = nil
	default:
		saw := "live"
		if !x.public {
			saw = "live, goes to " + clip(l.Destination, 120)
		}
		x.add("link", "The link /"+x.slug, saw, true)
		if l.App != nil {
			x.app = x.a.S.appsNow().get(l.App.AppID)
		}
	}
	return true
}

func day(iso string) string {
	if t, err := time.Parse(time.RFC3339Nano, iso); err == nil {
		return t.Format("2 Jan 2006")
	}
	return clip(iso, 10)
}

// plusOne scans a link row with one more column after it
type plusOne struct {
	row   interface{ Scan(...any) error }
	extra *string
}

func (p plusOne) Scan(dest ...any) error { return p.row.Scan(append(dest, p.extra)...) }

func scanLinkPlus(row interface{ Scan(...any) error }, extra *string) (*Link, error) {
	return scanLink(plusOne{row, extra})
}

// nearest: a live link on the same domain one or two letters away (in the app only)
func (x *doctor) nearest(ctx context.Context) string {
	rows, err := x.a.db().QueryContext(ctx, `SELECT slug FROM links WHERE domain = ? AND project_id = ? AND deleted_at IS NULL LIMIT 20000`, x.host, x.project)
	if err != nil {
		return ""
	}
	defer rows.Close()
	best, bd := "", 3
	for rows.Next() {
		var s string
		rows.Scan(&s)
		if d := editDistance(s, x.slug, 3); d < bd {
			best, bd = s, d
		}
	}
	return best
}

func editDistance(a, b string, max int) int {
	if d := len(a) - len(b); d > max || -d > max {
		return max + 1
	}
	prev := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur := make([]int, len(b)+1)
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			c := 1
			if a[i-1] == b[j-1] {
				c = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+c)
		}
		prev = cur
	}
	return prev[len(b)]
}

// checkApp: the replay, the files, the app's setup and the screens
func (x *doctor) checkApp(ctx context.Context) {
	s := x.a.S
	l := x.link
	devices := []string{x.read.Device}
	if x.read.Device == "" {
		devices = []string{"iphone", "android", "computer"}
	}
	if x.read.Symptom == "preview" {
		devices = []string{"preview"}
	}
	appName := ""
	if x.app != nil {
		appName = x.app.Name
	}
	for _, dv := range devices {
		from := x.read.From
		agent := agentFor(dv, from)
		who := map[string]string{"iphone": "an iPhone", "ipad": "an iPad", "android": "an Android phone", "computer": "a computer", "preview": "WhatsApp's preview reader"}[dv]
		if x.read.FromName != "" && from != "browser" && from != "messages" && from != "same_site" && dv != "preview" {
			who = x.read.FromName + " on " + who
		}
		rp := s.replay(ctx, x.short, agent)
		x.add("replay", "Replayed a tap as "+who, "Clearlook answered with "+rp.said(appName), !rp.gone)
	}
	if l.App == nil {
		return
	}
	if x.app == nil {
		rc := x.add("app", "The link's app", "removed from the project", false)
		x.find(1, "app_removed", "The link's app was removed, so the link opens the web page on every phone.", "Add the app again under Links › App links, then set it on the link.", true, false, rc)
		return
	}
	a := x.app
	if x.read.Symptom == "preview" {
		return // a preview is read by the apps' bots; the app's files and setup don't change it
	}
	// setup problems keep a phone from opening the app; they explain the web page or our page,
	// not a store, the wrong screen or a QR code, so there they are listed after the symptom's own
	opens := 1
	if s := x.read.Symptom; s != "" && s != "web" && s != "landing" {
		opens = 6
	} else if f := x.read.From; f != "" && f != "browser" && f != "messages" && f != "same_site" && f != "gmail" {
		opens = 4 // inside another app's browser the app never opens anyway: that is the cause, setup comes next
	}
	// what this server serves, from memory
	for _, f := range []struct{ path, name string }{{"/.well-known/apple-app-site-association", "apple-app-site-association"}, {"/.well-known/assetlinks.json", "assetlinks.json"}} {
		if f.name == "assetlinks.json" && !a.android() || f.name != "assetlinks.json" && !a.ios() {
			continue
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "https://"+a.Domain+f.path, nil)
		s.wellKnown(rec, req, a.Domain)
		has := appleHas(a)
		if f.name == "assetlinks.json" {
			has = assetHas(a)
		}
		ok, why := has(rec.Body.Bytes())
		saw := "lists " + a.Name
		if !ok {
			saw = why
		}
		x.add("file", "What Clearlook serves at "+a.Domain+f.path, saw, ok)
	}
	// what phones get from the internet, and Apple's and Google's copies
	var seen []string
	if !x.public {
		seen = x.a.seenFingerprints(x.r, a)
	}
	checks := s.setupChecks(ctx, a, seen)
	idx := map[string]int{}
	for _, c := range checks {
		saw := c.Detail
		if c.State == "ok" {
			saw = "fine"
		}
		if x.public && c.ID == "android_signing" && c.State == "fail" {
			saw = "installs reported a signing key that isn't listed"
		}
		idx[c.ID] = x.add("file", c.Title, saw, c.State == "ok" || c.State == "tip")
	}
	state := func(id string) string {
		for _, c := range checks {
			if c.ID == id {
				return c.State
			}
		}
		return ""
	}
	detail := func(id string) string {
		for _, c := range checks {
			if c.ID == id {
				return c.Detail
			}
		}
		return ""
	}
	wantIOS := x.read.Device == "iphone" || x.read.Device == "ipad" || x.read.Device == ""
	wantAndroid := x.read.Device == "android" || x.read.Device == ""
	setup := x.add("app", a.Name+"'s setup", x.setupWords(a), true)
	if wantIOS && !a.ios() && x.read.Device != "" {
		x.d.Receipts[setup].OK = false
		x.find(opens, "no_ios_app", a.Name+" has no iOS details (bundle ID and Team ID), so iPhones always get the web page.",
			"Add the bundle ID and Team ID under Links › App links › "+a.Name+". Then the domain's apple-app-site-association lists the app and iPhones open it.", true, false, setup)
	}
	if wantAndroid && !a.android() && x.read.Device != "" {
		x.d.Receipts[setup].OK = false
		x.find(opens, "no_android_app", a.Name+" has no Android details (package and signing key), so Android phones always get the web page.",
			"Add the package name and the SHA-256 signing key under Links › App links › "+a.Name+".", true, false, setup)
	}
	if wantIOS && state("apple_file") == "fail" {
		x.find(opens, "apple_file", "iPhones can't read the domain's apple-app-site-association file, so they never open "+a.Name+" from these links.", detail("apple_file"), true, false, idx["apple_file"])
	}
	if wantAndroid && state("android_file") == "fail" {
		x.find(opens, "android_file", "Android can't read the domain's assetlinks.json, so phones never verify "+a.Name+" for these links.", detail("android_file"), true, false, idx["android_file"])
	}
	if wantAndroid && state("android_signing") == "fail" {
		fix := detail("android_signing")
		if x.public {
			fix = "Add every signing key the app is installed with under Links › App links. If the app comes from Google Play, that's the App signing key in Play Console (Test and release, App integrity), as well as your upload key."
		}
		x.find(opens+1, "android_signing", "Installs of "+a.Name+" are signed with a key that isn't listed, so those phones don't trust the domain and open links in the browser.", fix, true, false, idx["android_signing"], setup)
	}
	if wantIOS && state("apple_cdn") == "wait" {
		x.find(opens+4, "apple_cdn", "Apple's copy of the file doesn't list "+a.Name+" yet. iPhones read Apple's copy, not this server, so links open in Safari until Apple refreshes it.", detail("apple_cdn"), false, false, idx["apple_cdn"])
	}
	if wantAndroid && state("android_google") == "wait" {
		x.find(opens+4, "android_google", "Google's copy of assetlinks.json doesn't show the current keys yet.", detail("android_google"), false, false, idx["android_google"])
	}
	// the screen
	path := pathOf(l.Destination)
	if m, _ := x.a.S.routeMap(ctx, a.ID); m != nil && len(m.Routes) > 0 {
		if u, err := url.Parse(l.Destination); err == nil && !m.Open(u.Path) {
			saw := "no; its screens are " + strings.Join(trimList(m.Paths(), 6), ", ")
			if x.public {
				saw = "no"
			}
			rc := x.add("screens", "Is "+u.Path+" a screen in "+a.Name+"?", saw, false)
			x.find(2, "screen_missing", "The link opens "+u.Path+", which isn't a screen in "+a.Name+". The app opens, but has nowhere to go, so it stays on the home screen.",
				"Point the link at one of the app's screens (open the link under Links, then Destination), or add the screen to the app and save its screens with platform links routes.", true, false, rc)
		} else {
			x.add("screens", "Is "+path+" a screen in "+a.Name+"?", "yes", true)
		}
	}
}

func trimList(xs []string, n int) []string {
	if len(xs) > n {
		return append(append([]string{}, xs[:n]...), fmt.Sprintf("and %d more", len(xs)-n))
	}
	return xs
}

func (x *doctor) setupWords(a *App) string {
	var b []string
	if a.ios() {
		w := "iOS " + a.IOSBundleID
		if x.public {
			w = "iOS set up"
		}
		if a.IOSAppStoreID == "" {
			w += ", no App Store ID"
		}
		if a.IOSDeferral {
			w += ", one-tap install carry-over on"
		} else {
			w += ", one-tap install carry-over off"
		}
		b = append(b, w)
	} else {
		b = append(b, "no iOS app")
	}
	if a.android() {
		w := "Android " + a.AndroidPackage + fmt.Sprintf(" with %d signing key", len(a.AndroidSHA256))
		if len(a.AndroidSHA256) != 1 {
			w += "s"
		}
		if x.public {
			w = "Android set up"
		}
		b = append(b, w)
	} else {
		b = append(b, "no Android app")
	}
	l := x.link
	if l.App.IOS.Scheme == "" {
		b = append(b, "no iOS URL scheme on the link")
	}
	if l.App.Android.MinVersion != "" {
		b = append(b, "Android apps older than "+l.App.Android.MinVersion+" are sent to update")
	}
	if l.App.IOS.MinVersion != "" {
		b = append(b, "iOS apps older than "+l.App.IOS.MinVersion+" are sent to update")
	}
	if l.App.DesktopWeb {
		b = append(b, "computers go straight to the website")
	} else if l.App.DesktopFallback == "" {
		b = append(b, "computers see a QR code")
	}
	return strings.Join(b, "; ")
}

type tapRow struct {
	platform, inApp, to, ref string
	n                        int64
}

// events: that kind of phone's taps on this link over 7 days, and the app's own reports (in the app only)
func (x *doctor) events(ctx context.Context) {
	if x.public || x.a.Events == nil || x.link == nil {
		return
	}
	l := x.link
	since := now().Add(-7 * 24 * time.Hour)
	rows := x.a.qc(ctx, `SELECT coalesce(json_extract_string(properties, '$."$link_platform"'), '') AS platform, coalesce(json_extract_string(properties, '$."$link_in_app"'), '') AS in_app,
		coalesce(json_extract_string(properties, '$."$link_to"'), '') AS to_, coalesce(referrer_domain, '') AS ref, `+tapCount+` AS n
		FROM events WHERE project_id = ? AND event = '$link_click' AND timestamp >= ? AND NOT is_bot AND `+linkIDExpr+` = ? GROUP BY 1, 2, 3, 4 ORDER BY n DESC LIMIT 50`,
		uint64(l.ProjectID), since, l.ID)
	var taps []tapRow
	var total int64
	plat := map[string]string{"iphone": "ios", "ipad": "ios", "android": "android", "computer": "desktop"}[x.read.Device]
	for _, row := range rows {
		t := tapRow{fmt.Sprint(row["platform"]), fmt.Sprint(row["in_app"]), fmt.Sprint(row["to_"]), fmt.Sprint(row["ref"]), num(row["n"])}
		if plat != "" && t.platform != plat {
			continue
		}
		taps = append(taps, t)
		total += t.n
	}
	kind := "taps"
	if plat != "" {
		kind = map[string]string{"ios": "iPhone taps", "android": "Android taps", "desktop": "taps from computers"}[plat]
	}
	if total == 0 {
		x.add("events", kind+" on this link, last 7 days", "none: no such tap reached Clearlook (when the app takes a link, the server never sees the tap)", true)
	} else {
		var parts []string
		by := map[string]int64{}
		for _, t := range taps {
			k := map[string]string{"landing": "our page", "app_or_store": "the app or the store", "web": "the web page", "qr": "the QR page", "desktop": "the computer page", "preview": "previews"}[t.to]
			if k == "" {
				k = first(t.to, "the web page")
			}
			if t.inApp != "" {
				k += " in " + first(inAppName(t.inApp), t.inApp)
			}
			by[k] += t.n
		}
		for k, n := range by {
			parts = append(parts, fmt.Sprintf("%d to %s", n, k))
		}
		sort.Strings(parts)
		x.add("events", kind+" on this link, last 7 days", fmt.Sprintf("%d: %s", total, strings.Join(parts, ", ")), true)
	}
	// a tap from a page on the link's own domain: Apple ignores those
	if plat == "ios" || plat == "" {
		var same int64
		for _, t := range taps {
			if t.platform == "ios" && t.ref != "" && (t.ref == l.Domain || strings.HasSuffix(l.Domain, "."+t.ref)) {
				same += t.n
			}
		}
		if same > 0 {
			rc := x.add("events", "iPhone taps that came from "+l.Domain+" itself", fmt.Sprint(same), false)
			x.find(2, "same_domain", "These taps came from a page on "+l.Domain+" itself. iOS never opens an app from a link to the same domain as the page it's on, so Safari loads it.",
				"Link to it from another domain (your website, not the link domain), or add the app's URL scheme to the link so our page's Open button opens the app.", true, true, rc)
		}
	}
	// what the app said: opens through a link ($deep_link) and first opens after an install ($install)
	if x.app != nil {
		since30 := now().AddDate(0, 0, -30)
		rs := x.a.qc(ctx, `SELECT count(*) FILTER (WHERE event = '$deep_link' AND `+linkIDExpr+` = ?) AS this_link,
			count(*) FILTER (WHERE event = '$deep_link') AS any_link, count(*) FILTER (WHERE event = '$install' AND coalesce(`+linkIDExpr+`, '') <> '') AS installs
			FROM events WHERE project_id = ? AND timestamp >= ? AND event IN ('$deep_link', '$install')`, l.ID, uint64(l.ProjectID), since30)
		var this, any, inst int64
		if len(rs) > 0 {
			this, any, inst = num(rs[0]["this_link"]), num(rs[0]["any_link"]), num(rs[0]["installs"])
		}
		saw := fmt.Sprintf("%d opens of this link, %d opens of any link, %d first opens after an install from a link", this, any, inst)
		rc := x.add("events", x.app.Name+" reporting opens through links, last 30 days", saw, any > 0)
		if any == 0 && (x.read.Symptom == "home" || x.read.Symptom == "") {
			x.find(3, "sdk_not_reading", x.app.Name+" hasn't reported opening any link in 30 days, so the SDK probably isn't reading links (or isn't in this build).",
				"Call getInitialLink() when the app starts and listen to onLink, then open link.path. Run platform links test in the app's folder to check, or see the setup steps under Links › App links.", false, false, rc)
		}
	}
}

// rules: what the symptom and the device mean, given what the receipts showed
func (x *doctor) rules() {
	l, a, rd := x.link, x.app, x.read
	last := func(kind string) int {
		for i := len(x.d.Receipts) - 1; i >= 0; i-- {
			if x.d.Receipts[i].Kind == kind {
				return i
			}
		}
		return 0
	}
	replay := last("replay")
	setup := last("app")
	if l.App == nil {
		rc := x.add("app", "Does the link open an app?", "no, it's a plain short link", rd.Symptom != "web" && rd.Symptom != "landing" && rd.Symptom != "store" && rd.Symptom != "home")
		if rd.Symptom == "web" || rd.Symptom == "home" || rd.Symptom == "" {
			x.find(1, "plain_link", "This is a plain short link, not an app link, so it always opens the web page.",
				"Make an app link instead (Links › App links › Make a link), or open this link and pick the app under Opens in.", true, false, rc, replay)
		}
	}
	if a == nil {
		if rd.Symptom == "preview" {
			x.previewRule(replay)
		}
		return
	}
	inApp := rd.From != "" && rd.From != "browser" && rd.From != "messages" && rd.From != "same_site" && rd.From != "gmail"
	ios := rd.Device == "iphone" || rd.Device == "ipad"
	switch {
	case rd.Symptom == "preview":
		x.previewRule(replay)
	case rd.Device == "computer" && (rd.Symptom == "qr" || rd.Symptom == "landing" || rd.Symptom == ""):
		x.find(4, "desktop_qr", "On a computer an app link shows a QR code to scan with a phone, because there's no app to open there. That's how it's set up.",
			"To send computers straight to the website instead, open the link and set On computers to Go straight to the website.", true, true, replay, setup)
	case ios && inApp && (rd.Symptom == "web" || rd.Symptom == "landing" || rd.Symptom == "store" || rd.Symptom == ""):
		fix := "People tap Open in the app on that page, which opens " + a.Name + "."
		if l.App.IOS.Scheme == "" {
			fix = "Add the app's URL scheme to the link (open it, then iPhone › URL scheme), so the page has an Open in the app button. Without it, people can only open the link in Safari from the menu, and Safari then opens the app."
		}
		x.find(3, "in_app_browser_ios", rd.FromName+" opens links in its own browser, and iOS never lets an app open from there. Clearlook shows its page for that case.", fix, true, true, replay, setup)
	case rd.Device == "android" && inApp && (rd.Symptom == "web" || rd.Symptom == "landing" || rd.Symptom == ""):
		rule := inAppRule{}
		for _, r := range inAppRules {
			if r.ID == rd.From {
				rule = r
			}
		}
		fix := "On that page, Open in the app opens " + a.Name + " straight away."
		if !rule.intentOK {
			fix = rd.FromName + " blocks apps from opening there, so the page shows how to open the link in Chrome (the menu, then Open in Chrome), where " + a.Name + " opens."
		}
		x.find(3, "in_app_browser_android", rd.FromName+" opens links in its own browser, which doesn't hand links to apps the usual way. Clearlook shows its page for that case.", fix, true, true, replay, setup)
	case ios && rd.Symptom == "home" && rd.Installed == "no":
		if !a.IOSDeferral {
			x.find(3, "ios_deferral_off", "On iPhone, an app installed from a link opens at its home screen. Apple doesn't let anyone match a phone to an earlier tap, and the one-tap carry-over is off for "+a.Name+".",
				"Turn on Open the link after an install under Links › App links › "+a.Name+". Our page's App Store button then copies the link, and the app opens it on its first launch.", true, true, setup)
		} else {
			x.find(3, "ios_deferral_tap", "The one-tap carry-over is on, but it only works when the person taps the App Store button on our page (that copies the link). Going to the App Store any other way, or the app not reading the copy, opens the home screen.",
				"Make sure the app calls getInitialLink() on its first launch, and that people reach the store through our page.", false, true, setup)
		}
	case rd.Device == "android" && rd.Symptom == "home" && rd.Installed == "no":
		x.find(3, "android_referrer", "An Android app installed from the link reads the link from Google Play's install referrer on its first launch. If it opened the home screen, the referrer wasn't read: the app wasn't installed from Google Play (a test build or another store), or the SDK started after the first screen.",
			"Install through Google Play to test, and call getInitialLink() once at start (it waits up to six seconds for the referrer).", false, false, setup)
	case rd.Symptom == "home":
		x.find(4, "handler", a.Name+" opened, so the links themselves work. The app didn't go on to "+pathOf(l.Destination)+".",
			"In the app, open link.path from getInitialLink() and onLink in your router. Run platform links test in the app's folder to see what the app receives.", false, false, setup)
	case rd.Symptom == "store" && rd.Installed == "yes":
		if rd.Device == "android" && l.App.Android.MinVersion != "" {
			x.find(2, "min_version", "The link sends Android apps older than version "+l.App.Android.MinVersion+" to Google Play to update. If the phone's app is older, the store opens even though the app is installed.",
				"Update the app on that phone, or lower the link's minimum version (open the link, then Android › Minimum version).", false, false, setup)
		} else if ios && l.App.IOS.MinVersion != "" {
			x.find(2, "min_version", "The link sends iOS apps older than version "+l.App.IOS.MinVersion+" to the App Store to update. If the phone's app is older, the store opens even though the app is installed.",
				"Update the app on that phone, or lower the link's minimum version (open the link, then iPhone › Minimum version).", false, false, setup)
		} else {
			x.verifyRule(ios, setup)
		}
	case (rd.Symptom == "web" || rd.Symptom == "landing") && (rd.Device == "android" || ios):
		x.verifyRule(ios, setup)
	}
}

// verifyRule: the files are fine but the phone didn't hand the link to the app
func (x *doctor) verifyRule(ios bool, setup int) {
	a := x.app
	if ios {
		if x.read.From == "same_site" {
			x.find(2, "same_domain", "The tap was on a page of "+a.Domain+" itself. iOS never opens an app from a link to the same domain as the page it's on.",
				"Link to it from another domain, or add the app's URL scheme to the link so our page's Open button opens the app.", true, true, setup)
			return
		}
		x.find(4, "ios_not_claimed", "The files are right, so the iPhone itself didn't hand the link to "+a.Name+". Usually that phone once chose to open the domain in Safari (iOS remembers), or the app build doesn't have applinks:"+a.Domain+" in its Associated Domains, or the app isn't installed.",
			"On the phone, long-press the link and choose Open in "+a.Name+": iOS then opens the app again. Check the build's Associated Domains has applinks:"+a.Domain+" (platform links test checks it), and on a test phone use Settings › Developer › Universal Links › Diagnostics.", false, false, setup)
		return
	}
	x.find(4, "android_not_verified", "The files are right, so that phone hasn't verified "+a.Domain+" for "+a.Name+". It happens when the app build's intent filter lacks android:autoVerify=\"true\" or the domain, or the phone checked before the file was right.",
		"Ask the phone to check again: adb shell pm verify-app-links --re-verify "+a.AndroidPackage+", then adb shell pm get-app-links "+a.AndroidPackage+" should say verified. platform links test checks the build's intent filter.", false, false, setup)
}

func (x *doctor) previewRule(replay int) {
	l := x.link
	title, desc, img := l.Title, "", ""
	if l.App != nil {
		title, desc, img = first(l.App.Social.Title, l.Title), l.App.Social.Description, l.App.Social.Image
	}
	switch {
	case title == "" && img == "":
		rc := x.add("link", "The link's preview", "no title, text or picture", false)
		x.find(2, "no_preview", "The link has no preview of its own, so apps show a bare address (or the app's name).",
			"Open the link and fill in the preview, or press Fill from the page to copy the title, text and picture from its web page.", true, false, rc, replay)
	case img == "":
		rc := x.add("link", "The link's preview", "a title, no picture", false)
		x.find(3, "no_preview_image", "The preview has no picture, so apps show a small text card.", "Add a picture to the link's preview (1200 by 630 works everywhere).", true, false, rc, replay)
	case strings.HasPrefix(img, "http://"):
		rc := x.add("link", "The preview picture", clip(img, 100), false)
		x.find(2, "preview_http", "The preview picture is on http://, which WhatsApp, iMessage and others refuse to load.", "Use an https:// address for the picture.", true, false, rc, replay)
	default:
		rc := x.add("link", "The link's preview", "title "+clip(title, 60)+", with a picture", true)
		_ = desc
		x.find(5, "preview_cached", "The preview is set. Apps keep a preview they read before (WhatsApp, X and LinkedIn for days), so an old one can show after you change it.",
			"Send the link in a new chat to see the new card. For LinkedIn, paste it into their Post Inspector; for Facebook, the Sharing Debugger.", false, true, rc, replay)
	}
}

// finish orders the findings: proved first, then by how directly they explain the symptom
func (x *doctor) finish() *diagnosis {
	d := x.d
	sort.SliceStable(d.Also, func(i, j int) bool {
		if d.Also[i].rank != d.Also[j].rank {
			return d.Also[i].rank < d.Also[j].rank
		}
		return d.Also[i].Sure && !d.Also[j].Sure
	})
	if len(d.Also) == 0 {
		rs := []int{}
		for i := range d.Receipts {
			rs = append(rs, i)
		}
		d.Answer = finding{ID: "works", Cause: "We found nothing wrong: the link is live and Clearlook answers it as set up.", Fix: "Tell us more about the phone and what it showed, and check again. If the app didn't open, try the link from Notes or Messages instead of a social app.", Receipts: rs}
		return d
	}
	d.Answer = d.Also[0]
	d.Also = d.Also[1:]
	return d
}

/* ── links made elsewhere (the public page) ── */

// fdlEnd: Google's FAQ (updated 14 Dec 2026) gives 11 January 2027
var fdlEnd = time.Date(2027, 1, 11, 0, 0, 0, 0, time.UTC)

var fdlRe = regexp.MustCompile(`(^|\.)page\.link$|(^|\.)app\.goo\.gl$`)

func (x *doctor) outside(ctx context.Context, u *url.URL) {
	h := x.host
	if fdlRe.MatchString(h) {
		rp, code := x.followOutside(ctx, u)
		rr := x.add("replay", "Followed the link as an iPhone", rp, code > 0 && code < 400)
		if now().Before(fdlEnd) && code >= 400 {
			x.find(0, "fdl_unknown", "Firebase answers "+fmt.Sprint(code)+" for this link today, so it doesn't exist in that Firebase project: the name is mistyped, or the link was deleted.",
				"Check the address against the links in the Firebase console. When you move to Clearlook, import Google's export so every link that still exists keeps its name.", true, false, rr)
		}
		if now().Before(fdlEnd) {
			rc := x.add("link", "The domain "+h, "a Firebase Dynamic Links domain; Google's FAQ (updated 14 Dec 2026) says the service shuts down on 11 January 2027", false)
			x.find(0, "fdl_shutdown", "This is a Firebase Dynamic Links link. Google shuts the service down on 11 January 2027: after that every "+h+" link returns 404 and the domain is deleted.",
				"Move the links to your own domain before then: export them from Firebase and import them into Clearlook (Links › App links › Firebase). The short names stay the same, and the Clearlook SDKs read them like Firebase's did.", true, false, rc, rr)
		} else {
			rc := x.add("link", "The domain "+h, "a Firebase Dynamic Links domain; Google shut the service down on 11 January 2027", false)
			x.find(0, "fdl_shutdown", "Firebase Dynamic Links shut down on 11 January 2027, so every "+h+" link now returns 404.",
				"Make the links again on your own domain: import Google's export into Clearlook (Links › App links › Firebase) with the same short names, and update the app to a Clearlook SDK.", true, false, rc, rr)
		}
		return
	}
	s := x.a.S
	fetch := func(path string) fetched {
		return s.fetch(ctx, "https://"+h+path)
	}
	rp, code := x.followOutside(ctx, u)
	x.add("replay", "Followed the link as an iPhone", rp, code > 0 && code < 400)
	app := fetch("/.well-known/apple-app-site-association")
	appOK := app.err == nil && app.status == 200
	sawA := "answered " + fmt.Sprint(app.status)
	if app.err != nil {
		sawA = "unreachable"
	} else if appOK {
		var aasa struct {
			Applinks struct {
				Details []json.RawMessage `json:"details"`
			} `json:"applinks"`
		}
		if json.Unmarshal(app.body, &aasa) != nil || len(aasa.Applinks.Details) == 0 {
			appOK, sawA = false, "not a file iOS can use (no applinks details)"
		} else {
			sawA = fmt.Sprintf("lists %d app entries", len(aasa.Applinks.Details))
		}
	}
	ra := x.add("file", "https://"+h+"/.well-known/apple-app-site-association", sawA, appOK)
	al := fetch("/.well-known/assetlinks.json")
	alOK := al.err == nil && al.status == 200 && json.Valid(al.body) && strings.Contains(string(al.body), "android_app")
	sawB := "answered " + fmt.Sprint(al.status)
	if al.err != nil {
		sawB = "unreachable"
	} else if alOK {
		sawB = "lists an Android app"
	}
	rb := x.add("file", "https://"+h+"/.well-known/assetlinks.json", sawB, alOK)
	if !appOK {
		x.find(1, "outside_apple_file", h+" doesn't serve an apple-app-site-association file iPhones can use, so links on it never open an iPhone app.",
			"Serve the file at /.well-known/apple-app-site-association as JSON, without a redirect. Clearlook serves it for you from memory when the domain points at Clearlook.", true, false, ra)
	}
	if !alOK {
		x.find(1, "outside_android_file", h+" doesn't serve an assetlinks.json listing an Android app, so links on it never open an Android app.",
			"Serve the file at /.well-known/assetlinks.json with the app's package and SHA-256 signing keys. Clearlook serves it for you when the domain points at Clearlook.", true, false, rb)
	}
	if appOK && alOK {
		x.find(4, "outside_files_ok", "Both files are served, so the domain is set up for apps. What happens after a tap depends on the service that made the link.",
			"Move the links to Clearlook to get the full check, with the replay and each phone's taps.", false, false, ra, rb)
	}
}

// followOutside: the redirects an iPhone would follow, at most 5, through the guarded client, and
// what the link's own server answered
func (x *doctor) followOutside(ctx context.Context, u *url.URL) (string, int) {
	s := x.a.S
	cur := u.String()
	var hops []string
	last := 0
	for i := 0; i < 5; i++ {
		req, _ := http.NewRequestWithContext(ctx, "GET", cur, nil)
		req.Header.Set("User-Agent", agents["iphone"])
		res, err := s.checkClient().Do(req)
		if err != nil {
			hops = append(hops, "couldn't reach "+hostOf(cur))
			break
		}
		io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
		res.Body.Close()
		if i == 0 {
			last = res.StatusCode // the link's own server; where it sends people is another matter
		}
		loc := res.Header.Get("Location")
		if res.StatusCode < 300 || res.StatusCode >= 400 || loc == "" {
			hops = append(hops, fmt.Sprintf("%s answered %d", hostOf(cur), res.StatusCode))
			break
		}
		next, err := url.Parse(loc)
		if err != nil {
			break
		}
		cur = req.URL.ResolveReference(next).String()
		hops = append(hops, "sent on to "+clip(cur, 100))
	}
	return strings.Join(hops, ", then "), last
}

/* ── the addresses ── */

func (a *API) mountDoctor(mux *http.ServeMux, guard Guard) {
	mux.HandleFunc("POST /api/projects/{id}/links/doctor", guard("viewer", a.doctorHTTP))
	mux.HandleFunc("OPTIONS /api/links/doctor", a.doctorPreflight)
	mux.HandleFunc("POST /api/links/doctor", a.publicDoctor)
}

func readDoctorBody(r *http.Request) (string, string, bool) {
	var in struct {
		Link string `json:"link"`
		Said string `json:"said"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in) != nil {
		return "", "", false
	}
	return in.Link, in.Said, true
}

func (a *API) doctorHTTP(w http.ResponseWriter, r *http.Request) {
	link, said, ok := readDoctorBody(r)
	if !ok {
		send(w, 400, problem("invalid_body", "Send {link, said}: the link and what happened, like \"opened the website in Instagram on iPhone\"."))
		return
	}
	d, p := a.diagnose(r, pid(r), link, said)
	if p != nil {
		send(w, p.status, problem(p.code, p.message, "link"))
		return
	}
	send(w, 200, d)
}

func (a *API) doctorPreflight(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "POST")
	w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
	w.Header().Set("Access-Control-Max-Age", "86400")
	w.WriteHeader(204)
}

// publicDoctor: the free page on clearlook.dev. Limited per network and for everyone together;
// it reads no events and shows nothing only the project should see.
func (a *API) publicDoctor(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if !a.S.doctorAllow(clientIP(r), now()) {
		send(w, 429, problem("too_many", "That's a lot of checks in a short time. Try again in an hour."))
		return
	}
	link, said, ok := readDoctorBody(r)
	if !ok {
		send(w, 400, problem("invalid_body", "Send {link, said}: the link and what happened."))
		return
	}
	d, p := a.diagnose(r, 0, link, said)
	if p != nil {
		send(w, p.status, problem(p.code, p.message, "link"))
		return
	}
	send(w, 200, d)
}

var doctorLimit struct {
	sync.Mutex
	hits map[string]int
	hour time.Time
	all  int
}

// doctorAllow: 30 an hour from one network, 2,000 an hour for everyone
func (s *Service) doctorAllow(ip string, t time.Time) bool {
	d := &doctorLimit
	d.Lock()
	defer d.Unlock()
	if d.hits == nil || t.Sub(d.hour) > time.Hour {
		d.hits, d.hour, d.all = map[string]int{}, t, 0
	}
	key := ip
	if i := strings.LastIndex(ip, "."); i > 0 && strings.Count(ip, ".") == 3 {
		key = ip[:i] // the /24
	} else if parts := strings.Split(ip, ":"); len(parts) > 4 {
		key = strings.Join(parts[:4], ":") // the /64
	}
	if d.hits[key] >= 30 || d.all >= 2000 {
		return false
	}
	d.hits[key]++
	d.all++
	return true
}
