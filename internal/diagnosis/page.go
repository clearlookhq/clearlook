package diagnosis

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// Page is what a crawler that does not run JavaScript finds in a page (F1, R1.2)
type Page struct {
	Words        int               `json:"words"`
	Text         string            `json:"text"` // the first words, to show beside the real page
	Title        string            `json:"title"`
	Description  string            `json:"description"`
	Canonical    string            `json:"canonical"`
	H1           []string          `json:"h1"`
	Robots       string            `json:"robots"`            // robots and googlebot metas, then X-Robots-Tag
	NoIndex      string            `json:"noindex,omitempty"` // where the noindex is: tag | header
	OG           map[string]string `json:"og"`
	OGBeyond     bool              `json:"og_beyond,omitempty"` // link preview tags past the first 300 KB
	JSONLD       []string          `json:"jsonld"`
	JSONLDBroken int               `json:"jsonld_broken"`
	LocalMissing []string          `json:"local_missing,omitempty"` // LocalBusiness details not there
	Local        bool              `json:"local,omitempty"`
	Links        []string          `json:"-"`
	Container    string            `json:"container,omitempty"` // an empty app container: #root
	Generator    string            `json:"generator,omitempty"`
	Icon         string            `json:"icon,omitempty"`
	Feed         bool              `json:"-"` // names a feed readers can follow
	Key          string            `json:"-"` // the write key on our own script tag, when the page carries it
	Viewport     bool              `json:"viewport"`
	Mixed        []string          `json:"mixed,omitempty"` // http:// files on an https page
	Refresh      string            `json:"-"`
	Phone        bool              `json:"-"`
	Starts       []string          `json:"-"` // days its events start, from its structured data
	Shape        *Shape            `json:"-"` // the page as a person meets it, for what the site is there to do
	maps         bool
	scripts      []string
	hydration    string
}

var containers = map[string]bool{"root": true, "app": true, "__next": true, "__nuxt": true, "svelte": true, "___gatsby": true}

const textKept = 4000

// longest is the longest address we keep
const longest = 2000

// the sharing tags we read
var shared = map[string]bool{"og:title": true, "og:description": true, "og:image": true, "og:url": true, "og:type": true, "og:site_name": true, "twitter:card": true, "twitter:title": true, "twitter:description": true, "twitter:image": true}

// tags that only style words. A parser repeats each open one inside every block that follows, so a
// small page can unfold into gigabytes. They are renamed in the raw bytes, never removed: taking
// something out can join what is left into a new tag, and reading tags our own way can differ from
// the parser's
var styling = regexp.MustCompile(`(?i)(</?)((?:b|big|code|em|font|i|nobr|s|small|strike|strong|tt|u)[\s/>])`)

const tagsRead = 200000

// slim renames the styling tags and stops at an amount of tags no real page reaches
func slim(body []byte) []byte {
	n := 0
	for i, c := range body {
		if c == '<' {
			if n++; n > tagsRead {
				body = body[:i]
				break
			}
		}
	}
	return styling.ReplaceAll(body, []byte("${1}x-${2}"))
}

// ReadPage reads a page's HTML as sent, with the headers it came with
func ReadPage(body []byte, h http.Header, at string) (p *Page) {
	p = &Page{OG: map[string]string{}}
	defer func() {
		if x := recover(); x != nil { // a page we can't read must not take the server with it
			slog.Error("diagnosis: reading a page", "err", x)
			p = &Page{OG: map[string]string{}}
		}
	}()
	base, _ := url.Parse(at)
	https := base != nil && base.Scheme == "https"
	doc, err := html.Parse(bytes.NewReader(slim(body)))
	if err != nil {
		return p
	}
	attr := func(n *html.Node, k string) string {
		for _, a := range n.Attr {
			if a.Key == k {
				return strings.TrimSpace(a.Val)
			}
		}
		return ""
	}
	var text strings.Builder
	links := map[string]bool{}
	mixed := func(u string) {
		if https && strings.HasPrefix(strings.ToLower(u), "http://") && len(p.Mixed) < 10 {
			p.Mixed = append(p.Mixed, clip(u, 200))
		}
	}
	h1s, apps := 0, 0
	var walk func(n *html.Node, hidden bool)
	walk = func(n *html.Node, hidden bool) {
		if n.Type == html.TextNode && !hidden {
			if s := strings.Join(strings.Fields(n.Data), " "); s != "" {
				p.Words += countWords(s)
				if text.Len() < textKept {
					text.WriteString(s + " ")
				}
			}
		}
		if n.Type == html.ElementNode {
			switch n.DataAtom {
			case atom.Title:
				if p.Title == "" && n.Namespace == "" {
					p.Title = inner(n)
				}
				hidden = true
			case atom.Meta:
				name, prop, content := strings.ToLower(attr(n, "name")), strings.ToLower(attr(n, "property")), attr(n, "content")
				switch {
				case name == "description" && p.Description == "":
					p.Description = content
				case name == "robots" || name == "googlebot":
					if len(p.Robots) < 500 {
						p.Robots = strings.TrimPrefix(p.Robots+", "+clip(content, 300), ", ")
					}
					if noindex(content) {
						p.NoIndex = "tag"
					}
				case name == "generator" && p.Generator == "":
					p.Generator = content
				case name == "viewport":
					p.Viewport = true
				case strings.EqualFold(attr(n, "http-equiv"), "refresh"):
					p.Refresh = content
				}
				for _, k := range []string{prop, name} {
					if shared[k] && p.OG[k] == "" && content != "" {
						p.OG[k] = content
						if strings.HasSuffix(k, ":image") && len(content) > longest {
							delete(p.OG, k)
						}
					}
				}
			case atom.Link:
				rel := " " + strings.ToLower(attr(n, "rel")) + " "
				href := attr(n, "href")
				if strings.Contains(rel, " canonical ") && p.Canonical == "" {
					p.Canonical = resolve(base, href)
				}
				if strings.Contains(rel, " icon ") && p.Icon == "" {
					p.Icon = resolve(base, href)
				}
				if t := strings.ToLower(attr(n, "type")); strings.Contains(rel, " alternate ") && (strings.Contains(t, "rss") || strings.Contains(t, "atom") || strings.Contains(t, "feed+json")) {
					p.Feed = true
				}
				if strings.Contains(rel, " stylesheet ") {
					mixed(href)
				}
			case atom.Script:
				// the file may be served from the site's own address, so the key is what says it is ours
				if k := attr(n, "data-key"); p.Key == "" && strings.HasPrefix(k, "pk_") {
					p.Key = k
				}
				if src := attr(n, "src"); src != "" {
					mixed(src)
					if len(p.scripts) < 80 {
						p.scripts = append(p.scripts, src)
					}
				} else if strings.EqualFold(attr(n, "type"), "application/ld+json") && n.FirstChild != nil {
					p.readJSONLD(n.FirstChild.Data)
				} else if n.FirstChild != nil && p.hydration == "" {
					for _, k := range []string{"__NUXT__", "__NEXT_DATA__", "__next_f", "__remixContext", "__sveltekit"} {
						if strings.Contains(n.FirstChild.Data, k) {
							p.hydration = k
						}
					}
				}
				if attr(n, "id") == "__NEXT_DATA__" {
					p.hydration = "__NEXT_DATA__"
				}
				hidden = true
			case atom.Style, atom.Noscript, atom.Template, atom.Iframe, atom.Svg, atom.Object:
				// a noscript message ("turn on JavaScript") is not the page's content
				hidden = true
			case atom.Img, atom.Video, atom.Audio, atom.Source:
				mixed(attr(n, "src"))
			case atom.H1:
				if h1s++; h1s <= 5 { // each one reads all that is inside it
					if t := inner(n); t != "" {
						p.H1 = append(p.H1, clip(t, 200))
					}
				}
			case atom.A:
				href := attr(n, "href")
				if strings.HasPrefix(strings.ToLower(href), "tel:") {
					p.Phone = true
				}
				p.maps = p.maps || mapsRe.MatchString(href)
				if l := resolve(base, href); l != "" && base != nil {
					if u, err := url.Parse(l); err == nil && sameSite(u.Host, base.Host) && len(links) < 500 {
						u.Fragment, u.RawQuery = "", ""
						if l := cleanPath(u.Path); len(l) <= 500 && !links[l] {
							links[l] = true
							p.Links = append(p.Links, l) // in the order they are met: the menu first
						}
					}
				}
			}
			if id := attr(n, "id"); containers[strings.TrimPrefix(id, "#")] && n.DataAtom != atom.Script && p.Container == "" && apps < 2 {
				if apps++; wordsIn(n) == 0 {
					p.Container = "#" + id
				}
			}
			// React sends the parts it finished later in hidden blocks (S:0, S:1) and moves them into place:
			// that text is the page, in the HTML as sent
			if _, off := attrs(n)["hidden"]; off && !strings.HasPrefix(attr(n, "id"), "S:") {
				hidden = true
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, hidden)
		}
	}
	walk(doc, false)
	p.Shape = readShape(doc, base)
	p.Text = strings.TrimSpace(clip(text.String(), 2*textKept))
	// what a page says about itself is kept in the report, so it is kept short
	p.Title, p.Description, p.Generator = clip(p.Title, 500), clip(p.Description, 1000), clip(p.Generator, 200)
	for k, v := range p.OG {
		if !strings.HasSuffix(k, ":image") {
			p.OG[k] = clip(v, 500)
		}
	}
	for _, u := range []*string{&p.Canonical, &p.Icon} {
		if len(*u) > longest && !strings.HasPrefix(*u, "data:") {
			*u = ""
		}
	}
	if strings.HasPrefix(p.Icon, "data:") {
		p.Icon = "data:"
	}
	for _, v := range h.Values("X-Robots-Tag") {
		// "googlebot: noindex" names a crawler; other crawlers' lines don't hide the site from Google
		who, rest, named := strings.Cut(v, ":")
		if named && !strings.ContainsAny(who, ", ") && !strings.HasPrefix(strings.ToLower(who), "unavailable_after") {
			if !strings.EqualFold(strings.TrimSpace(who), "googlebot") {
				continue
			}
			v = rest
		}
		if len(p.Robots) < 1000 {
			p.Robots = strings.TrimPrefix(p.Robots+", "+clip(strings.TrimSpace(v), 300), ", ")
		}
		if noindex(v) {
			p.NoIndex = "header"
		}
	}
	// link previews read only the start of a page (Meta: the first 300 KB)
	if i := bytes.Index(bytes.ToLower(body), []byte("og:title")); i > 300<<10 {
		p.OGBeyond = true
	}
	p.local()
	return p
}

func attrs(n *html.Node) map[string]string {
	m := map[string]string{}
	for _, a := range n.Attr {
		m[a.Key] = a.Val
	}
	return m
}

func noindex(v string) bool {
	for _, x := range strings.Split(strings.ToLower(v), ",") {
		if x = strings.TrimSpace(x); x == "noindex" || x == "none" {
			return true
		}
	}
	return false
}

func inner(n *html.Node) string {
	var b strings.Builder
	var f func(*html.Node)
	f = func(x *html.Node) {
		if x.Type == html.TextNode {
			b.WriteString(x.Data + " ")
		}
		if x.DataAtom == atom.Script || x.DataAtom == atom.Style {
			return
		}
		for c := x.FirstChild; c != nil; c = c.NextSibling {
			f(c)
		}
	}
	f(n)
	return strings.Join(strings.Fields(b.String()), " ")
}

func wordsIn(n *html.Node) int { return countWords(inner(n)) }

// countWords counts words; scripts written without spaces (Chinese, Japanese, Thai) count about two
// characters a word, so those pages are never called empty for lack of spaces
func countWords(s string) int {
	n, dense := 0, 0
	for _, w := range strings.Fields(s) {
		letters := false
		for _, r := range w {
			if r < unicode.MaxASCII { // most of the web, and cheap
				letters = letters || 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9'
			} else if unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Thai, r) || unicode.Is(unicode.Khmer, r) || unicode.Is(unicode.Lao, r) {
				dense++
			} else if unicode.IsLetter(r) || unicode.IsDigit(r) {
				letters = true
			}
		}
		if letters {
			n++
		}
	}
	return n + (dense+1)/2
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}

func resolve(base *url.URL, href string) string {
	if href == "" || base == nil {
		return href
	}
	u, err := base.Parse(href)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return plainPort(u).String()
}

// plainPort drops :443 from https and :80 from http: the same address, written long
func plainPort(u *url.URL) *url.URL {
	if p := u.Port(); (u.Scheme == "https" && p == "443") || (u.Scheme == "http" && p == "80") {
		c := *u
		c.Host = strings.TrimSuffix(u.Host, ":"+p)
		return &c
	}
	return u
}

func short(s string) string {
	if u, err := url.Parse(s); err == nil {
		return plainPort(u).String()
	}
	return s
}

func sameSite(a, b string) bool {
	return strings.EqualFold(strings.TrimPrefix(strings.ToLower(a), "www."), strings.TrimPrefix(strings.ToLower(b), "www."))
}

// cleanPath is a page's path without a trailing slash, so /about and /about/ are one page
func cleanPath(p string) string {
	if p = strings.TrimRight(p, "/"); p == "" {
		return "/"
	}
	return p
}

// needed: what Google requires for the types small sites use most
var needed = map[string][]string{
	"LocalBusiness": {"name", "address"}, "Restaurant": {"name", "address"}, "Store": {"name", "address"},
	"Product": {"name"}, "Event": {"name", "startDate", "location"}, "Recipe": {"name", "image"}, "JobPosting": {"title", "datePosted", "description", "hiringOrganization"},
}

func (p *Page) readJSONLD(raw string) {
	var v any
	if json.Unmarshal([]byte(strings.TrimSpace(raw)), &v) != nil {
		p.JSONLDBroken++
		return
	}
	var f func(v any)
	f = func(v any) {
		switch x := v.(type) {
		case []any:
			for _, y := range x {
				f(y)
			}
		case map[string]any:
			if g, ok := x["@graph"]; ok {
				f(g)
			}
			var types []string
			switch t := x["@type"].(type) {
			case string:
				types = []string{t}
			case []any:
				for _, y := range t {
					if s, ok := y.(string); ok {
						types = append(types, s)
					}
				}
			}
			for _, t := range types {
				if len(p.JSONLD) < 20 {
					p.JSONLD = append(p.JSONLD, clip(t, 100))
				}
				if at, _ := x["startDate"].(string); len(at) >= 10 && len(p.Starts) < 60 {
					p.Starts = append(p.Starts, at[:10])
				}
				for _, k := range needed[t] {
					if _, ok := x[k]; !ok {
						p.JSONLDBroken++
						break
					}
				}
				if localType(t) && len(p.LocalMissing) < 10 {
					p.Local = true
					for _, k := range []string{"address", "telephone", "openingHours"} {
						_, ok := x[k]
						if _, spec := x["openingHoursSpecification"]; k == "openingHours" && spec {
							ok = true
						}
						if !ok {
							p.LocalMissing = append(p.LocalMissing, k)
						}
					}
				}
			}
		}
	}
	f(v)
}

func localType(t string) bool {
	switch t {
	case "LocalBusiness", "Restaurant", "Store", "Dentist", "Physician", "AutoRepair", "BeautySalon", "HairSalon", "Hotel", "LodgingBusiness",
		"CafeOrCoffeeShop", "Bakery", "BarOrPub", "MedicalClinic", "LegalService", "RealEstateAgent", "HomeAndConstructionBusiness", "Plumber", "Electrician", "GymOrHealthClub", "ClothingStore", "GroceryStore", "Pharmacy":
		return true
	}
	return false
}

var mapsRe = regexp.MustCompile(`(?i)(google\.[a-z.]+/maps|maps\.app\.goo\.gl|goo\.gl/maps|maps\.apple\.com)`)

// local: a site with a map link and a phone number looks like a place, even with no structured data
func (p *Page) local() {
	if !p.Local && p.Phone && p.maps {
		p.Local, p.LocalMissing = true, []string{"structured data"}
	}
}

// Empty says whether the page arrives without its words (R1.4). Two signals are needed before it is
// sure: few words, and either an empty app container, or a real page Google's test could see.
func (p *Page) Empty(words int, seen bool) (empty, sure bool) {
	if p.Words >= words {
		return false, true
	}
	if p.Container != "" || seen {
		return true, true
	}
	// few words, no heading and no title: probably, but a picture-only page looks the same
	return len(p.H1) == 0 && p.Title == "", false
}

/* ── the platform (R1.5), for the right steps ── */

type sig struct {
	name string
	test func(h http.Header, p *Page, all string) bool
}

func has(subs ...string) func(http.Header, *Page, string) bool {
	return func(_ http.Header, _ *Page, all string) bool {
		for _, s := range subs {
			if strings.Contains(all, s) {
				return true
			}
		}
		return false
	}
}

// the order matters: builders first, since many of them run on Next.js or Vite underneath
var platforms = []sig{
	{"lovable", has("lovable.app", "lovable-uploads", "lovable.dev", "gptengineer", "lovable-tagger")},
	{"v0", has("v0.app", "v0.dev")},
	{"bolt", has("bolt.new", "bolt.host")},
	{"replit", has("replit.app", "replit.dev", "replit.com/public")},
	{"framer", has("framerusercontent.com", "generator:framer")},
	{"webflow", has("website-files.com", "webflow.js", "generator:webflow")},
	{"wix", has("wixstatic.com", "parastorage.com", "generator:wix")},
	{"squarespace", has("squarespace.com", "squarespace-cdn.com", "generator:squarespace")},
	{"shopify", func(h http.Header, _ *Page, all string) bool {
		return h.Get("X-Shopid") != "" || h.Get("X-Shopify-Stage") != "" || strings.Contains(all, "cdn.shopify.com") || strings.Contains(all, "/cdn/shop/")
	}},
	{"wordpress", has("/wp-content/", "/wp-includes/", "generator:wordpress")},
	{"nextjs", func(h http.Header, p *Page, all string) bool {
		return strings.Contains(h.Get("X-Powered-By"), "Next.js") || strings.Contains(all, "/_next/") || strings.HasPrefix(p.hydration, "__next") || p.hydration == "__NEXT_DATA__"
	}},
	{"nuxt", func(_ http.Header, p *Page, all string) bool {
		return strings.Contains(all, "/_nuxt/") || p.hydration == "__NUXT__"
	}},
	{"astro", has("/_astro/", "generator:astro")},
	{"vite", func(_ http.Header, p *Page, all string) bool { return viteRe.MatchString(all) }},
}

var viteRe = regexp.MustCompile(`/assets/index-[\w-]{6,12}\.js`)

// Platform names what a page was built with ("" when nothing gives it away)
func Platform(h http.Header, p *Page, host string) string {
	var b strings.Builder
	b.WriteString("generator:" + strings.ToLower(p.Generator) + " " + strings.ToLower(host) + " " + strings.ToLower(h.Get("Server")) + " ")
	for _, s := range p.scripts {
		b.WriteString(strings.ToLower(s) + " ")
	}
	for _, u := range []string{p.OG["og:image"], p.OG["twitter:image"], p.Icon} {
		b.WriteString(strings.ToLower(u) + " ")
	}
	all := b.String()
	for _, s := range platforms {
		if s.test(h, p, all) {
			return s.name
		}
	}
	return ""
}

// PlatformName is how a platform is written for people
var PlatformName = map[string]string{"lovable": "Lovable", "v0": "v0", "bolt": "Bolt", "replit": "Replit", "framer": "Framer", "webflow": "Webflow", "wix": "Wix",
	"squarespace": "Squarespace", "shopify": "Shopify", "wordpress": "WordPress", "nextjs": "Next.js", "nuxt": "Nuxt", "astro": "Astro", "vite": "Vite"}

// Builder says a platform is edited by asking it, not by changing files
func Builder(p string) bool { return p == "lovable" || p == "v0" || p == "bolt" || p == "replit" }
