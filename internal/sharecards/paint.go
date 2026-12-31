package sharecards

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/vector"
)

/* ─────────────────────────────────────────────────────────
 * A CARD'S PICTURE
 *   layout.go turns a card into a Scene: a flat list of rectangles, paths and lines of text, each
 *   with its place, size and colour name already worked out. Two painters read that same list and
 *   decide nothing themselves: this one makes the PNG, and components/sharecards/Scene.tsx draws
 *   it as SVG in the editor. So the preview is the picture.
 *
 *   An element with If is drawn only when the owner's switch says so (the site's name, a caption,
 *   the link), so those change in the editor with no trip to the server.
 * ───────────────────────────────────────────────────────── */

// El is one thing on a card. Coordinates are pixels of the finished picture.
type El struct {
	T  string  `json:"t"` // text | rect | path | fade | photo | set
	If string  `json:"if,omitempty"`
	X  float64 `json:"x,omitempty"`
	Y  float64 `json:"y,omitempty"`
	W  float64 `json:"w,omitempty"`
	H  float64 `json:"h,omitempty"`
	R  float64 `json:"r,omitempty"`
	C  string  `json:"c"` // a colour's name
	O  float64 `json:"o,omitempty"`

	S      string  `json:"s,omitempty"`
	Size   float64 `json:"size,omitempty"`
	Weight int     `json:"weight,omitempty"`
	Anchor string  `json:"anchor,omitempty"` // start | middle | end: always the left, middle or right of the line as seen
	Track  float64 `json:"track,omitempty"`  // space between letters, in ems
	Bind   string  `json:"bind,omitempty"`   // caption: the words come from the owner, typed in the editor
	Max    float64 `json:"max,omitempty"`    // with Bind: the width to fit in, and the smallest size
	Min    float64 `json:"min,omitempty"`

	// Rot turns the element round (PX, PY), in degrees
	Rot float64 `json:"rot,omitempty"`
	PX  float64 `json:"px,omitempty"`
	PY  float64 `json:"py,omitempty"`

	// fade: from C at O, at the top, to C2 at O2, at the bottom
	C2 string  `json:"c2,omitempty"`
	O2 float64 `json:"o2,omitempty"`

	D      string  `json:"d,omitempty"` // M, L, C and Z, all absolute. On a photo or a set: what it is cut to
	Stroke float64 `json:"stroke,omitempty"`

	Dots *Dots `json:"dots,omitempty"` // on a path or a rect: the dots that shade it

	under bool // a plinth: it may run on under our line
	art   bool // part of a picture: not turned round for a language read from the right
}

// Scene is a card at one size
type Scene struct {
	W     int    `json:"w"`
	H     int    `json:"h"`
	Paper string `json:"paper"` // the ground's colour name
	Els   []El   `json:"els"`
}

// Show is the owner's switches
type Show struct {
	Site    bool
	Link    bool
	Caption string
	Photo   image.Image // the owner's own, already no bigger than it needs to be
}

func (s Show) has(cond string) bool {
	for _, c := range strings.Fields(cond) {
		on := false
		switch strings.TrimPrefix(c, "no-") {
		case "site":
			on = s.Site
		case "link":
			on = s.Link
		case "caption":
			on = s.Caption != ""
		}
		if on == strings.HasPrefix(c, "no-") {
			return false
		}
	}
	return true
}

func hexColor(s string) color.RGBA {
	v, _ := strconv.ParseUint(strings.TrimPrefix(s, "#"), 16, 32)
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

type painter struct {
	m    *image.RGBA
	t    *typer
	z    *pen
	inks map[string]string
	e    *easel
}

// pen takes places on the card, turns them if the element is turned, and draws in the strip at hand
type pen struct {
	z        *vector.Rasterizer
	ox, oy   float64
	px, py   float64
	sin, cos float64 // cos 0 and sin 0: not turned
}

func (p *pen) at(x, y float64) (float32, float32) {
	if p.sin != 0 {
		dx, dy := x-p.px, y-p.py
		x, y = p.px+dx*p.cos-dy*p.sin, p.py+dx*p.sin+dy*p.cos
	}
	return float32(x - p.ox), float32(y - p.oy)
}

func (p *pen) MoveTo(x, y float64) { p.z.MoveTo(p.at(x, y)) }
func (p *pen) LineTo(x, y float64) { p.z.LineTo(p.at(x, y)) }
func (p *pen) QuadTo(a, b, x, y float64) {
	ax, ay := p.at(a, b)
	bx, by := p.at(x, y)
	p.z.QuadTo(ax, ay, bx, by)
}
func (p *pen) CubeTo(a, b, c, d, x, y float64) {
	ax, ay := p.at(a, b)
	bx, by := p.at(c, d)
	cx, cy := p.at(x, y)
	p.z.CubeTo(ax, ay, bx, by, cx, cy)
}
func (p *pen) ClosePath() { p.z.ClosePath() }

// a picture's working memory is used again: a story is 8 MB, and 100 in a row should not be 800
type easel struct {
	m   image.RGBA
	z   *vector.Rasterizer
	png *png.EncoderBuffer
	cut []uint8      // where a shape is, for its dots
	win []uint8      // what a picture is cut to
	out bytes.Buffer // the file as it is written
}

// Get and Put lend the PNG writer its buffers
func (e *easel) Get() *png.EncoderBuffer  { return e.png }
func (e *easel) Put(b *png.EncoderBuffer) { e.png = b }

// one easel, as pictures are drawn one at a time, and it goes half a minute after the last picture
var easels = struct {
	idle chan *easel
	mu   sync.Mutex
	end  *time.Timer
}{idle: make(chan *easel, 1)}

func borrow() *easel {
	select {
	case e := <-easels.idle:
		return e
	default:
		return &easel{z: vector.NewRasterizer(1, 1)}
	}
}

func giveBack(e *easel) {
	select {
	case easels.idle <- e:
	default:
	}
	easels.mu.Lock()
	defer easels.mu.Unlock()
	if easels.end == nil {
		easels.end = time.AfterFunc(30*time.Second, func() {
			for {
				select {
				case <-easels.idle:
				default:
					return
				}
			}
		})
	} else {
		easels.end.Reset(30 * time.Second)
	}
}

// Paint makes the PNG
func Paint(s Scene, inks map[string]string, show Show) []byte {
	t := typers.Get().(*typer)
	defer typers.Put(t)
	e := borrow()
	defer giveBack(e)
	m := &e.m
	if n := s.W * s.H * 4; cap(m.Pix) < n {
		m.Pix = make([]uint8, n, max(n, 1080*1920*4)) // the biggest size, so any other fits in it later
	} else {
		m.Pix = m.Pix[:n]
	}
	m.Stride, m.Rect = s.W*4, image.Rect(0, 0, s.W, s.H)
	p := &painter{m: m, t: t, z: &pen{z: e.z}, inks: inks, e: e}
	draw.Draw(m, m.Bounds(), image.NewUniform(hexColor(inks[first(s.Paper, "ground")])), image.Point{}, draw.Src)
	for _, x := range s.Els {
		if !show.has(x.If) {
			continue
		}
		p.el(x, show)
	}
	if s.photo() {
		return photograph(m)
	}
	return encode(m, e)
}

func (p *painter) el(e El, show Show) {
	c := see(hexColor(p.inks[e.C]), e.O)
	p.z.sin, p.z.cos, p.z.px, p.z.py = 0, 0, e.PX, e.PY
	if e.Rot != 0 {
		p.z.sin, p.z.cos = math.Sincos(e.Rot * math.Pi / 180)
	}
	switch e.T {
	case "photo":
		if show.Photo != nil {
			cover(p.m, image.Rect(int(e.X), int(e.Y), int(e.X+e.W), int(e.Y+e.H)), show.Photo, p.mask(e.D))
		}
	case "set":
		hang(p.m, e.S, int(e.X), int(e.Y), p.mask(e.D))
	case "fade": // a line of pixels at a time
		a, b, o2 := hexColor(p.inks[e.C]), hexColor(p.inks[first(e.C2, e.C)]), e.O2
		o1 := e.O
		if o1 == 0 && o2 == 0 {
			o1, o2 = 1, 1
		}
		y0, y1 := int(e.Y), int(e.Y+e.H)
		for y := y0; y < y1; y++ {
			t := (float64(y-y0) + 0.5) / float64(y1-y0)
			mix := func(u, v uint8) uint8 { return uint8(math.Round(float64(u) + (float64(v)-float64(u))*t)) }
			o := o1 + (o2-o1)*t
			k := color.RGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), 255}
			draw.Draw(p.m, image.Rect(int(e.X), y, int(e.X+e.W), y+1), image.NewUniform(color.RGBA{uint8(float64(k.R) * o), uint8(float64(k.G) * o), uint8(float64(k.B) * o), uint8(255 * o)}), image.Point{}, draw.Over)
		}
	case "rect":
		shape := func() { roundRect(p.z, e.X, e.Y, e.W, e.H, e.R) }
		p.fill(e.X, e.Y, e.X+e.W, e.Y+e.H, c, shape)
		p.dots(e.X, e.Y, e.X+e.W, e.Y+e.H, e.Dots, shape)
	case "text":
		s, size := e.S, e.Size
		if e.Bind == "caption" {
			s, size = p.t.fit(e.Weight, e.Size, e.Min, e.Track, p.t.drawable(show.Caption), e.Max)
		}
		w := p.t.wide(e.Weight, size, e.Track, s)
		x0 := e.X
		switch e.Anchor {
		case "middle":
			x0 -= w / 2
		case "end":
			x0 -= w
		}
		// room round the letters for tails, accents and overhang
		p.fill(x0-size*0.3, e.Y-size*1.25, x0+w+size*0.3, e.Y+size*0.5, c, func() {
			p.t.trace(p.z, e.Weight, size, e.Track, s, e.X, e.Y, e.Anchor)
		})
	case "path":
		pts := flatten(e.D)
		x0, y0, x1, y1 := bounds(pts)
		g := e.Stroke
		shape := func() {
			for _, line := range pts {
				if e.Stroke > 0 {
					strokeLine(p.z, line, e.Stroke/2)
					continue
				}
				for i, q := range line {
					if i == 0 {
						p.z.MoveTo(q[0], q[1])
					} else {
						p.z.LineTo(q[0], q[1])
					}
				}
				p.z.ClosePath()
			}
		}
		p.fill(x0-g, y0-g, x1+g, y1+g, c, shape)
		p.dots(x0, y0, x1, y1, e.Dots, shape)
	}
}

// dots shades a shape just filled: the cells that are lit, where the shape is
func (p *painter) dots(x0, y0, x1, y1 float64, d *Dots, shape func()) {
	if d == nil {
		return
	}
	r := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1))).Intersect(p.m.Rect)
	c := hexColor(p.inks[d.C])
	for y := r.Min.Y; y < r.Max.Y; y += strip {
		b := image.Rect(r.Min.X, y, r.Max.X, min(y+strip, r.Max.Y))
		n := b.Dx() * b.Dy()
		if cap(p.e.cut) < n {
			p.e.cut = make([]uint8, max(n, 1200*strip)) // the widest card
		}
		m := &image.Alpha{Pix: p.e.cut[:n], Stride: b.Dx(), Rect: image.Rect(0, 0, b.Dx(), b.Dy())}
		clear(m.Pix)
		p.z.z.Reset(b.Dx(), b.Dy())
		p.z.ox, p.z.oy = float64(b.Min.X), float64(b.Min.Y)
		shape()
		p.z.z.Draw(m, m.Rect, image.Opaque, image.Point{})
		for v := b.Min.Y; v < b.Max.Y; v++ {
			if v%ditherCell >= ditherDot {
				continue
			}
			row := v / ditherCell
			tone, lights := d.row(row), dither[row%ditherN*ditherN:][:ditherN]
			for q := b.Min.X / ditherCell; q*ditherCell < b.Max.X; q++ {
				if int(lights[q%ditherN]) >= tone {
					continue
				}
				for u := max(q*ditherCell, b.Min.X); u < min(q*ditherCell+ditherDot, b.Max.X); u++ {
					a := uint32(m.Pix[(v-b.Min.Y)*m.Stride+u-b.Min.X])
					if a == 0 {
						continue
					}
					o := p.m.Pix[p.m.PixOffset(u, v):][:3:3]
					for i, k := range [3]uint8{c.R, c.G, c.B} {
						o[i] = uint8((uint32(k)*a + uint32(o[i])*(255-a) + 127) / 255)
					}
				}
			}
		}
	}
}

// see is a colour seen through: o is how much of it there is, none said is all
func see(c color.RGBA, o float64) color.RGBA {
	if o <= 0 || o >= 1 {
		return c
	}
	return color.RGBA{uint8(float64(c.R) * o), uint8(float64(c.G) * o), uint8(float64(c.B) * o), uint8(255 * o)}
}

// a tall shape is drawn in strips, so a whole chart needs no more working memory than a line of text
const strip = 96

// fill draws a shape in a box no bigger than it needs
func (p *painter) fill(x0, y0, x1, y1 float64, c color.RGBA, shape func()) {
	if p.z.sin != 0 {
		p.z.ox, p.z.oy = 0, 0
		a, b, d, e := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
		for _, q := range [][2]float64{{x0, y0}, {x1, y0}, {x0, y1}, {x1, y1}} {
			x, y := p.z.at(q[0], q[1])
			a, b, d, e = math.Min(a, float64(x)), math.Min(b, float64(y)), math.Max(d, float64(x)), math.Max(e, float64(y))
		}
		x0, y0, x1, y1 = a, b, d, e
	}
	r := image.Rect(int(math.Floor(x0)), int(math.Floor(y0)), int(math.Ceil(x1)), int(math.Ceil(y1))).Intersect(p.m.Bounds())
	if r.Empty() {
		return
	}
	u := image.NewUniform(c)
	for y := r.Min.Y; y < r.Max.Y; y += strip {
		b := image.Rect(r.Min.X, y, r.Max.X, min(y+strip, r.Max.Y))
		p.z.z.Reset(b.Dx(), b.Dy())
		p.z.ox, p.z.oy = float64(b.Min.X), float64(b.Min.Y)
		shape()
		p.z.z.Draw(p.m, b, u, image.Point{})
	}
}

func roundRect(z *pen, x, y, w, h, r float64) {
	r = math.Min(r, math.Min(w, h)/2)
	k := r * 0.5523
	z.MoveTo(x+r, y)
	z.LineTo(x+w-r, y)
	z.CubeTo(x+w-r+k, y, x+w, y+r-k, x+w, y+r)
	z.LineTo(x+w, y+h-r)
	z.CubeTo(x+w, y+h-r+k, x+w-r+k, y+h, x+w-r, y+h)
	z.LineTo(x+r, y+h)
	z.CubeTo(x+r-k, y+h, x, y+h-r+k, x, y+h-r)
	z.LineTo(x, y+r)
	z.CubeTo(x, y+r-k, x+r-k, y, x+r, y)
	z.ClosePath()
}

type pt = [2]float64

// flatten reads a path as straight lines, curves in 16 steps
func flatten(d string) [][]pt {
	f := strings.Fields(d)
	num := func(i int) float64 { v, _ := strconv.ParseFloat(f[i], 64); return v }
	var out [][]pt
	var cur []pt
	for i := 0; i < len(f); {
		switch f[i] {
		case "M":
			if len(cur) > 0 {
				out = append(out, cur)
			}
			cur = []pt{{num(i + 1), num(i + 2)}}
			i += 3
		case "L":
			cur = append(cur, pt{num(i + 1), num(i + 2)})
			i += 3
		case "C":
			a := cur[len(cur)-1]
			b, c, e := pt{num(i + 1), num(i + 2)}, pt{num(i + 3), num(i + 4)}, pt{num(i + 5), num(i + 6)}
			for s := 1; s <= 16; s++ {
				t := float64(s) / 16
				u := 1 - t
				cur = append(cur, pt{
					u*u*u*a[0] + 3*u*u*t*b[0] + 3*u*t*t*c[0] + t*t*t*e[0],
					u*u*u*a[1] + 3*u*u*t*b[1] + 3*u*t*t*c[1] + t*t*t*e[1],
				})
			}
			i += 7
		default:
			i++
		}
	}
	if len(cur) > 0 {
		out = append(out, cur)
	}
	return out
}

func bounds(ls [][]pt) (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, l := range ls {
		for _, p := range l {
			x0, y0, x1, y1 = math.Min(x0, p[0]), math.Min(y0, p[1]), math.Max(x1, p[0]), math.Max(y1, p[1])
		}
	}
	return
}

// strokeLine lays a round-ended bar along each piece, all turning the same way, so they join as one
func strokeLine(z *pen, l []pt, r float64) {
	dot := func(p pt) {
		const n = 20
		for i := 0; i <= n; i++ {
			a := 2 * math.Pi * float64(i) / n
			x, y := p[0]+r*math.Cos(a), p[1]+r*math.Sin(a)
			if i == 0 {
				z.MoveTo(x, y)
			} else {
				z.LineTo(x, y)
			}
		}
		z.ClosePath()
	}
	for i, p := range l {
		if r > 1.5 { // a hair's end needs no rounding
			dot(p)
		}
		if i == 0 {
			continue
		}
		q := l[i-1]
		dx, dy := p[0]-q[0], p[1]-q[1]
		n := math.Hypot(dx, dy)
		if n == 0 {
			continue
		}
		nx, ny := -dy/n*r, dx/n*r
		z.MoveTo(q[0]-nx, q[1]-ny)
		z.LineTo(p[0]-nx, p[1]-ny)
		z.LineTo(p[0]+nx, p[1]+ny)
		z.LineTo(q[0]+nx, q[1]+ny)
		z.ClosePath()
	}
}

// MaxBytes: a picture any bigger is not shown in full by WhatsApp's link preview
const MaxBytes = 600 << 10

// encode writes the PNG. Cards are flat, so this is far under the limit; if one ever is not, it is
// drawn again in 256 colours
func encode(m *image.RGBA, e *easel) []byte {
	b := &e.out
	b.Reset()
	(&png.Encoder{CompressionLevel: png.DefaultCompression, BufferPool: e}).Encode(b, m)
	if b.Len() <= MaxBytes {
		return bytes.Clone(b.Bytes())
	}
	q := image.NewPaletted(m.Bounds(), commonest(m))
	draw.Draw(q, q.Bounds(), m, image.Point{}, draw.Src)
	b.Reset()
	(&png.Encoder{CompressionLevel: png.BestCompression}).Encode(b, q)
	return bytes.Clone(b.Bytes())
}

// commonest: the 256 colours the picture uses most
func commonest(m *image.RGBA) color.Palette {
	n := map[color.RGBA]int{}
	for i := 0; i+3 < len(m.Pix); i += 4 {
		n[color.RGBA{m.Pix[i] &^ 3, m.Pix[i+1] &^ 3, m.Pix[i+2] &^ 3, 255}]++
	}
	var p color.Palette
	for len(p) < 256 && len(n) > 0 {
		var best color.RGBA
		top := 0
		for c, k := range n {
			if k > top {
				best, top = c, k
			}
		}
		p = append(p, best)
		delete(n, best)
	}
	return p
}

/* ── a photo: the owner's, or one of our sets ── */

func (s Scene) photo() bool {
	for _, e := range s.Els {
		if e.T == "photo" || e.T == "set" {
			return true
		}
	}
	return false
}

// drawPath lays an outline down to be filled
func drawPath(z *pen, d string) {
	for _, line := range flatten(d) {
		for i, q := range line {
			if i == 0 {
				z.MoveTo(q[0], q[1])
			} else {
				z.LineTo(q[0], q[1])
			}
		}
		z.ClosePath()
	}
}

// mask is an outline as something to paint through
func (p *painter) mask(d string) *image.Alpha {
	if d == "" {
		return nil
	}
	x0, y0, x1, y1 := bounds(flatten(d))
	r := image.Rect(int(x0), int(y0), int(math.Ceil(x1)), int(math.Ceil(y1))).Intersect(p.m.Rect)
	n := r.Dx() * r.Dy()
	if cap(p.e.win) < n {
		p.e.win = make([]uint8, n)
	}
	m := &image.Alpha{Pix: p.e.win[:n], Stride: r.Dx(), Rect: r} // nothing of it outside
	clear(m.Pix)
	for y := r.Min.Y; y < r.Max.Y; y += strip {
		b := image.Rect(r.Min.X, y, r.Max.X, min(y+strip, r.Max.Y))
		p.z.z.Reset(b.Dx(), b.Dy())
		p.z.ox, p.z.oy = float64(b.Min.X), float64(b.Min.Y)
		drawPath(p.z, d)
		p.z.z.Draw(m, b, image.Opaque, image.Point{})
	}
	return m
}

// cover fills a place with a photo, its middle kept
func cover(dst *image.RGBA, d image.Rectangle, src image.Image, mask *image.Alpha) {
	b := src.Bounds()
	k := math.Max(float64(d.Dx())/float64(b.Dx()), float64(d.Dy())/float64(b.Dy()))
	w, h := float64(d.Dx())/k, float64(d.Dy())/k
	x, y := float64(b.Min.X)+(float64(b.Dx())-w)/2, float64(b.Min.Y)+(float64(b.Dy())-h)/2
	var o *xdraw.Options
	if mask != nil {
		o = &xdraw.Options{DstMask: mask}
	}
	xdraw.BiLinear.Scale(dst, d, src, image.Rect(int(x), int(y), int(math.Ceil(x+w)), int(math.Ceil(y+h))).Intersect(b), draw.Over, o)
}

// photograph writes a card with a photo on it: a JPEG, as a PNG of one would be many megabytes
func photograph(m *image.RGBA) []byte {
	var b bytes.Buffer
	b.Grow(MaxBytes)
	for _, q := range []int{90, 82, 74, 64, 50} {
		b.Reset()
		jpeg.Encode(&b, m, &jpeg.Options{Quality: q})
		if b.Len() <= MaxBytes {
			break
		}
	}
	return b.Bytes()
}
