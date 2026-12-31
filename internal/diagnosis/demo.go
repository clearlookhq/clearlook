package diagnosis

import (
	"context"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/gsc"
)

/* The sample project has no website to look at, so its outside half is made up here, the way the
 * rest of its data is: a marketing site in good order, one link picture that doesn't open, and a host
 * that turns Perplexity away. Its visitor half is the sample's own visits, and the engine is the real
 * one, so the page shows exactly what a connected site would get. */

// demoWords is the body of every sample page, long enough to read like one
const demoWords = `Tandem puts your team's plans, files and decisions in one place, so everyone knows what happens next. Start with a board and add tasks as you think of them. Give each one an owner and a date, and Tandem reminds people before it is late. Switch to the timeline when you want to see how work fits together, or to the calendar when you plan the week. Comments sit beside the work they are about, so nobody digs through messages to find out why something changed. Share a board with a client and choose what they can see. Templates cover launches, hiring, events and weekly planning. Tandem works in the browser and on your phone, and keeps going when your connection doesn't. Import from a spreadsheet in a minute. Start free with your whole team, and pay only when you need more boards.`

func (s *Service) demo(ctx context.Context, pid int64, site string) *kept {
	k := &kept{}
	if at, ok := s.cached(ctx, pid, "demo", k); ok && s.now().Sub(at) < 6*time.Hour && len(k.Views) > 0 && k.Rules == R.Version {
		return k
	}
	if site == "" {
		site = "https://tandem.example"
	}
	now := s.now()
	v, err := ReadVisits(ctx, s.Events, pid, "", s.goals(ctx, pid), now)
	if err != nil {
		return nil
	}
	in := &Input{Now: now, Origin: site, Host: hostName(site), Registered: now.AddDate(-1, -4, 0), Visits: v, Sitemap: map[string]bool{"/": true}, Lab: map[string]*Lab{},
		Robots: ParseRobots(200, "User-agent: *\nDisallow: /app\n\nUser-agent: GPTBot\nDisallow: /\n"), Watched: true, Goals: len(s.goals(ctx, pid))}
	// the sample's visits carry no endings, so how long people stay is made up too
	for dev, l := range map[string]Leave{"mobile": {1800, 612}, "desktop": {2900, 696}} {
		if v.Devices[dev].Measured == 0 {
			v.Devices[dev], v.WasDevices[dev] = l, Leave{l.Measured * 9 / 10, l.Quick}
		}
	}
	yes, no := true, false
	in.Icon, in.LLMs = &yes, &no
	if s.Stuck != nil {
		in.Stuck = s.Stuck(ctx, pid, now)
	}
	in.Updates = Updates(ctx, s.DB, now.AddDate(0, -13, 0))
	in.Lived = ReadLived(ctx, s.Events, s.DB, pid, "", s.goals(ctx, pid), nil, now)
	// the sample records no presses and no countries' speeds, so those are made up in step with its visits
	if l := in.Lived; len(l.Pressed) == 0 {
		l.Pressed = []Pressed{{Page: "/features", El: "main>figure>img", Visits: max(10, v.Visits/40), Left: max(8, v.Visits/52)}}
	}
	if l := in.Lived; len(l.Waits) == 0 {
		l.Waits = []Wait{{"NG", "Android", max(30, v.Visits/9), 5200}, {"GB", "iOS", max(30, v.Visits/6), 1700}}
	}
	titles := map[string][2]string{"/": {"Tandem: plan work together", "Plan, share and finish projects with your team in one place."}, "/pricing": {"Pricing for every team size", "Start free. Pay when your team grows."},
		"/features": {"What Tandem does", "Boards, timelines and docs that stay in step."}, "/customers": {"Teams that plan with Tandem", "How teams finish more with less chasing."}, "/blog": {"Tandem blog", "Notes on planning work well."}}
	fine := func(p string) Looked {
		u := site + p
		h := http.Header{"Content-Type": {"text/html"}}
		t, ok := titles[p]
		if !ok {
			name := strings.ReplaceAll(strings.Trim(p[strings.LastIndex(p, "/")+1:], "/"), "-", " ")
			t = [2]string{capital(name) + " | Tandem", "More about " + name + "."}
		}
		body := `<h1>` + t[0] + `</h1><p>` + t[1] + ` ` + demoWords + `</p><a href="/pricing">Pricing</a><a href="/features">Features</a><a href="/signup">Start free</a><a href="/login">Log in</a><a href="mailto:hello@tandem.example">Email us</a>`
		src := `<html><head><title>` + t[0] + `</title><meta name="description" content="` + t[1] + `"><meta name="viewport" content="width=device-width"><link rel="canonical" href="` + u + `"><link rel="icon" href="/icon.png"><meta property="og:title" content="` + t[0] + `"><meta property="og:image" content="` + site + `/share.png"><script src="/_next/static/app.js"></script></head><body><div id="__next">` + body + `</div></body></html>`
		pg := ReadPage([]byte(src), h, u)
		in.Sitemap[p] = true
		return Looked{Path: p, URL: u, Browser: &Fetched{URL: u, Status: 200, Header: h, Chain: []Hop{{u, 200}}}, Page: pg, Google: pg, AI: pg, Image: &Image{URL: site + "/share.png", OK: p != "/pricing", Bytes: 184000, Width: 1200, Height: 630}}
	}
	in.Pages = []Looked{fine("/")}
	// two sites to lay beside it, and how the web remembers it: made up, with addresses nobody can own
	for _, p := range []struct{ host, has string }{{"boardwise.example", " what next price vouch contact "}, {"planhouse.example", " what next vouch contact "}} {
		x := Peer{Host: p.host, State: "ok", Has: map[string]bool{}, At: now.UTC().Format(time.RFC3339)}
		for _, id := range compares["software"] {
			x.Has[id] = strings.Contains(p.has, " "+id+" ")
		}
		in.Peers = append(in.Peers, x)
	}
	in.Web = &Web{Since: now.AddDate(-1, -3, 0).Format("2006-01"), Domain: now.AddDate(-1, -4, 0).Format("2006-01"), Last: now.Format("2006-01"), Asked: []string{"wayback"}, At: now.UTC().Format(time.RFC3339)}
	for _, p := range v.Pages {
		if p.Path != "/" && !private.MatchString(p.Path) && !strings.HasPrefix(p.Path, "/app") && len(in.Pages) < 9 {
			in.Pages = append(in.Pages, fine(p.Path))
		}
	}
	// figures from Google in step with the sample's own visits
	from := 0.0
	for _, c := range v.Channels {
		if c.Name == "Google" {
			from = float64(c.Visits)
		}
	}
	clicks := math.Max(from, 40)
	g := &GoogleData{State: "ok", Property: site, Since: now.AddDate(0, -8, 0), At: now, Sitemaps: 1, SitemapRead: now.AddDate(0, 0, -2), Inspections: map[string]gsc.Inspection{}}
	g.Now = gsc.Numbers{Total: gsc.Row{Clicks: clicks, Impressions: math.Round(clicks * 27)}, AI: gsc.Row{Clicks: math.Round(clicks * 0.04), Impressions: math.Round(clicks * 5)}, Pages: map[string]gsc.Row{}}
	g.Before = gsc.Numbers{Total: gsc.Row{Clicks: math.Round(clicks * 0.93), Impressions: math.Round(clicks * 25.6)}, Pages: map[string]gsc.Row{}}
	for _, x := range v.Days { // Google's line is the sample's own visits from Google, a few days behind
		if c := float64(x.By[fromGoogle]); dayAt(x.Day).Before(now.AddDate(0, 0, -4)) {
			g.Days = append(g.Days, Day{Day: x.Day, N: c, Shown: c * 27, Place: 6})
		}
	}
	for i, l := range in.Pages {
		w := 1 / float64(i+2)
		g.Now.Pages[l.Path] = gsc.Row{Clicks: math.Round(clicks * w), Impressions: math.Round(clicks * 27 * w), Position: 4 + float64(i)}
		if i < 6 {
			g.Inspections[l.Path] = gsc.Inspection{Verdict: "PASS", CoverageState: "Submitted and indexed", LastCrawlTime: now.AddDate(0, 0, -1-i).Format(time.RFC3339), GoogleCanonical: l.URL, UserCanonical: l.URL}
		}
	}
	in.Google = g
	// searches and links, made up too: steadily better known, and one new site a fortnight
	w := &Weeks{Name: "tandem"}
	end := monday(now.AddDate(0, 0, -3)).AddDate(0, 0, -7)
	for i := range weeksShown {
		k := float64(i)
		x := NameWeek{Week: end.AddDate(0, 0, -7*(weeksShown-1-i)).Format("2006-01-02"), Own: Tally{210 + 22*k + 9*float64(i%3), 88 + 10*k, 1.2}, Rest: Tally{940 + 61*k, 21 + 3*k, 14.6 - 0.5*k}}
		x.Top = []Term{{"plan work with a team", Tally{260 + 18*k, 8, tenth(9.8 - 0.4*k)}, 0}, {"shared project timeline", Tally{190, 5, 11.2}, 0}, {"simple task board", Tally{120 + 4*k, 2, tenth(16.5 + 0.3*k)}, 0}}
		w.Names = append(w.Names, x)
		w.Links = append(w.Links, LinkWeek{x.Week, map[string]int{"toolsweekly.example": 24 + i, "startupnotes.example": 9}})
	}
	w.New = []NewLink{{"remoteteams.example", 31, w.Names[7].Week}, {"designhub.example", 12, w.Names[5].Week}}
	in.Weeks = w.ready()
	in.Seen = Seen{Reports: true, Last: map[string]time.Time{}, Visits: 412}
	for i, a := range R.Agents {
		bot := &Fetched{Status: 200, Header: http.Header{}}
		if a.Name == "PerplexityBot" {
			bot.Status = 403
		} else if i%4 != 3 && a.Name != "GPTBot" {
			in.Seen.Last[a.Name] = now.Add(-time.Duration(3+i*7) * time.Hour)
		}
		x := AccessFor(a, in.Robots, bot, in.Pages[0].Browser, in.Seen, now)
		if x.Status == BlockedHost {
			x.Text = statusWords(403)
		}
		in.Access = append(in.Access, x)
	}
	k = Conclude(in)
	k.Asked = site
	k.Walk = &Walk{Read: 46, Known: 61, Found: []WalkFound{{"broken", []string{"/blog/spring-launch"}, 1}, {"untitled", []string{"/customers/harbour", "/customers/northwind"}, 2}}}
	// while the sample is still being filled its numbers move, so it is made again each time
	var status string
	s.DB.QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.demo.status'), '') FROM projects WHERE id = ?`, pid).Scan(&status)
	if status != "filling" {
		s.keep(ctx, pid, "demo", k)
	}
	return k
}

// demoProofs: three fixes in the sample, at three places on the way
func demoProofs(now time.Time) []Proof {
	at := func(days int) string { return now.AddDate(0, 0, -days).Format(time.RFC3339) }
	done := &Outcome{Metric: "stayed", Share: true, Was: 0.38, Now: 0.58, Low: 0.52, High: 0.64, RestWas: 0.41, RestNow: 0.42, Visits: 312, Weeks: 4, Phones: true, Source: SrcVisitors, Seen: 312}
	done.Compared = compared(done)
	out := []Proof{}
	for _, p := range []*proofRow{
		{id: "A2", fixed: at(2), state: "proving", pages: []string{"/customers"}},
		{id: "C1", fixed: at(10), state: "proving", google: at(8), markedBy: "agent", pages: []string{"/features"}, outcome: &Outcome{Metric: "search", Seen: 62}},
		{id: "B2", fixed: at(33), state: "proven", pages: []string{"/pricing"}, outcome: done},
	} {
		out = append(out, p.say(now, true, true))
	}
	return out
}
