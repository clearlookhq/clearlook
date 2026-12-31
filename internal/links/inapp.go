package links

/* ─────────────────────────────────────────────────────────
 * IN-APP BROWSERS, ONE RULE EACH (Deep Links PRD DL-25)
 *   Links tapped inside Instagram, TikTok, Facebook and the rest
 *   open in that app's own browser, where app links rarely fire.
 *   Each gets the landing page with what works there:
 *     Instagram, TikTok, Threads (Android)  no intent:// (they block it):
 *        how to open it in Chrome comes first, then Play
 *     Instagram, TikTok, Facebook (iPhone)  the App Store link can
 *        stay put: after 2 s with no navigation the page shows
 *        how to open it in Safari
 *     LINE      ?openExternalBrowser=1 opens the phone's browser
 *     Gmail     (Android, by its referrer) Chrome Custom Tabs follow
 *        intent://, so the normal path; counted as Gmail
 *   Nothing is matched to a person: the user agent only picks the page.
 * ───────────────────────────────────────────────────────── */

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

type inAppRule struct {
	ID, Name string
	tokens   []string
	// Android: the app's browser follows intent:// links, so Open in the app works there
	intentOK bool
	// iPhone: the App Store link sometimes doesn't open; watch for it and explain
	storeWatch bool
	// how to open the link in the phone's own browser, in the app's words
	howIOS, howAndroid howTo
	// LINE: a query flag opens the phone's browser
	external bool
	// the in-app page, not the normal path (Gmail's Custom Tabs follow the normal path)
	landing bool
}

// first match wins: Threads says Instagram too, Messenger says FBAN
var inAppRules = []inAppRule{
	{ID: "threads", Name: "Threads", tokens: []string{"barcelona"}, storeWatch: true, landing: true,
		howIOS: howTo{"···", "top right", "Open in Safari"}, howAndroid: howTo{"⋮", "top right", "Open in Chrome"}},
	{ID: "instagram", Name: "Instagram", tokens: []string{"instagram"}, storeWatch: true, landing: true,
		howIOS: howTo{"···", "top right", "Open in external browser"}, howAndroid: howTo{"⋮", "top right", "Open in Chrome"}},
	{ID: "facebook", Name: "Facebook", tokens: []string{"fban", "fbav", "fb_iab", "fbios"}, intentOK: true, storeWatch: true, landing: true,
		howIOS: howTo{"···", "bottom right", "Open in external browser"}, howAndroid: howTo{"⋮", "top right", "Open in external browser"}},
	{ID: "tiktok", Name: "TikTok", tokens: []string{"bytedancewebview", "musical_ly", "tiktok", "trill_"}, storeWatch: true, landing: true,
		howIOS: howTo{"···", "top right", "Open in browser"}, howAndroid: howTo{"⋮", "top right", "Open in browser"}},
	{ID: "snapchat", Name: "Snapchat", tokens: []string{"snapchat"}, intentOK: true, landing: true,
		howIOS: howTo{"···", "top", "Open in Safari"}, howAndroid: howTo{"⋮", "top", "Open in browser"}},
	{ID: "linkedin", Name: "LinkedIn", tokens: []string{"linkedinapp"}, intentOK: true, landing: true,
		howIOS: howTo{"···", "top right", "Open in Safari"}, howAndroid: howTo{"⋮", "top right", "Open in browser"}},
	{ID: "x", Name: "X", tokens: []string{"twitter"}, intentOK: true, landing: true,
		howIOS: howTo{"↑", "bottom", "Open in Safari"}, howAndroid: howTo{"⋮", "top right", "Open in browser"}},
	{ID: "pinterest", Name: "Pinterest", tokens: []string{"pinterest"}, intentOK: true, landing: true,
		howIOS: howTo{"···", "top right", "Open in Safari"}, howAndroid: howTo{"⋮", "top right", "Open in browser"}},
	{ID: "line", Name: "LINE", tokens: []string{"line/"}, intentOK: true, external: true, landing: true},
	{ID: "telegram", Name: "Telegram", tokens: []string{"telegram"}, intentOK: true, landing: true,
		howIOS: howTo{"···", "top right", "Open in Safari"}, howAndroid: howTo{"⋮", "top right", "Open in Chrome"}},
	// any other app's web view on Android
	{ID: "webview", Name: "an app's browser", tokens: []string{"; wv)"}, intentOK: true, landing: true,
		howAndroid: howTo{"⋮", "top right", "Open in Chrome"}},
}

var gmailRule = inAppRule{ID: "gmail", Name: "Gmail", intentOK: true}

// inAppOf: which app's browser this tap came from, or nil for the phone's own browser
func inAppOf(r *http.Request) *inAppRule {
	a := strings.ToLower(r.UserAgent())
	for i := range inAppRules {
		for _, t := range inAppRules[i].tokens {
			if strings.Contains(a, t) {
				return &inAppRules[i]
			}
		}
	}
	// Gmail on Android opens links in Chrome Custom Tabs, which name Gmail as the referrer
	if strings.HasPrefix(strings.ToLower(r.Referer()), "android-app://com.google.android.gm") {
		return &gmailRule
	}
	return nil
}

func inAppBrowser(agent string) bool {
	r, _ := http.NewRequest("GET", "/", nil)
	r.Header.Set("User-Agent", agent)
	x := inAppOf(r)
	return x != nil && x.landing
}

// inAppName: the app's name for a rule id (the matrix rows), or "" for none
func inAppName(id string) string {
	if id == gmailRule.ID {
		return gmailRule.Name
	}
	for _, x := range inAppRules {
		if x.ID == id {
			return x.Name
		}
	}
	return ""
}

// howTo: Tap Menu at the Where, then Item (drawn on the page as a small picture too)
type howTo struct{ Menu, Where, Item string }

func (h howTo) Sentence() string {
	if h.Menu == "" {
		return ""
	}
	return "Tap " + h.Menu + " at the " + h.Where + ", then " + h.Item + "."
}

func (x *inAppRule) how(plat string) howTo {
	if x == nil {
		return howTo{}
	}
	if plat == "ios" {
		return x.howIOS
	}
	return x.howAndroid
}

/* ── the device matrix: where the test link was tapped, and whether the app opened ── */

// matrixRow: one app (or browser) on one platform: taps, how many opened the app, and the rule's verdict
type matrixRow struct {
	Platform string `json:"platform"`
	Source   string `json:"source"` // instagram | safari | … ("direct": the app caught the link before any page)
	Name     string `json:"name"`
	Taps     int    `json:"taps"`
	Opened   int    `json:"opened"`
	Rate     int    `json:"rate"` // opened per tap, in percent
}

// browserSource: the phone's own browser, named the way people say it
func browserSource(b string) (string, string) {
	switch {
	case strings.Contains(b, "Safari"):
		return "safari", "Safari"
	case strings.Contains(b, "Chrome"):
		return "chrome", "Chrome"
	case b == "Samsung Internet", b == "Firefox", b == "Edge", b == "Opera":
		return strings.ToLower(strings.ReplaceAll(b, " ", "_")), b
	case b == "Google app":
		return "google", "the Google app"
	}
	return "other", "another browser"
}

// matchWindow: an open on the same platform this soon after a tap is that tap's
const matchWindow = 3 * 60 * 1000

// liveMatrix: every tap of the test link by app and platform, each matched to the app opening
// on that platform within 3 minutes. One person tests one link, so time order is enough (P1:
// nothing about the phone is matched).
func (a *API) liveMatrix(r *http.Request, x *App, l *Link) []matrixRow {
	if a.Events == nil {
		return []matrixRow{}
	}
	var evs []tapEv
	for _, row := range a.q(r, `SELECT event, `+platformExpr+` AS platform, coalesce(json_extract_string(properties, '$."$link_in_app"'), '') AS in_app,
		coalesce(browser, '') AS browser, epoch_ms(timestamp) AS at FROM events
		WHERE project_id = ? AND timestamp >= ? AND `+linkIDExpr+` = ? AND NOT is_bot
		AND (event IN ('$deep_link', '$install') OR (event = '$link_click' AND coalesce(json_extract_string(properties, '$."$link_to"'), '') NOT IN ('web', 'preview')))
		ORDER BY timestamp LIMIT 2000`, uint64(x.ProjectID), parseISO(l.CreatedAt).Add(-time.Minute), l.ID) {
		e := tapEv{open: row["event"] != "$link_click", plat: fmt.Sprint(row["platform"]), at: toInt64(row["at"])}
		if id := fmt.Sprint(row["in_app"]); id != "" && inAppName(id) != "" {
			e.src, e.nme = id, inAppName(id)
		} else {
			e.src, e.nme = browserSource(fmt.Sprint(row["browser"]))
		}
		evs = append(evs, e)
	}
	return matchTaps(evs)
}

// tapEv: a tap of the link (or the app opening it), oldest first
type tapEv struct {
	open           bool
	plat, src, nme string
	at             int64
}

// matchTaps: each open goes to the latest tap on its platform within matchWindow; an open with
// no tap before it is the app catching the link before any page
func matchTaps(evs []tapEv) []matrixRow {
	rows := map[string]*matrixRow{}
	var order []string
	get := func(plat, src, name string) *matrixRow {
		k := plat + "|" + src
		if rows[k] == nil {
			rows[k] = &matrixRow{Platform: plat, Source: src, Name: name}
			order = append(order, k)
		}
		return rows[k]
	}
	// taps waiting for an open, per platform, oldest first
	waiting := map[string][]tapEv{}
	for _, e := range evs {
		if e.plat != "android" && e.plat != "ios" {
			continue
		}
		if !e.open {
			get(e.plat, e.src, e.nme).Taps++
			waiting[e.plat] = append(waiting[e.plat], e)
			continue
		}
		q := waiting[e.plat]
		for len(q) > 0 && e.at-q[0].at > matchWindow {
			q = q[1:] // too long ago: that tap didn't open the app
		}
		if len(q) > 0 {
			// the most recent tap is the one that opened it; older ones stayed on the page
			t := q[len(q)-1]
			get(t.plat, t.src, t.nme).Opened++
			waiting[e.plat] = nil
			continue
		}
		waiting[e.plat] = q
		// no tap seen: the app caught the link before any page (Universal Links, verified App Links)
		d := get(e.plat, "direct", "Straight from the tap")
		d.Taps++
		d.Opened++
	}
	out := make([]matrixRow, 0, len(order))
	for _, k := range order {
		m := *rows[k]
		if m.Taps > 0 {
			m.Rate = m.Opened * 100 / m.Taps
		}
		out = append(out, m)
	}
	return out
}

func toInt64(v any) int64 {
	switch n := v.(type) {
	case int64:
		return n
	case int32:
		return int64(n)
	case int:
		return int64(n)
	case float64:
		return int64(n)
	case uint64:
		return int64(n)
	}
	return 0
}
