package diagnosis

import (
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

/* ─────────────────────────────────────────────────────────
 * THE PAGE AS A PERSON MEETS IT
 *   words      what can be seen, in order, with the headings marked
 *   acts       links and buttons: where they lead, where they sit
 *   pieces     a row of three or more things with a picture or a film,
 *              and the words shown beside each
 *   Only what can be seen counts: hidden text can't speak for the page.
 *   Text inside something that says it is still loading is never the
 *   page's content: a film labelled "constructing 01" until it plays
 *   is a finished film (timothymaarv.me, 13 December 2026)
 * ───────────────────────────────────────────────────────── */

type Words struct {
	Text  string
	Level int    // 1 to 6 for a heading
	In    string // header | nav | footer | ""
}

type Act struct {
	Text, Href, In string
	Button         bool
	Blank          bool   // opens a new tab
	On             string // the page it is on, once pages are read together
	At             int    // how many lines of words come before it
	Look           string // its class: buttons that look the same carry the same one
}

// Pic is a picture or a film a person sees
type Pic struct {
	Src, Alt string
	NoAlt    bool // nothing at all said about it. alt="" is a choice, and means decoration
	Film     bool
	Auto     bool // plays by itself, so everyone downloads it
	In       string
	Lazy     bool // its address is only known to a script, which may change it before it loads
}

// Form is something to fill in
type Form struct {
	Fields  int
	Message bool // it has room for a message
	Button  bool // anything at all to press
	Names   []string
}

// Piece is one of a row of things shown: a project, a product, a post
type Piece struct {
	Shown string // the words a person sees beside it
	Name  string // what only a screen reader is told
	Href  string
	Media bool
	Src   string
	Busy  string // its loading text
}

type Row struct {
	Title  string // the heading or the open tab above it
	Pieces []Piece
}

type Shape struct {
	Lang     string
	Words    []Words
	Acts     []Act
	Rows     []Row
	Tabs     []string // tabs that are closed when the page opens
	Email    string
	Phone    string
	Form     bool // a form that takes a message
	Signup   bool // a form that takes an email
	Password bool
	Search   bool
	Address  bool
	Dates    []string
	Social   []string // addresses on other sites people keep a profile on
	Pics     []Pic
	Forms    []Form
	H1Pic    bool // the main heading is a picture, most often a logo
}

const wordsKept, actsKept, picsKept = 400, 300, 120

var blocks = map[atom.Atom]bool{atom.P: true, atom.Div: true, atom.Section: true, atom.Article: true, atom.Main: true, atom.Header: true, atom.Footer: true, atom.Nav: true, atom.Aside: true, atom.Ul: true, atom.Ol: true, atom.Li: true, atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true, atom.Figure: true, atom.Figcaption: true, atom.Blockquote: true, atom.Table: true, atom.Tr: true, atom.Td: true, atom.Th: true, atom.Dl: true, atom.Dt: true, atom.Dd: true, atom.Form: true, atom.Button: true, atom.Address: true, atom.Br: true, atom.Label: true, atom.Summary: true, atom.Details: true, atom.Body: true}
var levels = map[atom.Atom]int{atom.H1: 1, atom.H2: 2, atom.H3: 3, atom.H4: 4, atom.H5: 5, atom.H6: 6}

var unseenRe = regexp.MustCompile(`(^|[\s:])(sr-only|visually-hidden|visuallyhidden|screen-reader-text|invisible)($|\s)`)
var gone = regexp.MustCompile(`(?i)display\s*:\s*none|visibility\s*:\s*hidden`)
var buttonRe = regexp.MustCompile(`(?i)(^|[\s_-])(btn|button|cta)($|[\s_-])`)
var busyRe = regexp.MustCompile(`(?i)(^|[\s_-])(skeleton|shimmer|spinner|loader|loading|preloader)($|[\s_-])`)
var socialRe = regexp.MustCompile(`(?i)^(?:www\.|m\.)?(twitter|x|linkedin|instagram|facebook|tiktok|youtube|github|dribbble|behance|threads|bsky|t|wa|calendly|cal|read|pinterest|medium)\.(?:com|net|me|app|cv|social)$`)

// seen says whether a person sees this element at all
func seen(n *html.Node) bool {
	switch n.DataAtom {
	case atom.Script, atom.Style, atom.Noscript, atom.Template, atom.Svg, atom.Head, atom.Iframe, atom.Object, atom.Select:
		return false
	}
	a := attrs(n)
	if _, off := a["hidden"]; off && !strings.HasPrefix(a["id"], "S:") {
		return false
	}
	return !gone.MatchString(a["style"]) && !unseenRe.MatchString(a["class"])
}

func busy(n *html.Node) bool {
	a := attrs(n)
	return a["aria-busy"] == "true" || busyRe.MatchString(a["class"])
}

func tidy(s string) string { return strings.Join(strings.Fields(s), " ") }

// shown is the text a person sees inside an element, loading text aside
func shown(n *html.Node) (text, loading string) {
	var t, l strings.Builder
	var f func(x *html.Node, wait bool)
	f = func(x *html.Node, wait bool) {
		if x.Type == html.TextNode {
			if wait {
				l.WriteString(x.Data + " ")
			} else {
				t.WriteString(x.Data + " ")
			}
			return
		}
		if x.Type == html.ElementNode {
			if !seen(x) {
				return
			}
			wait = wait || busy(x)
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			f(c, wait)
		}
	}
	f(n, false)
	return tidy(t.String()), tidy(l.String())
}

func readShape(doc *html.Node, base *url.URL) *Shape {
	s := &Shape{}
	var cur strings.Builder
	level, in := 0, ""
	title := "" // the last heading or open tab: what the next row is about
	flush := func() {
		if t := tidy(cur.String()); t != "" && len(s.Words) < wordsKept {
			s.Words = append(s.Words, Words{clip(t, 400), level, in})
			if level > 0 {
				title = t
			}
		}
		cur.Reset()
	}
	to := func(href string) string {
		if strings.HasPrefix(href, "#") || href == "" {
			return href
		}
		return resolve(base, href)
	}
	deep, tries := 0, 0
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if deep > 400 {
			return
		}
		deep++
		defer func() { deep-- }()
		if n.Type == html.TextNode {
			cur.WriteString(n.Data + " ")
			return
		}
		wasLevel, wasIn := level, in
		if n.Type == html.ElementNode {
			a := attrs(n)
			if a["data-cfemail"] != "" || a["data-copy-email"] != "" { // Cloudflare hides addresses from readers of the HTML
				s.Email = "shown"
			}
			if !seen(n) || busy(n) {
				// a film or a picture still loading counts in its row (below), its "loading" words never
				return
			}
			if a["aria-hidden"] == "true" && n.DataAtom != atom.Figure { // decoration, or the second copy of a moving title
				return
			}
			switch n.DataAtom {
			case atom.Html:
				s.Lang = strings.ToLower(a["lang"])
			case atom.Nav:
				flush()
				in = "nav"
			case atom.Footer:
				flush()
				in = "footer"
			case atom.Header:
				if in == "" {
					flush()
					in = "header"
				}
			case atom.Address:
				s.Address = true
			case atom.Time:
				if d := a["datetime"]; len(d) >= 10 && len(s.Dates) < 60 {
					s.Dates = append(s.Dates, d[:10])
				}
			case atom.Img, atom.Video:
				if len(s.Pics) < picsKept {
					alt, said := a["alt"]
					_, auto := a["autoplay"]
					pic := Pic{Alt: clip(tidy(alt), 120), In: in, Film: n.DataAtom == atom.Video, Auto: auto}
					pic.NoAlt = !said && !pic.Film && a["role"] != "presentation" && a["role"] != "none" && a["aria-label"] == "" && a["title"] == ""
					for _, v := range []string{a["src"], a["data-src"], firstSrc(n)} {
						if v = strings.TrimSpace(v); pic.Src == "" && v != "" && !strings.HasPrefix(v, "data:") && len(v) <= longest {
							pic.Src, pic.Lazy = to(v), v != strings.TrimSpace(a["src"]) && n.DataAtom == atom.Img
						}
					}
					if pic.Src != "" || pic.NoAlt {
						s.Pics = append(s.Pics, pic)
					}
				}
			case atom.Form:
				if f := formOf(n); f.Fields > 0 && len(s.Forms) < 10 {
					s.Forms = append(s.Forms, f)
				}
			case atom.H1:
				s.H1Pic = s.H1Pic || holds(n, atom.Img, atom.Svg)
			case atom.Textarea:
				s.Form = true
			case atom.Input:
				switch strings.ToLower(a["type"]) {
				case "email":
					s.Signup = true
				case "password":
					s.Password = true
				case "search":
					s.Search = true
				case "submit", "button":
					if len(s.Acts) < actsKept && a["value"] != "" {
						s.Acts = append(s.Acts, Act{Text: clip(a["value"], 80), In: in, Button: true})
					}
				}
			case atom.A, atom.Button:
				t, _ := shown(n)
				if t == "" {
					t = a["aria-label"]
				}
				href := strings.TrimSpace(a["href"])
				low := strings.ToLower(href)
				switch {
				case strings.HasPrefix(low, "mailto:"):
					s.Email = clip(strings.SplitN(href[7:], "?", 2)[0], 120)
				case strings.HasPrefix(low, "tel:"):
					s.Phone = clip(href[4:], 40)
				}
				if u := to(href); u != "" && !strings.HasPrefix(u, "#") && base != nil {
					if x, err := url.Parse(u); err == nil && !sameSite(x.Host, base.Host) && socialRe.MatchString(x.Host) && len(s.Social) < 40 {
						s.Social = append(s.Social, u)
					}
					href = u
				}
				if a["role"] == "tab" {
					if a["aria-selected"] == "false" {
						if t != "" && len(s.Tabs) < 12 {
							s.Tabs = append(s.Tabs, clip(t, 60))
						}
					} else if a["aria-selected"] == "true" {
						title = t
					}
				} else if len(s.Acts) < actsKept && (t != "" || href != "") {
					s.Acts = append(s.Acts, Act{Text: clip(t, 80), Href: href, In: in, Blank: a["target"] == "_blank", At: len(s.Words), Look: clip(a["class"], 200), Button: n.DataAtom == atom.Button || buttonRe.MatchString(a["class"])})
				}
			}
			if blocks[n.DataAtom] && (level == 0 || levels[n.DataAtom] > 0) { // a heading built from boxes is still one heading
				flush()
			}
			if l := levels[n.DataAtom]; l > 0 {
				level = l
			}
			if tries < 600 && (in == "" || in == "header") { // each one reads all that is inside it
				tries++
				if r := rowOf(n, to); len(r) > 0 && len(s.Rows) < 30 {
					s.Rows = append(s.Rows, Row{clip(title, 80), r})
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
		if n.Type == html.ElementNode && blocks[n.DataAtom] && (wasLevel == 0 || levels[n.DataAtom] > 0) {
			flush()
		}
		level, in = wasLevel, wasIn
	}
	walk(doc)
	flush()
	return s
}

func holds(n *html.Node, kinds ...atom.Atom) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		for _, k := range kinds {
			if c.DataAtom == k {
				return true
			}
		}
		if holds(c, kinds...) {
			return true
		}
	}
	return false
}

// firstSrc is the address of a film written inside it
func firstSrc(n *html.Node) string {
	if n.DataAtom != atom.Video {
		return ""
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.DataAtom == atom.Source {
			return attrs(c)["src"]
		}
	}
	return ""
}

var agreeRe = regexp.MustCompile(`opt.?in|consent|agree|terms|privacy|newsletter|gdpr|marketing|subscribe`)

// formOf counts what a form asks of a person
func formOf(n *html.Node) (f Form) {
	names := map[string]bool{}
	var walk func(x *html.Node)
	walk = func(x *html.Node) {
		if x.Type == html.ElementNode {
			a := attrs(x)
			if !seen(x) && x.DataAtom != atom.Select {
				return
			}
			field := false
			switch x.DataAtom {
			case atom.Button:
				f.Button = true
			case atom.Textarea:
				f.Message, field = true, true
			case atom.Select:
				field = true
			case atom.Input:
				switch strings.ToLower(a["type"]) {
				case "hidden", "reset":
				case "submit", "button", "image":
					f.Button = true
				case "search":
					f.Button = true // search works with Enter, and is no form to judge
				case "radio", "checkbox": // one question, however many answers
					field = !names[a["name"]]
				default:
					field = true
				}
			}
			what := strings.ToLower(strings.Join([]string{a["name"], a["id"], a["placeholder"], a["aria-label"], a["class"]}, " "))
			// a trap for robots that nobody sees, and a box to agree with, aren't questions
			if field && (strings.Contains(what, "honeypot") || a["tabindex"] == "-1" || strings.EqualFold(a["type"], "checkbox") && agreeRe.MatchString(what)) {
				field = false
			}
			if field {
				f.Fields++
				names[a["name"]] = true
				if t := either(a["placeholder"], a["aria-label"], a["name"]); t != "" && len(f.Names) < 20 {
					f.Names = append(f.Names, clip(t, 40))
				}
			}
			if a["role"] == "button" {
				f.Button = true
			}
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return f
}

// sketch remembers a page's words in 32 numbers (MinHash over runs of four words). Two pages whose
// numbers mostly agree say mostly the same thing
func sketch(ws []Words) []uint32 {
	var words []string
	for _, w := range ws {
		if w.In == "" {
			words = append(words, strings.Fields(strings.ToLower(w.Text))...)
		}
	}
	if len(words) < 80 {
		return nil
	}
	out := make([]uint32, 32)
	for i := range out {
		out[i] = ^uint32(0)
	}
	for i := 0; i+4 <= len(words); i++ {
		h := uint32(2166136261)
		for _, w := range words[i : i+4] {
			for k := 0; k < len(w); k++ {
				h = (h ^ uint32(w[k])) * 16777619
			}
			h = (h ^ ' ') * 16777619
		}
		for k := range out {
			x := (h ^ uint32(k)*0x9e3779b9) * 0x85ebca6b
			x ^= x >> 13
			out[k] = min(out[k], x*0xc2b2ae35)
		}
	}
	return out
}

// alike is how much two pages say the same, from 0 to 1
func alike(a, b []uint32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	n := 0
	for i := range a {
		if a[i] == b[i] {
			n++
		}
	}
	return float64(n) / float64(len(a))
}

// rowOf reads an element's children as things shown side by side: three or more of the same kind, most
// with a picture or a film
func rowOf(n *html.Node, to func(string) string) []Piece {
	by := map[atom.Atom][]*html.Node{}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && (c.DataAtom == atom.Li || c.DataAtom == atom.Div || c.DataAtom == atom.Article || c.DataAtom == atom.A || c.DataAtom == atom.Figure || c.DataAtom == atom.Button || c.DataAtom == atom.Section) && seen(c) {
			by[c.DataAtom] = append(by[c.DataAtom], c)
		}
	}
	var kids []*html.Node
	for _, k := range by {
		if len(k) > len(kids) {
			kids = k
		}
	}
	if len(kids) < 3 || len(kids) > 200 {
		return nil
	}
	var out []Piece
	media, medias := 0, 0
	for _, k := range kids {
		p := Piece{}
		p.Shown, p.Busy = shown(k)
		p.Shown, p.Busy = clip(p.Shown, 300), clip(p.Busy, 80)
		n := 0
		var f func(x *html.Node)
		f = func(x *html.Node) {
			if x.Type == html.ElementNode {
				a := attrs(x)
				switch x.DataAtom {
				case atom.Img, atom.Video, atom.Picture, atom.Canvas, atom.Iframe:
					if x.DataAtom != atom.Picture {
						n++
					}
					p.Media = true
					for _, v := range []string{a["src"], a["data-src"], a["srcset"], a["poster"]} {
						if p.Src == "" && v != "" && !strings.HasPrefix(v, "data:") {
							p.Src = strings.Fields(v)[0]
						}
					}
					if p.Src == "" && x.DataAtom == atom.Video && x.FirstChild != nil {
						p.Src = "film"
					}
				case atom.A:
					if h := strings.TrimSpace(a["href"]); p.Href == "" && h != "" {
						p.Href = to(h)
					}
				}
				for _, v := range []string{a["aria-label"], a["alt"]} {
					if p.Name == "" && v != "" {
						p.Name = clip(v, 100)
					}
				}
			}
			for c := x.FirstChild; c != nil; c = c.NextSibling {
				f(c)
			}
		}
		f(k)
		if p.Media {
			media++
		}
		medias += n
		out = append(out, p)
	}
	// parts of the page side by side are not a row of things: each holds one or two pictures, not ten
	if media*3 < len(out)*2 || medias > len(out)*4 {
		return nil
	}
	return out
}
