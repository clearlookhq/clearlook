package sharecards

import (
	_ "embed"
	"encoding/base64"
	"fmt"
	"math"
	"strings"
)

/* ─────────────────────────────────────────────────────────
 * THINGS WITH DEPTH, IN FLAT COLOUR
 *   Every picture on a card is made here from a few rules, so a site's own number or days can be
 *   built as an object. Nothing is drawn ahead of time.
 *
 *   A solid is an outline and a push: the outline is its face, and each edge the push uncovers is
 *   a wall. Walls take one of three flat shades by the way they look (up, across, down), and are
 *   laid back to front so a letter's bowl hides what is behind it.
 *   Blocks, coins and notes stand on a floor seen from a corner (isometric, 30 degrees).
 *   What light there is comes from dots, as in the app's empty states.
 * ───────────────────────────────────────────────────────── */

// ramp is one material in light: its face, then walls looking up, across and down
type ramp [4]string

func rampOf(k string) ramp { return ramp{k + "1", k + "2", k + "3", k + "4"} }

// plane places a flat drawing in the picture
type plane struct{ a, b, c, d, e, f float64 }

func (m plane) at(p pt) pt { return pt{m.a*p[0] + m.c*p[1] + m.e, m.b*p[0] + m.d*p[1] + m.f} }

// in: first q, then m
func (m plane) in(q plane) plane {
	return plane{m.a*q.a + m.c*q.b, m.b*q.a + m.d*q.b, m.a*q.c + m.c*q.d, m.b*q.c + m.d*q.d, m.a*q.e + m.c*q.f + m.e, m.b*q.e + m.d*q.f + m.f}
}

func move(x, y float64) plane { return plane{1, 0, 0, 1, x, y} }
func scale(k float64) plane   { return plane{k, 0, 0, k, 0, 0} }
func rotate(deg float64) plane {
	s, c := math.Sincos(deg * math.Pi / 180)
	return plane{c, s, -s, c, 0, 0}
}

/* ── outlines ── */

// shape is an outline: each line starts with a move, curves are kept as curves
type shape []seg
type seg struct {
	op byte // M L C Z
	p  [3]pt
}

type outliner struct {
	s shape
	p pt
}

func (o *outliner) MoveTo(x, y float64) { o.p = pt{x, y}; o.s = append(o.s, seg{'M', [3]pt{o.p}}) }
func (o *outliner) LineTo(x, y float64) { o.p = pt{x, y}; o.s = append(o.s, seg{'L', [3]pt{o.p}}) }
func (o *outliner) QuadTo(a, b, x, y float64) {
	p := o.p
	o.CubeTo(p[0]+(a-p[0])*2/3, p[1]+(b-p[1])*2/3, x+(a-x)*2/3, y+(b-y)*2/3, x, y)
}
func (o *outliner) CubeTo(a, b, c, d, x, y float64) {
	o.p = pt{x, y}
	o.s = append(o.s, seg{'C', [3]pt{{a, b}, {c, d}, o.p}})
}
func (o *outliner) ClosePath() { o.s = append(o.s, seg{op: 'Z'}) }

func (s shape) to(m plane) shape {
	out := make(shape, len(s))
	for i, x := range s {
		out[i].op = x.op
		for j := range x.p {
			out[i].p[j] = m.at(x.p[j])
		}
	}
	return out
}

func (s shape) String() string {
	var b strings.Builder
	for _, x := range s {
		n := map[byte]int{'M': 1, 'L': 1, 'C': 3}[x.op]
		b.WriteByte(x.op)
		for _, p := range x.p[:n] {
			b.WriteString(" " + f1(p[0]) + " " + f1(p[1]))
		}
		b.WriteByte(' ')
	}
	return strings.TrimSpace(b.String())
}

// lines are the outline in straight pieces, each closed on itself
func (s shape) lines() [][]pt {
	var out [][]pt
	var cur []pt
	end := func() {
		if n := len(cur); n > 1 && math.Hypot(cur[0][0]-cur[n-1][0], cur[0][1]-cur[n-1][1]) < 0.05 {
			cur = cur[:n-1]
		}
		if len(cur) > 2 {
			out = append(out, cur)
		}
		cur = nil
	}
	for _, x := range s {
		switch x.op {
		case 'M':
			end()
			cur = []pt{x.p[0]}
		case 'L':
			if l := cur[len(cur)-1]; math.Hypot(l[0]-x.p[0][0], l[1]-x.p[0][1]) > 0.05 {
				cur = append(cur, x.p[0])
			}
		case 'C':
			a := cur[len(cur)-1]
			const n = 9
			for i := 1; i <= n; i++ {
				t := float64(i) / n
				u := 1 - t
				var q pt
				for j := range q {
					q[j] = u*u*u*a[j] + 3*u*u*t*x.p[0][j] + 3*u*t*t*x.p[1][j] + t*t*t*x.p[2][j]
				}
				cur = append(cur, q)
			}
		}
	}
	end()
	return out
}

func poly(ps ...pt) shape {
	o := &outliner{}
	for i, p := range ps {
		if i == 0 {
			o.MoveTo(p[0], p[1])
		} else {
			o.LineTo(p[0], p[1])
		}
	}
	o.ClosePath()
	return o.s
}

func rounded(x, y, w, h, r float64) shape {
	r = math.Min(r, math.Min(w, h)/2)
	k := r * 0.5523
	o := &outliner{}
	o.MoveTo(x+r, y)
	o.LineTo(x+w-r, y)
	o.CubeTo(x+w-r+k, y, x+w, y+r-k, x+w, y+r)
	o.LineTo(x+w, y+h-r)
	o.CubeTo(x+w, y+h-r+k, x+w-r+k, y+h, x+w-r, y+h)
	o.LineTo(x+r, y+h)
	o.CubeTo(x+r-k, y+h, x, y+h-r+k, x, y+h-r)
	o.LineTo(x, y+r)
	o.CubeTo(x, y+r-k, x+r-k, y, x+r, y)
	o.ClosePath()
	return o.s
}

func disc(x, y, r float64) shape { return rounded(x-r, y-r, 2*r, 2*r, r) }

// letters are a line of text as an outline, its feet at 0 and its left at 0, and its width
func (d *draft) letters(weight int, size float64, s string) (shape, float64) {
	o := &outliner{}
	tr := tracking(weight, size, s) * 0.7 // walls need a little air between letters
	d.t.trace(o, weight, size, tr, s, 0, 0, "start")
	return o.s, d.t.wide(weight, size, tr, s)
}

/* ── solids ── */

func (d *draft) art(s shape, c string) {
	e := El{T: "path", D: s.String(), C: c, art: true}
	x0, y0, x1, y1 := bounds(s.lines())
	if d.lit != nil { // a piece of something bigger is shaded with the rest of it
		y0, y1 = d.lit[0], d.lit[1]
		e.Dots = shadeOf(c, y0, y1-y0)
	} else if x1-x0 > 60 && y1-y0 > 40 { // small things are too small for dots
		e.Dots = shadeOf(c, y0, y1-y0)
	}
	if e.Dots != nil {
		e.Dots.Y, e.Dots.H = math.Round(e.Dots.Y), math.Round(e.Dots.H)
	}
	d.add(e)
}

func (d *draft) line(D string, w float64, c string) {
	d.add(El{T: "path", D: D, Stroke: w, C: c, art: true})
}

type wall struct {
	line []pt
	ink  string
}

// solid lays an outline's walls, pushed back by deep, then its face
func (d *draft) solid(s shape, deep pt, r ramp) {
	if x0, y0, x1, y1 := bounds(s.lines()); x1-x0 > 120 {
		d.lit = &[2]float64{y0 + math.Min(0, deep[1]), y1 + math.Max(0, deep[1])}
		defer func() { d.lit = nil }()
	}
	ws := wallsOf(s.lines(), deep, r)
	for _, w := range inOrder(ws, deep) {
		o := &outliner{}
		for i, p := range w.line { // a hair under the face, so nothing shows between them
			p = pt{p[0] - deep[0]*0.003, p[1] - deep[1]*0.003}
			if i == 0 {
				o.MoveTo(p[0], p[1])
			} else {
				o.LineTo(p[0], p[1])
			}
		}
		for i := len(w.line) - 1; i >= 0; i-- {
			o.LineTo(w.line[i][0]+deep[0], w.line[i][1]+deep[1])
		}
		o.ClosePath()
		d.art(o.s, w.ink)
	}
	d.art(s, r[0])
}

func wallsOf(ls [][]pt, deep pt, r ramp) []wall {
	area := 0.0
	for _, l := range ls {
		for i, a := range l {
			b := l[(i+1)%len(l)]
			area += a[0]*b[1] - b[0]*a[1]
		}
	}
	turn := 1.0
	if area < 0 {
		turn = -1
	}
	far := math.Hypot(deep[0], deep[1])
	var out []wall
	for _, l := range ls {
		n := len(l)
		type edge struct {
			nx, ny, w float64
			seen      bool
		}
		es := make([]edge, n)
		for i, a := range l {
			b := l[(i+1)%n]
			dx, dy := b[0]-a[0], b[1]-a[1]
			w := math.Hypot(dx, dy)
			if w == 0 {
				continue
			}
			e := edge{dy / w * turn, -dx / w * turn, w, false}
			e.seen = (e.nx*deep[0]+e.ny*deep[1])/far > 0.02
			es[i] = e
		}
		breaks := func(i int) bool { // between edge i-1 and i
			a, b := es[(i+n-1)%n], es[i%n]
			return a.seen != b.seen || a.nx*b.nx+a.ny*b.ny < 0.86
		}
		at := 0
		for at < n && !breaks(at) {
			at++
		}
		for i := 0; i < n; {
			if !es[(at+i)%n].seen {
				i++
				continue
			}
			w := wall{line: []pt{l[(at+i)%n]}}
			up, all := 0.0, 0.0
			for {
				e := es[(at+i)%n]
				up, all = up-e.ny*e.w, all+e.w
				w.line = append(w.line, l[(at+i+1)%n])
				i++
				if i >= n || breaks((at+i)%n) {
					break
				}
			}
			switch up /= all; {
			case up > 0.84:
				w.ink = r[1]
			case up > -0.35:
				w.ink = r[2]
			default:
				w.ink = r[3]
			}
			out = append(out, w)
		}
	}
	return out
}

// inOrder sorts walls back to front. Where two cover the same place, the one whose foot lies
// further along the push is nearer the eye
func inOrder(ws []wall, deep pt) []wall {
	n := len(ws)
	after := make([][]int, n)      // after[i]: walls that must come before i
	hits := func(a, b wall) bool { // from a's foot along the push, b's foot is met
		for i := 0; i+1 < len(a.line); i++ {
			for _, t := range []float64{0.02, 0.5, 0.98} {
				p := pt{a.line[i][0] + (a.line[i+1][0]-a.line[i][0])*t, a.line[i][1] + (a.line[i+1][1]-a.line[i][1])*t}
				for j := 0; j+1 < len(b.line); j++ {
					q, e := b.line[j], pt{b.line[j+1][0] - b.line[j][0], b.line[j+1][1] - b.line[j][1]}
					den := deep[0]*e[1] - deep[1]*e[0]
					if math.Abs(den) < 1e-9 {
						continue
					}
					s := ((q[0]-p[0])*e[1] - (q[1]-p[1])*e[0]) / den
					u := ((q[0]-p[0])*deep[1] - (q[1]-p[1])*deep[0]) / den
					if s > 0.001 && s < 1 && u >= 0 && u <= 1 {
						return true
					}
				}
			}
		}
		return false
	}
	for i := range ws {
		for j := range ws {
			if i != j && hits(ws[i], ws[j]) {
				after[j] = append(after[j], i)
			}
		}
	}
	var out []wall
	state := make([]int, n)
	var visit func(int)
	visit = func(i int) {
		if state[i] != 0 {
			return
		}
		state[i] = 1
		for _, j := range after[i] {
			visit(j)
		}
		out = append(out, ws[i])
	}
	for i := range ws {
		visit(i)
	}
	return out
}

/* ── the floor ── */

const c30, s30 = 0.8660254, 0.5

// floor is a corner view: x runs down to the right, y down to the left, z up
type floor struct {
	*draft
	x, y, k float64 // where 0, 0, 0 is, and how big one is
}

func (f floor) at(x, y, z float64) pt {
	return pt{f.x + (x-y)*c30*f.k, f.y + ((x+y)*s30-z)*f.k}
}

// lying, and the two ways of standing
func (f floor) top(x, y, z float64) plane {
	p := f.at(x, y, z)
	return plane{c30 * f.k, s30 * f.k, -c30 * f.k, s30 * f.k, p[0], p[1]}
}

// left is the wall that looks down to the left: its drawing's right runs down to the right
func (f floor) left(x, y, z float64) plane {
	p := f.at(x, y, z)
	return plane{c30 * f.k, s30 * f.k, 0, f.k, p[0], p[1]}
}

// right is the wall that looks down to the right: its drawing's right runs up to the right
func (f floor) right(x, y, z float64) plane {
	p := f.at(x, y, z)
	return plane{c30 * f.k, -s30 * f.k, 0, f.k, p[0], p[1]}
}

// block stands at x, y, z and runs w along x, d along y and h up
func (f floor) block(x, y, z, w, d, h float64, r ramp) {
	p := f.at
	f.art(poly(p(x, y+d, z+h), p(x+w, y+d, z+h), p(x+w, y+d, z), p(x, y+d, z)), r[3])
	f.art(poly(p(x+w, y+d, z+h), p(x+w, y, z+h), p(x+w, y, z), p(x+w, y+d, z)), r[2])
	f.art(poly(p(x, y, z+h), p(x+w, y, z+h), p(x+w, y+d, z+h), p(x, y+d, z+h)), r[0])
}

// coin lies on its side of the floor, with bands round its rim and a sign on its face
func (f floor) coin(x, y, z, r, h float64, m, sign ramp, s string) {
	face := f.top(x, y, z+h)
	s2 := disc(0, 0, r).to(face)
	f.solid(s2, pt{0, h * f.k}, ramp{m[0], m[2], m[2], m[3]})
	// the rim's bands
	for i := 0; i < 9; i++ {
		a := (-38 + float64(i)*21) * math.Pi / 180 // round the side that shows
		b := a + 9*math.Pi/180
		q := func(t, dz float64) pt { return f.at(x+r*math.Cos(t), y+r*math.Sin(t), z+dz) }
		f.art(poly(q(a, h*0.97), q(b, h*0.97), q(b, 0), q(a, 0)), m[2])
	}
	f.art(ringed(0, 0, r*0.86, r*0.8).to(face), m[1])
	if s != "" {
		l, w := f.letters(wLoud, r*1.15/math.Max(1, float64(len([]rune(s)))*0.62), s)
		up := f.top(x, y, z+h*1.5).in(rotate(-90)).in(move(-w/2, r*0.4))
		f.solid(l.to(up), pt{0, h * 0.5 * f.k}, sign)
	}
}

// ringed is a ring lying flat: an outline and the same turned the other way inside it
func ringed(x, y, r, in float64) shape {
	a, b := disc(x, y, r), disc(x, y, in)
	for i := range b { // mirrored, so its inside is a hole
		for j := range b[i].p {
			b[i].p[j][0] = 2*x - b[i].p[j][0]
		}
	}
	return append(a, b...)
}

// notes: a bundle of them, banded
func (f floor) notes(x, y, z, w, d, h float64, r, band ramp) {
	f.block(x, y, z, w, d, h, r)
	n := int(h / 0.085)
	for i := 1; i < n; i++ {
		q := z + float64(i)*h/float64(n)
		a, b, c := f.at(x, y+d, q), f.at(x+w, y+d, q), f.at(x+w, y, q)
		f.line(fmt.Sprintf("M %s %s L %s %s", f1(a[0]), f1(a[1]), f1(b[0]), f1(b[1])), f.k*0.022, r[2])
		f.line(fmt.Sprintf("M %s %s L %s %s", f1(b[0]), f1(b[1]), f1(c[0]), f1(c[1])), f.k*0.022, r[0])
	}
	t := f.top(x, y, z+h)
	in := 0.09 * d
	f.art(poly(pt{in, in}, pt{w - in, in}, pt{w - in, d - in}, pt{in, d - in}).to(t), r[2])
	in *= 1.5
	o := rounded(in, in, w-2*in, d-2*in, d*0.16)
	f.art(o.to(t), r[0])
	for _, u := range []float64{0.2, 0.8} {
		f.art(disc(w*u, d/2, d*0.11).to(t), r[2])
	}
	// the band goes over the top and down both sides that show
	b0, b1 := w*0.4, w*0.6
	p := func(u, v, q float64) pt { return f.at(x+u, y+v, z+q) }
	e := 0.01
	f.art(poly(p(b0, 0, h+e), p(b1, 0, h+e), p(b1, d, h+e), p(b0, d, h+e)), band[0])
	f.art(poly(p(b0, d, h+e), p(b1, d, h+e), p(b1, d, 0), p(b0, d, 0)), band[2])
}

/* ── small things ── */

// sprig is a stem with leaves; m puts it in place, its foot at 0, 0 and its tip 100 up
func (d *draft) sprig(m plane, leaf, rib string, n int) {
	stem := &outliner{}
	stem.MoveTo(0, 0)
	stem.CubeTo(4, -34, -10, -62, 6, -100)
	k := math.Hypot(m.a, m.b)
	d.line(stem.s.to(m).String(), math.Max(2, 1.7*k), rib)
	at := func(t float64) pt {
		u := 1 - t
		return pt{3*u*u*t*4 + 3*u*t*t*-10 + t*t*t*6, 3*u*u*t*-34 + 3*u*t*t*-62 + t*t*t*-100}
	}
	for i := 0; i < n; i++ {
		t := 0.22 + 0.78*float64(i)/math.Max(1, float64(n-1))
		a := 52.0
		if i%2 == 0 {
			a = -58
		}
		if i == n-1 {
			a = 14
		}
		p := at(t)
		l := m.in(move(p[0], p[1])).in(rotate(a)).in(scale(1.06 - 0.3*t))
		o := &outliner{}
		o.MoveTo(0, 0)
		o.CubeTo(-14, -12, -13, -32, 0, -46)
		o.CubeTo(13, -32, 14, -12, 0, 0)
		o.ClosePath()
		d.art(o.s.to(l), leaf)
		r := &outliner{}
		r.MoveTo(0, 0)
		r.LineTo(0, -33)
		d.line(r.s.to(l).String(), math.Max(1.6, 1.3*k), rib)
	}
}

// star is a four-pointed one; thin ones are a glint
func (d *draft) star(x, y, r, thin float64, c string) {
	o := &outliner{}
	k := r * thin
	o.MoveTo(x, y-r)
	o.CubeTo(x+k*0.4, y-k, x+k, y-k*0.4, x+r, y)
	o.CubeTo(x+k, y+k*0.4, x+k*0.4, y+k, x, y+r)
	o.CubeTo(x-k*0.4, y+k, x-k, y+k*0.4, x-r, y)
	o.CubeTo(x-k, y-k*0.4, x-k*0.4, y-k, x, y-r)
	o.ClosePath()
	d.art(o.s, c)
}

// curl is a scrap of paper in the air
func (d *draft) curl(x, y, r, turn float64, c string) {
	m := move(x, y).in(rotate(turn)).in(scale(r))
	o := &outliner{}
	o.MoveTo(-1, 0)
	o.CubeTo(-0.5, -0.7, 0.5, -0.7, 1, 0)
	o.LineTo(0.72, 0.34)
	o.CubeTo(0.36, -0.12, -0.36, -0.12, -0.72, 0.34)
	o.ClosePath()
	d.art(o.s.to(m), c)
}

// pointer is the arrow a visitor moves: its tip at 0, 0 and about 1 long
func pointer() shape {
	return poly(pt{0, 0}, pt{0.74, 0.62}, pt{0.43, 0.66}, pt{0.6, 1.02}, pt{0.41, 1.11}, pt{0.24, 0.75}, pt{0, 0.97})
}

// bubble is a speech bubble, 1 wide
func bubble() shape {
	o := &outliner{}
	const r, k = 0.16, 0.16 * 0.4477
	o.MoveTo(r, 0)
	o.LineTo(1-r, 0)
	o.CubeTo(1-k, 0, 1, k, 1, r)
	o.LineTo(1, 0.66-r)
	o.CubeTo(1, 0.66-k, 1-k, 0.66, 1-r, 0.66)
	o.LineTo(0.42, 0.66)
	o.LineTo(0.2, 0.86)
	o.LineTo(0.2, 0.66)
	o.LineTo(r, 0.66)
	o.CubeTo(k, 0.66, 0, 0.66-k, 0, 0.66-r)
	o.LineTo(0, r)
	o.CubeTo(0, k, k, 0, r, 0)
	o.ClosePath()
	return o.s
}

// five is a five-pointed star about 0, 0
func five(r float64) shape {
	var l []pt
	for i := 0; i < 10; i++ {
		q := r
		if i%2 == 1 {
			q = r * 0.46
		}
		s, c := math.Sincos(float64(i)*math.Pi/5 - math.Pi/2)
		l = append(l, pt{q * c, q * s})
	}
	return poly(l...)
}

// heart, 1 wide
func heart() shape {
	o := &outliner{}
	o.MoveTo(0.5, 0.9)
	o.CubeTo(0.1, 0.6, 0, 0.42, 0, 0.27)
	o.CubeTo(0, -0.06, 0.4, -0.08, 0.5, 0.2)
	o.CubeTo(0.6, -0.08, 1, -0.06, 1, 0.27)
	o.CubeTo(1, 0.42, 0.9, 0.6, 0.5, 0.9)
	o.ClosePath()
	return o.s
}

/* ── the dots ── */

// Dots shade a shape the way the app's empty states are drawn: small squares, all one size, and the
// tone is how many are lit. From A at the top of the range to B at its foot
type Dots struct {
	C string  `json:"c"`
	Y float64 `json:"y"`
	H float64 `json:"h"`
	A float64 `json:"a"`
	B float64 `json:"b"`
}

// a cell is 6 pixels with a dot of 4. Scene.tsx draws the same ones
const ditherN, ditherCell, ditherDot = 64, 6, 4

//go:embed dither.txt
var ditherText string

// dither is the tone each cell lights up at, spread so that no pattern shows (dither.ts has it too)
var dither = func() []byte {
	b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(ditherText))
	if err != nil || len(b) != ditherN*ditherN {
		panic("sharecards: dither.txt")
	}
	return b
}()

// row is the tone of one row of cells, 0 to 255
func (d *Dots) row(r int) int {
	t := math.Max(0, math.Min(1, (float64(r*ditherCell)+ditherCell/2-d.Y)/math.Max(1, d.H)))
	return int(math.Floor((d.A+(d.B-d.A)*t)*256 + 0.5))
}

// shadeOf says which dots a colour takes: each material is shaded with its own next step
func shadeOf(ink string, y, h float64) *Dots {
	if len(ink) != 2 || !strings.Contains("abcgm", ink[:1]) {
		return nil
	}
	m := ink[:1]
	switch ink[1] {
	case '1': // a face is read, so it is nearly clean: a little shade gathers at its foot
		return &Dots{m + "5", y, h, -0.25, 0.4}
	case '2': // the side in full light stays almost white
		return &Dots{m + "1", y, h, 0, 0.4}
	case '3': // a wall catches the light at its top
		return &Dots{m + "6", y, h, 0.75, 0}
	case '4':
		return &Dots{m + "7", y, h, 0.6, 0}
	}
	return nil
}
