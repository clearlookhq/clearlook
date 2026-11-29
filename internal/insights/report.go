package insights

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

// The written report (PRD 10.11): a dashboard as each insight this period and the period before,
// then sentences written from those numbers only. Nothing is invented; when nothing moved, it
// says so.

type ReportItem struct {
	ID         int64     `json:"id"`
	Name       string    `json:"name"`
	Kind       string    `json:"kind"`
	Now        Headline  `json:"now"`
	Before     *Headline `json:"before"`
	Change     *float64  `json:"change"`
	ChangeText string    `json:"changeText"`
	Up         *bool     `json:"up"`
}

type Takeaway struct {
	Title string `json:"title"`
	Body  string `json:"body"`
}

type Report struct {
	Title     string `json:"title"`
	Dashboard string `json:"dashboard"`
	Period    struct {
		From  string `json:"from"`
		To    string `json:"to"`
		Label string `json:"label"`
	} `json:"period"`
	Date      string       `json:"date"`
	Summary   string       `json:"summary"`
	Items     []ReportItem `json:"items"`
	Takeaways []Takeaway   `json:"takeaways"`
	Key       string       `json:"key"`
}

var periodNames = map[string]string{"today": "Today", "yesterday": "Yesterday", "7d": "Last 7 days", "30d": "Last 30 days", "90d": "Last 90 days", "mtd": "Month to date", "12mo": "Last 12 months"}

func (a *API) projectZone(ctx context.Context, projectID int64) (tz, name string) {
	tz = "UTC"
	a.DB.QueryRowContext(ctx, `SELECT timezone, name FROM projects WHERE id = ?`, projectID).Scan(&tz, &name)
	return
}

func (a *API) run(ctx context.Context, projectID int64, spec json.RawMessage) (Results, error) {
	if a.Run == nil {
		return nil, errors.New("Insights cannot be answered on this server yet.")
	}
	v, err := a.Run(ctx, projectID, spec)
	if err != nil {
		return nil, err
	}
	return toResults(v), nil
}

func ms(s string) time.Time { t, _ := time.Parse(time.RFC3339Nano, s); return t }

func gbDay(t time.Time, loc *time.Location) string { return t.In(loc).Format("2 Jan 2006") }

func capFirst(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func changeText(c float64, pts bool) string {
	sign := ""
	if c >= 0 {
		sign = "+"
	}
	if pts {
		return sign + round(c) + " pts"
	}
	if math.Abs(c) < 10 {
		return sign + strconv.FormatFloat(c, 'f', 1, 64) + "%"
	}
	return sign + round(c) + "%"
}

func (a *API) DashboardReport(ctx context.Context, projectID, dashboardID int64, preset string, at time.Time) (*Report, error) {
	tz, _ := a.projectZone(ctx, projectID)
	var name, layout string
	var dtz sql.NullString
	if a.DB.QueryRowContext(ctx, `SELECT name, layout, timezone FROM dashboards WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, projectID, dashboardID).Scan(&name, &layout, &dtz) != nil {
		return nil, errors.New("The dashboard was deleted.")
	}
	if dtz.Valid && dtz.String != "" {
		tz = dtz.String
	}
	loc := zone(tz)
	rng := RangeFor(preset, tz, at)
	length := ms(rng.To).Sub(ms(rng.From))
	prev := Range{jsISO(ms(rng.From).Add(-length)), rng.From, tz}
	var tiles []Tile
	json.Unmarshal([]byte(layout), &tiles)
	ids := []int64{}
	for _, t := range tiles {
		if t.Type == "insight" && t.InsightID != nil && len(ids) < 12 {
			ids = append(ids, *t.InsightID)
		}
	}
	type ins struct {
		id         int64
		name, kind string
		def        json.RawMessage
	}
	byID := map[int64]ins{}
	for _, id := range ids {
		var i ins
		var def string
		if a.DB.QueryRowContext(ctx, `SELECT id, name, kind, query_spec FROM insights WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, projectID, id).Scan(&i.id, &i.name, &i.kind, &def) == nil {
			i.def = json.RawMessage(def)
			byID[id] = i
		}
	}
	items := []ReportItem{}
	for _, id := range ids {
		i, ok := byID[id]
		if !ok {
			continue
		}
		// retention needs whole periods to have passed, so it keeps its own (longer) range
		own := preset
		if i.kind == "retention" {
			own = OwnPreset("retention", i.def)
		}
		r1, r0 := rng, prev
		if own != preset {
			r1 = RangeFor(own, tz, at)
			l1 := ms(r1.To).Sub(ms(r1.From))
			r0 = Range{jsISO(ms(r1.From).Add(-l1)), r1.From, tz}
		}
		ra, err := a.run(ctx, projectID, SpecFor(i.kind, i.def, r1))
		if err != nil {
			return nil, err
		}
		rb, err := a.run(ctx, projectID, SpecFor(i.kind, i.def, r0))
		if err != nil {
			return nil, err
		}
		now1 := HeadlineOf(i.kind, i.def, ra, own, at)
		before := HeadlineOf(i.kind, i.def, rb, own, at)
		it := ReportItem{ID: i.id, Name: i.name, Kind: i.kind, Now: now1, Before: &before, ChangeText: "no earlier data"}
		emptyBefore := false
		if before.Unit == "percent" {
			emptyBefore = true
			for _, v := range before.Series {
				if v > 0 {
					emptyBefore = false
				}
			}
		}
		if now1.Unit == "percent" && !emptyBefore {
			c := now1.N - before.N
			it.Change, it.ChangeText = &c, changeText(c, true)
		} else if before.N > 0 {
			c := (now1.N - before.N) / before.N * 100
			it.Change, it.ChangeText = &c, changeText(c, false)
		}
		if it.Change != nil && math.Abs(*it.Change) >= 0.5 {
			up := *it.Change > 0
			it.Up = &up
		}
		items = append(items, it)
	}

	// the words, from the numbers only
	movers := []ReportItem{}
	for _, x := range items {
		if x.Change != nil {
			movers = append(movers, x)
		}
	}
	sort.SliceStable(movers, func(i, j int) bool { return math.Abs(*movers[i].Change) > math.Abs(*movers[j].Change) })
	steady := len(movers) == 0 || math.Abs(*movers[0].Change) < 2
	said := func(x ReportItem) string {
		if x.Up == nil {
			return x.Name + " held at " + x.Now.Value + "."
		}
		verb := "fell to"
		if *x.Up {
			verb = "rose to"
		}
		return fmt.Sprintf("%s %s %s, %s on the period before.", x.Name, verb, x.Now.Value, x.ChangeText)
	}
	rep := &Report{Dashboard: name, Items: items, Takeaways: []Takeaway{}}
	if steady {
		rep.Title = name + ": a steady period."
	} else {
		l := movers[0]
		dir := "down"
		if l.Up != nil && *l.Up {
			dir = "up"
		}
		rep.Title = fmt.Sprintf("%s: %s %s %s.", name, strings.ToLower(l.Name), dir, strings.TrimLeft(l.ChangeText, "+-"))
	}
	join := func(l []ReportItem) string {
		out := []string{}
		for i, x := range l {
			if i < 3 {
				out = append(out, said(x))
			}
		}
		return strings.Join(out, " ")
	}
	if len(items) == 0 {
		rep.Summary = "This dashboard has no saved insights yet."
	} else if rep.Summary = join(movers); rep.Summary == "" {
		rep.Summary = join(items)
	}
	for i, x := range items {
		if i >= 4 {
			break
		}
		rep.Takeaways = append(rep.Takeaways, takeaway(x))
	}
	var fall *ReportItem
	for i := range movers {
		if movers[i].Up != nil && !*movers[i].Up {
			fall = &movers[i]
			break
		}
	}
	switch {
	case len(items) == 0:
		rep.Key = "Add saved insights to this dashboard to see a report."
	case steady:
		rep.Key = "Nothing moved by more than two percent against the period before."
	default:
		rep.Key = said(movers[0])
		if fall != nil && fall.ID != movers[0].ID {
			rep.Key += fmt.Sprintf(" Watch %s: %s.", strings.ToLower(fall.Name), fall.ChangeText)
		}
	}
	pn, ok := periodNames[preset]
	if !ok {
		pn = "Custom"
	}
	rep.Period.From, rep.Period.To = rng.From, rng.To
	rep.Period.Label = fmt.Sprintf("%s, %s to %s", pn, gbDay(ms(rng.From), loc), gbDay(ms(rng.To).Add(-time.Millisecond), loc))
	rep.Date = gbDay(at, loc)
	return rep, nil
}

func takeaway(x ReportItem) Takeaway {
	tail := func() string {
		if x.Change == nil {
			return ""
		}
		return " " + x.ChangeText + " on the period before."
	}
	if x.Kind == "funnels" && len(x.Now.Steps) > 1 {
		worst, loss := 1, 0.0
		for k := 1; k < len(x.Now.Steps); k++ {
			p := x.Now.Steps[k-1].N
			l := 0.0
			if p != 0 {
				l = 100 - 100*x.Now.Steps[k].N/p
			}
			if l > loss {
				loss, worst = l, k
			}
		}
		st := x.Now.Steps
		return Takeaway{x.Name + ": " + x.Now.Value + " get through.", fmt.Sprintf("%s started and %s finished. Most are lost before %s: %s%% of those at %s stop there.",
			commas(st[0].N), commas(st[len(st)-1].N), st[worst].Name, round(loss), st[worst-1].Name)}
	}
	if x.Kind == "retention" {
		var pos []float64
		for _, v := range x.Now.Series {
			if v > 0 {
				pos = append(pos, v)
			}
		}
		b := capFirst(x.Now.Label) + "."
		if len(pos) > 1 {
			b += " By the last full period it is " + round(pos[len(pos)-1]) + "%."
		}
		if x.Change != nil {
			b += " That is " + x.ChangeText + " on the period before."
		}
		return Takeaway{x.Name + ": " + x.Now.Value + " come back.", b}
	}
	sr := x.Now.Series
	b := capFirst(x.Now.Label) + "."
	if len(sr) > 1 {
		peak, sum := sr[0], 0.0
		for _, v := range sr {
			peak = math.Max(peak, v)
			sum += v
		}
		b += fmt.Sprintf(" On a typical day %s, at the peak %s.", commas(math.Round(sum/float64(len(sr)))), commas(math.Round(peak)))
	}
	return Takeaway{x.Name + ": " + x.Now.Value + ".", b + tail()}
}

func (a *API) report(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("range")
	if p == "" {
		p = "7d"
	}
	rep, err := a.DashboardReport(r.Context(), pid(r), num(r, "did"), p, time.Now())
	if err != nil {
		send(w, 404, problem("report_failed", err.Error()))
		return
	}
	send(w, 200, rep)
}

/* ── what gets sent ── */

type item struct {
	Name, Kind, Value, Label string
	Series                   []float64
	Deleted                  bool
}

type built struct {
	Title, Project, When, Link, Summary string
	Items                               []item
	SVG                                 []byte
}

func longDay(t time.Time, loc *time.Location) string {
	return t.In(loc).Format("Monday, 2 January 2006")
}

func (a *API) buildReport(ctx context.Context, projectID int64, targetType string, targetID int64) (*built, error) {
	tz, project := a.projectZone(ctx, projectID)
	loc := zone(tz)
	at := time.Now()
	base := strings.TrimSuffix(a.BaseURL, "/")
	if targetType == "dashboard" {
		var filters string
		if a.DB.QueryRowContext(ctx, `SELECT filters FROM dashboards WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, projectID, targetID).Scan(&filters) != nil {
			return nil, errors.New("The dashboard was deleted.")
		}
		var f struct{ Preset string }
		json.Unmarshal([]byte(filters), &f)
		if f.Preset == "" {
			f.Preset = "7d"
		}
		rep, err := a.DashboardReport(ctx, projectID, targetID, f.Preset, at)
		if err != nil {
			return nil, err
		}
		b := &built{Title: rep.Title, Project: project, When: longDay(at, loc), Link: fmt.Sprintf("%s/p/%d/dashboards/%d/report", base, projectID, targetID), Summary: rep.Summary}
		for _, x := range rep.Items {
			l := x.Now.Label
			if x.Change != nil {
				l += ", " + x.ChangeText + " on the period before"
			}
			b.Items = append(b.Items, item{Name: x.Name, Kind: x.Kind, Value: x.Now.Value, Label: l, Series: x.Now.Series})
		}
		b.SVG = reportSVG(rep)
		return b, nil
	}
	var name, kind, def string
	if a.DB.QueryRowContext(ctx, `SELECT name, kind, query_spec FROM insights WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, projectID, targetID).Scan(&name, &kind, &def) != nil {
		return nil, errors.New("The insight was deleted.")
	}
	q := ""
	if kind != "trends" {
		q = "kind=" + kind + "&"
	}
	b := &built{Title: name, Project: project, When: longDay(at, loc), Link: fmt.Sprintf("%s/p/%d/insights?%sinsight=%d", base, projectID, q, targetID)}
	own := OwnPreset(kind, json.RawMessage(def))
	res, err := a.run(ctx, projectID, SpecFor(kind, json.RawMessage(def), RangeFor(own, tz, at)))
	if err != nil {
		return nil, err
	}
	h := HeadlineOf(kind, json.RawMessage(def), res, "", at)
	b.Items = []item{{Name: name, Kind: kind, Value: h.Value, Label: h.Label, Series: h.Series}}
	b.SVG = cardsSVG(b.Title, project+" · "+b.When, b.Items)
	return b, nil
}

// preview: what a report would look like (drawn as SVG; the UI shows it in an <img>)
func (a *API) preview(w http.ResponseWriter, r *http.Request) {
	tt := "dashboard"
	if r.URL.Query().Get("target_type") == "insight" {
		tt = "insight"
	}
	id, _ := strconv.ParseInt(r.URL.Query().Get("target_id"), 10, 64)
	b, err := a.buildReport(r.Context(), pid(r), tt, id)
	if err != nil {
		send(w, 404, problem("preview_failed", err.Error()))
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.Write(b.SVG)
}

/* ── drawings ── */

var esc = html.EscapeString

const fontStack = `font-family="Figtree, Inter, Helvetica, Arial, sans-serif"`

func f1(v float64) string { return strconv.FormatFloat(v, 'f', 1, 64) }

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n-2]) + "…"
	}
	return s
}

// cardsSVG: one white card per insight, two to a row
func cardsSVG(title, sub string, items []item) []byte {
	const W, pad, gap, ch = 1200.0, 48.0, 16.0, 196.0
	cw := (W - pad*2 - gap) / 2
	rows := float64((len(items) + 1) / 2)
	H := 150 + rows*(ch+gap) + pad - gap
	ink, soft, faint, accent := "#1d2433", "#6b7385", "#9aa1b0", "#2f6fe4"
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" %s><rect width="%.0f" height="%.0f" fill="#f3f4f7"/>`, W, H, W, H, fontStack, W, H)
	fmt.Fprintf(&b, `<text x="%.0f" y="78" font-size="30" font-weight="600" fill="%s">%s</text><text x="%.0f" y="110" font-size="16" fill="%s">%s</text>`, pad, ink, esc(title), pad, faint, esc(sub))
	for i, it := range items {
		x := pad + float64(i%2)*(cw+gap)
		y := 150 + float64(i/2)*(ch+gap)
		chart := ""
		sr := it.Series
		if !it.Deleted && len(sr) > 1 {
			cx, cy, w, h := x+24, y+118, cw-48, 54.0
			max := 1.0
			for _, v := range sr {
				max = math.Max(max, v)
			}
			if it.Kind == "funnels" {
				bw := (w - float64(len(sr)-1)*8) / float64(len(sr))
				for k, v := range sr {
					chart += fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="4" fill="%s" opacity="%s"/>`, f1(cx+float64(k)*(bw+8)), f1(cy+h-h*v/max), f1(bw), f1(math.Max(2, h*v/max)), accent, f1(1-float64(k)*0.12))
				}
			} else {
				pts := []string{}
				for k, v := range sr {
					pts = append(pts, f1(cx+w*float64(k)/float64(len(sr)-1))+","+f1(cy+h-h*v/max))
				}
				p := strings.Join(pts, " ")
				chart = fmt.Sprintf(`<polygon points="%s,%s %s %s,%s" fill="%s" opacity="0.08"/><polyline points="%s" fill="none" stroke="%s" stroke-width="2.5" stroke-linejoin="round" stroke-linecap="round"/>`, f1(cx), f1(cy+h), p, f1(cx+w), f1(cy+h), accent, p, accent)
			}
		}
		lc := soft
		if it.Deleted {
			lc = "#c2410c"
		}
		fmt.Fprintf(&b, `<g><rect x="%s" y="%s" width="%s" height="%.0f" rx="14" fill="#ffffff" stroke="#e3e6ec"/><text x="%s" y="%s" font-size="17" font-weight="600" fill="%s">%s</text><text x="%s" y="%s" font-size="34" font-weight="600" fill="%s">%s</text><text x="%s" y="%s" font-size="14" fill="%s">%s</text>%s</g>`,
			f1(x), f1(y), f1(cw), ch, f1(x+24), f1(y+36), ink, esc(it.Name), f1(x+24), f1(y+80), ink, esc(it.Value), f1(x+24), f1(y+104), lc, esc(clip(it.Label, 64)), chart)
	}
	b.WriteString(`</svg>`)
	return []byte(b.String())
}

func wrap(text string, max int) []string {
	out := []string{}
	line := ""
	for _, w := range strings.Fields(text) {
		if len([]rune(strings.TrimSpace(line+" "+w))) > max {
			out = append(out, strings.TrimSpace(line))
			line = w
		} else {
			line += " " + w
		}
	}
	if strings.TrimSpace(line) != "" {
		out = append(out, strings.TrimSpace(line))
	}
	return out
}

// reportSVG: the report page's layout as a picture
func reportSVG(rep *Report) []byte {
	const W, P = 1200.0, 72.0
	ink, soft, faint, line, band := "#1d2433", "#5b6372", "#8a91a0", "#e3e6ec", "#eef0f4"
	title, summary := wrap(rep.Title, 50), wrap(rep.Summary, 96)
	parts := []string{}
	add := func(f string, a ...any) { parts = append(parts, fmt.Sprintf(f, a...)) }
	y := 64.0
	pill := float64(len(rep.Date))*7.6 + 18
	add(`<rect x="%.0f" y="%.0f" width="%s" height="26" rx="6" fill="%s"/><text x="%.0f" y="%.0f" font-size="13" fill="%s">%s</text><text x="%s" y="%.0f" font-size="14" fill="%s">%s</text>`,
		P, y, f1(pill), band, P+9, y+18, soft, esc(rep.Date), f1(P+pill+12), y+18, faint, esc(rep.Period.Label))
	y += 26 + 52
	for i, t := range title {
		add(`<text x="%.0f" y="%.0f" font-size="34" font-weight="600" fill="%s">%s</text>`, P, y+float64(i)*42, ink, esc(t))
	}
	y += float64(len(title)-1)*42 + 36
	for i, t := range summary {
		add(`<text x="%.0f" y="%.0f" font-size="18" fill="%s">%s</text>`, P, y+float64(i)*28, soft, esc(t))
	}
	y += float64(len(summary)-1)*28 + 40
	cw := W - P*2
	change := func(x ReportItem) string {
		if x.Change == nil {
			return "No earlier data"
		}
		if x.Up == nil {
			return "Same as the period before"
		}
		return x.ChangeText + " vs the period before"
	}
	col := func(x ReportItem) string {
		if x.Up == nil {
			return faint
		}
		if *x.Up {
			return "#1f8a4c"
		}
		return "#c43d3d"
	}
	stats := rep.Items
	if len(stats) > 3 {
		stats = stats[:3]
	}
	if len(stats) > 0 {
		g := 3.0
		sw := (cw - 6 - g*float64(len(stats)-1)) / float64(len(stats))
		add(`<rect x="%.0f" y="%.0f" width="%.0f" height="132" rx="12" fill="%s"/>`, P, y, cw, band)
		for i, x := range stats {
			sx := P + 3 + float64(i)*(sw+g)
			add(`<rect x="%s" y="%.0f" width="%s" height="126" rx="9" fill="#fff" stroke="%s"/>`, f1(sx), y+3, f1(sw), line)
			n := x.Name
			if len([]rune(n)) > 34 {
				n = string([]rune(n)[:33]) + "…"
			}
			add(`<text x="%s" y="%.0f" font-size="14" fill="%s">%s</text>`, f1(sx+18), y+32, faint, esc(n))
			add(`<text x="%s" y="%.0f" font-size="32" font-weight="500" fill="%s">%s</text>`, f1(sx+18), y+76, ink, esc(x.Now.Value))
			add(`<text x="%s" y="%.0f" font-size="14" fill="%s">%s</text>`, f1(sx+18), y+108, col(x), esc(change(x)))
		}
		y += 132 + 48
	}
	add(`<text x="%.0f" y="%.0f" font-size="16" fill="%s">Every insight</text>`, P, y, ink)
	y += 16
	rowsH := 44 + float64(len(rep.Items))*50
	add(`<rect x="%.0f" y="%.0f" width="%.0f" height="%.0f" rx="12" fill="%s"/><rect x="%.0f" y="%.0f" width="%.0f" height="%.0f" rx="8" fill="#fff" stroke="%s"/>`, P, y, cw, rowsH+3, band, P+3, y+44, cw-6, rowsH-44, line)
	add(`<text x="%.0f" y="%.0f" font-size="14" fill="%s">Insight</text><text x="%.0f" y="%.0f" font-size="14" fill="%s" text-anchor="end">Now</text><text x="%.0f" y="%.0f" font-size="14" fill="%s" text-anchor="end">Change</text>`,
		P+20, y+28, faint, P+cw-240, y+28, faint, P+cw-20, y+28, faint)
	for i, x := range rep.Items {
		ry := y + 44 + float64(i)*50
		if i > 0 {
			add(`<line x1="%.0f" y1="%.0f" x2="%.0f" y2="%.0f" stroke="%s"/>`, P+3, ry, P+cw-3, ry, line)
		}
		c := ""
		if x.Change != nil {
			if x.Up == nil {
				c = "No change"
			} else {
				c = x.ChangeText
			}
		}
		add(`<text x="%.0f" y="%.0f" font-size="15" fill="%s">%s</text><text x="%.0f" y="%.0f" font-size="15" fill="%s" text-anchor="end">%s</text><text x="%.0f" y="%.0f" font-size="15" fill="%s" text-anchor="end">%s</text>`,
			P+20, ry+31, ink, esc(x.Name), P+cw-240, ry+31, ink, esc(x.Now.Value), P+cw-20, ry+31, col(x), esc(c))
	}
	y += rowsH + 52
	add(`<text x="%.0f" y="%.0f" font-size="16" fill="%s">Key takeaway</text>`, P, y, ink)
	key := wrap(rep.Key, 92)
	if len(key) > 3 {
		key = key[:3]
	}
	for i, t := range key {
		add(`<text x="%.0f" y="%.0f" font-size="17" fill="%s">%s</text>`, P, y+32+float64(i)*27, soft, esc(t))
	}
	y += 32 + float64(len(key)-1)*27 + 56
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%.0f" height="%.0f" viewBox="0 0 %.0f %.0f" %s><rect width="%.0f" height="%.0f" fill="#fbfbfc"/>%s</svg>`,
		W, y, W, y, fontStack, W, y, strings.Join(parts, "")))
}
