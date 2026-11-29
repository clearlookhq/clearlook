package status

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"html/template"
	"strings"
	"time"
)

// Files is one rendered page: path → bytes, with an ETag each.
type Files struct {
	PageID       string
	Slug         string
	Domains      []string
	Protected    bool
	PasswordHash string
	Body         map[string][]byte
	Type         map[string]string
	ETag         map[string]string
	Generated    time.Time
}

func (f *Files) put(path, ctype string, b []byte) {
	f.Body[path], f.Type[path] = b, ctype
	sum := sha256.Sum256(b)
	f.ETag[path] = `"` + hex.EncodeToString(sum[:8]) + `"`
}

var banner = map[string]string{
	"operational": "All systems operational", "degraded": "Some systems are slow", "partial_outage": "Some systems are having problems",
	"major_outage": "Major outage", "maintenance": "Maintenance in progress", "unknown": "Status unknown",
}

var colours = map[string]string{
	"operational": "#16a34a", "degraded": "#ca8a04", "partial_outage": "#ea580c", "major_outage": "#dc2626", "maintenance": "#2563eb", "unknown": "#9ca3af", "none": "var(--none)",
}

var stateWords = map[string]string{"investigating": "Investigating", "identified": "Identified", "monitoring": "Monitoring", "resolved": "Resolved",
	"scheduled": "Scheduled", "in_progress": "In progress", "completed": "Completed"}

// render builds every file for one page. base is where the page lives, e.g. https://x/status/acme.
// sharedNotice: pages on the shared free instance say where they are hosted, with a report link
var sharedNotice = ""

func render(s Snapshot, base string) (*Files, error) {
	f := &Files{PageID: s.Page.ID, Slug: s.Page.Slug, Domains: s.Page.Domains, Protected: s.Page.Visibility == "password", PasswordHash: s.Page.PasswordHash,
		Body: map[string][]byte{}, Type: map[string]string{}, ETag: map[string]string{}, Generated: s.Generated}

	// groups keep the order of their first component
	type group struct {
		Name       string
		Status     string
		Components []Component
	}
	var groups []*group
	idx := map[string]*group{}
	for _, c := range s.Components {
		g := idx[c.Group]
		if g == nil {
			g = &group{Name: c.Group, Status: "operational"}
			idx[c.Group] = g
			groups = append(groups, g)
		}
		g.Components = append(g.Components, c)
		g.Status = worst(g.Status, c.Status)
	}
	names := map[string]string{}
	for _, c := range s.Components {
		names[c.ID] = c.Name
	}

	// the colour is the worst part; the words say whether it is everything or only some of it
	text := banner[s.Overall]
	if s.Overall == "major_outage" {
		for _, c := range s.Components {
			if c.Status != "major_outage" {
				text = "Some systems are down"
				break
			}
		}
	}
	var html bytes.Buffer
	err := page.Execute(&html, map[string]any{
		"S": s, "Groups": groups, "Banner": text, "Overall": s.Overall, "Colours": colours, "Words": Words, "States": stateWords,
		"Names": names, "Base": base, "Report": sharedNotice, "Generated": s.Generated.Format(time.RFC3339), "CSS": template.CSS(s.Page.CustomCSS),
		"Accent": template.CSS(safeColour(s.Page.Theme.Colour)),
	})
	if err != nil {
		return nil, err
	}
	f.put("index.html", "text/html; charset=utf-8", html.Bytes())

	// status.json (27.12): CORS *, for widgets and other tools
	comps := []map[string]any{}
	for _, c := range s.Components {
		comps = append(comps, map[string]any{"id": c.ID, "name": c.Name, "group": nullIfEmpty(c.Group), "status": c.Status, "uptime": map[string]any{"30d": c.Uptime30, "90d": c.Uptime90}})
	}
	active := append([]Incident{}, s.Active...)
	j, _ := json.MarshalIndent(map[string]any{
		"page": map[string]any{"name": s.Page.Name, "url": base}, "generated_at": s.Generated.Format(time.RFC3339), "overall": s.Overall,
		"components": comps, "active_incidents": nonNil(active), "scheduled_maintenance": nonNil(s.Maintenance),
	}, "", "  ")
	f.put("status.json", "application/json", j)

	atom, rss := feeds(s, base, names)
	f.put("feed.atom", "application/atom+xml; charset=utf-8", atom)
	f.put("feed.rss", "application/rss+xml; charset=utf-8", rss)
	f.put("badge.svg", "image/svg+xml", badge("status", strings.ToLower(Words[s.Overall]), colours[s.Overall]))
	for _, c := range s.Components {
		f.put("badge/"+c.ID+".svg", "image/svg+xml", badge(c.Name, strings.ToLower(Words[c.Status]), colours[c.Status]))
	}
	return f, nil
}

func nonNil(x []Incident) []Incident {
	if x == nil {
		return []Incident{}
	}
	return x
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func safeColour(c string) string {
	c = strings.TrimSpace(c)
	if len(c) == 7 && c[0] == '#' {
		for _, r := range c[1:] {
			if !strings.ContainsRune("0123456789abcdefABCDEF", r) {
				return "#2563eb"
			}
		}
		return c
	}
	return "#2563eb"
}

/* ── feeds: every incident update, newest first ── */

func feeds(s Snapshot, base string, names map[string]string) ([]byte, []byte) {
	type entry struct {
		id, title, body string
		at              time.Time
	}
	var es []entry
	for _, list := range [][]Incident{s.Active, s.Maintenance, s.Past} {
		for _, i := range list {
			for _, u := range i.Updates {
				es = append(es, entry{i.ID + "/" + u.At, i.Title + ": " + stateWords[u.State], u.Body, parse(u.At)})
			}
		}
	}
	type link struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr,omitempty"`
	}
	type aEntry struct {
		ID      string `xml:"id"`
		Title   string `xml:"title"`
		Updated string `xml:"updated"`
		Content string `xml:"content"`
		Link    link   `xml:"link"`
	}
	type aFeed struct {
		XMLName xml.Name `xml:"http://www.w3.org/2005/Atom feed"`
		ID      string   `xml:"id"`
		Title   string   `xml:"title"`
		Updated string   `xml:"updated"`
		Link    []link   `xml:"link"`
		Entries []aEntry `xml:"entry"`
	}
	af := aFeed{ID: base, Title: s.Page.Name, Updated: s.Generated.Format(time.RFC3339), Link: []link{{Href: base}, {Href: base + "/feed.atom", Rel: "self"}}}
	type rItem struct {
		GUID    string `xml:"guid"`
		Title   string `xml:"title"`
		PubDate string `xml:"pubDate"`
		Desc    string `xml:"description"`
		Link    string `xml:"link"`
	}
	type rss struct {
		XMLName xml.Name `xml:"rss"`
		Version string   `xml:"version,attr"`
		Title   string   `xml:"channel>title"`
		Link    string   `xml:"channel>link"`
		Desc    string   `xml:"channel>description"`
		Items   []rItem  `xml:"channel>item"`
	}
	rf := rss{Version: "2.0", Title: s.Page.Name, Link: base, Desc: "Status updates for " + s.Page.Name}
	for _, e := range es {
		af.Entries = append(af.Entries, aEntry{ID: base + "#" + e.id, Title: e.title, Updated: e.at.Format(time.RFC3339), Content: e.body, Link: link{Href: base}})
		rf.Items = append(rf.Items, rItem{GUID: base + "#" + e.id, Title: e.title, PubDate: e.at.Format(time.RFC1123Z), Desc: e.body, Link: base})
	}
	a, _ := xml.MarshalIndent(af, "", "  ")
	r, _ := xml.MarshalIndent(rf, "", "  ")
	return append([]byte(xml.Header), a...), append([]byte(xml.Header), r...)
}

/* ── badge: "label | value" in the status colour ── */

func badge(label, value, colour string) []byte {
	w := func(s string) int { return 7*len(s) + 12 }
	lw, vw := w(label), w(value)
	esc := func(s string) string { return template.HTMLEscapeString(s) }
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s"><title>%s: %s</title>`+
		`<clipPath id="r"><rect width="%d" height="20" rx="4"/></clipPath><g clip-path="url(#r)"><rect width="%d" height="20" fill="#555"/><rect x="%d" width="%d" height="20" fill="%s"/></g>`+
		`<g fill="#fff" font-family="-apple-system,Segoe UI,Helvetica,Arial,sans-serif" font-size="11"><text x="%d" y="14">%s</text><text x="%d" y="14">%s</text></g></svg>`,
		lw+vw, esc(label), esc(value), esc(label), esc(value), lw+vw, lw, lw, vw, colour, 6, esc(label), lw+6, esc(value)))
}

/* ── the page: system fonts only (no visitor IP goes to a font host), no script needed to read it ── */

var page = template.Must(template.New("p").Funcs(template.FuncMap{
	"date": func(s string) string {
		t := parse(s)
		if t.IsZero() {
			return ""
		}
		return t.Format("2 Jan 2006, 15:04 UTC")
	},
	"day": func(s string) string {
		t, _ := time.Parse("2006-01-02", s)
		return t.Format("Mon 2 Jan")
	},
	"pct": func(v *float64) string {
		if v == nil {
			return ""
		}
		if *v >= 99.995 {
			return "100%"
		}
		return fmt.Sprintf("%.2f%%", *v)
	},
	"colour": func(s string) template.CSS { return template.CSS(colours[s]) },
	"lower":  strings.ToLower,
	"recent": func(i int) bool { return i >= 60 },
}).Parse(`<!doctype html>
<html lang="en"{{if eq .S.Page.Theme.Mode "dark"}} data-theme="dark"{{else if eq .S.Page.Theme.Mode "light"}} data-theme="light"{{end}}>
<head>
<meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.S.Page.Name}}: {{.Banner}}</title>
<meta name="description" content="{{.Banner}}. Live status of {{.S.Page.Name}}.">
<link rel="alternate" type="application/atom+xml" title="{{.S.Page.Name}}" href="{{.Base}}/feed.atom">
<link rel="alternate" type="application/rss+xml" title="{{.S.Page.Name}}" href="{{.Base}}/feed.rss">
<style>
:root{--bg:#fff;--fg:#111827;--fg2:#4b5563;--fg3:#9ca3af;--line:#eceef1;--panel:#fff;--soft:#f6f7f9;--none:#e9ebee;--accent:{{.Accent}};color-scheme:light}
@media (prefers-color-scheme:dark){:root:not([data-theme=light]){--bg:#0b0c0e;--fg:#f3f4f6;--fg2:#a1a1aa;--fg3:#71717a;--line:#1f2125;--panel:#121316;--soft:#16181b;--none:#24262b;color-scheme:dark}}
:root[data-theme=dark]{--bg:#0b0c0e;--fg:#f3f4f6;--fg2:#a1a1aa;--fg3:#71717a;--line:#1f2125;--panel:#121316;--soft:#16181b;--none:#24262b;color-scheme:dark}
*{box-sizing:border-box}html{-webkit-font-smoothing:antialiased;-webkit-text-size-adjust:100%}
body{margin:0;background:var(--bg);color:var(--fg);font:15px/1.55 -apple-system,BlinkMacSystemFont,"Segoe UI",Inter,Roboto,Helvetica,Arial,sans-serif}
main{max-width:720px;margin:0 auto;padding:40px 16px 64px}
header{display:flex;align-items:center;justify-content:space-between;gap:16px;margin-bottom:28px}
.brand{display:flex;align-items:center;gap:10px;font-weight:600;font-size:17px;letter-spacing:-.01em;color:var(--fg);text-decoration:none}
.brand img{height:28px;width:auto}
.btn{appearance:none;border:0;background:var(--accent);color:#fff;font:inherit;font-size:14px;font-weight:500;padding:8px 14px;border-radius:8px;cursor:pointer;text-decoration:none;transition:scale .15s}
.btn:active{scale:.97}
.banner{display:flex;align-items:center;gap:12px;padding:16px 18px;border-radius:12px;background:var(--soft);box-shadow:0 0 0 1px var(--line);font-weight:600;font-size:17px;letter-spacing:-.01em}
.dot{width:10px;height:10px;border-radius:50%;flex:none}
.banner .dot{width:12px;height:12px}
.ok-pulse{box-shadow:0 0 0 4px color-mix(in oklab,currentColor 18%,transparent)}
.stale{color:var(--fg2)}
section{margin-top:36px}
h2{font-size:13px;font-weight:600;letter-spacing:.02em;text-transform:uppercase;color:var(--fg3);margin:0 0 10px}
.card{border-radius:12px;background:var(--panel);box-shadow:0 0 0 1px var(--line),0 1px 2px rgba(0,0,0,.04);overflow:hidden}
.row{padding:16px 18px;border-top:1px solid var(--line)}.row:first-child{border-top:0}
.row-head{display:flex;align-items:baseline;justify-content:space-between;gap:12px}
.name{font-weight:500}.desc{color:var(--fg2);font-size:13px;margin-top:2px}
.state{font-size:13px;font-weight:500;white-space:nowrap}
.group{padding:12px 18px 0;font-size:13px;font-weight:600;color:var(--fg2);display:flex;justify-content:space-between}
.bars{display:flex;gap:2px;height:30px;margin-top:12px}
.bars span{flex:1;border-radius:2px;min-width:0;position:relative}
.bars span:hover{opacity:.7}
.bars span[title]:hover::after{content:attr(title);position:absolute;bottom:calc(100% + 8px);left:50%;translate:-50% 0;white-space:nowrap;background:var(--fg);color:var(--bg);font-size:12px;padding:4px 8px;border-radius:6px;pointer-events:none;z-index:2}
.bars-foot{display:flex;justify-content:space-between;color:var(--fg3);font-size:12px;margin-top:6px}
.inc{padding:16px 18px;border-top:1px solid var(--line)}.inc:first-child{border-top:0}
.inc-title{font-weight:600}.inc-meta{color:var(--fg3);font-size:13px}
.upd{margin-top:10px;display:grid;grid-template-columns:110px 1fr;gap:12px;font-size:14px}
.upd b{font-weight:600}.upd p{margin:0;color:var(--fg2);white-space:pre-wrap}
.active{box-shadow:0 0 0 1px color-mix(in oklab,var(--c) 40%,var(--line));}
.active .inc-title{color:var(--c)}
.muted{color:var(--fg2)}
form.sub{display:flex;gap:8px;flex-wrap:wrap}
input[type=email],input[type=password]{flex:1;min-width:200px;font:inherit;font-size:14px;padding:8px 12px;border-radius:8px;border:0;box-shadow:inset 0 0 0 1px var(--line);background:var(--panel);color:var(--fg)}
input:focus-visible{outline:2px solid var(--accent);outline-offset:1px}
footer{margin-top:48px;color:var(--fg3);font-size:13px;display:flex;flex-wrap:wrap;gap:6px 16px;justify-content:space-between}
footer a{color:inherit}
details summary{cursor:pointer}
@media (max-width:640px){.bars span:nth-child(-n+60){display:none}.upd{grid-template-columns:1fr;gap:2px}}
@media (prefers-reduced-motion:reduce){*{transition:none!important}}
{{.CSS}}
</style>
</head>
<body>
<main>
<header>
  <a class="brand" href="{{if .S.Page.Theme.Website}}{{.S.Page.Theme.Website}}{{else}}{{.Base}}{{end}}">{{if .S.Page.Theme.LogoURL}}<img src="{{.S.Page.Theme.LogoURL}}" alt="{{.S.Page.Name}}">{{else}}{{.S.Page.Name}}{{end}}</a>
  <a class="btn" href="#subscribe">Get updates</a>
</header>

<div class="banner" id="banner" data-overall="{{.Overall}}" style="color:{{index .Colours .Overall}}">
  <span class="dot ok-pulse" style="background:{{index .Colours .Overall}}"></span>
  <span style="color:var(--fg)" id="banner-text">{{.Banner}}</span>
</div>

{{range .S.Active}}
<section class="card active" style="--c:{{if eq .Impact "critical"}}#dc2626{{else if eq .Impact "major"}}#ea580c{{else}}#ca8a04{{end}};margin-top:16px">
  <div class="inc">
    <div class="inc-title">{{.Title}}</div>
    <div class="inc-meta">{{range $i, $c := .Components}}{{if $i}}, {{end}}{{index $.Names $c}}{{end}}</div>
    {{range .Updates}}<div class="upd"><b>{{index $.States .State}}</b><p>{{.Body}}<br><span class="muted" style="font-size:12px"><time datetime="{{.At}}">{{date .At}}</time></span></p></div>{{end}}
  </div>
</section>
{{end}}

{{if .S.Maintenance}}
<section>
  <h2>Maintenance</h2>
  <div class="card">{{range .S.Maintenance}}
    <div class="inc"><div class="inc-title">{{.Title}}</div><div class="inc-meta">{{date .StartsAt}} to {{date .EndsAt}}</div>
    {{range .Updates}}<div class="upd"><b>{{index $.States .State}}</b><p>{{.Body}}</p></div>{{end}}</div>
  {{end}}</div>
</section>
{{end}}

{{if .Groups}}
<section>
  <h2>Systems</h2>
  <div class="card">
  {{range .Groups}}
    {{if .Name}}<div class="group"><span>{{.Name}}</span><span style="color:{{index $.Colours .Status}}">{{index $.Words .Status}}</span></div>{{end}}
    {{range .Components}}
    <div class="row">
      <div class="row-head">
        <div><div class="name">{{.Name}}</div>{{if .Description}}<div class="desc">{{.Description}}</div>{{end}}</div>
        <div class="state" style="color:{{index $.Colours .Status}}">{{index $.Words .Status}}</div>
      </div>
      {{if .ShowUptime}}
      <div class="bars" role="img" aria-label="{{.Name}}: {{pct .Uptime90}} uptime over 90 days">{{range .Days}}<span style="background:{{colour .Status}}" title="{{day .Date}}: {{if eq .Status "none"}}No data{{else}}{{.Note}}{{end}}"></span>{{end}}</div>
      <div class="bars-foot"><span>90 days ago</span><span>{{if .Uptime90}}{{pct .Uptime90}} uptime{{end}}</span><span>Today</span></div>
      {{end}}
    </div>
    {{end}}
  {{end}}
  </div>
</section>
{{end}}

<section>
  <h2>Past incidents</h2>
  {{if .S.Past}}<div class="card">{{range .S.Past}}
    <div class="inc"><div class="inc-title">{{.Title}}</div><div class="inc-meta">{{date .CreatedAt}}{{if .ResolvedAt}}, resolved {{date .ResolvedAt}}{{end}}</div>
    {{range .Updates}}<div class="upd"><b>{{index $.States .State}}</b><p>{{.Body}}</p></div>{{end}}</div>
  {{end}}</div>{{else}}<p class="muted" style="margin:0">No incidents in the last 14 days.</p>{{end}}
</section>

<section id="subscribe">
  <h2>Get updates</h2>
  <form class="sub" method="post" action="{{.Base}}/subscribe">
    <input type="email" name="email" placeholder="you@example.com" required aria-label="Your email">
    <button class="btn" type="submit">Subscribe</button>
  </form>
  <p class="muted" style="font-size:13px;margin:8px 0 0">We email you when something goes wrong and when it is fixed. Or follow the <a href="{{.Base}}/feed.atom" style="color:inherit">Atom</a> or <a href="{{.Base}}/feed.rss" style="color:inherit">RSS</a> feed.</p>
</section>

<footer>
  <span>{{if .S.Page.Theme.Footer}}{{.S.Page.Theme.Footer}} · {{end}}Updated <time id="gen" datetime="{{.Generated}}">{{date .Generated}}</time></span>
  <details><summary>How we calculate uptime</summary><p style="margin:6px 0 0;max-width:420px">Each day starts at 100%. Time in a major outage counts in full; time in a partial outage counts half. Maintenance and slow periods do not count as downtime.</p></details>
  {{if .S.Page.PoweredBy}}<span>Powered by <a href="https://clearlook.dev" style="color:inherit">Clearlook</a></span>{{end}}
  {{if .Report}}<span>Hosted on Clearlook's free server · <a href="{{.Report}}{{.Base}}" style="color:inherit">Report this page</a></span>{{end}}
</footer>
</main>
<script>
/* relative times, and honest staleness: a copy over 10 minutes old cannot claim all is well (27.8) */
(function(){var g=document.getElementById('gen'),b=document.getElementById('banner'),t=document.getElementById('banner-text');if(!g)return;var at=Date.parse(g.getAttribute('datetime'));
function tick(){var m=Math.round((Date.now()-at)/60000);g.textContent=m<1?'just now':m+' minute'+(m===1?'':'s')+' ago';
if(m>10&&b.dataset.overall==='operational'){b.style.color='#9ca3af';b.firstElementChild.style.background='#9ca3af';t.textContent='Status unknown since '+new Date(at).toLocaleTimeString([], {hour:'2-digit',minute:'2-digit'})+'. Our monitoring may be down.'}}
tick();setInterval(tick,30000);setTimeout(function(){location.reload()},120000)})();
</script>
</body>
</html>`))
