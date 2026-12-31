package diagnosis

import (
	"encoding/json"
	"math"
	"strings"
	"unicode"
)

/* ─────────────────────────────────────────────────────────
 * WHERE ON THE PAGE A PROBLEM IS (Deep Check PRD, "Grounding on the
 * screenshot")
 *   PageSpeed takes a picture of the whole page on a phone, and says
 *   where each thing it looked at stands, with its first words. A
 *   problem that quotes the page is marked where those words are.
 *
 *   - matched on the page's own words, never on a guess about layout
 *   - the same words in two places: we can't tell which, so no mark
 *   - no place known: no mark. The quote still opens in "What we read"
 * ───────────────────────────────────────────────────────── */

// Place is something on the picture of a page, in percent of its width and height
type Place struct {
	Text string  `json:"t"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

// Marks is where on which picture an issue is
type Marks struct {
	Path  string  `json:"path"`
	Tall  float64 `json:"tall"` // the picture's height for a width of 1
	Boxes []Place `json:"boxes"`
}

const maxPlaces = 120

// places reads every position in a Lighthouse answer. w and h are the picture's size in the page's own pixels
func places(audits map[string]json.RawMessage, w, h float64) []Place {
	if w <= 0 || h <= 0 {
		return nil
	}
	var out []Place
	seen := map[Place]bool{}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, y := range x {
				walk(y)
			}
		case map[string]any:
			r, _ := x["boundingRect"].(map[string]any)
			label, _ := x["nodeLabel"].(string)
			if r != nil && label != "" && !strings.Contains(label, " > ") { // a path of tags, when there are no words
				num := func(k string) float64 { n, _ := r[k].(float64); return n }
				p := Place{Text: clip(label, 100), X: share(num("left"), w), Y: share(num("top"), h), W: share(num("width"), w), H: share(num("height"), h)}
				// hidden, off to the side in a carousel, or the whole page
				if p.W > 0 && p.H > 0 && p.X >= 0 && p.X < 100 && p.Y >= 0 && p.Y < 100 && p.H < 95 && !seen[p] && len(out) < maxPlaces {
					p.W, p.H = min(p.W, 100-p.X), min(p.H, 100-p.Y)
					seen[p] = true
					out = append(out, p)
				}
			}
			for _, y := range x {
				walk(y)
			}
		}
	}
	for _, raw := range audits {
		var v struct {
			Details any `json:"details"`
		}
		if strings.Contains(string(raw), `"boundingRect"`) && json.Unmarshal(raw, &v) == nil {
			walk(v.Details)
		}
	}
	return out
}

func share(n, of float64) float64 { return math.Round(n/of*1000) / 10 }

// pinWords is words only, so line breaks, capitals and marks don't matter
func pinWords(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
}

// where is the smallest thing that holds the words; false when there is none, or several as good
func where(quote string, ps []Place) (Place, bool) {
	q := pinWords(strings.TrimRight(quote, "….")) // a long quote is cut
	if len([]rune(q)) < 4 {
		return Place{}, false
	}
	var best Place
	found, twice := false, false
	for _, p := range ps {
		t := pinWords(strings.TrimRight(p.Text, "…."))
		if !strings.Contains(q, " ") && t != q { // "Home" is not the logo called "Tartine Home"
			continue
		}
		// a label is cut at 80 letters, so a long one may be the start of the quote
		if !(strings.Contains(" "+t+" ", " "+q+" ") || len(t) >= 30 && strings.HasPrefix(q, t)) {
			continue
		}
		a, b := p.W*p.H, best.W*best.H
		switch {
		case !found || a < b && p.within(best):
			best, found, twice = p, true, false
		case best.within(p): // something around it
		case !p.meets(best):
			twice = true
			if a < b {
				best = p
			}
		}
	}
	return best, found && !twice
}

func (a Place) within(b Place) bool {
	return a.X >= b.X-0.5 && a.Y >= b.Y-0.5 && a.X+a.W <= b.X+b.W+0.5 && a.Y+a.H <= b.Y+b.H+0.5
}

func (a Place) meets(b Place) bool {
	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H
}

// mark puts each issue's quotes on the picture of the page they are from
func (d *diag) mark() {
	one := func(i *Issue) {
		if len(i.Quotes) == 0 || len(i.Pages) == 0 {
			return
		}
		lab := d.in.Lab[i.Pages[0]]
		if lab == nil || !lab.Shot || lab.Tall == 0 {
			return
		}
		m := &Marks{Path: i.Pages[0], Tall: lab.Tall}
		for _, q := range i.Quotes {
			p, ok := where(q, lab.Places)
			for _, b := range m.Boxes {
				ok = ok && b != p // twelve cards can be one list
			}
			if ok && len(m.Boxes) < 12 {
				m.Boxes = append(m.Boxes, p)
			}
		}
		if len(m.Boxes) > 0 {
			i.Marks = m
		}
	}
	for i := range d.r.Issues {
		one(&d.r.Issues[i])
	}
	for i := range d.r.Possible {
		one(&d.r.Possible[i])
	}
	if g := d.r.Goal; g != nil {
		for i := range g.Found {
			one(&g.Found[i])
		}
	}
}
