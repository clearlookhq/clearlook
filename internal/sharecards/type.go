package sharecards

import (
	"bytes"
	_ "embed"
	"log/slog"
	"math"
	"strings"
	"sync"
	"unicode"

	"github.com/go-text/typesetting/di"
	"github.com/go-text/typesetting/font"
	"github.com/go-text/typesetting/font/opentype"
	"github.com/go-text/typesetting/language"
	"github.com/go-text/typesetting/shaping"
	"golang.org/x/image/math/fixed"
)

/* Letters on a card: Inter for Latin, Greek and Cyrillic and every currency sign we use; Noto Sans
 * for Arabic, Hebrew and Devanagari. All are built in (SIL Open Font License, fonts/OFL.txt).
 * go-text (BSD) shapes them, so Arabic joins and a right-to-left line reads the right way. */

//go:embed fonts/inter-500.ttf
var inter500 []byte

//go:embed fonts/inter-600.ttf
var inter600 []byte

// the big numbers' cut, drawn to be seen large, and the brush (Knewave, Latin letters)
//
//go:embed fonts/display-500.ttf
var display500 []byte

//go:embed fonts/display-800.ttf
var display800 []byte

//go:embed fonts/brush.ttf
var brushFont []byte

//go:embed fonts/noto-arabic.ttf
var notoArabic []byte

//go:embed fonts/noto-hebrew.ttf
var notoHebrew []byte

//go:embed fonts/noto-devanagari.ttf
var notoDeva []byte

type family struct{ faces []*font.Face }

// ResolveFace picks the first built-in font that can draw the letter
func (f *family) ResolveFace(r rune) *font.Face {
	for _, x := range f.faces {
		if _, ok := x.NominalGlyph(r); ok {
			return x
		}
	}
	return f.faces[0]
}

// The weights an element may ask for. 500 and 600 are for reading; the others are for looking at
const (
	wBrush = 400
	wBig   = 550
	wLoud  = 800
)

// typer shapes text. A font's face and the shaper keep working memory, so one typer serves one
// picture at a time (typers hands them out).
type typer struct {
	fams   map[int]*family
	shaper shaping.HarfbuzzShaper
	seg    shaping.Segmenter
	wrap   shaping.LineWrapper
}

// the fonts are read once; a face is a light view of one, with its own working memory
var built = sync.OnceValue(func() [8]*font.Font {
	var out [8]*font.Font
	for i, b := range [][]byte{inter500, inter600, notoArabic, notoHebrew, notoDeva, display500, display800, brushFont} {
		f, err := font.ParseTTF(bytes.NewReader(b))
		if err != nil {
			panic(err) // the fonts are ours, built in
		}
		out[i] = f.Font
	}
	return out
})

func newTyper() *typer {
	f := built()
	rest := []*font.Face{font.NewFace(f[2]), font.NewFace(f[3]), font.NewFace(f[4])}
	fam := func(first ...int) *family {
		var l []*font.Face
		for _, i := range first {
			l = append(l, font.NewFace(f[i]))
		}
		return &family{append(l, rest...)}
	}
	return &typer{fams: map[int]*family{500: fam(0), 600: fam(1), wBig: fam(5), wLoud: fam(6), wBrush: fam(7, 6)}}
}

var typers = sync.Pool{New: func() any { return newTyper() }}

// drawable leaves out what no built-in font can draw (emoji, rare scripts) and says what went
func (t *typer) drawable(s string) string {
	var gone []rune
	out := strings.Map(func(r rune) rune {
		if r == '‌' || r == '‍' || unicode.Is(unicode.Mn, r) {
			return r
		}
		if unicode.IsSpace(r) && r != ' ' && r != ' ' {
			return ' '
		}
		if unicode.IsControl(r) || r == '️' || isBidiMark(r) {
			return -1
		}
		for _, f := range t.fams[500].faces {
			if _, ok := f.NominalGlyph(r); ok {
				return r
			}
		}
		gone = append(gone, r)
		return -1
	}, s)
	if len(gone) > 0 {
		slog.Warn("share card: letters no built-in font has", "count", len(gone), "first", "U+"+strings.ToUpper(hex(gone[0])))
	}
	return strings.Join(strings.Fields(out), " ")
}

// marks that turn text round: never let through, so a caption can't reorder what a card says
func isBidiMark(r rune) bool {
	return r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 || r == 0x200e || r == 0x200f || r == 0x061c
}

func hex(r rune) string {
	const d = "0123456789abcdef"
	var b []byte
	for v := uint32(r); v > 0; v >>= 4 {
		b = append([]byte{d[v&15]}, b...)
	}
	return string(b)
}

// rtl: the line's first letter with a direction is Arabic or Hebrew
func rtl(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Arabic, r) && !unicode.IsDigit(r) || unicode.Is(unicode.Hebrew, r) {
			return true
		}
		if unicode.IsLetter(r) {
			return false
		}
	}
	return false
}

// line shapes one line and gives its runs in the order they are seen, left to right, and its width
func (t *typer) line(weight int, size, spacing float64, s string) ([]shaping.Output, float64) {
	if s == "" {
		return nil, 0
	}
	fam := t.fams[weight]
	if fam == nil {
		fam = t.fams[500]
	}
	dir := di.DirectionLTR
	if rtl(s) {
		dir = di.DirectionRTL
	}
	text := []rune(s)
	parts := t.seg.Split(shaping.Input{Text: text, RunStart: 0, RunEnd: len(text), Direction: dir, Size: fixed.Int26_6(size * 64), Language: language.NewLanguage("en")}, fam)
	outs := make([]shaping.Output, 0, len(parts))
	for _, p := range parts {
		outs = append(outs, t.shaper.ShapeNoExtents(p))
	}
	lines, _ := t.wrap.WrapParagraph(shaping.WrapConfig{Direction: dir, DisableTrailingWhitespaceTrim: true}, 1<<24, text, shaping.NewSliceIterator(outs))
	if len(lines) == 0 {
		return nil, 0
	}
	seen := make([]shaping.Output, len(lines[0]))
	var w float64
	n := 0
	for _, r := range lines[0] {
		seen[r.VisualIndex] = r
		w += float64(r.Advance) / 64
		n += len(r.Glyphs)
	}
	return seen, w + spacing*size*float64(n)
}

func (t *typer) wide(weight int, size, spacing float64, s string) float64 {
	_, w := t.line(weight, size, spacing, s)
	return w
}

// fit: the size that fits max, never under min; past that the end goes, for "..."
func (t *typer) fit(weight int, size, min, spacing float64, s string, max float64) (string, float64) {
	w := t.wide(weight, size, spacing, s)
	if w <= max || max <= 0 {
		return s, size
	}
	// letters round to whole steps, so a size worked out from the width may be a hair too wide
	for size = math.Max(min, math.Floor(size*max/w*2)/2); ; size = math.Max(min, size-1) {
		if t.wide(weight, size, spacing, s) <= max {
			return s, size
		}
		if size == min {
			break
		}
	}
	r := []rune(s)
	for len(r) > 1 && t.wide(weight, size, spacing, string(r)+"…") > max {
		r = r[:len(r)-1]
	}
	return strings.TrimSpace(string(r)) + "…", size
}

// trace adds a line of text to z, its start, middle or end at x, its feet at y
type tracer interface {
	MoveTo(x, y float64)
	LineTo(x, y float64)
	QuadTo(a, b, x, y float64)
	CubeTo(a, b, c, d, x, y float64)
	ClosePath()
}

func (t *typer) trace(z tracer, weight int, size, spacing float64, s string, x, y float64, anchor string) {
	runs, w := t.line(weight, size, spacing, s)
	switch anchor {
	case "middle":
		x -= w / 2
	case "end":
		x -= w
	}
	for _, r := range runs {
		k := size / float64(r.Face.Upem())
		for _, g := range r.Glyphs {
			gx, gy := x+float64(g.XOffset)/64, y-float64(g.YOffset)/64
			if o, ok := r.Face.GlyphData(g.GlyphID).(font.GlyphOutline); ok {
				open := false
				pt := func(p opentype.SegmentPoint) (float64, float64) {
					return gx + float64(p.X)*k, gy - float64(p.Y)*k
				}
				for _, seg := range o.Segments {
					a, b := pt(seg.Args[0])
					switch seg.Op {
					case opentype.SegmentOpMoveTo:
						if open {
							z.ClosePath()
						}
						z.MoveTo(a, b)
						open = true
					case opentype.SegmentOpLineTo:
						z.LineTo(a, b)
					case opentype.SegmentOpQuadTo:
						c, d := pt(seg.Args[1])
						z.QuadTo(a, b, c, d)
					case opentype.SegmentOpCubeTo:
						c, d := pt(seg.Args[1])
						e, f := pt(seg.Args[2])
						z.CubeTo(a, b, c, d, e, f)
					}
				}
				if open {
					z.ClosePath()
				}
			}
			x += float64(g.Advance)/64 + spacing*size
		}
	}
}
