package sharecards

import (
	"archive/zip"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/uptime"
)

// lists gives the world's site something to rank
func lists(w *world, by map[string][]map[string]any) {
	ask := w.Ask
	w.Ask = func(ctx context.Context, p int64, raw []byte) (int, any) {
		var q struct {
			Kind, Dimension string
			Filters         []any
		}
		json.Unmarshal(raw, &q)
		if q.Kind == "web_breakdown" {
			if len(q.Filters) > 0 {
				q.Dimension = "ai"
			}
			return 200, map[string]any{"results": [][]map[string]any{by[q.Dimension]}}
		}
		return ask(ctx, p, raw)
	}
}

func row(k string, v, total float64) map[string]any {
	return map[string]any{"key": k, "visitors": v, "total": total}
}

var ranked = map[string][]map[string]any{
	"country_code": {row("NG", 600, 1000), row("GB", 300, 1000), row("GH", 100, 1000)},
	"source":       {row("Instagram", 500, 1000), row("www.shop.example", 90, 1000), row("Direct", 200, 1000), row("google.com", 100, 1000), row("Google", 120, 1000)},
	"pathname":     {row("/", 700, 1000), row("/pricing", 300, 1000), row("/orders/99182736", 250, 1000), row("/u/ada@mail.com", 240, 1000), row("/blog/cakes", 80, 1000)},
	"channel":      {row("Social", 500, 1000), row("AI Assistants", 60, 1000)},
	"ai":           {row("ChatGPT", 40, 60), row("Claude", 20, 60)},
}

func kinds(l []Slide) string {
	var out []string
	for _, s := range l {
		out = append(out, s.Kind)
	}
	return strings.Join(out, " ")
}

func TestYear(t *testing.T) {
	w := newWorld(t, 500, func(d time.Time) float64 {
		return map[bool]float64{true: 90, false: 10}[d.Month() == 11 && d.Day() == 27]
	})
	lists(w, ranked)
	s := build(t, w, Ask{Type: "year"})
	if got := kinds(s.Slides); got != "cover total month day countries sources pages ai thanks" {
		t.Fatalf("pictures: %s", got)
	}
	by := map[string]Slide{}
	for _, x := range s.Slides {
		by[x.Kind] = x
	}
	if by["month"].Main != "November" || by["day"].Day != "2026-11-27" || by["day"].V != 90 {
		t.Errorf("month %q, day %q %v", by["month"].Main, by["day"].Day, by["day"].V)
	}
	// its own address isn't a source, two spellings of Google are one, and its share is of everyone
	if fmt.Sprint(by["sources"].Rows) != "[{Instagram 50} {Google 22} {Direct 20}]" {
		t.Errorf("sources %v", by["sources"].Rows)
	}
	if fmt.Sprint(by["pages"].Rows) != "[{/ 70} {/pricing 30} {/blog/cakes 8}]" { // no order number, no address
		t.Errorf("pages %v", by["pages"].Rows)
	}
	if by["ai"].V != 60 || by["ai"].Rows[0].Name != "ChatGPT" {
		t.Errorf("ai %+v", by["ai"])
	}
	// what the owner takes out isn't in the card at all
	s = build(t, w, Ask{Type: "year", Without: []string{"ai", "pages:/pricing"}})
	b, _ := json.Marshal(s)
	if strings.Contains(string(b), "pricing") || strings.Contains(string(b), "ChatGPT") || kinds(s.Slides) != "cover total month day countries sources pages thanks" {
		t.Errorf("taken out, still there: %s", b)
	}
	for _, o := range s.offers([]string{"ai", "pages:/pricing"}) {
		if o.ID == "ai" && o.On || o.ID == "pages" && (!o.On || len(o.Names) != 3) || o.ID == "cover" && !o.Fixed {
			t.Errorf("offer %+v", o)
		}
	}
	// a list down to one name goes, and can be put back
	s = build(t, w, Ask{Type: "year", Without: []string{"pages:/pricing", "pages:/blog/cakes"}})
	if strings.Contains(kinds(s.Slides), "pages") || !strings.Contains(fmt.Sprint(s.offers(nil)), "{pages Top pages false") {
		t.Errorf("one name is a list: %s %v", kinds(s.Slides), s.offers(nil))
	}
	// with the numbers hidden no count is said anywhere
	for _, x := range s.shown(Hidden) {
		if l := s.slideAlt(x, Hidden); regexp.MustCompile(`\b(90|60)\b[^%]`).MatchString(l) {
			t.Errorf("%s says a number: %s", x.Kind, l)
		}
	}
}

func TestYearFromPartWay(t *testing.T) {
	w := newWorld(t, 80, flat(20))
	lists(w, nil)
	s := build(t, w, Ask{Type: "year"})
	if !s.Period.Trimmed || s.Change != nil || kinds(s.Slides) != "cover total month day thanks" {
		t.Errorf("%+v %s", s.Period, kinds(s.Slides))
	}
	if !strings.Contains(s.Period.Label, " to ") { // every picture says which days it has
		t.Errorf("days: %s", s.Period.Label)
	}
	if _, err := w.Build(context.Background(), 1, Ask{Type: "year", Period: "last_year"}); err == nil {
		t.Error("a year nothing was counted in")
	}
}

func TestCarousel(t *testing.T) {
	w := newWorld(t, 60, flat(50))
	lists(w, ranked)
	s := build(t, w, Ask{Type: "weekly", Set: true})
	if got := kinds(s.Slides); got != "card day countries sources pages ai thanks" {
		t.Errorf("%s", got)
	}
	var r *Refusal
	if _, err := w.Build(context.Background(), 1, Ask{Type: "milestone", Set: true}); !errors.As(err, &r) || r.Code != "no_set" {
		t.Errorf("a milestone in pictures: %v", err)
	}
}

func TestLaunch(t *testing.T) {
	w := newWorld(t, 60, func(d time.Time) float64 {
		return map[bool]float64{true: 800, false: 10}[d.Day() == 1 && d.Month() == 12]
	})
	lists(w, ranked)
	s := build(t, w, Ask{Type: "launch", Metric: "visitors", From: "2026-12-01"})
	if s.Value != 800 || s.Label != "Visitors on launch day" || s.Change != nil || s.Line != "Most came from Instagram" {
		t.Errorf("%+v", s)
	}
	if s = build(t, w, Ask{Type: "launch"}); s.Period.From.Format("2006-01-02") != "2026-10-15" {
		t.Errorf("no day named starts at %v", s.Period.From)
	}
	if _, err := w.Build(context.Background(), 1, Ask{Type: "launch", From: "2027-01-01"}); err == nil {
		t.Error("a launch that hasn't been")
	}
}

func pay(t *testing.T, w *world, at string, minor int, cur, status string) {
	t.Helper()
	insertAny(t, w.db, "payments", map[string]any{"project_id": 1, "environment": "production", "provider": "manual", "external_id": at + status, "amount_minor": minor, "currency": cur, "status": status, "paid_at": at})
}

func TestFirstSale(t *testing.T) {
	w := newWorld(t, 60, flat(10))
	if _, err := w.Build(context.Background(), 1, Ask{Type: "first_sale"}); err == nil {
		t.Error("no sale yet")
	}
	pay(t, w, "2026-11-01T10:00:00Z", 900, "NGN", "failed")
	pay(t, w, "2026-11-03T10:00:00Z", 1250000, "NGN", "paid")
	pay(t, w, "2026-11-09T10:00:00Z", 99, "USD", "paid")
	s := build(t, w, Ask{Type: "first_sale"})
	if s.Reached != "2026-11-03" || s.Amount != 12500 || s.Days != 19 || !s.money() || s.DefaultMode() != Hidden {
		t.Errorf("%+v %s", s, s.DefaultMode())
	}
	if strings.Contains(s.alt(Hidden, true)+s.post(Hidden), "12") && strings.Contains(s.alt(Hidden, true), "₦") {
		t.Errorf("its amount, unasked: %s", s.alt(Hidden, true))
	}
	if !strings.Contains(s.alt(Exact, true), "₦12,500") {
		t.Errorf("%s", s.alt(Exact, true))
	}
}

func TestUptime(t *testing.T) {
	w := newWorld(t, 100, flat(10))
	reach := &uptime.Reach{Checks: 2, Up: 0.99998, Down: 20 * time.Second, From: today.AddDate(0, 0, -40), Since: today.AddDate(0, 0, -12)}
	for i := 0; i < 41; i++ {
		reach.Days = append(reach.Days, uptime.DayUp{From: today.AddDate(0, 0, i-40)})
	}
	var err error
	w.Uptime = func(context.Context, int64, string, time.Time, time.Time, *time.Location) (*uptime.Reach, error) {
		return reach, err
	}
	s := build(t, w, Ask{Type: "uptime"})
	if s.face(Exact).Main != "99.99%" || !s.Period.Trimmed || s.Line != "12 days without an outage" || s.Unit != unitPct {
		t.Errorf("%+v %+v", s.face(Exact), s)
	}
	reach.Up, reach.Down = 1, 0
	if f := build(t, w, Ask{Type: "uptime"}).face(Exact); f.Main != "100%" || f.Line != "Not one outage" {
		t.Errorf("%+v", f)
	}
	var r *Refusal
	reach.Days = reach.Days[:3]
	if _, e := w.Build(context.Background(), 1, Ask{Type: "uptime"}); !errors.As(e, &r) || r.Code != "too_soon" {
		t.Errorf("three days: %v", e)
	}
	err = sql.ErrNoRows
	if _, e := w.Build(context.Background(), 1, Ask{Type: "uptime"}); !errors.As(e, &r) || r.Code != "no_checks" {
		t.Errorf("no checks: %v", e)
	}
	if _, e := w.Build(context.Background(), 1, Ask{Type: "weekly", Metric: "uptime"}); !errors.As(e, &r) || r.Code != "unknown_metric" {
		t.Errorf("an uptime on a recap: %v", e)
	}
}

func TestPageNames(t *testing.T) {
	for in, want := range map[string]string{"/": "/", "/pricing/": "/pricing", "/blog/how-we-bake?x=1": "/blog/how-we-bake", "/reset/9f8a7b6c5d4e3f2a1b": "", "/orders/99182736": "",
		"/u/ada@mail.com": "", "/call/+2348012345678": "", "/a/very/long/page/address/that/goes/on": "", "/2026/recap": "/2026/recap"} {
		if got := pageName(in); got != want {
			t.Errorf("%s: %q, want %q", in, got, want)
		}
	}
}

// a set as a zip and as a PDF
func TestTogether(t *testing.T) {
	w := newWorld(t, 60, flat(50))
	lists(w, ranked)
	s := build(t, w, Ask{Type: "weekly", Set: true})
	o := Options{Look: "photo", Size: "square", Theme: "light", Mode: Exact, ShowSite: true, Link: true}
	c, err := w.save(context.Background(), 1, 0, "", s, o)
	if err != nil {
		t.Fatal(err)
	}
	get := func(as string) []byte {
		r := httptest.NewRequest("GET", "/?as="+as, nil)
		r.SetPathValue("id", "1")
		r.SetPathValue("code", c.Code)
		rec := httptest.NewRecorder()
		w.together(rec, r)
		if rec.Code != 200 {
			t.Fatalf("%s: %d %s", as, rec.Code, rec.Body)
		}
		return rec.Body.Bytes()
	}
	z := get("zip")
	zr, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	if err != nil || len(zr.File) != 7 || !strings.HasSuffix(zr.File[0].Name, "-1.jpg") || !strings.HasSuffix(zr.File[1].Name, "-2.png") {
		t.Fatalf("zip: %v %d", err, len(zr.File))
	}
	p := get("pdf")
	if !bytes.Contains(p, []byte("/Count 7")) || bytes.Count(p, []byte("/DCTDecode")) != 7 {
		t.Error("not a picture to a page")
	}
	// every object is where the table says
	at := p[bytes.LastIndex(p, []byte("xref\n0 ")):]
	for i, l := range strings.Split(string(at), "\n")[3:] {
		if !strings.HasSuffix(l, " 00000 n ") {
			break
		}
		n, _ := strconv.Atoi(l[:10])
		if !bytes.HasPrefix(p[n:], []byte(fmt.Sprintf("%d 0 obj", i+1))) {
			t.Fatalf("object %d is not at %d", i+1, n)
		}
	}
	// each picture is its own, and one past the end is the first
	a, _ := w.Image(context.Background(), c, "square", 2)
	b, _ := w.Image(context.Background(), c, "square", 3)
	first, _ := w.Image(context.Background(), c, "square", 1)
	past, _ := w.Image(context.Background(), c, "square", 99)
	if bytes.Equal(a, b) || !bytes.Equal(first, past) || http.DetectContentType(a) != "image/png" {
		t.Error("pictures of a set are mixed up")
	}
}

// in every language the words fit, and no name runs into its number
func TestYearInEveryLanguage(t *testing.T) {
	for _, l := range Languages {
		s := year(l)
		for i, x := range s.Slides {
			for _, m := range []Mode{Exact, Rounded, Hidden} {
				f := s.says(x, m)
				if f.Main == "" || f.Label == "" || strings.Contains(f.Label+f.Line, "%!") {
					t.Errorf("%s %s %s: %+v", l, x.Kind, m, f)
				}
				for _, z := range Sizes {
					sc := Layout(s, Design{Look: "number", Size: z, Color: "#2aa4dc", Slide: i + 1}, m, true, "clearlook.dev/v/7KX2QM8HP")
					if len(sc.Els) < 10 {
						t.Errorf("%s %s %s: nothing drawn", l, x.Kind, z)
					}
				}
			}
		}
	}
}
