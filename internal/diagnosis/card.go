package diagnosis

import (
	"bytes"
	_ "embed"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"net/http"
	"strings"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

/* The picture a shared report shows on X, LinkedIn and WhatsApp: the domain, the answer in one
 * sentence, and where to check your own. Same soft paper as the page, 1200 by 630. */

//go:embed fonts/figtree-500.ttf
var figtree500 []byte

//go:embed fonts/figtree-600.ttf
var figtree600 []byte

var faces = sync.OnceValue(func() [2]*opentype.Font {
	a, _ := opentype.Parse(figtree500)
	b, _ := opentype.Parse(figtree600)
	return [2]*opentype.Font{a, b}
})

// a few finished cards, so a link shared widely isn't drawn again for every reader
type cards struct {
	mu   sync.Mutex
	made map[string][]byte
}

func (c *cards) of(key string, draw func() []byte) []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b := c.made[key]; b != nil {
		return b
	}
	if c.made == nil || len(c.made) >= 100 {
		c.made = map[string][]byte{}
	}
	b := draw()
	c.made[key] = b
	return b
}

type paper struct{ paper, line, ink, mark color.RGBA }

func rgb(v uint32) color.RGBA { return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255} }

// the stage colours of the page (Poster.tsx), as a picture needs them
var papers = map[string]paper{
	"found":     {rgb(0xdbedfb), rgb(0xcbe3f5), rgb(0x1f4258), rgb(0x3f86b0)},
	"clicked":   {rgb(0xece5fd), rgb(0xe1d7f8), rgb(0x41365f), rgb(0x8a6fc0)},
	"stayed":    {rgb(0xffe4cf), rgb(0xfbd8bd), rgb(0x5a3411), rgb(0xbf6b0d)},
	"converted": {rgb(0xd5f3df), rgb(0xc3e8d0), rgb(0x12472c), rgb(0x159a5c)},
	"":          {rgb(0xeff0f2), rgb(0xe4e6e9), rgb(0x2b3240), rgb(0x56606d)},
	"down":      {rgb(0xffe1df), rgb(0xfbd3d0), rgb(0x5d2221), rgb(0xd0443f)},
}

func cardOf(host string, v Verdict) []byte {
	k, title := v.Stage, theirs(v.Title)
	switch v.State {
	case "unreachable":
		k = "down"
	case "healthy":
		k = "converted"
	}
	c, ok := papers[k]
	if !ok {
		c = papers[""]
	}
	m := image.NewRGBA(image.Rect(0, 0, 1200, 630))
	draw.Draw(m, m.Bounds(), image.NewUniform(c.paper), image.Point{}, draw.Src)
	for x := 0; x < 1200; x += 40 {
		draw.Draw(m, image.Rect(x, 0, x+1, 630), image.NewUniform(c.line), image.Point{}, draw.Src)
	}
	for y := 15; y < 630; y += 40 {
		draw.Draw(m, image.Rect(0, y, 1200, y+1), image.NewUniform(c.line), image.Point{}, draw.Src)
	}
	// a white card with a soft edge under it
	for i := 0; i < 18; i++ {
		round(m, 60-float32(i)/3, 66+float32(i), 1080+float32(i)*2/3, 498, 36, color.RGBA{0, 0, 0, 2})
	}
	round(m, 60, 60, 1080, 510, 32, color.RGBA{255, 255, 255, 255})

	write(m, 0, 34, 116, 152, fit(1, 34, host, 800), rgb(0x56606d))
	size, lines := 76.0, wrap(1, 76, title, 960)
	for size > 48 && (len(lines) > 3 || (len(lines) == 3 && size > 66)) {
		size -= 6
		lines = wrap(1, size, title, 960)
	}
	if len(lines) > 3 {
		lines = append(lines[:2], fit(1, size, strings.Join(lines[2:], " "), 960))
	}
	// even lines: the narrowest width that still needs no more of them
	for max := 940.0; max > 420; max -= 20 {
		if next := wrap(1, size, title, max); len(next) > len(lines) || len(lines) > 3 {
			break
		} else {
			lines = next
		}
	}
	lead := size * 1.08
	y := 300 - lead*float64(len(lines)-1)/2 + size*0.34
	for _, l := range lines {
		write(m, 1, size, 114, y, l, c.ink)
		y += lead
	}
	// the mark: a rounded square with an eye in it
	round(m, 116, 466, 52, 52, 13, rgb(0x27272a))
	round(m, 126, 479.5, 32, 25, 12.5, color.RGBA{255, 255, 255, 255})
	round(m, 130, 483.5, 24, 17, 8.5, rgb(0x27272a))
	round(m, 143.5, 489, 6, 6, 3, color.RGBA{255, 255, 255, 255})
	write(m, 1, 32, 184, 503, "Clearlook", rgb(0x2b3240))
	cta := "Check yours free"
	w := wide(1, 28, cta)
	round(m, float32(1084-w-56), 462, float32(w+56), 60, 30, c.mark)
	write(m, 1, 28, 1084-w-28, 502, cta, color.RGBA{255, 255, 255, 255})

	var b bytes.Buffer
	(&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, m)
	return b.Bytes()
}

func face(w int, size float64) font.Face {
	f, err := opentype.NewFace(faces()[w], &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		panic(err) // the fonts are ours, built in
	}
	return f
}

// plain leaves out what the built-in letters can't draw (our own sentences never need it)
func plain(s string) string {
	s = strings.NewReplacer("“", "\"", "”", "\"", "’", "'").Replace(s)
	return strings.Map(func(r rune) rune {
		if r < ' ' || r > 0xff {
			return -1
		}
		return r
	}, s)
}

func wide(w int, size float64, s string) float64 {
	return float64(font.MeasureString(face(w, size), plain(s))) / 64
}

func write(m draw.Image, w int, size, x, y float64, s string, c color.Color) {
	(&font.Drawer{Dst: m, Src: image.NewUniform(c), Face: face(w, size), Dot: fixed.Point26_6{X: fixed.Int26_6(x * 64), Y: fixed.Int26_6(y * 64)}}).DrawString(plain(s))
}

func wrap(w int, size float64, s string, max float64) []string {
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		try := strings.TrimSpace(line + " " + word)
		if line != "" && wide(w, size, try) > max {
			out, line = append(out, line), word
			continue
		}
		line = try
	}
	return append(out, line)
}

// fit shortens a line that is too long, at its end
func fit(w int, size float64, s string, max float64) string {
	if wide(w, size, s) <= max {
		return s
	}
	r := []rune(s)
	for len(r) > 1 && wide(w, size, string(r)+"...") > max {
		r = r[:len(r)-1]
	}
	return strings.TrimSpace(string(r)) + "..."
}

func round(m draw.Image, x, y, w, h, r float32, c color.Color) {
	b := m.Bounds()
	z := vector.NewRasterizer(b.Dx(), b.Dy())
	const k = 0.5523
	z.MoveTo(x+r, y)
	z.LineTo(x+w-r, y)
	z.CubeTo(x+w-r+r*k, y, x+w, y+r-r*k, x+w, y+r)
	z.LineTo(x+w, y+h-r)
	z.CubeTo(x+w, y+h-r+r*k, x+w-r+r*k, y+h, x+w-r, y+h)
	z.LineTo(x+r, y+h)
	z.CubeTo(x+r-r*k, y+h, x, y+h-r+r*k, x, y+h-r)
	z.LineTo(x, y+r)
	z.CubeTo(x, y+r-r*k, x+r-r*k, y, x+r, y)
	z.ClosePath()
	z.Draw(m, b, image.NewUniform(c), image.Point{})
}

func (p *Public) card(w http.ResponseWriter, r *http.Request) {
	host, ok := p.hostIn(w, r)
	if !ok {
		return
	}
	v := p.view(r.Context(), host)
	if v.State != "ok" || v.Report.Quiet {
		http.NotFound(w, r)
		return
	}
	b := p.cards.of(host+"|"+v.Report.RanAt, func() []byte { return cardOf(host, v.Report.Verdict) })
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Write(b)
}
