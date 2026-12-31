package sharecards

import (
	"embed"
	"image"
	"math"
	"net/http"
	"strings"
	"sync"

	"golang.org/x/image/webp"
)

/* ─────────────────────────────────────────────────────────
 * THE PICTURES IN THE POSTER AND PHOTO LOOKS
 *   One for each colour we offer, made by us in Blender (tools/sharecards/sets). Each comes tall
 *   (1080 by 1920, of which a card shows a part) and wide (1200 by 630), and some with a second
 *   layer, see-through but for what stands in front: it goes over the words, or out of its window.
 * ───────────────────────────────────────────────────────── */

//go:embed sets/*.webp
var setFiles embed.FS

type set struct {
	ID    string
	hue   float64
	Top   float64 // where, in the tall one, the things in it begin
	Front bool
	Wide  pt // the same for the wide one: its middle, and its top

	Shade float64 // the photo look: how much of Dim is laid behind the words at the top
	Word  string
	Dim   string
	Pen   string // the brush and the marker
}

// sets fill the whole card, with the words on them
var sets = []set{
	{ID: "flowers", hue: 345, Top: 930, Front: true, Shade: 0.2, Word: "#ffffff", Dim: "#08234f", Pen: "#ffc2e0"},
	{ID: "wall", hue: 43, Top: 620, Shade: 0.42, Word: "#ffffff", Dim: "#6a1a05", Pen: "#ffe08a"},
	{ID: "lemons", hue: 92, Top: 760, Front: true, Shade: 0.36, Word: "#ffffff", Dim: "#0a2f63", Pen: "#ffe14d"},
	{ID: "hedge", hue: 155, Top: 900, Shade: 0.42, Word: "#ffffff", Dim: "#06240f", Pen: "#ffb3dc"},
	{ID: "chair", hue: 235, Top: 820, Front: true, Shade: 0.001, Word: "#10203d", Dim: "#f4f4f2", Pen: "#1463d8"},
	{ID: "lavender", hue: 292, Top: 900, Front: true, Shade: 0.4, Word: "#ffffff", Dim: "#2a1466", Pen: "#ffd9a8"},
	{ID: "balloons", hue: 25, Top: 860, Front: true, Shade: 0.2, Word: "#ffffff", Dim: "#08234f", Pen: "#ffd5cc"},
	{ID: "dunes", hue: -1, Top: 800, Shade: 0.1, Word: "#ffffff", Dim: "#04060b", Pen: "#cfd8ea"}, // for greys
}

// cutouts are the ones cut to a shape on a poster, in the same order
var cutouts = []set{
	{ID: "flowers", Top: 930, Front: true, Wide: pt{900, 48}},
	{ID: "wall", Top: 620, Wide: pt{900, 150}},
	{ID: "lemons", Top: 800, Wide: pt{960, 85}},
	{ID: "hedge", Top: 700, Wide: pt{840, 60}},
	{ID: "chair", Top: 820, Front: true, Wide: pt{840, 135}},
	{ID: "lavender", Top: 850, Front: true, Wide: pt{980, 145}},
	{ID: "balloon", Top: 935, Front: true, Wide: pt{960, 66}},
	{ID: "lamp", Top: 870, Front: true, Wide: pt{910, 155}},
}

// hueOf is which of them is nearest to a colour
func hueOf(hex string) int {
	k := toLCH(first(hex, Swatches[0].Hex))
	if k.c < 0.035 {
		return len(sets) - 1
	}
	best, at := math.Inf(1), 0
	for i, s := range sets[:len(sets)-1] {
		if d := math.Abs(math.Mod(k.h-s.hue+540, 360) - 180); d < best {
			best, at = d, i
		}
	}
	return at
}

// el is the picture on a card, put at at; front is the layer over the words
func (s *set) el(wide, front bool, at pt) El {
	w, h := 1080.0, 1920.0
	if wide {
		w, h = 1200, 630
	}
	e := El{T: "set", S: s.href(wide, front), X: at[0], Y: at[1], W: w, H: h, C: "deep", art: true}
	if front { // its empty top is cut off in the file
		e.H = tallness()[e.S]
		e.Y += h - e.H
	}
	return e
}

// tallness is each file's height
var tallness = sync.OnceValue(func() map[string]float64 {
	out := map[string]float64{}
	l, _ := setFiles.ReadDir("sets")
	for _, d := range l {
		if f, err := setFiles.Open("sets/" + d.Name()); err == nil {
			if c, err := webp.DecodeConfig(f); err == nil {
				out[setsAt+d.Name()] = float64(c.Height)
			}
			f.Close()
		}
	}
	return out
})

const setsAt = "/share-sets/"

func (s *set) href(wide, front bool) string {
	n := s.ID
	if wide {
		n += "-wide"
	}
	if front {
		n += "-front"
	}
	return setsAt + n + ".webp"
}

// hang paints one of our pictures on a card, its top left at x, y
func hang(dst *image.RGBA, href string, x, y int, mask *image.Alpha) {
	f, err := setFiles.Open("sets/" + strings.TrimPrefix(href, setsAt))
	if err != nil {
		return
	}
	defer f.Close()
	m, err := webp.Decode(f)
	if err != nil {
		return
	}
	// WebP keeps its colours in video's narrow range (16 to 235), and Go's reader hands
	// them over as if they were in JPEG's full one, which comes out pale. This reads them as browsers do
	var yc *image.YCbCr
	var a *image.NYCbCrA
	switch k := m.(type) {
	case *image.YCbCr:
		yc = k
	case *image.NYCbCrA:
		yc, a = &k.YCbCr, k
	default:
		return
	}
	r := m.Bounds().Add(image.Pt(x, y)).Intersect(dst.Bounds())
	clip := func(v int) int { return min(255, max(0, v>>16)) }
	for j := r.Min.Y; j < r.Max.Y; j++ {
		row := dst.Pix[dst.PixOffset(r.Min.X, j):]
		for i := r.Min.X; i < r.Max.X; i++ {
			p, o := row[(i-r.Min.X)*4:], 255
			if a != nil {
				if o = int(a.A[a.AOffset(i-x, j-y)]); o == 0 {
					continue
				}
			}
			if mask != nil {
				if o = o * int(mask.AlphaAt(i, j).A) / 255; o == 0 {
					continue
				}
			}
			c := yc.COffset(i-x, j-y)
			l, u, v := 76309*(int(yc.Y[yc.YOffset(i-x, j-y)])-16)+1<<15, int(yc.Cb[c])-128, int(yc.Cr[c])-128
			over := func(at, v int) { p[at] = uint8((v*o + int(p[at])*(255-o) + 127) / 255) }
			over(0, clip(l+104597*v))
			over(1, clip(l-25675*u-53279*v))
			over(2, clip(l+132201*u))
		}
	}
}

// serveSet gives the editor the same pictures. They are ours and the same for everyone
func serveSet(w http.ResponseWriter, r *http.Request) {
	b, err := setFiles.ReadFile("sets/" + r.PathValue("name"))
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Write(b)
}
