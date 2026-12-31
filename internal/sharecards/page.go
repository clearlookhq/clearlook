package sharecards

import (
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/ua"
)

/* ─────────────────────────────────────────────────────────
 * CHECK A CARD: /v/{code}, for whoever saw it somewhere
 *   the card      as it was posted, with the numbers frozen that day
 *   what it says  which days, what is counted, where it came from
 *   check another a code typed here; then "make your own"
 *
 *   One small page, no script. It says only what the card says: a rounded or hidden number is not
 *   here either. A code that never was and a card taken back look the same.
 * ───────────────────────────────────────────────────────── */

var titles = map[string]string{"weekly": "Weekly recap", "milestone": "Milestone", "single": "Numbers", "growth": "Growth", "revenue": "Revenue", "customer_proof": "Customers", "launch": "Launch day", "first_sale": "First sale", "uptime": "Uptime", "app": "App", "year": "Year in review"}

func (s *Snapshot) title() string { return titles[s.Type] }

// say is the card in one line: "1,284 visitors, +38%, Last 7 days"
func (s *Snapshot) say(m Mode) string {
	f := s.face(m)
	if f.isChg && s.Change != nil { // in a line of words it is "down 5%", not "Down 5%"
		f.Main, _ = s.words().change(*s.Change)
	}
	if s.Type == "first_sale" {
		return strings.TrimSpace(f.Label + " " + strings.Join(amounts(f), ""))
	}
	parts := []string{f.Label + ": " + f.Main}
	if m != Hidden && s.Type == "growth" && len(f.Stats) == 2 {
		parts = []string{f.Label + ": " + f.Main, f.Stats[0][0] + " → " + f.Stats[1][0]}
	}
	if f.Change != "" {
		parts = append(parts, f.Change)
	}
	if s.Type == "milestone" {
		parts = append(parts, f.Versus)
	}
	return strings.Join(parts, ", ")
}

func amounts(f Face) (l []string) {
	for _, x := range f.Stats {
		l = append(l, x[0])
	}
	return
}

// alt is the card in words, for people who can't see the picture
func (s *Snapshot) alt(m Mode, site bool) string {
	f := s.face(m)
	who := ""
	if site && s.Site != "" {
		who = " for " + s.Site
	}
	out := s.title() + who + ". " + s.say(m) + ". " + s.Period.Label + "."
	if has([]string{"customer_proof", "weekly", "launch", "app"}, s.Type) {
		for _, x := range f.Stats {
			out += " " + x[1] + ": " + x[0] + "."
		}
	}
	if len(f.Shares) > 0 {
		var l []string
		for _, x := range f.Shares {
			l = append(l, fmt.Sprintf("%s %d%%", x.Name, int(x.Pct)))
		}
		out += " " + s.words().t("top_sources") + ": " + strings.Join(l, ", ") + "."
	}
	if f.Line != "" {
		out += " " + f.Line + "."
	}
	if s.Sample {
		out += " Sample data."
	}
	return out
}

// post is words to go with the picture: plain, and the owner's to change
func (s *Snapshot) post(m Mode) string {
	out := s.say(m) + ". " + s.Period.Label + "."
	if s.Type == "year" {
		out = s.Slides[0].Main + " " + s.words().t("year") + ". " + out
	}
	if s.Line != "" {
		out += " " + s.Line + "."
	}
	return out
}

func (s *Service) mountPage(mux *http.ServeMux) {
	mux.HandleFunc("GET /v", s.another)
	mux.HandleFunc("GET /v/{code}", s.page)
}

// another: the code someone typed, as an address
func (s *Service) another(w http.ResponseWriter, r *http.Request) {
	code := clean(r.URL.Query().Get("code"))
	if code == "" {
		code = "check"
	}
	http.Redirect(w, r, s.public()+"/v/"+code, http.StatusSeeOther)
}

// shown finds a card anyone may check: live, and with its link on
func (s *Service) shown(r *http.Request, code string) *Card {
	if code = clean(code); code == "" {
		return nil
	}
	c, err := scan(s.DB.QueryRowContext(r.Context(), `SELECT `+cardCols+` FROM share_cards WHERE code = ? AND revoked_at IS NULL`, code))
	if err != nil || !c.Opt.Link {
		return nil
	}
	return c
}

func (s *Service) page(w http.ResponseWriter, r *http.Request) {
	if !s.look(r) {
		w.Header().Set("Retry-After", "60")
		http.Error(w, "Too many tries. Wait a minute.", http.StatusTooManyRequests)
		return
	}
	code, img := strings.CutSuffix(r.PathValue("code"), ".png")
	c := s.shown(r, code)
	if img {
		s.picture(w, r, c)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self' "+s.public()+"; style-src 'unsafe-inline'; form-action 'self' "+s.public()+"; base-uri 'none'; frame-ancestors 'none'")
	if c == nil || !c.Indexed {
		w.Header().Set("X-Robots-Tag", "noindex")
	}
	v := map[string]any{"Hosted": s.Hosted, "Form": s.public() + "/v", "Home": s.home(""), "Blank": code == "check"}
	if c == nil {
		if code != "check" {
			w.WriteHeader(http.StatusNotFound)
		}
		pageT.Execute(w, v)
		return
	}
	m, sn := c.Opt.Mode, &c.Snap
	site := "A site"
	if c.Opt.ShowSite && sn.Site != "" {
		site = sn.Site
	}
	en := &words{lang: "en"}
	from, to := sn.Period.From, sn.Period.To
	made := sn.MadeAt
	if l := loadZone(sn.Period.TZ); l != nil {
		from, to, made = from.In(l), to.In(l), made.In(l)
	}
	last := to.Add(-time.Second)
	if last.After(made) {
		last = made
	}
	days := en.fullDate(from) + " to " + en.fullDate(last)
	if en.fullDate(from) == en.fullDate(last) {
		days = en.fullDate(from)
	}
	rows := [][2]string{{"Site", site}, {"Days", days}, {"Made on", en.fullDate(made)}, {"Time zone", strings.ReplaceAll(sn.Period.TZ, "_", " ")}}
	var facts []string
	facts = append(facts, sn.Definition)
	switch m {
	case Rounded:
		facts = append(facts, "The owner chose to show rounded numbers. They are rounded down.")
	case Hidden:
		facts = append(facts, "The owner chose to hide the amounts and show only how they changed or split.")
	}
	if sn.Period.SoFar {
		f := "The period was still running when the card was made."
		if sn.Change != nil {
			f += " Its change is against the same part of the one before."
		}
		facts = append(facts, f)
	}
	if sn.Type == "launch" {
		facts = append(facts, "The owner says this was their launch day. Clearlook knows the numbers, not the launch.")
	}
	if len(sn.Slides) > 0 {
		facts = append(facts, "Shares of countries, sources and pages are of all visitors in these days, and the owner may have left some pages out.")
	}
	if sn.Period.Trimmed && sn.Type == "uptime" {
		facts = append(facts, "Checks began on "+en.fullDate(from)+", so the card starts there.")
	} else if sn.Period.Trimmed {
		facts = append(facts, "Counting began on "+en.fullDate(from)+", so the card starts there.")
	}
	if sn.Converted {
		facts = append(facts, "Some payments were in other currencies. Each was converted to "+sn.Currency+" at its own day’s rate.")
	}
	if sn.Gap {
		facts = append(facts, "Some of these days have no visits at all, so counting may have stopped for a while.")
	}
	if sn.Estimated {
		facts = append(facts, "Visitors over a long time are worked out from daily totals, within about 1%.")
	}
	alt := sn.alt(m, c.Opt.ShowSite)
	z := sizes[c.Opt.Size]
	var more []map[string]string
	for i, x := range sn.Slides {
		if i > 0 {
			more = append(more, map[string]string{"Src": fmt.Sprintf("%s/v/%s.png?size=%s&slide=%d", s.public(), c.Code, c.Opt.Size, i+1), "Alt": sn.slideAlt(x, m)})
		}
	}
	v["Card"] = map[string]any{"Code": c.Code, "Title": site + " · " + sn.title(), "Say": sn.say(m), "Alt": alt, "Rows": rows, "Facts": facts, "Sample": sn.Sample, "Date": en.fullDate(made),
		"Page": s.public() + "/v/" + c.Code, "Image": s.public() + "/v/" + c.Code + ".png?size=" + c.Opt.Size, "Kind": c.kind(1), "More": more, "Wide": s.public() + "/v/" + c.Code + ".png?size=wide", "W": z.W, "H": z.H,
		"Paper": c.ground(), "Tall": z.H > z.W, "Indexed": c.Indexed, "Verified": c.Hosted}
	v["Home"] = s.home(c.Code)
	if r.Method == http.MethodGet && person(r.UserAgent()) {
		if _, err := s.DB.ExecContext(r.Context(), `UPDATE share_cards SET views = views + 1 WHERE code = ?`, c.Code); err != nil {
			slog.Warn("share card: open not counted", "err", err)
		}
	}
	if err := pageT.Execute(w, v); err != nil {
		slog.Warn("share card page", "err", err)
	}
}

// person: a browser, not an app reading the link for its preview (those count nobody)
func person(agent string) bool {
	return strings.HasPrefix(agent, "Mozilla/") && !strings.Contains(agent, "facebookexternalhit") && !ua.Parse(agent).IsBot
}

// home is where "make your own" goes: Clearlook, saying a card sent them (the card, never the person)
func (s *Service) home(code string) string {
	u := "https://clearlook.dev/?utm_source=share_card"
	if code != "" {
		u += "&utm_content=" + code
	}
	return u
}

// picture: the card itself, at ?size=. Kept a few minutes by browsers and the edge and no longer, so
// taking a card back takes its picture back too
func (s *Service) picture(w http.ResponseWriter, r *http.Request, c *Card) {
	w.Header().Set("X-Robots-Tag", "noindex")
	if c == nil {
		w.Header().Set("Cache-Control", "no-store")
		http.Error(w, "This card is not here any more.", http.StatusGone)
		return
	}
	b, err := s.Image(r.Context(), c, r.URL.Query().Get("size"), slideOf(r))
	if err != nil {
		w.Header().Set("Retry-After", "5")
		http.Error(w, "The card is being drawn. Try again in a moment.", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b)) // a PNG, or a JPEG when there is a photo on it
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	if r.Method != http.MethodHead {
		w.Write(b)
	}
}

var pageT = template.Must(template.New("v").Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
{{with .Card}}<title>{{.Title}}</title>
<meta name="description" content="{{.Say}}. Check it here.">
{{if not .Indexed}}<meta name="robots" content="noindex">{{end}}
<link rel="canonical" href="{{.Page}}">
<meta property="og:type" content="website"><meta property="og:site_name" content="Clearlook">
<meta property="og:url" content="{{.Page}}"><meta property="og:title" content="{{.Title}}"><meta property="og:description" content="{{.Say}}">
<meta property="og:image" content="{{.Wide}}"><meta property="og:image:type" content="{{.Kind}}"><meta property="og:image:width" content="1200"><meta property="og:image:height" content="630"><meta property="og:image:alt" content="{{.Alt}}">
<meta name="twitter:card" content="summary_large_image"><meta name="twitter:title" content="{{.Title}}"><meta name="twitter:description" content="{{.Say}}"><meta name="twitter:image" content="{{.Wide}}"><meta name="twitter:image:alt" content="{{.Alt}}">
{{else}}<title>Check a card · Clearlook</title><meta name="robots" content="noindex">{{end}}
<style>
*{box-sizing:border-box;margin:0}
:root{--bg:#fbfbfa;--ink:#1b1c1b;--sub:#5c605c;--line:#e6e7e4;--card:#fff;--btn:#1f201f;--btnt:#fff;--ok:#0b6b3c;--oks:#e2f5ea;color-scheme:light dark}
@media(prefers-color-scheme:dark){:root{--bg:#111211;--ink:#f1f2f0;--sub:#a3a8a2;--line:#2a2c2a;--card:#191a19;--btn:#f1f2f0;--btnt:#161716;--ok:#6fdda3;--oks:#15301f}}
body{background:var(--bg);color:var(--ink);font:16px/1.5 Figtree,system-ui,-apple-system,"Segoe UI",sans-serif;-webkit-font-smoothing:antialiased}
main{max-width:1000px;margin:0 auto;padding:24px 20px 64px}
header{display:flex;align-items:center;justify-content:space-between;gap:16px;margin-bottom:32px}
.logo{display:inline-flex;align-items:center;gap:10px;color:inherit;text-decoration:none;font-weight:600;min-height:44px}
.two{display:grid;gap:40px;align-items:start}
@media(min-width:820px){.two.tall{grid-template-columns:minmax(0,420px) minmax(0,1fr);gap:56px}}
.pic{display:block;width:100%;height:auto;border-radius:20px;box-shadow:0 0 0 1px rgba(0,0,0,.06),0 1px 2px rgba(0,0,0,.05),0 18px 40px -18px rgba(0,0,0,.22)}
.set{display:flex;gap:12px;overflow-x:auto;scroll-snap-type:x mandatory;padding:4px 4px 34px;margin:-4px -4px -20px;min-width:0;border-radius:20px}
.set .pic{flex:none;width:calc(100% - 44px);scroll-snap-align:start;scroll-margin-left:4px}
h1{font-size:30px;line-height:1.15;letter-spacing:-.02em;font-weight:600;text-wrap:balance}
.ok{display:inline-flex;align-items:center;gap:8px;background:var(--oks);color:var(--ok);font-weight:600;font-size:15px;padding:6px 14px 6px 10px;border-radius:99px;margin-bottom:16px}
.lead{margin-top:12px;color:var(--sub);text-wrap:pretty}
dl{margin:28px 0 0;border-top:1px solid var(--line)}
dl div{display:flex;justify-content:space-between;gap:20px;padding:11px 0;border-bottom:1px solid var(--line)}
dt{color:var(--sub);flex:none}dd{text-align:right;font-weight:500;overflow-wrap:anywhere;font-variant-numeric:tabular-nums}
.facts{margin:20px 0 0;padding:0;list-style:none;color:var(--sub);font-size:15px}
.facts li{margin-top:8px;text-wrap:pretty}
form{display:flex;gap:8px;margin-top:10px}
label{display:block;margin-top:36px;font-weight:500}
input{flex:1;min-width:0;height:44px;border-radius:11px;border:1px solid var(--line);background:var(--card);color:inherit;font:500 16px/1 ui-monospace,Menlo,monospace;letter-spacing:.06em;padding:0 14px;text-transform:uppercase}
input::placeholder{color:var(--sub);opacity:.8}
button,.btn{height:44px;border-radius:11px;border:0;background:var(--btn);color:var(--btnt);font-family:inherit;font-size:15px;font-weight:600;padding:0 18px;cursor:pointer;display:inline-flex;align-items:center;text-decoration:none;white-space:nowrap}
button.q{background:var(--card);color:var(--ink);box-shadow:inset 0 0 0 1px var(--line)}
:focus-visible{outline:2px solid #3f86b0;outline-offset:2px}
.own{margin-top:40px;padding:22px;border-radius:18px;background:var(--card);box-shadow:inset 0 0 0 1px var(--line);display:flex;flex-wrap:wrap;gap:16px;align-items:center;justify-content:space-between}
.own p{color:var(--sub);text-wrap:pretty}.own b{display:block;font-weight:600;color:var(--ink)}
</style></head><body><main>
<header><a class="logo" href="{{.Home}}"><svg width="28" height="28" viewBox="0 0 52 52" aria-hidden="true"><rect width="52" height="52" rx="13" fill="#27272a"/><rect x="10" y="13.5" width="32" height="25" rx="12.5" fill="#fff"/><rect x="14" y="17.5" width="24" height="17" rx="8.5" fill="#27272a"/><rect x="27.5" y="23" width="6" height="6" rx="3" fill="#fff"/></svg>Clearlook</a></header>
{{with .Card}}<div class="two{{if .Tall}} tall{{end}}">
{{if .More}}<div class="set" tabindex="0" role="group" aria-label="The pictures of this card"><img class="pic" src="{{.Image}}" width="{{.W}}" height="{{.H}}" alt="{{.Alt}}" style="background:{{.Paper}}">{{$c := .}}{{range .More}}<img class="pic" src="{{.Src}}" width="{{$c.W}}" height="{{$c.H}}" alt="{{.Alt}}" loading="lazy">{{end}}</div>
{{else}}<img class="pic" src="{{.Image}}" width="{{.W}}" height="{{.H}}" alt="{{.Alt}}" style="background:{{.Paper}}">{{end}}
<div>
{{if .Sample}}<p class="ok" style="background:var(--line);color:var(--ink)">Sample data</p><h1>This card shows a demo, not a real site</h1><p class="lead">Clearlook makes up these numbers so people can look round.</p>
{{else if .Verified}}<p class="ok"><svg width="18" height="18" viewBox="0 0 18 18" aria-hidden="true"><circle cx="9" cy="9" r="9" fill="currentColor"/><path d="M5.2 9.3l2.5 2.5 5-5.3" fill="none" stroke="var(--oks)" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"/></svg>Verified by Clearlook</p><h1>This card is real</h1><p class="lead">These numbers came from Clearlook and match the data on {{.Date}}. They don’t change after that, and the owner can’t edit them.</p>
{{else}}<h1>Made with Clearlook</h1><p class="lead">These numbers came from the owner’s own copy of Clearlook on {{.Date}}. Clearlook doesn’t run that server, so it can’t vouch for them.</p>{{end}}
<dl>{{range .Rows}}<div><dt>{{index . 0}}</dt><dd>{{index . 1}}</dd></div>{{end}}<div><dt>Code</dt><dd>{{.Code}}</dd></div></dl>
<ul class="facts">{{range .Facts}}<li>{{.}}</li>{{end}}</ul>
{{else}}<div><div>
{{if .Blank}}<h1>Check a card</h1><p class="lead">Type the code printed at the bottom of the card.</p>{{else}}<h1>This card is not here</h1><p class="lead">It was removed by its owner, or the code has a letter wrong. A picture with this code can’t be checked.</p>{{end}}{{end}}
<label for="code">{{if .Blank}}Code{{else}}Check another card{{end}}</label>
<form action="{{.Form}}" method="get"><input id="code" name="code" placeholder="7KX2QM8HP" maxlength="60" autocomplete="off" autocapitalize="characters" spellcheck="false" required><button class="q">Check</button></form>
</div></div>
<div class="own"><p><b>Make your own</b>Clearlook counts your visitors, sales and WhatsApp taps, and turns them into a card like this.</p><a class="btn" href="{{.Home}}">Try Clearlook free</a></div>
</main></body></html>`))

func loadZone(name string) *time.Location {
	l, err := time.LoadLocation(name)
	if err != nil {
		return nil
	}
	return l
}
