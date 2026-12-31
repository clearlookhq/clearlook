package sharecards

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

/* ─────────────────────────────────────────────────────────
 * A CARD'S LAYOUT
 *   Four looks, each the same facts arranged its own way: looks.go, with the objects in art.go.
 *   What they share is here: the words, the site, the line at the foot.
 *
 *   Stories keep clear of the 250 px at the top and 340 px at the bottom the apps cover.
 * ───────────────────────────────────────────────────────── */

type size struct {
	W, H             int
	pad, top, bottom float64
}

var sizes = map[string]size{
	"portrait": {1080, 1350, 48, 48, 48},
	"story":    {1080, 1920, 56, 168, 356},
	"square":   {1080, 1080, 44, 44, 44},
	"wide":     {1200, 630, 44, 40, 40},
}

// Sizes in the order the editor lists them
var Sizes = []string{"portrait", "story", "square", "wide"}

// Themes a card comes in
var Themes = []string{"light", "dark"}

// Looks in the order the editor lists them
var Looks = []string{"number", "chart", "scene", "poster", "photo"}

/* ── the words for a mode ── */

// Face is what a card says in one mode: only this reaches a picture, the check page or its words
type Face struct {
	Mode   Mode        `json:"mode"`
	Label  string      `json:"label"`
	Main   string      `json:"main"`
	Change string      `json:"change,omitempty"`
	Dir    string      `json:"dir,omitempty"`
	Versus string      `json:"versus,omitempty"`
	Line   string      `json:"line,omitempty"`
	Stats  [][2]string `json:"stats,omitempty"` // value, label
	Shares []Share     `json:"shares,omitempty"`
	Best   string      `json:"best,omitempty"` // the tallest bar's number
	isChg  bool        // the big number is the change itself
}

// ModeChoice says if a card can be shown in a mode, and why not
type ModeChoice struct {
	ID  Mode   `json:"id"`
	OK  bool   `json:"ok"`
	Why string `json:"why,omitempty"`
}

func (s *Snapshot) modes() []ModeChoice {
	out := []ModeChoice{{ID: Exact, OK: true}, {ID: Rounded, OK: true}, {ID: Hidden, OK: true}}
	switch {
	case s.Type == "milestone":
		out[2] = ModeChoice{ID: Hidden, Why: "A milestone is its number."}
	case s.Type == "first_sale": // hidden here is the sale without its money
	case s.Unit == unitPct:
		out[1] = ModeChoice{ID: Rounded, Why: "A percentage is shown as it is."}
		out[2] = ModeChoice{ID: Hidden, Why: "This card is its number."}
	case s.Type == "year": // the lists stand without the counts
	case s.Type == "customer_proof":
		out[2] = ModeChoice{ID: Hidden, Why: "This card is its numbers."}
	case s.Change == nil && len(s.Shares) == 0:
		out[2] = ModeChoice{ID: Hidden, Why: "With the number hidden there is nothing left to show: the change can’t be worked out."}
	}
	return out
}

func (s *Snapshot) allows(m Mode) bool {
	for _, c := range s.modes() {
		if c.ID == m {
			return c.OK
		}
	}
	return false
}

// DefaultMode: money and growth start without amounts, customers' numbers start rounded
func (s *Snapshot) DefaultMode() Mode {
	m := Exact
	switch {
	case s.Type == "revenue", s.Type == "growth", s.Type == "first_sale", s.Unit == unitMoney && s.Type != "milestone":
		m = Hidden
	case s.Unit == unitMoney, s.Type == "customer_proof":
		m = Rounded
	}
	if !s.allows(m) {
		return Rounded
	}
	return m
}

// money says the card shows an amount unless it is hidden
func (s *Snapshot) money() bool { return s.Unit == unitMoney || s.Amount > 0 }

func (s *Snapshot) words() *words { return &words{lang: s.Lang} }

func (s *Snapshot) face(m Mode) Face {
	w, l := s.words(), localeOf(s.Lang)
	f := Face{Mode: m, Label: s.Label, Line: s.Line}
	if s.Change != nil {
		f.Change, f.Dir = w.change(*s.Change)
		f.Versus = s.Period.Versus
	}
	f.Main = l.number(s.Value, s.Unit, s.Currency, m)
	if s.Type == "milestone" {
		// a round number reads better whole when it fits: 10,000
		if whole := l.grouped(int64(s.Value)); s.Value < 1e6 && len([]rune(whole)) <= 7 {
			f.Main = whole
		}
		if s.Unit == unitMoney {
			f.Main = l.number(s.Value, s.Unit, s.Currency, Exact)
		}
		f.Versus = w.count("in_days", s.Days)
		if s.Days == 1 {
			f.Versus = w.t("in_one_day")
		}
	}
	if s.Type == "first_sale" {
		f.Main = "1"
		if m != Hidden {
			money := l.number(s.Amount, unitMoney, s.Currency, m)
			if whole := l.grouped(int64(s.Amount)); m == Exact && s.Amount >= 1e4 && s.Amount < 1e6 {
				money = symbol(s.Currency) + whole
			}
			f.Stats = [][2]string{{money, ""}}
		}
		return f
	}
	if s.Type == "year" && m == Hidden && s.Change == nil {
		f.Main, f.Label = s.Period.Now, w.t("year")
		return f
	}
	if m == Hidden {
		f.isChg = true
		f.Main, f.Change = capital(f.Change), ""
		if s.Change == nil && len(s.Shares) > 0 {
			f.Main, f.Label = fmt.Sprintf("%d%%", int(s.Shares[0].Pct)), w.f("of_sales_from", s.Shares[0].Name)
			f.Dir, f.Versus = "", ""
		}
	} else {
		for _, x := range s.Supports {
			f.Stats = append(f.Stats, [2]string{l.number(x.V, x.Unit, s.Currency, m), x.Label})
		}
		if s.Type == "growth" && s.Prev != nil {
			now, before := first(s.Period.Now, s.Period.Label), first(s.Period.Before, "")
			f.Stats = [][2]string{{l.number(*s.Prev, s.Unit, s.Currency, m), before}, {f.Main, now}}
			f.Main, f.Change, f.isChg = capital(f.Change), "", true
		}
		if m == Exact && s.Type == "weekly" {
			top := 0.0
			for _, p := range s.Points {
				top = math.Max(top, p.V)
			}
			f.Best = l.number(top, s.Unit, s.Currency, m)
		}
	}
	f.Shares = s.Shares
	return f
}

// capital starts a line that stands alone: Down 12%
func capital(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return string(unicode.ToUpper(r[0])) + string(r[1:])
}

/* ── the layout ── */

type draft struct {
	low bool // drawing a plinth
	t   *typer
	els []El
	on  string      // the switch everything added now hangs on
	lit *[2]float64 // top and foot of the solid being built, which its dots run between
}

func (d *draft) add(e El) {
	e.under = d.low
	if d.on != "" {
		e.If = strings.TrimSpace(e.If + " " + d.on)
	}
	for _, v := range []*float64{&e.X, &e.Y, &e.W, &e.H, &e.Size, &e.PX, &e.PY} {
		*v = math.Round(*v*10) / 10
	}
	if e.T == "fade" { // whole lines, so two that meet leave no seam
		end := math.Round(e.Y + e.H)
		e.Y = math.Round(e.Y)
		e.H = end - e.Y
	}
	d.els = append(d.els, e)
}

func (d *draft) rect(x, y, w, h, r float64, c string) {
	d.add(El{T: "rect", X: x, Y: y, W: w, H: h, R: r, C: c})
}

// text puts a line down, made smaller to fit max; it gives the width it took
func (d *draft) text(s string, x, y, size, min float64, weight int, c, anchor string, max float64) float64 {
	return d.turned(s, x, y, size, min, weight, c, anchor, max, 0, 0, 0)
}

func tracking(weight int, size float64, s string) float64 {
	switch {
	case rtl(s), weight == wBrush:
		return 0 // joined letters stay joined
	case weight == wLoud:
		return -0.045
	case weight == wBig && size > 120:
		return -0.055
	case weight == wBig:
		return -0.03
	}
	return -0.012
}

func (d *draft) turned(s string, x, y, size, min float64, weight int, c, anchor string, max, rot, px, py float64) float64 {
	s = d.t.drawable(s)
	track := tracking(weight, size, s)
	s, size = d.t.fit(weight, size, min, track, s, max)
	d.add(El{T: "text", S: s, X: x, Y: y, Size: size, Weight: weight, C: c, Anchor: anchor, Track: track, Rot: rot, PX: px, PY: py})
	return d.t.wide(weight, size, track, s)
}

func f1(v float64) string { return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) }

type box struct{ x, y, w, h float64 }

// Design is how the owner wants it to look
type Design struct {
	Look  string
	Size  string
	Color string // the seed, as a hex: the photo look picks its picture by it
	Photo *Photo // only the poster and photo looks use it
	Slide int    // which picture of a set, from 1
}

// Photo is what the layout needs to know of the owner's picture
type Photo struct {
	Href string  // where the editor reads it
	Lum  float64 // how bright its brightest parts are, 0 to 1
}

// sheet is a card being laid out
type sheet struct {
	*draft
	s      *Snapshot
	f      Face
	w      *words
	z      size
	id     string
	in     box // inside the margins, clear of what apps cover
	wide   bool
	hosted bool
	link   string
	clear  bool // the scene has words on it
	photo  *Photo
	set    *set // fills the photo look
	cutout *set // and the poster's, smaller and nearer
}

// Layout places a snapshot in a look, at a size, in a mode. link is where it can be checked, as printed
func Layout(s *Snapshot, ds Design, m Mode, hosted bool, link string) Scene {
	z, ok := sizes[ds.Size]
	if !ok {
		ds.Size, z = "portrait", sizes["portrait"]
	}
	t := typers.Get().(*typer)
	defer typers.Put(t)
	c := &sheet{draft: &draft{t: t}, s: s, f: s.face(m), w: s.words(), z: z, id: ds.Size, wide: ds.Size == "wide", hosted: hosted, link: link, photo: ds.Photo, set: &sets[hueOf(ds.Color)], cutout: &cutouts[hueOf(ds.Color)]}
	W, H := float64(z.W), float64(z.H)
	c.in = box{z.pad, z.top, W - 2*z.pad, H - z.top - z.bottom}
	paper := "ground"
	var x *Slide
	if i := ds.Slide - 1; i >= 0 && i < len(s.Slides) && s.Slides[i].Kind != "card" {
		x = &s.Slides[i]
	}
	switch {
	case x != nil:
		c.f = s.says(*x, m)
		c.one(*x)
	case ds.Look == "chart":
		c.chart()
	case ds.Look == "scene":
		c.about()
	case ds.Look == "poster":
		c.poster()
	case ds.Look == "photo":
		paper = "dim"
		if c.photo != nil {
			paper = "shade"
		}
		c.full()
	default:
		c.number()
	}
	if c.w.rtl() {
		mirror(c.els, W)
	}
	return Scene{W: z.W, H: z.H, Paper: paper, Els: c.els}
}

// captioned lays the body out twice, with room for the owner's words and without, so typing them
// needs no question to the server. at is where the body ends
func (c *sheet) captioned(b box, size float64, ink string, body func(box)) {
	for _, on := range []string{"no-caption", "caption"} {
		c.on = on
		x := b
		if on == "caption" {
			x.h -= size * 1.9
		}
		body(x)
	}
	c.on = ""
	c.els = append(c.els, El{T: "text", Bind: "caption", If: "caption", X: b.x, Y: b.y + b.h - size*0.3, Size: size, Min: size * 0.6, Max: b.w, Weight: 500, C: ink, Anchor: "start", Track: -0.012})
}

// foot is the line at the bottom: ours, and small. It gives where the body above must end
func (c *sheet) foot(ink, eye string) float64 {
	fs := 25.0
	if c.wide {
		fs = 22
	}
	in, w := c.in, c.w
	mark := fs * 1.5
	foot := in.y + in.h
	base := foot - mark*0.5 + fs*0.36
	c.mark(in.x, foot-mark, mark, ink, eye)
	say := w.t("made")
	c.on = "no-link"
	c.text(say, in.x+mark+fs*0.5, base, fs, fs*0.7, 500, ink, "start", in.w*0.5)
	if c.hosted && !c.s.Sample { // a demo's numbers are made up: nothing to verify
		say = w.t("verified")
	}
	c.on = "link"
	took := c.text(say, in.x+mark+fs*0.5, base, fs, fs*0.7, 600, ink, "start", in.w*0.5)
	c.text(c.link, in.x+in.w, base, fs, fs*0.6, 500, ink, "end", in.w-took-mark-fs*1.5)
	c.on = ""
	return foot - mark
}

// name is the site and its days on one line of plain words, for the looks without pills
func (c *sheet) name(x, w, base, fs float64, ink, sub, tag, ontag string) {
	badge := func(at float64) float64 {
		if !c.s.Sample {
			return 0
		}
		return c.pill(c.w.t("sample"), at+fs*0.5, base-fs*1.04, fs*1.42, fs*0.72, 600, tag, ontag, w) + fs*0.5
	}
	most := w * 0.52
	if c.s.Sample {
		most = w * 0.36
	}
	c.on = strings.TrimSpace("site " + c.on)
	was := strings.TrimSpace(strings.TrimPrefix(c.on, "site"))
	took := c.text(c.s.Site, x, base, fs, fs*0.6, 600, ink, "start", most)
	took += badge(x + took)
	c.text(c.s.Period.Label, x+w, base, fs, fs*0.55, 500, sub, "end", w-took-fs)
	c.on = strings.TrimSpace("no-site " + was)
	badge(x + c.text(c.s.Period.Label, x, base, fs, fs*0.6, 600, ink, "start", w*0.6))
	c.on = was
}

// pill is words in a rounded box; it gives its width
func (d *draft) pill(s string, x, y, h, fs float64, weight int, ground, ink string, max float64) float64 {
	pad := h * 0.42
	s = d.t.drawable(s)
	track := tracking(weight, fs, s)
	s, fs = d.t.fit(weight, fs, fs*0.6, track, s, max-2*pad)
	w := d.t.wide(weight, fs, track, s)
	d.rect(x, y, w+2*pad, h, h/2, ground)
	d.add(El{T: "text", S: s, X: x + pad, Y: y + h/2 + fs*0.36, Size: fs, Weight: weight, C: ink, Anchor: "start", Track: track})
	return w + 2*pad
}

// mark is Clearlook's: a rounded square with an eye in it
func (d *draft) mark(x, y, s float64, c, eye string) {
	k := s / 52
	d.rect(x, y, s, s, 13*k, c)
	d.rect(x+10*k, y+13.5*k, 32*k, 25*k, 12.5*k, eye)
	d.rect(x+14*k, y+17.5*k, 24*k, 17*k, 8.5*k, c)
	d.rect(x+27.5*k, y+23*k, 6*k, 6*k, 3*k, eye)
}

/* ── shapes ── */

// hatch draws slanting lines inside a shape, as an architect shades one
func (d *draft) hatch(shape string, step, stroke float64, c string) {
	var s strings.Builder
	for _, l := range flatten(shape) {
		lo, hi := math.Inf(1), math.Inf(-1)
		for _, p := range l {
			lo, hi = math.Min(lo, p[0]+p[1]), math.Max(hi, p[0]+p[1])
		}
		// the lines are x + y = k, at the same places for every shape, so a row of bars lines up
		for k := math.Ceil(lo/step) * step; k < hi; k += step {
			var xs []float64
			for i, a := range l {
				b := l[(i+1)%len(l)]
				u, v := a[0]+a[1]-k, b[0]+b[1]-k
				if (u > 0) != (v > 0) {
					xs = append(xs, a[0]+(b[0]-a[0])*u/(u-v))
				}
			}
			sort.Float64s(xs)
			for i := 0; i+1 < len(xs); i += 2 {
				if xs[i+1]-xs[i] > 1 {
					fmt.Fprintf(&s, "M %s %s L %s %s ", f1(xs[i]), f1(k-xs[i]), f1(xs[i+1]), f1(k-xs[i+1]))
				}
			}
		}
	}
	if s.Len() > 0 {
		d.add(El{T: "path", D: strings.TrimSpace(s.String()), Stroke: stroke, C: c})
	}
}

func topOf(ls ...[]Point) float64 {
	t := 0.0
	for _, l := range ls {
		for _, p := range l {
			t = math.Max(t, p.V)
		}
	}
	return math.Max(t, 1)
}

// mirror turns the card round for a language read from the right. The lines of text themselves are
// not turned, so numbers and addresses still read left to right
func mirror(els []El, W float64) {
	for i := range els {
		e := &els[i]
		if e.art {
			continue
		}
		if e.Rot != 0 {
			e.Rot, e.PX = -e.Rot, W-e.PX
		}
		switch e.T {
		case "rect":
			e.X = W - e.X - e.W
		case "text":
			e.X = W - e.X
			switch e.Anchor {
			case "start":
				e.Anchor = "end"
			case "end":
				e.Anchor = "start"
			}
		case "path":
			f := strings.Fields(e.D)
			x := true
			for j, v := range f {
				n, err := strconv.ParseFloat(v, 64)
				if err != nil {
					x = true
					continue
				}
				if x {
					f[j] = f1(W - n)
				}
				x = !x
			}
			e.D = strings.Join(f, " ")
		}
	}
}
