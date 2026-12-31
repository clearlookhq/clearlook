package sharecards

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

/* Sample cards: the sizes, weights and colours are checked on these, and CARDS_OUT=dir keeps the
 * pictures to look at. */

func f64(v float64) *float64 { return &v }

func samples(lang string) []*Snapshot {
	w := &words{lang: langOf(lang)}
	lagos, _ := time.LoadLocation("Africa/Lagos")
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, lagos)
	per := func(id string) Period { p, _ := periodOf(id, "", "", lagos, now, w); return p }
	pts := func(p Period, vs ...float64) []Point {
		var out []Point
		st := p.steps(p.From, p.To, lagos, now)
		for i, v := range vs {
			l := ""
			if i < len(st) && p.every == "day" {
				l = w.weekday(st[i].from.In(lagos))
			}
			out = append(out, Point{l, v})
		}
		return out
	}
	base := func(t, m string, p Period) *Snapshot {
		return &Snapshot{Type: t, Metric: m, Label: w.t(m), Unit: unitOf(m), Lang: w.lang, Period: p, Site: "amakabakes.ng", MadeAt: now, Definition: (&reader{}).definition(m)}
	}
	wk := base("weekly", "visitors", per("7d"))
	wk.Value, wk.Prev, wk.Change = 1284, f64(930), f64(38.06)
	wk.Points = pts(wk.Period, 132, 168, 151, 205, 289, 214, 125)
	wk.Supports = []Stat{{w.t("whatsapp"), 96, unitCount}, {w.t("countries"), 11, unitCount}}
	wk.Line = w.t("above_every")

	ms := base("milestone", "visitors", per("all"))
	ms.Period.From, ms.Period.To = now.AddDate(0, 0, -93), now
	ms.Value, ms.Days, ms.Reached = 10000, 94, "2026-12-13"
	for _, v := range []float64{210, 520, 980, 1500, 2300, 3100, 4050, 5300, 6400, 7700, 8900, 10000} {
		ms.Points = append(ms.Points, Point{V: v})
	}

	si := base("single", "visitors", per("last_month"))
	si.Value, si.Prev, si.Change = 41872, f64(39120), f64(7.03)
	for i := 0; i < 30; i++ {
		si.Points = append(si.Points, Point{"", 1100 + float64((i*i*31)%700) + float64(i*12)})
	}

	gr := base("growth", "visitors", per("last_month"))
	gr.Value, gr.Prev, gr.Change = 8421, f64(5020), f64(67.7)
	for i := 0; i < 30; i++ {
		gr.Points = append(gr.Points, Point{"", 180 + float64(i*i)/4 + float64((i*37)%60)})
		gr.PrevPoints = append(gr.PrevPoints, Point{"", 120 + float64(i*2) + float64((i*53)%50)})
	}

	rv := base("revenue", "revenue", per("last_month"))
	rv.Currency, rv.Value, rv.Prev, rv.Change = "NGN", 2413850, f64(1702400), f64(41.8)
	rv.Shares = []Share{{"Instagram", 46}, {"Google", 27}, {"WhatsApp", 15}, {w.t("other"), 12}}

	cp := base("customer_proof", "visitors", per("last_week"))
	cp.Value, cp.Prev, cp.Change = 1284, f64(1010), f64(27)
	cp.Supports = []Stat{{"Booked a table", 148, unitCount}, {w.t("whatsapp"), 96, unitCount}}

	la := base("launch", "visitors", per("today"))
	la.Period.Label, la.Period.SoFar, la.Period.Versus = w.fullDate(now), false, ""
	la.Label, la.Value, la.Line = w.f("on_launch", w.t("visitors")), 2317, w.f("most_from", "Product Hunt")
	for i := 0; i < 24; i++ {
		la.Points = append(la.Points, Point{"", 20 + 220*math.Exp(-math.Pow(float64(i)-13, 2)/18)})
	}
	la.Supports = []Stat{{"Sign up", 214, unitCount}, {w.t("countries"), 38, unitCount}}

	fs := base("first_sale", "payments", per("today"))
	fs.Label, fs.Value, fs.Amount, fs.Currency, fs.Days = w.t("first_sale"), 1, 12500, "NGN", 23
	fs.Period.Label, fs.Period.SoFar, fs.Period.Versus, fs.Line = w.fullDate(now), false, "", w.count("after_opening", 23)

	up := base("uptime", "uptime", per("this_quarter"))
	up.Label, up.Unit, up.Value, up.Line, up.Period.Versus = w.t("uptime"), unitPct, 99.98, w.count("days_up", 43), ""
	for i := 0; i < 75; i++ {
		up.Points = append(up.Points, Point{V: map[bool]float64{true: 0.98, false: 1}[i == 31 || i == 12]})
	}

	ap := base("app", "installs", per("30d"))
	ap.Value, ap.Prev, ap.Change = 4210, f64(3180), f64(32.4)
	ap.Supports = []Stat{{w.t("crash_free"), 99.62, unitPct}}
	for i := 0; i < 30; i++ {
		ap.Points = append(ap.Points, Point{"", 90 + float64((i*37)%60) + float64(i*2)})
	}
	return []*Snapshot{wk, ms, si, gr, rv, cp, la, fs, up, ap, year(lang)}
}

// year is a set with every picture there is
func year(lang string) *Snapshot {
	w := &words{lang: langOf(lang)}
	lagos, _ := time.LoadLocation("Africa/Lagos")
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, lagos)
	p, _ := periodOf("this_year", "", "", lagos, now, w)
	s := &Snapshot{Type: "year", Metric: "visitors", Label: w.t("visitors"), Unit: unitCount, Lang: w.lang, Period: p, Site: "amakabakes.ng", MadeAt: now, Value: 184320, Prev: f64(96100), Change: f64(91.8), Definition: (&reader{}).definition("visitors")}
	var months []Point
	for i, v := range []float64{7200, 8100, 9900, 11800, 12100, 14600, 13900, 15800, 17100, 19400, 31200} {
		months = append(months, Point{w.monthLetter(time.Date(2026, time.Month(i+1), 1, 0, 0, 0, 0, lagos)), v})
	}
	vis := w.t("visitors")
	s.Slides = []Slide{
		{Kind: "cover", Main: p.Now},
		{Kind: "total", V: s.Value, Unit: unitCount},
		{Kind: "month", Main: w.month(time.Date(2026, 11, 1, 0, 0, 0, 0, lagos)), V: 31200, Unit: unitCount, Of: vis, Points: months},
		{Kind: "day", Main: w.date(time.Date(2026, 11, 27, 0, 0, 0, 0, lagos)), Day: "2026-11-27", V: 4812, Unit: unitCount, Of: vis},
		{Kind: "countries", Main: w.country("NG"), V: 41, Unit: unitCount, Of: w.t("countries"), Rows: []Share{{w.country("NG"), 48}, {w.country("GB"), 17}, {w.country("US"), 11}, {w.country("GH"), 8}, {w.country("CA"), 4}}},
		{Kind: "sources", Main: "Instagram", Rows: []Share{{"Instagram", 38}, {"Google", 24}, {w.t("direct"), 19}, {"WhatsApp", 9}, {"ChatGPT", 4}}},
		{Kind: "pages", Main: "/", Rows: []Share{{"/", 61}, {"/wedding-cakes", 34}, {"/order", 22}, {"/recipes/red-velvet", 15}, {"/about", 8}}},
		{Kind: "ai", V: 3140, Unit: unitCount, Rows: []Share{{"ChatGPT", 64}, {"Claude", 19}, {"Perplexity", 11}}},
		{Kind: "thanks", Main: w.t("thank_you")},
	}
	return s
}

// CARDS_OUT=dir: every picture of the year, in both themes
func TestLookYear(t *testing.T) {
	out := os.Getenv("CARDS_OUT")
	if out == "" {
		t.Skip("CARDS_OUT is not set")
	}
	lang := first(os.Getenv("CARDS_LANG"), "en")
	s := year(lang)
	for i, x := range s.Slides {
		for _, z := range Sizes {
			for _, th := range Themes {
				hex, _ := seed(slideColor(x.Kind, s.Type), s.Type)
				b := Paint(Layout(s, Design{Look: "number", Size: z, Color: hex, Slide: i + 1}, Exact, true, "clearlook.dev/v/7KX2QM8HP"), Inks(hex, th), Show{Site: true, Link: true})
				os.WriteFile(filepath.Join(out, fmt.Sprintf("%s-year-%d-%s-%s-%s.png", lang, i+1, x.Kind, z, th)), b, 0o644)
			}
		}
	}
}

// bare are the same kinds on a site with little to draw: no chart, no sources
func bare(lang string) []*Snapshot {
	l := samples(lang)
	wk, si, rv := *l[0], *l[2], *l[4]
	wk.Value, wk.Points, wk.Change, wk.Prev, wk.Line, wk.Supports = 333, nil, nil, nil, "", wk.Supports[:1]
	si.Value, si.Points, si.Change, si.Prev = 48, nil, nil, nil
	rv.Shares = nil
	return []*Snapshot{&wk, &si, &rv}
}

// CARDS_OUT=dir [CARDS_LANG=ar] go test -run TestLook: every kind in every look and size
func TestLook(t *testing.T) {
	out := os.Getenv("CARDS_OUT")
	if out == "" {
		t.Skip("CARDS_OUT is not set")
	}
	lang := first(os.Getenv("CARDS_LANG"), "en")
	cards := samples(lang)
	if os.Getenv("CARDS_BARE") != "" {
		cards = bare(lang)
	}
	for _, s := range cards {
		for _, look := range Looks {
			for _, z := range Sizes {
				for _, th := range Themes {
					for _, m := range s.modes() {
						if !m.OK {
							continue
						}
						cap := ""
						if m.ID == Rounded {
							cap = "Thank you to everyone who stopped by this week"
						}
						hex, _ := seed(os.Getenv("CARDS_COLOR"), s.Type)
						b := Paint(Layout(s, Design{Look: look, Size: z, Color: hex}, m.ID, true, "clearlook.dev/v/7KX2QM8HP"), Inks(hex, th), Show{Site: m.ID != Hidden, Link: true, Caption: cap})
						os.WriteFile(filepath.Join(out, fmt.Sprintf("%s-%s-%s-%s-%s-%s.png", lang, look, s.Type, z, th, m.ID)), b, 0o644)
					}
				}
			}
		}
	}
}

// the editor's dots are the server's
func TestSameDots(t *testing.T) {
	b, err := os.ReadFile("../../apps/app/web/components/sharecards/dither.ts")
	if err != nil {
		t.Skip("no web app here")
	}
	for _, want := range []string{"'" + strings.TrimSpace(ditherText) + "'", fmt.Sprintf("N = %d\n", ditherN), fmt.Sprintf("CELL = %d\n", ditherCell), fmt.Sprintf("DOT = %d\n", ditherDot)} {
		if !strings.Contains(string(b), want) {
			t.Errorf("dither.ts has no %.40s", want)
		}
	}
}
