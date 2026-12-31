package links

/* ─────────────────────────────────────────────────────────
 * LINKS IN PLAIN WORDS (Deep Links PRD A3, DL-37)
 *
 * "Invite link for Black Friday to the sale screen, with a QR and a WhatsApp message" becomes a
 * draft: the app, the screen from its route map (DL-36) with its parameters filled in, the
 * campaign, the channel's UTM template, a name, a title, the share text, and whether a QR code
 * and WhatsApp were asked for. Nothing is made here: the draft's `create` body goes to the
 * normal POST /links, so every check (safety, route map, quota) still runs.
 *
 * Plain rules, no AI and no key: every reading is listed with the words it came from, and
 * anything missing comes back as one question that names the choices.
 *
 *   POST /api/projects/{id}/links/compose   editor   {text, app_id?}  → draft
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode"

	"github.com/clearlookhq/clearlook/internal/routemap"
)

// Reading is one thing the words were read as, and the words it came from.
type Reading struct {
	What  string `json:"what"`
	Value string `json:"value"`
	From  string `json:"from,omitempty"`
}

// Draft is a link read from plain words, ready for POST /links when Ready.
type Draft struct {
	Ready       bool              `json:"ready"`
	Question    string            `json:"question,omitempty"` // what to add when not ready
	Missing     string            `json:"missing,omitempty"`  // app | screen | website | value | page
	Choices     []string          `json:"choices,omitempty"`
	Reading     []Reading         `json:"reading"`
	AppID       string            `json:"app_id,omitempty"`
	AppName     string            `json:"app_name,omitempty"`
	Domain      string            `json:"domain,omitempty"`  // an app link lives on the app's own link domain
	Screen      string            `json:"screen,omitempty"`  // the route pattern, /sale/:campaign
	Checked     bool              `json:"checked,omitempty"` // the screen came from the app's route map
	Destination string            `json:"destination,omitempty"`
	Title       string            `json:"title,omitempty"`
	Campaign    string            `json:"campaign,omitempty"`
	Slug        string            `json:"slug,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Template    string            `json:"template,omitempty"`
	QR          bool              `json:"qr"`
	WhatsApp    bool              `json:"whatsapp"`
	ShareText   string            `json:"share_text,omitempty"`
	To          string            `json:"to,omitempty"` // a WhatsApp number, digits
	Create      map[string]any    `json:"create,omitempty"`
	UTM         map[string]string `json:"utm,omitempty"`
}

// composeCtx is what the reader knows about the project
type composeCtx struct {
	apps []*App
	maps map[string]*routemap.Map
	base map[string]string // app id → scheme://host of its links' pages
}

var (
	quoteRe    = regexp.MustCompile(`"([^"]{1,500})"|“([^”]{1,500})”|'([^']{2,500})'`)
	urlRe      = regexp.MustCompile(`https?://[^\s"'<>]+`)
	pathRe     = regexp.MustCompile(`(?:^|[\s(])(/[A-Za-z0-9_\-./:]*)`)
	siteRe     = regexp.MustCompile(`\b(?:on|at|from|site|website)\s+((?:[a-z0-9](?:[a-z0-9-]*[a-z0-9])?\.)+[a-z]{2,})\b`)
	forCapsRe  = regexp.MustCompile(`\bfor\s+(?:the\s+|our\s+|a\s+)?((?:[A-Z0-9][\w'’&]*)(?:\s+(?:[A-Z0-9][\w'’&]*|of|and|&))*)`)
	campaignRe = regexp.MustCompile(`(?i)\b((?:[a-z0-9'’]+\s+){1,3})(?:campaign|promo|promotion)\b`)
	nameRe     = regexp.MustCompile(`(?i)\b(?:slug|short name|ending in|ends in|ending with|named|call it|name it)\s+["'“/]?([a-z0-9][a-z0-9-]{1,60})`)
	titleRe    = regexp.MustCompile(`(?i)\b(?:called|titled|title|title it)\s*:?\s*$`)
	messageRe  = regexp.MustCompile(`(?i)\b(?:saying|says|message|text|reads|reading|that says|with the words)\s*:?\s*$`)
	tagRe      = regexp.MustCompile(`(?i)\btag(?:ged)?(?:\s+it)?(?:\s+(?:as|with))?\s+([a-z0-9][\w-]*(?:\s*(?:,|and)\s*[a-z0-9][\w-]*)*)`)
	waToRe     = regexp.MustCompile(`(?i)\bto\s+(\+?\d[\d\s-]{7,18}\d)`)
	wordRe     = regexp.MustCompile(`[A-Za-z0-9][A-Za-z0-9'’-]*`)
)

var events = []string{"black friday", "cyber monday", "christmas", "easter", "ramadan", "eid", "valentine's day", "valentines day", "mother's day", "mothers day",
	"father's day", "fathers day", "new year", "halloween", "diwali", "back to school", "boxing day", "singles day", "independence day", "summer sale", "winter sale"}

// channels: words → the UTM template (api.go templates) and how to say it
var channels = []struct {
	words    []string
	template string
	name     string
}{
	{[]string{"instagram story", "ig story", "story sticker"}, "instagram_story", "Instagram story"},
	{[]string{"instagram", "insta", "ig"}, "instagram", "Instagram"},
	{[]string{"tiktok", "tik tok"}, "tiktok", "TikTok"},
	{[]string{"facebook ad", "meta ad", "fb ad"}, "facebook_ad", "Facebook ad"},
	{[]string{"facebook", "fb"}, "facebook_ad", "Facebook"},
	{[]string{"twitter", "on x", "x post", "tweet"}, "x", "X"},
	{[]string{"linkedin"}, "linkedin", "LinkedIn"},
	{[]string{"youtube"}, "youtube", "YouTube"},
	{[]string{"google ads", "google ad", "adwords"}, "google_ads", "Google Ads"},
	{[]string{"newsletter", "email", "mailing", "e-mail"}, "newsletter", "the newsletter"},
	{[]string{"podcast"}, "podcast", "the podcast"},
	{[]string{"telegram"}, "telegram", "Telegram"},
	{[]string{"whatsapp status"}, "whatsapp", "WhatsApp status"},
	{[]string{"whatsapp group", "whatsapp broadcast", "whatsapp message", "whatsapp", "wa message"}, "whatsapp_broadcast", "WhatsApp"},
	{[]string{"flyer", "poster", "leaflet", "billboard", "print", "printed", "packaging", "sticker", "menu", "receipt", "business card"}, "flyer", "print"},
}

// words that never name a screen or fill a value
var filler = set("a", "an", "the", "to", "for", "with", "and", "or", "on", "in", "of", "at", "by", "from", "into", "that", "this", "which", "it", "its", "my", "our", "your", "their",
	"link", "links", "url", "short", "deep", "screen", "screens", "page", "pages", "tab", "view", "open", "opens", "opening", "goes", "go", "going", "send", "sends", "take", "takes", "app",
	"make", "create", "new", "please", "me", "us", "i", "we", "need", "want", "get", "give", "qr", "code", "whatsapp", "message", "plus", "also", "people", "users", "customers",
	"is", "be", "are", "so", "can", "will", "should", "id", "number", "no", "item", "share", "sharing", "post", "bio", "ad", "ads", "campaign", "promo", "invite", "referral", "about")

func set(xs ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range xs {
		m[x] = true
	}
	return m
}

func singular(w string) string {
	switch {
	case len(w) > 4 && strings.HasSuffix(w, "ies"):
		return w[:len(w)-3] + "y"
	case len(w) > 3 && strings.HasSuffix(w, "ss"):
		return w
	case len(w) > 3 && strings.HasSuffix(w, "s"):
		return w[:len(w)-1]
	}
	return w
}

type word struct {
	low, orig string
}

func words(s string) []word {
	var out []word
	for _, w := range wordRe.FindAllString(s, -1) {
		out = append(out, word{strings.ToLower(strings.Trim(w, "'’-")), w})
	}
	return out
}

func kebab(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case r == '\'' || r == '’':
		default:
			if !dash && b.Len() > 0 {
				b.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(b.String(), "-")
}

func titleCase(s string) string {
	ws := strings.Fields(s)
	for i, w := range ws {
		if i > 0 && (w == "of" || w == "and" || w == "to") {
			continue
		}
		r := []rune(w)
		r[0] = unicode.ToUpper(r[0])
		ws[i] = string(r)
	}
	return strings.Join(ws, " ")
}

func (d *Draft) read(what, value, from string) {
	d.Reading = append(d.Reading, Reading{what, value, from})
}

func (d *Draft) ask(missing, q string, choices ...string) Draft {
	d.Ready, d.Missing, d.Question, d.Choices = false, missing, q, choices
	return *d
}

// compose reads text into a draft
func compose(text string, cx composeCtx, appID string) Draft {
	d := Draft{Reading: []Reading{}}
	text = strings.TrimSpace(text)
	if text == "" {
		return d.ask("page", "Say what the link is for, like: invite link for Black Friday to the sale screen, with a QR and a WhatsApp message.")
	}
	if len(text) > 2000 {
		return d.ask("page", "Keep it under 2,000 characters.")
	}

	// quoted words first: a title or a message, and out of the way of the rest
	rest := text
	for _, m := range quoteRe.FindAllStringSubmatchIndex(text, -1) {
		q := ""
		for g := 2; g < len(m); g += 2 {
			if m[g] >= 0 {
				q = text[m[g]:m[g+1]]
			}
		}
		before := text[:m[0]]
		switch {
		case titleRe.MatchString(before):
			d.Title = clip(q, 120)
			d.read("Title", d.Title, "called “"+q+"”")
		case messageRe.MatchString(before) || d.ShareText == "":
			if messageRe.MatchString(before) || strings.Contains(strings.ToLower(text), "whatsapp") {
				d.ShareText = q
				d.read("Message", q, "the quoted words")
			}
		}
		rest = strings.Replace(rest, text[m[0]:m[1]], " ", 1)
	}
	low := strings.ToLower(rest)
	ws := words(rest)
	has := func(w string) bool {
		for _, x := range ws {
			if x.low == w || singular(x.low) == w {
				return true
			}
		}
		return false
	}

	// a page given in full
	page := ""
	if u := urlRe.FindString(rest); u != "" {
		page = strings.TrimRight(u, ".,;:!?)")
		rest = strings.Replace(rest, u, " ", 1)
		low = strings.ToLower(rest)
		ws = words(rest)
	}

	// the app
	var app *App
	if appID != "" {
		for _, x := range cx.apps {
			if x.ID == appID {
				app = x
			}
		}
		if app == nil {
			return d.ask("app", "That app is not in this project.")
		}
	} else {
		for _, x := range cx.apps {
			n := strings.ToLower(x.Name)
			if (n != "" && strings.Contains(low, n)) || (x.AndroidPackage != "" && strings.Contains(low, strings.ToLower(x.AndroidPackage))) || (x.IOSBundleID != "" && strings.Contains(low, strings.ToLower(x.IOSBundleID))) {
				app = x
				break
			}
		}
		if app == nil && len(cx.apps) == 1 {
			x := cx.apps[0]
			// a page on another site is a plain short link; anything else opens the app
			if page == "" || sameSite(page, cx.base[x.ID]) || strings.Contains(low, "app") || strings.Contains(low, "screen") {
				app = x
			}
		}
		if app == nil && len(cx.apps) > 1 && page == "" {
			var names []string
			for _, x := range cx.apps {
				names = append(names, x.Name)
			}
			return d.ask("app", "Which app should it open? Say "+orList(names)+".", names...)
		}
	}
	if app != nil {
		d.AppID, d.AppName, d.Domain = app.ID, app.Name, app.Domain
		d.read("App", app.Name, "")
	}

	// the campaign
	if m := forCapsRe.FindStringSubmatch(rest); m != nil && !isChannel(strings.ToLower(m[1])) && (app == nil || !strings.EqualFold(m[1], app.Name)) && !isCodeWord(m[1]) {
		d.Campaign = strings.TrimSpace(m[1])
		d.read("Campaign", d.Campaign, "for "+d.Campaign)
	}
	if d.Campaign == "" {
		for _, e := range events {
			if strings.Contains(low, e) {
				d.Campaign = titleCase(e)
				if e == "valentines day" || e == "mothers day" || e == "fathers day" {
					d.Campaign = titleCase(strings.Replace(e, "s day", "'s day", 1))
				}
				d.read("Campaign", d.Campaign, e)
				break
			}
		}
	}
	if d.Campaign == "" {
		if m := campaignRe.FindStringSubmatch(rest); m != nil {
			var keep []string
			for _, w := range strings.Fields(m[1]) {
				if lw := strings.ToLower(w); !filler[lw] && !isChannel(lw) {
					keep = append(keep, w)
				}
			}
			if len(keep) > 0 {
				d.Campaign = titleCase(strings.Join(keep, " "))
				d.read("Campaign", d.Campaign, m[0])
			}
		}
	}

	// the channel, the QR code and WhatsApp
	for _, c := range channels {
		hit := ""
		for _, w := range c.words {
			if containsWord(low, w) {
				hit = w
				break
			}
		}
		if hit != "" {
			if d.Template == "" {
				d.Template = c.template
				d.read("Channel", c.name, hit)
			}
		}
	}
	if has("whatsapp") || strings.Contains(low, "whatsapp") {
		d.WhatsApp = true
	}
	if has("qr") || d.Template == "flyer" {
		d.QR = true
	}
	if d.WhatsApp {
		if m := waToRe.FindStringSubmatch(rest); m != nil {
			if dg := digitsOnly(m[1]); len(dg) >= 8 && len(dg) <= 15 {
				d.To = dg
				d.read("Send to", "+"+dg, m[1])
			}
		}
	}

	// name and tags
	if m := nameRe.FindStringSubmatch(rest); m != nil {
		d.Slug = strings.ToLower(m[1])
		d.read("Name", d.Slug, m[0])
	}
	if m := tagRe.FindStringSubmatch(rest); m != nil {
		for _, t := range regexp.MustCompile(`\s*(?:,|\band\b)\s*`).Split(m[1], -1) {
			if t = strings.ToLower(strings.TrimSpace(t)); t != "" && len(d.Tags) < 10 {
				d.Tags = append(d.Tags, t)
			}
		}
		if len(d.Tags) > 0 {
			d.read("Tags", strings.Join(d.Tags, ", "), m[0])
		}
	}

	// where it goes
	noun := ""
	switch {
	case app == nil:
		if page == "" {
			if len(cx.apps) == 0 {
				return d.ask("page", "Paste the page the link should open, like https://yourshop.com/sale. To open screens in your app, add the app under Links › App links first.")
			}
			return d.ask("page", "Paste the page the link should open, like https://yourshop.com/sale.")
		}
		d.Destination = page
		d.read("Page", page, "")
	default:
		m := cx.maps[app.ID]
		path, screen, from, q, choices := "", "", "", "", []string(nil)
		if page != "" {
			if u, err := url.Parse(page); err == nil {
				path = u.Path
				if path == "" {
					path = "/"
				}
			}
			from = "the page you gave"
		} else if p := explicitPath(rest); p != "" {
			path, from = p, "the path you gave"
		} else if m != nil && len(m.Routes) > 0 {
			path, screen, from, q, choices = pickScreen(ws, low, m, d.Campaign)
		} else {
			path, from = guessPath(ws, low)
			if path == "" {
				return d.ask("screen", "Which screen should it open? Name it, like: the product 42 screen. Once your developer saves the app's screens, you can pick from a list.")
			}
		}
		if q != "" {
			return d.ask("screen", q, choices...)
		}
		d.Screen = screen
		if screen != "" {
			d.Checked = true
			d.read("Screen", path, screenSays(screen, path)+", from "+from)
		} else {
			d.read("Screen", path, from)
		}
		noun = nounOf(path)
		if page != "" {
			d.Destination = page
		} else {
			base := ""
			if h := siteRe.FindStringSubmatch(low); h != nil {
				base = "https://" + h[1]
			} else {
				base = cx.base[app.ID]
			}
			if base == "" {
				return d.ask("website", "Which website should people without the app see? Add it, like: on "+exampleSite(app)+".")
			}
			d.Destination = strings.TrimRight(base, "/") + path
		}
	}

	// title and message
	kind := ""
	switch {
	case has("invite"):
		kind = "invite"
	case has("referral") || has("refer"):
		kind = "referral"
	}
	if d.Title == "" {
		parts := []string{}
		if d.Campaign != "" {
			parts = append(parts, d.Campaign)
		}
		switch {
		case kind != "":
			parts = append(parts, kind)
		case noun != "" && !strings.EqualFold(noun, d.Campaign):
			parts = append(parts, noun)
		}
		if len(parts) == 0 && d.AppName != "" {
			parts = append(parts, d.AppName)
		}
		if len(parts) > 0 {
			t := strings.Join(parts, " ")
			r := []rune(t)
			r[0] = unicode.ToUpper(r[0])
			d.Title = clip(string(r), 120)
		}
	}
	if kind != "" && !containsStr(d.Tags, kind) {
		d.Tags = append(d.Tags, kind)
	}
	if d.WhatsApp && d.ShareText == "" {
		d.ShareText = d.Title
	}

	var with []string
	if d.QR {
		with = append(with, "QR code")
	}
	if d.WhatsApp {
		with = append(with, "WhatsApp message")
	}
	if len(with) > 0 {
		d.read("With", strings.Join(with, ", "), "")
	}
	// the screen first: it's what people check
	rank := map[string]int{"App": 0, "Screen": 1, "Page": 1, "Campaign": 2, "Channel": 3, "With": 4, "Send to": 5}
	sort.SliceStable(d.Reading, func(i, j int) bool {
		ri, ok1 := rank[d.Reading[i].What]
		rj, ok2 := rank[d.Reading[j].What]
		if !ok1 {
			ri = 9
		}
		if !ok2 {
			rj = 9
		}
		return ri < rj
	})

	d.Create = map[string]any{"destination": d.Destination}
	if d.Title != "" {
		d.Create["title"] = d.Title
	}
	if d.Campaign != "" {
		d.Create["campaign"] = d.Campaign
	}
	if d.Slug != "" {
		d.Create["slug"] = d.Slug
	}
	if len(d.Tags) > 0 {
		d.Create["tags"] = d.Tags
	}
	if d.Template != "" {
		d.Create["template"] = d.Template
		for _, t := range templates {
			if t.ID == d.Template {
				d.UTM = map[string]string{"source": t.Source, "medium": t.Medium}
				if d.Campaign != "" {
					d.UTM["campaign"] = d.Campaign
				}
			}
		}
	} else if d.Campaign != "" {
		d.UTM = map[string]string{"campaign": kebab(d.Campaign)}
		d.Create["utm"] = d.UTM
	}
	if d.AppID != "" {
		d.Create["app"] = map[string]any{"app_id": d.AppID}
	}
	d.Ready = true
	return d
}

func orList(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " or " + xs[len(xs)-1]
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func containsWord(low, w string) bool {
	i := 0
	for {
		j := strings.Index(low[i:], w)
		if j < 0 {
			return false
		}
		j += i
		before := j == 0 || !isWordByte(low[j-1])
		after := j+len(w) == len(low) || !isWordByte(low[j+len(w)])
		if before && after {
			return true
		}
		i = j + 1
	}
}

func isWordByte(c byte) bool { return c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' }

func isChannel(s string) bool {
	for _, c := range channels {
		for _, w := range c.words {
			if s == w || strings.HasPrefix(s, w+" ") {
				return true
			}
		}
	}
	return s == "whatsapp" || s == "qr"
}

func isCodeWord(s string) bool {
	u := strings.ToUpper(s)
	return u == "QR" || u == "QR CODE" || u == "WHATSAPP"
}

func sameSite(page, base string) bool {
	if base == "" {
		return false
	}
	a, err1 := url.Parse(page)
	b, err2 := url.Parse(base)
	return err1 == nil && err2 == nil && strings.EqualFold(strings.TrimPrefix(a.Host, "www."), strings.TrimPrefix(b.Host, "www."))
}

func exampleSite(app *App) string {
	n := kebab(app.Name)
	if n == "" {
		n = "yourshop"
	}
	return n + ".com"
}

func explicitPath(s string) string {
	for _, m := range pathRe.FindAllStringSubmatch(s, -1) {
		p := strings.TrimRight(m[1], ".,;:!?)")
		if len(p) > 1 && !strings.Contains(p, "//") {
			return p
		}
	}
	return ""
}

// screenSays shows the pattern and the filled path when they differ
func screenSays(screen, path string) string {
	if routemap.Normalize(screen) == path {
		return "the " + path + " screen"
	}
	return "the " + screen + " screen"
}

func nounOf(path string) string {
	ss := strings.Split(strings.Trim(path, "/"), "/")
	var keep []string
	for _, s := range ss {
		if s != "" {
			keep = append(keep, strings.ReplaceAll(s, "-", " "))
		}
	}
	if len(keep) == 0 {
		return ""
	}
	if len(keep) >= 2 {
		return keep[len(keep)-2] + " " + keep[len(keep)-1]
	}
	return keep[0]
}

// valueAfter: the first word after position i that can fill a parameter: one with a digit, a
// dash or all capitals ("42", "summer-24", "JOHN10"), skipping small words; another word ends it
func valueAfter(ws []word, i int) string {
	for j := i + 1; j < len(ws) && j <= i+4; j++ {
		w := ws[j]
		if strings.ContainsAny(w.orig, "0123456789") || strings.Contains(w.orig, "-") || (len(w.orig) > 1 && strings.ToUpper(w.orig) == w.orig && strings.ToLower(w.orig) != w.orig) {
			if isChannel(w.low) || w.low == "qr" {
				return ""
			}
			return w.orig
		}
		if !filler[w.low] {
			return ""
		}
	}
	return ""
}

var campaignParams = set("campaign", "event", "promo", "promotion", "sale", "drop", "collection", "season", "slug")

// pickScreen chooses the route the words name and fills its parameters
func pickScreen(ws []word, low string, m *routemap.Map, campaign string) (path, screen, from, question string, choices []string) {
	type cand struct {
		r       routemap.Route
		score   int
		path    string
		missing string
		from    []string
	}
	var best *cand
	for _, r := range m.Routes {
		segs := strings.Split(strings.Trim(routemap.Normalize(r.Path), "/"), "/")
		c := cand{r: r}
		if r.Path == "/" || (len(segs) == 1 && segs[0] == "") {
			if containsWord(low, "home") || containsWord(low, "start") || strings.Contains(low, "open the app") || strings.Contains(low, "opens the app") {
				c.score, c.path = 5, "/"
				c.from = []string{"home"}
			} else {
				continue
			}
		} else {
			matched, unmatched := 0, 0
			var out []string
			lastWord := -1
			lastStatic := ""
			for _, s := range segs {
				switch {
				case s == "*":
					// anything under it: the prefix is enough
				case strings.HasPrefix(s, ":"):
					name := strings.ToLower(strings.TrimPrefix(s, ":"))
					v := ""
					if lastWord >= 0 {
						v = valueAfter(ws, lastWord)
					}
					if v == "" {
						// "campaign summer-drop", "code SAVE20"
						base := strings.TrimSuffix(strings.TrimSuffix(name, "id"), "_")
						for i, w := range ws {
							if (w.low == name || w.low == base || singular(w.low) == base) && base != "" {
								if v = valueAfter(ws, i); v != "" {
									break
								}
							}
						}
					}
					if v == "" && campaign != "" && (campaignParams[name] || campaignParams[singular(lastStatic)]) {
						v = kebab(campaign)
						c.from = append(c.from, "the campaign")
					}
					if v == "" {
						if c.missing == "" {
							c.missing = name
						}
						v = s
					} else {
						c.from = append(c.from, v)
					}
					out = append(out, url.PathEscape(v))
				default:
					hit := false
					for i, w := range ws {
						parts := strings.Split(s, "-")
						if singular(w.low) == singular(strings.ToLower(s)) || (len(parts) > 1 && singular(w.low) == singular(parts[len(parts)-1])) {
							hit, lastWord = true, i
							c.from = append(c.from, w.orig)
							break
						}
					}
					if hit {
						matched++
					} else {
						unmatched++
					}
					lastStatic = strings.ToLower(s)
					out = append(out, s)
				}
			}
			if matched == 0 {
				continue
			}
			c.score = matched*10 - unmatched*3
			if c.missing != "" {
				c.score -= 4
			}
			c.path = "/" + strings.Join(out, "/")
		}
		if best == nil || c.score > best.score || (c.score == best.score && len(c.path) < len(best.path)) {
			cc := c
			best = &cc
		}
	}
	paths := m.Paths()
	if best == nil {
		return "", "", "", "Which screen should it open? Pick one below.", paths
	}
	if best.missing != "" {
		thing := strings.ToLower(paramWords(best.missing))
		return "", "", "", "Which " + thing + " should the " + strings.ToLower(screenName(best.r.Path)) + " screen open? Add its number or name, like: " + thing + " 42.", nil
	}
	return best.path, best.r.Path, strings.Join(best.from, ", "), "", nil
}

// screenName: a route as people say it: /orders/:orderId → Order, /sale/:campaign → Sale, / → Home
func screenName(path string) string {
	var last string
	for _, p := range strings.FieldsFunc(path, func(r rune) bool { return r == '/' || r == '?' || r == '#' }) {
		if !strings.HasPrefix(p, ":") && !strings.HasPrefix(p, "{") && p != "*" {
			last = p
		}
	}
	if last == "" {
		return "Home"
	}
	w := strings.ReplaceAll(strings.ReplaceAll(last, "-", " "), "_", " ")
	lw := strings.ToLower(w)
	switch {
	case strings.HasSuffix(lw, "ies"):
		w = w[:len(w)-3] + "y"
	case strings.HasSuffix(lw, "s") && !strings.HasSuffix(lw, "ss") && !strings.HasSuffix(lw, "news") && !strings.HasSuffix(lw, "status") && !strings.HasSuffix(lw, "settings") && !strings.HasSuffix(lw, "sales"):
		w = w[:len(w)-1]
	}
	return strings.ToUpper(w[:1]) + w[1:]
}

// paramWords: orderId → Order, product_slug → Product slug, campaign → Campaign
func paramWords(p string) string {
	p = strings.TrimSuffix(strings.TrimSuffix(p, "Id"), "_id")
	if l := strings.ToLower(p); len(l) > 4 && strings.HasSuffix(l, "id") { // orderid, the name read back lowercased
		p = p[:len(p)-2]
	}
	var b strings.Builder
	for i, r := range p {
		if r == '_' || r == '-' {
			b.WriteRune(' ')
			continue
		}
		if i > 0 && r >= 'A' && r <= 'Z' {
			b.WriteRune(' ')
			r += 'a' - 'A'
		}
		b.WriteRune(r)
	}
	w := b.String()
	if w == "" {
		return "One"
	}
	return strings.ToUpper(w[:1]) + w[1:]
}

func clipList(xs []string, n int) []string {
	if len(xs) <= n {
		return xs
	}
	return append(append([]string{}, xs[:n]...), "…")
}

// guessPath: "the sale screen" → /sale, "product 42 page" → /product/42 (no route map)
func guessPath(ws []word, low string) (string, string) {
	for i, w := range ws {
		if w.low != "screen" && w.low != "page" && w.low != "tab" {
			continue
		}
		var parts []string
		j := i - 1
		if j >= 0 && strings.ContainsAny(ws[j].orig, "0123456789") {
			parts = append([]string{ws[j].orig}, parts...)
			j--
		}
		if j >= 0 && !filler[ws[j].low] && !isChannel(ws[j].low) {
			parts = append([]string{ws[j].low}, parts...)
			if len(parts) == 1 {
				if v := valueAfter(ws, i); v != "" {
					parts = append(parts, v)
				}
			}
			if ws[j].low == "home" {
				return "/", "home screen"
			}
			return "/" + strings.Join(parts, "/"), strings.Join(parts, " ") + " " + w.low
		}
	}
	if strings.Contains(low, "open the app") || containsWord(low, "home") {
		return "/", "home"
	}
	return "", ""
}

/* ── the API ── */

func (a *API) composeCtx(ctx context.Context, project int64) composeCtx {
	cx := composeCtx{maps: map[string]*routemap.Map{}, base: map[string]string{}}
	for _, x := range a.S.appsNow().all() {
		if x.ProjectID == project {
			cx.apps = append(cx.apps, x)
		}
	}
	sort.Slice(cx.apps, func(i, j int) bool { return cx.apps[i].CreatedAt < cx.apps[j].CreatedAt })
	for _, x := range cx.apps {
		if m, _ := a.S.routeMap(ctx, x.ID); m != nil {
			cx.maps[x.ID] = m
		}
		var dest string
		a.db().QueryRowContext(ctx, `SELECT destination FROM links WHERE project_id = ? AND deleted_at IS NULL AND json_extract(app, '$.app_id') = ?
			AND tags NOT LIKE ? ORDER BY created_at DESC LIMIT 1`, project, x.ID, `%"`+liveTag+`"%`).Scan(&dest)
		if u, err := url.Parse(dest); err == nil && u.Host != "" {
			cx.base[x.ID] = u.Scheme + "://" + u.Host
		}
	}
	return cx
}

// Compose reads plain words into a draft link for a project (the MCP tool and the bot use it too)
func (a *API) Compose(ctx context.Context, project int64, text, appID string) Draft {
	return compose(text, a.composeCtx(ctx, project), appID)
}

func (a *API) composeHTTP(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text  string `json:"text"`
		AppID string `json:"app_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "Send {text} as JSON, like {\"text\":\"invite link for Black Friday to the sale screen\"}."))
		return
	}
	send(w, 200, a.Compose(r.Context(), pid(r), in.Text, in.AppID))
}
