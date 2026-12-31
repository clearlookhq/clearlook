package diagnosis

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * IS IT YOU OR GOOGLE? (F3, DX-17)
 *
 *   1 did it fall?   the last week against the same weekdays of the four
 *                    weeks before, or four weeks against four. More than
 *                    chance, at least 15% and 20 people. One wild day is
 *                    never the normal it fell from.
 *   2 since when?    the day the line steps down
 *   3 why?           first match wins; the owner's own causes first, as
 *                    those can be fixed:
 *
 *       reporting  Search Console fell, the visits we count held
 *       tracking   the visits we count fell, Search Console held
 *       outage     down, or failing, in the week before
 *       blocked    robots.txt or noindex changed just before
 *       unlisted   main pages left Google's results
 *       update     inside one of Google's ranking updates, on most
 *                  searches, with no fault found here
 *       results    shown as often, in the same place, clicked less
 *       demand     the same weeks dipped last year
 *       source     it isn't Google at all: one other place sent fewer
 *       slow       no step: a slide over months
 *
 *   How sure: two separate signals, high; one, medium; only the dates
 *   fit, low, and a low one is never the verdict, only "could be part
 *   of it".
 * ───────────────────────────────────────────────────────── */

// Day is one day of traffic
type Day struct {
	Day   string         `json:"d"`
	N     float64        `json:"n"`           // clicks, or visits
	Shown float64        `json:"s,omitempty"` // times shown on Google
	Place float64        `json:"p,omitempty"` // average place in the results
	By    map[string]int `json:"-"`           // our own visits, by where they came from
}

// Terms is how the searches that brought people moved around a fall
type Terms struct {
	N    int     `json:"n"`    // searches big enough to compare
	Down float64 `json:"down"` // the part of them, by clicks, that fell
}

// Part is one device type or country around a fall
type Part struct {
	Dim, Name string
	Was, Now  float64 // a week
}

// Event is something that changed on the site, kept as it was seen
type Event struct {
	At   time.Time
	Kind string // noindex | robots | blocked | unlisted | back …
	Path string
	Text string
	Good bool
}

// Point is something to show on the chart
type Point struct {
	Kind string `json:"kind"` // google | outage | site | fixed
	At   string `json:"at"`
	End  string `json:"end,omitempty"`
	Text string `json:"text"`
	URL  string `json:"url,omitempty"`
}

// Traffic is the line on the page, with what happened on it
type Traffic struct {
	Source string  `json:"source"`
	Unit   string  `json:"unit"`
	Days   []Day   `json:"days"`
	Marks  []Point `json:"marks"`
}

// Fall is a drop, and the best reason for it
type Fall struct {
	Kind       string   `json:"kind"` // one of the above, or unknown
	Since      string   `json:"since"`
	Was        int      `json:"was"` // a week
	Now        int      `json:"now"`
	Percent    int      `json:"percent"`
	Source     string   `json:"source"`
	Who        string   `json:"who,omitempty"`   // the device or country it is mostly about
	Confidence string   `json:"confidence"`      // '' when unknown
	Maybe      []string `json:"maybe,omitempty"` // could be part of it; never merged with the reason
}

// step is a fall in a line of daily counts
type step struct {
	at       int // the first day of the new level
	was, now float64
}

func median(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	s := append([]float64{}, x...)
	sort.Float64s(s)
	if n := len(s); n%2 == 0 {
		return (s[n/2-1] + s[n/2]) / 2
	}
	return s[len(s)/2]
}

func sum(x []float64) (t float64) {
	for _, v := range x {
		t += v
	}
	return
}

// calmed is the line with wild days (over three times the median day around them) brought back to it, so a
// viral post is never the normal a site fell from
func calmed(x []float64) []float64 {
	out := append([]float64{}, x...)
	for i, v := range x {
		a, b := max(0, i-21), min(len(x), i+22)
		if m := median(x[a:b]); v > 3*m && v > 10 {
			out[i] = m
		}
	}
	return out
}

// weekdays is each weekday's mean in a run of days that starts on day 0 of x (index mod 7)
func weekdays(x []float64, from, to int) (m [7]float64) {
	var n [7]float64
	for i := from; i < to; i++ {
		m[i%7] += x[i]
		n[i%7]++
	}
	for i := range m {
		if n[i] > 0 {
			m[i] /= n[i]
		}
	}
	return
}

// spread is how much noisier than pure chance the days are; 1 is pure chance
func spread(x []float64, m [7]float64, from, to int) float64 {
	s, n := 0.0, 0.0
	for i := from; i < to; i++ {
		if e := m[i%7]; e > 0 {
			s += (x[i] - e) * (x[i] - e) / e
			n++
		}
	}
	if n <= 7 {
		return 1
	}
	return math.Max(1, s/(n-7))
}

// fallOf finds a fall that is still there at the end of the line (R3.1, R3.2). thin says there was too
// little to judge by
func fallOf(raw []float64, base, least float64) (f step, fell, thin bool) {
	if len(raw) < 35 {
		return f, false, true
	}
	if len(raw) > 84 {
		raw = raw[len(raw)-84:]
	}
	x := calmed(raw)
	n := len(x)
	b := sum(x[n-35 : n-7])
	if n >= 56 {
		b = math.Max(b, sum(x[n-56:n-28]))
	}
	if b < base {
		return f, false, true
	}
	// the last week against the same weekdays of the four before
	m := weekdays(x, n-35, n-7)
	week, want := sum(x[n-7:]), sum(m[:])
	phi := spread(x, m, n-35, n-7)
	low := want - 1.96*math.Sqrt(phi*want*1.25)
	fell = week < low
	// four weeks against the four before
	if n >= 56 {
		a, b := sum(x[n-28:]), sum(x[n-56:n-28])
		p := math.Max(phi, spread(x, weekdays(x, n-56, n-28), n-56, n-28))
		if b > 0 && math.Log(math.Max(a, 0.5)/b)+1.96*math.Sqrt(p*(1/math.Max(a, 1)+1/b)) < 0 {
			fell = true
		}
	}
	if !fell {
		return f, false, false
	}
	// the day it stepped down: the split that makes the two levels most likely
	all := weekdays(x, n%7, n) // whole weeks
	mean := sum(all[:]) / 7
	y := make([]float64, n)
	for i := range x {
		y[i] = x[i]
		if all[i%7] > 0.2*mean {
			y[i] = x[i] / all[i%7] * mean
		}
	}
	best := math.Inf(-1)
	for k := 14; k <= n-3; k++ {
		a, c := sum(y[:k])/float64(k), sum(y[k:])/float64(n-k)
		if c >= a {
			continue
		}
		l := float64(k)*a*math.Log(math.Max(a, 1e-9)) + float64(n-k)*c*math.Log(math.Max(c, 1e-9))
		if l > best {
			best, f.at = l, k
		}
	}
	if math.IsInf(best, -1) {
		return f, false, false
	}
	// two levels have to tell the days far better than one does: the best of 70 splits always finds something
	flat := sum(y) * math.Log(math.Max(sum(y)/float64(n), 1e-9))
	if 2*(best-flat)/phi < 12 {
		return f, false, false
	}
	from := max(0, f.at-28)
	to := f.at
	f.was = weekOf(x, from, to)
	f.now = weekOf(x, max(f.at, n-28), n)
	lately := weekOf(x, n-7, n)
	// enough to matter, and still so
	if f.was-f.now < least || f.now > 0.85*f.was || lately > 0.9*f.was {
		return f, false, false
	}
	return f, true, false
}

// weekOf is a usual week in a run of days, each weekday counted once
func weekOf(x []float64, from, to int) float64 {
	if to <= from {
		return 0
	}
	if to-from < 7 {
		return sum(x[from:to]) / float64(to-from) * 7
	}
	m := weekdays(x, from, to)
	return sum(m[:])
}

func series(days []Day) []float64 {
	out := make([]float64, len(days))
	for i, d := range days {
		out[i] = d.N
	}
	return out
}

// whole fills the days a source leaves out (nobody came), and ends at the last day it has settled on
func whole(days []Day, last time.Time) []Day {
	if len(days) == 0 {
		return nil
	}
	by := map[string]Day{}
	for _, d := range days {
		by[d.Day] = d
	}
	from, err := time.Parse("2006-01-02", days[0].Day)
	end, err2 := time.Parse("2006-01-02", days[len(days)-1].Day)
	if err != nil || err2 != nil {
		return nil
	}
	// one or two missing days at the end are late figures, not empty days
	if l := last.UTC().Truncate(24 * time.Hour); l.Sub(end) > 48*time.Hour {
		end = l
	}
	out := make([]Day, 0, len(days))
	for t := from; !t.After(end) && len(out) < 600; t = t.AddDate(0, 0, 1) {
		k := t.Format("2006-01-02")
		d := by[k]
		d.Day = k
		out = append(out, d)
	}
	return out
}

func dayAt(s string) time.Time { t, _ := time.Parse("2006-01-02", s); return t }

// between adds up a week's usual figures from one day up to another
func between(days []Day, from, to time.Time, get func(Day) float64) float64 {
	a, b := -1, -1
	x := make([]float64, len(days))
	for i, d := range days {
		x[i] = get(d)
		t := dayAt(d.Day)
		if a < 0 && !t.Before(from) {
			a = i
		}
		if t.Before(to) {
			b = i + 1
		}
	}
	if a < 0 || b <= a {
		return 0
	}
	return weekOf(calmed(x), a, b)
}

// covers says whether a line has every day from one to another
func covers(days []Day, from, to time.Time) bool {
	return len(days) > 0 && !dayAt(days[0].Day).After(from) && !dayAt(days[len(days)-1].Day).AddDate(0, 0, 1).Before(to)
}

// place is the average place on Google, weighted by how often the site was shown
func place(days []Day, from, to time.Time) (p, shown float64) {
	for _, d := range days {
		if t := dayAt(d.Day); !t.Before(from) && t.Before(to) {
			p += d.Place * d.Shown
			shown += d.Shown
		}
	}
	if shown > 0 {
		p /= shown
	}
	return
}

// reason is one rule's answer. signals are separate things that agree, dates not among them
type reason struct {
	kind    string
	signals int
	v       vars
	facts   []Fact
	short   string // as a second possible cause
}

func (r *reason) sure() string { return []string{"low", "medium", "high"}[min(r.signals, 2)] }

// span is a fall with the windows around it
type span struct {
	since, end   time.Time // the first low day; the day after the last one
	before, from time.Time // the four weeks before; the last four weeks at most
	was, now     float64
}

func spanOf(days []Day, f step) span {
	// fallOf looks at the last 84 days
	off := max(0, len(days)-84)
	s := span{since: dayAt(days[off+f.at].Day), end: dayAt(days[len(days)-1].Day).AddDate(0, 0, 1), was: f.was, now: f.now}
	s.before = s.since.AddDate(0, 0, -28)
	if d := dayAt(days[0].Day); s.before.Before(d) {
		s.before = d
	}
	s.from = s.since
	if m := s.end.AddDate(0, 0, -28); m.After(s.from) {
		s.from = m
	}
	return s
}

func per(now, was float64) int {
	if was <= 0 {
		return 0
	}
	return int(math.Round((was - now) / was * 100))
}

const fromGoogle = "Google"

// fall works out whether visits fell, since when and why. nil = they didn't, or it can't be told
func (d *diag) fall() (*Fall, *reason) {
	in := d.in
	var search, own []Day
	if in.Google.ok() {
		search = in.Google.Days
	}
	if in.Visits != nil {
		own = in.Visits.Days
	}
	d.traffic(search, own)
	sf, sFell, sThin := fallOf(series(search), R.Fall.Clicks, R.Fall.Least)
	if sThin && len(search) >= 35 {
		// few clicks, but shown often enough: 1,000 showings is enough to judge by, if 20 clicks went
		shown := make([]float64, len(search))
		for i, x := range search {
			shown[i] = x.Shown
		}
		if sum(shown[max(0, len(shown)-35):len(shown)-7]) >= R.Fall.Shown {
			sf, sFell, sThin = fallOf(series(search), 0, R.Fall.Least)
		}
	}
	of, oFell, oThin := fallOf(series(own), float64(R.Minimums.DropVisitors), R.Fall.Least)
	google := func(x Day) float64 { return float64(x.By[fromGoogle]) }
	clicks := func(x Day) float64 { return x.N }

	switch {
	case sFell:
		s := spanOf(search, sf)
		f := &Fall{Source: SrcSearch}
		// our own count of the same people over the same days
		if covers(own, s.before, s.end) {
			was, now := between(own, s.before, s.since, google), between(own, s.from, s.end, google)
			if was*4 >= 50 && now >= 0.9*was {
				return d.because(f, s, search, &reason{kind: "reporting", signals: 1, v: vars{"own": commas(int(math.Round(now)))},
					facts: []Fact{{fmt.Sprintf("%s visits a week from Google, counted on your site, from %s", commas(int(math.Round(now))), commas(int(math.Round(was)))), SrcVisitors}}}, nil)
			}
		}
		out, why := d.because(f, s, search, nil, d.reasons(s, search, true))
		if why == nil { // no step worth the name: it may have been sliding for months
			if long, r := d.slow(search, SrcSearch); long != nil {
				return long, r
			}
		}
		return out, why
	case oFell:
		s := spanOf(own, of)
		f := &Fall{Source: SrcVisitors}
		lost := s.was - s.now
		gWas, gNow := between(own, s.before, s.since, google), between(own, s.from, s.end, google)
		// Search Console still counts them: people came, our script didn't see them
		if !sThin && gWas*4 >= 50 && gNow < 0.75*gWas && covers(search, s.before, s.end.AddDate(0, 0, -4)) {
			cWas, cNow := between(search, s.before, s.since, clicks), between(search, s.from, s.end, clicks)
			if cWas*4 >= 50 && cNow >= 0.9*cWas {
				return d.because(f, s, own, &reason{kind: "tracking", signals: 1, v: vars{"clicks": commas(int(math.Round(cNow))), "own": commas(int(math.Round(gNow))), "ownwas": commas(int(math.Round(gWas)))},
					facts: []Fact{{fmt.Sprintf("%s clicks a week, from %s", commas(int(math.Round(cNow))), commas(int(math.Round(cWas)))), SrcSearch}, {fmt.Sprintf("%s visits a week from Google, counted on your site, from %s", commas(int(math.Round(gNow))), commas(int(math.Round(gWas)))), SrcVisitors}}}, nil)
			}
		}
		rs := d.reasons(s, own, (gWas-gNow) > 0.6*lost)
		// one place that isn't Google took most of it
		names := map[string]bool{}
		for _, x := range own {
			for k := range x.By {
				names[k] = true
			}
		}
		top, gone := "", 0.0
		for k := range names {
			get := func(x Day) float64 { return float64(x.By[k]) }
			if g := between(own, s.before, s.since, get) - between(own, s.from, s.end, get); g > gone || (g == gone && k < top) {
				top, gone = k, g
			}
		}
		if top != "" && top != fromGoogle && top != "Direct" && gone >= 0.6*lost {
			rs = append(rs, &reason{kind: "source", signals: 1, v: vars{"name": top, "share": fmt.Sprintf("%.0f", math.Min(100, gone/lost*100))},
				facts: []Fact{{fmt.Sprintf("%s fewer visits a week from %s", commas(int(math.Round(gone))), top), SrcVisitors}}, short: top + " sent fewer people"})
		}
		return d.because(f, s, own, nil, rs)
	}
	if !sThin {
		if f, r := d.slow(search, SrcSearch); f != nil {
			return f, r
		}
	}
	d.r.TooLittle = sThin && oThin
	return nil, nil
}

// because writes the fall down: the first reason we are sure enough of, the others as "could be part of it"
func (d *diag) because(f *Fall, s span, days []Day, sure *reason, rs []*reason) (*Fall, *reason) {
	f.Since, f.Was, f.Now, f.Percent = s.since.Format("2006-01-02"), int(math.Round(s.was)), int(math.Round(s.now)), per(s.now, s.was)
	f.Kind = "unknown"
	if sure != nil {
		f.Kind, f.Confidence = sure.kind, sure.sure()
		return f, sure
	}
	if d.in.Google.ok() && f.Source == SrcSearch {
		f.Who = who(d.in.Google.Parts, s.was-s.now, s.was)
	}
	var won *reason
	for _, r := range rs {
		if won == nil && r.signals > 0 && !d.in.Silenced["fall_"+r.kind] {
			won = r
			continue
		}
		if r.short != "" && !d.in.Silenced["fall_"+r.kind] {
			f.Maybe = append(f.Maybe, r.short)
		}
	}
	if won != nil {
		f.Kind, f.Confidence = won.kind, won.sure()
	}
	// say what we can't rule out only while it could be the answer
	if f.Source == SrcSearch && (won == nil || won.kind == "update") && !covers(days, s.before.AddDate(0, 0, -364), s.before) {
		f.Maybe = append(f.Maybe, "We can't rule out a seasonal dip yet. That takes 13 months of figures")
	}
	return f, won
}

// who names the one device type or country most of the fall is about, when it isn't everyone
func who(parts []Part, lost, was float64) string {
	best, worst := "", 0.0
	for _, p := range parts {
		gone := p.Was - p.Now
		if lost <= 0 || was <= 0 || gone < 0.7*lost || p.Was > 0.6*was && p.Dim == "country" || p.Was > 0.75*was {
			continue
		}
		// hit far harder than everyone together
		if pc := gone / p.Was; pc > 1.3*lost/was && pc > worst {
			name := p.Name
			switch strings.ToLower(p.Name) {
			case "mobile":
				name = "people on phones"
			case "desktop":
				name = "people on computers"
			case "tablet":
				name = "people on tablets"
			default:
				name = "people in " + p.Name
				if strings.HasPrefix(p.Name, "United ") || p.Name == "Netherlands" || p.Name == "Philippines" || p.Name == "Gambia" || p.Name == "Bahamas" {
					name = "people in the " + p.Name
				}
			}
			best, worst = fmt.Sprintf("Mostly %s: down %.0f%%", name, pc*100), pc
		}
	}
	return best
}

func during(t time.Time) string { return t.UTC().Format("2 January") }

func howLong(x time.Duration) string {
	switch h := x.Hours(); {
	case h >= 48:
		return fmt.Sprintf("%.0f days", h/24)
	case h >= 1.5:
		return fmt.Sprintf("%.0f hours", h)
	case h >= 0.95:
		return "an hour"
	}
	return fmt.Sprintf("%.0f minutes", math.Max(1, x.Minutes()))
}

// reasons runs the rules in their fixed order. google: the fall is in visits from Google
func (d *diag) reasons(s span, days []Day, google bool) []*reason {
	in := d.in
	var out []*reason
	g := in.Google
	if !g.ok() {
		g = &GoogleData{}
	}

	/* outage: down, or failing for over 2% of a day, in the 7 days before (the step is found to a day or two) */
	var down time.Duration
	var when time.Time
	a, b := s.since.AddDate(0, 0, -7), s.since.AddDate(0, 0, 2)
	for _, o := range in.Downs {
		end := o.End
		if end.IsZero() {
			end = in.Now
		}
		if end.Before(a) || !o.Start.Before(b) {
			continue
		}
		down += end.Sub(o.Start)
		if when.IsZero() || end.Sub(o.Start) > 2*time.Hour {
			when = o.Start
		}
	}
	failing, failDay := 0.0, time.Time{}
	for k, share := range in.Failing {
		if t := dayAt(k); !t.Before(a) && t.Before(b) && share > failing {
			failing, failDay = share, t
		}
	}
	if down >= 29*time.Minute || failing > R.Fall.Failing {
		r := &reason{kind: "outage", signals: 1}
		if down >= 29*time.Minute {
			r.v = vars{"what": "It was down for " + howLong(down) + " on " + during(when)}
			r.facts = append(r.facts, Fact{"Down for " + howLong(down) + " from " + when.UTC().Format("2 January, 15:04") + " UTC", SrcCheck})
		} else {
			when = failDay
			r.v = vars{"what": fmt.Sprintf("It answered %.0f%% of our checks with an error on %s", failing*100, during(failDay))}
			r.facts = append(r.facts, Fact{fmt.Sprintf("%.0f%% of checks failed on %s", failing*100, during(failDay)), SrcCheck})
		}
		// visitors went missing that day too, or Google couldn't fetch pages
		if in.Visits != nil {
			k := when.UTC().Truncate(24 * time.Hour)
			all := func(x Day) float64 { return x.N }
			if covers(in.Visits.Days, k.AddDate(0, 0, -14), k.AddDate(0, 0, 1)) {
				usual := between(in.Visits.Days, k.AddDate(0, 0, -14), k, all) / 7
				for _, x := range in.Visits.Days {
					if x.Day == k.Format("2006-01-02") && usual >= 10 && x.N < 0.7*usual {
						r.signals++
						r.facts = append(r.facts, Fact{fmt.Sprintf("%s visits that day, against a usual %s", commas(int(x.N)), commas(int(math.Round(usual)))), SrcVisitors})
					}
				}
			}
		}
		for p, x := range g.Inspections {
			if x.PageFetchState == "SERVER_ERROR" {
				r.signals++
				r.facts = append(r.facts, Fact{"Google got an error from " + pageName(p), SrcSearch})
				break
			}
		}
		if down >= 6*time.Hour {
			r.signals++ // long enough that nobody could have missed it
		}
		// a short one that ended weeks ago doesn't keep people away
		if down < 24*time.Hour && s.end.Sub(when) > 28*24*time.Hour {
			r.signals = 0
		}
		r.short = "Your site was down on " + during(when)
		out = append(out, r)
	}

	/* blocked: a change that keeps Google out, just before */
	lost := s.was - s.now
	closed := 0
	for _, x := range g.Inspections {
		if x.RobotsTxtState == "DISALLOWED" || strings.HasPrefix(x.IndexingState, "BLOCKED") {
			closed++
		}
	}
	for _, e := range in.Events {
		if e.Good || (e.Kind != "robots" && e.Kind != "noindex" && e.Kind != "blocked") || e.At.Before(s.since.AddDate(0, 0, -14)) || !e.At.Before(s.since.AddDate(0, 0, 3)) {
			continue
		}
		r := &reason{kind: "blocked", signals: 1, v: vars{"what": e.Text, "date": during(e.At)}, facts: []Fact{{e.Text + ", first seen on " + during(e.At), SrcCheck}}, short: e.Text + " on " + during(e.At)}
		if closed > 0 {
			r.signals++
			say := fmt.Sprintf("Google says it may not read %d of the %d pages we asked about", closed, len(g.Inspections))
			if len(g.Inspections) == 1 {
				say = "Google says it may not read the page we asked about"
			}
			r.facts = append(r.facts, Fact{say, SrcSearch})
		}
		if !google {
			r.signals = 0 // keeping Google out doesn't stop anyone else
		}
		out = append(out, r)
		break
	}
	if !google {
		return out
	}

	/* unlisted: main pages that brought people and are hardly shown now */
	if g.ok() {
		type gone struct {
			path string
			n    float64
		}
		var left []gone
		total := 0.0
		for p, was := range g.Before.Pages {
			now := g.Now.Pages[p]
			if was.Impressions >= 50 && was.Clicks >= 5 && now.Impressions <= 0.1*was.Impressions {
				left = append(left, gone{p, (was.Clicks - now.Clicks) / 4})
				total += (was.Clicks - now.Clicks) / 4
			}
		}
		sort.Slice(left, func(i, j int) bool {
			return left[i].n > left[j].n || left[i].n == left[j].n && left[i].path < left[j].path
		})
		var paths []string
		for _, x := range left {
			paths = append(paths, x.path)
		}
		told := ""
		for _, e := range in.Events {
			if e.Kind == "unlisted" && !e.Good && !e.At.Before(s.since.AddDate(0, 0, -14)) && e.At.Before(s.end) {
				told = e.Text
				if len(paths) == 0 {
					paths = []string{e.Path}
				}
				break
			}
		}
		for _, p := range paths {
			if x, ok := d.inspection(p); ok && told == "" {
				if x.Verdict != "PASS" {
					told = capital(pageName(p)) + ": " + coverage(x.CoverageState)
				} else if x.GoogleCanonical != "" && x.UserCanonical != "" && strings.TrimRight(x.GoogleCanonical, "/") != strings.TrimRight(x.UserCanonical, "/") {
					told = "Google shows " + x.GoogleCanonical + " instead of " + pageName(p)
				}
			}
		}
		if share := total / math.Max(lost, 1); len(paths) > 0 && (share >= 0.4 || told != "") {
			r := &reason{kind: "unlisted", v: vars{"pages": capital(pagesText(paths)), "are": map[bool]string{true: "is", false: "are"}[len(paths) == 1], "n": commas(int(math.Round(total))), "lost": commas(int(math.Round(lost)))}}
			if share >= 0.4 {
				r.signals++
				r.facts = append(r.facts, Fact{fmt.Sprintf("%s hardly shown any more, %s clicks a week fewer", capital(pagesText(paths)), commas(int(math.Round(total)))), SrcSearch})
			}
			if told != "" {
				r.signals++
				r.facts = append(r.facts, Fact{told, SrcSearch})
			}
			if share < 0.4 {
				r.signals = 0
			}
			r.short = "Google no longer shows " + pagesText(paths)
			out = append(out, r)
		}
	}

	/* the three below are about Google or its searchers, so they need Google's own figures */
	pWas, sWas := place(days, s.before, s.since)
	pNow, sNow := place(days, s.from, s.end)
	known := g.ok() && sWas > 0 && pWas > 0 && sNow > 0
	dWas, dNow := s.since.Sub(s.before).Hours()/24, s.end.Sub(s.from).Hours()/24
	shown := 0.0
	if known {
		shown = (sNow/dNow)/(sWas/dWas) - 1
	}
	places := Fact{fmt.Sprintf("Average place on Google %.1f, from %.1f", pNow, pWas), SrcSearch}
	often := Fact{fmt.Sprintf("Shown %s times a week, from %s", commas(int(math.Round(sNow/math.Max(dNow, 1)*7))), commas(int(math.Round(sWas/math.Max(dWas, 1)*7)))), SrcSearch}

	var results, demand *reason
	if known && math.Abs(shown) <= 0.15 && s.now < 0.75*s.was && math.Abs(pNow-pWas) <= 1 {
		results = &reason{kind: "results", signals: 1, v: vars{}, facts: []Fact{often, places}, short: "Google's own answers may be taking clicks"}
		if was, now := g.Before.AI.Impressions, g.Now.AI.Impressions; now >= 50 && now > 1.2*was {
			results.signals++
			results.facts = append(results.facts, Fact{fmt.Sprintf("Shown %s times inside Google's AI answers in 28 days, from %s", commas(int(now)), commas(int(was))), SrcSearch})
		}
	}
	ly := func(t time.Time) time.Time { return t.AddDate(0, 0, -364) } // the same weekday
	if known && covers(days, ly(s.before), ly(s.end)) {
		n := func(x Day) float64 { return x.N }
		was, now := between(days, ly(s.before), ly(s.since), n), between(days, ly(s.from), ly(s.end), n)
		if was*4 >= 50 && now < 0.9*was && (was-now)/was >= 0.5*(s.was-s.now)/s.was {
			demand = &reason{kind: "demand", signals: 1, v: vars{"last": fmt.Sprint(per(now, was))}, short: "The same weeks dipped last year",
				facts: []Fact{{fmt.Sprintf("Same weeks last year: %s clicks a week, from %s", commas(int(math.Round(now))), commas(int(math.Round(was)))), SrcSearch}}}
			if math.Abs(pNow-pWas) <= 1 && shown < -0.1 {
				demand.signals++
				demand.facts = append(demand.facts, places)
			}
		}
	}
	for i := range in.Updates {
		u := &in.Updates[i]
		start, end := parseAt(u.Started), parseAt(u.Ended)
		if end.IsZero() {
			end = in.Now
		}
		if start.IsZero() || !strings.EqualFold(u.Kind, "Ranking") || s.since.Before(start.Truncate(24*time.Hour).AddDate(0, 0, -1)) || s.since.After(end.AddDate(0, 0, 14)) {
			continue
		}
		name := strings.TrimPrefix(u.Title, "Google ")
		r := &reason{kind: "update", v: vars{"name": name, "started": during(start)}, short: "Google's " + name + " started on " + during(start),
			facts: []Fact{{"Google confirmed its " + name + ", from " + during(start), SrcSearch}}}
		if t := g.Terms; t != nil && t.N >= 5 && t.Down >= 0.6 {
			r.signals++
			r.facts = append(r.facts, Fact{fmt.Sprintf("%.0f%% of your searches brought fewer people", t.Down*100), SrcSearch})
		}
		if known && (pNow-pWas >= 0.7 || shown <= -0.15) {
			r.signals++
			r.facts = append(r.facts, map[bool]Fact{true: places, false: often}[pNow-pWas >= 0.7])
		}
		// it has to be broad to be an update: a few searches falling is something else
		if t := g.Terms; t != nil && t.N >= 5 && t.Down < 0.5 {
			r.signals = 0
		}
		// shown and placed as before, or the same dip as last year: the dates fit, the pattern doesn't
		if results != nil || (demand != nil && demand.signals == 2) {
			r.signals = 0
		}
		out = append(out, r)
		break
	}
	if results != nil {
		out = append(out, results)
	}
	if demand != nil {
		out = append(out, demand)
	}
	return out
}

// slow is a slide over months that never stepped: month after month lower, and well under a year ago
func (d *diag) slow(days []Day, source string) (*Fall, *reason) {
	n := len(days) / 28
	if n < 8 {
		return nil, nil
	}
	x := calmed(series(days))
	m := make([]float64, n) // newest first
	for i := range m {
		m[i] = sum(x[len(x)-28*(i+1) : len(x)-28*i])
	}
	downs := 0
	for i := 0; i < 6; i++ {
		if m[i] < m[i+1] {
			downs++
		}
	}
	top := sum(m[5:8]) / 3
	if top < R.Fall.Clicks || downs < 5 || m[0] > 0.65*top || (n > 13 && m[0] > 0.8*m[13]) || d.in.Silenced["fall_slow"] {
		return nil, nil
	}
	since := dayAt(days[len(days)-28*6].Day)
	f := &Fall{Kind: "slow", Source: source, Since: since.Format("2006-01-02"), Was: int(math.Round(top / 4)), Now: int(math.Round(m[0] / 4)), Percent: per(m[0], top), Confidence: "medium"}
	if n <= 13 {
		f.Maybe = append(f.Maybe, "We can't rule out a seasonal dip yet. That takes 13 months of figures")
	}
	return f, &reason{kind: "slow", signals: 1, v: vars{"month": since.Format("January")}, facts: []Fact{{"Lower than the month before, 5 months or more in a row", source}}}
}

// traffic is the line for the page: the last 12 weeks, and what happened in them
func (d *diag) traffic(search, own []Day) {
	in := d.in
	t := &Traffic{Source: SrcSearch, Unit: "clicks from Google", Days: search, Marks: []Point{}}
	if len(search) < 14 || sum(series(search)) < 20 {
		t.Source, t.Unit, t.Days = SrcVisitors, "visits", own
	}
	if len(t.Days) < 14 || sum(series(t.Days)) < 20 {
		return
	}
	if len(t.Days) > 84 {
		t.Days = t.Days[len(t.Days)-84:]
	}
	from := dayAt(t.Days[0].Day)
	stamp := func(x time.Time) string {
		if x.IsZero() {
			return ""
		}
		return x.UTC().Format(time.RFC3339)
	}
	for _, u := range in.Updates {
		if a, b := parseAt(u.Started), parseAt(u.Ended); strings.EqualFold(u.Kind, "Ranking") && (a.After(from) || b.After(from)) {
			t.Marks = append(t.Marks, Point{"google", u.Started, u.Ended, u.Title, u.URL})
		}
	}
	for _, o := range in.Downs {
		end := o.End
		if end.IsZero() {
			end = in.Now
		}
		if long := end.Sub(o.Start); o.Start.After(from) && long >= 29*time.Minute {
			t.Marks = append(t.Marks, Point{"outage", stamp(o.Start), stamp(o.End), "Down for " + howLong(long), ""})
		}
	}
	for _, e := range in.Events {
		if e.At.After(from) && e.Kind != "held" && e.Kind != "back" {
			t.Marks = append(t.Marks, Point{map[bool]string{true: "fixed", false: "site"}[e.Good], stamp(e.At), "", e.Text, ""})
		}
	}
	sort.SliceStable(t.Marks, func(i, j int) bool { return t.Marks[i].At < t.Marks[j].At })
	d.r.Traffic = t
}

// fellVerdict says it
func (d *diag) fellVerdict(f *Fall, r *reason) {
	key := "fell_unknown"
	if r != nil {
		key = "fell_" + r.kind
	}
	what := map[string]string{SrcSearch: "clicks from Google", SrcVisitors: "visits"}[f.Source]
	v := vars{"now": commas(f.Now), "was": commas(f.Was), "percent": fmt.Sprint(f.Percent), "since": during(dayAt(f.Since)), "what_fell": what, "fell": fmt.Sprintf("%s went from %s a week to %s", capital(what), commas(f.Was), commas(f.Now))}
	conf := ""
	var facts []Fact
	if r != nil {
		for k, x := range r.v {
			v[k] = x
		}
		conf, facts = r.sure(), r.facts
	}
	x := d.say("fell", key, v)
	x.Confidence = conf
	if r != nil {
		x.Cause = "fall_" + r.kind
	}
	x.Evidence = append(x.Evidence, Fact{fmt.Sprintf("%s %s a week since %s, from %s", commas(f.Now), what, during(dayAt(f.Since)), commas(f.Was)), f.Source})
	if f.Who != "" {
		x.Evidence = append(x.Evidence, Fact{f.Who, f.Source})
	}
	x.Evidence = append(x.Evidence, facts...)
	x.Next = &Next{Label: "See what already works", Kind: "channels"}
	switch f.Kind {
	case "outage":
		x.Next = &Next{Label: "See the outage", Kind: "uptime"}
	case "tracking":
		x.Next = &Next{Label: "Check the script", Kind: "install"}
	case "unlisted", "slow":
		x.Next = &Next{Label: "See the pages", Kind: "search_console"}
	case "source", "unknown":
		x.Next = &Next{Label: "See what changed", Kind: "web"}
	case "blocked":
		for _, i := range d.r.Issues {
			if i.Stage == "found" && i.Hidden == "" {
				x.Next = &Next{Label: "Fix this first", Kind: "fix", Issue: i.ID}
				break
			}
		}
	}
}
