package sharecards

import (
	"math"
	"strings"
)

/* ─────────────────────────────────────────────────────────
 * THE SCENES OF THE LATER CARDS, from the same blocks as looks.go
 *   launch      a rocket off its pad
 *   first sale  the receipt, and the coin that paid it
 *   uptime      a stack of servers with a tick on it; its chart is a wall of days, a low gold one for
 *               each day something was down
 *   app         a phone, open on the app's own page
 *   a set       a calendar page, signposts, a page's list, what AI said, a heart
 * ───────────────────────────────────────────────────────── */

// one draws a picture of a set
func (c *sheet) one(x Slide) {
	s := *c.s
	s.Type, s.Change, s.Shares, s.Supports = "slide", nil, nil, nil
	if x.Kind == "total" {
		s.Change = c.s.Change
	}
	s.Points = x.Points
	c.s = &s
	c.clear = true
	switch x.Kind {
	case "cover", "total":
		c.number()
	case "month":
		c.chart()
	case "day":
		if len(x.Points) > 2 {
			c.chart()
			return
		}
		c.object(func(f floor) { c.calendar(f, x) })
	case "countries":
		c.f.Shares = x.Rows[:min(4, len(x.Rows))]
		c.chart()
	case "sources":
		c.object(func(f floor) { c.signs(f, x.Rows) })
	case "pages":
		c.object(func(f floor) { c.pageList(f, x.Rows) })
	case "ai":
		c.object(func(f floor) { c.talk(f, x.Rows) })
	default:
		c.object(c.heart)
	}
}

func (c *sheet) calendar(f floor, x Slide) {
	day := strings.TrimLeft(x.Day[max(0, len(x.Day)-2):], "0")
	c.low = true
	f.block(-3.4, -1.6, -5.0, 6.8, 4.6, 1.2, rampOf("b"))
	f.block(-2.7, -1.0, -3.8, 5.4, 3.2, 0.6, rampOf("a"))
	c.low = false
	page := func(x, y, z, w, h float64, r ramp, in func(plane)) { f.window(x, y, z, w, h, 0.5, r, in) }
	page(-2.5, 1.0, -3.2, 5.4, 5.6, rampOf("c"), func(m plane) {
		c.art(rounded(0, -5.6, 5.4, 1.35, 0.16).to(m), "g1")
		for i := 0; i < 2; i++ { // the rings it hangs by
			c.art(rounded(1.2+float64(i)*2.7, -5.95, 0.32, 1.0, 0.16).to(m), "g4")
		}
		l, w := c.letters(wLoud, 3.7/math.Max(1, float64(len(day))*0.62), day)
		_, y0, _, y1 := bounds(l.lines())
		c.solid(l.to(m.in(move(2.7-w/2, -2.1-(y0+y1)/2))), pt{-0.2 * f.k, -0.09 * f.k}, rampOf("a"))
	})
	for i, q := range [][4]float64{{-3.9, -3.6, 0.36, 20}, {3.9, -4.2, 0.4, 80}, {4.3, 0.2, 0.34, 40}, {-4.4, 0.4, 0.3, 100}} {
		c.curl(f.x+q[0]*f.k, f.y+q[1]*f.k, q[2]*f.k, q[3], []string{"c3", "g1", "a3"}[i%3])
	}
}

// signs are boards on one post, the longest for what sent the most
func (c *sheet) signs(f floor, rows []Share) {
	c.low = true
	f.block(-1.9, -1.9, -6.4, 3.8, 3.8, 1.1, rampOf("b"))
	c.low = false
	n := float64(len(rows))
	const high, gap, rise = 1.2, 0.2, 0.36
	top := n*(high+gap) + 0.5
	f.block(-0.3, -0.3, -5.3, 0.6, 0.6, top+0.4, rampOf("g"))
	mats := []ramp{rampOf("a"), rampOf("c"), rampOf("b"), rampOf("a"), rampOf("c")}
	for i := len(rows) - 1; i >= 0; i-- {
		x := rows[i]
		w := 6.4 + 3.2*x.Pct/math.Max(1, rows[0].Pct)
		z := -5.3 + top - float64(i+1)*(high+gap)
		r := mats[i%len(mats)]
		if i == 0 {
			r = rampOf("g")
		}
		side := -w * 0.5
		if i%2 == 1 {
			side += 0.5
		}
		o := f.at(0.6, 0.5, z)
		m := plane{c30 * f.k, -s30 * f.k * rise, 0, f.k, o[0] + side*c30*f.k, o[1] - side*s30*f.k*rise}
		// a board with an arrow's end, pointing the way they came
		b := poly(pt{0, -high}, pt{w - 0.6, -high}, pt{w, -high / 2}, pt{w - 0.6, 0}, pt{0, 0})
		c.solid(b.to(m), pt{-0.3 * f.k, -0.14 * f.k}, r)
		ink := "on" + r[0]
		p := pct(x.Pct)
		c.mid(p, m, w-1.4, -high*0.3, 1.4, 0.72, wLoud, ink)
		c.left(x.Name, m, 0.35, -high*0.3, w-2.8, 0.74, wBig, ink)
	}
}

// left writes on a surface from its left edge
func (c *sheet) left(s string, m plane, x, y, max, size float64, weight int, ink string) {
	s = c.t.drawable(s)
	s, size = c.t.fit(weight, size*100, size*52, tracking(weight, size*100, s), s, max*100)
	l, _ := c.letters(weight, size, s)
	c.art(l.to(m.in(move(x, y)).in(scale(0.01))), ink)
}

// mid writes about a middle
func (c *sheet) mid(s string, m plane, x, y, max, size float64, weight int, ink string) {
	s = c.t.drawable(s)
	s, size = c.t.fit(weight, size*100, size*52, tracking(weight, size*100, s), s, max*100)
	l, w := c.letters(weight, size, s)
	c.art(l.to(m.in(move(x-w/200, y)).in(scale(0.01))), ink)
}

func (c *sheet) pageList(f floor, rows []Share) {
	const row, rise = 1.3, 0.36
	w, h := 9.6, 1.75+float64(len(rows))*row
	m := plane{c30 * f.k, -s30 * f.k * rise, 0, f.k, f.x - w/2*c30*f.k, f.y + w/2*s30*f.k*rise}
	deep := pt{-0.5 * f.k, -0.3 * f.k}
	behind := move(0.9*f.k, -0.75*f.k).in(m)
	c.solid(rounded(0, -h, w, h, 0.45).to(behind), deep, rampOf("b"))
	c.solid(rounded(0, -h, w, h, 0.45).to(m), deep, rampOf("c"))
	c.art(rounded(0.2, -h+0.2, w-0.4, 0.85, 0.3).to(m), "a1")
	for i, k := range []string{"a4", "g3", "b3"} {
		c.art(disc(0.68+float64(i)*0.42, -h+0.625, 0.14).to(m), k)
	}
	for i, x := range rows {
		y := -h + 1.4 + float64(i)*row
		bar := "a3"
		if i == 0 {
			bar = "g3"
		}
		name := x.Name
		if name == "/" {
			name = c.w.t("home_page")
		}
		p := pct(x.Pct)
		pw := c.t.wide(wLoud, 66, tracking(wLoud, 66, p), p) / 100
		c.left(name, m, 0.5, y+0.6, w-1.5-pw, 0.64, wBig, "onc1")
		c.left(p, m, w-0.5-pw, y+0.6, 2, 0.66, wLoud, "onc1")
		c.art(rounded(0.5, y+0.84, w-1, 0.2, 0.1).to(m), "c2")
		c.art(rounded(0.5, y+0.84, (w-1)*math.Max(0.06, x.Pct/math.Max(1, rows[0].Pct)), 0.2, 0.1).to(m), bar)
	}
	p := m.at(pt{w - 0.2, -0.3})
	k := 1.7 * f.k
	c.solid(pointer().to(plane{c30 * k, -s30 * k * 0.4, 0, k, p[0], p[1]}), pt{-0.2 * k, -0.14 * k}, rampOf("g"))
}

// talk is what the assistants said, a bubble each
func (c *sheet) talk(f floor, rows []Share) {
	rows = rows[:min(3, len(rows))]
	k := f.k
	say := func(x, y, w, h, turn float64, r ramp, in func(plane)) {
		q := plane{0.98 * k, turn * k, 0, k, f.x + x*k, f.y + y*k}
		b := rounded(0, 0, w, h, h*0.34)
		tail := poly(pt{w * 0.16, h * 0.9}, pt{w*0.16 + 0.9, h * 0.94}, pt{w*0.16 - 0.25, h + 0.75})
		deep := pt{-0.42 * k, -0.3 * k}
		c.solid(tail.to(q), deep, r)
		c.solid(b.to(q), deep, r)
		in(q)
	}
	star := func(m plane, x, y, r float64, ink string) {
		c.art(spark(r).to(m.in(move(x, y))), ink)
	}
	mats := []ramp{rampOf("g"), rampOf("a"), rampOf("c")}
	at := [][4]float64{{-5.0, -4.6, 8.8, 2.6}, {-2.6, -0.5, 7.8, 2.3}, {-4.9, 3.1, 7.0, 2.1}}
	if len(rows) == 0 {
		rows = []Share{{}}
	}
	for i := len(rows) - 1; i >= 0; i-- {
		x, p := rows[i], at[i]
		r := mats[i]
		say(p[0], p[1], p[2], p[3], -0.16, r, func(m plane) {
			star(m, p[3]*0.5, p[3]*0.5, p[3]*0.28, r[3])
			if x.Name == "" {
				for j, w := range []float64{0.6, 0.42} {
					c.art(rounded(p[3]*0.95, p[3]*(0.32+float64(j)*0.24), (p[2]-p[3]*1.2)*w/0.6, p[3]*0.11, p[3]*0.05).to(m), r[2])
				}
				return
			}
			ink, size := "on"+r[0], p[3]*0.36
			s := pct(x.Pct)
			pw := c.t.wide(wLoud, size*100, tracking(wLoud, size*100, s), s) / 100
			c.left(x.Name, m, p[3]*0.92, p[3]*0.61, p[2]-p[3]*1.4-pw, size, wBig, ink)
			c.left(s, m, p[2]-p[3]*0.34-pw, p[3]*0.61, pw*1.2, size, wLoud, ink)
		})
	}
}

// spark is the four pointed star that has come to mean AI
func spark(r float64) shape {
	o := &outliner{}
	o.MoveTo(0, -r)
	const q = 0.16
	o.CubeTo(r*q, -r*q*1.6, r*q*1.6, -r*q, r, 0)
	o.CubeTo(r*q*1.6, r*q, r*q, r*q*1.6, 0, r)
	o.CubeTo(-r*q, r*q*1.6, -r*q*1.6, r*q, -r, 0)
	o.CubeTo(-r*q*1.6, -r*q, -r*q, -r*q*1.6, 0, -r)
	o.ClosePath()
	return o.s
}

func (c *sheet) heart(f floor) {
	k := f.k
	c.low = true
	f.block(-3.0, -3.0, -6.2, 6.0, 6.0, 1.3, rampOf("b"))
	f.block(-2.2, -2.2, -4.9, 4.4, 4.4, 0.9, rampOf("a"))
	c.low = false
	big := func(x, y, size, turn float64, r ramp) {
		q := move(f.x+x*k, f.y+y*k).in(rotate(turn)).in(plane{0.97, -0.14, 0, 1, 0, 0}).in(scale(size * k)).in(move(-0.5, -0.5))
		c.solid(heart().to(q), pt{-0.16 * size * k, -0.07 * size * k}, r)
	}
	big(0.2, -0.4, 6.6, 0, rampOf("g"))
	big(-3.9, -3.6, 1.5, -16, rampOf("c"))
	big(3.9, -3.2, 1.2, 18, rampOf("a"))
	big(3.7, 2.2, 1.7, 14, rampOf("c"))
	for i, q := range [][4]float64{{-4.3, 0.4, 0.36, 20}, {4.6, -0.4, 0.4, 80}, {-1.9, -5.0, 0.34, 140}, {2.4, -5.2, 0.36, 40}} {
		c.curl(f.x+q[0]*k, f.y+q[1]*k, q[2]*k, q[3], []string{"c3", "g1", "a3"}[i%3])
	}
}

func (c *sheet) rocket(f floor) {
	k := f.k
	f.block(-3.3, -3.3, -7.0, 6.6, 6.6, 1.0, rampOf("b"))
	f.block(-2.3, -2.3, -6.0, 4.6, 4.6, 0.7, rampOf("a"))
	// what it leaves behind
	for _, q := range [][4]float64{{-2.5, 4.3, 1.15, 0}, {2.3, 4.2, 1.05, 1}, {-0.9, 4.9, 1.35, 1}, {1.0, 5.1, 1.2, 0}} {
		r := []ramp{rampOf("c"), rampOf("b")}[int(q[3])]
		c.solid(disc(0, 0, q[2]).to(move(f.x+q[0]*k, f.y+q[1]*k).in(scale(k))), pt{-0.3 * k, -0.2 * k}, r)
	}
	m := move(f.x+0.2*k, f.y-1.4*k).in(rotate(14)).in(scale(k))
	deep := pt{-0.8 * k, -0.18 * k}
	fire := func(w, h float64, r ramp, d pt) {
		o := &outliner{}
		o.MoveTo(-w, 2.9)
		o.LineTo(w, 2.9)
		o.CubeTo(w*1.1, 2.9+h*0.45, w*0.35, 2.9+h*0.6, 0, 2.9+h)
		o.CubeTo(-w*0.35, 2.9+h*0.6, -w*1.1, 2.9+h*0.45, -w, 2.9)
		o.ClosePath()
		c.solid(o.s.to(m), d, r)
	}
	fire(0.95, 2.7, rampOf("g"), pt{-0.5 * k, -0.1 * k})
	fire(0.5, 1.5, rampOf("c"), pt{-0.1 * k, 0})
	fin := func(side float64, r ramp) {
		o := &outliner{}
		o.MoveTo(side*1.35, 0.5)
		o.CubeTo(side*2.3, 0.9, side*2.75, 1.9, side*2.7, 3.5)
		o.CubeTo(side*2.2, 2.9, side*1.7, 2.6, side*1.1, 2.5)
		o.ClosePath()
		c.solid(o.s.to(m), deep, r)
	}
	fin(-1, rampOf("g"))
	fin(1, rampOf("g"))
	body := &outliner{}
	body.MoveTo(0, -5.6)
	body.CubeTo(1.35, -4.3, 1.85, -2.6, 1.7, -0.6)
	body.CubeTo(1.6, 0.7, 1.35, 1.8, 1.0, 2.8)
	body.LineTo(-1.0, 2.8)
	body.CubeTo(-1.35, 1.8, -1.6, 0.7, -1.7, -0.6)
	body.CubeTo(-1.85, -2.6, -1.35, -4.3, 0, -5.6)
	body.ClosePath()
	c.solid(body.s.to(m), deep, rampOf("a"))
	nose := &outliner{}
	nose.MoveTo(0, -5.6)
	nose.CubeTo(0.75, -4.88, 1.25, -4.1, 1.52, -3.2)
	nose.CubeTo(0.6, -2.85, -0.6, -2.85, -1.52, -3.2)
	nose.CubeTo(-1.25, -4.1, -0.75, -4.88, 0, -5.6)
	nose.ClosePath()
	c.art(nose.s.to(m), "g3")
	c.art(disc(0, -1.35, 0.92).to(m), "a4")
	c.art(disc(0, -1.35, 0.66).to(m), "c1")
	c.art(disc(-0.2, -1.55, 0.2).to(m), "white")
	c.art(rounded(-1.3, 1.5, 2.6, 0.32, 0.1).to(m), "a3")
	for i, q := range [][4]float64{{-4.0, -3.4, 0.4, 20}, {4.0, -1.6, 0.4, 80}, {-4.4, 1.0, 0.34, 140}, {4.5, 2.2, 0.32, 40}} {
		c.curl(f.x+q[0]*k, f.y+q[1]*k, q[2]*k, q[3], []string{"c3", "g1", "a3"}[i%3])
	}
}

func (c *sheet) receipt(f floor) {
	sign := []rune(symbol(first(c.s.Currency, "USD")))
	s := string(sign[:min(len(sign), 2)])
	c.low = true
	f.block(-3.8, -2.6, -5.6, 8.0, 6.4, 1.6, rampOf("b"))
	c.low = false
	// the till's slip, its foot torn
	const w, h = 4.4, 6.6
	m := f.right(-2.9, 0.4, -4.0)
	o := &outliner{}
	o.MoveTo(0, -h)
	o.LineTo(w, -h)
	o.LineTo(w, -0.4)
	for i := 10; i > 0; i-- {
		x := w * float64(i) / 10
		y := -0.4
		if i%2 == 1 {
			y = 0
		}
		o.LineTo(x, y)
	}
	o.LineTo(0, -0.4)
	o.ClosePath()
	c.solid(o.s.to(m), pt{-0.36 * f.k, -0.2 * f.k}, rampOf("c"))
	c.art(disc(w/2, -h+1.15, 0.66).to(m), "g3")
	c.art(five(0.4).to(m.in(move(w/2, -h+1.16))), "g2")
	for i, q := range []float64{0.5, 0.62, 0.44} {
		y := -h + 2.35 + float64(i)*0.62
		c.art(rounded(0.5, y, (w-1)*q, 0.24, 0.12).to(m), "a3")
		c.art(rounded(w-1.15, y, 0.65, 0.24, 0.12).to(m), "a3")
	}
	c.art(rounded(0.5, -2.05, w-1, 0.07, 0.03).to(m), "a3")
	c.art(rounded(0.5, -1.65, 1.2, 0.36, 0.14).to(m), "a4")
	c.art(rounded(w-1.8, -1.65, 1.3, 0.36, 0.14).to(m), "g3")
	// and what paid it
	f.coin(1.9, 1.5, -4.0, 1.55, 0.55, rampOf("g"), rampOf("c"), s)
	p := f.at(3.4, -0.6, 1.1)
	c.flip(p[0], p[1], 1.05*f.k, 20, rampOf("a"), rampOf("c"), s)
	p = f.at(-3.3, 1.4, 2.0)
	c.flip(p[0], p[1], 0.62*f.k, -24, rampOf("g"), rampOf("c"), s)
	for i, q := range [][4]float64{{-3.8, -3.4, 0.36, 20}, {3.9, -4.4, 0.4, 80}, {4.4, 1.6, 0.3, 40}} {
		c.curl(f.x+q[0]*f.k, f.y+q[1]*f.k, q[2]*f.k, q[3], []string{"c3", "g1", "a3"}[i%3])
	}
}

func (c *sheet) servers(f floor) {
	f.block(-3.1, -3.1, -6.6, 6.2, 6.2, 0.8, rampOf("g"))
	mats := []ramp{rampOf("b"), rampOf("a"), rampOf("b"), rampOf("a")}
	const w, h = 5.0, 1.7
	for i, r := range mats {
		z := -5.8 + float64(i)*(h+0.18)
		f.block(-2.5, -2.5, z, w, w, h, r)
		l := f.left(-2.5, 2.5, z)
		for j, ink := range []string{"m1", "m1", "g1"} {
			c.art(disc(0.6+float64(j)*0.55, -h/2, 0.18).to(l), ink)
		}
		for j := 0; j < 4; j++ {
			c.art(rounded(2.7+float64(j)*0.5, -h*0.72, 0.22, h*0.44, 0.1).to(l), r[2])
		}
		q := f.right(2.5, 2.5, z)
		for j := 0; j < 3; j++ {
			c.art(rounded(0.6, -h*0.74+float64(j)*h*0.2, 3.8, h*0.09, 0.06).to(q), r[3])
		}
	}
	// all well: a tick standing on the top one
	o := f.at(0.1, 0.1, -5.8+4*(h+0.18))
	m := plane{0.96 * f.k, -0.2 * f.k, 0, f.k, o[0], o[1]}
	tick := poly(pt{-1.75, -1.55}, pt{-0.98, -2.3}, pt{-0.38, -1.68}, pt{1.2, -3.3}, pt{1.95, -2.52}, pt{-0.38, -0.12})
	c.solid(tick.to(m), pt{-0.6 * f.k, -0.26 * f.k}, rampOf("m"))
}

// wall of days: each stands as tall as it was up
func (c *sheet) wall(f floor) {
	l := c.s.Points
	n := len(l)
	cols := int(math.Ceil(math.Sqrt(float64(n))))
	rows := (n + cols - 1) / cols
	const each, gap = 1.0, 0.16
	x0, y0 := -float64(cols)/2, -float64(rows)/2
	u := f
	u.k *= 9 / float64(max(cols, 4))
	u.block(x0-0.3, y0-0.3, -0.5, float64(cols)+0.45, float64(rows)+0.45, 0.5, rampOf("b"))
	for i, p := range l {
		x, y := x0+float64(i%cols), y0+float64(i/cols)
		r, h := rampOf("a"), 1.1
		if p.V < 1 {
			r, h = rampOf("g"), 0.22+0.5*p.V
		}
		u.block(x, y, 0, each-gap, each-gap, h, r)
	}
}

func (c *sheet) phone(f floor) {
	const w, h = 4.5, 8.6
	f.block(-3.4, -2.2, -6.2, 6.8, 5.4, 1.0, rampOf("b"))
	m := f.right(-1.9, 1.5, -5.0)
	deep := pt{-0.55 * f.k, -0.3 * f.k}
	c.solid(rounded(0, -h, w, h, 0.8).to(m), deep, rampOf("a"))
	c.art(rounded(0.2, -h+0.2, w-0.4, h-0.4, 0.62).to(m), "c1")
	c.art(rounded(w/2-0.6, -h+0.42, 1.2, 0.3, 0.15).to(m), "a4")
	// the app's page: its tile, its name, what it did
	c.art(rounded(0.55, -h+1.2, 1.35, 1.35, 0.34).to(m), "g3")
	was := c.on
	name := []rune(strings.TrimSpace(c.s.Site))
	c.on = "site"
	if len(name) > 0 {
		c.mid(strings.ToUpper(string(name[:1])), m, 1.22, -h+2.2, 0.9, 0.95, wLoud, "ong1")
		c.left(c.s.Site, m, 2.15, -h+1.75, w-2.6, 0.46, wBig, "onc1")
	}
	c.on = "no-site"
	c.art(spark(0.42).to(m.in(move(1.22, -h+1.88))), "ong1")
	c.art(rounded(2.15, -h+1.45, 1.5, 0.28, 0.14).to(m), "a3")
	c.on = was
	c.art(rounded(2.15, -h+2.0, 1.25, 0.5, 0.25).to(m), "a4")
	c.art(rounded(2.5, -h+2.17, 0.55, 0.15, 0.07).to(m), "a1")
	c.art(rounded(0.55, -h+2.95, w-1.1, 0.06, 0.03).to(m), "c2")
	// its days, when there are some
	base := -h + 5.6
	c.art(rounded(0.55, -h+3.3, w-1.1, 2.5, 0.3).to(m), "a1")
	if l := c.s.Points; len(l) > 2 && len(l) <= 31 {
		top, bw := topOf(l), (w-1.6)/float64(len(l))
		for i, p := range l {
			t := math.Max(0.06, p.V/top*1.9)
			ink := "a3"
			if p.V == top {
				ink = "g3"
			}
			c.art(rounded(0.8+float64(i)*bw, base-t, bw*0.76, t, bw*0.2).to(m), ink)
		}
	} else {
		c.art(five(0.8).to(m.in(move(w/2, base-0.95))), "g3")
	}
	for i := 0; i < 2; i++ {
		c.art(rounded(0.55+float64(i)*1.8, -h+6.1, 1.6, 1.9, 0.26).to(m), []string{"b1", "g1"}[i])
		c.art(disc(1.35+float64(i)*1.8, -h+6.85, 0.36).to(m), []string{"b3", "g3"}[i])
	}
	// an arrow down, for getting it
	p := f.at(3.3, 1.4, 0.4)
	q := move(p[0], p[1]).in(plane{0.96 * f.k, -0.2 * f.k, 0, f.k, 0, 0})
	c.solid(poly(pt{-0.5, -2}, pt{0.5, -2}, pt{0.5, -0.5}, pt{1.35, -0.5}, pt{0, 1.1}, pt{-1.35, -0.5}, pt{-0.5, -0.5}).to(q), pt{-0.5 * f.k, -0.24 * f.k}, rampOf("g"))
	for i, s := range [][4]float64{{-4.0, -3.8, 0.36, 20}, {4.0, -4.6, 0.36, 80}, {-4.4, 1.2, 0.3, 100}} {
		c.curl(f.x+s[0]*f.k, f.y+s[1]*f.k, s[2]*f.k, s[3], []string{"c3", "g1", "a3"}[i%3])
	}
}
