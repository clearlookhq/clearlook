package diagnosis

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"
)

/* The checks (DX-3). Each looks at the Input, writes a row for "All checks", and raises an issue when
 * something is wrong. "Couldn't look" is unknown, never a failure: a source that is down, or a host
 * that turns us away, says nothing about the site. */

// pages nobody means to have in search: signing in, paying, saying thank you
var private = regexp.MustCompile(`(?i)/(log-?in|customer_[a-z_]+|sign-?(in|up|out)|register|account|my-account|cart|basket|checkout|admin|wp-admin|wp-login\.php|dashboard|auth|oauth|callback|password|reset|verify|invite|thank-?(you|s)?|success|order|orders|receipt|unsubscribe|preview|search)(/|$)`)

// titles builders start a project with
var starter = regexp.MustCompile(`(?i)^(vite( \+ .*)?|react app|create next app|next\.js( app)?|lovable (app|generated project)|v0 app|bolt app|my (app|site|website|blog)|untitled( document| page)?|document|home|homepage|index|new site|framer site|webflow site|nuxt( app)?|astro( basics)?|app|website|title)$`)

type diag struct {
	in     *Input
	r      *Report
	issues []*Issue
	look   map[string]*Looked
	why    *reason // behind a fall
}

func (d *diag) check(id, status, value, source string) {
	c := R.Check(id)
	d.r.Checks = append(d.r.Checks, Check{ID: id, Title: c.Title, Stage: c.Stage, Status: status, Value: capital(value), Source: source})
}

// share is how much of the site's visits, or of its showings on Google, some pages carry
func (d *diag) share(paths []string) float64 {
	var visits, shown float64
	in := d.in
	for _, p := range paths {
		if in.Visits != nil {
			if v := in.Visits.Page(p); v != nil {
				visits += float64(v.Visits)
			}
		}
		if in.Google.ok() {
			shown += math.Max(in.Google.Now.Pages[p].Impressions, in.Google.Before.Pages[p].Impressions)
		}
	}
	s, known := 0.0, false
	if in.Visits != nil && in.Visits.Visits >= 20 {
		s, known = visits/float64(in.Visits.Visits), true
	}
	if in.Google.ok() {
		if t := math.Max(in.Google.Now.Total.Impressions, in.Google.Before.Total.Impressions); t >= 20 {
			s, known = math.Max(s, shown/t), true
		}
	}
	if known {
		return s
	}
	// nobody to count yet: the homepage speaks for the site, other pages for their part of it
	for _, p := range paths {
		if p == "/" {
			return 1
		}
	}
	if len(d.look) == 0 {
		return 0
	}
	return float64(len(paths)) / float64(len(d.look))
}

// reach says how many people a week those pages matter to: showings on Google for problems that hide
// a page, visits for the rest
func (d *diag) reach(paths []string, search bool) (int, string, string) {
	in := d.in
	if search && in.Google.ok() {
		var n float64
		for _, p := range paths {
			n += math.Max(in.Google.Now.Pages[p].Impressions, in.Google.Before.Pages[p].Impressions)
		}
		if w := int(math.Round(n / 4)); w > 0 {
			return w, fmt.Sprintf("Google showed %s about %s times a week", them(paths), commas(w)), SrcSearch
		}
	}
	var n int
	if in.Visits != nil {
		for _, p := range paths {
			if v := in.Visits.Page(p); v != nil {
				n += v.Visits
			}
		}
	}
	if w := (n + 2) / 4; w > 0 {
		return w, fmt.Sprintf("About %s visits a week start there", commas(w)), SrcVisitors
	}
	if in.Outside {
		return 0, "", SrcCheck
	}
	return 0, "", SrcVisitors
}

func pagesRead(n int) string {
	if n == 1 {
		return "the page we read"
	}
	return fmt.Sprintf("the %d pages we read", n)
}

func them(paths []string) string {
	if len(paths) == 1 {
		return "it"
	}
	return "them"
}

// raise adds an issue; conf and why say how sure we are, and of what
func (d *diag) raise(id, variant string, pages []string, conf, why string, v vars, ev ...Fact) *Issue {
	rule := R.Check(id)
	key := id
	if variant != "" {
		key = id + "_" + variant
	}
	if v == nil {
		v = vars{}
	}
	agree(v, len(pages))
	u := d.in.Origin
	if len(pages) > 0 {
		u += strings.TrimSuffix(pages[0], "/")
		v["pages"] = pagesText(pages)
		if pages[0] == "/" {
			u = d.in.Origin + "/"
		}
	}
	v["url"], v["origin"], v["id"] = u, d.in.Origin, id
	c := en.Issues[key]
	i := &Issue{ID: id, Variant: variant, Stage: rule.Stage, Title: fill(c.Title, v), Text: fill(c.Text, v), Why: fill(c.Why, v), Pages: pages, Confidence: conf, ConfidenceWhy: why,
		Effort: rule.Effort, Wait: fill(c.Wait, v), Evidence: ev, tier: rule.Tier, v: v}
	i.Affected, i.AffectedText, i.Source = d.reach(pages, rule.Tier == "A")
	i.counts = d.share(pages) >= R.Minimums.PageShare || len(pages) == 0
	i.Blocking = rule.Blocking && i.counts && conf != "low"
	steps := c.Steps[d.r.Platform]
	if len(steps) == 0 {
		steps = c.Steps["default"]
	}
	for _, s := range steps {
		s = fill(s, v)
		i.Steps = append(i.Steps, s)
	}
	d.issues = append(d.issues, i)
	return i
}

func quote(s string) string { return "“" + clip(strings.TrimSpace(s), 120) + "”" }

// mainHost is the address both copies of the homepage name as the main one, with and without www
func (d *diag) mainHost() string {
	home := d.look["/"]
	if home == nil || home.Page == nil || d.in.Twin == nil {
		return ""
	}
	a, err1 := url.Parse(home.Page.Canonical)
	b, err2 := url.Parse(d.in.Twin.Canonical)
	if err1 != nil || err2 != nil || a.Host == "" || !strings.EqualFold(a.Host, b.Host) || !sameSite(a.Host, d.in.Host) {
		return ""
	}
	return a.Host
}

func (d *diag) found() {
	in := d.in
	var pub []*Looked // pages meant to be found
	for i := range in.Pages {
		if l := &in.Pages[i]; l.Path == "/" || !private.MatchString(l.Path) {
			pub = append(pub, l)
		}
	}
	paths := func(f func(*Looked) bool) []string {
		var out []string
		for _, l := range pub {
			if f(l) {
				out = append(out, l.Path)
			}
		}
		return out
	}
	read := func(l *Looked) bool { return l.Browser.OK() && l.Browser.HTML() && l.Page != nil }
	n := 0
	for _, l := range pub {
		if read(l) {
			n++
		}
	}

	/* A1: robots.txt and search engines */
	switch {
	case in.Robots == nil:
		d.check("A1", "unknown", "We couldn't read robots.txt", SrcCheck)
	case in.Robots.Check("Googlebot", "/").Reason == "unreachable":
		d.check("A1", "fail", "robots.txt answers with an error", SrcCheck)
		d.raise("A1", "broken", []string{"/"}, "medium", "Seen directly, at the time of the check.", nil, Fact{"robots.txt answered with a site error", SrcCheck})
	default:
		var dec Decision
		who := map[string]bool{}
		bad := paths(func(l *Looked) bool {
			hit := false
			for _, b := range [][2]string{{"Googlebot", "Google"}, {"Bingbot", "Bing"}} {
				if x := in.Robots.Check(b[0], l.Path); !x.Allowed {
					if !hit && dec.Line == 0 {
						dec = x
					}
					hit, who[b[1]] = true, true
				}
			}
			return hit
		})
		if len(bad) == 0 {
			d.check("A1", "pass", "Google and Bing may read your pages", SrcCheck)
			break
		}
		// a wishlist or an account page is closed on purpose; with no visits to say it matters, only the
		// homepage or most of the site does
		if in.Outside && bad[0] != "/" && len(bad)*2 <= len(pub) {
			d.check("A1", "pass", "Google and Bing may read your main pages. "+capital(pagesText(bad))+" "+map[bool]string{true: "is", false: "are"}[len(bad) == 1]+" closed, which looks intended", SrcCheck)
			break
		}
		var names []string
		for _, x := range []string{"Google", "Bing"} {
			if who[x] {
				names = append(names, x)
			}
		}
		d.check("A1", "fail", fmt.Sprintf("Line %d: %s", dec.Line, clip(dec.Text, 80)), SrcCheck)
		d.raise("A1", "", bad, "high", "The line is in your robots.txt now.", vars{"line": fmt.Sprint(dec.Line), "quote": quote(dec.Text), "who": list(names)},
			Fact{fmt.Sprintf("Line %d of robots.txt says %s", dec.Line, quote(dec.Text)), SrcCheck})
	}

	/* A2: noindex */
	homeHidden := len(pub) > 0 && pub[0].Page != nil && pub[0].Page.NoIndex != ""
	meant := 0
	bad := paths(func(l *Looked) bool {
		if l.Page == nil || l.Page.NoIndex == "" || !l.Browser.OK() {
			return false
		}
		// a page that is in no sitemap and never showed on Google is most likely hidden on purpose
		if l.Path == "/" || homeHidden || in.Sitemap[l.Path] || (in.Google.ok() && (in.Google.Now.Pages[l.Path].Impressions > 0 || in.Google.Before.Pages[l.Path].Impressions > 0)) {
			return true
		}
		meant++
		return false
	})
	switch {
	case len(bad) > 0:
		where := "tag"
		if p := d.look[bad[0]]; p.Page.NoIndex == "header" {
			where = "header"
		}
		ev := []Fact{{fmt.Sprintf("A noindex %s on %s", where, pagesText(bad)), SrcCheck}}
		why := "The " + where + " is on the page now."
		for _, p := range bad {
			if x, ok := d.inspection(p); ok && strings.HasPrefix(x.IndexingState, "BLOCKED_BY") {
				ev = append(ev, Fact{"Google says " + pageName(p) + " asks not to be listed", SrcSearch})
				why = "We see it on the page, and Google says the same."
				break
			}
		}
		d.check("A2", "fail", fmt.Sprintf("noindex on %s", pagesText(bad)), SrcCheck)
		if bad[0] == "/" || homeHidden || !in.Outside {
			d.raise("A2", "", bad, "high", why, vars{"where": where}, ev...)
		} else { // a page or two, and nobody's visits to say it matters
			d.raise("A2", "some", bad, "medium", "The "+where+" is there, and so is the page in your sitemap. Only you know which one you meant.", vars{"where": where}, ev...)
		}
	case n == 0:
		d.check("A2", "unknown", "We couldn't read your pages", SrcCheck)
	case meant > 0:
		d.check("A2", "pass", fmt.Sprintf("%d asking not to be listed, which looks intended", meant), SrcCheck)
	default:
		d.check("A2", "pass", "None on "+pagesRead(n), SrcCheck)
	}

	/* A3: pages that don't open */
	broken := paths(func(l *Looked) bool {
		f := l.Browser
		return l.Path != "/" && f != nil && f.Problem == "" && (f.Status == 404 || f.Status == 410 || (f.Status >= 500 && f.Header.Get("Cf-Mitigated") == ""))
	})
	if len(broken) > 0 {
		st := d.look[broken[0]].Browser.Status
		p := "“page missing”"
		if st >= 500 {
			p = "a site error"
		}
		d.check("A3", "fail", fmt.Sprintf("%s: %d", broken[0], st), SrcCheck)
		d.raise("A3", map[bool]string{true: "linked"}[in.Outside], broken, "high", "We opened them during the check.", vars{"problem": p}, Fact{fmt.Sprintf("%s answered %d", broken[0], st), SrcCheck})
	} else if n > 0 {
		d.check("A3", "pass", "Each opened: "+pagesRead(n), SrcCheck)
	} else {
		d.check("A3", "unknown", "We couldn't open your pages", SrcCheck)
	}

	/* A4: the main version of a page */
	target := ""
	agreeG := false
	other := paths(func(l *Looked) bool {
		if !read(l) || l.Page.Canonical == "" {
			return false
		}
		u, err := url.Parse(l.Page.Canonical)
		if err != nil || u.Host == "" {
			return false
		}
		if sameSite(u.Host, in.Host) && (cleanPath(u.Path) != "/" || l.Path == "/") {
			return false
		}
		if target == "" {
			target = clip(l.Page.Canonical, 100)
		}
		if x, ok := d.inspection(l.Path); ok && x.GoogleCanonical != "" && strings.TrimRight(x.GoogleCanonical, "/") == strings.TrimRight(l.Page.Canonical, "/") {
			agreeG = true
		}
		return true
	})
	// /home naming / is how it should be. It is a fault when page after page does, with its own words
	if len(other) > 0 && !agreeG {
		home, own := d.look["/"], 0
		for _, p := range other {
			l := d.look[p]
			if p == "/" || home == nil || home.Page == nil || l.Page.Title != home.Page.Title {
				own++
			}
		}
		if other[0] != "/" && (own < 2 || own*3 < n) {
			other = nil
		}
	}
	switch {
	case len(other) > 0:
		conf, why := "medium", "The page names it now. Sometimes this is on purpose."
		ev := []Fact{{pagesText(other) + " → " + target, SrcCheck}}
		if agreeG {
			conf, why = "high", "The page names it, and Google chose that one."
			ev = append(ev, Fact{"Google picked " + target + " as the main version", SrcSearch})
		}
		d.check("A4", "fail", "Points at "+target, SrcCheck)
		d.raise("A4", "", other, conf, why, vars{"target": target}, ev...)
	case n == 0:
		d.check("A4", "unknown", "We couldn't read your pages", SrcCheck)
	default:
		d.check("A4", "pass", "No page names another as its main version", SrcCheck)
	}

	/* A5: one address */
	a5, named, how := "", "", "fail"
	for _, o := range in.Other {
		if o == nil || o.Problem != "" || len(o.Chain) == 0 {
			continue
		}
		start := o.Chain[0].URL
		end, err := url.Parse(o.URL)
		if err != nil {
			continue
		}
		if o.OK() && end.Scheme == "http" && strings.HasPrefix(in.Origin, "https://") {
			d.raise("A5", "http", []string{"/"}, "low", "Seen directly. On its own it rarely costs visitors.", vars{"other": start}, Fact{start + " answered 200 without moving to https", SrcCheck})
			a5 = start + " opens without encryption"
		} else if o.OK() && end.Scheme == "https" && !strings.EqualFold(end.Host, in.Host) && sameSite(end.Host, in.Host) {
			// with and without www is common and rarely costs anyone: Google picks one by itself.
			// When both copies already name the same main address there is nothing to do at all
			if m := d.mainHost(); m != "" {
				named = m
				continue
			}
			d.raise("A5", "", []string{"/"}, "low", "Google usually picks one by itself.", vars{"a": end.Host, "b": in.Host, "other": start}, Fact{end.Host + " and " + in.Host + " both answered 200, and the pages don't name one as the main address", SrcCheck})
			how = "info" // worth knowing, not a fault
			a5 = "Both " + end.Host + " and " + in.Host + " open your site"
		} else if hops := len(o.Chain) - 1; hops > 2 {
			d.raise("A5", "chain", []string{"/"}, "low", "Seen directly. On its own it rarely costs visitors.", vars{"other": start, "n": fmt.Sprint(hops)}, Fact{fmt.Sprintf("%d redirects from %s", hops, start), SrcCheck})
			a5 = fmt.Sprintf("%d redirects from %s", hops, start)
		}
		if a5 != "" {
			d.check("A5", how, a5, SrcCheck)
			break
		}
	}
	if a5 == "" && named != "" {
		d.check("A5", "pass", "It opens with and without www, and your pages name "+named+" as the main one", SrcCheck)
	} else if a5 == "" && len(in.Other) > 0 {
		d.check("A5", "pass", "Other addresses lead to "+in.Origin, SrcCheck)
	} else if a5 == "" {
		d.check("A5", "unknown", "We couldn't try your other addresses", SrcCheck)
	}

	/* A6: empty to bots */
	var empty, emptyAI, unsure []string
	guessed := false // one was called empty by its meaning, not by its markup
	least := math.MaxInt
	for _, l := range pub {
		if !read(l) {
			continue
		}
		lab := in.Lab[l.Path]
		e, sure := l.Page.Empty(R.EmptyToBots.Words, lab != nil && lab.Seen)
		w := l.Page.Words
		if e && l.AI != nil && l.AI.Words >= R.EmptyToBots.Words {
			e = false // built ahead for crawlers: what they get is what counts
		}
		if !e {
			continue
		}
		if m := in.Meant[l.Path]; !sure && m.Clear {
			continue // few words, and they do say it
		} else if !sure && m.Unclear != "sure" {
			unsure = append(unsure, l.Path)
			continue
		} else if !sure {
			guessed = true
		}
		least = min(least, w)
		x, ok := d.inspection(l.Path)
		if (l.Google != nil && l.Google.Words >= R.EmptyToBots.Words) || (ok && x.Verdict == "PASS") {
			emptyAI = append(emptyAI, l.Path)
		} else {
			empty = append(empty, l.Path)
		}
	}
	for _, g := range []struct {
		pages   []string
		variant string
	}{{empty, ""}, {emptyAI, "ai"}} {
		if len(g.pages) == 0 {
			continue
		}
		l := d.look[g.pages[0]]
		ev := []Fact{{wordCount(l.Page.Words) + " in " + pageName(l.Path) + " as sent", SrcCheck}}
		why := "Few words"
		if l.Page.Container != "" {
			ev = append(ev, Fact{"The part that should hold the page, " + l.Page.Container + ", is empty", SrcCheck})
			why += ", and an empty place where the page should be"
		}
		if lab := in.Lab[l.Path]; lab != nil && lab.Seen {
			ev = append(ev, Fact{"The same page shows content once its code runs", SrcLab})
			why += ", while Google's test shows a full page"
		}
		v := vars{"words": wordCount(l.Page.Words), "which": "Some of your pages arrive"}
		if len(g.pages) == 1 {
			v["which"] = pageName(l.Path) + " arrives"
		}
		home := l.Path == "/"
		if !home && g.variant == "" {
			g.variant = "pages"
		}
		conf := "high"
		if guessed {
			conf, why = "medium", why+", and nothing in them says what the page is"
		}
		i := d.raise("A6", g.variant, g.pages, conf, why+".", v, ev...)
		// one page beside a homepage that reads well doesn't hide the site
		i.Blocking = i.Blocking && (home || d.share(g.pages) >= 0.5)
	}
	switch {
	case len(empty)+len(emptyAI) > 0:
		d.check("A6", "fail", fmt.Sprintf("%d words in %s", least, pagesText(append(append([]string{}, empty...), emptyAI...))), SrcCheck)
	case n == 0:
		d.check("A6", "unknown", "We couldn't read your pages", SrcCheck)
	case len(unsure) > 0:
		d.check("A6", "unknown", pagesText(unsure)+" has few words; it may be mostly pictures", SrcCheck)
	default:
		d.check("A6", "pass", fmt.Sprintf("%s words in your homepage as sent", commas(pub[0].Page.wordsOr0())), SrcCheck)
	}
	// both issues about empty pages never compete: the bigger one speaks, for blocking only when Google is affected
	for _, i := range d.issues {
		if i.ID == "A6" && i.Variant == "ai" {
			i.Blocking = false
		}
	}

	/* A7: AI search assistants */
	groups := map[string][]Access{}
	unknown := 0
	for _, a := range in.Access {
		if a.Purpose != "search" {
			continue
		}
		switch {
		case a.Status == BlockedRobots && a.Cloudflare:
			groups["cloudflare"] = append(groups["cloudflare"], a)
		case a.Status == BlockedRobots:
			groups[""] = append(groups[""], a)
		case a.Status == BlockedHost:
			groups["host"] = append(groups["host"], a)
		case a.Status != Allowed:
			unknown++
		}
	}
	for _, k := range []string{"", "cloudflare", "host"} {
		g := groups[k]
		if len(g) == 0 {
			continue
		}
		var names, bots []string
		for _, a := range g {
			names, bots = append(names, strings.TrimSuffix(a.Label, " search")), append(bots, a.Name)
		}
		v := vars{"names": list(names), "bots": list(bots), "bot": bots[0], "line": fmt.Sprint(g[0].Line), "quote": quote(g[0].Text), "status": g[0].Text}
		conf, why := "high", "The line is in your robots.txt now."
		ev := Fact{fmt.Sprintf("Line %d of robots.txt says %s", g[0].Line, quote(g[0].Text)), SrcCheck}
		if k == "host" {
			conf, why = "medium", "We asked once with that name. Hosts sometimes treat the real one differently."
			ev = Fact{g[0].Why, SrcCheck}
		}
		i := d.raise("A7", k, nil, conf, why, v, ev)
		i.Affected, i.AffectedText, i.Source = 0, "People asking "+list(names)+" about you can't be sent here", SrcCheck
		if in.Visits != nil && in.Visits.AI > 0 {
			i.Affected = max(1, in.Visits.AI/4)
			i.AffectedText, i.Source = fmt.Sprintf("AI assistants sent at least %s visits in 28 days", commas(in.Visits.AI)), SrcVisitors
		}
	}
	switch {
	case len(groups) > 0:
		d.check("A7", "fail", "See Who gets in", SrcCheck)
	case len(in.Access) == 0:
		d.check("A7", "unknown", "Not checked yet", SrcCheck)
	case unknown > 0:
		d.check("A7", "unknown", "Nothing we can see stops them", SrcCheck)
	default:
		d.check("A7", "pass", "Each one visited in the last 14 days", SrcCheck)
	}

	/* A8: outages */
	if !in.Watched {
		d.check("A8", "unknown", "Uptime isn't watching this site", SrcCheck)
	} else {
		var total time.Duration
		times := 0
		last := ""
		for _, o := range in.Outages {
			end := o.End
			if end.IsZero() {
				end = in.Now
			}
			if end.Before(in.Now.AddDate(0, 0, -14)) {
				continue
			}
			total += end.Sub(o.Start)
			times++
			last = "The last one started on " + o.Start.Format("2 January at 15:04") + " UTC."
		}
		if total >= 10*time.Minute {
			t := "once"
			if times > 1 {
				t = fmt.Sprintf("%d times", times)
			}
			conf, why := "low", "Seen by Uptime. It was short, so it explains little by itself."
			if total >= 3*time.Hour {
				conf, why = "high", "Uptime saw it fail, more than once in a row."
			}
			i := d.raise("A8", "", nil, conf, why, vars{"length": length(total), "times": t, "last": last}, Fact{fmt.Sprintf("Down %s in the last 14 days, %s in all", t, length(total)), SrcCheck})
			i.Blocking = false
			i.Affected, i.AffectedText, i.Source = 0, "", SrcVisitors
			if in.Visits != nil && in.Visits.Visits > 0 {
				if m := int(float64(in.Visits.Visits) / 28 / 24 * total.Hours()); m > 0 {
					i.Affected, i.AffectedText = max(1, m/2), fmt.Sprintf("About %s visits would normally come in that time", commas(m))
				}
			}
			d.check("A8", "fail", "Down for "+length(total)+" in 14 days", SrcCheck)
		} else {
			seen := "in 14 days"
			if in.WatchedFor == 1 {
				seen = "since we started watching today"
			} else if in.WatchedFor > 0 && in.WatchedFor < 14 {
				seen = fmt.Sprintf("in the %d days we have watched", in.WatchedFor)
			}
			d.check("A8", "pass", "No outage over 10 minutes "+seen, SrcCheck)
		}
	}

	/* A9: listed and linked */
	switch {
	case in.Sitemap == nil:
		d.check("A9", "info", "No sitemap found. Adding one helps Google find new pages", SrcCheck)
	case n < 3 || in.SitemapCut:
		d.check("A9", "pass", "Pages in your sitemap: "+commas(len(in.Sitemap)), SrcCheck)
	default:
		linked := map[string]bool{"/": true}
		for _, l := range pub {
			if l.Page != nil {
				for _, x := range l.Page.Links {
					if x != l.Path {
						linked[x] = true
					}
				}
			}
		}
		lost := paths(func(l *Looked) bool { return read(l) && !in.Sitemap[l.Path] && !linked[l.Path] && l.Page.NoIndex == "" })
		// with empty pages there are no links to read: that is A6's problem, not this one
		if len(lost) > 0 && len(empty)+len(emptyAI) == 0 {
			d.check("A9", "fail", pagesText(lost), SrcCheck)
			d.raise("A9", "", lost, "low", "Other pages of yours, that we didn't read, may link to them.", nil, Fact{"Not in the sitemap and not linked from the pages we read", SrcCheck})
		} else {
			d.check("A9", "pass", "Pages in your sitemap: "+commas(len(in.Sitemap)), SrcCheck)
		}
	}

	/* A10: Search Console */
	switch st := googleState(in.Google); st {
	case "ok", "stale":
		d.check("A10", "pass", in.Google.Property, SrcSearch)
	case "reconnect":
		d.check("A10", "unknown", "Needs to be connected again", SrcSearch)
	case "wrong_site":
		d.check("A10", "fail", in.Google.Property+" isn't this site", SrcSearch)
	default:
		d.check("A10", "info", "Not connected", SrcSearch)
	}

	/* O1: llms.txt, for information only */
	if in.LLMs != nil {
		v := "You don't have one. Almost nothing reads it, so you aren't missing anything"
		if *in.LLMs {
			v = "You have one. Almost nothing reads it"
		}
		d.check("O1", "info", v, SrcCheck)
	}
}

func (p *Page) wordsOr0() int {
	if p == nil {
		return 0
	}
	return p.Words
}

func googleState(g *GoogleData) string {
	if g == nil || g.State == "" {
		return "none"
	}
	return g.State
}

var sharers = map[string]bool{"WhatsApp": true, "X": true, "LinkedIn": true, "Facebook": true, "Telegram": true, "Instagram": true, "Threads": true, "Reddit": true, "Slack": true, "Discord": true}

func (d *diag) clicked() {
	in := d.in
	var pub []*Looked
	for i := range in.Pages {
		l := &in.Pages[i]
		if l.Browser.OK() && l.Browser.HTML() && l.Page != nil && (l.Path == "/" || !private.MatchString(l.Path)) {
			if l.Page.Words < R.EmptyToBots.Words && l.AI != nil && l.AI.Words > l.Page.Words {
				x := *l // built ahead for crawlers: judge the words they are given
				x.Page = l.AI
				l = &x
			}
			pub = append(pub, l)
		}
	}
	if len(pub) == 0 {
		for _, id := range []string{"C1", "C2", "C3", "C4"} {
			d.check(id, "unknown", "We couldn't read your pages", SrcCheck)
		}
	} else {
		/* C1: titles */
		same := map[string][]string{}
		var none, start, noDesc []string
		for _, l := range pub {
			switch t := strings.TrimSpace(l.Page.Title); {
			case t == "":
				none = append(none, l.Path)
			case starter.MatchString(t):
				start = append(start, l.Path)
			default:
				same[t] = append(same[t], l.Path)
			}
			if l.Page.Description == "" {
				noDesc = append(noDesc, l.Path)
			}
		}
		vague, vagueSure := d.graded(func(m Meant) string { return surer(m.Vague, m.Off) })
		stock, stockSure := d.graded(func(m Meant) string { return m.Desc })
		var dup []string
		dupTitle := ""
		for t, ps := range same {
			if len(ps) >= 3 && (len(ps) > len(dup) || (len(ps) == len(dup) && t < dupTitle)) {
				dup, dupTitle = ps, t
			}
		}
		switch {
		case len(none) > 0:
			v := vars{"what": capital(pagesText(none)) + map[bool]string{true: " has no title, so Google makes one up.", false: " have no title, so Google makes one up."}[len(none) == 1], "title": map[bool]string{true: "A page has no title", false: fmt.Sprintf("%d pages have no title", len(none))}[len(none) == 1]}
			d.raise("C1", "", none, "high", "The page has no title tag with words in it.", v, Fact{"No title on " + pagesText(none), SrcCheck})
			d.check("C1", "fail", "No title on "+pagesText(none), SrcCheck)
		case len(start) > 0:
			t := ""
			for _, l := range pub {
				if l.Path == start[0] {
					t = quote(l.Page.Title)
				}
			}
			d.raise("C1", "", start, "high", "It is the title in the page now.", vars{"what": "The title of " + pagesText(start) + " is still " + t + ", which says nothing about you.", "title": "Your title still says " + t}, Fact{"Title: " + t, SrcCheck})
			d.check("C1", "fail", "Still "+t, SrcCheck)
		case len(dup) > 0:
			d.raise("C1", "", dup, "medium", "We read the titles of "+fmt.Sprint(len(pub))+" pages.", vars{"what": fmt.Sprintf("%d of your pages share the title %s, so people can't tell them apart in search results.", len(dup), quote(dupTitle)), "title": fmt.Sprintf("%d pages share one title", len(dup))}, Fact{fmt.Sprintf("%d pages titled %s", len(dup), quote(dupTitle)), SrcCheck})
			d.check("C1", "fail", fmt.Sprintf("%d pages share a title", len(dup)), SrcCheck)
		case len(vague) > 0 && vagueSure == "medium":
			d.vagueTitle(vague, vagueSure)
		case len(noDesc) > 0:
			d.raise("C1", "description", noDesc, "low", "Google often writes its own, so this matters less than a title.", vars{"what": capital(pagesText(noDesc)) + map[bool]string{true: " has no description, so Google picks a line from the page.", false: " have no description, so Google picks a line from each page."}[len(noDesc) == 1]}, Fact{"No description on " + pagesText(noDesc), SrcCheck})
			d.check("C1", "fail", "No description on "+pagesText(noDesc), SrcCheck)
		case len(vague) > 0:
			d.vagueTitle(vague, vagueSure)
		case len(stock) > 0:
			what := "reads like words that could be on any page"
			if in.Meant[stock[0]].DescKind == "list" {
				what = "reads like a list of keywords"
			}
			v := vars{"what": "The description of " + pagesText(stock) + " " + what + ".", "title": "A description that gives no reason to click"}
			d.raise("C1", "", stock, stockSure, readMeaning, v, Fact{"Description: " + quote(d.look[stock[0]].Page.Description), SrcCheck})
			d.check("C1", "fail", "Description on "+pagesText(stock), SrcCheck)
		default:
			d.check("C1", "pass", "Looked right on "+pagesRead(len(pub)), SrcCheck)
		}

		/* C2: structured data */
		var bad []string
		kinds := map[string]bool{}
		for _, l := range pub {
			if l.Page.JSONLDBroken > 0 {
				bad = append(bad, l.Path)
			}
			for _, t := range l.Page.JSONLD {
				kinds[t] = true
			}
		}
		if len(bad) > 0 {
			d.raise("C2", "", bad, "low", "It only affects the extras beside your result.", nil, Fact{"Structured data with a missing or broken part on " + pagesText(bad), SrcCheck})
			d.check("C2", "fail", pagesText(bad), SrcCheck)
		} else if len(kinds) == 0 {
			d.check("C2", "info", "None, which is fine for most sites", SrcCheck)
		} else {
			var k []string
			for t := range kinds {
				k = append(k, t)
			}
			sort.Strings(k)
			d.check("C2", "pass", clip(strings.Join(k, ", "), 80), SrcCheck)
		}

		/* C3: link previews */
		var shared, all int
		if in.Visits != nil {
			all = in.Visits.Visits
			for _, c := range in.Visits.Channels {
				if sharers[c.Name] {
					shared += c.Visits
				}
			}
		}
		what, why, how := "", "", ""
		var weak []string
		for _, l := range pub {
			img := l.Page.OG["og:image"]
			if img == "" {
				img = l.Page.OG["twitter:image"]
			}
			w, v := "", "" // v: a picture is there, so the title can't say there is none
			switch {
			case img == "":
				w, why = "no picture", "There is no picture set for sharing."
			case !strings.HasPrefix(img, "http://") && !strings.HasPrefix(img, "https://"):
				w, why = "no picture, because its address isn't complete", "The picture's address has no https:// at the start."
			case l.Image != nil && !l.Image.OK:
				w, why = "a picture that doesn't load", "We tried to open the picture."
			case l.Image != nil && l.Image.Bytes > R.PreviewImage.MaxBytes:
				v = "heavy"
				w, why = fmt.Sprintf("no picture on WhatsApp, because it is %s and WhatsApp stops at 600 KB", megabytes(l.Image.Bytes)), "We measured the picture."
			case l.Image != nil && l.Image.Width > 0 && l.Image.Width < R.PreviewImage.MinWidth:
				v = "shape"
				w, why = fmt.Sprintf("a tiny picture, %d pixels wide", l.Image.Width), "We measured the picture."
			case l.Image != nil && l.Image.Height > 0 && float64(l.Image.Width)/float64(l.Image.Height) > R.PreviewImage.MaxRatio:
				v = "shape"
				w, why = fmt.Sprintf("a picture too wide to show, %d by %d pixels", l.Image.Width, l.Image.Height), "We measured the picture."
			case l.Page.OGBeyond:
				w, why = "no picture, because its details come too far down the page", "They come after the first 300 KB."
			}
			if w != "" && (what == "" || w == what) {
				what, how = w, v
				weak = append(weak, l.Path)
			}
		}
		if len(weak) > 0 {
			conf, sure := "low", why+" Few of your visits come from shared links so far."
			if in.Outside {
				sure = why
			}
			if all >= 50 && float64(shared)/float64(all) >= 0.1 {
				conf, sure = "medium", why+" "+percent(float64(shared)/float64(all))+" of your visits come from shared links."
			}
			i := d.raise("C3", how, weak, conf, sure, vars{"what": what}, Fact{capital(pagesText(weak)) + ": " + what, SrcCheck})
			if shared > 0 {
				i.Affected, i.AffectedText, i.Source = max(1, shared/4), fmt.Sprintf("About %s visits a week come from shared links", commas(max(1, shared/4))), SrcVisitors
			}
			d.check("C3", "fail", pagesText(weak)+": "+what, SrcCheck)
		} else {
			d.check("C3", "pass", "Title and picture show when shared", SrcCheck)
		}

		/* C4: the icon */
		if in.Icon == nil {
			d.check("C4", "unknown", "We couldn't look for it", SrcCheck)
		} else if *in.Icon {
			d.check("C4", "pass", "Found", SrcCheck)
		} else {
			d.raise("C4", "", []string{"/"}, "low", "It is a small thing.", nil, Fact{"No icon in the page or at /favicon.ico", SrcCheck})
			d.check("C4", "fail", "No icon", SrcCheck)
		}
	}

	/* C5: clicks against the site's own pages at the same place in the results */
	if !in.Google.ok() {
		d.check("C5", "unknown", "Needs Search Console", SrcSearch)
		return
	}
	type pg struct {
		path     string
		ctr, imp float64
	}
	buckets := map[int][]pg{}
	for p, r := range in.Google.Now.Pages {
		if r.Impressions >= R.Minimums.ClickedImpressions && r.Position <= 10 {
			b := 0
			if r.Position > 3 {
				b = 1
			}
			buckets[b] = append(buckets[b], pg{p, r.Clicks / r.Impressions, r.Impressions})
		}
	}
	var weak []pg
	var med float64
	judged := false
	for _, b := range []int{0, 1} {
		ps := buckets[b]
		if len(ps) < 5 {
			continue
		}
		judged = true
		sort.Slice(ps, func(i, j int) bool { return ps[i].ctr < ps[j].ctr })
		m := ps[len(ps)/2].ctr
		for _, p := range ps {
			// half the median, and far enough below it not to be chance
			if m > 0 && p.ctr < m/2 && (m-p.ctr) > 3*math.Sqrt(m*(1-m)/p.imp) {
				weak = append(weak, p)
				med = m
			}
		}
	}
	if len(weak) == 0 {
		if judged {
			d.check("C5", "pass", "No page falls far behind your others", SrcSearch)
		} else {
			d.check("C5", "unknown", "Too few pages shown often enough to compare", SrcSearch)
		}
		return
	}
	sort.Slice(weak, func(i, j int) bool { return weak[i].imp*(med-weak[i].ctr) > weak[j].imp*(med-weak[j].ctr) })
	var ps []string
	var lost float64
	for _, w := range weak {
		ps = append(ps, w.path)
		lost += w.imp * (med - w.ctr) / 4
	}
	i := d.raise("C5", "", ps, "medium", fmt.Sprintf("Based on %s times shown.", commas(int(weak[0].imp))), vars{"share": "less than half"},
		Fact{fmt.Sprintf("%s: %.1f%% of people click, against %.1f%% for your pages in the same place", weak[0].path, weak[0].ctr*100, med*100), SrcSearch})
	i.Affected, i.AffectedText, i.Source = int(lost), fmt.Sprintf("About %s more clicks a week if %s caught up", commas(int(lost)), map[bool]string{true: "it", false: "they"}[len(ps) == 1]), SrcSearch
	d.check("C5", "fail", pagesText(ps), SrcSearch)
}

// testAs is how Lighthouse is told to open a page the way that device does
func testAs(d string) string {
	if d == "mobile" || d == "tablet" {
		return "--form-factor=mobile"
	}
	return "--preset=desktop"
}

func deviceName(d string) string {
	switch d {
	case "mobile":
		return "phones"
	case "tablet":
		return "tablets"
	}
	return "computers"
}

// field judges speed by Google's public record of real visits, where we have none of our own
func (d *diag) field(f *Field) {
	say, poor := "", false
	for _, m := range []struct {
		v   float64
		b   Band
		say string
	}{
		{f.LCP, R.Speed.LCP, fmt.Sprintf("the main part of the page takes more than %.1f seconds to appear", math.Floor(f.LCP/100)/10)},
		{f.INP, R.Speed.INP, fmt.Sprintf("a tap takes more than %.1f seconds to get an answer", math.Floor(f.INP/100)/10)},
		{f.CLS, R.Speed.CLS, "the page jumps around while it loads"},
	} {
		if m.v > m.b.Good && (say == "" || m.v > m.b.Poor && !poor) {
			say, poor = m.say, m.v > m.b.Poor
		}
	}
	if say == "" {
		d.check("B1", "pass", "Fast for at least 3 in 4 visits Google has seen", SrcLab)
		return
	}
	conf, why := "medium", "Google's public record of real visits, over the last 28 days."
	if poor {
		conf = "high"
	}
	if f.Whole {
		why += " It is of the whole site, as your homepage alone has too few."
	}
	i := d.raise("B1", "", []string{"/"}, conf, why, vars{"device": "phones", "what": say, "as": testAs("mobile")}, Fact{capital(say) + ", for at least 1 in 4 visits Google has seen", SrcLab})
	i.counts = true
	d.check("B1", "fail", "Slow on phones", SrcLab)
}

func (d *diag) stayed() {
	in := d.in
	v := in.Visits

	/* B1: speed for real people */
	type slow struct {
		dev, what, check string
		poor             bool
		loads            int
	}
	var worst *slow
	measured := 0
	if v != nil {
		for _, dev := range []string{"mobile", "desktop", "tablet"} {
			s := v.Speed[dev]
			if s.Loads < R.Minimums.StayedVisits {
				continue
			}
			measured += s.Loads
			var x *slow
			// the worst of the three, against Google's bands
			for _, m := range []struct {
				ok   bool
				v    float64
				b    Band
				say  string
				unit string
			}{
				{s.LCP.Valid, s.LCP.Float64, R.Speed.LCP, "the main part of the page takes more than %.1f seconds to appear", "lcp"},
				{s.INP.Valid, s.INP.Float64, R.Speed.INP, "a tap takes more than %.0f thousandths of a second to answer", "inp"},
				{s.CLS.Valid, s.CLS.Float64, R.Speed.CLS, "the page jumps around while it loads", "cls"},
			} {
				if !m.ok || m.v <= m.b.Good {
					continue
				}
				say := m.say
				switch m.unit {
				case "lcp":
					say = fmt.Sprintf(m.say, math.Floor(m.v/100)/10)
				case "inp":
					say = fmt.Sprintf("a tap takes more than %.1f seconds to get an answer", math.Floor(m.v/100)/10)
				}
				poor := m.v > m.b.Poor
				if x == nil || (poor && !x.poor) {
					x = &slow{dev, say, "", poor, s.Loads}
				}
			}
			if x != nil && (worst == nil || (x.poor && !worst.poor)) {
				worst = x
			}
		}
	}
	switch {
	case worst != nil:
		var pages []string
		for _, p := range v.Pages {
			if s := p.Speed[worst.dev]; s.Loads >= 20 && ((s.LCP.Valid && s.LCP.Float64 > R.Speed.LCP.Good) || (s.INP.Valid && s.INP.Float64 > R.Speed.INP.Good) || (s.CLS.Valid && s.CLS.Float64 > R.Speed.CLS.Good)) {
				pages = append(pages, p.Path)
			}
			if len(pages) == 5 {
				break
			}
		}
		if len(pages) == 0 {
			pages = []string{"/"}
		}
		conf, why := "low", fmt.Sprintf("Based on %s real page loads. It is only a little slow, so it explains little by itself.", commas(worst.loads))
		if worst.poor {
			conf, why = "medium", fmt.Sprintf("Based on %s real page loads.", commas(worst.loads))
		}
		ev := []Fact{{capital(worst.what) + ", for at least 1 in 4 on " + deviceName(worst.dev), SrcVisitors}}
		if lab := in.Lab[pages[0]]; lab != nil && lab.LCP > R.Speed.LCP.Poor && worst.poor {
			conf, why = "high", why+" Google's own test of the page agrees."
			ev = append(ev, Fact{fmt.Sprintf("%.1f seconds in Google's test on a slow phone", lab.LCP/1000), SrcLab})
		}
		i := d.raise("B1", "", pages, conf, why, vars{"device": deviceName(worst.dev), "what": worst.what, "as": testAs(worst.dev)}, ev...)
		i.counts = true
		onDev := 0
		for _, p := range v.Pages {
			l := p.Leave[worst.dev]
			onDev += max(l.Measured, 0)
		}
		if w := onDev / 4 / 4; w > 0 {
			i.Affected, i.AffectedText, i.Source = w, fmt.Sprintf("At least %s visits a week on %s", commas(w), deviceName(worst.dev)), SrcVisitors
		}
		d.check("B1", "fail", "Slow on "+deviceName(worst.dev), SrcVisitors)
	case measured == 0 && in.Lab["/"] != nil && in.Lab["/"].Real != nil:
		d.field(in.Lab["/"].Real)
	case measured > 0:
		d.check("B1", "pass", fmt.Sprintf("Fast for at least 3 in 4, over %s page loads", commas(measured)), SrcVisitors)
	default:
		d.check("B1", "unknown", fmt.Sprintf("Needs %d real page loads on one kind of device", R.Minimums.StayedVisits), SrcVisitors)
	}

	/* B2: weight */
	phone := Leave{}
	if v != nil {
		phone = v.Devices["mobile"]
	}
	var heavy []string
	for _, l := range in.Pages {
		if x := in.Lab[l.Path]; x != nil && x.Weight > R.PageWeight {
			heavy = append(heavy, l.Path)
		}
	}
	switch {
	case len(heavy) > 0:
		x := in.Lab[heavy[0]]
		conf, why := "low", "Google's test weighed it. Your visitors on phones don't leave more than usual."
		ev := []Fact{{megabytes(x.Weight) + " on " + pageName(heavy[0]), SrcLab}}
		if phone.Measured < R.Minimums.StayedVisits {
			why = "Google's test weighed it. Too few phone visits yet to see what it costs you."
		} else if phone.Share() >= R.LeaveShare {
			conf, why = "medium", fmt.Sprintf("Google's test weighed it, and %s of %s phone visits leave within 10 seconds.", percent(phone.Share()), commas(phone.Measured))
			ev = append(ev, Fact{percent(phone.Share()) + " of phone visits leave within 10 seconds", SrcVisitors})
		}
		i := d.raise("B2", "", heavy, conf, why, vars{"size": megabytes(x.Weight)}, ev...)
		n := 0
		for _, p := range heavy {
			if y := v.page(p); y != nil {
				n += y.Leave["mobile"].Quick
			}
		}
		if n/4 > 0 {
			i.Affected, i.AffectedText, i.Source = n/4, fmt.Sprintf("About %s phone visits a week leave these pages within 10 seconds", commas(n/4)), SrcVisitors
		}
		d.check("B2", "fail", megabytes(x.Weight)+" on "+pageName(heavy[0]), SrcLab)
	case len(in.Lab) > 0:
		d.check("B2", "pass", megabytes(in.Lab[firstKey(in.Lab)].Weight)+" on a phone", SrcLab)
	default:
		d.check("B2", "unknown", "Google's test hasn't run", SrcLab)
	}

	/* D1, D2 */
	var mixed, small []string
	read := 0
	for _, l := range in.Pages {
		if !l.Browser.OK() || l.Page == nil || !l.Browser.HTML() {
			continue
		}
		read++
		if len(l.Page.Mixed) > 0 {
			mixed = append(mixed, l.Path)
		}
		if !l.Page.Viewport {
			small = append(small, l.Path)
		}
	}
	if read == 0 {
		d.check("D1", "unknown", "We couldn't read your pages", SrcCheck)
		d.check("D2", "unknown", "We couldn't read your pages", SrcCheck)
	} else {
		switch {
		case !strings.HasPrefix(in.Origin, "https://"):
			d.check("D1", "fail", "Your site opens without encryption", SrcCheck)
		case len(mixed) > 0:
			d.check("D1", "fail", "Files over http on "+pagesText(mixed), SrcCheck)
			d.raise("D1", "", mixed, "low", "We read the page. Browsers fix some of these by themselves.", nil, Fact{clip(d.look[mixed[0]].Page.Mixed[0], 120), SrcCheck})
		default:
			d.check("D1", "pass", "Everything loads over https", SrcCheck)
		}
		if len(small) > 0 {
			i := d.raise("D2", map[bool]string{true: "some"}[small[0] != "/" && len(small)*2 <= read], small, "medium", "The setting isn't in the page.", nil, Fact{"No viewport setting on " + pagesText(small), SrcCheck})
			n := 0
			for _, p := range small {
				if x := v.page(p); x != nil {
					n += x.Phone
				}
			}
			if n/4 > 0 {
				i.Affected, i.AffectedText = n/4, fmt.Sprintf("About %s phone visits a week", commas(n/4))
			}
			d.check("D2", "fail", pagesText(small), SrcCheck)
		} else {
			d.check("D2", "pass", "Pages are set up for phones", SrcCheck)
		}
	}

	/* G1, G2 */
	if v == nil || v.Visits == 0 {
		d.check("G1", "unknown", "No visits yet", SrcVisitors)
		d.check("G2", "unknown", "No visits yet", SrcVisitors)
		return
	}
	if len(in.Stuck) > 0 && in.Stuck[0].Visitors >= 10 && float64(in.Stuck[0].Visitors) >= 0.03*float64(v.Visits) {
		s := in.Stuck[0]
		i := d.raise("G1", "", []string{s.Page}, "medium", fmt.Sprintf("Seen in %s real visits.", commas(s.Visitors)), vars{"page": pageName(s.Page), "what": s.What, "n": commas(s.Visitors)}, Fact{fmt.Sprintf("%s: %s visitors", s.What, commas(s.Visitors)), SrcVisitors})
		i.Affected, i.AffectedText, i.Source, i.counts = max(1, s.Visitors/4), fmt.Sprintf("About %s visitors a week", commas(max(1, s.Visitors/4))), SrcVisitors, true
		d.check("G1", "fail", s.Page, SrcVisitors)
	} else {
		d.check("G1", "pass", "No place stops many people", SrcVisitors)
	}
	var errs []string
	n := 0
	for _, p := range v.Pages {
		if p.Errors >= 10 && float64(p.Errors) >= 0.05*float64(p.Visits) {
			errs = append(errs, p.Path)
			n += p.Errors
		}
	}
	if len(errs) > 0 {
		i := d.raise("G2", "", errs, "medium", "Counted in real visits. Not every error stops a person.", vars{"n": commas(n)}, Fact{commas(n) + " visits hit an error on the page they landed on", SrcVisitors})
		i.Affected, i.AffectedText, i.Source = max(1, n/4), fmt.Sprintf("About %s visits a week", commas(max(1, n/4))), SrcVisitors
		d.check("G2", "fail", pagesText(errs), SrcVisitors)
	} else {
		d.check("G2", "pass", "Few visits hit an error where they land", SrcVisitors)
	}
}

func firstKey(m map[string]*Lab) string {
	if m["/"] != nil {
		return "/"
	}
	var ks []string
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks[0]
}

func (v *Visits) page(p string) *PageVisits {
	if v == nil {
		return nil
	}
	return v.Page(p)
}

func (d *diag) converted() {
	in := d.in
	v := in.Visits
	if in.Goals > 0 || in.Payments || (v != nil && v.Contacts+v.Paid > 0) {
		d.check("G3", "pass", d.r.Outcome+" are counted", SrcVisitors)
	} else {
		d.check("G3", "info", "No goal, payment or contact tap yet", SrcVisitors)
	}
	home := d.look["/"]
	if home == nil || home.Page == nil || !home.Page.Local {
		return // only said to a business people visit in person
	}
	if len(home.Page.LocalMissing) == 0 {
		d.check("G4", "pass", "Address, phone and hours are there", SrcCheck)
		return
	}
	names := map[string]string{"address": "an address", "telephone": "a phone number", "openingHours": "opening hours", "structured data": "business details that Google can read"}
	var miss []string
	for _, m := range home.Page.LocalMissing {
		miss = append(miss, names[m])
	}
	d.raise("G4", "", []string{"/"}, "low", "We looked in the page's own data. They may be written somewhere else.", vars{"what": list(miss)}, Fact{"Not found: " + list(miss), SrcCheck})
	d.check("G4", "fail", "Missing "+list(miss), SrcCheck)
}

func wordCount(n int) string {
	if n == 1 {
		return "1 word"
	}
	return commas(n) + " words"
}
