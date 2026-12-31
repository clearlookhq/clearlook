package sharecards

import (
	"fmt"
	"math"
	"strings"
)

/* ─────────────────────────────────────────────────────────
 * THE LOOKS
 *   number   the card's own number, built as an object, and again below it
 *   chart    its days (or its sources) as blocks standing in a row
 *   scene    the thing it is about: windows and pointers, notes and coins, a climb to a flag
 *   poster   a picture cut to a shape, on the card's colour, with the number on a plate
 *   photo    white words on a picture that fills the card, with something real in front of them
 *   The first three share the words at the top, the dots and the dark at the foot.
 * ───────────────────────────────────────────────────────── */

// days is how long a milestone took
func (c *sheet) days() string {
	if c.s.Days == 1 {
		return c.w.t("one_day")
	}
	return c.w.count("n_days", c.s.Days)
}

// figure is the number itself, its feet at y; it gives the height of its figures
func (c *sheet) figure(x, y, w, size float64, weight int, ink string) float64 {
	track := tracking(weight, size, c.f.Main)
	s, size := c.t.fit(weight, size, 40, track, c.t.drawable(c.f.Main), w)
	// a big figure's own side room makes it look indented: pull it back to the edge. Read from the
	// right, the edge is its last figure's, which the tight spacing has already pulled over
	pull := 0.045
	if c.w.rtl() {
		pull = -0.02
	} else if strings.HasPrefix(s, "4") || strings.HasPrefix(s, "₦") { // these two have no side room
		pull = 0.01
	} else if strings.HasPrefix(s, "1") {
		pull = 0.025
	}
	c.add(El{T: "text", S: s, X: x - size*pull, Y: y, Size: size, Weight: weight, C: ink, Anchor: "start", Track: track})
	return size * 0.73
}

func (c *sheet) tall(w, size float64, weight int) float64 { // the height figure will take
	_, size = c.t.fit(weight, size, 40, tracking(weight, size, c.f.Main), c.t.drawable(c.f.Main), w)
	return size * 0.73
}

// pair is how long the time before stands beside this one, read off the change on the card, so it
// tells nobody more than the words do
func (c *sheet) pair() (float64, bool) {
	if c.s.Change == nil || !c.f.isChg && c.f.Change == "" {
		return 0, false
	}
	k := 1 + math.Round(*c.s.Change)/100
	if k <= 0.05 || k > 20 {
		return 0, false
	}
	return 1 / k, true
}

// two breaks words over two lines when one is too narrow for them
func (c *sheet) two(s string, weight int, fs, max float64) []string {
	s = c.t.drawable(s)
	words := strings.Fields(s)
	if c.t.wide(weight, fs, -0.012, s) <= max || len(words) < 2 {
		return []string{s}
	}
	best, at := math.Inf(1), 1
	for i := 1; i < len(words); i++ {
		a, b := c.t.wide(weight, fs, -0.012, strings.Join(words[:i], " ")), c.t.wide(weight, fs, -0.012, strings.Join(words[i:], " "))
		if m := math.Max(a, b); m < best {
			best, at = m, i
		}
	}
	return []string{strings.Join(words[:at], " "), strings.Join(words[at:], " ")}
}

// words are what a drawn card says, top left; it gives where the picture may start
func (c *sheet) says() (y, right float64) {
	// the ground first: a few dots at the top, where the words are, and more towards the foot
	c.add(El{T: "rect", W: float64(c.z.W), H: float64(c.z.H), C: "ground", art: true, Dots: &Dots{"speck", 0, float64(c.z.H), 0.04, 0.5}})
	in, f := c.in, c.f
	fs, big, sub, w := 31.0, 124.0, 37.0, in.w
	if c.wide {
		fs, big, sub, w = 24, 88, 27, in.w*0.5
	}
	if c.id == "square" {
		fs, big, sub = 28, 100, 32
	}
	c.name(in.x, w, in.y+fs*0.8, fs, "hi", "quiet", "a1", "ona1")
	label, versus := f.Label, f.Versus
	y = in.y + fs*0.8 + big*1.22
	if c.wide {
		y += 14
	}
	track := tracking(wBig, big, f.Main)
	main, ms := c.t.fit(wBig, big, 40, track, c.t.drawable(f.Main), w)
	c.add(El{T: "text", S: main, X: in.x - ms*0.04, Y: y, Size: ms, Weight: wBig, C: "hi", Anchor: "start", Track: track})
	y += big * 1.0
	step := big * 0.9
	if c.w.rtl() {
		step = big * 1.06
	}
	for i, l := range c.twoAt(label, wBig, big*0.94, w) {
		if i > 0 {
			y += step
		}
		c.text(l, in.x-2, y, big*0.94, big*0.4, wBig, "lo", "start", w)
	}
	y += sub * 1.75
	if c.w.rtl() { // these letters hang lower
		y += sub * 0.5
	}
	line := strings.TrimSpace(f.Change + " " + versus)
	if f.Change == "" && versus == "" {
		line = f.Line
	}
	if line != "" {
		c.text(line, in.x, y, sub, sub*0.6, 500, "hi", "start", w)
		y += sub * 1.45
	}
	if len(f.Stats) > 0 && !f.isChg && c.s.Type != "growth" {
		var l []string
		for _, x := range f.Stats {
			l = append(l, strings.TrimSpace(x[0]+" "+x[1]))
		}
		c.text(strings.Join(l, " · "), in.x, y, sub, sub*0.6, 500, "quiet", "start", w)
		y += sub * 1.45
	}
	c.els = append(c.els, El{T: "text", Bind: "caption", If: "caption", X: in.x, Y: math.Round(y), Size: sub, Min: sub * 0.6, Max: w, Weight: 500, C: "hi", Anchor: "start", Track: -0.012})
	return y - sub*0.4, in.x + w
}

// beside is the picture's side of a wide card: the side the words don't start from. mirror leaves
// pictures as they are drawn, so a card read from the right has to ask for the left here
func (c *sheet) beside(x, y, w, h float64) box {
	if c.w.rtl() {
		x = float64(c.z.W) - x - w
	}
	return box{x, y, w, h}
}

// twoAt: a long name takes two lines before it gets small
func (c *sheet) twoAt(s string, weight int, fs, max float64) []string {
	s = c.t.drawable(s)
	if c.t.wide(weight, fs, tracking(weight, fs, s), s) <= max*1.25 {
		return []string{s}
	}
	return c.two(s, weight, fs, max)
}

// finish lays our line at the foot: on a dark that rises into the picture, or in a
// story, where the picture goes on below it behind the app's own buttons, in a bar of its own
func (c *sheet) finish() {
	W, H := float64(c.z.W), float64(c.z.H)
	if c.id == "story" {
		was := c.in
		h := 88.0
		c.rect(was.x-14, was.y+was.h-h, was.w+28, h, h/2, "night")
		c.in = box{was.x + 12, was.y, was.w - 24, was.h - 25}
		c.foot("white", "night")
		c.in = was
		return
	}
	foot := c.in.y + c.in.h
	from := foot - 250
	if c.wide {
		from = foot - 150
	}
	c.add(El{T: "fade", Y: from, W: W, H: foot - 52 - from, C: "night", O2: 0.9, O: 0.001})
	c.add(El{T: "fade", Y: foot - 52, W: W, H: H - foot + 52, C: "night", O: 0.9, O2: 0.97})
	c.foot("white", "night")
}

// made is the number as it is built: short enough to be big
func (c *sheet) made() string {
	s := c.t.drawable(c.f.Main)
	if c.f.isChg && c.s.Change != nil && math.Abs(*c.s.Change) >= 1 && *c.s.Change < 1000 {
		s = fmt.Sprintf("%d%%", int(math.Round(math.Abs(*c.s.Change))))
		if *c.s.Change > 0 {
			s = "+" + s
		}
	}
	return s
}

/* ── number ── */

const slope = 0.36 // how fast a line of letters climbs to the right

func (c *sheet) number() {
	W, H := float64(c.z.W), float64(c.z.H)
	top, right := c.says()
	s := c.made()
	one, w1 := c.letters(wLoud, 100, s)
	w1 /= 100
	_, y0, _, y1 := bounds(one.lines())
	up, down := -y0/100, math.Max(0, y1/100) // over and under its feet
	const push = 0.5
	b := box{0, top, W, H - top}
	if c.wide {
		b = c.beside(right-10, 60, W-right+10, H-60)
	}
	k := (b.w * 0.97) / (w1*0.95 + push*0.5)
	room := b.h * 0.8
	if c.id == "story" {
		room = b.h * 0.62
	}
	if c.wide {
		room = b.h * 0.86
	}
	k = math.Min(k, room/(up+down+w1*0.95*slope+push*0.4))
	if c.wide {
		k = math.Min(k, 420)
	}
	deep := pt{-push * k, -push * k * 0.42}
	full := w1*0.95*k + push*k*0.5
	x := b.x + (b.w-full)/2 + push*k*0.42
	y := b.y + (up+w1*0.95*slope)*k + push*k*0.42
	if spare := b.y + b.h - y - down*k; c.wide && spare > 0 {
		y += spare * 0.3
	}
	row := func(x, y float64, r ramp) {
		c.solid(one.to(plane{0.95 * k / 100, -0.95 * slope * k / 100, 0, k / 100, x, y}), deep, r)
	}
	c.props(b, "behind")
	row(x, y, rampOf("a"))
	step := (up+down)*k + push*k*0.42 + k*0.05
	mats := []ramp{rampOf("b"), rampOf("a")}
	for i := 0; i < 3; i++ {
		yy := y + step*float64(i+1)
		if yy-(up+w1*0.95*slope)*k-push*k*0.42 > H {
			break
		}
		row(x+W*0.05*float64(i+1), yy, mats[i%2])
	}
	c.props(b, "front")
	c.finish()
}

// props are the small things round a picture; where is behind it or in front
func (c *sheet) props(b box, where string) {
	at := func(u, v float64) (float64, float64) { return b.x + u*b.w, b.y + v*b.h }
	u := math.Min(b.w, b.h*1.1) / 1000
	sprig := func(x, y, turn, size float64, n int) {
		p, q := at(x, y)
		c.sprig(move(p, q).in(rotate(turn)).in(scale(size*u)), "leaf", "rib", n)
	}
	arrow := func(x, y, size, turn float64, r ramp) {
		p, q := at(x, y)
		k := size * u
		c.solid(pointer().to(move(p, q).in(rotate(turn)).in(scale(k))), pt{-0.16 * k, 0.1 * k}, r)
	}
	if where == "behind" {
		p, q := at(0.93, 0.05)
		c.star(p, q, 20*u, 0.3, "g1")
		p, q = at(0.06, 0.16)
		c.star(p, q, 13*u, 0.3, "c3")
		p, q = at(0.78, 0.0)
		c.curl(p, q, 22*u, 30, "c3")
		return
	}
	if where == "leaves" {
		sprig(-0.04, 1.0, 44, 2.1, 5)
		sprig(1.05, 1.06, -42, 2.1, 5)
		return
	}
	if where == "low" { // a chart's names stay clear
		sprig(-0.03, 1.02, 40, 2.3, 5)
		sprig(1.04, 1.08, -40, 2.3, 5)
	} else {
		sprig(-0.02, 0.86, 48, 2.7, 5)
		sprig(1.03, 0.98, -42, 2.9, 5)
		arrow(0.74, 0.62, 92, 0, rampOf("c"))
	}
	arrow(0.07, 0.17, 62, -14, rampOf("g"))
	for _, s := range [][4]float64{{0.33, 0.48, 44, 0.07}, {0.9, 0.42, 34, 0.07}, {0.55, 0.8, 40, 0.07}} {
		p, q := at(s[0], s[1])
		c.star(p, q, s[2]*u, s[3], "white")
	}
	for i, s := range [][3]float64{{0.03, 0.3, 200}, {0.95, 0.28, 70}, {0.47, 0.64, 130}} {
		p, q := at(s[0], s[1])
		c.curl(p, q, 20*u, s[2], []string{"c3", "g1", "b1"}[i])
	}
}

/* ── chart ── */

type post struct {
	v          float64
	under, top string
}

func (c *sheet) posts() (l []post, best int) {
	s, f := c.s, c.f
	// what visitors did next stands beside them. Countries aren't people, so they don't
	near := func(v float64) float64 { // rounded cards give away no more in a block than in words
		if f.Mode == Exact || v < 1 {
			return v
		}
		p := math.Pow(10, math.Floor(math.Log10(v)))
		return math.Floor(v/p) * p
	}
	if (s.Type == "customer_proof" || s.Type == "weekly" && len(s.Points) < 3) && len(f.Stats) == len(s.Supports) && !f.isChg {
		for i, x := range s.Supports {
			if x.Label != c.w.t("countries") && x.Unit == unitCount {
				l = append(l, post{near(x.V), x.Label, f.Stats[i][0]})
			}
		}
		if len(l) > 0 {
			return append([]post{{near(s.Value), f.Label, f.Main}}, l...), 0
		}
	}
	switch {
	case s.Type == "growth" && s.Prev != nil && len(f.Stats) == 2:
		return []post{{*s.Prev, f.Stats[0][1], f.Stats[0][0]}, {s.Value, f.Stats[1][1], f.Stats[1][0]}}, 1
	case len(f.Shares) > 1:
		for _, x := range f.Shares {
			l = append(l, post{x.Pct, x.Name, fmt.Sprintf("%d%%", int(x.Pct))})
		}
		return l, 0
	case len(s.Points) > 2:
		ps := s.Points
		for len(ps) > 14 { // two days to a block until they are wide enough to be blocks
			var half []Point
			for i := 0; i+1 < len(ps); i += 2 {
				half = append(half, Point{V: ps[i].V + ps[i+1].V})
			}
			ps = half
		}
		for i, p := range ps {
			l = append(l, post{p.V, p.Label, ""})
			if p.V >= l[best].v {
				best = i
			}
		}
		if len(ps) == len(s.Points) {
			l[best].top = f.Best
		}
		return l, best
	}
	if before, ok := c.pair(); ok {
		p := s.Period
		return []post{{math.Min(1, before), p.Before, ""}, {math.Min(1, 1/before), first(p.Now, p.Label), ""}}, 1
	}
	return nil, 0
}

func (c *sheet) chart() {
	if c.s.Type == "uptime" && len(c.s.Points) > 0 {
		c.object(c.wall)
		return
	}
	l, best := c.posts()
	if len(l) == 0 { // nothing to measure: no made-up bars
		c.object(c.steps)
		return
	}
	W, H := float64(c.z.W), float64(c.z.H)
	top, right := c.says()
	b := box{0, top, W, c.in.y + c.in.h - 20 - top}
	if c.wide {
		b = c.beside(right-10, 70, W-right+10, c.in.y+c.in.h-90)
	}
	if c.id == "story" {
		b.h -= 40
	}
	c.props(b, "behind")
	const tilt = 0.22
	n := float64(len(l))
	span := b.w * 0.86
	push := math.Min(span/n*0.62, b.w*0.15)
	deep := pt{-push, -push * 0.42}
	x0 := b.x + (b.w-span)/2 + push*0.5
	y0 := b.y + b.h - 96 // the plinth's lower left corner
	if c.wide {
		y0 = b.y + b.h - 40
	}
	at := plane{1, -tilt, 0, 1, x0, y0}
	base := math.Min(84, b.h*0.12)
	// the plinth, long enough to run off the foot of the card
	c.solid(poly(pt{-span * 0.03, -base}, pt{span * 1.03, -base}, pt{span * 1.03, H}, pt{-span * 0.03, H}).to(at), pt{deep[0] * 1.25, deep[1] * 1.25}, rampOf("b"))
	if c.id == "story" { // the stone goes on under our line: the number is cut into it
		c.face(c.f.Main, at, span/2, c.in.y+c.in.h+330-y0, span*0.94, 300, wLoud, "b2")
	}
	most := 1e-9
	for _, p := range l {
		most = math.Max(most, p.v)
	}
	// as tall as leaves every block, climbing with the plinth, under the words
	tall := math.Inf(1)
	for i, p := range l {
		over := y0 - base - b.y - push*0.42 - 24 - (float64(i)+1)/n*span*tilt
		tall = math.Min(tall, over/math.Max(0.05, p.v/most))
	}
	tall = math.Max(tall, b.h*0.3)
	gap := span / n * 0.16
	w := span/n - gap
	for i := len(l) - 1; i >= 0; i-- { // from the right: each stands before the push of the next
		p := l[i]
		x := float64(i)*(w+gap) + gap/2
		h := math.Max(tall*0.05, p.v/most*tall)
		// each rises as high as its number, whatever the slope
		m := ramp{"a1", "a2", "a3", "a4"}
		if i == best {
			m = rampOf("g")
		}
		r := math.Min(w*0.2, h*0.4)
		o := &outliner{}
		o.MoveTo(x, -base)
		o.LineTo(x, -base-h+r)
		o.CubeTo(x, -base-h+r*0.45, x+r*0.45, -base-h, x+r, -base-h)
		o.LineTo(x+w-r, -base-h)
		o.CubeTo(x+w-r*0.45, -base-h, x+w, -base-h+r*0.45, x+w, -base-h+r)
		o.LineTo(x+w, -base)
		o.ClosePath()
		c.solid(o.s.to(at), deep, m)
		if p.top != "" {
			size := math.Min(w*0.36, 84)
			if h > size*1.5 {
				c.face(p.top, at, x+w/2, -base-h+size*1.25, w*0.8, size, wLoud, "on"+m[0])
			} else { // too low to write on: with its name, under it
				p.under = strings.TrimSpace(p.top + " " + p.under)
			}
		}
		if p.under != "" {
			c.face(p.under, at, x+w/2, -base*0.36, w+gap*0.5, math.Min(38, base*0.46), 600, "onb1")
		}
	}
	c.props(b, "low")
	c.finish()
}

// face writes on a surface, its middle at x, y
func (c *sheet) face(s string, m plane, x, y, max, size float64, weight int, ink string) {
	s = c.t.drawable(s)
	s, size = c.t.fit(weight, size, 13, tracking(weight, size, s), s, max)
	l, w := c.letters(weight, size, s)
	c.art(l.to(m.in(move(x-w/2, y))), ink)
}

/* ── scene ── */

func (c *sheet) about() {
	c.clear = c.s.Type == "first_sale"
	c.object(func(f floor) {
		switch {
		case c.s.Type == "launch":
			c.rocket(f)
		case c.s.Type == "first_sale":
			c.receipt(f)
		case c.s.Type == "uptime":
			c.servers(f)
		case c.s.Type == "app":
			c.phone(f)
		case c.s.Type == "milestone":
			c.climb(f)
		case c.s.Type == "revenue", c.s.Unit == unitMoney && c.s.Type != "growth":
			c.money(f)
		case c.s.Type == "growth":
			c.rise(f)
		case c.s.Type == "customer_proof":
			c.counter(f)
		default:
			c.windows(f)
		}
	})
}

// object fills the room under the words with one drawing
func (c *sheet) object(draw func(floor)) {
	W, H := float64(c.z.W), float64(c.z.H)
	top, right := c.says()
	b := box{0, top, W, H - top}
	// drawn once to see how big it is, then to fill the room there is
	was := c.els
	c.els = nil
	draw(floor{c.draft, 0, 0, 100})
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, e := range c.els {
		if c.clear && e.under {
			continue
		}
		a, b, c, d := bounds(flatten(e.D))
		x0, y0, x1, y1 = math.Min(x0, a), math.Min(y0, b), math.Max(x1, c), math.Max(y1, d)
	}
	c.els = was
	b.h = H - top
	if c.wide {
		b = c.beside(right-20, 24, W-right+40, H+10)
	}
	if c.clear { // what is written on it has to be read: all of it stays over our line
		foot := c.in.y + c.in.h - 78
		if c.id == "story" {
			foot = c.in.y + c.in.h - 120
		}
		b = box{30, top, W - 60, foot - top}
		if c.wide {
			b = c.beside(right+10, 64, W-right-40, foot-64)
		}
		c.props(b, "behind")
		k := math.Min(b.w/(x1-x0), b.h/(y1-y0))
		draw(floor{c.draft, b.x + b.w/2 - (x0+x1)/2*k, b.y + (b.h-(y1-y0)*k)*0.6 - y0*k, 100 * k})
		c.props(box{0, top, W, H - top - 60}, "leaves")
		c.finish()
		return
	}
	c.props(b, "behind")
	k := math.Min(b.w*1.1/(x1-x0), b.h*1.2/(y1-y0))
	f := floor{c.draft, b.x + b.w/2 - (x0+x1)/2*k, b.y - y0*k, 100 * k}
	if spare := b.h*1.02 - (y1-y0)*k; spare > 0 {
		f.y += spare * 0.55
	}
	draw(f)
	c.props(b, "front")
	f.x, f.y = b.x+b.w/2, b.y+b.h/2
	k = math.Min(b.w/1000, b.h/900)
	u := k
	for i, s := range [][4]float64{{-330, -210, 40, 0.07}, {370, -60, 46, 0.07}, {-60, 330, 38, 0.07}, {250, -330, 22, 0.3}, {-420, 60, 16, 0.3}} {
		ink := "white"
		if i > 2 {
			ink = "g1"
		}
		c.star(f.x+s[0]*u, f.y+s[1]*u, s[2]*u, s[3], ink)
	}
	c.finish()
}

// window is a page standing on the floor, turned to the right; its face is drawn by in, 0 to w and -h to 0
func (f floor) window(x, y, z, w, h, thick float64, r ramp, in func(plane)) {
	m := f.right(x, y, z)
	back := f.at(-thick, 0, 0)
	o := f.at(0, 0, 0)
	f.solid(rounded(0, -h, w, h, 0.16).to(m), pt{back[0] - o[0], back[1] - o[1]}, r)
	in(m)
}

func (c *sheet) windows(f floor) {
	page := func(x, y, z, w, h float64, r ramp, bar string, body func(plane)) {
		f.window(x, y, z, w, h, 0.42, r, func(m plane) {
			c.art(rounded(0.14, -h+0.14, w-0.28, 0.42, 0.12).to(m), bar)
			for i, k := range []string{"c3", "g3", "b1"} {
				c.art(disc(0.4+float64(i)*0.26, -h+0.35, 0.075).to(m), k)
			}
			body(m)
		})
	}
	text := func(m plane, x, y, w float64, n int, ink string) {
		for i := 0; i < n; i++ {
			q := w
			if i == n-1 {
				q = w * 0.6
			}
			c.art(rounded(x, y+float64(i)*0.32, q, 0.13, 0.065).to(m), ink)
		}
	}
	page(-3.1, 2.1, -0.4, 4.6, 3.7, rampOf("b"), "b3", func(m plane) {
		c.art(rounded(0.3, -2.9, 1.8, 1.3, 0.12).to(m), "b2")
		text(m, 2.4, -2.85, 1.8, 4, "b3")
		text(m, 0.3, -1.3, 3.9, 3, "b3")
	})
	page(-0.6, 3.3, -2.1, 5.2, 4.0, rampOf("a"), "a3", func(m plane) {
		l := c.s.Points
		if n := len(l); n > 2 && n <= 14 { // the days themselves
			top := topOf(l)
			w := 4.5 / float64(n)
			for i, p := range l {
				h := math.Max(0.08, p.V/top*2.1)
				ink := "a3"
				if p.V == top {
					ink = "c3"
				}
				c.art(rounded(0.36+float64(i)*w, -0.45-h, w*0.74, h, 0.07).to(m), ink)
			}
			return
		}
		c.art(rounded(0.36, -2.95, 2.1, 1.5, 0.12).to(m), "a2")
		c.art(five(0.5).to(m.in(move(1.41, -2.18))), "g3")
		text(m, 2.75, -2.9, 2.05, 4, "a3")
		text(m, 0.36, -1.1, 4.4, 3, "a3")
	})
	// the one who came to look
	arrow := func(x, y, z, size float64, r ramp) {
		p := f.at(x, y, z)
		k := size * f.k
		c.solid(pointer().to(plane{c30 * k, -s30 * k * 0.5, 0, k, p[0], p[1]}), pt{-0.2 * k, -0.14 * k}, r)
	}
	arrow(3.3, 2.3, 0.3, 2.3, rampOf("c"))
	arrow(-1.7, 2.6, 2.9, 1.0, rampOf("g"))
	arrow(2.6, -1.2, 1.6, 1.0, rampOf("g"))
}

// steps up to a flag: what a chart shows when there are no days to measure
func (c *sheet) steps(f floor) {
	mats := []ramp{rampOf("b"), rampOf("a"), rampOf("b"), rampOf("a")}
	const n = 4
	// steps up and away, the flag on the last
	for i := n - 1; i >= 0; i-- {
		h := 1.1 + float64(i)*1.15
		f.block(-1.9, 2.6-float64(i)*1.55, -4.6, 3.8, 1.55, h+2, mats[i])
	}
	top := -4.6 + 1.1 + 3*1.15 + 2
	x, y := 0.0, 2.6-3*1.55+0.75
	foot := f.at(x, y, top)
	f.coin(x, y, top, 0.5, 0.14, rampOf("g"), rampOf("c"), "")
	c.solid(rounded(foot[0]-0.05*f.k, foot[1]-3.1*f.k, 0.12*f.k, 3.05*f.k, 0.05*f.k), pt{-0.07 * f.k, -0.02 * f.k}, rampOf("g"))
	fl := &outliner{}
	fl.MoveTo(0, 0)
	fl.CubeTo(0.7, -0.5, 1.2, 0.35, 2.1, -0.15)
	fl.LineTo(1.75, 0.55)
	fl.LineTo(2.1, 1.15)
	fl.CubeTo(1.2, 1.65, 0.7, 0.8, 0, 1.3)
	fl.ClosePath()
	m := move(foot[0]+0.07*f.k, foot[1]-3.05*f.k).in(scale(f.k))
	c.solid(fl.s.to(m), pt{-0.16 * f.k, -0.1 * f.k}, rampOf("c"))
	c.art(five(0.36).to(m.in(move(0.82, 0.6))), "c3")
	// what was passed on the way up
	for i := 0; i < 3; i++ {
		p := f.at(1.9, 3.75-float64(i)*1.55, -4.6+0.55+3.1+float64(i)*1.15-0.75)
		c.art(five(0.3*f.k).to(move(p[0]-0.0*f.k, p[1]).in(plane{c30, -s30, 0, 1, 0, 0})), mats[i][3])
	}
	for i, s := range [][3]float64{{-3.4, -1.6, 20}, {3.3, -2.6, 80}, {-2.5, -3.3, 140}, {3.7, 0.2, 40}, {-3.9, 0.9, 100}, {2.2, -4.0, 10}} {
		c.curl(f.x+s[0]*f.k, f.y+s[1]*f.k, 0.24*f.k, s[2], []string{"c3", "g1", "a3"}[i%3])
	}
}

func (c *sheet) climb(f floor) {
	a, b, g, k := rampOf("a"), rampOf("b"), rampOf("g"), f.k
	// a stand in two steps
	f.block(-2.7, -2.7, -7.2, 5.4, 5.4, 3.0, b)
	f.block(-1.9, -1.9, -4.2, 3.8, 3.8, 1.0, a)
	// the cup on it, turned a little to the right
	o := f.at(0.5, 0.5, -3.2)
	m := plane{0.96 * k, -0.2 * k, 0, k, o[0] - 0.1*k, o[1] - 0.1*k}
	deep := pt{-0.62 * k, -0.2 * k}
	ear := func(side, w float64, at plane, ink string) {
		l := []pt{{side * 1.5, -5.35}, {side * 2.95, -5.5}, {side * 2.75, -3.5}, {side * 1.0, -3.05}}
		for i := range l {
			l[i] = at.at(l[i])
		}
		c.line(fmt.Sprintf("M %s %s C %s %s %s %s %s %s", f1(l[0][0]), f1(l[0][1]), f1(l[1][0]), f1(l[1][1]), f1(l[2][0]), f1(l[2][1]), f1(l[3][0]), f1(l[3][1])), w*k, ink)
	}
	back := move(deep[0]*0.62, deep[1]*0.62).in(m)
	for _, side := range []float64{-1, 1} {
		for t := 0.0; t <= 1; t += 0.2 {
			ear(side, 0.36, move(deep[0]*0.3*(1-t), deep[1]*0.3*(1-t)).in(back), "g3")
		}
		ear(side, 0.36, move(-deep[0]*0.06, -deep[1]*0.06).in(back), "g1")
	}
	cup := &outliner{}
	cup.MoveTo(-1.75, -6.0)
	cup.LineTo(1.75, -6.0)
	cup.CubeTo(1.75, -3.9, 1.35, -2.75, 0.34, -2.45)
	cup.LineTo(0.34, -1.35)
	cup.CubeTo(0.5, -0.95, 1.05, -0.9, 1.15, -0.5)
	cup.LineTo(1.15, 0)
	cup.LineTo(-1.15, 0)
	cup.LineTo(-1.15, -0.5)
	cup.CubeTo(-1.05, -0.9, -0.5, -0.95, -0.34, -1.35)
	cup.LineTo(-0.34, -2.45)
	cup.CubeTo(-1.35, -2.75, -1.75, -3.9, -1.75, -6.0)
	cup.ClosePath()
	c.solid(cup.s.to(m), deep, g)
	shine := &outliner{} // the light down its side
	shine.MoveTo(-1.42, -5.68)
	shine.LineTo(-0.98, -5.68)
	shine.CubeTo(-0.95, -4.5, -0.8, -3.6, -0.5, -3.05)
	shine.CubeTo(-1.1, -3.5, -1.4, -4.5, -1.42, -5.68)
	shine.ClosePath()
	c.art(shine.s.to(m), "g2")
	c.solid(five(0.78).to(m.in(move(0.18, -4.45))), pt{-0.16 * k, -0.06 * k}, rampOf("c"))
	// ribbons of paper coming down
	for i, q := range [][4]float64{{-3.9, -4.6, 0.42, 20}, {3.7, -5.4, 0.46, 80}, {-3.2, -1.2, 0.36, 140}, {4.1, -1.4, 0.4, 40}, {-4.6, 1.2, 0.36, 100}, {2.9, -7.4, 0.36, 10}, {-2.4, -7.2, 0.4, 60}} {
		c.curl(f.x+q[0]*k, f.y+q[1]*k+3*k, q[2]*k, q[3], []string{"c3", "g1", "a3"}[i%3])
	}
	for i, q := range [][3]float64{{-3.6, -0.4, 24}, {3.5, 0.3, -18}, {4.4, -3.4, 30}, {-4.5, -2.3, -30}} {
		p := move(f.x+q[0]*k, f.y+q[1]*k+k).in(rotate(q[2]))
		c.art(rounded(-0.28*k, -0.13*k, 0.56*k, 0.26*k, 0.05*k).to(p), []string{"g1", "c3", "a3", "b3"}[i])
	}
}

func (c *sheet) money(f floor) {
	sign := []rune(symbol(first(c.s.Currency, "USD")))
	s := string(sign)
	if len(sign) > 2 {
		s = string(sign[:1])
	}
	m, band := rampOf("m"), rampOf("g")
	f.notes(-3.9, -2.6, -3.0, 4.3, 2.3, 1.15, m, band)
	f.notes(-3.4, -2.5, -1.85, 4.3, 2.3, 1.15, m, rampOf("a"))
	f.notes(-1.5, 0.5, -3.3, 4.6, 2.5, 1.25, m, band)
	f.notes(-1.1, 0.4, -2.05, 4.6, 2.5, 1.25, m, rampOf("a"))
	f.notes(-1.6, 0.55, -0.8, 4.6, 2.5, 1.25, m, band)
	f.coin(0.7, 1.8, 0.45, 1.25, 0.42, rampOf("a"), rampOf("c"), s)
	for i := 0; i < 4; i++ {
		f.coin(4.1, 1.5, -3.4+float64(i)*0.36, 0.95, 0.34, rampOf("g"), rampOf("c"), map[bool]string{true: s}[i == 3])
	}
	for i := 0; i < 2; i++ {
		f.coin(1.3, 4.5, -3.2+float64(i)*0.36, 0.95, 0.34, rampOf("b"), rampOf("c"), map[bool]string{true: s}[i == 1])
	}
	// one in the air, and a note
	p := f.at(-2.9, 0.9, 3.0)
	c.flip(p[0], p[1], 0.95*f.k, -22, rampOf("a"), rampOf("c"), s)
	p = f.at(1.9, -2.9, 2.2)
	c.flip(p[0], p[1], 0.7*f.k, 24, rampOf("g"), rampOf("c"), s)
}

// flip is a coin in the air, its face striped and its sign standing off it
func (c *sheet) flip(x, y, r, turn float64, m, sign ramp, s string) {
	q := move(x, y).in(rotate(turn)).in(plane{1, 0, 0, 0.66, 0, 0})
	deep := pt{0.12 * r, 0.3 * r}
	c.solid(disc(0, 0, r).to(q), deep, ramp{m[0], m[2], m[3], m[3]})
	for i := -3; i <= 3; i += 2 { // bands across
		a, b := float64(i)*r/4.2-r/8.4, float64(i)*r/4.2+r/8.4
		u, v := math.Sqrt(math.Max(0, r*r-a*a)), math.Sqrt(math.Max(0, r*r-b*b))
		c.art(poly(pt{-u, a}, pt{u, a}, pt{v, b}, pt{-v, b}).to(q), m[2])
	}
	l, w := c.letters(wLoud, r*1.15/math.Max(1, float64(len([]rune(s)))*0.7), s)
	c.solid(l.to(q.in(move(-w/2, r*0.4))), pt{0.1 * r, 0.14 * r}, sign)
}

func (c *sheet) rise(f floor) {
	// an arrow climbing out of steps
	for i := 3; i >= 0; i-- {
		h := 0.9 + float64(i)*0.95
		f.block(-1.2, 3.2-float64(i)*1.7, -4.4, 2.6, 1.5, h+1.2, []ramp{rampOf("b"), rampOf("a"), rampOf("b"), rampOf("a")}[i])
	}
	p := f.at(-0.2, 4.2, 1.2)
	k := f.k
	m := plane{0.95 * k, -0.36 * k, 0, k, p[0] - 0.4*k, p[1] + 0.6*k}
	a := poly(pt{0, 0}, pt{1.9, -1.5}, pt{2.9, -0.7}, pt{4.6, -2.3}, pt{3.9, -2.95}, pt{6.3, -3.4}, pt{6.1, -1.05}, pt{5.4, -1.65}, pt{3.0, 0.75}, pt{1.95, -0.1}, pt{0.75, 0.85})
	c.solid(a.to(m), pt{-0.75 * k, -0.32 * k}, rampOf("g"))
	c.flip(f.x-3.2*k, f.y-1.9*k, 0.7*k, -20, rampOf("a"), rampOf("b"), "+")
}

func (c *sheet) counter(f floor) {
	// a bag on the counter, and what people say of it
	f.block(-4.4, -2.2, -5.2, 7.4, 6.4, 1.9, rampOf("b"))
	h := func(x, y float64, r ramp) { // the handles, behind and before
		a, b, t := f.at(x, y, -0.4), f.at(x+1.2, y, -0.4), 1.5*f.k
		c.line(fmt.Sprintf("M %s %s C %s %s %s %s %s %s", f1(a[0]), f1(a[1]), f1(a[0]), f1(a[1]-t), f1(b[0]), f1(b[1]-t), f1(b[0]), f1(b[1])), 0.16*f.k, r[3])
	}
	h(-1.4, -0.7, rampOf("g"))
	f.block(-2.1, -0.9, -3.3, 2.7, 2.1, 3.0, rampOf("a"))
	h(-1.4, 0.95, rampOf("g"))
	m := f.right(0.6, 1.2, -3.3)
	c.art(five(0.62).to(m.in(move(1.05, -1.5))), "g1")
	lm := f.left(-2.1, 1.2, -3.3)
	for i := 0; i < 5; i++ {
		c.art(poly(pt{0.14 + float64(i)*0.54, -3.0}, pt{0.38 + float64(i)*0.54, -3.0}, pt{0.38 + float64(i)*0.54, 0}, pt{0.14 + float64(i)*0.54, 0}).to(lm), "a3")
	}
	f.block(1.3, 0.9, -3.3, 1.2, 1.2, 1.1, rampOf("c"))
	f.coin(1.9, 3.1, -3.3, 0.7, 0.3, rampOf("g"), rampOf("c"), "")
	say := func(x, y, size, turn float64, r ramp, in func(plane)) {
		k := size * f.k
		q := move(f.x+x*f.k, f.y+y*f.k).in(plane{0.96 * k, turn * k, 0, k, 0, 0})
		c.solid(bubble().to(q), pt{-0.09 * k, -0.07 * k}, r)
		in(q)
	}
	stars := func(q plane) {
		for i := 0; i < 5; i++ {
			c.art(five(0.085).to(q.in(move(0.16+float64(i)*0.17, 0.34))), "g3")
		}
	}
	say(0.5, -3.3, 3.5, -0.24, rampOf("c"), stars)
	say(-4.2, -2.6, 2.6, -0.24, rampOf("g"), func(q plane) { c.art(heart().to(q.in(move(0.32, 0.15)).in(scale(0.36))), "a4") })
}

/* ── poster: a picture cut to a shape, on the card's colour ──
 *   ground   the colour wall to wall, our mark very large in it, a fine line round the edge
 *   window   the picture, with a bite out of its corner, and what stands in it coming out of the top
 *   plate    the number, sitting in the bite
 *   tag      what changed, on a scalloped label over the place where they meet
 * ── */

func (c *sheet) poster() {
	W, H := float64(c.z.W), float64(c.z.H)
	// our mark, so large it is only shapes
	if c.id == "story" {
		c.mark(W*0.36, H-520, 860, "tone", "ground")
	} else {
		c.mark(W-H*0.5, H*0.45, H*0.8, "tone", "ground")
	}
	edge := 26.0
	inset := 22.0
	if c.wide {
		edge, inset = 18, 14
	}
	c.in = box{c.in.x + inset, c.in.y + inset, c.in.w - 2*inset, c.in.h - 2*inset}
	in := c.in
	fs, cap := 30.0, 36.0
	if c.wide {
		fs, cap = 23, 25
	}
	end := c.foot("hi", "ground")
	win := box{in.x - 8, in.y + fs*2.1, in.w + 16, 0}
	win.h = end - fs*1.2 - win.y
	if c.wide {
		win.x += in.w * 0.43
		win.w -= in.w * 0.43
	}
	c.captioned(box{in.x, win.y, in.w, win.h}, cap, "hi", func(b box) {
		w := win
		if c.on == "caption" {
			w.h = b.h - cap*0.2
		}
		c.cut(w)
	})
	c.add(El{T: "path", D: rounded(edge, edge, W-2*edge, H-2*edge, edge*1.9).String(), Stroke: 2.4, C: "hi", O: 0.34})
	c.name(in.x, in.w, in.y+fs*0.8, fs, "hi", "quiet", "deep", "ondeep")
}

func (c *sheet) cut(w box) {
	f, in := c.f, c.in
	const gap = 16.0
	pad, size, name, small, r := 42.0, 250.0, 50.0, 33.0, 46.0
	if c.wide {
		pad, size, name, small, r = 30, 168, 37, 23, 34
	}
	if c.id == "square" {
		pad, size, name, small = 36, 200, 44, 29
	}

	// the plate: as wide as what is on it
	most := w.w*0.86 - 2*pad
	if c.wide {
		most = in.w*0.52 - 2*pad
	}
	main := c.t.drawable(f.Main)
	track := tracking(wLoud, size, main)
	main, size = c.t.fit(wLoud, size, 40, track, main, most)
	nw := c.t.wide(wLoud, size, track, main)
	var also []string
	if c.s.Type == "growth" && len(f.Stats) == 2 {
		also = []string{f.Stats[0][1] + " " + f.Stats[0][0], f.Stats[1][1] + " " + f.Stats[1][0]}
	} else if !f.isChg {
		for _, x := range f.Stats {
			also = append(also, x[0]+" "+x[1])
		}
	}
	wide := math.Max(nw, math.Min(most, c.t.wide(wBig, name, tracking(wBig, name, f.Label), c.t.drawable(f.Label))))
	for i, l := range also { // one to a line when they are many for one
		also[i] = c.t.drawable(l)
		wide = math.Max(wide, math.Min(most, c.t.wide(500, small, -0.012, also[i])))
	}
	if c.wide {
		wide = math.Max(wide, in.w*0.3)
	} else {
		wide = math.Max(wide, w.w*0.4)
	}
	p := box{w.x, 0, wide + 2*pad, 0}
	under := name * 0.5
	if c.w.rtl() { // Arabic hangs lower
		under = name * 0.72
	}
	p.h = pad*1.75 + name*0.74 + size*0.73 + under
	if len(also) == 0 && strings.ContainsAny(main, ",٬") { // a comma's tail
		p.h += size * 0.09
	}
	if len(also) > 0 {
		p.h += small*0.75 + float64(len(also))*small*1.32
	}
	if c.wide { // beside the picture, and over its edge
		p.x = in.x - 8
		p.y = w.y + w.h - p.h
	} else {
		p.y = w.y + w.h - p.h
	}

	// the window, with the plate's corner bitten out of it
	x0, y0, x1, y1 := w.x, w.y, w.x+w.w, w.y+w.h
	bx, by := p.x+p.w+gap, p.y-gap
	var l []pt
	bend := []float64{}
	add := func(x, y, r float64) { l = append(l, pt{x, y}); bend = append(bend, r) }
	step, deep := w.w*0.3, math.Min(92, w.h*0.12)
	kind := map[string]int{"weekly": 0, "milestone": 1, "single": 2, "growth": 1, "revenue": 0, "customer_proof": 2}[c.s.Type]
	if kind == 0 { // its near corner stepped down
		add(x0, y0+deep, r)
		add(x0+step, y0+deep, r)
		add(x0+step, y0, r)
	} else {
		add(x0, y0, map[bool]float64{true: r * 3, false: r}[kind == 1])
	}
	add(x1, y0, r)
	if kind == 2 && !c.wide { // a slot in its side
		m := y0 + (by-y0)*0.3
		add(x1, m, r)
		add(x1-step*0.8, m, deep*0.4)
		add(x1-step*0.8, m+deep*0.8, deep*0.4)
		add(x1, m+deep*0.8, r)
	}
	if x1-bx < w.w*0.14 { // the plate takes the whole foot
		add(x1, by, r)
		add(x0, by, r)
	} else {
		add(x1, y1, map[bool]float64{true: r * 2.4, false: r}[kind == 1])
		if bx > x0 {
			add(bx, y1, r)
			add(bx, by, r)
			add(x0, by, r)
		} else {
			add(x0, y1, r)
		}
	}
	shape := soften(l, bend)
	over := rounded(x0, y0-33*1.1, w.w, by-r-y0+33*1.1, 6) // what stands in front passes over the notches too
	if c.w.rtl() {                                         // the card reads from the right: the window turns round with it, the picture does not
		turn := plane{-1, 0, 0, 1, float64(c.z.W), 0}
		shape, over = shape.to(turn), over.to(turn)
		w.x = float64(c.z.W) - w.x - w.w
	}
	if c.photo != nil {
		c.add(El{T: "photo", S: c.photo.Href, X: w.x, Y: w.y, W: w.w, H: w.h, C: "deep", D: shape.String(), art: true})
	} else {
		// what is in the picture begins near the top of its window, or comes a little out of it
		lift := map[bool]float64{true: 24, false: 33}[c.wide]
		room := -70.0
		if c.cutout.Front {
			room = lift
		}
		pw, ph, mid, top := 1080.0, 1920.0, 540.0, c.cutout.Top
		if c.wide {
			pw, ph, mid, top = 1200, 630, c.cutout.Wide[0], c.cutout.Wide[1]
		}
		// never past the picture's own edges
		at := pt{
			math.Round(math.Min(w.x, math.Max(w.x+w.w-pw, w.x+w.w/2-mid))),
			math.Round(math.Min(w.y, math.Max(w.y+w.h-ph, w.y-room-top))),
		}
		e := c.cutout.el(c.wide, false, at)
		e.D = shape.String()
		c.add(e)
		if c.cutout.Front {
			e := c.cutout.el(c.wide, true, at)
			e.D = append(shape, over...).String()
			c.add(e)
		}
	}

	// the plate and what is on it
	c.add(El{T: "path", D: soften([]pt{{p.x, p.y}, {p.x + p.w, p.y}, {p.x + p.w, p.y + p.h}, {p.x, p.y + p.h}}, []float64{r, r, r, r}).String(), C: "pop"})
	y := p.y + pad + name*0.74
	c.text(f.Label, p.x+pad, y, name, name*0.5, wBig, "onpop", "start", p.w-2*pad)
	y += under + size*0.73
	pull := 0.03
	if strings.HasPrefix(main, "1") || strings.HasPrefix(main, "₦") || strings.HasPrefix(main, "4") || c.w.rtl() {
		pull = 0.01
	}
	c.add(El{T: "text", S: main, X: p.x + pad - size*pull, Y: y, Size: size, Weight: wLoud, C: "onpop", Anchor: "start", Track: track})
	y += small * 0.75
	for _, s := range also {
		y += small * 1.32
		c.text(s, p.x+pad, y, small, small*0.6, 500, "onpop", "start", p.w-2*pad)
	}

	// the tag
	heavy, light := f.Change, f.Versus
	if heavy == "" {
		heavy, light = first(f.Line, f.Versus), ""
		if f.Line != "" {
			light = f.Versus
		}
	}
	if heavy == "" {
		return
	}
	ts := small * 1.08
	room := in.x + in.w - p.x - pad
	if c.wide {
		room = math.Min(room, in.w*0.5)
	}
	heavy, light = c.t.drawable(heavy), c.t.drawable(light)
	hw := c.t.wide(600, ts, -0.012, heavy)
	lw := 0.0
	if light != "" {
		lw = c.t.wide(500, ts, -0.012, light) + ts*0.3
	}
	if over := (hw + lw) / (room - ts*2.4); over > 1 {
		ts /= over
		hw, lw = hw/over, lw/over
	}
	tw, th := hw+lw+ts*1.7, ts*2.15
	tx := math.Min(p.x+p.w-tw*0.42, in.x+in.w-tw-6)
	tx = math.Max(tx, p.x+pad*0.8)
	ty := p.y - th + pad*0.55
	c.add(El{T: "path", D: scalloped(tx, ty, tw, th, ts*0.36).String(), C: "deep"})
	c.text(heavy, tx+ts*0.85, ty+th/2+ts*0.36, ts, ts, 600, "ondeep", "start", 0)
	if light != "" {
		c.text(light, tx+ts*0.85+hw+ts*0.3, ty+th/2+ts*0.36, ts, ts, 500, "ondeep", "start", 0)
	}
}

// soften is an outline through these corners, each rounded as far as its sides allow, whichever
// way it turns
func soften(l []pt, r []float64) shape {
	o := &outliner{}
	n := len(l)
	for i, p := range l {
		a, b := l[(i+n-1)%n], l[(i+1)%n]
		u, v := pt{a[0] - p[0], a[1] - p[1]}, pt{b[0] - p[0], b[1] - p[1]}
		lu, lv := math.Hypot(u[0], u[1]), math.Hypot(v[0], v[1])
		k := math.Min(r[i], math.Min(lu, lv)/2)
		s, e := pt{p[0] + u[0]/lu*k, p[1] + u[1]/lu*k}, pt{p[0] + v[0]/lv*k, p[1] + v[1]/lv*k}
		if i == 0 {
			o.MoveTo(s[0], s[1])
		} else {
			o.LineTo(s[0], s[1])
		}
		const c = 0.4477
		o.CubeTo(p[0]+(s[0]-p[0])*c, p[1]+(s[1]-p[1])*c, p[0]+(e[0]-p[0])*c, p[1]+(e[1]-p[1])*c, e[0], e[1])
	}
	o.ClosePath()
	return o.s
}

// scalloped is a label with a wavy edge, like a stamp's
func scalloped(x, y, w, h, r float64) shape {
	o := &outliner{}
	side := func(ax, ay, bx, by float64) {
		d := math.Hypot(bx-ax, by-ay)
		n := math.Max(2, math.Round(d/(2*r)))
		dx, dy := (bx-ax)/n, (by-ay)/n
		nx, ny := dy*0.62, -dx*0.62 // out, the way round goes
		for i := 0.0; i < n; i++ {
			px, py := ax+dx*i, ay+dy*i
			o.CubeTo(px+nx, py+ny, px+dx+nx, py+dy+ny, px+dx, py+dy)
		}
	}
	o.MoveTo(x, y)
	side(x, y, x+w, y)
	side(x+w, y, x+w, y+h)
	side(x+w, y+h, x, y+h)
	side(x, y+h, x, y)
	o.ClosePath()
	return o.s
}

/* ── photo: white words in a picture, with something in front of them ── */

func (c *sheet) full() {
	W, H := float64(c.z.W), float64(c.z.H)
	in, f := c.in, c.f
	set := c.set
	word, dim, pen := "word", "dim", "pen"
	if c.photo != nil {
		set, word, dim, pen = nil, "white", "shade", "brush"
	}
	fs, name, line, size, w := 31.0, 132.0, 62.0, 470.0, in.w
	switch {
	case c.wide:
		fs, name, line, size, w = 24, 92, 40, 330, in.w*0.6
	case c.id == "square":
		fs, name, line, size = 28, 108, 54, 380
	case c.id == "story":
		name, size = 150, 500
	}

	// where the words go: the name in brush, thrown over the top of the number
	label, ls := c.t.fit(wBrush, name, name*0.42, 0, c.t.drawable(f.Label), w*0.86)
	up := c.tall(w, size, wLoud)
	ly := in.y + fs*2.2 + ls*0.74
	base := ly + up - ls*0.02

	// the picture, moved so what grows in it comes up over the number's foot, or stays under it
	var at, over float64
	if set != nil && !c.wide {
		over = -46.0
		if set.Front {
			over = up * 0.13
		}
		at = set.Top - (base - over)
		if at < 0 { // it starts lower than the number: the words come down to it
			d := math.Min(-at, H*0.12)
			ly, base, at = ly+d, base+d, 0
		}
		at = math.Round(math.Min(at, 1920-H))
	}
	if set == nil {
		c.add(El{T: "photo", S: c.photo.Href, W: W, H: H, C: "shade"})
		// dark enough for white words on this photo's brightest parts, and darker toward the foot
		o := shadeFor(c.photo.Lum)
		c.add(El{T: "fade", W: W, H: H, C: "shade", O: o, C2: "shade", O2: math.Min(0.9, o+0.25)})
	} else {
		c.els = append(c.els, set.el(c.wide, false, pt{0, -at}))
		c.add(El{T: "fade", W: W, H: base * 0.55, C: dim, O: set.Shade, O2: set.Shade * 0.8})
		c.add(El{T: "fade", Y: base * 0.55, W: W, H: base * 0.75, C: dim, O: set.Shade * 0.8, O2: 0.001})
	}
	c.figure(in.x, base, w, size, wLoud, word)
	if set != nil && set.Front {
		c.els = append(c.els, set.el(c.wide, true, pt{0, -at}))
	}
	c.name(in.x, in.w, in.y+fs*0.8, fs, word, word, pen, "on"+pen)
	c.turned(label, in.x+6, ly, ls, ls, wBrush, pen, "start", 0, -4, in.x, ly)

	// what it did, in one line, light and heavy, on the dark at the foot
	foot := in.y + in.h
	if set != nil {
		from := foot - line*5
		c.add(El{T: "fade", Y: from, W: W, H: foot - 40 - from, C: dim, O: 0.001, O2: 0.86})
		o := 0.94
		if c.id == "story" { // the app's own buttons lie here, so the picture may come back
			o = 0.3
		}
		c.add(El{T: "fade", Y: foot - 40, W: W, H: H - foot + 40, C: dim, O: 0.86, O2: o})
	}
	end := c.foot(word, dim) - fs*0.9
	c.captioned(box{in.x, base, in.w, end - base}, line*0.62, word, func(b box) {
		y := b.y + b.h - line*0.32
		var l []string
		if !f.isChg && c.s.Type != "growth" {
			for _, x := range f.Stats {
				l = append(l, strings.TrimSpace(x[0]+" "+x[1]))
			}
		}
		if len(l) > 0 {
			c.text(strings.Join(l, "  ·  "), b.x, y, line*0.56, line*0.36, 500, word, "start", b.w)
			y -= line * 1.12
		}
		heavy, light := f.Change, f.Versus
		if heavy == "" {
			heavy, light = f.Line, f.Versus
		}
		if heavy == "" { // nothing to mark: what it is set against, plainly
			if f.Versus != "" {
				c.text(f.Versus, b.x, y, line*0.8, line*0.45, wBig, word, "start", b.w)
			}
			return
		}
		h, hs := c.t.fit(wLoud, line, line*0.5, tracking(wLoud, line, heavy), c.t.drawable(heavy), b.w)
		hw := c.t.wide(wLoud, hs, tracking(wLoud, hs, h), h)
		c.swipe(b.x-4, y+hs*0.1, hw+8, hs*0.15, pen) // a marker's line under it
		c.text(h, b.x, y, hs, hs, wLoud, word, "start", b.w)
		if light != "" && b.w-hw > line*3 {
			c.text(light, b.x+hw+hs*0.28, y, hs, hs*0.45, wBig, word, "start", b.w-hw-hs*0.28)
		}
	})
}

// shadeFor is how much dark goes over a photo for white words to read at 4.5 to 1
func shadeFor(lum float64) float64 {
	for o := 0.28; o < 0.9; o += 0.02 {
		// the shade is laid over in the screen's own numbers
		v := math.Pow(lum, 1/2.2)*(1-o) + 0.05*o
		if 1.05/(math.Pow(v, 2.2)+0.05) >= 4.6 {
			return o
		}
	}
	return 0.9
}

// swipe is a highlighter's stroke: not quite straight, not quite level
func (d *draft) swipe(x, y, w, h float64, c string) {
	p := func(a, b float64) string { return f1(x+a*w) + " " + f1(y+b*h) }
	d.add(El{T: "path", C: c, D: "M " + p(0.004, 0.16) + " C " + p(0.25, 0.04) + " " + p(0.7, 0.1) + " " + p(0.992, 0.0) + " C " + p(1.004, 0.3) + " " + p(0.99, 0.5) + " " + p(0.998, 0.86) +
		" C " + p(0.7, 0.9) + " " + p(0.3, 1.02) + " " + p(0.008, 0.96) + " C " + p(-0.006, 0.7) + " " + p(0.008, 0.45) + " " + p(0.004, 0.16) + " Z"})
}
