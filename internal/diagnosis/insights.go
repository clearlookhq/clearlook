package diagnosis

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/sources"
)

/* ─────────────────────────────────────────────────────────
 * WHAT ONLY THE SITE'S OWN VISITORS CAN SHOW (P1 to P13)
 *   P1  pressed, and nothing happened      P8  waits, by country
 *   P2  searched by name only              P9  down when people came
 *   P3  shown on Google, rarely clicked    P10 dead addresses people reach
 *   P4  Google knows it and leaves it out  P11 sources that bring doers
 *   P5  AI reads, and sends nobody         P12 phones fail where desktops don't
 *   P6  the page people land on loses them P13 replays to watch
 *   P7  errors on the way to the goal
 *
 *   Each is two counts that can be drawn, over the last 28 days, and
 *   each has a floor: below it nothing is said. They say what happened,
 *   never why, unless it was seen.
 * ───────────────────────────────────────────────────────── */

// Insight is one thing real visitors showed
type Insight struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Text  string `json:"text"`
	// the picture: A of B (of), or A beside B (beside)
	Shape string  `json:"shape"`
	A     float64 `json:"a"`
	B     float64 `json:"b"`
	AName string  `json:"a_name"`
	BName string  `json:"b_name"`
	Unit  string  `json:"unit,omitempty"` // s | % ; none = a count
	Page  string  `json:"page,omitempty"`
	Go    string  `json:"go,omitempty"` // where in Clearlook to look: replays, heatmaps, errors, search, uptime, web
	GoTo  string  `json:"go_to,omitempty"`
	// Replays are up to three recorded visits that show it
	Replays []string `json:"replays,omitempty"`
	Issue   string   `json:"issue,omitempty"` // the finding it puts a number on
	weight  float64
}

// Lived is what is read from the stores for the insights
type Lived struct {
	Pressed []Pressed
	Waits   []Wait
	Gone    []Gone
	Device  map[string]Counted // visits and the ones that converted, by kind of device
	Was     map[int]float64    // visits in an ordinary hour, by hour of the week (Sunday 00:00 UTC = 0)
	Broke   []Broke
	Reads   int      // times AI crawlers read the site
	Read    string   // the page they read most
	Lost    []string // recorded visits that opened four pages or more and left with nothing done
	LostN   int      // how many such visits there were, recorded or not
}

type Counted struct{ Visits, Converted int }

// Pressed is something people pressed that did nothing
type Pressed struct {
	Page, El string
	Visits   int
	Left     int // of those, the ones that opened nothing after it
	Replays  []string
}

// Wait is how long the main part of a page takes in one country, on one system
type Wait struct {
	Country, OS string
	Loads       int
	LCP         float64
}

// Gone is an address that opens nothing, and who arrives at it
type Gone struct {
	Path, From string
	Visits     int
	FromN      int
}

// Broke is how many visits hit an error on a page that matters, in one browser
type Broke struct {
	Page, Browser string
	Visits, Hit   int
	Replays       []string
}

var goalPage = regexp.MustCompile(`(?i)/(contact|signup|sign-up|register|checkout|cart|book|booking|order|donate|demo|quote|apply|subscribe|pricing)([-/.]|$)`)

// ReadLived asks the event store. What fails is left out: an insight is extra, never a reason to stop
func ReadLived(ctx context.Context, db, meta *sql.DB, project int64, host string, goals []Goal, gone []string, now time.Time) *Lived {
	l := &Lived{Device: map[string]Counted{}, Was: map[int]float64{}}
	if db == nil {
		return l
	}
	pid, to := uint64(project), now.UTC()
	from := to.AddDate(0, 0, -28)
	each := func(q string, args []any, f func(*sql.Rows) error) {
		rows, err := db.QueryContext(ctx, q, args...)
		if err != nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			if f(rows) != nil {
				return
			}
		}
	}
	list := func(v any) (out []string) {
		xs, _ := v.([]any)
		for _, x := range xs {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	recorded := `SELECT DISTINCT session_id FROM replay_chunks WHERE project_id = ?`
	el := `coalesce(json_extract_string(properties, '$."$el"'), '')`
	// P1: the press, and whether that visit opened another page afterwards
	each(`WITH d AS (SELECT session_id, `+pathSQL+` AS page, `+el+` AS el, max(timestamp) AS at FROM events WHERE project_id = ? AND environment = 'production' AND NOT is_bot AND event = 'dead_click' AND `+onHost("host", host)+` AND pathname <> '' AND session_id <> '' AND timestamp >= ? AND timestamp < ? GROUP BY 1, 2, 3),
		n AS (SELECT session_id, max(timestamp) AS last FROM events WHERE project_id = ? AND environment = 'production' AND event = '$pageview' AND timestamp >= ? AND timestamp < ? GROUP BY 1)
		SELECT d.page, d.el, count(*), count(*) FILTER (WHERE n.last IS NULL OR n.last <= d.at), list_slice(list(d.session_id ORDER BY d.at DESC) FILTER (WHERE d.session_id IN (`+recorded+`)), 1, 3)
		FROM d LEFT JOIN n USING (session_id) WHERE d.el <> '' GROUP BY 1, 2 ORDER BY 3 DESC, 1, 2 LIMIT 5`, []any{pid, from, to, pid, from, to, pid}, func(r *sql.Rows) error {
		var p Pressed
		var rec any
		err := r.Scan(&p.Page, &p.El, &p.Visits, &p.Left, &rec)
		p.Replays = list(rec)
		l.Pressed = append(l.Pressed, p)
		return err
	})
	// P8
	each(`SELECT country_code, os, count(*) AS n, quantile_cont(TRY_CAST(json_extract_string(properties, '$."$lcp"') AS DOUBLE), 0.75) AS lcp FROM events
		WHERE project_id = ? AND environment = 'production' AND NOT is_bot AND event = '$web_vitals' AND `+onHost("host", host)+` AND country_code <> '' AND timestamp >= ? AND timestamp < ? GROUP BY 1, 2 HAVING n >= 30 AND lcp IS NOT NULL ORDER BY n DESC LIMIT 40`, []any{pid, from, to}, func(r *sql.Rows) error {
		var w Wait
		err := r.Scan(&w.Country, &w.OS, &w.Loads, &w.LCP)
		l.Waits = append(l.Waits, w)
		return err
	})
	sess, goalArgs := sessions(goals, host)
	in := append(append([]any{}, goalArgs...), pid, from, to)
	// P12
	each(`WITH s AS (`+sess+`) SELECT dev, count(*), count(*) FILTER (WHERE conv) FROM s GROUP BY 1`, in, func(r *sql.Rows) error {
		var dev string
		var c Counted
		err := r.Scan(&dev, &c.Visits, &c.Converted)
		l.Device[dev] = c
		return err
	})
	// P9: four weeks, so each hour of the week is the middle of about four
	each(`WITH s AS (`+sess+`) SELECT CAST(dayofweek(began) * 24 + hour(began) AS INTEGER), count(*) / 4.0 FROM s GROUP BY 1`, in, func(r *sql.Rows) error {
		var h int
		var n float64
		err := r.Scan(&h, &n)
		l.Was[h] = n
		return err
	})
	// P13
	each(`WITH s AS (`+sess+`), q AS (SELECT session_id, began FROM s WHERE pv >= 4 AND NOT conv) SELECT (SELECT count(*) FROM q), list_slice(list(session_id ORDER BY began DESC), 1, 3) FROM q WHERE session_id IN (`+recorded+`)`, append(append([]any{}, in...), pid), func(r *sql.Rows) error {
		var rec any
		err := r.Scan(&l.LostN, &rec)
		l.Lost = list(rec)
		return err
	})
	// P7: only the pages on the way to something
	each(`WITH p AS (SELECT DISTINCT session_id, `+pathSQL+` AS page, browser FROM events WHERE project_id = ? AND environment = 'production' AND NOT is_bot AND event = '$pageview' AND `+onHost("host", host)+` AND session_id <> '' AND timestamp >= ? AND timestamp < ?),
		x AS (SELECT DISTINCT e.session_id, (SELECT arg_max(`+pathSQL+`, v.timestamp) FROM events v WHERE v.project_id = ? AND v.session_id = e.session_id AND v.event = '$pageview' AND v.timestamp <= e.timestamp) AS page FROM error_events e WHERE e.project_id = ? AND e.environment = 'production' AND e.session_id <> '' AND e.timestamp >= ? AND e.timestamp < ?)
		SELECT p.page, p.browser, count(*) AS n, count(x.session_id) AS hit, list_slice(list(p.session_id) FILTER (WHERE x.session_id IS NOT NULL AND p.session_id IN (`+recorded+`)), 1, 3)
		FROM p LEFT JOIN x ON x.session_id = p.session_id AND x.page = p.page GROUP BY 1, 2 HAVING hit >= 5 ORDER BY hit DESC LIMIT 40`, []any{pid, from, to, pid, pid, from, to, pid}, func(r *sql.Rows) error {
		var b Broke
		var rec any
		err := r.Scan(&b.Page, &b.Browser, &b.Visits, &b.Hit, &rec)
		b.Replays = list(rec)
		if goalPage.MatchString(b.Page) {
			l.Broke = append(l.Broke, b)
		}
		return err
	})
	// P10: the addresses our check found closed, and who still arrives there
	for _, p := range gone[:min(len(gone), 10)] {
		g := Gone{Path: p}
		each(`WITH s AS (`+sess+`) SELECT src, count(*) FROM s WHERE landing = ? GROUP BY 1 ORDER BY 2 DESC`, append(append([]any{}, in...), p), func(r *sql.Rows) error {
			var src sql.NullString
			var n int
			err := r.Scan(&src, &n)
			if g.Visits += n; g.From == "" && src.String != "" && src.String != "Direct" {
				g.From, g.FromN = src.String, n
			}
			return err
		})
		if g.Visits > 0 {
			l.Gone = append(l.Gone, g)
		}
	}
	if meta != nil { // P5
		day := from.Format("2006-01-02")
		meta.QueryRowContext(ctx, `SELECT coalesce(sum(verified), 0) FROM ai_reads WHERE project_id = ? AND day > ?`, project, day).Scan(&l.Reads)
		meta.QueryRowContext(ctx, `SELECT path FROM ai_reads WHERE project_id = ? AND day > ? AND verified > 0 GROUP BY path ORDER BY sum(verified) DESC, path LIMIT 1`, project, day).Scan(&l.Read)
	}
	return l
}

/* ── what they say ── */

var _ = sources.SQL // sessions() names where a visit came from with it

func (d *diag) insights() {
	in, v := d.in, d.in.Visits
	l := in.Lived
	if d.in.Outside || v == nil || l == nil || v.Visits < 50 {
		return
	}
	var out []Insight
	add := func(i Insight, weight float64) {
		i.weight = weight
		i.Text = capital(i.Text)
		out = append(out, i)
	}
	has := func(ids ...string) string {
		for _, id := range ids {
			for _, i := range d.issues {
				if i.ID == id {
					return id
				}
			}
		}
		return ""
	}
	n := func(x int) string { return commas(x) }

	for _, p := range l.Pressed {
		if p.Visits < 10 || float64(p.Visits) < 0.01*float64(v.Visits) {
			continue
		}
		what := pressedName(p.El)
		add(Insight{ID: "P1", Title: fmt.Sprintf("%s visits pressed %s, and nothing happened", n(p.Visits), what), Text: fmt.Sprintf("On %s. After it, %s of them opened nothing else.", pageName(p.Page), n(p.Left)), Shape: "of", A: float64(p.Left), B: float64(p.Visits), AName: "opened nothing else", BName: "pressed it", Page: p.Page, Go: "heatmaps", GoTo: "?path=" + url.QueryEscape(p.Page), Replays: p.Replays, Issue: has("W1", "W14", "G1")}, float64(p.Left))
		break
	}

	if g := in.Google; g.ok() {
		if named, other, best := byName(g.Queries, in.Host, d.siteName()); named+other >= 100 && other < 0.05*(named+other) {
			text := fmt.Sprintf("Of %s showings on Google, %s were for something else.", n(int(named+other)), n(int(other)))
			if best != "" {
				text += " The most common was “" + clip(best, 50) + "”."
			}
			add(Insight{ID: "P2", Title: "People find you by name, and hardly ever by what you do", Text: text, Shape: "beside", A: named, B: other, AName: "Your name", BName: "What you do", Go: "search", Issue: has("W16", "C1", "W41")}, other+20)
		}
		worst, seen := "", 0.0
		for p, r := range g.Now.Pages {
			if r.Impressions >= 500 && r.Position <= 12 && r.Clicks < 0.01*r.Impressions && r.Impressions > seen {
				worst, seen = p, r.Impressions
			}
		}
		if worst != "" {
			r := g.Now.Pages[worst]
			text := fmt.Sprintf("On average it is number %.0f in the results.", r.Position)
			if pg := d.look[worst]; pg != nil && pg.Page != nil && pg.Page.Title != "" {
				text += " Its title is “" + clip(pg.Page.Title, 70) + "”."
			}
			add(Insight{ID: "P3", Title: fmt.Sprintf("%s was shown %s times and clicked %s", capital(pageName(worst)), n(int(r.Impressions)), n(int(r.Clicks))), Text: text, Shape: "of", A: r.Clicks, B: r.Impressions, AName: "clicked", BName: "shown", Page: worst, Go: "search", Issue: has("C1", "C2")}, r.Impressions/50)
		}
		var out4 []string
		for p, x := range g.Inspections {
			if s := strings.ToLower(x.CoverageState); strings.Contains(s, "currently not indexed") {
				out4 = append(out4, p)
			}
		}
		if len(out4) > 0 {
			sort.Strings(out4)
			p := out4[0]
			read := strings.HasPrefix(strings.ToLower(g.Inspections[p].CoverageState), "crawled")
			text := "Google has seen its address and not read it yet."
			if read {
				text = "Google read it and chose to leave it out. That is most often a page with little of its own to say, or one like another."
			}
			add(Insight{ID: "P4", Title: fmt.Sprintf("Google knows %s and doesn't list %s", pagesText(out4), map[bool]string{true: "it", false: "them"}[len(out4) == 1]), Text: text, Shape: "of", A: float64(len(out4)), B: float64(len(g.Inspections)), AName: "left out", BName: "pages we asked Google about", Page: p, Go: "search", Issue: has("A9", "W42", "W41", "C4")}, 40)
		}
	}

	if l.Reads >= 20 && v.AI == 0 {
		add(Insight{ID: "P5", Title: "AI reads you, and sends nobody yet", Text: fmt.Sprintf("Their crawlers read your pages %s times, most of all %s. We saw no visit come from an assistant. Some of them hide where a visit comes from.", n(l.Reads), pageName(l.Read)), Shape: "beside", A: float64(l.Reads), B: 0, AName: "Times read", BName: "Visits sent", Page: l.Read, Go: "web"}, 15)
	}

	for _, p := range v.Pages {
		all := Leave{}
		for _, x := range p.Leave {
			all.Measured += x.Measured
			all.Quick += x.Quick
		}
		if p.Visits >= 100 && float64(p.Visits) >= 0.15*float64(v.Visits) && all.Measured >= 100 && all.Share() >= 0.6 {
			text := fmt.Sprintf("They left within %d seconds.", R.LeaveSeconds)
			if l := d.look[p.Path]; l != nil && l.Page != nil && l.Page.Shape != nil && p.Path != "/" {
				on := false
				for _, a := range l.Page.Shape.Acts {
					on = on || a.In != "nav" && a.In != "footer" && a.In != "header" && (contactRe.MatchString(a.Text) || signupRe.MatchString(a.Text) || workRe.MatchString(a.Text) || a.Button && a.Href != "")
				}
				if !on {
					text += " Outside its menu we saw no link to a next step."
				}
			}
			add(Insight{ID: "P6", Title: fmt.Sprintf("%s loses %s of the people who land there", capital(pageName(p.Path)), percent(all.Share())), Text: text, Shape: "of", A: float64(all.Quick), B: float64(all.Measured), AName: "left at once", BName: "landed there", Page: p.Path, Go: "web", Issue: has("G1", "W3")}, float64(all.Quick))
			break
		}
	}

	for _, b := range l.Broke {
		if b.Hit < 10 || float64(b.Hit) < 0.1*float64(b.Visits) {
			continue
		}
		where := ""
		if b.Browser != "" {
			where = " in " + b.Browser
		}
		add(Insight{ID: "P7", Title: fmt.Sprintf("An error stands on the way: %s%s", pageName(b.Page), where), Text: fmt.Sprintf("%s of %s visits there hit one. Not every error stops a person.", n(b.Hit), n(b.Visits)), Shape: "of", A: float64(b.Hit), B: float64(b.Visits), AName: "hit an error", BName: "opened it", Page: b.Page, Go: "errors", Replays: b.Replays, Issue: has("G2")}, 2*float64(b.Hit))
		break
	}

	if len(l.Waits) > 1 {
		var slow, fast *Wait
		for i := range l.Waits {
			w := &l.Waits[i]
			if slow == nil || w.LCP > slow.LCP {
				slow = w
			}
			if fast == nil || w.LCP < fast.LCP {
				fast = w
			}
		}
		if slow.LCP > R.Speed.LCP.Good && slow.LCP >= 1.5*fast.LCP {
			name := func(w *Wait) string { return placeName(w.Country) + pre(", ", w.OS) }
			add(Insight{ID: "P8", Title: fmt.Sprintf("1 in 4 visits from %s wait %.1f seconds or more", placeName(slow.Country), slow.LCP/1000), Text: fmt.Sprintf("That is for the main part of a page to show%s, over %s page loads. From %s it is %.1f.", pre(", on ", slow.OS), n(slow.Loads), placeName(fast.Country), fast.LCP/1000), Shape: "beside", A: slow.LCP / 1000, B: fast.LCP / 1000, AName: name(slow), BName: name(fast), Unit: "s", Go: "web", Issue: has("B1", "B2", "W54")}, float64(slow.Loads)/4)
		}
	}

	var worst Outage
	missed := 0.0
	for _, o := range in.Outages {
		end := o.End
		if end.IsZero() {
			end = in.Now
		}
		m := 0.0
		for t := o.Start.UTC(); t.Before(end); {
			next := t.Truncate(time.Hour).Add(time.Hour)
			if next.After(end) {
				next = end.UTC()
			}
			m += l.Was[int(t.Weekday())*24+t.Hour()] * next.Sub(t).Hours()
			t = next
		}
		if m > missed {
			worst, missed = o, m
		}
	}
	if missed >= 5 {
		end := worst.End
		if end.IsZero() {
			end = in.Now
		}
		mins := int(end.Sub(worst.Start).Minutes())
		long := fmt.Sprintf("%d minutes", mins)
		if mins >= 120 {
			long = fmt.Sprintf("%d hours", mins/60)
		}
		add(Insight{ID: "P9", Title: fmt.Sprintf("Your site was down for %s on %s", long, worst.Start.UTC().Format("Monday 2 January")), Text: fmt.Sprintf("About %s visits come in that stretch of an ordinary week.", n(int(missed+0.5))), Shape: "of", A: missed, B: max(missed, float64(v.Visits)/4), AName: "visits it would have met", BName: "in an ordinary week", Go: "uptime", Issue: has("A8")}, missed)
	}

	sort.SliceStable(l.Gone, func(a, b int) bool { return l.Gone[a].Visits > l.Gone[b].Visits })
	if len(l.Gone) > 0 && l.Gone[0].Visits >= 5 {
		g := l.Gone[0]
		i := Insight{ID: "P10", Title: fmt.Sprintf("%s visits started at %s, which opens nothing", n(g.Visits), g.Path), Text: "Send that address on to the page they were after.", Shape: "of", A: float64(g.FromN), B: float64(g.Visits), AName: "other", BName: "arrived there", Page: g.Path, Go: "web", Issue: has("A3")}
		if g.From != "" {
			i.AName = "from " + g.From
			i.Text = fmt.Sprintf("%s of them came from %s. Send that address on to the page they were after.", n(g.FromN), g.From)
		} else {
			i.Shape, i.A, i.AName = "of", i.B, "arrived there"
		}
		add(i, 3*float64(g.Visits))
	}

	if v.Converted >= 15 {
		var best *Channel
		lift := 0.0
		for i := range v.Channels {
			c := &v.Channels[i]
			if c.Visits < 20 || c.Converted < 5 || c.Name == "Direct" {
				continue
			}
			x := float64(c.Converted) / float64(v.Converted) / (float64(c.Visits) / float64(v.Visits))
			if x >= 1.8 && x > lift {
				best, lift = c, x
			}
		}
		if best != nil {
			a, b := float64(best.Visits)/float64(v.Visits), float64(best.Converted)/float64(v.Converted)
			add(Insight{ID: "P11", Title: fmt.Sprintf("Visits from %s act %.1f times as often as the average", best.Name, lift), Text: fmt.Sprintf("It brings %s of your visits, and %s of those who went on to do something.", percent(a), percent(b)), Shape: "beside", A: 100 * b, B: 100 * a, AName: "Of those who acted", BName: "Of all visits", Unit: "%", Go: "web"}, float64(best.Converted)*2)
		}
	}

	if p, c := l.Device["mobile"], l.Device["desktop"]; p.Visits >= 100 && c.Visits >= 50 && c.Converted >= 5 {
		rate := float64(c.Converted) / float64(c.Visits)
		// on phones we would have met this many at the desktop's rate; under five, chance explains it
		if would := rate * float64(p.Visits); would >= 8 && float64(p.Converted) < would/3 {
			text := fmt.Sprintf("On computers %s of %s did. At that rate phones would have brought about %s.", n(c.Converted), n(c.Visits), n(int(would)))
			add(Insight{ID: "P12", Title: fmt.Sprintf("On phones, %s of %s visits did what the site is for", n(p.Converted), n(p.Visits)), Text: text, Shape: "beside", A: 100 * float64(p.Converted) / float64(p.Visits), B: 100 * rate, AName: "Phones", BName: "Computers", Unit: "%", Go: "replays", GoTo: "?device=mobile", Issue: has("D2", "B2")}, would-float64(p.Converted))
		}
	}

	if len(l.Lost) > 0 && l.LostN >= 10 {
		add(Insight{ID: "P13", Title: fmt.Sprintf("Watch %s that looked hard and left", map[bool]string{true: "a visit", false: fmt.Sprintf("%d visits", len(l.Lost))}[len(l.Lost) == 1]), Text: fmt.Sprintf("%s visits opened four pages or more and did nothing the site is for.", n(l.LostN)), Shape: "of", A: float64(l.LostN), B: float64(v.Visits), AName: "looked and left", BName: "all visits", Go: "replays", Replays: l.Lost}, 10)
	}

	sort.SliceStable(out, func(a, b int) bool { return out[a].weight > out[b].weight })
	d.r.Insights = out
}

// pressedName says what was pressed, from its selector: its own id where it has one
func pressedName(sel string) string {
	if m := regexp.MustCompile(`(?:data-testid="([^"]+)"|#([\w-]+))[^#]*$`).FindStringSubmatch(sel); m != nil {
		if id := strings.TrimSpace(regexp.MustCompile(`[-_]+`).ReplaceAllString(m[1]+m[2], " ")); id != "" && !regexp.MustCompile(`\d{3,}|^(root|app|main|radix.*)$`).MatchString(id) {
			return "“" + clip(id, 40) + "”"
		}
	}
	m := regexp.MustCompile(`([a-z][a-z0-9-]*)(?:[.:\[][^ >]*)?$`).FindStringSubmatch(sel)
	if m != nil {
		if w := map[string]string{"button": "a button", "a": "a link", "img": "a picture", "video": "a film", "svg": "an icon", "path": "an icon", "label": "a label", "li": "an item in a list", "figure": "a picture", "h1": "a heading", "h2": "a heading", "h3": "a heading", "p": "some text", "span": "some text", "td": "a cell in a table", "canvas": "a drawing"}[m[1]]; w != "" {
			return w
		}
	}
	return "a part of the page"
}

func (d *diag) siteName() string {
	if h := d.look["/"]; h != nil && h.Page != nil {
		if og := h.Page.OG["og:site_name"]; og != "" {
			return og
		}
		return strings.TrimSpace(regexp.MustCompile(`\s*[|•·–—:]\s+|\s-\s`).Split(h.Page.Title, 2)[0])
	}
	return ""
}

// byName parts the searches that name the site from the ones that don't; best is the most shown of those
func byName(qs []Asking, host, name string) (named, other float64, best string) {
	squash := func(s string) string {
		return regexp.MustCompile(`[^\p{L}\p{N}]+`).ReplaceAllString(strings.ToLower(s), "")
	}
	own := squash(strings.SplitN(bare(hostOnly(strings.ToLower(host))), ".", 2)[0])
	called := squash(name)
	most := 0.0
	for _, q := range qs {
		s := squash(q.Q)
		mine := len(own) >= 3 && strings.Contains(s, own) || len(called) >= 4 && strings.Contains(s, called)
		// a person's name half typed: "ada love" for adalovelace.com
		mine = mine || len(s) >= 5 && (strings.Contains(own, s) || strings.Contains(called, s))
		if mine {
			named += q.Shown
		} else if other += q.Shown; q.Shown > most {
			best, most = q.Q, q.Shown
		}
	}
	return
}

// Asking is a search on Google, and how often the site was shown for it
type Asking struct {
	Q     string
	Shown float64
}
