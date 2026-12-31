package diagnosis

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * DID THE FIX WORK? (F5 R5.4 to R5.7, DX-16)
 *
 *   1 fixed     a check looked again and the problem is gone
 *   2 google    Google read one of those pages after the fix
 *   3 visitors  enough people came to compare
 *   4 outcome   what it did, as a range, beside the pages nobody
 *               touched over the same whole weeks
 *
 *   A difference has to be more than chance after taking away what the
 *   untouched pages did. Nothing to compare with: we say what changed,
 *   and never that the fix did it. A Google ranking update in those
 *   weeks: the range gets wider and the answer says so. Fixes made
 *   within two weeks on the same pages are measured as one. Whatever
 *   got worse is told beside what got better.
 * ───────────────────────────────────────────────────────── */

// what a fix should change: visits from search, from AI assistants, from shared links, or how many stay.
// A fix that isn't here is proven by the fix itself
var gains = map[string]string{
	"A1": "search", "A2": "search", "A3": "search", "A4": "search", "A6": "search", "A9": "search", "C1": "search", "C2": "search", "C5": "search", "G4": "search",
	"A7": "ai", "C3": "shared", "B1": "stayed", "B2": "stayed", "D1": "stayed", "D2": "stayed", "G1": "stayed", "G2": "stayed",
}

// phones only: what these fix is only felt there
var onPhones = map[string]bool{"B2": true, "D2": true}

// true of the whole site, whichever pages we named
var siteWide = map[string]bool{"A1": true, "A7": true, "D1": true}

const keepProof = 90 // days a finished proof stays on the page

// Proof is one fix and what came of it
type Proof struct {
	ID       string      `json:"id"`
	Title    string      `json:"title"`
	Stage    string      `json:"stage"`
	State    string      `json:"state"` // proving | proven | changed | worse | mixed | no_change | too_few | done | removed
	FixedAt  string      `json:"fixed_at"`
	MarkedBy string      `json:"marked_by,omitempty"`
	Pages    []string    `json:"pages"`
	Steps    []ProofStep `json:"steps"`
	Outcome  *Outcome    `json:"outcome,omitempty"`
	With     []string    `json:"with,omitempty"` // fixed in the same weeks on the same pages, and measured together
	Text     string      `json:"text"`
}

// ProofStep is one stop on the way
type ProofStep struct {
	ID    string `json:"id"` // fixed | google | visitors | outcome
	Title string `json:"title"`
	State string `json:"state"` // done | now | waiting | skipped
	Text  string `json:"text"`
	At    string `json:"at,omitempty"`
	N     int    `json:"n,omitempty"`  // how far, of Of
	Of    int    `json:"of,omitempty"` //
}

// Outcome is a measured result. Shares are 0 to 1, counts are a week
type Outcome struct {
	Metric   string   `json:"metric"` // search | ai | shared | stayed
	Share    bool     `json:"share"`
	Was      float64  `json:"was"`
	Now      float64  `json:"now"`
	Low      float64  `json:"low"`
	High     float64  `json:"high"`
	RestWas  float64  `json:"rest_was,omitempty"` // the pages nobody touched
	RestNow  float64  `json:"rest_now,omitempty"`
	Alone    bool     `json:"alone,omitempty"` // there were none to compare with
	Visits   int      `json:"visits"`          // counted since the fix
	Weeks    int      `json:"weeks"`
	Phones   bool     `json:"phones,omitempty"`
	Compared string   `json:"compared"`
	Update   string   `json:"update,omitempty"` // Google's own change in those weeks
	Worse    []string `json:"worse,omitempty"`  // what went the other way
	Source   string   `json:"source"`
	With     []string `json:"with,omitempty"` // ids
	Last     string   `json:"last,omitempty"` // when the last of them was fixed
	Seen     int      `json:"seen"`           // the bigger of before and after, against the sample
}

// tally is one day on some pages
type tally struct {
	day                                               time.Time
	visits, search, ai, shared, measured, quick, conv float64
}

type side struct{ was, now []tally }

func add(ts []tally, f func(tally) float64) (t float64) {
	for _, x := range ts {
		t += f(x)
	}
	return
}

func of(metric string) func(tally) float64 {
	return map[string]func(tally) float64{
		"visits": func(t tally) float64 { return t.visits }, "search": func(t tally) float64 { return t.search }, "ai": func(t tally) float64 { return t.ai },
		"shared": func(t tally) float64 { return t.shared }, "stayed": func(t tally) float64 { return t.measured - t.quick }, "measured": func(t tally) float64 { return t.measured }, "conv": func(t tally) float64 { return t.conv },
	}[metric]
}

// tallies reads each day's visits that began on the fixed pages, and on the others
func (s *Service) tallies(ctx context.Context, pid int64, host string, pages []string, phones bool, from, to time.Time) (touched, rest []tally, err error) {
	sess, args := sessions(s.goals(ctx, pid), host)
	args = append(append([]any{}, args...), uint64(pid), from, to)
	in := "TRUE"
	var paths []any
	if len(pages) > 0 {
		in = "landing IN (?" + strings.Repeat(", ?", len(pages)-1) + ")"
		for _, p := range pages {
			paths = append(paths, p)
		}
	}
	dev := ""
	if phones {
		dev = " WHERE dev = 'mobile'"
	}
	rows, err := s.Events.QueryContext(ctx, `WITH s AS (`+sess+`) SELECT CAST(CAST(began AS DATE) AS TIMESTAMP), `+in+`, count(*), count(*) FILTER (WHERE chan = 'Organic Search'), count(*) FILTER (WHERE chan = 'AI Assistants'), count(*) FILTER (WHERE chan = 'Organic Social'),
		`+quickSQL()+`, count(*) FILTER (WHERE conv) FROM s`+dev+` GROUP BY 1, 2 ORDER BY 1`, append(args, paths...)...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	got := map[bool]map[time.Time]tally{true: {}, false: {}}
	for rows.Next() {
		var t tally
		var mine bool
		if err := rows.Scan(&t.day, &mine, &t.visits, &t.search, &t.ai, &t.shared, &t.measured, &t.quick, &t.conv); err != nil {
			return nil, nil, err
		}
		t.day = t.day.UTC()
		got[mine][t.day] = t
	}
	for d := from; d.Before(to); d = d.AddDate(0, 0, 1) { // empty days count
		a, b := got[true][d], got[false][d]
		a.day, b.day = d, d
		touched, rest = append(touched, a), append(rest, b)
	}
	return touched, rest, rows.Err()
}

func window(ts []tally, from, to time.Time) []tally {
	a := sort.Search(len(ts), func(i int) bool { return !ts[i].day.Before(from) })
	b := sort.Search(len(ts), func(i int) bool { return !ts[i].day.Before(to) })
	return ts[a:max(a, b)]
}

// noise: how much more the days jump about than chance alone would
func noise(ts []tally, f func(tally) float64) float64 {
	x := make([]float64, len(ts))
	for i, t := range ts {
		x[i] = f(t)
	}
	if len(x) < 14 {
		return 1
	}
	x = calmed(x)
	return spread(x, weekdays(x, 0, len(x)), 0, len(x))
}

// wilson is the 95% range of a share
func wilson(k, n, z float64) (lo, hi float64) {
	if n == 0 {
		return 0, 1
	}
	p := k / n
	c := (p + z*z/(2*n)) / (1 + z*z/n)
	h := z / (1 + z*z/n) * math.Sqrt(p*(1-p)/n+z*z/(4*n*n))
	return math.Max(0, c-h), math.Min(1, c+h)
}

// sureEnough is a little stricter than 95%, as the answer is looked at more than once
const sureEnough = 2.24

// compare says what one figure did on the fixed pages, beside the others. dir is 1 better, -1 worse, 0 no
// difference that chance couldn't make; ok is false with too few visits
func compare(metric string, mine, rest side, wide float64) (o Outcome, dir int, ok bool) {
	o.Metric, o.Source = metric, SrcVisitors
	o.Share = metric == "stayed" || metric == "conv"
	need := float64(R.Proof.Sample)
	get := of(metric)
	wWas, wNow := float64(len(mine.was))/7, float64(len(mine.now))/7
	if o.Share {
		base := of("visits")
		if metric == "stayed" {
			base = of("measured")
		}
		n0, n1, k0, k1 := add(mine.was, base), add(mine.now, base), add(mine.was, get), add(mine.now, get)
		o.Visits, o.Seen = int(n1), int(math.Min(n0, n1))
		if n0 < need || n1 < need {
			return o, 0, false
		}
		p0, p1 := k0/n0, k1/n1
		o.Was, o.Now = p0, p1
		o.Low, o.High = wilson(k1, n1, 1.96*wide)
		v := p0*(1-p0)/n0 + p1*(1-p1)/n1
		diff := p1 - p0
		m0, m1 := add(rest.was, base), add(rest.now, base)
		if m0 >= need && m1 >= need {
			q0, q1 := add(rest.was, get)/m0, add(rest.now, get)/m1
			o.RestWas, o.RestNow = q0, q1
			diff -= q1 - q0
			v += q0*(1-q0)/m0 + q1*(1-q1)/m1
		} else {
			o.Alone = true
		}
		least := 0.03
		if metric == "conv" {
			least = 0.2 * p0
		}
		if z := diff / math.Max(math.Sqrt(v)*wide, 1e-9); math.Abs(z) > sureEnough && math.Abs(diff) >= least {
			dir = 1
			if diff < 0 {
				dir = -1
			}
		}
		return o, dir, true
	}
	a0, a1 := add(mine.was, get), add(mine.now, get)
	o.Visits, o.Seen = int(a1), int(math.Max(a0, a1))
	if math.Max(a0, a1) < need {
		return o, 0, false
	}
	phi := noise(mine.was, get)
	o.Was, o.Now = a0/wWas, a1/wNow
	se1 := math.Sqrt(math.Max(phi, noise(mine.now, get)) / math.Max(a1, 1))
	o.Low, o.High = o.Now*math.Exp(-1.96*wide*se1), o.Now*math.Exp(1.96*wide*se1)
	effect := math.Log(math.Max(a1, 0.5)/wNow) - math.Log(math.Max(a0, 0.5)/wWas)
	v := se1*se1 + phi/math.Max(a0, 1)
	c0, c1 := add(rest.was, get), add(rest.now, get)
	if c0 >= need/2 && c1 > 0 {
		o.RestWas, o.RestNow = c0/wWas, c1/wNow
		effect -= math.Log(c1/wNow) - math.Log(c0/wWas)
		p := noise(rest.was, get)
		v += p/c1 + p/c0
	} else {
		o.Alone = true
	}
	if math.Abs(effect)/(math.Sqrt(v)*wide) > sureEnough && math.Abs(effect) >= math.Log(1.1) {
		dir = 1
		if effect < 0 {
			dir = -1
		}
	}
	return o, dir, true
}

// onWhat: "visits from search to these pages"
func onWhat(o *Outcome) string {
	w := map[string]string{"search": "visits from search", "ai": "visits from AI assistants", "shared": "visits from shared links", "stayed": "visitors who stay"}[o.Metric]
	if o.Phones {
		w += " on phones"
	}
	return w
}

func amount(o *Outcome, x float64) string {
	if o.Share {
		return percent(x)
	}
	return commas(int(math.Round(x)))
}

// outcomeText says the result in one line, always as a range
func outcomeText(state string, o *Outcome, fixed time.Time, many int) string {
	it := "you fixed this"
	if many > 0 {
		it = fmt.Sprintf("these %d fixes", many+1)
	}
	if o == nil || o.Weeks == 0 {
		if state == "too_few" {
			return fmt.Sprintf("Fixed. Too few people visited these pages to measure what it did: it takes %d visits.", R.Proof.Sample)
		}
		return ""
	}
	if state == "no_change" || state == "proving" {
		return fmt.Sprintf("Fixed, but %s haven't changed yet. That can be normal for up to 30 days.", onWhat(o))
	}
	verb := "rose"
	if o.Now < o.Was {
		verb = "fell"
	}
	per := ""
	if !o.Share {
		per = " a week"
	}
	when := " on " + during(fixed)
	if many > 0 {
		when = ", the last on " + during(fixed)
	}
	s := fmt.Sprintf("Since %s%s, %s %s from %s to between %s and %s%s.", it, when, onWhat(o), verb, amount(o, o.Was), amount(o, o.Low), amount(o, o.High), per)
	// pages that held up while everything else fell did better, though they rose by nothing
	if state == "proven" && o.Now <= o.Was {
		s = fmt.Sprintf("Since %s%s, %s held at %s%s while the rest of your site fell.", it, when, onWhat(o), amount(o, o.Now), per)
	}
	if state == "worse" && o.Now >= o.Was {
		s = fmt.Sprintf("Since %s%s, %s rose less here than on the rest of your site.", it, when, onWhat(o))
	}
	return s
}

func compared(o *Outcome) string {
	weeks := fmt.Sprintf("the 4 weeks before against %d whole weeks since", o.Weeks)
	if o.Alone {
		return "We compared " + weeks + ". There were no untouched pages with enough visits to lay beside it, so other things may be part of this."
	}
	per := ""
	if !o.Share {
		per = " a week"
	}
	return fmt.Sprintf("We compared %s. On pages you didn't touch it went from %s to %s%s.", weeks, amount(o, o.RestWas), amount(o, o.RestNow), per)
}

/* ── keeping it ── */

type proofRow struct {
	id, fixed, markedBy, state, google string
	pages                              []string
	outcome                            *Outcome
	closed                             string
}

func (p *proofRow) at() time.Time { return parseAt(p.fixed) }

func (s *Service) proofRows(ctx context.Context, pid int64, where string) []*proofRow {
	rows, err := s.DB.QueryContext(ctx, `SELECT issue, fixed_at, marked_by, state, coalesce(google_at, ''), pages, outcome, coalesce(closed_at, '') FROM diagnosis_proofs WHERE project_id = ? AND `+where+` ORDER BY fixed_at DESC, issue LIMIT 60`, pid)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*proofRow
	for rows.Next() {
		p := &proofRow{}
		var pages, o string
		rows.Scan(&p.id, &p.fixed, &p.markedBy, &p.state, &p.google, &pages, &o, &p.closed)
		json.Unmarshal([]byte(pages), &p.pages)
		if o != "{}" && o != "" {
			p.outcome = &Outcome{}
			if json.Unmarshal([]byte(o), p.outcome) != nil {
				p.outcome = nil
			}
		}
		out = append(out, p)
	}
	return out
}

type querier interface {
	execer
	QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row
}

// fixedNow writes down that a check saw a problem gone, and starts its proof
func fixedNow(ctx context.Context, db querier, pid int64, id, at string, gone map[string]string) error {
	var pages, by string
	var marked sql.NullString
	if err := db.QueryRowContext(ctx, `SELECT pages, marked_by, marked_at FROM diagnosis_issues WHERE project_id = ? AND id = ?`, pid, id).Scan(&pages, &by, &marked); err != nil {
		return err
	}
	if _, err := db.ExecContext(ctx, `UPDATE diagnosis_issues SET status = 'fixed', fixed_at = ? WHERE project_id = ? AND id = ?`, at, pid, id); err != nil {
		return err
	}
	if !marked.Valid {
		by = ""
	}
	if gains[id] != "" {
		db.ExecContext(ctx, `INSERT INTO diagnosis_events (project_id, at, kind, path, text, good) VALUES (?, ?, 'fixed', '', ?, 1)`, pid, at, "Fixed: "+R.Check(id).Title)
	}
	state, closed := "proving", any(nil)
	var list []string
	json.Unmarshal([]byte(pages), &list)
	left := 0
	for _, p := range list {
		if gone[p] == "" {
			left++
		}
	}
	switch {
	case len(list) > 0 && left == 0:
		state, closed = "removed", at
	case gains[id] == "":
		state, closed = "done", at
	}
	_, err := db.ExecContext(ctx, `INSERT OR IGNORE INTO diagnosis_proofs (project_id, issue, fixed_at, marked_at, marked_by, pages, state, closed_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, pid, id, at, marked, by, pages, state, closed)
	return err
}

// googleSees: Google has to read the page again before anything can change
func googleSees(id string) bool { m := gains[id]; return m == "search" }

// prove moves every open proof along: has Google read it, and has it changed what people do
func (s *Service) prove(ctx context.Context, pid int64, in *Input) {
	open := s.proofRows(ctx, pid, `closed_at IS NULL`)
	if len(open) == 0 {
		return
	}
	asked := 0
	for _, p := range open {
		if p.google != "" {
			continue
		}
		switch {
		case googleSees(p.id) && in.Google.ok():
			pages := p.pages
			if len(pages) == 0 {
				pages = []string{"/"}
			}
			for _, path := range pages[:min(3, len(pages))] {
				x, ok := in.Google.Inspections[path]
				if (!ok || !parseAt(x.LastCrawlTime).After(p.at())) && asked < 10 && in.Now.Sub(in.Google.At) < aDay {
					asked++
					if y, err := s.Search.Inspect(ctx, pid, in.Origin+escape(path)); err == nil {
						x, ok = y, true
					}
				}
				at := parseAt(x.LastCrawlTime)
				if ok && at.After(p.at()) && x.RobotsTxtState != "DISALLOWED" && !strings.HasPrefix(x.IndexingState, "BLOCKED") {
					p.google = at.UTC().Format(time.RFC3339)
					break
				}
			}
		case p.id == "A7":
			for _, a := range R.Agents {
				if at := in.Seen.Last[a.Name]; a.Purpose == "search" && at.After(p.at()) {
					p.google = at.UTC().Format(time.RFC3339)
				}
			}
		}
		if p.google != "" {
			s.DB.ExecContext(ctx, `UPDATE diagnosis_proofs SET google_at = ? WHERE project_id = ? AND issue = ? AND fixed_at = ?`, p.google, pid, p.id, p.fixed)
		}
	}
	if s.Events == nil {
		return
	}
	// fixes of the last two months, closed or not, so ones made together are measured together
	all := s.proofRows(ctx, pid, `state NOT IN ('done', 'removed', 'back') AND fixed_at >= '`+in.Now.AddDate(0, 0, -90).UTC().Format(time.RFC3339)+`'`)
	for _, p := range open {
		if err := s.measure(ctx, pid, p, all, in); err != nil {
			return
		}
	}
}

func overlap(a, b *proofRow) bool {
	if siteWide[a.id] || siteWide[b.id] || len(a.pages) == 0 || len(b.pages) == 0 {
		return true
	}
	for _, x := range a.pages {
		for _, y := range b.pages {
			if x == y {
				return true
			}
		}
	}
	return false
}

// measure compares once there are two whole weeks, then every week, until four weeks settle it
func (s *Service) measure(ctx context.Context, pid int64, p *proofRow, all []*proofRow, in *Input) error {
	metric := gains[p.id]
	if metric == "" {
		return nil
	}
	first, last := p.at(), p.at()
	waits := googleSees(p.id) && in.Google.ok()
	if waits && p.google == "" {
		return nil // nothing can have changed before Google reads it
	}
	start := p.at()
	if g := parseAt(p.google); waits && g.After(start) {
		start = g
	}
	pages := append([]string{}, p.pages...)
	siteToo := siteWide[p.id]
	var with []string
	for _, q := range all {
		gap := q.at().Sub(p.at())
		if q.id == p.id || gap > 14*24*time.Hour || gap < -14*24*time.Hour || !overlap(p, q) {
			continue
		}
		with = append(with, q.id)
		pages = append(pages, q.pages...)
		siteToo = siteToo || siteWide[q.id]
		if q.at().Before(first) {
			first = q.at()
		}
		if q.at().After(last) {
			last = q.at()
		}
	}
	if last.After(start) {
		start = last
	}
	sort.Strings(with)
	if siteToo {
		pages = nil
	}
	day := func(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }
	from := day(start).AddDate(0, 0, 1)
	today := day(in.Now)
	weeks := int(today.Sub(from).Hours() / 24 / 7)
	mine, rest, err := s.tallies(ctx, pid, in.Host, pages, onPhones[p.id], day(first).AddDate(0, 0, -28), today)
	if err != nil {
		return err
	}
	if len(pages) == 0 {
		rest = nil
	}
	before := func(t []tally) []tally { return window(t, day(first).AddDate(0, 0, -28), day(first)) }
	n := min(max(weeks, 0), 4)
	end := from.AddDate(0, 0, 7*weeks)
	after := func(t []tally) []tally {
		if weeks < R.Proof.Weeks { // not whole weeks yet: only to say how many have come
			return window(t, from, today)
		}
		return window(t, end.AddDate(0, 0, -7*n), end)
	}
	m, c := side{before(mine), after(mine)}, side{before(rest), after(rest)}
	wide, update := 1.0, ""
	for _, u := range in.Updates {
		a, b := parseAt(u.Started), parseAt(u.Ended)
		if b.IsZero() {
			b = in.Now
		}
		if strings.EqualFold(u.Kind, "Ranking") && metric == "search" && a.Before(today) && b.After(day(first).AddDate(0, 0, -7)) {
			wide, update = 1.5, strings.TrimPrefix(u.Title, "Google ")
			break
		}
	}
	o, dir, enough := compare(metric, m, c, wide)
	o.With, o.Phones, o.Update, o.Last = with, onPhones[p.id], update, last.UTC().Format(time.RFC3339)
	state, closed := "proving", any(nil)
	age := int(today.Sub(from).Hours() / 24)
	if weeks >= R.Proof.Weeks && enough {
		o.Weeks = n
		switch {
		case dir != 0 && update != "":
			state = "mixed"
		case dir > 0 && o.Alone:
			state = "changed"
		case dir > 0:
			state = "proven"
		case dir < 0:
			state = "worse"
		case age >= 28:
			state = "no_change"
		}
		if dir != 0 && n >= 4 || age >= R.Proof.GiveUp {
			closed = in.Now.UTC().Format(time.RFC3339)
		}
		o.Compared = compared(&o)
		for _, other := range []string{"stayed", "conv"} {
			if other == metric {
				continue
			}
			if x, d, ok := compare(other, m, c, wide); ok && d < 0 {
				o.Worse = append(o.Worse, fmt.Sprintf("%s: %s, from %s", map[string]string{"stayed": "Fewer of them stay", "conv": "Fewer of them reach a goal"}[other], percent1(x.Now), percent1(x.Was)))
			}
		}
	} else if age >= R.Proof.GiveUp {
		state, closed = "too_few", in.Now.UTC().Format(time.RFC3339)
	}
	b, _ := json.Marshal(o)
	_, err = s.DB.ExecContext(ctx, `UPDATE diagnosis_proofs SET state = ?1, outcome = ?2, looked_at = ?3, closed_at = ?4, answered_at = CASE WHEN ?1 IN ('proven', 'changed', 'worse', 'mixed') THEN coalesce(answered_at, ?3) ELSE answered_at END WHERE project_id = ?5 AND issue = ?6 AND fixed_at = ?7`, state, string(b), in.Now.UTC().Format(time.RFC3339), closed, pid, p.id, p.fixed)
	p.state, p.outcome = state, &o
	return err
}

func percent1(x float64) string {
	if x < 0.1 {
		return fmt.Sprintf("%.1f%%", x*100)
	}
	return percent(x)
}

/* ── saying it ── */

// proofs is every fix on its way, and those settled in the last three months
func (s *Service) proofs(ctx context.Context, pid int64, google, crawlers bool) []Proof {
	out := []Proof{}
	for _, p := range s.proofRows(ctx, pid, `state <> 'back' AND (closed_at IS NULL OR closed_at >= '`+s.now().AddDate(0, 0, -keepProof).Format(time.RFC3339)+`')`) {
		out = append(out, p.say(s.now(), google, crawlers))
	}
	return out
}

func (p *proofRow) say(now time.Time, google, crawlers bool) Proof {
	rule, fixed := R.Check(p.id), p.at()
	x := Proof{ID: p.id, Title: rule.Title, Stage: rule.Stage, State: p.state, FixedAt: p.fixed, MarkedBy: p.markedBy, Pages: p.pages}
	if x.Pages == nil {
		x.Pages = []string{}
	}
	metric := gains[p.id]
	o := p.outcome
	if o != nil {
		for _, id := range o.With {
			x.With = append(x.With, R.Check(id).Title)
		}
	}
	gone := "We looked again on " + during(fixed) + " and it was gone."
	if p.state == "removed" {
		x.Text = "Page removed. " + capital(pagesText(p.pages)) + " no longer opens here, so the problem went with it."
		x.Steps = []ProofStep{{ID: "fixed", Title: "Page removed", State: "done", Text: x.Text, At: p.fixed}}
		return x
	}
	x.Steps = []ProofStep{{ID: "fixed", Title: "Fixed", State: "done", Text: gone, At: p.fixed}}
	if metric == "" {
		x.Text = gone
		return x
	}
	waiting := false
	if googleSees(p.id) {
		st := ProofStep{ID: "google", Title: "Google reads it again", State: "now", Text: waitFor(p.id)}
		switch {
		case p.google != "":
			st.Title, st.State, st.At, st.Text = "Google saw it", "done", p.google, "Google read it again on "+during(parseAt(p.google))+"."
		case !google:
			st.State, st.Text = "skipped", "Connect Search Console to see when."
		default:
			waiting = true
			if now.Sub(fixed) > 35*24*time.Hour {
				st.Text = "It has been " + fmt.Sprint(days(fixed, now)) + " days. Ask for the page in Search Console to speed it up."
			}
		}
		x.Steps = append(x.Steps, st)
	} else if p.id == "A7" {
		st := ProofStep{ID: "google", Title: "Assistants came back", State: "now", Text: waitFor(p.id)}
		switch {
		case p.google != "":
			st.State, st.At, st.Text = "done", p.google, "One read your site on "+during(parseAt(p.google))+"."
		case !crawlers:
			st.State, st.Text = "skipped", "Connect your server to see when."
		}
		x.Steps = append(x.Steps, st)
	}
	v := ProofStep{ID: "visitors", Title: "Enough visits to compare", State: "now", Of: R.Proof.Sample}
	if o != nil {
		v.N = min(o.Seen, v.Of)
	}
	end := ProofStep{ID: "outcome", Title: "What it did", State: "waiting"}
	measured := o != nil && o.Weeks > 0
	switch {
	case waiting:
		v.State, v.N = "waiting", 0
	case measured:
		v.State, v.N = "done", v.Of
		v.Text = commas(o.Visits) + " since the fix."
	case v.N >= v.Of:
		v.State = "done"
		v.Text = "Enough people came."
		end.State = "now"
		end.Text = fmt.Sprintf("We compare after %d whole weeks.", R.Proof.Weeks)
	}
	if p.state == "too_few" {
		v.State = "skipped"
		v.Text = "Too few came to compare."
		end.State = "skipped"
	}
	if measured {
		x.Outcome = o
		end.State = "done"
		if p.state == "proving" {
			end.State = "now"
		}
	}
	when := fixed
	if o != nil && len(o.With) > 0 {
		when = parseAt(o.Last)
	}
	x.Text = outcomeText(p.state, o, when, len(x.With))
	if x.Text == "" {
		switch {
		case waiting:
			x.Text = waitFor(p.id)
		case v.State == "done":
			x.Text = "Too early to tell. " + end.Text
		default:
			x.Text = fmt.Sprintf("Too early to tell: %d of the %d visits it takes so far.", v.N, v.Of)
		}
	}
	if measured {
		end.Text = x.Text
	}
	x.Steps = append(x.Steps, v, end)
	return x
}

func waitFor(id string) string {
	c := en.Issues[id]
	return c.Wait
}

// removedTo says where a page that is gone leads: "" when it still opens
func removedTo(l Looked) string {
	f := l.Browser
	if f == nil {
		return ""
	}
	if f.Status == 404 || f.Status == 410 {
		return "gone"
	}
	if u, err := url.Parse(f.URL); err == nil && f.OK() && cleanPath(u.Path) != cleanPath(l.Path) {
		return cleanPath(u.Path)
	}
	return ""
}
