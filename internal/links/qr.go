package links

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strconv"
	"strings"

	qrcode "github.com/skip2/go-qrcode"
)

// QR codes (30.7): made in process. Square or round modules, any colours with a contrast check,
// a 4-module quiet zone, SVG for print and PNG for screens. The code encodes the short link with
// ?qr=1, so scans are told apart from clicks.

type QROptions struct {
	FG, BG string
	Size   int    // raster px, 256 to 4096
	Shape  string // square | round
	Level  string // L | M | Q | H
}

func parseHex(s string, fallback color.RGBA) color.RGBA {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) != 6 {
		return fallback
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return fallback
	}
	return color.RGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), 255}
}

func lum(c color.RGBA) float64 {
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.03928 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
}

// Contrast is the WCAG ratio between the two colours; under 2:1 a code may not scan (30.7).
func Contrast(fg, bg string) float64 {
	a, b := lum(parseHex(fg, color.RGBA{0, 0, 0, 255})), lum(parseHex(bg, color.RGBA{255, 255, 255, 255}))
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

func level(s string) qrcode.RecoveryLevel {
	switch strings.ToUpper(s) {
	case "L":
		return qrcode.Low
	case "M":
		return qrcode.Medium
	case "H":
		return qrcode.Highest
	}
	return qrcode.High // "Quart" in the PRD's words, the default
}

func matrix(content string, o QROptions) ([][]bool, error) {
	q, err := qrcode.New(content, level(o.Level))
	if err != nil {
		return nil, err
	}
	q.DisableBorder = true
	return q.Bitmap(), nil
}

const quiet = 4

// SVG draws the code as vector shapes.
func SVG(content string, o QROptions) ([]byte, error) {
	m, err := matrix(content, o)
	if err != nil {
		return nil, err
	}
	n := len(m) + 2*quiet
	fg, bg := hex(parseHex(o.FG, color.RGBA{0, 0, 0, 255})), hex(parseHex(o.BG, color.RGBA{255, 255, 255, 255}))
	var b bytes.Buffer
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges"><rect width="%d" height="%d" fill="%s"/><g fill="%s">`, n, n, n, n, bg, fg)
	for y, row := range m {
		for x, on := range row {
			if !on {
				continue
			}
			if o.Shape == "round" && !finder(len(m), x, y) {
				fmt.Fprintf(&b, `<circle cx="%.1f" cy="%.1f" r="0.45"/>`, float64(x+quiet)+0.5, float64(y+quiet)+0.5)
			} else {
				fmt.Fprintf(&b, `<rect x="%d" y="%d" width="1" height="1"/>`, x+quiet, y+quiet)
			}
		}
	}
	b.WriteString(`</g></svg>`)
	return b.Bytes(), nil
}

// finder: the three corner squares stay square so phones lock on quickly
func finder(n, x, y int) bool {
	in := func(cx, cy int) bool { return x >= cx && x < cx+7 && y >= cy && y < cy+7 }
	return in(0, 0) || in(n-7, 0) || in(0, n-7)
}

// PNG rasterises the code at o.Size pixels.
func PNG(content string, o QROptions) ([]byte, error) {
	m, err := matrix(content, o)
	if err != nil {
		return nil, err
	}
	size := o.Size
	if size < 256 {
		size = 512
	}
	if size > 4096 {
		size = 4096
	}
	n := len(m) + 2*quiet
	scale := float64(size) / float64(n)
	fg, bg := parseHex(o.FG, color.RGBA{0, 0, 0, 255}), parseHex(o.BG, color.RGBA{255, 255, 255, 255})
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.Draw(img, img.Bounds(), &image.Uniform{bg}, image.Point{}, draw.Src)
	for y, row := range m {
		for x, on := range row {
			if !on {
				continue
			}
			x0, y0 := int(float64(x+quiet)*scale), int(float64(y+quiet)*scale)
			x1, y1 := int(float64(x+quiet+1)*scale), int(float64(y+quiet+1)*scale)
			round := o.Shape == "round" && !finder(len(m), x, y)
			cx, cy, r := float64(x0+x1)/2, float64(y0+y1)/2, float64(x1-x0)*0.45
			for py := y0; py < y1; py++ {
				for px := x0; px < x1; px++ {
					if round {
						dx, dy := float64(px)+0.5-cx, float64(py)+0.5-cy
						if dx*dx+dy*dy > r*r {
							continue
						}
					}
					img.SetRGBA(px, py, fg)
				}
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func hex(c color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
