package sharecards

import (
	"fmt"
	"math"
	"regexp"
	"strings"
)

/* ─────────────────────────────────────────────────────────
 * ONE COLOUR MAKES A CARD
 *   The owner picks a colour (ours, or their brand's) and everything else is worked out from it:
 *   the ground, the words, and the things drawn on it. Worked in OKLCH, where a step in lightness looks
 *   the same in every hue. Words are moved until they read at 4.5 to 1 on what is under them, so
 *   no colour anyone picks can make a card that can't be read.
 * ───────────────────────────────────────────────────────── */

// Swatch is a colour offered in the editor
type Swatch struct {
	ID  string `json:"id"`
	Hex string `json:"hex"`
}

// Swatches in the order the editor lists them
var Swatches = []Swatch{{"orange", "#ff6a2b"}, {"pink", "#f58fd2"}, {"violet", "#9d95e6"}, {"blue", "#2aa4dc"}, {"green", "#2fb673"}, {"yellow", "#f6d24c"}, {"red", "#e5564f"}, {"ink", "#3b4046"}}

// each kind of card starts in its own colour
var ownColor = map[string]string{"weekly": "blue", "milestone": "violet", "single": "orange", "growth": "green", "revenue": "yellow", "customer_proof": "pink", "launch": "red", "first_sale": "green", "uptime": "blue", "app": "violet", "year": "orange"}

var hexRe = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// seed is the colour meant: a swatch's name, a hex, or nothing for the card's own
func seed(color, kind string) (string, bool) {
	if color == "" {
		color = ownColor[kind]
	}
	color = strings.ToLower(color)
	for _, s := range Swatches {
		if s.ID == color {
			return s.Hex, true
		}
	}
	return color, hexRe.MatchString(color)
}

type lch struct{ l, c, h float64 }

func toLCH(hex string) lch {
	k := hexColor(hex)
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	r, g, b := f(k.R), f(k.G), f(k.B)
	l := math.Cbrt(0.4122214708*r + 0.5363325363*g + 0.0514459929*b)
	m := math.Cbrt(0.2119034982*r + 0.6806995451*g + 0.1073969566*b)
	s := math.Cbrt(0.0883024619*r + 0.2817188376*g + 0.6299787005*b)
	A := 1.9779984951*l - 2.4285922050*m + 0.4505937099*s
	B := 0.0259040371*l + 0.7827717662*m - 0.8086757660*s
	return lch{0.2104542553*l + 0.7936177850*m - 0.0040720468*s, math.Hypot(A, B), math.Mod(math.Atan2(B, A)*180/math.Pi+360, 360)}
}

// hex gives the colour a screen can show: too strong a one is softened, its hue and lightness kept
func (k lch) hex() string {
	k.l = math.Min(1, math.Max(0, k.l))
	for c := k.c; ; c -= 0.004 {
		c = math.Max(0, c)
		a, b := c*math.Cos(k.h*math.Pi/180), c*math.Sin(k.h*math.Pi/180)
		l, m, s := k.l+0.3963377774*a+0.2158037573*b, k.l-0.1055613458*a-0.0638541728*b, k.l-0.0894841775*a-1.2914855480*b
		l, m, s = l*l*l, m*m*m, s*s*s
		rgb := [3]float64{4.0767416621*l - 3.3077115913*m + 0.2309699292*s, -1.2684380046*l + 2.6097574011*m - 0.3413193965*s, -0.0041960863*l - 0.7034186147*m + 1.7076147010*s}
		in := true
		for _, v := range rgb {
			in = in && v > -0.0005 && v < 1.0005
		}
		if !in && c > 0 {
			continue
		}
		out := "#"
		for _, v := range rgb {
			v = math.Min(1, math.Max(0, v))
			if v <= 0.0031308 {
				v *= 12.92
			} else {
				v = 1.055*math.Pow(v, 1/2.4) - 0.055
			}
			out += fmt.Sprintf("%02x", int(math.Round(v*255)))
		}
		return out
	}
}

func luminance(hex string) float64 {
	c := hexColor(hex)
	f := func(v uint8) float64 {
		x := float64(v) / 255
		if x <= 0.04045 {
			return x / 12.92
		}
		return math.Pow((x+0.055)/1.055, 2.4)
	}
	return 0.2126*f(c.R) + 0.7152*f(c.G) + 0.0722*f(c.B)
}

func contrast(a, b string) float64 {
	x, y := luminance(a), luminance(b)
	return (math.Max(x, y) + 0.05) / (math.Min(x, y) + 0.05)
}

// reads moves a colour lighter or darker until it reads on all of these
func reads(k lch, on ...string) string {
	step := -0.01
	if luminance(on[0]) < 0.18 {
		step = 0.01
	}
	for {
		h := k.hex()
		ok := true
		for _, b := range on {
			ok = ok && contrast(h, b) >= 4.6
		}
		if ok || k.l <= 0 || k.l >= 1 {
			return h
		}
		k.l += step
	}
}

// on is the words' colour on a ground: near white, or the ground's own hue very dark
func on(ground string, h float64) string {
	const white = "#ffffff"
	if contrast(white, ground) >= 4.6 {
		return white
	}
	return reads(lch{0.22, 0.045, h}, ground)
}

// partner is the hue that sits beside another and lifts it: butter by blue, lime by green, peach by violet
func partner(h float64) (hue, strength float64) {
	switch {
	case h < 35 || h >= 335: // pink and red
		return 75, 0.12
	case h < 75: // orange
		return 92, 0.14
	case h < 120: // yellow
		return 55, 0.1
	case h < 185: // green
		return 118, 0.17
	case h < 270: // blue
		return 98, 0.13
	}
	return 55, 0.09 // violet
}

// answer is the one colour that stands up to another wall to wall
func answer(h, grey float64) lch {
	switch {
	case grey < 0.35:
		return lch{0.71, 0.19, 45}
	case h < 35: // red
		return lch{0.9, 0.09, 165}
	case h >= 335: // pink
		return lch{0.89, 0.17, 98}
	case h < 75: // orange
		return lch{0.9, 0.09, 165}
	case h < 120: // yellow
		return lch{0.47, 0.11, 160}
	case h < 185: // green
		return lch{0.71, 0.19, 45}
	case h < 270: // blue
		return lch{0.89, 0.17, 98}
	}
	return lch{0.91, 0.18, 122} // violet
}

// company is the two hues that stand beside one in a drawing
func company(h, grey float64) (second, third float64) {
	switch {
	case grey < 0.35:
		return 255, 50
	case h < 35 || h >= 335: // pink and red
		return 258, 155
	case h < 75: // orange
		return 345, 150
	case h < 120: // yellow
		return 300, 165
	case h < 185: // green
		return 345, 95
	case h < 270: // blue
		return 345, 60
	}
	return 350, 155 // violet
}

// Inks is the colours of a card by name, from one colour and light or dark
func Inks(hex, theme string) map[string]string {
	k := toLCH(hex)
	h, grey := k.h, math.Min(1, k.c/0.09)                               // a grey seed gives greys
	t := func(l, c float64) string { return lch{l, c * grey, h}.hex() } // reads h as it is then
	m := map[string]string{}

	// the drawn looks: a ground, and things in up to five materials, each in light
	mat := func(name string, h, c, l float64) {
		m[name+"1"], m[name+"2"] = lch{0.945 + l/2, 0.04 * c, h}.hex(), lch{0.99, 0.012 * c, h}.hex()
		m[name+"3"], m[name+"4"] = lch{0.765 + l, 0.14 * c, h}.hex(), lch{0.52 + l, 0.135 * c, h}.hex()
		m["on"+name+"1"] = reads(lch{0.3, 0.07 * c, h}, m[name+"1"])
	}
	second, third := company(h, grey)
	m["g1"], m["g2"], m["g3"], m["g4"] = "#ffe08a", "#fff3cc", "#f2b632", "#b97a12" // brass: coins, bands, the best day
	m["ong1"] = "#4a2f05"
	m["m1"], m["m2"], m["m3"], m["m4"] = "#a5f0b4", "#d8fbde", "#4fc476", "#16663c" // money is green everywhere
	m["leaf"], m["rib"] = "#6fdca0", "#1d5b3e"
	m["night"] = t(0.12, 0.02)
	if theme == "dark" {
		mat("a", h, grey, 0)
		mat("b", second, 1, 0)
		mat("c", third, 1, 0)
		m["ground"] = t(0.135, 0.022)
		m["hi"], m["lo"] = lch{0.975, 0.035, 100}.hex(), reads(lch{0.8, 0.1, second}, m["ground"])
		m["quiet"] = m["lo"]
	} else {
		// the ground is the colour itself, so things on it are in the colours beside it
		mat("a", second, 1, 0)
		mat("b", third, 1, 0)
		mat("c", h, 0.35*grey, 0.06)
		g := lch{math.Min(0.82, math.Max(0.42, k.l)), k.c, h}
		// deep enough for white at the size of a headline, where the hue can take it
		for d := g; d.l > g.l-0.11; d.l -= 0.01 {
			if contrast("#ffffff", d.hex()) >= 3 {
				g = d
				break
			}
		}
		m["ground"] = g.hex()
		m["hi"], m["lo"] = on(m["ground"], h), "#ffffff"
		m["quiet"] = m["hi"]
		if m["hi"] == "#ffffff" {
			m["lo"] = reads(lch{0.88, 0.07 * grey, h}, m["ground"])
		} else if contrast("#ffffff", m["ground"]) < 3 {
			m["lo"] = reads(lch{0.42, 0.1 * grey, h}, m["ground"])
		}
	}

	// each material's dots: its face a step deeper, and its walls a step lighter
	for _, k := range "abcgm" {
		n := string(k)
		m[n+"5"], m[n+"6"], m[n+"7"] = between(m[n+"1"], m[n+"3"], 0.4), between(m[n+"3"], m[n+"1"], 0.42), between(m[n+"4"], m[n+"3"], 0.35)
	}

	// the dots on the ground: the same colour a step deeper, or a step lighter on a dark one
	k = toLCH(m["ground"])
	m["speck"] = lch{k.l + map[bool]float64{true: 0.075, false: -0.065}[k.l < 0.4], k.c, k.h}.hex()

	// poster: the plate in a colour that answers the ground, the tag very dark, the mark a step off it
	p := answer(h, grey)
	m["pop"] = p.hex()
	m["onpop"] = on(m["pop"], p.h)
	m["deep"] = t(0.27, 0.07)
	if h > 70 && h < 120 { // yellow gone dark is mud: a deep green instead
		m["deep"] = lch{0.33, 0.075, 160}.hex()
	}
	m["ondeep"] = on(m["deep"], h)
	g := toLCH(m["ground"])
	m["tone"] = lch{g.l + map[bool]float64{true: 0.035, false: -0.045}[g.l < 0.6], g.c, g.h}.hex()
	// photo: white words on a darkened picture, and the brush in a colour beside it
	next, strong := partner(h)
	m["shade"], m["white"] = t(0.13, 0.02), "#ffffff"
	m["brush"] = lch{0.9, math.Max(0.12, strong) * grey, next}.hex()
	m["onbrush"] = on(m["brush"], h)
	st := &sets[hueOf(hex)] // our own pictures come with the colours of the words on them
	m["word"], m["dim"], m["pen"] = st.Word, st.Dim, st.Pen
	m["onpen"] = on(st.Pen, toLCH(st.Pen).h)
	return m
}

// between is a colour part of the way from one to another
func between(a, b string, t float64) string {
	x, y := hexColor(a), hexColor(b)
	f := func(u, v uint8) uint8 { return uint8(math.Round(float64(u) + (float64(v)-float64(u))*t)) }
	return fmt.Sprintf("#%02x%02x%02x", f(x.R, y.R), f(x.G, y.G), f(x.B, y.B))
}
