package diagnosis

import (
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/gsc"
)

/* The back-test (DX-17): made-up sites whose cause is known, because we made it happen. Each is drawn
 * many times with the noise real sites have (busier and quieter weekdays, days that jump about more
 * than chance), so a rule that only works on clean numbers fails here. */

var now17 = time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)

type world struct {
	r       *rand.Rand
	clicks  float64 // a day
	shown   float64
	place   float64
	months  int
	tail    int                   // days of figures after the cause began
	effect  func(ago int) float64 // ago: days before the last; what is left of clicks
	showing func(ago int) float64
	placed  func(ago int) float64
	ours    func(ago int) float64 // what our script sees of them
	others  func(ago int) float64 // visits from everywhere else
}

func flat(int) float64 { return 1 }

func drop(day int, to float64) func(int) float64 {
	return func(ago int) float64 {
		if ago < day {
			return to
		}
		return 1
	}
}

func (w *world) day(mean float64, i int) float64 {
	week := []float64{1.1, 1.15, 1.1, 1.05, 0.95, 0.8, 0.85}[i%7]
	m := mean * week * math.Exp(w.r.NormFloat64()*0.1)
	return math.Max(0, math.Round(m+w.r.NormFloat64()*math.Sqrt(m)))
}

// make builds an Input: 16 months on Google, 13 weeks of our own
func (w *world) make() *Input {
	in := site()
	in.Now = now17
	in.Registered = now17.AddDate(-4, 0, 0)
	end := now17.Truncate(24*time.Hour).AddDate(0, 0, -3)
	n := w.months * 30
	g := &GoogleData{State: "ok", Property: "sc-domain:shop.example", Since: now17.AddDate(0, -6, 0), At: now17, Inspections: map[string]gsc.Inspection{"/": {Verdict: "PASS"}}}
	g.Now = gsc.Numbers{Pages: map[string]gsc.Row{}}
	g.Before = gsc.Numbers{Pages: map[string]gsc.Row{}}
	for i := 0; i < n; i++ {
		ago := n - 1 - i
		d := Day{Day: end.AddDate(0, 0, -ago).Format("2006-01-02"), N: w.day(w.clicks*w.effect(ago), i), Shown: w.day(w.shown*w.showing(ago), i), Place: w.place + w.placed(ago) + w.r.NormFloat64()*0.15}
		g.Days = append(g.Days, d)
		to := &g.Now.Total
		if ago >= 28 {
			to = &g.Before.Total
		}
		if ago < 56 {
			to.Clicks += d.N
			to.Impressions += d.Shown
		}
	}
	in.Google = g
	v := in.Visits
	v.First = now17.AddDate(-1, 0, 0)
	v.Days = nil
	for ago := 93; ago >= 0; ago-- { // ours run up to yesterday
		i := n - 1 - ago + 2
		day := end.AddDate(0, 0, 2-ago)
		was := max(ago-2, 0)
		a, b := w.day(w.clicks*1.05*w.ours(was), i), w.day(w.clicks*0.8*w.others(was), i)
		v.Days = append(v.Days, Day{Day: day.Format("2006-01-02"), N: a + b, By: map[string]int{"Google": int(a), "Instagram": int(b)}})
	}
	return in
}

func newWorld(seed int64, clicks float64) *world {
	return &world{r: rand.New(rand.NewSource(seed)), clicks: clicks, shown: clicks * 25, place: 8, months: 16, effect: flat, showing: flat, placed: func(int) float64 { return 0 }, ours: flat, others: flat}
}

func shift(day int, by float64) func(int) float64 {
	return func(ago int) float64 {
		if ago < day {
			return by
		}
		return 0
	}
}

func ago(n int) time.Time { return now17.Truncate(24*time.Hour).AddDate(0, 0, -3-n) }

func coreUpdate(started, ended int) Update {
	u := Update{ID: "u", Title: "December 2026 core update", Kind: "Ranking", Started: ago(started).Format(time.RFC3339)}
	if ended >= 0 {
		u.Ended = ago(ended).Format(time.RFC3339)
	}
	return u
}

var sites17 = []struct {
	name, want string
	build      func(seed int64) *Input
}{
	{"9 hours down, the day before", "outage", func(s int64) *Input {
		w := newWorld(s, 90)
		w.effect, w.showing, w.ours = drop(12, 0.55), drop(12, 0.7), drop(12, 0.55)
		in := w.make()
		in.Downs = []Outage{{Start: ago(13).Add(2 * time.Hour), End: ago(13).Add(11 * time.Hour)}}
		return in
	}},
	{"9 hours down, inside an update", "outage", func(s int64) *Input {
		w := newWorld(s, 90)
		w.effect, w.showing, w.ours, w.placed = drop(12, 0.55), drop(12, 0.7), drop(12, 0.55), shift(12, 2)
		in := w.make()
		in.Downs = []Outage{{Start: ago(13).Add(2 * time.Hour), End: ago(13).Add(11 * time.Hour)}}
		in.Updates = []Update{coreUpdate(14, 2)}
		in.Google.Terms = &Terms{N: 40, Down: 0.9}
		return in
	}},
	{"errors on 1 check in 10", "outage", func(s int64) *Input {
		w := newWorld(s, 200)
		w.effect, w.ours = drop(10, 0.6), drop(10, 0.6)
		in := w.make()
		in.Failing = map[string]float64{ago(11).Format("2006-01-02"): 0.1}
		return in
	}},
	{"noindex shipped", "blocked", func(s int64) *Input {
		w := newWorld(s, 60)
		w.effect, w.showing, w.ours = drop(15, 0.3), drop(15, 0.3), drop(15, 0.3)
		in := w.make()
		in.Events = []Event{{At: ago(17), Kind: "noindex", Path: "/", Text: "shop.example now asks Google not to list it"}}
		return in
	}},
	{"robots.txt closed, inside an update", "blocked", func(s int64) *Input {
		w := newWorld(s, 60)
		w.effect, w.showing, w.ours = drop(15, 0.2), drop(15, 0.2), drop(15, 0.2)
		in := w.make()
		in.Events = []Event{{At: ago(16), Kind: "robots", Path: "/", Text: "Google can no longer read shop.example"}}
		in.Updates = []Update{coreUpdate(20, 5)}
		in.Google.Terms = &Terms{N: 30, Down: 0.95}
		in.Google.Inspections["/"] = gsc.Inspection{Verdict: "FAIL", RobotsTxtState: "DISALLOWED"}
		return in
	}},
	{"main pages dropped from the index", "unlisted", func(s int64) *Input {
		w := newWorld(s, 80)
		w.effect, w.showing, w.ours = drop(20, 0.5), drop(20, 0.5), drop(20, 0.5)
		in := w.make()
		in.Google.Before.Pages["/menu"] = gsc.Row{Clicks: 1100, Impressions: 26000}
		in.Google.Now.Pages["/menu"] = gsc.Row{Clicks: 20, Impressions: 400}
		in.Google.Inspections["/menu"] = gsc.Inspection{Verdict: "NEUTRAL", CoverageState: "Crawled - currently not indexed"}
		return in
	}},
	{"Google picked another main version", "unlisted", func(s int64) *Input {
		w := newWorld(s, 120)
		w.effect, w.showing, w.ours = drop(18, 0.55), drop(18, 0.6), drop(18, 0.55)
		in := w.make()
		in.Google.Before.Pages["/menu"] = gsc.Row{Clicks: 1500, Impressions: 36000}
		in.Google.Now.Pages["/menu"] = gsc.Row{Clicks: 10, Impressions: 90}
		in.Google.Inspections["/menu"] = gsc.Inspection{Verdict: "PASS", GoogleCanonical: "https://other.example/menu", UserCanonical: "https://shop.example/menu"}
		return in
	}},
	{"core update, lower everywhere", "update", func(s int64) *Input {
		w := newWorld(s, 100)
		w.effect, w.showing, w.placed, w.ours = drop(14, 0.55), drop(14, 0.75), shift(14, 3), drop(14, 0.55)
		in := w.make()
		in.Updates = []Update{coreUpdate(16, 1)}
		in.Google.Terms = &Terms{N: 60, Down: 0.85}
		return in
	}},
	{"core update, fewer showings", "update", func(s int64) *Input {
		w := newWorld(s, 60)
		w.effect, w.showing, w.ours = drop(20, 0.6), drop(20, 0.6), drop(20, 0.6)
		in := w.make()
		in.Updates = []Update{coreUpdate(21, 6)}
		in.Google.Terms = &Terms{N: 25, Down: 0.8}
		return in
	}},
	{"update still rolling out", "update", func(s int64) *Input {
		w := newWorld(s, 150)
		w.effect, w.showing, w.placed, w.ours = drop(9, 0.5), drop(9, 0.7), shift(9, 2), drop(9, 0.5)
		in := w.make()
		in.Updates = []Update{coreUpdate(11, -1)}
		in.Google.Terms = &Terms{N: 80, Down: 0.9}
		return in
	}},
	{"AI answers take the clicks", "results", func(s int64) *Input {
		w := newWorld(s, 120)
		w.effect, w.ours = drop(24, 0.6), drop(24, 0.6)
		in := w.make()
		in.Google.Now.AI, in.Google.Before.AI = gsc.Row{Impressions: 9000}, gsc.Row{Impressions: 2000}
		return in
	}},
	{"AI answers, during an update", "results", func(s int64) *Input {
		w := newWorld(s, 120)
		w.effect, w.ours = drop(20, 0.6), drop(20, 0.6)
		in := w.make()
		in.Updates = []Update{coreUpdate(22, 5)}
		in.Google.Terms = &Terms{N: 50, Down: 0.8}
		return in
	}},
	{"the season, as last year", "demand", func(s int64) *Input {
		w := newWorld(s, 100)
		f := func(a int) float64 {
			if a < 25 || (a >= 364 && a < 364+25) {
				return 0.55
			}
			return 1
		}
		w.effect, w.showing, w.ours = f, f, f
		return w.make()
	}},
	{"the season, inside an update", "demand", func(s int64) *Input {
		w := newWorld(s, 100)
		f := func(a int) float64 {
			if a < 20 || (a >= 364 && a < 364+20) {
				return 0.5
			}
			return 1
		}
		w.effect, w.showing, w.ours = f, f, f
		in := w.make()
		in.Updates = []Update{coreUpdate(22, 4)}
		in.Google.Terms = &Terms{N: 50, Down: 0.8}
		return in
	}},
	{"Search Console lost days", "reporting", func(s int64) *Input {
		w := newWorld(s, 80)
		w.effect, w.showing = drop(10, 0.5), drop(10, 0.5)
		return w.make()
	}},
	{"reporting glitch inside an update", "reporting", func(s int64) *Input {
		w := newWorld(s, 80)
		w.effect, w.showing = drop(10, 0.5), drop(10, 0.5)
		in := w.make()
		in.Updates = []Update{coreUpdate(12, 3)}
		in.Google.Terms = &Terms{N: 50, Down: 0.8}
		return in
	}},
	{"script left out of half the pages", "tracking", func(s int64) *Input {
		w := newWorld(s, 90)
		w.ours, w.others = drop(16, 0.4), drop(16, 0.4)
		return w.make()
	}},
	{"Instagram stopped sending people", "source", func(s int64) *Input {
		w := newWorld(s, 60)
		w.others = drop(14, 0.15)
		return w.make()
	}},
	{"a slide over months", "slow", func(s int64) *Input {
		w := newWorld(s, 80)
		f := func(a int) float64 {
			if a > 240 {
				return 1
			}
			return 0.35 + 0.65*float64(a)/240
		}
		w.effect, w.showing, w.ours = f, f, f
		return w.make()
	}},
	{"nothing to explain it", "unknown", func(s int64) *Input {
		w := newWorld(s, 80)
		w.effect, w.showing, w.ours, w.placed = drop(14, 0.6), drop(14, 0.6), drop(14, 0.6), shift(14, 2)
		return w.make()
	}},
}

func TestBackTest(t *testing.T) {
	right := 0
	for _, x := range sites17 {
		good, said := 0, map[string]int{}
		const draws = 40
		for s := int64(0); s < draws; s++ {
			r := Diagnose(x.build(s))
			k := "none"
			if r.Fall != nil {
				k = r.Fall.Kind
			}
			said[k]++
			if k == x.want {
				good++
			}
		}
		if good >= draws*9/10 {
			right++
		} else {
			t.Logf("%s: wanted %s, %v", x.name, x.want, said)
		}
		t.Logf("%-40s %d of %d", x.name, good, draws)
	}
	if right < 19 {
		t.Fatalf("%d of %d sites right", right, len(sites17))
	}
}

// a site nothing happened to is never told it fell
func TestSteadySitesNeverFell(t *testing.T) {
	for _, clicks := range []float64{4, 10, 40, 400, 4000} {
		n := 0
		const draws = 300
		for s := int64(0); s < draws; s++ {
			w := newWorld(1000+s, clicks)
			in := w.make()
			in.Updates = []Update{coreUpdate(14, 2)}
			if r := Diagnose(in); r.Fall != nil {
				n++
			}
		}
		t.Logf("%v clicks a day: %d of %d", clicks, n, draws)
		if n > draws*2/100 {
			t.Errorf("%v clicks a day: called a fall %d times in %d", clicks, n, draws)
		}
	}
}

func TestFallRules(t *testing.T) {
	// 40 clicks a month never gets a Google-update verdict
	w := newWorld(1, 1.4)
	w.shown = 10
	w.effect, w.showing, w.ours, w.others = drop(14, 0.1), drop(14, 0.1), drop(14, 0.1), func(int) float64 { return 0 }
	in := w.make()
	in.Updates = []Update{coreUpdate(15, 2)}
	in.Google.Terms = &Terms{N: 8, Down: 1}
	if r := Diagnose(in); r.Fall != nil || !r.TooLittle || r.Verdict.State == "fell" {
		t.Fatalf("too little to judge: %+v %+v", r.Fall, r.Verdict)
	}

	// one viral day, then back to normal, isn't a fall
	w = newWorld(2, 60)
	spike := func(a int) float64 {
		if a == 10 || a == 11 {
			return 12
		}
		return 1
	}
	w.effect, w.showing, w.ours, w.others = spike, spike, spike, spike
	if r := Diagnose(w.make()); r.Fall != nil {
		t.Fatalf("a spike: %+v", r.Fall)
	}

	// an outage during an update: the outage is the verdict, the update stands beside it, never merged
	r := Diagnose(sites17[1].build(3))
	if r.Verdict.Title != "Your site was down" || r.Verdict.Cause != "fall_outage" || len(r.Fall.Maybe) == 0 || !strings.Contains(r.Fall.Maybe[0], "core update") || strings.Contains(r.Verdict.Text, "update") {
		t.Fatalf("%+v %+v", r.Verdict, r.Fall)
	}
	if r.Fall.Confidence != "high" || r.Verdict.Next.Kind != "uptime" {
		t.Fatalf("%+v", r.Fall)
	}
	// said it isn't why: the next reason is told
	in = sites17[1].build(3)
	in.Silenced = map[string]bool{"fall_outage": true}
	if r = Diagnose(in); r.Verdict.Cause != "fall_update" {
		t.Fatalf("%+v", r.Verdict)
	}
	// only the dates fit: never the verdict, but said
	in = sites17[7].build(1)
	in.Google.Terms = nil
	w = newWorld(1, 100)
	w.effect, w.ours = drop(14, 0.8), drop(14, 0.8)
	in = w.make()
	in.Updates = []Update{coreUpdate(16, 1)}
	if r = Diagnose(in); r.Fall == nil || r.Fall.Kind != "unknown" || r.Verdict.Confidence != "" || !strings.Contains(strings.Join(r.Fall.Maybe, " "), "core update") {
		t.Fatalf("%+v %+v", r.Verdict, r.Fall)
	}
	// without a year of figures the season can't be ruled out
	w = newWorld(5, 80)
	w.months = 5
	w.effect, w.showing, w.ours = drop(14, 0.6), drop(14, 0.6), drop(14, 0.6)
	if r = Diagnose(w.make()); r.Fall == nil || !strings.Contains(strings.Join(r.Fall.Maybe, " "), "seasonal") {
		t.Fatalf("%+v", r.Fall)
	}
	// one device: named
	in = sites17[7].build(1)
	in.Google.Parts = []Part{{"device", "MOBILE", 450, 130}, {"device", "DESKTOP", 250, 245}}
	if r = Diagnose(in); !strings.Contains(r.Fall.Who, "people on phones: down 71%") {
		t.Fatalf("%q", r.Fall.Who)
	}
	// no figure without its source, and no dashes as punctuation in anything said
	for _, x := range sites17 {
		r := Diagnose(x.build(1))
		for _, f := range r.Verdict.Evidence {
			if f.Source == "" {
				t.Errorf("%s: %q has no source", x.name, f.Text)
			}
		}
		for _, s := range append([]string{r.Verdict.Title, r.Verdict.Text}, r.Fall.Maybe...) {
			if strings.ContainsAny(s, "—–{}") || strings.Contains(s, "  ") {
				t.Errorf("%s: %q", x.name, s)
			}
		}
		t.Logf("%s\n   %s\n   %s\n   %v %v", x.name, r.Verdict.Title, r.Verdict.Text, r.Verdict.Evidence, r.Fall.Maybe)
	}
}

func TestStepDay(t *testing.T) {
	off := map[int]int{}
	for s := int64(0); s < 100; s++ {
		w := newWorld(s, 60)
		w.effect = drop(14, 0.6)
		days := w.make().Google.Days
		f, fell, _ := fallOf(series(days), 100, 20)
		if !fell {
			off[99]++
			continue
		}
		off[len(series(days)[len(days)-84:])-14-f.at]++
	}
	t.Log(off)
	if off[99] > 2 || off[0]+off[1]+off[-1]+off[2]+off[-2] < 85 {
		t.Fatal("the day it began is too far off", off)
	}
}
