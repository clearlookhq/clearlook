package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * RECORDINGS
 *
 * Each recorded session is replayed page by page: a Meta event
 * and a full DOM snapshot of a small, styled page of the made-up
 * site, then the mouse travelling to the things people click,
 * the clicks, scrolling and masked typing, and a console error
 * where an error happened. One chunk per page, sent to /v1/r.
 * ───────────────────────────────────────────────────────── */

type node = map[string]any

type dom struct {
	next    int
	targets map[string]target
	mobile  bool
	w       int
}

type target struct {
	id   int
	x, y float64 // where it sits, in page px
}

func (d *dom) id() int { d.next++; return d.next }

func (d *dom) el(tag string, attrs map[string]string, kids ...node) node {
	if attrs == nil {
		attrs = map[string]string{}
	}
	a := map[string]any{}
	for k, v := range attrs {
		a[k] = v
	}
	if kids == nil {
		kids = []node{}
	}
	return node{"type": 2, "tagName": tag, "attributes": a, "childNodes": kids, "id": d.id()}
}

func (d *dom) tx(s string) node { return node{"type": 3, "textContent": s, "id": d.id()} }

// mark names an element as something to click, at a desktop and a phone position
func (d *dom) mark(name string, n node, dx, dy, mx, my float64) node {
	x, y := dx*float64(d.w), dy
	if d.mobile {
		x, y = mx*float64(d.w), my
	}
	d.targets[name] = target{n["id"].(int), x, y}
	return n
}

const css = `*{box-sizing:border-box;margin:0}body{font:15px/1.55 -apple-system,BlinkMacSystemFont,"Inter","Segoe UI",sans-serif;color:#1d1b22;background:#fbfaf8}
a{color:inherit;text-decoration:none}nav{height:64px;display:flex;align-items:center;gap:28px;padding:0 40px;border-bottom:1px solid #eceae6;background:#fff}
.logo{font-weight:650;font-size:17px;display:flex;align-items:center;gap:8px}.logo i{width:22px;height:22px;border-radius:7px;background:linear-gradient(135deg,#ff7a45,#e0457b)}
nav .links{display:flex;gap:24px;margin:0 auto;color:#5d5965}.btn{display:inline-flex;align-items:center;justify-content:center;height:44px;padding:0 22px;border-radius:999px;font-weight:550;border:0;font:inherit;cursor:pointer}
.btn.primary{background:#1d1b22;color:#fff}.btn.secondary{background:#fff;box-shadow:inset 0 0 0 1px #dedbd5}.btn.small{height:36px;padding:0 16px;background:#1d1b22;color:#fff}
.hero{text-align:center;padding:110px 24px 70px}.hero h1{font-size:56px;line-height:1.05;letter-spacing:-.03em;font-weight:650;max-width:760px;margin:0 auto}
.hero p{color:#6a6672;font-size:19px;margin:18px auto 30px;max-width:560px}.hero .row{display:flex;gap:14px;justify-content:center}
.grid{display:grid;grid-template-columns:repeat(3,1fr);gap:20px;max-width:1100px;margin:30px auto 80px;padding:0 24px}.card{background:#fff;border-radius:18px;padding:26px;box-shadow:0 0 0 1px #eceae6,0 8px 24px -12px rgba(0,0,0,.12);min-height:170px}
.card b{display:block;font-size:17px;margin-bottom:6px}.card span{color:#6a6672}.shot{max-width:1000px;height:360px;margin:0 auto;border-radius:20px;background:linear-gradient(180deg,#fff,#f1eee9);box-shadow:0 0 0 1px #e6e2dc,0 30px 60px -30px rgba(40,20,60,.35)}
footer{padding:50px 40px;color:#8b8792;border-top:1px solid #eceae6;display:flex;gap:28px}h2{font-size:34px;letter-spacing:-.02em;text-align:center;margin-top:60px}
.toggle{display:flex;justify-content:center;margin:22px 0}.toggle span{display:flex;gap:4px;padding:4px;border-radius:999px;background:#efece7}.toggle button{border:0;border-radius:999px;padding:8px 16px;font:inherit;background:transparent}.toggle button.on{background:#fff;box-shadow:0 1px 2px rgba(0,0,0,.1)}
.plans{display:grid;grid-template-columns:repeat(3,1fr);gap:20px;max-width:1100px;margin:0 auto;padding:0 24px}.plan{background:#fff;border-radius:22px;padding:30px;box-shadow:0 0 0 1px #eceae6;min-height:420px;display:flex;flex-direction:column;gap:10px}
.plan.best{box-shadow:0 0 0 2px #1d1b22}.plan .price{font-size:40px;font-weight:650}.plan ul{padding-left:18px;color:#5d5965;flex:1}.plan .btn{width:100%}
details{max-width:700px;margin:60px auto;background:#fff;border-radius:14px;padding:18px 22px;box-shadow:0 0 0 1px #eceae6}
.auth{max-width:400px;margin:90px auto;background:#fff;border-radius:22px;padding:32px;box-shadow:0 0 0 1px #eceae6,0 20px 40px -24px rgba(0,0,0,.2)}.auth h1{font-size:24px;margin-bottom:18px}
.auth .google{width:100%;background:#fff;box-shadow:inset 0 0 0 1px #dedbd5}.auth hr{border:0;border-top:1px solid #eceae6;margin:22px 0}.auth label{display:block;font-size:13px;color:#6a6672;margin:10px 0 4px}
.auth input{width:100%;height:42px;border-radius:10px;border:1px solid #dedbd5;padding:0 12px;font:inherit}.auth button[type=submit]{width:100%;margin-top:18px}.auth p{margin-top:16px;text-align:center;color:#6a6672}
article{max-width:680px;margin:70px auto;padding:0 24px}article h1{font-size:42px;line-height:1.1;letter-spacing:-.02em}article p{margin:18px 0;color:#3d3a44;font-size:17px}article a{text-decoration:underline}
aside{max-width:680px;margin:0 auto 80px;padding:26px;border-radius:18px;background:#1d1b22;color:#fff;display:flex;align-items:center;justify-content:space-between}aside .btn{background:#fff;color:#1d1b22}
.app{display:grid;grid-template-columns:232px 1fr;min-height:100vh}.side{background:#f3f1ed;padding:18px 14px;display:flex;flex-direction:column;gap:4px}.side a{padding:8px 10px;border-radius:9px;color:#5d5965}.side a.on{background:#fff;color:#1d1b22;box-shadow:0 1px 2px rgba(0,0,0,.06)}
.main{padding:26px 36px}.top{display:flex;align-items:center;justify-content:space-between;margin-bottom:22px}.top h1{font-size:22px}.rows{background:#fff;border-radius:16px;box-shadow:0 0 0 1px #eceae6}
.r{display:flex;align-items:center;gap:12px;height:56px;padding:0 18px;border-top:1px solid #f0eee9}.r:first-child{border:0}.r i{width:18px;height:18px;border-radius:6px;border:1.5px solid #c9c5bd}.r em{margin-left:auto;font-style:normal;font-size:13px;color:#8b8792}
@media (max-width:700px){nav{padding:0 18px}nav .links{display:none}nav .btn.small{margin-left:auto}.hero{padding:70px 20px 40px}.hero h1{font-size:38px}.hero .row{flex-direction:column;align-items:center}
.grid,.plans{grid-template-columns:1fr}.shot{height:220px;margin:0 16px}.app{grid-template-columns:1fr}.side{display:none}.main{padding:18px}.auth{margin:40px 16px}footer{flex-direction:column}}`

func (d *dom) nav(page string) node {
	links := []node{}
	for _, l := range [][2]string{{"/features", "Features"}, {"/pricing", "Pricing"}, {"/customers", "Customers"}, {"/blog", "Blog"}, {"/docs", "Docs"}} {
		a := d.el("a", map[string]string{"href": l[0]}, d.tx(l[1]))
		if l[0] == "/pricing" {
			d.mark("nav-pricing", a, 0.47, 32, 0.9, 30)
		}
		links = append(links, a)
	}
	return d.el("nav", nil,
		d.el("a", map[string]string{"class": "logo", "href": "/"}, d.el("i", nil), d.tx("Tandem")),
		d.el("div", map[string]string{"class": "links"}, links...),
		d.el("a", map[string]string{"href": "/login"}, d.tx("Sign in")),
		d.mark("nav-cta", d.el("a", map[string]string{"class": "btn small", "href": "/signup"}, d.tx("Start free")), 0.93, 32, 0.9, 30),
	)
}

func (d *dom) footer() node {
	return d.el("footer", nil, d.tx("© Tandem"), d.el("a", map[string]string{"href": "/about"}, d.tx("About")), d.el("a", map[string]string{"href": "/changelog"}, d.tx("Changelog")))
}

// page builds the document for a path. Unknown marketing paths get an article.
func page(path string, ag agent) (node, *dom) {
	d := &dom{targets: map[string]target{}, mobile: ag.mobile, w: ag.w}
	doc := node{"type": 0, "id": d.id()}
	doctype := node{"type": 1, "name": "html", "publicId": "", "systemId": "", "id": d.id()}
	head := d.el("head", nil, d.el("meta", map[string]string{"charset": "utf-8"}), d.el("title", nil, d.tx(titles[path])),
		d.el("style", nil, node{"type": 3, "textContent": css, "isStyle": true, "id": d.id()}))
	var body node
	switch {
	case path == "/" || path == "/features" || strings.HasPrefix(path, "/features/") || path == "/customers":
		h1 := map[string]string{"/": "Plan work together, without the busywork", "/features": "Everything a small team needs to ship", "/customers": "Teams that ship with Tandem"}[path]
		if h1 == "" {
			h1 = strings.TrimSuffix(titles[path], " | Tandem")
		}
		cards := []node{}
		for i, c := range [][2]string{{"Timeline", "See every project on one calm timeline."}, {"Automations", "Move work forward when things change."}, {"Inbox", "One place for what needs you today."}} {
			n := d.el("div", map[string]string{"class": "card"}, d.el("b", nil, d.tx(c[0])), d.el("span", nil, d.tx(c[1])))
			d.mark(fmt.Sprintf("card-%d", i), n, []float64{0.245, 0.5, 0.755}[i], 640, 0.5, 700+float64(i)*200)
			cards = append(cards, n)
		}
		body = d.el("body", nil, d.nav(path),
			d.el("section", map[string]string{"class": "hero"},
				d.el("h1", nil, d.tx(h1)),
				d.el("p", nil, d.tx("Tandem keeps projects, tasks and the people doing them in one place, so nothing slips.")),
				d.el("div", map[string]string{"class": "row"},
					d.mark("hero-cta", d.el("a", map[string]string{"class": "btn primary", "href": "/signup"}, d.tx("Start free")), 0.44, 352, 0.5, 430),
					d.mark("hero-demo", d.el("a", map[string]string{"class": "btn secondary", "href": "/customers"}, d.tx("See how teams use it")), 0.56, 352, 0.5, 486))),
			d.el("div", map[string]string{"class": "grid"}, cards...),
			d.el("div", map[string]string{"class": "shot"}),
			d.footer())
	case path == "/pricing":
		plans := []node{}
		for i, p := range [][3]string{{"Free", "$0", "For trying it out"}, {"Pro", "$12", "Per seat, per month"}, {"Team", "$24", "Per seat, per month"}} {
			cls := "plan"
			if i == 1 {
				cls += " best"
			}
			btn := d.el("a", map[string]string{"class": "btn primary", "href": "/signup"}, d.tx("Choose "+p[0]))
			d.mark(fmt.Sprintf("plan-%d", i), btn, []float64{0.23, 0.5, 0.77}[i], 640, 0.5, []float64{640, 1010, 1380}[i])
			plans = append(plans, d.el("div", map[string]string{"class": cls}, d.el("b", nil, d.tx(p[0])), d.el("div", map[string]string{"class": "price"}, d.tx(p[1])),
				d.el("span", nil, d.tx(p[2])), d.el("ul", nil, d.el("li", nil, d.tx("Unlimited projects")), d.el("li", nil, d.tx("Timeline and inbox")), d.el("li", nil, d.tx("Automations"))), btn))
		}
		body = d.el("body", nil, d.nav(path), d.el("h2", nil, d.tx("Simple pricing")),
			d.el("div", map[string]string{"class": "toggle"}, d.el("span", nil, d.el("button", map[string]string{"class": "on"}, d.tx("Monthly")),
				d.mark("toggle", d.el("button", nil, d.tx("Yearly, save 20%")), 0.53, 200, 0.5, 220))),
			d.el("div", map[string]string{"class": "plans"}, plans...),
			d.mark("faq", d.el("details", nil, d.el("summary", nil, d.tx("Can I change plans later?")), d.el("p", nil, d.tx("Yes, any time."))), 0.5, 860, 0.5, 1660),
			d.footer())
	case path == "/signup" || path == "/login":
		title, cta := "Create your account", "Create account"
		if path == "/login" {
			title, cta = "Welcome back", "Sign in"
		}
		body = d.el("body", nil, d.nav(path), d.el("form", map[string]string{"class": "auth"},
			d.el("h1", nil, d.tx(title)),
			d.mark("google", d.el("button", map[string]string{"class": "btn google", "type": "button"}, d.tx("Continue with Google")), 0.5, 250, 0.5, 250),
			d.el("hr", nil),
			d.el("label", nil, d.tx("Work email")), d.mark("email", d.el("input", map[string]string{"name": "email", "type": "email", "value": ""}), 0.5, 380, 0.5, 380),
			d.el("label", nil, d.tx("Password")), d.mark("password", d.el("input", map[string]string{"name": "password", "type": "password", "value": ""}), 0.5, 450, 0.5, 450),
			d.mark("submit", d.el("button", map[string]string{"class": "btn primary", "type": "submit"}, d.tx(cta)), 0.5, 520, 0.5, 520),
			d.el("p", nil, d.tx("Have an account? "), d.el("a", map[string]string{"href": "/login"}, d.tx("Sign in")))))
	case strings.HasPrefix(path, "/app") || path == "/onboarding":
		side := []node{}
		for _, l := range [][2]string{{"/app", "Home"}, {"/app/inbox", "Inbox"}, {"/app/projects", "Projects"}, {"/app/settings", "Settings"}} {
			cls := ""
			if l[0] == path || (l[0] == "/app/projects" && strings.HasPrefix(path, "/app/projects")) {
				cls = "on"
			}
			side = append(side, d.el("a", map[string]string{"href": l[0], "class": cls}, d.tx(l[1])))
		}
		rows := []node{}
		for i, t := range []string{"Write the launch post", "Review pricing copy", "Fix the signup email", "Plan the Q1 offsite", "Ship timeline filters", "Interview three customers"} {
			r := d.el("div", map[string]string{"class": "r"}, d.el("i", nil), d.tx(t), d.el("em", nil, d.tx([]string{"Today", "Tomorrow", "Fri", "Mon", "Next week", "Dec 4"}[i])))
			d.mark(fmt.Sprintf("row-%d", i), r, 0.45, 150+56*float64(i), 0.5, 130+56*float64(i))
			rows = append(rows, r)
		}
		h := strings.TrimSuffix(titles[path], " | Tandem")
		body = d.el("body", nil, d.el("div", map[string]string{"class": "app"},
			d.el("div", map[string]string{"class": "side"}, append([]node{d.el("div", map[string]string{"class": "logo"}, d.el("i", nil), d.tx("Tandem"))}, side...)...),
			d.el("div", map[string]string{"class": "main"},
				d.el("div", map[string]string{"class": "top"}, d.el("h1", nil, d.tx(h)), d.mark("new", d.el("button", map[string]string{"class": "btn small"}, d.tx("New task")), 0.92, 50, 0.8, 40)),
				d.el("div", map[string]string{"class": "rows"}, rows...))))
	default:
		h := strings.TrimSuffix(titles[path], " | Tandem")
		if h == "" {
			h = "Tandem"
		}
		paras := []node{d.el("h1", nil, d.tx(h))}
		for _, p := range []string{
			"Most teams do not need more process. They need fewer places to look, and a clear picture of what is next.",
			"We tried standups in chat, in docs and on calls. What stuck was a short written note, read before the day starts.",
			"Here is the template we use, and how we keep it to five minutes a day.",
			"Tandem 1.5 brings automations to every plan, faster timelines, and a new inbox.",
		} {
			paras = append(paras, d.el("p", nil, d.tx(p)))
		}
		paras = append(paras, d.mark("inline", d.el("a", map[string]string{"href": "/pricing"}, d.tx("See plans")), 0.42, 560, 0.4, 700))
		body = d.el("body", nil, d.nav(path), d.el("article", nil, paras...),
			d.el("aside", nil, d.tx("Try Tandem with your team"), d.mark("aside", d.el("a", map[string]string{"class": "btn", "href": "/signup"}, d.tx("Start free")), 0.5, 980, 0.5, 1600)),
			d.footer())
	}
	html := d.el("html", map[string]string{"lang": "en"}, head, body)
	doc["childNodes"] = []node{doctype, html}
	return doc, d
}

// what people do on a page: names of marked things, in order
func plan(path string, mobile bool, last bool, rng func() float64) []string {
	switch {
	case path == "/":
		if rng() < 0.5 {
			return []string{"card-0", "card-1", "hero-cta"}
		}
		return []string{"nav-pricing"}
	case path == "/pricing":
		return []string{"toggle", "plan-1"}
	case path == "/signup":
		return []string{"email", "password", "submit"}
	case path == "/login":
		return []string{"email", "password", "submit"}
	case strings.HasPrefix(path, "/app"):
		return []string{"row-1", "row-3", "new"}
	case path == "/onboarding":
		return []string{"row-0", "new"}
	case path == "/features" || strings.HasPrefix(path, "/features/") || path == "/customers":
		return []string{"card-0", "card-2", "hero-cta"}
	}
	return []string{"inline", "aside"}
}

type request struct {
	path, kind string
	ms, size   int
	api        bool
}

// pageRequests: what loading a page of the made-up site fetches
func pageRequests(path string) []request {
	rs := []request{{path, "navigation", 180, 14_200, false}, {"/assets/app-3f9c1a.js", "script", 90, 182_400, false}, {"/assets/app-77d2.css", "stylesheet", 40, 21_800, false}}
	if strings.HasPrefix(path, "/app") || path == "/onboarding" {
		rs = append(rs, request{"/api/me", "fetch", 60, 1_100, true}, request{"/api/projects", "fetch", 110, 8_600, true}, request{"/api/tasks?due=week", "fetch", 140, 12_300, true})
	} else {
		rs = append(rs, request{"/fonts/inter-var.woff2", "font", 70, 98_000, false}, request{"/images/hero.webp", "img", 120, 64_500, false})
	}
	return rs
}

type rr struct {
	Type      int   `json:"type"`
	Data      any   `json:"data"`
	Timestamp int64 `json:"timestamp"`
}

func (g *gen) recordings(ctx context.Context) error {
	for _, s := range g.recs {
		for i, v := range s.pages {
			end := g.now
			if i+1 < len(s.pages) {
				end = s.pages[i+1].at.Add(-300 * time.Millisecond)
			} else {
				end = v.at.Add(time.Duration(15+g.r.IntN(40)) * time.Second)
			}
			if end.After(g.now) {
				end = g.now
			}
			evs := g.pageEvents(s, v, end, i == len(s.pages)-1)
			body, _ := json.Marshal(evs)
			url := fmt.Sprintf("/v1/r?k=%s&s=%s&w=main&q=%d", g.key, s.sid, i)
			if err := g.post(ctx, url, nil, body, s.ag, s.cc, s.ip, v.at); err != nil {
				return err
			}
		}
	}
	return nil
}

func (g *gen) pageEvents(s *recSession, v visit, end time.Time, last bool) []rr {
	t := v.at.UnixMilli()
	stop := end.UnixMilli()
	doc, d := page(v.path, s.ag)
	evs := []rr{
		{4, map[string]any{"href": Site + v.path, "width": s.ag.w, "height": s.ag.h}, t},
		{2, map[string]any{"node": doc, "initialOffset": map[string]int{"top": 0, "left": 0}}, t + 5},
	}
	x, y := float64(s.ag.w)*0.5, float64(s.ag.h)*0.6
	scroll := 0.0
	at := t + 600
	steps := plan(v.path, s.ag.mobile, last, g.r.Float64)
	for _, name := range steps {
		tg, ok := d.targets[name]
		if !ok || at >= stop {
			continue
		}
		// scroll so the thing is in view
		if want := math.Max(0, tg.y-float64(s.ag.h)*0.45); math.Abs(want-scroll) > 40 {
			for k := 1; k <= 6 && at < stop; k++ {
				sy := scroll + (want-scroll)*float64(k)/6
				evs = append(evs, rr{3, map[string]any{"source": 3, "id": 1, "x": 0, "y": int(sy)}, at})
				at += 70
			}
			scroll = want
		}
		// the pointer travels there (not on phones)
		ty := tg.y - scroll
		if !s.ag.mobile {
			dur := 500 + g.r.IntN(600)
			var pos []map[string]any
			n := dur / 50
			for k := 1; k <= n; k++ {
				f := float64(k) / float64(n)
				e := f * f * (3 - 2*f)
				px := x + (tg.x-x)*e + math.Sin(f*math.Pi)*18
				py := y + (ty-y)*e - math.Sin(f*math.Pi)*12
				pos = append(pos, map[string]any{"x": int(px), "y": int(py), "id": tg.id, "timeOffset": (k - n) * 50})
			}
			at += int64(dur)
			evs = append(evs, rr{3, map[string]any{"source": 1, "positions": pos}, at})
		} else {
			at += 400 + int64(g.r.IntN(500))
		}
		x, y = tg.x, ty
		if at >= stop {
			break
		}
		evs = append(evs, rr{3, map[string]any{"source": 2, "type": 1, "id": tg.id, "x": int(x), "y": int(y)}, at},
			rr{3, map[string]any{"source": 2, "type": 0, "id": tg.id, "x": int(x), "y": int(y)}, at + 80},
			rr{3, map[string]any{"source": 2, "type": 2, "id": tg.id, "x": int(x), "y": int(y)}, at + 90})
		at += 200
		if name == "email" || name == "password" {
			n := 8 + g.r.IntN(10)
			for k := 1; k <= n && at < stop; k++ {
				evs = append(evs, rr{3, map[string]any{"source": 5, "text": strings.Repeat("*", k), "isChecked": false, "id": tg.id}, at})
				at += 90 + int64(g.r.IntN(120))
			}
		}
		at += 700 + int64(g.r.IntN(2200))
	}
	// what the page loaded, as the network tab shows it
	for i, rq := range pageRequests(v.path) {
		start := int64(40 + i*35 + g.r.IntN(30))
		dur := int64(rq.ms + g.r.IntN(rq.ms/2+1))
		status := 200
		if s.err != nil && s.err.typ == "Error" && rq.api && !s.errAt.Before(v.at) && s.errAt.UnixMilli() <= stop {
			status, start = 500, s.errAt.UnixMilli()-t-dur-20
		}
		evs = append(evs, rr{6, map[string]any{"plugin": "network", "payload": map[string]any{"url": Site + rq.path, "type": rq.kind,
			"start": t + start, "duration": dur, "size": rq.size, "status": status}}, t + start + dur})
	}
	// a warning most pages have, and the error where one happened
	if g.r.Float64() < 0.3 {
		evs = append(evs, rr{6, map[string]any{"plugin": "console", "payload": map[string]any{"level": "warn",
			"args": []string{"[tandem] Feature flag 'new-inbox' not found, using default"}}}, t + 900})
	}
	if s.err != nil && !s.errAt.Before(v.at) && s.errAt.UnixMilli() <= stop {
		evs = append(evs, rr{6, map[string]any{"plugin": "console", "payload": map[string]any{"level": "error",
			"args": []string{s.err.typ + ": " + s.err.value, fmt.Sprintf("at %s (%s:%d:%d)", s.err.fn, s.err.file, s.err.line, s.err.col)}}}, s.errAt.UnixMilli()})
	}
	// idle reading till the next page, with a little scrolling
	for at < stop-1500 {
		at += 1500 + int64(g.r.IntN(4000))
		if at >= stop {
			break
		}
		scroll = math.Max(0, scroll+float64(g.r.IntN(500)-150))
		evs = append(evs, rr{3, map[string]any{"source": 3, "id": 1, "x": 0, "y": int(scroll)}, at})
	}
	return evs
}
