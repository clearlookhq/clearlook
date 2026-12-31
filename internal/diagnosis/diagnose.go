package diagnosis

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/gsc"
)

/* ─────────────────────────────────────────────────────────
 * THE VERDICT (DX-7, DX-8), first match wins:
 *
 *   unreachable     the site itself doesn't open
 *   blocked_check   the host turned our check away: we can't say
 *   not_installed   no visits were ever received, and our script isn't in the homepage
 *   no_visits       our script is there, but nothing arrived in this project
 *   problem         something hides the pages (blocking, tier A)
 *   new_site        under 90 days old: normal for now, with a tracker
 *   problem         anything else we are sure enough of
 *   not_enough_data too few visits or days to say why
 *   fell            visits fell and nothing here explains it. Never
 *                   "nothing is blocking visitors" after a fall
 *   new_site        an older site Google rarely shows
 *   healthy         and the best channel
 *
 *   Low confidence never becomes the verdict. A cause someone said
 *   isn't why, or hid, doesn't either.
 * ───────────────────────────────────────────────────────── */

// Diagnose turns what was gathered into a report. It reads no clock, database or network.
func Diagnose(in *Input) *Report {
	r := &Report{RanAt: in.Now.UTC().Format(time.RFC3339), Rules: R.Version, Site: in.Origin, Google: googleState(in.Google), Issues: []Issue{}, Possible: []Issue{},
		Stages: []Stage{}, Bots: []BotView{}, Access: in.Access, Connected: in.Seen.Reports, Channels: []Channel{}, Checks: []Check{}, Notes: []string{}, Updates: in.Updates}
	if r.Access == nil {
		r.Access = []Access{}
	}
	if r.Updates == nil {
		r.Updates = []Update{}
	}
	if in.Google.ok() {
		r.GoogleAt = in.Google.At.UTC().Format(time.RFC3339)
	}
	d := &diag{in: in, r: r, look: map[string]*Looked{}}
	for i := range in.Pages {
		d.look[in.Pages[i].Path] = &in.Pages[i]
	}
	home := d.look["/"]
	if home != nil && home.Browser != nil && home.Page != nil {
		r.Platform = Platform(home.Browser.Header, home.Page, in.Host)
		r.PlatformIs = PlatformName[r.Platform]
		if k := home.Page.Key; k != "" && !in.Outside {
			r.Script = "elsewhere"
			for _, mine := range in.Keys {
				if fmt.Sprintf("%x", auth.Sha(k)) == mine {
					r.Script = "here"
				}
			}
		}
	}
	v := in.Visits
	r.Outcome = "goals"
	if v != nil {
		r.Installed, r.Visits, r.AI, r.DeepDirect, r.Channels = !v.First.IsZero(), v.Visits, v.AI, v.DeepDirect, append(r.Channels, v.Channels...)
		switch {
		case in.Goals > 0:
		case v.Paid > 0:
			r.Outcome = "sales"
		case v.Contacts > 0:
			r.Outcome = "contact taps"
		}
	}
	known := d.age()
	d.found()
	d.clicked()
	d.stayed()
	d.converted()
	d.bots()
	d.meant()
	if !in.Outside { // the owner's report: what we found about the goal stands among the rest
		d.goal()
		d.mine()
	}
	d.rank()
	d.stages()
	if in.Unjudged && !in.Outside {
		r.Notes = append(r.Notes, "Checks about what your words mean didn't run today.")
	}
	if in.Outside {
		d.goal()
	}
	r.Compared, r.Web, r.Weeks = d.compare(), in.Web, in.Weeks
	if r.Web != nil && !in.Registered.IsZero() {
		r.Web.Domain = in.Registered.Format("2006-01")
		if !in.Ends.IsZero() {
			r.Web.Ends = in.Ends.Format("2006-01-02")
		}
	}
	if !in.Outside { // the road with Google needs the owner's Search Console
		d.tracker()
	}
	if !in.Outside {
		d.r.Fall, d.why = d.fall()
	}
	d.insights()
	if in.Typed != "" && !sameSite(in.Typed, hostOnly(in.Host)) {
		d.r.Moved = bare(in.Typed)
	}
	if n := len(in.Sitemap); n > 2*len(in.Pages) && n > 50 {
		d.r.Known = n
	}
	d.finish()
	d.verified()
	d.verdict(home, known)
	d.notes(home)
	if r.Verdict.State != "unreachable" && r.Verdict.State != "blocked_check" {
		d.pagesRead()
	}
	d.mark()
	for i := range r.Issues {
		d.prompts(&r.Issues[i])
	}
	for i := range r.Possible {
		d.prompts(&r.Possible[i])
	}
	return r
}

func days(a, b time.Time) int { return int(b.Sub(a).Hours() / 24) }

// age: the older of the domain and the first visit. known says the domain's own date was found
func (d *diag) age() (known bool) {
	in, r := d.in, d.r
	if !in.Registered.IsZero() {
		known = true
		r.AgeDays = days(in.Registered, in.Now)
	}
	if in.Visits != nil && !in.Visits.First.IsZero() {
		r.AgeDays = max(r.AgeDays, days(in.Visits.First, in.Now))
	}
	shown := in.Google.ok() && in.Google.Now.Total.Impressions >= R.Minimums.NewSiteImpressions
	r.New = r.AgeDays < R.Minimums.NewSiteDays && !shown
	return known
}

func (d *diag) inspection(path string) (gsc.Inspection, bool) {
	if !d.in.Google.ok() {
		return gsc.Inspection{}, false
	}
	x, ok := d.in.Google.Inspections[path]
	return x, ok && x.Verdict != ""
}

func (d *diag) bots() {
	for _, l := range d.in.Pages {
		if l.Page == nil || !l.Browser.OK() || !l.Browser.HTML() {
			continue
		}
		b := BotView{Path: l.Path, Words: l.Page.Words, Page: l.Page, Image: l.Image}
		if len(l.Browser.Chain) > 1 {
			b.Chain = l.Browser.Chain
		}
		eff := l.Page
		if l.AI != nil {
			n := l.AI.Words
			b.AIWords = &n
			eff = l.AI
			// for a person to look at, never an accusation
			big, small := float64(max(n, l.Page.Words)), float64(min(n, l.Page.Words))
			b.Different = small >= 50 && ((big-small)/big > 0.3 || l.AI.Title != l.Page.Title)
		}
		if lab := d.in.Lab[l.Path]; lab != nil {
			b.Shot, b.Biggest = lab.Shot, lab.Biggest
		}
		empty, sure := eff.Empty(R.EmptyToBots.Words, b.Shot)
		b.Empty = empty && sure
		if x, ok := d.inspection(l.Path); ok {
			b.Google, b.Crawled = coverage(x.CoverageState), x.LastCrawlTime
			if x.GoogleCanonical != "" && x.UserCanonical != "" && strings.TrimRight(x.GoogleCanonical, "/") != strings.TrimRight(x.UserCanonical, "/") {
				b.Main = x.GoogleCanonical
			}
		}
		d.r.Bots = append(d.r.Bots, b)
	}
}

// rank orders the fixes by the people they cost; the number behind it is never shown
func (d *diag) rank() {
	for _, i := range d.issues {
		i.Hidden = d.in.Hidden[i.ID]
		i.priority = R.Severity[i.tier] * R.Confidence[i.Confidence] * float64(max(i.Affected, 1)) / R.Effort[i.Effort]
		if i.tier == "W" {
			i.priority *= i.weight
		}
	}
	sort.SliceStable(d.issues, func(a, b int) bool {
		x, y := d.issues[a], d.issues[b]
		if x.Blocking != y.Blocking {
			return x.Blocking
		}
		if x.priority != y.priority {
			return x.priority > y.priority
		}
		if x.tier != y.tier {
			return x.tier < y.tier
		}
		return R.Effort[x.Effort] < R.Effort[y.Effort]
	})
	for _, i := range d.issues {
		if i.Confidence == "low" {
			d.r.Possible = append(d.r.Possible, *i)
		} else {
			d.r.Issues = append(d.r.Issues, *i)
		}
	}
}

// fell says whether a share rose or fell by more than chance and by enough to matter
func moved(a, an, b, bn int, least float64) bool {
	if an < 100 || bn < 100 {
		return false
	}
	p, q := float64(a)/float64(an), float64(b)/float64(bn)
	m := float64(a+b) / float64(an+bn)
	se := math.Sqrt(m * (1 - m) * (1/float64(an) + 1/float64(bn)))
	return se > 0 && math.Abs(p-q) >= least && math.Abs(p-q)/se > 2.58
}

func change(now, was float64, unit string) (string, *bool) {
	if was <= 0 {
		return "", nil // nothing to compare with: say nothing rather than a percentage of nothing
	}
	up := now >= was
	if unit == "points" {
		if math.Round(now) == math.Round(was) {
			return "same as the 28 days before", nil
		}
		return fmt.Sprintf("from %.0f%% the 28 days before", was), &up
	}
	p := math.Round((now - was) / was * 100)
	switch {
	case p == 0:
		return "same as the 28 days before", nil
	case up:
		return fmt.Sprintf("up %.0f%% on the 28 days before", p), &up
	}
	return fmt.Sprintf("down %.0f%% on the 28 days before", -p), &up
}

func (d *diag) stages() {
	in, v := d.in, d.in.Visits
	g := in.Google
	for _, id := range []string{"found", "clicked", "stayed", "converted"} {
		s := Stage{ID: id, Title: en.Stages[id].Title, Question: en.Stages[id].Question, Status: "working"}
		notSetUp, thin, worse := false, false, false
		switch id {
		case "found":
			switch {
			case g.ok():
				s.Number, s.Label, s.Source = commas(int(g.Now.Total.Impressions)), "times shown on Google in 28 days", SrcSearch
				s.Change, s.Better = change(g.Now.Total.Impressions, g.Before.Total.Impressions, "")
				if g.Now.AI.Impressions > 0 {
					s.Note = commas(int(g.Now.AI.Impressions)) + " of them in Google's AI answers."
				}
				thin = days(g.Since, in.Now) < R.Minimums.FoundDays && g.Now.Total.Impressions < R.Minimums.NewSiteImpressions
				if thin {
					s.Note = "Google needs about a week of data first."
				}
				if was := g.Before.Total.Impressions; was >= 1000 && g.Now.Total.Impressions < 0.7*was {
					worse = true
				}
			default:
				notSetUp = true
				if in.Seen.Visits > 0 {
					s.Number, s.Label, s.Source = commas(in.Seen.Visits), "verified AI crawler visits in 28 days", SrcCheck
				}
				s.Note = map[string]string{"none": "Connect Search Console to see how often Google shows you.", "pick_site": "Pick your site in Search Console settings.", "wrong_site": "The connected property isn't this site.", "reconnect": "Search Console needs to be connected again.", "waiting": "Google's data didn't load. We try again every day."}[googleState(g)]
			}
		case "clicked":
			if !g.ok() {
				notSetUp = true
				s.Note = "Connect Search Console to see how many people click."
				if v != nil && v.Visits > 0 {
					s.Number, s.Label, s.Source = commas(v.Visits), "visits from everywhere in 28 days", SrcVisitors
					s.Change, s.Better = change(float64(v.Visits), float64(v.Before), "")
				}
				break
			}
			n, w := g.Now.Total, g.Before.Total
			if thin = n.Impressions < R.Minimums.ClickedImpressions; thin {
				s.Note = fmt.Sprintf("Needs %s showings on Google; you have %s.", commas(int(R.Minimums.ClickedImpressions)), commas(int(n.Impressions)))
				break
			}
			s.Number, s.Label, s.Source = fmt.Sprintf("%.1f%%", n.Clicks/n.Impressions*100), "of times shown on Google, people clicked", SrcSearch
			if w.Impressions >= R.Minimums.ClickedImpressions {
				now, was := n.Clicks/n.Impressions*100, w.Clicks/w.Impressions*100
				up := now >= was
				if fmt.Sprintf("%.1f", now) == fmt.Sprintf("%.1f", was) {
					s.Change = "same as the 28 days before"
				} else {
					s.Change, s.Better = fmt.Sprintf("from %.1f%% the 28 days before", was), &up
				}
			}
		case "stayed":
			if v == nil || v.First.IsZero() {
				notSetUp = true
				s.Note = map[string]string{"": "Install Clearlook to see what visitors do.", "here": "The script is on your site. Waiting for the first visit.", "elsewhere": "Visits go to another project, so there is nothing to count here."}[d.r.Script]
				break
			}
			dev := "mobile"
			if v.Devices[dev].Measured < R.Minimums.StayedVisits && v.Devices["desktop"].Measured > v.Devices[dev].Measured {
				dev = "desktop"
			}
			l := v.Devices[dev]
			if thin = l.Measured < R.Minimums.StayedVisits; thin {
				s.Note = fmt.Sprintf("Needs %d measured visits on one kind of device; you have %d.", R.Minimums.StayedVisits, l.Measured)
				break
			}
			s.Number, s.Label, s.Source = percent(l.Share()), "of visits on "+deviceName(dev)+" leave within 10 seconds", SrcVisitors
			w := v.WasDevices[dev]
			if w.Measured >= R.Minimums.StayedVisits {
				s.Change, s.Better = change(l.Share()*100, w.Share()*100, "points")
				if s.Better != nil {
					b := !*s.Better // more people leaving is worse
					s.Better = &b
				}
				worse = l.Share() > w.Share() && moved(l.Quick, l.Measured, w.Quick, w.Measured, 0.1)
			}
		case "converted":
			has := in.Goals > 0 || in.Payments || (v != nil && v.Contacts+v.Paid > 0)
			if !has || v == nil || v.First.IsZero() {
				notSetUp = true
				s.Note = "Set a goal, like a message or a sale, to see who gets there."
				break
			}
			if thin = v.Visits < R.Minimums.ConvertedVisits; thin {
				s.Note = fmt.Sprintf("Needs %d visits; you have %d.", R.Minimums.ConvertedVisits, v.Visits)
				break
			}
			s.Number, s.Label, s.Source = commas(v.Converted), "visits ended in "+map[string]string{"goals": "a goal", "sales": "a sale", "contact taps": "a contact tap"}[d.r.Outcome]+" in 28 days", SrcVisitors
			if v.Converted == 0 && v.ConvertedWas == 0 {
				// nobody ever got there: a goal that doesn't count looks the same, so don't call it working
				thin = true
				s.Note = "No one has got there yet. Try it yourself once, to check that it counts."
				break
			}
			s.Change, s.Better = change(float64(v.Converted), float64(v.ConvertedWas), "")
			worse = v.Before > 0 && float64(v.Converted)/float64(v.Visits) < 0.75*float64(v.ConvertedWas)/float64(v.Before) && moved(v.Converted, v.Visits, v.ConvertedWas, v.Before, 0)
		}
		if in.Outside {
			// search and AI access are seen from outside; the rest needs the owner
			notSetUp = id != "found"
			s.Note = en.Outside[id]
		}
		blocked, problem, seems := false, false, false
		for _, i := range d.issues {
			if i.Stage != id || i.Hidden != "" || i.Confidence == "low" || !i.counts {
				continue
			}
			if i.tier == "W" { // how a page reads: what visitors did says more
				seems = true
				continue
			}
			blocked = blocked || i.Blocking
			problem = true
		}
		problem = problem || seems && (notSetUp || thin)
		switch {
		// a page search can't read is blocked whether or not Search Console is connected
		case blocked:
			s.Status = "blocked"
		case notSetUp && problem:
			s.Status = "problem"
		case notSetUp:
			s.Status = "not_set_up"
		case thin && problem:
			s.Status = "problem"
		case thin:
			s.Status = "not_enough_data"
		case problem || worse:
			s.Status = "problem"
			if !problem {
				s.Note = "Clearly worse than the 28 days before."
			}
		}
		d.r.Stages = append(d.r.Stages, s)
	}
}

func (d *diag) stage(id string) *Stage {
	for i := range d.r.Stages {
		if d.r.Stages[i].ID == id {
			return &d.r.Stages[i]
		}
	}
	return nil
}

func date(t time.Time) string { return t.UTC().Format("2 January") }

// tracker is what Google goes through with a new site, in its usual order (R4.2)
func (d *diag) tracker() {
	g, t := d.in.Google, en.Tracker
	small := g.ok() && g.Now.Total.Impressions < R.Minimums.NewSiteImpressions
	if !d.r.New && !small {
		return
	}
	listed, crawled := 0, time.Time{}
	if g.ok() {
		for p, x := range g.Inspections {
			if x.Verdict == "PASS" {
				listed++
			}
			if p == "/" {
				crawled, _ = time.Parse(time.RFC3339, x.LastCrawlTime)
			}
		}
	}
	imp, clicks := 0, 0
	if g.ok() {
		imp, clicks = int(g.Now.Total.Impressions), int(g.Now.Total.Clicks)
	}
	if imp > 0 {
		listed = max(listed, 1) // shown means listed, whatever our sample of pages says
	}
	steps := []struct {
		id   string
		done bool
		v    vars
	}{
		{"connect", g.ok(), nil},
		{"sitemap", g.ok() && !g.SitemapRead.IsZero(), vars{"date": date(gDate(g))}},
		{"crawled", !crawled.IsZero() || imp > 0, vars{"date": date(crawled)}},
		{"listed", listed > 0, vars{"n": fmt.Sprint(listed)}},
		{"shown", imp > 0, vars{"n": commas(imp)}},
		{"clicks", clicks > 0, vars{"n": commas(clicks)}},
	}
	now := false
	for _, s := range steps {
		c := t[s.id]
		x := Step{ID: s.id, Title: c.Title, State: "waiting", Text: c.Wait}
		switch {
		case s.done:
			x.State, x.Text = "done", fill(c.Done, s.v)
			if s.id == "crawled" && crawled.IsZero() {
				x.Text = ""
			}
		case !now:
			now, x.State = true, "now"
			if c.Todo != "" && !(s.id == "sitemap" && g.ok() && g.Sitemaps > 0) {
				x.Text = c.Todo
			}
		}
		if x.Text == "" && x.State != "done" {
			x.Text = c.Todo
		}
		d.r.Tracker = append(d.r.Tracker, x)
	}
}

func gDate(g *GoogleData) time.Time {
	if g == nil {
		return time.Time{}
	}
	return g.SitemapRead
}

func (d *diag) say(state, key string, v vars) *Verdict {
	c := en.Verdicts[key]
	d.r.Verdict = Verdict{State: state, Title: fill(c.Title, v), Text: fill(c.Text, v), Evidence: []Fact{}}
	return &d.r.Verdict
}

// top is the first issue that may be the verdict
func (d *diag) top(ok func(*Issue) bool) *Issue {
	for i := range d.r.Issues {
		x := &d.r.Issues[i]
		if x.Hidden == "" && !d.in.Silenced[x.ID] && x.counts && (x.Severity > 1 || x.Blocking) && ok(x) {
			return x
		}
	}
	return nil
}

func (d *diag) problem(i *Issue) {
	ev := append([]Fact{}, i.Evidence...)
	if i.AffectedText != "" {
		ev = append(ev, Fact{i.AffectedText, i.Source})
	}
	if f := d.r.Fall; f != nil && i.Blocking {
		ev = append(ev, Fact{fmt.Sprintf("%s a week since %s, from %s", commas(f.Now), during(dayAt(f.Since)), commas(f.Was)), f.Source})
	}
	d.r.Verdict = Verdict{State: "problem", Title: i.Title, Text: i.Text + " " + i.Why, Cause: i.ID, Stage: i.Stage, Confidence: i.Confidence, Evidence: ev, Next: &Next{Label: "Fix this first", Kind: "fix", Issue: i.ID}}
	if s := d.stage(i.Stage); s != nil {
		s.Worst = true
	}
}

func (d *diag) verdict(home *Looked, knownAge bool) {
	in, r, v := d.in, d.r, d.in.Visits
	good := ""
	if !in.LastGood.IsZero() {
		good = "The last good check was on " + in.LastGood.UTC().Format("2 January at 15:04") + " UTC."
	}
	at := in.Now.UTC().Format("15:04") + " UTC"
	if home == nil || home.Browser == nil {
		d.say("unreachable", "unreachable_other", vars{"host": in.Host, "time": at, "good": good}).Next = &Next{Label: "Try again", Kind: "retry"}
		return
	}
	f := home.Browser
	if f.Problem != "" || f.Loop || f.Status >= 500 || f.Status == 404 || f.Status == 410 {
		challenge := f.Header.Get("Cf-Mitigated") != ""
		if !challenge {
			key := "unreachable_other"
			switch {
			case f.Loop:
				key = "unreachable_loop"
			case f.Problem == "":
				key = "unreachable_status"
			case en.Verdicts["unreachable_"+f.Problem].Title != "":
				key = "unreachable_" + f.Problem
			}
			x := d.say("unreachable", key, vars{"host": in.Host, "time": at, "good": good, "status": fmt.Sprint(f.Status)})
			x.Cause, x.Stage = "A8", "found"
			x.Evidence = append(x.Evidence, Fact{"We tried twice, a few seconds apart", SrcCheck})
			x.Next = &Next{Label: "Try again", Kind: "retry"}
			if s := d.stage("found"); s != nil {
				s.Status, s.Worst = "blocked", true
			}
			return
		}
	}
	if w := wall(home); w != "" { // it opens, and nobody's site is there: nothing about the page is judged
		x := d.say("unreachable", "unreachable_"+w, vars{"host": in.Host, "time": at})
		x.Cause, x.Stage = "A8", "found"
		if home.Page != nil && home.Page.Title != "" {
			x.Evidence = append(x.Evidence, Fact{"The page at this address is titled " + quote(home.Page.Title), SrcCheck})
		} else {
			x.Evidence = append(x.Evidence, Fact{fmt.Sprintf("It answered our check with %d", f.Status), SrcCheck})
		}
		x.Next = &Next{Label: "Try again", Kind: "retry"}
		r.Issues, r.Possible, r.Goal, r.Areas, r.Compared = []Issue{}, []Issue{}, nil, nil, nil
		if s := d.stage("found"); s != nil {
			s.Status, s.Worst = "blocked", true
		}
		return
	}
	if !f.OK() || walled(home) {
		x := d.say("blocked_check", "blocked_check", vars{"host": in.Host})
		saw := Fact{fmt.Sprintf("%s answered our check with %d", in.Host, f.Status), SrcCheck}
		if f.OK() {
			saw.Text = in.Host + " answered our check with a page that tests for robots: " + quote(home.Page.Title)
		}
		x.Evidence = append(x.Evidence, saw)
		x.Next = &Next{Label: "Try again", Kind: "retry"}
		return
	}
	if in.Outside {
		// what keeps people out comes first; then what stops the site doing its job; then the rest
		home := func(i *Issue) bool {
			return len(i.Pages) == 0 || contains(i.Pages, "/") || len(i.Pages)*3 >= len(in.Pages)
		}
		hides := d.top(func(i *Issue) bool { return i.Blocking || (i.tier == "A" && home(i)) })
		if hides == nil {
			if f := r.Goal.flaws(); len(f) > 0 && f[0].Confidence != "low" && f[0].Severity > 1 {
				d.problem(&f[0])
				return
			}
			hides = d.top(home) // one page of twenty isn't the answer for the site
		}
		if hides != nil {
			d.problem(hides)
			return
		}
		read, sure := 0, true
		for _, l := range in.Pages {
			if l.Page != nil && l.Browser.OK() {
				read++
			}
		}
		for _, a := range in.Access {
			sure = sure && (a.Purpose != "search" || a.Status == Allowed || !a.Away)
		}
		pages := fmt.Sprintf("We opened %d pages and all of them arrive", read)
		if read == 1 {
			pages = "We opened the homepage and it arrives"
		}
		key := "outside_clear"
		if !sure { // the host turns tests away, so we can't speak for the AI assistants
			key = "outside_unsure"
		}
		if g := r.Goal; key == "outside_clear" && g != nil && g.Sure && len(g.First) == 3 && g.First[2].Answer == "yes" && len(g.Flaws[g.Kind]) == 0 {
			key = "outside_goal"
			pages = map[bool]string{true: "your homepage", false: fmt.Sprintf("%d pages", read)}[read == 1]
		}
		if r.Quiet {
			key = "outside_clear"
		}
		x := d.say("healthy", key, vars{"host": strings.TrimPrefix(in.Host, "www."), "pages": pages, "read": pages})
		// what we are not sure of never speaks for the site: it sits under the answer, as worth improving
		if r.Script == "" {
			x.Next = &Next{Label: "See my real visitors", Kind: "install"}
		}
		return
	}
	hides := d.top(func(i *Issue) bool { return i.tier == "A" })
	if v == nil || v.First.IsZero() {
		c := en.Verdicts["not_installed"]
		found := c.Clear
		if hides != nil {
			found = fill(c.Found, vars{"issue": hides.Title})
		}
		state, key := "not_installed", "not_installed"
		next := &Next{Label: "Install Clearlook", Kind: "install"}
		if r.Script != "" {
			// the script is there, so what we found is the news; with nothing found, say where the visits go
			if hides != nil && hides.Blocking {
				d.problem(hides)
				return
			}
			state, key = "no_visits", "no_visits_"+r.Script
			next.Label = map[string]string{"here": "Check the connection", "elsewhere": "See this project's key"}[r.Script]
		}
		x := d.say(state, key, vars{"found": found})
		if hides != nil {
			x.Cause, x.Stage, x.Confidence, x.Evidence = hides.ID, hides.Stage, hides.Confidence, hides.Evidence
		}
		x.Next = next
		return
	}
	if hides != nil && (hides.Blocking || !r.New || hides.ID == "A7") {
		// on a site that has visits, only a blocked stage goes ahead of everything else
		if hides.Blocking || r.New {
			d.problem(hides)
			return
		}
	}
	if r.New {
		key := "new_site"
		if !knownAge {
			key = "new_site_unknown"
		}
		if r.AgeDays < 1 {
			key = "new_site_today"
		}
		x := d.say("new_site", key, vars{"days": fmt.Sprint(r.AgeDays)})
		x.Next = d.nextStep()
		if v.Visits > 0 {
			x.Evidence = append(x.Evidence, Fact{commas(v.Visits) + " visits in 28 days", SrcVisitors})
		}
		for _, s := range r.Tracker {
			if s.State == "now" {
				x.Evidence = append(x.Evidence, Fact{"Next: " + strings.ToLower(s.Title[:1]) + s.Title[1:], SrcSearch})
			}
		}
		return
	}
	history := days(v.First, in.Now)
	// visits fell and we know why: that is the answer, and the fixes still stand below it
	if r.Fall != nil && d.why != nil {
		d.fellVerdict(r.Fall, d.why)
		return
	}
	if i := d.top(func(i *Issue) bool {
		return i.Source != SrcVisitors || history >= R.Minimums.HistoryDays || i.tier == "A"
	}); i != nil {
		d.problem(i)
		return
	}
	if history < R.Minimums.HistoryDays || v.Visits < R.Minimums.StayedVisits {
		left := R.Minimums.HistoryDays - history
		if v.Visits > 0 && history > 0 {
			perDay := float64(v.Visits) / float64(min(history, 28))
			left = max(left, int(math.Ceil(float64(R.Minimums.StayedVisits-v.Visits)/perDay)))
		}
		key := "not_enough_data"
		if history >= 28 || left > 45 {
			key = "few_visits"
		}
		x := d.say("not_enough_data", key, vars{"days": fmt.Sprint(max(left, 1)), "visits": commas(v.Visits)})
		x.Evidence = append(x.Evidence, Fact{fmt.Sprintf("%s visits over %d days", commas(v.Visits), min(history, 28)), SrcVisitors})
		if in.Google.ok() {
			x.Next = &Next{Label: "See what already works", Kind: "channels"}
		} else {
			x.Next = &Next{Label: "Connect Search Console", Kind: "search_console"}
		}
		return
	}
	if r.Fall != nil {
		d.fellVerdict(r.Fall, nil)
		return
	}
	// before there are five weeks to judge by: a fall of more than 3 in 10 against a week that was big enough, and not just a busy week before
	if history >= 28 && len(v.Days) < 35 && v.WeekWas >= R.Minimums.DropVisitors && float64(v.Week) < 0.7*float64(v.WeekWas) && float64(v.Week) < 0.8*float64(v.Visits)/4 {
		maybe := "Keep an eye on it for a few more days."
		x := d.say("fell", "fell", vars{"now": commas(v.Week), "was": commas(v.WeekWas), "maybe": ""})
		if u := d.recentUpdate(); u != nil {
			maybe = u.Title + " started on " + dateOf(u.Started) + ", and may be part of it."
			x.Evidence = append(x.Evidence, Fact{"Google confirmed: " + u.Title, SrcSearch})
		}
		x.Text = fill(en.Verdicts["fell"].Text, vars{"now": commas(v.Week), "was": commas(v.WeekWas), "maybe": maybe})
		x.Evidence = append(x.Evidence, Fact{fmt.Sprintf("%s visitors in 7 days, from %s", commas(v.Week), commas(v.WeekWas)), SrcVisitors})
		x.Next = &Next{Label: "See what changed", Kind: "web"}
		return
	}
	for _, id := range []string{"found", "stayed", "converted"} {
		s := d.stage(id)
		if s.Status != "problem" || !strings.HasPrefix(s.Note, "Clearly worse") {
			continue
		}
		s.Worst = true
		x := d.say("fell", "stage_fell", vars{"what": capital(s.Number+" "+s.Label) + ", " + s.Change + "."})
		x.Stage = id
		x.Evidence = append(x.Evidence, Fact{s.Number + " " + s.Label + ", " + s.Change, s.Source})
		x.Next = &Next{Label: "See what changed", Kind: "web"}
		return
	}
	if in.Google.ok() && days(in.Google.Since, in.Now) >= R.Minimums.FoundDays && in.Google.Now.Total.Impressions < R.Minimums.NewSiteImpressions {
		x := d.say("new_site", "small_site", vars{"impressions": commas(int(in.Google.Now.Total.Impressions))})
		x.Evidence = append(x.Evidence, Fact{commas(int(in.Google.Now.Total.Impressions)) + " times shown on Google in 28 days", SrcSearch})
		x.Next = d.nextStep()
		return
	}
	// healthy: say what works
	c := en.Verdicts["healthy"]
	text := c.Plain
	var best *Channel
	for i := range v.Channels {
		if ch := &v.Channels[i]; ch.Name != "Direct" && ch.Visits >= 10 && (best == nil || ch.Converted > best.Converted) {
			best = ch
		}
	}
	x := d.say("healthy", "healthy", vars{"channel": text})
	if best != nil {
		p := vars{"name": best.Name, "visits": fmt.Sprintf("%.0f", float64(best.Visits)/float64(v.Visits)*100), "outcome": r.Outcome}
		x.Text = fill(c.Channel, p)
		if v.Converted >= 5 && best.Converted > 0 {
			p["converted"] = fmt.Sprintf("%.0f", float64(best.Converted)/float64(v.Converted)*100)
			x.Text = fill(c.ChannelConverted, p)
		}
		x.Evidence = append(x.Evidence, Fact{fmt.Sprintf("%s of %s visits from %s", commas(best.Visits), commas(v.Visits), best.Name), SrcVisitors})
	}
	if s := d.stage("converted"); s.Status == "not_set_up" {
		x.Next = &Next{Label: "Set up a goal", Kind: "goals"}
	} else if !in.Google.ok() {
		x.Next = &Next{Label: "Connect Search Console", Kind: "search_console"}
	} else {
		x.Next = &Next{Label: "See what already works", Kind: "channels"}
	}
}

func dateOf(s string) string {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return s
	}
	return date(t)
}

func (d *diag) nextStep() *Next {
	switch googleState(d.in.Google) {
	case "ok", "stale":
		return &Next{Label: "See what already works", Kind: "channels"}
	case "reconnect":
		return &Next{Label: "Reconnect Search Console", Kind: "search_console"}
	}
	return &Next{Label: "Connect Search Console", Kind: "search_console"}
}

// recentUpdate: a Google ranking update that started in the last three weeks (timing only, so it is
// only ever a possible cause)
func (d *diag) recentUpdate() *Update {
	for i := range d.in.Updates {
		u := &d.in.Updates[i]
		t, err := time.Parse(time.RFC3339, u.Started)
		if err == nil && strings.EqualFold(u.Kind, "Ranking") && t.Before(d.in.Now) && d.in.Now.Sub(t) < 21*24*time.Hour {
			return u
		}
	}
	return nil
}

func (d *diag) notes(home *Looked) {
	in, r := d.in, d.r
	add := func(s string) { r.Notes = append(r.Notes, s) }
	skipped := 0
	for _, l := range in.Pages {
		if l.SkipsRobots {
			skipped++
		}
	}
	if skipped > 0 {
		add(fmt.Sprintf("Your robots.txt asks us not to read %d of your pages, so we didn't.", skipped))
	}
	switch googleState(in.Google) {
	case "stale":
		add("Google's data didn't load today; showing " + date(in.Google.At) + "'s.")
	case "wrong_site":
		add("The Search Console property you connected, " + in.Google.Property + ", isn't " + in.Host + ". Pick the right one to see what Google sees.")
	}
	for _, b := range r.Bots {
		if b.Different {
			add("Crawlers get a different version of " + pageName(b.Path) + " than browsers do. That can be fine; compare the two.")
			break
		}
	}
	if in.Origin != "" && home != nil && home.Browser != nil && len(home.Browser.Chain) > 1 {
		if first := home.Browser.Chain[0].URL; !strings.Contains(first, in.Host) {
			add("Your address leads to " + in.Host + ", so that is the site we checked.")
		}
	}
}
