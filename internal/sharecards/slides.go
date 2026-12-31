package sharecards

import (
	"cmp"
	"context"
	"math"
	"slices"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * ONE CARD, SEVERAL PICTURES
 *
 *   year in review   the year's name, its visitors, busiest month and day, then where people came
 *                    from, what they read, what AI sent, and a thank you. A story set
 *   carousel         any card of visits and its days: the card first, then the same pictures about
 *                    the same days. Swiped through on LinkedIn and Instagram
 *
 *   A picture with nothing true to say isn't made, so a set is as long as the site has news.
 *   What the owner takes out (a picture, or one page in the list) never reaches the saved card.
 * ───────────────────────────────────────────────────────── */

type Slide struct {
	Kind   string  `json:"kind"`
	Main   string  `json:"main,omitempty"` // words; a number is in V
	V      float64 `json:"v,omitempty"`
	Unit   string  `json:"unit,omitempty"`
	Day    string  `json:"day,omitempty"`
	Of     string  `json:"of,omitempty"` // what V counts, beside it
	Rows   []Share `json:"rows,omitempty"`
	Points []Point `json:"points,omitempty"`
}

// Kinds of picture in a set, in the order they are shown, with the colour each starts in
var slideKinds = []struct{ ID, Label, Color string }{
	{"cover", "Cover", "orange"}, {"card", "The card", ""}, {"total", "Visitors", "blue"}, {"month", "Busiest month", "violet"}, {"day", "Best day", "yellow"},
	{"countries", "Countries", "green"}, {"sources", "Where they came from", "pink"}, {"pages", "Top pages", "blue"}, {"ai", "From AI", "violet"}, {"thanks", "Thank you", "orange"},
}

func slideColor(kind, type_ string) string {
	for _, k := range slideKinds {
		if k.ID == kind && k.Color != "" {
			return k.Color
		}
	}
	return ownColor[type_]
}

// setOf says which cards can be a set besides the year, which always is
var setOf = map[string]bool{"weekly": true, "single": true, "growth": true, "customer_proof": true, "launch": true}

// rowsMost is the most names one picture lists
const rowsMost = 5

// tell adds the pictures. without is what the owner took out: "pages", or "pages:/pricing"
func (r *reader) tell(ctx context.Context, out *Snapshot, without []string) error {
	p := out.Period
	days := p.To.Sub(p.From).Hours() / 24
	var l []Slide
	add := func(s Slide) { l = append(l, s) }
	if out.Type == "year" {
		add(Slide{Kind: "cover", Main: p.Now})
		add(Slide{Kind: "total", V: out.Value, Unit: unitCount})
	} else {
		add(Slide{Kind: "card"})
	}

	// its months, then its best day
	if days > 60 {
		q := p
		q.every = "month"
		vs, st, err := r.series(ctx, "visitors", q, p.From, p.To)
		if err != nil {
			return err
		}
		best, any := 0, 0
		var pts []Point
		for i, v := range vs {
			pts = append(pts, Point{r.w.monthLetter(st[i].from.In(r.p.loc)), v})
			if v > vs[best] {
				best = i
			}
			if v > 0 {
				any++
			}
		}
		if any > 2 {
			add(Slide{Kind: "month", Main: r.w.month(st[best].from.In(r.p.loc)), V: vs[best], Unit: unitCount, Of: r.w.t("visitors"), Points: pts})
		}
	}
	if days > 2.5 {
		q := p
		q.every = "day"
		vs, st, err := r.series(ctx, "visitors", q, p.From, p.To)
		if err != nil {
			return err
		}
		// a long series counts someone around midnight on one day only. The three biggest days are asked
		// for on their own, so the picture says what the dashboard says for that day
		top := make([]int, len(vs))
		for i := range top {
			top[i] = i
		}
		slices.SortStableFunc(top, func(a, b int) int { return cmp.Compare(vs[b], vs[a]) })
		best := 0
		for n, i := range top[:min(3, len(top))] {
			if vs[i] == 0 {
				break
			}
			if vs[i], err = r.value(ctx, "visitors", st[i].from, st[i].to); err != nil {
				return err
			}
			if n == 0 || vs[i] > vs[best] {
				best = i
			}
		}
		if len(vs) > 0 && vs[best] >= 1 {
			d := st[best].from.In(r.p.loc)
			s := Slide{Kind: "day", Main: r.w.date(d), Day: d.Format(time.DateOnly), V: vs[best], Unit: unitCount, Of: r.w.t("visitors")}
			if len(vs) <= 14 {
				for i, v := range vs {
					s.Points = append(s.Points, Point{r.w.weekday(st[i].from.In(r.p.loc)), v})
				}
			}
			add(s)
		}
	}

	for _, kind := range []string{"countries", "sources", "pages"} {
		rows, err := r.ranked(ctx, kind, p)
		if err != nil {
			return err
		}
		n := float64(len(rows))
		if kind == "countries" {
			if n, err = r.value(ctx, "countries", p.From, p.To); err != nil {
				return err
			}
		}
		rows = r.kept(out, kind, rows, without)
		if len(rows) < 2 { // one name is not a list
			continue
		}
		s := Slide{Kind: kind, Main: rows[0].Name, Rows: rows}
		if kind == "countries" {
			s.V, s.Unit, s.Of = n, unitCount, r.w.t("countries")
		}
		add(s)
	}

	if v, err := r.fromAI(ctx, p); err != nil {
		return err
	} else if v >= 1 {
		rows, err := r.ranked(ctx, "ai", p)
		if err != nil {
			return err
		}
		add(Slide{Kind: "ai", V: v, Unit: unitCount, Rows: r.kept(out, "ai", rows, without)})
	}
	add(Slide{Kind: "thanks", Main: r.w.t("thank_you")})

	for _, s := range l {
		out.offered = append(out.offered, s.Kind)
		if s.Kind == "card" || s.Kind == "cover" || !has(without, s.Kind) {
			out.Slides = append(out.Slides, s)
		}
	}
	return nil
}

// kept leaves out the names the owner took off, and notes the ones there were to choose from
func (r *reader) kept(out *Snapshot, kind string, rows []Share, without []string) []Share {
	var l []Share
	for _, x := range rows {
		if len(l) == rowsMost {
			break
		}
		if out.names == nil {
			out.names = map[string][]string{}
		}
		out.names[kind] = append(out.names[kind], x.Name)
		if !has(without, kind+":"+x.Name) {
			l = append(l, x)
		}
	}
	return l
}

// fromAI over any days: the events themselves know, and the days kept as totals have it by channel
func (r *reader) fromAI(ctx context.Context, p Period) (float64, error) {
	res, err := r.ask(ctx, map[string]any{"kind": "web_breakdown", "range": r.rng(p.From, p.To), "dimension": "channel", "limit": 50})
	if err != nil || len(res) == 0 {
		return 0, err
	}
	for _, x := range res[0] {
		if x["key"] == "AI Assistants" {
			return num(x["visitors"]), nil
		}
	}
	return 0, nil
}

// shown leaves out the pictures that have nothing to say with the numbers hidden
func (s *Snapshot) shown(m Mode) []Slide {
	var l []Slide
	for _, x := range s.Slides {
		if m == Hidden && (x.Kind == "total" && s.Change == nil || x.Kind == "ai" && len(x.Rows) == 0) {
			continue
		}
		l = append(l, x)
	}
	return l
}

// says is one picture's words
func (s *Snapshot) says(x Slide, m Mode) Face {
	w, l := s.words(), localeOf(s.Lang)
	n := l.number(x.V, x.Unit, "", m)
	f := Face{Mode: m, Main: x.Main}
	beside := func() string {
		if m == Hidden || x.V <= 0 {
			return ""
		}
		return n + " " + strings.ToLower(x.Of)
	}
	switch x.Kind {
	case "cover":
		f.Label = w.t("year")
	case "total":
		f = s.face(m)
		f.Stats, f.Line = nil, ""
	case "month":
		f.Label, f.Line = w.t("busiest_month"), beside()
		if m == Exact {
			f.Best = n
		}
	case "day":
		f.Label, f.Line = w.t("best_day"), beside()
		if m == Exact {
			f.Best = n
		}
	case "countries":
		f.Label, f.Line, f.Shares = w.t("top_country"), beside(), x.Rows
	case "sources":
		f.Label, f.Shares = w.t("top_source"), x.Rows
		f.Line = w.f("pct_visitors", int(x.Rows[0].Pct))
	case "pages":
		f.Label, f.Shares = w.t("top_page"), x.Rows
		if f.Main == "/" {
			f.Main = w.t("home_page")
		}
		f.Line = w.f("pct_visitors", int(x.Rows[0].Pct))
	case "ai":
		f.Main, f.Label, f.Shares = n, w.t("ai"), x.Rows
		if len(x.Rows) > 0 {
			f.Line = w.f("most_from", x.Rows[0].Name)
			if m == Hidden {
				f.Main = x.Rows[0].Name
				f.Line = ""
				f.Label = w.t("top_ai")
			}
		}
	case "thanks":
		f.Label = w.t("for_visiting")
	}
	return f
}

// words for one picture, for people who can't see it
func (s *Snapshot) slideAlt(x Slide, m Mode) string {
	if x.Kind == "card" {
		return s.alt(m, false)
	}
	f := s.says(x, m)
	parts := []string{f.Label + ": " + f.Main}
	switch x.Kind {
	case "cover", "thanks":
		parts = []string{f.Main + " " + f.Label}
	}
	if t := strings.TrimSpace(f.Change + " " + f.Versus); t != "" {
		parts = append(parts, t)
	}
	if f.Line != "" {
		parts = append(parts, f.Line)
	}
	if len(f.Shares) > 1 {
		var l []string
		for _, r := range f.Shares {
			l = append(l, r.Name+" "+pct(r.Pct))
		}
		parts = append(parts, strings.Join(l, ", "))
	}
	return strings.Join(parts, ". ") + "."
}

func pct(v float64) string { return localeOf("en").short(math.Round(v)) + "%" }

// Offer is a picture of the set, for the owner to keep or take out
type Offer struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	On    bool     `json:"on"`
	Fixed bool     `json:"fixed,omitempty"`
	Names []string `json:"names,omitempty"`
}

func (s *Snapshot) offers(without []string) []Offer {
	out := []Offer{}
	seen := map[string]bool{}
	for _, k := range slideKinds {
		on := has(s.offered, k.ID)
		// a list with too few names left isn't offered by the numbers, but can still be put back
		if !on && len(s.names[k.ID]) < 2 || seen[k.ID] {
			continue
		}
		seen[k.ID] = true
		out = append(out, Offer{k.ID, k.Label, on && !has(without, k.ID), k.ID == "card" || k.ID == "cover", s.names[k.ID]})
	}
	return out
}
