package diagnosis

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/gsc"
	"github.com/clearlookhq/clearlook/internal/probe"
)

/* Gathering: looks at the site from outside, then asks the stores and Google. Nothing here decides
 * anything; it fills in an Input. A source that fails leaves its part empty, which the checks read as
 * "couldn't look", never as a failure. */

type scope struct {
	pages []string // only these (a re-check of one issue); nil = the usual list
	fresh bool     // a person asked: skip nothing that is cached for a day except Google's
	// stub: carry on with a homepage that only says it moved
	stub bool
	// outside: a public check of a site nobody here owns (public.go). Nothing is read from the stores,
	// and what is cached is kept by domain, not project
	outside bool
}

const usual = 20 // pages besides the homepage

func (s *Service) gather(ctx context.Context, pid int64, site string, sc scope, tick func(string)) (*Input, error) {
	in := &Input{Now: s.now(), Lab: map[string]*Lab{}, Outside: sc.outside}
	if s.Ranges != nil {
		s.Ranges.Refresh(ctx)
	}
	site = strings.TrimSpace(site)
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(site)
	if err != nil || u.Host == "" {
		return nil, errors.New("not a website address")
	}
	in.Origin, in.Host, in.Typed = u.Scheme+"://"+u.Host, u.Host, u.Hostname()

	/* the homepage, twice before calling it down */
	tick("Opening your homepage")
	home := s.Fetch.Get(ctx, in.Origin+"/")
	bad := func(f *Fetched) bool { return f.Problem != "" || f.Status >= 500 }
	if bad(home) && ctx.Err() == nil {
		select {
		case <-ctx.Done():
		case <-time.After(s.retry()):
		}
		again := s.Fetch.Get(ctx, in.Origin+"/")
		if bad(again) && u.Scheme == "https" && (again.Problem == "refused" || again.Problem == "unreachable") {
			if plain := s.Fetch.Get(ctx, "http://"+u.Host+"/"); plain.OK() { // a site with no https at all still opens
				again = plain
			}
		}
		home = again
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if sc.outside && home.Problem == "private" {
		return nil, errNotPublic
	}
	if home.Problem == "" {
		if e, err := url.Parse(home.URL); err == nil && e.Host != "" && !home.Loop {
			in.Origin, in.Host = e.Scheme+"://"+e.Host, e.Host
		}
	}
	first := s.read("/", home)
	// what each step found, for someone watching a public check
	note := func(f string, a ...any) {
		if sc.outside {
			tick("\t" + fmt.Sprintf(f, a...))
		}
	}
	if p := first.Page; p != nil && home.OK() {
		if sc.outside && !sc.stub && p.Words < 20 && (p.Refresh != "" || movedRe.MatchString(p.Title+" "+p.Text)) {
			return nil, errMoved
		}
		note("%s words, %.1f seconds", commas(p.Words), home.Took.Seconds())
	}
	verifiedHome := home.OK() && home.HTML()
	// Google opens the homepage on its own phone, which takes it half a minute: it starts now, beside our reading
	phone := &phoneTests{s: s, ctx: ctx, pid: pid, in: in, sc: sc}
	if verifiedHome && first.Page != nil {
		phone.start("/")
	}

	/* robots.txt, the site's other addresses, the sitemap */
	if home.Problem == "" {
		tick("Reading robots.txt")
		f := s.Fetch.Get(ctx, in.Origin+"/robots.txt")
		// a host that turns us away hasn't told us anything about its robots.txt
		if f.Problem == "" && f.Status != 429 && f.Status != 403 && f.Header.Get("Cf-Mitigated") == "" {
			in.Robots = ParseRobots(f.Status, string(f.Body))
		}
		if sc.outside && in.Robots != nil && in.Robots.Refuses("Clearlook-Check") {
			return nil, errOptedOut
		}
		if f.OK() {
			note("found")
		} else {
			note("none")
		}
	}
	if verifiedHome && sc.pages == nil {
		in.Other = append(in.Other, s.Fetch.Get(ctx, "http://"+in.Host+"/"))
		twin := "www." + in.Host
		if rest, ok := strings.CutPrefix(in.Host, "www."); ok {
			twin = rest
		}
		if strings.Count(in.Host, ".") == 1 || strings.HasPrefix(in.Host, "www.") {
			o := s.Fetch.Get(ctx, "https://"+twin+"/")
			if o.OK() && o.HTML() {
				in.Twin = ReadPage(o.Body, o.Header, o.URL)
			}
			in.Other = append(in.Other, o)
		}
		for _, o := range in.Other {
			o.Body = nil
		}
	}
	if verifiedHome {
		tick("Reading your sitemap")
		in.Sitemap, in.SitemapCut = s.sitemap(ctx, in)
		if n := len(in.Sitemap); n > 0 {
			note("%s pages listed", commas(n))
		} else {
			note("none")
		}
	}

	// asked while the pages are being read, so nobody waits for it
	others, post := make(chan *Web, 1), make(chan *Mail, 1)
	if verifiedHome && sc.pages == nil {
		go func() { others <- s.mentions(ctx, pid, in, first.Page) }()
		go func() { post <- s.mail(ctx, in.Host) }()
	} else {
		others <- nil
		post <- nil
	}

	/* what Clearlook already knows */
	if sc.outside {
		in.Visits, _ = ReadVisits(ctx, nil, 0, "", nil, in.Now)
		in.Google = &GoogleData{State: "none"}
	} else {
		tick("Looking at your visitors")
		if in.Visits, err = ReadVisits(ctx, s.Events, pid, in.Host, s.goals(ctx, pid), in.Now); err != nil {
			return nil, err
		}
		s.known(ctx, pid, in)

		/* Google */
		tick("Asking Google")
		in.Google = s.google(ctx, pid, in)
		in.Weeks = s.weeks(ctx, pid, in)
	}

	/* the pages */
	in.Pages = []Looked{first}
	paths := sc.pages
	watched := map[string]bool{}
	if paths == nil {
		paths = s.choose(in)
		have := map[string]bool{"/": true}
		for _, p := range paths {
			have[p] = true
		}
		for _, p := range in.Must {
			if !have[p] {
				have[p], watched[p] = true, true
				paths = append(paths, p)
			}
		}
	}
	if home.OK() {
		tick("Reading your pages as bots see them")
		var mu sync.Mutex
		var wg sync.WaitGroup
		got := map[string]Looked{}
		for _, p := range paths {
			if p == "/" {
				continue
			}
			if in.Robots != nil && !in.Robots.Check("Clearlook-Check", p).Allowed {
				got[p] = Looked{Path: p, URL: in.Origin + p, SkipsRobots: true}
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				l := s.read(p, s.Fetch.Get(ctx, in.Origin+escape(p)))
				mu.Lock()
				got[p] = l
				mu.Unlock()
			}()
		}
		wg.Wait()
		in.Gone = map[string]string{}
		for _, p := range paths {
			if l, ok := got[p]; ok {
				if to := removedTo(l); to != "" {
					in.Gone[p] = to
					if watched[p] { // taken away on purpose: not one more thing to fix
						continue
					}
				}
				in.Pages = append(in.Pages, l)
			}
		}
		opened := 0
		for _, l := range in.Pages {
			if l.Page != nil && l.Browser.OK() {
				opened++
			}
		}
		note("%d opened", opened)
		// the same page as crawlers are answered: the homepage, and up to 3 pages that arrived empty
		asked := 0
		for i := range in.Pages {
			l := &in.Pages[i]
			if l.Page == nil || (i > 0 && (l.Page.Words >= R.EmptyToBots.Words || asked >= 3)) || (i == 0 && sc.pages == nil) {
				continue
			}
			asked++
			l.Google = s.read(l.Path, s.Fetch.As(ctx, l.URL, agentUA("Googlebot"))).Page
			l.AI = s.read(l.Path, s.Fetch.As(ctx, l.URL, agentUA("OAI-SearchBot"))).Page
		}
	}

	dead := make(chan []Outbound, 1)
	if verifiedHome {
		n := 1
		for _, l := range in.Pages {
			if n < 3 && l.Path != "/" && l.Page != nil && l.Browser.OK() && in.Sitemap[l.Path] {
				phone.start(l.Path)
				n++
			}
		}
		if sc.pages == nil { // other people's sites, so it takes no turn from this one
			go func() { dead <- s.outbound(ctx, in) }()
		}
	}

	/* AI access: one request per crawler, to the homepage */
	if !sc.outside {
		in.Seen = s.seen(ctx, pid, in.Now)
	}
	if verifiedHome && in.Robots != nil && sc.pages == nil {
		tick("Checking who can reach you")
		for _, a := range R.Agents {
			var f *Fetched
			if !a.RobotsOnly {
				f = s.Fetch.As(ctx, in.Origin+"/", a.UA)
				if a.Name == "Googlebot" || a.Name == "OAI-SearchBot" {
					if p := s.read("/", f); p.Page != nil && f.OK() && f.HTML() {
						if a.Name == "Googlebot" {
							in.Pages[0].Google = p.Page
						} else {
							in.Pages[0].AI = p.Page
						}
					}
				}
				f.Body = nil
			}
			x := AccessFor(a, in.Robots, f, home, in.Seen, in.Now)
			if x.Status == BlockedHost && f != nil {
				x.Text = statusWords(f.Status)
			}
			in.Access = append(in.Access, x)
		}
		impostor(in.Access)
		let, all := 0, 0
		for _, x := range in.Access {
			if x.Purpose == "search" || x.Purpose == "engine" {
				if all++; x.Status != BlockedRobots && x.Status != BlockedHost && x.Status != Probably {
					let++
				}
			}
		}
		note("%d of %d let in", let, all)
	}

	/* link previews, the icon */
	if verifiedHome {
		tick("Looking at your link previews")
		seen := map[string]*Image{}
		for i := range in.Pages {
			l := &in.Pages[i]
			if l.Page == nil {
				continue
			}
			img := l.Page.OG["og:image"]
			if img == "" {
				img = l.Page.OG["twitter:image"]
			}
			if !strings.HasPrefix(img, "http://") && !strings.HasPrefix(img, "https://") {
				continue
			}
			if x, ok := seen[img]; ok {
				l.Image = x
			} else if len(seen) < 4 {
				l.Image = s.image(ctx, img)
				seen[img] = l.Image
			}
		}
		if sc.pages == nil {
			icon := first.Page.Icon
			if icon == "" {
				icon = in.Origin + "/favicon.ico"
			}
			if strings.HasPrefix(first.Page.Icon, "data:") {
				yes := true
				in.Icon = &yes
			} else if f := s.Fetch.Get(ctx, icon); f.Problem == "" {
				ok := f.OK() && !f.HTML() && len(f.Body) > 0
				in.Icon = &ok
			}
			if f := s.Fetch.Get(ctx, in.Origin+"/llms.txt"); f.Problem == "" {
				ok := f.OK() && !f.HTML()
				in.LLMs = &ok
			}
		}
	}
	if verifiedHome && sc.pages != nil {
		phone.wait()
	}
	if verifiedHome && sc.pages == nil {
		tick("Following your links to other sites")
		in.Files = s.files(ctx, in)
		in.Dead, in.Looked = <-dead, true
		note("%s", map[bool]string{true: "all open", false: fmt.Sprintf("%d open nothing", len(in.Dead))}[len(in.Dead) == 0])
		tick("Testing your homepage on a phone")
		phone.wait()
		in.Reading = s.reads(ctx, pid, in)
		in.Meant = s.meant(ctx, pid, in)
		if !sc.outside {
			var hosts []string
			in.Kind, hosts = s.told(ctx, pid)
			in.Wants = s.wants(ctx, pid)
			if len(hosts) > 0 {
				tick("Opening the sites you compare with")
				in.Peers = s.peers(ctx, pid, hosts, in.Now)
			}
			in.Before = s.strolled(ctx, pid, in.Host).elsewhere()
		}
	}
	in.Web, in.Mail = <-others, <-post
	if !sc.outside && sc.pages == nil {
		var gone []string
		for _, l := range in.Pages {
			if l.Browser != nil && (l.Browser.Status == 404 || l.Browser.Status == 410) {
				gone = append(gone, l.Path)
			}
		}
		in.Lived = ReadLived(ctx, s.Events, s.DB, pid, in.Host, s.goals(ctx, pid), gone, in.Now)
	}
	in.Registered, in.Ends = s.registered(ctx, pid, in)
	return in, ctx.Err()
}

// movedRe: a page that only sends people on, with code we don't run
var movedRe = regexp.MustCompile(`(?i)\bredirect|\bmoved\b`)

// impostor: a host that turns our Googlebot away checks that crawlers are who they say. Then our
// ChatGPT being turned away says nothing about the real one
func impostor(all []Access) {
	checks := false
	for _, a := range all {
		checks = checks || (a.Away && (a.Name == "Googlebot" || a.Name == "Bingbot"))
	}
	if !checks {
		return
	}
	for i := range all {
		if a := &all[i]; a.Status == BlockedHost && !a.PayPer {
			a.Status, a.Text, a.Why = Unknown, "", "Your host turned our test away. It also did that when we asked as Google, so it probably checks that crawlers are who they say."
		}
	}
}

func statusWords(n int) string {
	switch n {
	case 401, 403:
		return "“access denied”"
	case 402:
		return "a request for payment"
	}
	return "a challenge page"
}

func agentUA(name string) string {
	for _, a := range R.Agents {
		if a.Name == name {
			return a.UA
		}
	}
	return name
}

// escape keeps a path from a visitor's browser a path
func escape(p string) string {
	u := url.URL{Path: p}
	if x, err := url.PathUnescape(p); err == nil {
		u.Path = x
	}
	return u.EscapedPath()
}

// hollow is an answer with nothing in it, not even a name: a busy host or a step in a sign in, not a page
func hollow(p *Page) bool {
	return p.Words == 0 && p.Title == "" && p.Container == "" && len(p.H1) == 0
}

// left says the address sends people to somebody else's site (an app store, a payment page)
func left(f *Fetched) bool {
	a, e1 := url.Parse(f.Chain0())
	b, e2 := url.Parse(f.URL)
	return e1 == nil && e2 == nil && a.Host != "" && !sameSite(a.Hostname(), b.Hostname())
}

// read takes what a page says and lets its body go
func (s *Service) read(path string, f *Fetched) Looked {
	l := Looked{Path: path, URL: f.URL, Browser: f}
	if f.Problem == "" && len(f.Body) > 0 && f.HTML() {
		s.init()
		s.reading <- struct{}{} // one at a time: a 2 MB page needs many times that while it is taken apart
		l.Page = ReadPage(f.Body, f.Header, f.URL)
		<-s.reading
		if l.Page != nil && path != "/" && (hollow(l.Page) || left(f)) {
			l.Page = nil
		}
	}
	f.Body = nil
	return l
}

func (s *Service) image(ctx context.Context, u string) *Image {
	f := s.Fetch.Get(ctx, u)
	if f.Problem != "" { // a slow line is ours as often as theirs: look twice, and then say nothing
		if f = s.Fetch.Get(ctx, u); f.Problem != "" {
			return nil
		}
	}
	i := &Image{URL: u, OK: f.OK() && !f.HTML() && len(f.Body) > 0, Bytes: int64(len(f.Body))}
	if c, _, err := image.DecodeConfig(bytes.NewReader(f.Body)); err == nil {
		i.Width, i.Height = c.Width, c.Height
	}
	return i
}

type smap struct {
	URLs []struct {
		Loc string `xml:"loc"`
	} `xml:"url"`
	Maps []struct {
		Loc string `xml:"loc"`
	} `xml:"sitemap"`
}

// sitemap reads the site's own pages from its sitemap: at most 6 files, never the whole of a big site
func (s *Service) sitemap(ctx context.Context, in *Input) (map[string]bool, bool) {
	todo := []string{in.Origin + "/sitemap.xml"}
	if in.Robots != nil && len(in.Robots.Sitemaps) > 0 {
		todo = append([]string{}, in.Robots.Sitemaps...)
	}
	out := map[string]bool{}
	found, cut := false, false
	for n := 0; len(todo) > 0; n++ {
		if n == 6 {
			cut = true
			break
		}
		u := todo[0]
		todo = todo[1:]
		if x, err := url.Parse(u); err != nil || !sameSite(x.Host, in.Host) {
			continue
		}
		f := s.Fetch.Get(ctx, u)
		if !f.OK() || f.HTML() {
			continue
		}
		cut = cut || f.Cut
		var m smap
		d := xml.NewDecoder(bytes.NewReader(f.Body))
		d.Strict = false
		d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
		if err := d.Decode(&m); err != nil && len(m.URLs)+len(m.Maps) == 0 {
			continue
		}
		found = true
		for _, x := range m.Maps {
			if len(todo) < 10 {
				todo = append(todo, strings.TrimSpace(x.Loc))
			}
		}
		for _, x := range m.URLs {
			if p, err := url.Parse(strings.TrimSpace(x.Loc)); err == nil && sameSite(p.Host, in.Host) {
				if len(out) >= 20000 {
					cut = true
					break
				}
				if l := cleanPath(p.Path); len(l) <= 500 {
					out[l] = true
				}
			}
		}
	}
	if !found {
		return nil, false
	}
	return out, cut
}

// choose picks the pages to read: the homepage, where people land, what Google shows, then a few from
// the sitemap when there are no visits to go by
// langRe: an address that starts with a language, /fr/about
var langRe = regexp.MustCompile(`(?i)^/[a-z]{2}([-_][a-z]{2,4})?/`)

// asideRe: addresses that say little about a site: the same homepage in another language, files, and
// forms to sign in or pay
var asideRe = regexp.MustCompile(`(?i)^/[a-z]{2}([-_][a-z]{2,4})?$|\.(pdf|jpe?g|png|gif|webp|svg|zip|xml|rss|json|txt|ico|mp4|dmg|exe|apk)$|/(log-?in|sign-?in|sign-?up|log-?out|register|account|cart|checkout|auth|wp-admin|cdn-cgi|password|unsubscribe)(/|$|\.)`)

func (s *Service) choose(in *Input) []string {
	var out []string
	have := map[string]bool{"/": true}
	var menu []string
	lang := ""
	if len(in.Pages) > 0 && in.Pages[0].Page != nil {
		if u, err := url.Parse(in.Pages[0].URL); err == nil { // a homepage that leads to /en is /en
			have[cleanPath(u.Path)] = true
			lang = langRe.FindString(u.Path + "/")
		}
		menu = in.Pages[0].Page.Links
	}
	add := func(p string, most int) {
		if len(out) < most && !have[p] && strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && len(p) <= 200 {
			have[p] = true
			if lang != "" { // /about leads to /en/about: one page, not two
				have[strings.TrimSuffix(lang, "/")+p], have["/"+strings.TrimPrefix(p, lang)] = true, true
			}
			out = append(out, p)
		}
	}
	for _, p := range in.Visits.Pages {
		// an address one or two people opened may be a typo, or somebody's own link
		if p.Visits >= 3 {
			add(p.Path, usual*2/3)
		}
	}
	if in.Google.ok() {
		type kv struct {
			p string
			n float64
		}
		var top []kv
		for p, r := range in.Google.Now.Pages {
			top = append(top, kv{p, r.Impressions})
		}
		sort.Slice(top, func(i, j int) bool { return top[i].n > top[j].n || (top[i].n == top[j].n && top[i].p < top[j].p) })
		for _, t := range top {
			add(t.p, usual)
		}
	}
	for _, p := range in.Visits.Pages {
		if p.Visits >= 3 {
			add(p.Path, usual)
		}
	}
	most := 9
	if in.Outside { // to judge what a site does for people, read it the way someone interested would
		most = 24
	}
	// what the homepage links to, in its order, is what the site itself puts first
	for _, p := range menu {
		if !asideRe.MatchString(p) {
			add(p, most)
		}
	}
	var rest []string
	for p := range in.Sitemap {
		if !asideRe.MatchString(p) {
			rest = append(rest, p)
		}
	}
	// short addresses first: they are the main pages. The same pages in other languages come last
	other := func(p string) bool { x := langRe.FindString(p); return x != "" && x != lang }
	sort.Slice(rest, func(i, j int) bool {
		if x, y := other(rest[i]), other(rest[j]); x != y {
			return y
		}
		a, b := strings.Count(rest[i], "/"), strings.Count(rest[j], "/")
		return a < b || (a == b && rest[i] < rest[j])
	})
	for _, p := range rest {
		add(p, most)
	}
	return out
}

func (s *Service) goals(ctx context.Context, pid int64) []Goal {
	rows, err := s.DB.QueryContext(ctx, `SELECT kind, match FROM web_goals WHERE project_id = ? AND deleted_at IS NULL LIMIT 30`, pid)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Goal
	for rows.Next() {
		var g Goal
		rows.Scan(&g.Kind, &g.Match)
		out = append(out, g)
	}
	return out
}

func parseAt(s string) time.Time {
	for _, f := range []string{time.RFC3339Nano, "2006-01-02 15:04:05", "2006-01-02T15:04:05"} {
		if t, err := time.Parse(f, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

// known reads uptime, stuck pages, goals and Google's updates from our own tables
func (s *Service) known(ctx context.Context, pid int64, in *Input) {
	var n int
	var since string
	s.DB.QueryRowContext(ctx, `SELECT count(*), coalesce(min(created_at), '') FROM monitors WHERE project_id = ? AND paused = 0 AND type = 'http'`, pid).Scan(&n, &since)
	in.Watched = n > 0
	if rows, err := s.DB.QueryContext(ctx, `SELECT lower(hex(key_hash)) FROM api_keys WHERE project_id = ? AND kind = 'write' AND revoked_at IS NULL`, pid); err == nil {
		for rows.Next() {
			var k string
			if rows.Scan(&k); k != "" {
				in.Keys = append(in.Keys, k)
			}
		}
		rows.Close()
	}
	if t := parseAt(since); !t.IsZero() {
		in.WatchedFor = max(1, int(in.Now.Sub(t).Hours()/24))
	}
	if rows, err := s.DB.QueryContext(ctx, `SELECT m.target, o.started_at, coalesce(o.ended_at, ''), o.summary FROM uptime_outages o JOIN monitors m ON m.id = o.monitor_id
		WHERE m.project_id = ? AND m.type = 'http' AND o.false_alarm = 0 AND (o.ended_at IS NULL OR o.ended_at > ?) ORDER BY o.started_at DESC LIMIT 300`, pid, in.Now.AddDate(0, 0, -91).UTC().Format(time.RFC3339)); err == nil {
		for rows.Next() {
			var target, a, b, sum string
			rows.Scan(&target, &a, &b, &sum)
			if u, err := url.Parse(target); err == nil && sameSite(u.Hostname(), hostOnly(in.Host)) { // the site itself, not an API beside it
				o := Outage{parseAt(a), parseAt(b), sum}
				in.Downs = append([]Outage{o}, in.Downs...)
				if o.End.IsZero() || o.End.After(in.Now.AddDate(0, 0, -28)) {
					in.Outages = append([]Outage{o}, in.Outages...)
				}
			}
		}
		rows.Close()
	}
	var mons []string
	if rows, err := s.DB.QueryContext(ctx, `SELECT id, target FROM monitors WHERE project_id = ? AND type = 'http' LIMIT 50`, pid); err == nil {
		for rows.Next() {
			var id, target string
			rows.Scan(&id, &target)
			if u, err := url.Parse(target); err == nil && sameSite(u.Hostname(), hostOnly(in.Host)) {
				mons = append(mons, id)
			}
		}
		rows.Close()
	}
	in.Failing = s.failing(ctx, pid, mons, in.Now.AddDate(0, 0, -91))
	if rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT p.value FROM diagnosis_issues i, json_each(i.pages) p WHERE i.project_id = ? AND i.status = 'open' AND p.key < 3 ORDER BY 1 LIMIT 12`, pid); err == nil {
		for rows.Next() {
			var p string
			if rows.Scan(&p); strings.HasPrefix(p, "/") {
				in.Must = append(in.Must, p)
			}
		}
		rows.Close()
	}
	in.Events = s.events(ctx, pid, in.Now.AddDate(0, 0, -91))
	in.Goals = len(s.goals(ctx, pid))
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM payments WHERE project_id = ?`, pid).Scan(&n)
	in.Payments = n > 0
	if s.Stuck != nil {
		in.Stuck = s.Stuck(ctx, pid, in.Now)
	}
	in.Updates = Updates(ctx, s.DB, in.Now.AddDate(0, -13, 0))
	in.LastGood = s.lastGood(ctx, pid)
}

func hostOnly(h string) string {
	if i := strings.LastIndex(h, ":"); i > 0 {
		return h[:i]
	}
	return h
}

func (s *Service) seen(ctx context.Context, pid int64, now time.Time) Seen {
	out := Seen{Last: map[string]time.Time{}}
	rows, err := s.DB.QueryContext(ctx, `SELECT bot, max(last_at), sum(CASE WHEN day > ? THEN verified ELSE 0 END) FROM ai_reads WHERE project_id = ? AND verified > 0 AND day > ? GROUP BY bot`,
		now.AddDate(0, 0, -28).Format("2006-01-02"), pid, now.AddDate(0, 0, -60).Format("2006-01-02"))
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var bot, at string
		var n int
		rows.Scan(&bot, &at, &n)
		out.Reports = true
		out.Last[bot] = parseAt(at)
		out.Visits += n
	}
	return out
}

/* ── Google: Search Console once a day, and a lab test of the top pages when the server has a key ── */

func (s *Service) cached(ctx context.Context, pid int64, key string, v any) (time.Time, bool) {
	var body, at string
	if pid == 0 { // a public check
		if s.DB.QueryRowContext(ctx, `SELECT body, at FROM public_check_cache WHERE key = ?`, key).Scan(&body, &at) != nil || json.Unmarshal([]byte(body), v) != nil {
			return time.Time{}, false
		}
		return parseAt(at), true
	}
	if s.DB.QueryRowContext(ctx, `SELECT body, at FROM diagnosis_cache WHERE project_id = ? AND key = ?`, pid, key).Scan(&body, &at) != nil || json.Unmarshal([]byte(body), v) != nil {
		return time.Time{}, false
	}
	return parseAt(at), true
}

func (s *Service) keep(ctx context.Context, pid int64, key string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	if pid == 0 {
		s.DB.ExecContext(ctx, `INSERT INTO public_check_cache (key, body, at) VALUES (?, ?, ?) ON CONFLICT (key) DO UPDATE SET body = excluded.body, at = excluded.at`, key, string(b), s.now().UTC().Format(time.RFC3339))
		return
	}
	s.DB.ExecContext(ctx, `INSERT INTO diagnosis_cache (project_id, key, body, at) VALUES (?, ?, ?, ?) ON CONFLICT (project_id, key) DO UPDATE SET body = excluded.body, at = excluded.at`,
		pid, key, string(b), s.now().UTC().Format(time.RFC3339))
}

const aDay = 20 * time.Hour // a little under, so a daily run a few minutes early still reads afresh

func (s *Service) google(ctx context.Context, pid int64, in *Input) *GoogleData {
	if s.Search == nil {
		return &GoogleData{State: "none"}
	}
	c := s.Search.Connection(ctx, pid)
	switch {
	case !c.Connected:
		return &GoogleData{State: "none"}
	case c.Site == "":
		return &GoogleData{State: "pick_site"}
	case !gsc.Covers(c.Site, hostOnly(in.Host)):
		return &GoogleData{State: "wrong_site", Property: c.Site}
	}
	key := "gsc:" + c.Site
	var old GoogleData
	at, had := s.cached(ctx, pid, key, &old)
	if had && in.Now.Sub(at) < aDay {
		old.State, old.Since, old.At = "ok", c.Since, at
		return &old
	}
	g := &GoogleData{State: "ok", Property: c.Site, Since: c.Since, At: in.Now, Inspections: map[string]gsc.Inspection{}}
	// Google's figures settle after about two days, so the last three are never judged
	to := in.Now.UTC().AddDate(0, 0, -3)
	host := hostOnly(in.Host)
	var err error
	if g.Now, err = s.Search.Read(ctx, pid, host, to.AddDate(0, 0, -27), to); err == nil {
		g.Before, err = s.Search.Read(ctx, pid, host, to.AddDate(0, 0, -55), to.AddDate(0, 0, -28))
	}
	if err != nil {
		slog.Info("diagnosis: search console", "project_id", pid, "err", err)
		state := "stale"
		if errors.Is(err, gsc.ErrReconnect) {
			state = "reconnect"
		}
		if had {
			old.State, old.Since, old.At = state, c.Since, at
			return &old
		}
		if state == "stale" {
			state = "waiting"
		}
		return &GoogleData{State: state, Property: c.Site}
	}
	if err == nil {
		s.fallen(ctx, pid, host, g, to)
	}
	if qs, err := s.Search.Split(ctx, pid, host, "query", to.AddDate(0, 0, -27), to); err == nil {
		for _, q := range qs[:min(len(qs), 100)] {
			g.Queries = append(g.Queries, Asking{clip(q.Key, 120), q.Impressions})
		}
	}
	g.Sitemaps, g.SitemapRead, _ = s.Search.Sitemaps(ctx, pid)
	// a few pages a day, far under Google's 2,000: the homepage and the five most shown or visited
	ask := []string{"/"}
	tmp := *in
	tmp.Google = g
	for _, p := range s.choose(&tmp) {
		if len(ask) == 6 {
			break
		}
		ask = append(ask, p)
	}
	for _, p := range ask {
		x, err := s.Search.Inspect(ctx, pid, in.Origin+escape(p))
		if err != nil {
			break
		}
		g.Inspections[p] = x
	}
	if had {
		s.unlisted(ctx, pid, &old, g, in.Now)
	}
	s.keep(ctx, pid, key, g)
	return g
}

// fallen reads Google's figures day by day and, only when clicks fell, how the searches, devices and
// countries moved around the day they did
func (s *Service) fallen(ctx context.Context, pid int64, host string, g *GoogleData, to time.Time) {
	ds, err := s.Search.Days(ctx, pid, host, to.AddDate(0, -16, 2), to)
	if err != nil {
		return
	}
	for _, x := range ds {
		g.Days = append(g.Days, Day{Day: x.Day, N: x.Clicks, Shown: x.Impressions, Place: math.Round(x.Position*10) / 10})
	}
	g.Days = whole(g.Days, to)
	f, fell, _ := fallOf(series(g.Days), 0, R.Fall.Least)
	if !fell {
		return
	}
	w := spanOf(g.Days, f)
	split := func(dim string) (was, now map[string]float64) {
		a, err := s.Search.Split(ctx, pid, host, dim, w.before, w.since.AddDate(0, 0, -1))
		if err != nil {
			return nil, nil
		}
		b, err := s.Search.Split(ctx, pid, host, dim, w.from, w.end.AddDate(0, 0, -1))
		if err != nil {
			return nil, nil
		}
		week := func(in []gsc.Row, from, to time.Time) map[string]float64 {
			m := map[string]float64{}
			for _, r := range in {
				m[r.Key] = r.Clicks / to.Sub(from).Hours() * 24 * 7
			}
			return m
		}
		return week(a, w.before, w.since), week(b, w.from, w.end)
	}
	if was, now := split("query"); was != nil {
		t := &Terms{}
		all, down := 0.0, 0.0
		for q, a := range was {
			if a < 1 {
				continue
			}
			t.N++
			all += a
			if now[q] < 0.9*a {
				down += a
			}
		}
		if all > 0 {
			t.Down = down / all
		}
		g.Terms = t
	}
	for _, dim := range []string{"device", "country"} {
		was, now := split(dim)
		for k, a := range was {
			name := k
			if dim == "country" {
				if name = countryName(k); name == "" {
					continue
				}
			}
			g.Parts = append(g.Parts, Part{dim, name, a, now[k]})
		}
	}
	sort.Slice(g.Parts, func(i, j int) bool {
		return g.Parts[i].Was > g.Parts[j].Was || g.Parts[i].Was == g.Parts[j].Was && g.Parts[i].Name < g.Parts[j].Name
	})
	if len(g.Parts) > 12 {
		g.Parts = g.Parts[:12]
	}
}

// unlisted notes a page Google had listed yesterday and doesn't today
func (s *Service) unlisted(ctx context.Context, pid int64, old, g *GoogleData, at time.Time) {
	for p, was := range old.Inspections {
		x, asked := g.Inspections[p]
		if asked && was.Verdict == "PASS" && x.Verdict != "PASS" && x.Verdict != "" {
			s.note(ctx, pid, Event{At: at, Kind: "unlisted", Path: p, Text: capital(pageName(p)) + " left Google's results. " + coverage(x.CoverageState)})
		}
	}
}

// note keeps something that changed on the site
func (s *Service) note(ctx context.Context, pid int64, e Event) {
	s.DB.ExecContext(ctx, `INSERT INTO diagnosis_events (project_id, at, kind, path, text, good) VALUES (?, ?, ?, ?, ?, ?)`, pid, e.At.UTC().Format(time.RFC3339), e.Kind, e.Path, clip(e.Text, 300), e.Good)
}

func (s *Service) events(ctx context.Context, pid int64, since time.Time) []Event {
	rows, err := s.DB.QueryContext(ctx, `SELECT at, kind, path, text, good FROM diagnosis_events WHERE project_id = ? AND at >= ? ORDER BY at DESC, id DESC LIMIT 100`, pid, since.UTC().Format(time.RFC3339))
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []Event
	for rows.Next() {
		var e Event
		var at string
		rows.Scan(&at, &e.Kind, &e.Path, &e.Text, &e.Good)
		e.At = parseAt(at)
		out = append(out, e)
	}
	return out
}

// failing is the share of each day's uptime checks of the site that failed
func (s *Service) failing(ctx context.Context, pid int64, monitors []string, from time.Time) map[string]float64 {
	if s.Events == nil || len(monitors) == 0 {
		return nil
	}
	args := []any{uint64(pid), from}
	for _, m := range monitors {
		args = append(args, m)
	}
	rows, err := s.Events.QueryContext(ctx, `SELECT strftime(CAST(ts AS DATE), '%Y-%m-%d'), count(*) FILTER (WHERE NOT ok), count(*) FROM uptime_checks WHERE project_id = ? AND ts >= ? AND monitor_id IN (?`+strings.Repeat(", ?", len(monitors)-1)+`) GROUP BY 1`, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var d string
		var bad, n float64
		if rows.Scan(&d, &bad, &n) == nil && n >= 50 && bad > 0 {
			out[d] = bad / n
		}
	}
	return out
}

// phoneTests ask Google to open the homepage and up to two other pages on a phone, beside everything
// else. Only pages the site itself lists are named to Google, never an address out of a visitor's browser
type phoneTests struct {
	s     *Service
	ctx   context.Context
	pid   int64
	in    *Input
	sc    scope
	mu    sync.Mutex
	got   map[string]*Lab
	wg    sync.WaitGroup
	began time.Time
}

// phonePatience is how long someone watching a free check waits for Google: most answers are in well
// before it, and a report without this one thing is better than no report
const phonePatience = 45 * time.Second

func (t *phoneTests) start(p string) {
	if t.began.IsZero() {
		t.began, t.got = time.Now(), map[string]*Lab{}
	}
	s, in, of := t.s, t.in, ""
	if t.pid == 0 {
		of = in.Host + "|"
	}
	keep := func(x *Lab) {
		t.mu.Lock()
		t.got[p] = x
		t.mu.Unlock()
	}
	x := &Lab{}
	at, had := s.cached(t.ctx, t.pid, of+"psi:"+p, x)
	if had && (in.Now.Sub(at) < aDay || s.PageSpeedKey == "" || t.sc.pages != nil) {
		keep(x)
		return
	}
	if s.PageSpeedKey == "" || t.sc.pages != nil {
		return
	}
	u, now := in.Origin+escape(p), in.Now
	t.wg.Add(1)
	go func() {
		defer t.wg.Done()
		got, shot, err := s.pagespeed(t.ctx, u)
		if err != nil {
			slog.Info("diagnosis: pagespeed", "project_id", t.pid, "err", err)
			if had {
				keep(x) // the last answer, with its date
			}
			return
		}
		got.At = now
		s.keep(t.ctx, t.pid, of+"psi:"+p, got)
		if got.Shot {
			s.keep(t.ctx, t.pid, of+"shot:"+p, shot)
		}
		keep(got)
	}()
}

// wait puts what Google has answered in the input
func (t *phoneTests) wait() {
	if t.began.IsZero() {
		return
	}
	done := make(chan struct{})
	go func() { t.wg.Wait(); close(done) }()
	var late <-chan time.Time
	if t.sc.outside {
		late = time.After(time.Until(t.began.Add(phonePatience)))
	}
	select {
	case <-done:
	case <-late:
	case <-t.ctx.Done():
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for p, x := range t.got {
		t.in.Lab[p] = x
	}
}

const maxShot = 500 << 10

func (s *Service) pagespeed(ctx context.Context, u string) (*Lab, string, error) {
	base := s.PageSpeedURL
	if base == "" {
		base = "https://www.googleapis.com/pagespeedonline/v5/runPagespeed"
	}
	ctx, cancel := context.WithTimeout(ctx, 70*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", base+"?"+url.Values{"url": {u}, "strategy": {"mobile"}, "category": {"performance", "accessibility", "seo"}}.Encode(), nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("X-Goog-Api-Key", s.PageSpeedKey) // in a header, so it never lands in an error or a log
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, "", errors.New("pagespeed: " + res.Status)
	}
	type audit struct {
		Score        *float64 `json:"score"`
		NumericValue float64  `json:"numericValue"`
		Details      struct {
			Data  string `json:"data"`
			Items []struct {
				Type    string `json:"type"`
				Snippet string `json:"snippet"`
				Node    struct {
					Snippet   string `json:"snippet"`
					NodeLabel string `json:"nodeLabel"`
				} `json:"node"`
			} `json:"items"`
		} `json:"details"`
	}
	var out struct {
		L struct {
			Full struct {
				Screenshot struct {
					Data   string  `json:"data"`
					Width  float64 `json:"width"`
					Height float64 `json:"height"`
				} `json:"screenshot"`
			} `json:"fullPageScreenshot"`
			Audits map[string]json.RawMessage `json:"audits"`
		} `json:"lighthouseResult"`
		Real struct {
			Whole   bool `json:"origin_fallback"`
			Metrics map[string]struct {
				Percentile float64 `json:"percentile"`
			} `json:"metrics"`
		} `json:"loadingExperience"`
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 12<<20)).Decode(&out); err != nil {
		return nil, "", err
	}
	a := map[string]audit{}
	for _, k := range []string{"total-byte-weight", "largest-contentful-paint", "lcp-breakdown-insight", "final-screenshot"} {
		var one audit
		json.Unmarshal(out.L.Audits[k], &one)
		a[k] = one
	}
	x := &Lab{Weight: int64(a["total-byte-weight"].NumericValue), LCP: a["largest-contentful-paint"].NumericValue}
	x.Seen = x.LCP > 0 // something was painted
	for _, i := range a["lcp-breakdown-insight"].Details.Items {
		if l := i.Node.NodeLabel; l != "" {
			x.Biggest = clip(l, 120)
		}
	}
	if m := out.Real.Metrics; m["LARGEST_CONTENTFUL_PAINT_MS"].Percentile > 0 {
		x.Real = &Field{LCP: m["LARGEST_CONTENTFUL_PAINT_MS"].Percentile, INP: m["INTERACTION_TO_NEXT_PAINT"].Percentile, CLS: m["CUMULATIVE_LAYOUT_SHIFT_SCORE"].Percentile / 100, Whole: out.Real.Whole}
	}
	full := out.L.Full.Screenshot
	shot := full.Data
	if len(shot) == 0 || len(shot) > maxShot { // only the first screen, so nothing can be marked on it
		shot = a["final-screenshot"].Details.Data
	}
	if shot == full.Data && full.Width > 0 {
		x.Places, x.Tall = places(out.L.Audits, full.Width, full.Height), math.Round(full.Height/full.Width*1000)/1000
	}
	if kind, raw := picture(shot); kind != "" && len(raw) > 0 && len(shot) <= maxShot {
		x.Shot = true
	} else {
		shot = ""
	}
	return x, shot, nil
}

// picture reads a data: address, and only accepts pictures
func picture(d string) (string, []byte) {
	head, body, ok := strings.Cut(strings.TrimPrefix(d, "data:"), ";base64,")
	if !ok || (head != "image/jpeg" && head != "image/webp" && head != "image/png") {
		return "", nil
	}
	b, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		return "", nil
	}
	return head, b
}

// registered: the domain's first day and its last, asked of its registry once a month, and every day
// when the last one is near
func (s *Service) registered(ctx context.Context, pid int64, in *Input) (time.Time, time.Time) {
	var kept struct {
		Host     string
		At, Ends time.Time
	}
	key := "registered"
	if pid == 0 {
		key = in.Host + "|registered"
	}
	if at, ok := s.cached(ctx, pid, key, &kept); ok && kept.Host == in.Host {
		keep := 30 * 24 * time.Hour
		if !kept.Ends.IsZero() && kept.Ends.Sub(in.Now) < 45*24*time.Hour {
			keep = aDay
		}
		if in.Now.Sub(at) < keep {
			return kept.At, kept.Ends
		}
	}
	c, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	kept.Host, kept.Ends = in.Host, time.Time{}
	if s.Registered != nil {
		kept.At = s.Registered(c, hostOnly(in.Host))
	} else {
		kept.At, kept.Ends = probe.Domain(c, hostOnly(in.Host))
	}
	s.keep(ctx, pid, key, kept)
	return kept.At, kept.Ends
}
