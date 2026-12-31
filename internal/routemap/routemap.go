// Package routemap reads which screens an app can open from its own code (Deep Links PRD A2,
// DL-36), so a link to a screen that doesn't exist is stopped before anyone taps it.
//
//	Flutter       go_router (GoRoute, nested routes, ShellRoute) and auto_route (AutoRoute,
//	              CustomRoute, RedirectRoute, children)
//	React Native  React Navigation's linking config (screens, nested path and screens)
//	Expo          Expo Router's app/ folder ([id] params, [...rest], (groups), index)
//	Android       the manifest's intent filter paths and Navigation's <deepLink app:uri>
//	iOS           path strings in the code that handles links (onOpenURL, userActivity,
//	              pathComponents), taken as prefixes
//
// Patterns use :name for a parameter and * for "anything after". Plain code, no network.
package routemap

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Route is one screen the app opens.
type Route struct {
	Path   string `json:"path"`             // /product/:id, /help/*
	Prefix bool   `json:"prefix,omitempty"` // anything under it opens too (Android pathPrefix, iOS handlers)
	File   string `json:"file,omitempty"`   // where it was found, file:line
}

// Map is what Extract found.
type Map struct {
	Source string  `json:"source"` // go_router | auto_route | react_navigation | expo_router | android | ios
	Routes []Route `json:"routes"`
}

/* ── patterns and matching ── */

var paramRe = regexp.MustCompile(`^(?::([A-Za-z_][\w]*)\??|\{([A-Za-z_][\w]*)\}|\[([A-Za-z_][\w]*)\]|<([A-Za-z_][\w]*)>)$`)

// Normalize writes a pattern the one way: leading slash, no trailing slash, :name params, * last.
func Normalize(p string) string {
	p = strings.TrimSpace(p)
	if i := strings.IndexByte(p, '#'); i >= 0 {
		p = p[:i]
	}
	var out []string
	for _, s := range strings.Split(p, "/") {
		if i := strings.IndexByte(s, '?'); i >= 0 {
			if strings.HasPrefix(s, ":") {
				s = s[:i] // go_router's optional ":id?"
			} else {
				s = s[:i] // a query is not part of the screen
				if s != "" {
					out = append(out, s)
				}
				break
			}
		}
		if s == "" {
			continue
		}
		if s == "*" || s == "**" || s == ".*" || strings.HasPrefix(s, "[...") || (strings.HasPrefix(s, ":") && strings.HasSuffix(s, "*")) {
			out = append(out, "*")
			break
		}
		if m := paramRe.FindStringSubmatch(s); m != nil {
			s = ":" + m[1] + m[2] + m[3] + m[4]
		}
		out = append(out, s)
	}
	return "/" + strings.Join(out, "/")
}

func segs(p string) []string {
	p = strings.Trim(p, "/")
	if p == "" {
		return nil
	}
	return strings.Split(p, "/")
}

// Matches says whether path opens route r.
func (r Route) Matches(path string) bool {
	want, got := segs(Normalize(r.Path)), segs(path)
	for i, w := range want {
		if w == "*" {
			return true
		}
		if i >= len(got) {
			// optional last parameter (go_router ":id?")
			return false
		}
		if strings.HasPrefix(w, ":") {
			continue
		}
		if !strings.EqualFold(w, got[i]) {
			return false
		}
	}
	return len(got) == len(want) || r.Prefix
}

// Open says whether a link to path opens a screen in m. "/" always does: it starts the app.
func (m Map) Open(path string) bool {
	if len(segs(path)) == 0 {
		return true
	}
	for _, r := range m.Routes {
		if r.Matches(path) {
			return true
		}
	}
	return false
}

// Paths lists the patterns, sorted, once each.
func (m Map) Paths() []string {
	seen := map[string]bool{}
	var out []string
	for _, r := range m.Routes {
		p := Normalize(r.Path)
		if r.Prefix && !strings.HasSuffix(p, "*") {
			p = strings.TrimSuffix(p, "/") + "/*"
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

func clean(routes []Route) []Route {
	seen := map[string]bool{}
	var out []Route
	for _, r := range routes {
		r.Path = Normalize(r.Path)
		k := fmt.Sprint(r.Path, r.Prefix)
		if !seen[k] {
			seen[k] = true
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Path < out[j].Path })
	return out
}

/* ── reading the code ── */

// Extract reads dir for framework (flutter, react-native, expo, android or ios).
func Extract(dir, framework string) (Map, error) {
	var m Map
	var err error
	switch framework {
	case "flutter":
		m, err = dart(dir)
	case "expo":
		if app := expoRoot(dir); app != "" {
			m, err = expoRouter(dir, app)
		} else {
			m, err = reactNavigation(dir)
		}
	case "react-native":
		if app := expoRoot(dir); app != "" {
			m, err = expoRouter(dir, app)
		} else {
			m, err = reactNavigation(dir)
		}
	case "android":
		m, err = android(dir)
	case "ios":
		m, err = swift(dir)
	default:
		return m, fmt.Errorf("can't read routes for %q; use flutter, react-native, expo, android or ios", framework)
	}
	if err != nil {
		return m, err
	}
	m.Routes = clean(m.Routes)
	if len(m.Routes) == 0 {
		return m, errors.New(noRoutes[framework])
	}
	return m, nil
}

var noRoutes = map[string]string{
	"flutter":      "Found no GoRoute or AutoRoute with a path under lib/. If the app routes another way, send the screens' paths yourself.",
	"react-native": "Found no React Navigation linking config (screens with paths) and no Expo Router app/ folder. Add a linking config, or send the screens' paths yourself.",
	"expo":         "Found no Expo Router app/ folder and no React Navigation linking config. Send the screens' paths yourself.",
	"android":      "Found no paths in the manifest's intent filters or Navigation deep links. Send the screens' paths yourself.",
	"ios":          "Found no path strings in the code that handles links. Send the screens' paths yourself.",
}

// walk calls fn for each file under root with one of exts, skipping build and dependency folders
func walk(root string, exts []string, fn func(path string, src string)) {
	skip := map[string]bool{"node_modules": true, "build": true, ".dart_tool": true, "Pods": true, ".git": true, "ios": false, ".expo": true, "dist": true, "DerivedData": true, ".gradle": true}
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if skip[d.Name()] || (strings.HasPrefix(d.Name(), ".") && p != root) {
				return filepath.SkipDir
			}
			return nil
		}
		for _, e := range exts {
			if strings.HasSuffix(p, e) {
				if b, err := os.ReadFile(p); err == nil && len(b) < 2<<20 {
					fn(p, string(b))
				}
				return nil
			}
		}
		return nil
	})
}

func relTo(dir, p string) string {
	r, err := filepath.Rel(dir, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}

/* a small lexer for Dart, JS and Swift: identifiers, strings, punctuation, with line numbers */

type tok struct {
	kind byte // i ident, s string, p punctuation
	v    string
	line int
}

func lex(src string) []tok {
	var out []tok
	line := 1
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '\n':
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && !(src[i] == '*' && src[i+1] == '/') {
				if src[i] == '\n' {
					line++
				}
				i++
			}
			i += 2
		case c == '\'' || c == '"' || c == '`' || (c == 'r' && i+1 < len(src) && (src[i+1] == '\'' || src[i+1] == '"')):
			raw := c == 'r'
			if raw {
				i++
				c = src[i]
			}
			q := string(c)
			if strings.HasPrefix(src[i:], q+q+q) {
				q = q + q + q
			}
			start, l := i+len(q), line
			j := start
			for j < len(src) && !strings.HasPrefix(src[j:], q) {
				if src[j] == '\\' && !raw {
					j++
				}
				if j < len(src) && src[j] == '\n' {
					line++
				}
				j++
			}
			out = append(out, tok{'s', src[start:min(j, len(src))], l})
			i = j + len(q)
		case c == '_' || c == '$' || c == '@' || (c|0x20 >= 'a' && c|0x20 <= 'z'):
			j := i + 1
			for j < len(src) && (src[j] == '_' || src[j] == '$' || (src[j]|0x20 >= 'a' && src[j]|0x20 <= 'z') || (src[j] >= '0' && src[j] <= '9')) {
				j++
			}
			out = append(out, tok{'i', src[i:j], line})
			i = j
		default:
			out = append(out, tok{'p', string(c), line})
			i++
		}
	}
	return out
}

/* ── Flutter: go_router and auto_route ── */

var routeCalls = map[string]string{"GoRoute": "go_router", "ShellRoute": "go_router", "StatefulShellRoute": "go_router", "StatefulShellBranch": "go_router",
	"AutoRoute": "auto_route", "CustomRoute": "auto_route", "RedirectRoute": "auto_route", "MaterialRoute": "auto_route", "CupertinoRoute": "auto_route", "AdaptiveRoute": "auto_route"}

type frame struct {
	depth  int
	line   int
	path   string
	hasP   bool
	parent *frame
}

func (f *frame) full() string {
	var parts []string
	for x := f; x != nil; x = x.parent {
		if !x.hasP {
			continue
		}
		parts = append([]string{x.path}, parts...)
		if strings.HasPrefix(x.path, "/") {
			break // an absolute path starts again (auto_route lets children do this)
		}
	}
	return "/" + strings.Trim(strings.Join(parts, "/"), "/")
}

func dart(dir string) (Map, error) {
	m := Map{}
	counts := map[string]int{}
	root := filepath.Join(dir, "lib")
	if _, err := os.Stat(root); err != nil {
		root = dir
	}
	walk(root, []string{".dart"}, func(p, src string) {
		if strings.HasSuffix(p, ".g.dart") || strings.HasSuffix(p, ".gr.dart") {
			return
		}
		ts := lex(src)
		var stack []*frame
		depth := 0
		for i := 0; i < len(ts); i++ {
			t := ts[i]
			if t.kind == 'i' && routeCalls[t.v] != "" {
				// GoRoute( or GoRoute.something( is a constructor call; skip `const`, generics
				j := i + 1
				if j+1 < len(ts) && ts[j].v == "." {
					j += 2
				}
				if j < len(ts) && ts[j].v == "(" {
					var parent *frame
					if len(stack) > 0 {
						parent = stack[len(stack)-1]
					}
					counts[routeCalls[t.v]]++
					stack = append(stack, &frame{depth: depth + 1, line: t.line, parent: parent})
					depth++
					i = j
					continue
				}
			}
			switch t.v {
			case "(", "[", "{":
				if t.kind == 'p' {
					depth++
				}
			case ")", "]", "}":
				if t.kind != 'p' {
					break
				}
				if t.v == ")" && len(stack) > 0 && stack[len(stack)-1].depth == depth {
					f := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					if f.hasP {
						m.Routes = append(m.Routes, Route{Path: f.full(), File: fmt.Sprintf("%s:%d", relTo(dir, p), f.line)})
					}
				}
				depth--
			case "path":
				if t.kind == 'i' && len(stack) > 0 && stack[len(stack)-1].depth == depth && i+2 < len(ts) && ts[i+1].v == ":" && ts[i+2].kind == 's' {
					f := stack[len(stack)-1]
					f.path, f.hasP = ts[i+2].v, true
				}
			}
		}
	})
	m.Source = "go_router"
	if counts["auto_route"] > counts["go_router"] {
		m.Source = "auto_route"
	}
	return m, nil
}

/* ── React Native: React Navigation's linking config ── */

func reactNavigation(dir string) (Map, error) {
	m := Map{Source: "react_navigation"}
	walk(dir, []string{".js", ".jsx", ".ts", ".tsx"}, func(p, src string) {
		if !strings.Contains(src, "screens") || !(strings.Contains(src, "linking") || strings.Contains(src, "prefixes")) {
			return
		}
		ts := lex(src)
		for i := 0; i+2 < len(ts); i++ {
			if ts[i].kind == 'i' && ts[i].v == "screens" && ts[i+1].v == ":" && ts[i+2].v == "{" {
				// only the outermost screens of a config: nested ones are read by screensAt
				if i >= 2 && ts[i-1].v == "," || insideScreens(ts, i) {
					continue
				}
				end := 0
				m.Routes = append(m.Routes, screensAt(ts, i+2, "", relTo(dir, p), &end)...)
				i = end
			}
		}
	})
	return m, nil
}

// insideScreens: whether the screens key at i sits inside another screens object
func insideScreens(ts []tok, i int) bool {
	depth := 0
	for j := i - 1; j >= 1; j-- {
		switch ts[j].v {
		case "}":
			if ts[j].kind == 'p' {
				depth++
			}
		case "{":
			if ts[j].kind == 'p' {
				if depth == 0 {
					// the object that holds this key: is it a screen's value inside screens?
					for k := j - 1; k >= 1; k-- {
						if ts[k].v == "{" && ts[k].kind == 'p' && k >= 2 && ts[k-1].v == ":" && ts[k-2].v == "screens" {
							return true
						}
						if ts[k].v == "linking" || ts[k].v == "config" {
							return false
						}
					}
					return false
				}
				depth--
			}
		}
	}
	return false
}

// screensAt reads the object at ts[i] ("{"): Name: 'path' or Name: { path: '…', screens: {…} }
func screensAt(ts []tok, i int, base, file string, end *int) []Route {
	var out []Route
	join := func(p string) string { return strings.TrimSuffix(base, "/") + "/" + strings.Trim(p, "/") }
	j := i + 1
	for j < len(ts) && ts[j].v != "}" {
		if (ts[j].kind == 'i' || ts[j].kind == 's') && j+1 < len(ts) && ts[j+1].v == ":" {
			v := j + 2
			if v < len(ts) && ts[v].kind == 's' {
				out = append(out, Route{Path: join(ts[v].v), File: fmt.Sprintf("%s:%d", file, ts[v].line)})
				j = v + 1
			} else if v < len(ts) && ts[v].v == "{" {
				// a screen with options
				path, has := "", false
				k := v + 1
				d := 1
				var nested []Route
				for k < len(ts) && d > 0 {
					switch {
					case ts[k].v == "{" && ts[k].kind == 'p':
						d++
					case ts[k].v == "}" && ts[k].kind == 'p':
						d--
					case d == 1 && ts[k].kind == 'i' && ts[k].v == "path" && k+2 < len(ts) && ts[k+1].v == ":" && ts[k+2].kind == 's':
						path, has = ts[k+2].v, true
					case d == 1 && ts[k].kind == 'i' && ts[k].v == "screens" && k+2 < len(ts) && ts[k+1].v == ":" && ts[k+2].v == "{":
						e := 0
						nestedBase := base
						// the screen's own path comes first in practice; read it if it's after
						if !has {
							for x := k; x < len(ts) && x < k+400; x++ {
								if ts[x].v == "path" && x+2 < len(ts) && ts[x+1].v == ":" && ts[x+2].kind == 's' {
									path, has = ts[x+2].v, true
									break
								}
							}
						}
						if has {
							nestedBase = join(path)
						}
						nested = append(nested, screensAt(ts, k+2, nestedBase, file, &e)...)
						k = e
					}
					k++
				}
				if has {
					out = append(out, Route{Path: join(path), File: fmt.Sprintf("%s:%d", file, ts[v].line)})
				}
				out = append(out, nested...)
				j = k
			} else {
				j = v + 1
			}
			continue
		}
		j++
	}
	*end = j
	return out
}

/* ── Expo Router: the app/ folder ── */

func expoRoot(dir string) string {
	for _, d := range []string{"app", "src/app"} {
		p := filepath.Join(dir, d)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			if es, _ := filepath.Glob(filepath.Join(p, "_layout.*")); len(es) > 0 {
				return p
			}
			if es, _ := filepath.Glob(filepath.Join(p, "index.*")); len(es) > 0 {
				return p
			}
		}
	}
	return ""
}

func expoRouter(dir, app string) (Map, error) {
	m := Map{Source: "expo_router"}
	walk(app, []string{".tsx", ".ts", ".jsx", ".js"}, func(p, _ string) {
		rel := relTo(app, p)
		name := strings.TrimSuffix(filepath.Base(rel), filepath.Ext(rel))
		if strings.HasPrefix(name, "_") || strings.HasPrefix(name, "+") || strings.HasSuffix(name, "+api") || strings.Contains(rel, "/+") {
			return
		}
		var parts []string
		for _, s := range strings.Split(strings.TrimSuffix(rel, filepath.Ext(rel)), "/") {
			switch {
			case strings.HasPrefix(s, "(") && strings.HasSuffix(s, ")"):
				continue // a group isn't part of the address
			case s == "index":
				continue
			case strings.HasPrefix(s, "[...") && strings.HasSuffix(s, "]"):
				parts = append(parts, "*")
			case strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]"):
				parts = append(parts, ":"+strings.Trim(s, "[]"))
			default:
				parts = append(parts, s)
			}
		}
		m.Routes = append(m.Routes, Route{Path: "/" + strings.Join(parts, "/"), File: relTo(dir, p)})
	})
	return m, nil
}

/* ── Android: the manifest and Navigation's deep links ── */

var (
	dataRe     = regexp.MustCompile(`<data\b[^>]*>`)
	attrRe     = regexp.MustCompile(`android:(path|pathPrefix|pathPattern|pathAdvancedPattern)\s*=\s*"([^"]*)"`)
	deepLinkRe = regexp.MustCompile(`<deepLink\b[^>]*app:uri\s*=\s*"([^"]*)"`)
)

func lineOf(src string, at int) int { return strings.Count(src[:at], "\n") + 1 }

func android(dir string) (Map, error) {
	m := Map{Source: "android"}
	walk(dir, []string{"AndroidManifest.xml"}, func(p, src string) {
		for _, loc := range dataRe.FindAllStringIndex(src, -1) {
			tag := src[loc[0]:loc[1]]
			for _, a := range attrRe.FindAllStringSubmatch(tag, -1) {
				r := Route{Path: a[2], File: fmt.Sprintf("%s:%d", relTo(dir, p), lineOf(src, loc[0]))}
				switch a[1] {
				case "pathPrefix":
					r.Prefix = true
				case "pathPattern", "pathAdvancedPattern":
					// .* means anything: keep what comes before it as a prefix
					v := a[2]
					if i := strings.Index(v, ".*"); i >= 0 {
						v = v[:i]
						r.Prefix = true
					}
					r.Path = strings.ReplaceAll(v, "\\", "")
				}
				m.Routes = append(m.Routes, r)
			}
		}
	})
	walk(dir, []string{".xml"}, func(p, src string) {
		if !strings.Contains(filepath.ToSlash(p), "/res/navigation") {
			return
		}
		for _, loc := range deepLinkRe.FindAllStringSubmatchIndex(src, -1) {
			uri := src[loc[2]:loc[3]]
			path := uri
			if i := strings.Index(uri, "://"); i >= 0 {
				path = uri[i+3:]
				if j := strings.IndexByte(path, '/'); j >= 0 {
					path = path[j:]
				} else {
					path = "/"
				}
			}
			m.Routes = append(m.Routes, Route{Path: path, File: fmt.Sprintf("%s:%d", relTo(dir, p), lineOf(src, loc[0]))})
		}
	})
	return m, nil
}

/* ── iOS: paths in the code that handles links ── */

var swiftPathRe = regexp.MustCompile(`^/[A-Za-z0-9_\-]+(/[A-Za-z0-9_\-:{}]+)*/?$`)

func swift(dir string) (Map, error) {
	m := Map{Source: "ios"}
	walk(dir, []string{".swift"}, func(p, src string) {
		if !(strings.Contains(src, "onOpenURL") || strings.Contains(src, "userActivity") || strings.Contains(src, "pathComponents") || strings.Contains(src, "ClearlookLinks")) {
			return
		}
		ts := lex(src)
		comps := strings.Contains(src, "pathComponents")
		for i, t := range ts {
			if t.kind != 's' {
				continue
			}
			file := fmt.Sprintf("%s:%d", relTo(dir, p), t.line)
			switch {
			case swiftPathRe.MatchString(t.v) && !strings.HasPrefix(t.v, "//"):
				m.Routes = append(m.Routes, Route{Path: t.v, Prefix: true, File: file})
			case comps && i > 0 && ts[i-1].v == "case" && regexp.MustCompile(`^[A-Za-z0-9_\-]+$`).MatchString(t.v):
				// switch url.pathComponents[1] { case "product": … }
				m.Routes = append(m.Routes, Route{Path: "/" + t.v, Prefix: true, File: file})
			}
		}
	})
	return m, nil
}

/* ── release guard (DL-38): which screen a path opens, and moving links between screens ── */

// Best is the most specific route in m that path opens (fewest wildcards, most literal parts),
// or false.
func (m Map) Best(path string) (Route, bool) {
	var best Route
	score, ok := -1, false
	for _, r := range m.Routes {
		if !r.Matches(path) {
			continue
		}
		s := 0
		for _, w := range segs(Normalize(r.Path)) {
			switch {
			case w == "*":
			case strings.HasPrefix(w, ":"):
				s += 1
			default:
				s += 3
			}
		}
		if !r.Prefix {
			s++
		}
		if s > score {
			best, score, ok = r, s, true
		}
	}
	return best, ok
}

// Key is how a route is named in reports: its pattern, with /* when anything under it opens.
func (r Route) Key() string {
	p := Normalize(r.Path)
	if r.Prefix && !strings.HasSuffix(p, "*") {
		p = strings.TrimSuffix(p, "/") + "/*"
	}
	return p
}

// Params reads path against pattern: the :name values and what * stood for. False when path
// doesn't open pattern.
func Params(pattern, path string) (map[string]string, string, bool) {
	want, got := segs(Normalize(pattern)), segs(path)
	vals := map[string]string{}
	for i, w := range want {
		if w == "*" {
			return vals, strings.Join(got[i:], "/"), true
		}
		if i >= len(got) {
			return nil, "", false
		}
		if strings.HasPrefix(w, ":") {
			vals[w[1:]] = got[i]
			continue
		}
		if !strings.EqualFold(w, got[i]) {
			return nil, "", false
		}
	}
	if len(got) != len(want) {
		return nil, "", false
	}
	return vals, "", true
}

// Fill writes pattern with the values (and rest for a trailing *). An error names a parameter
// the values don't have.
func Fill(pattern string, vals map[string]string, rest string) (string, error) {
	var out []string
	for _, w := range segs(Normalize(pattern)) {
		switch {
		case w == "*":
			if rest != "" {
				out = append(out, rest)
			}
		case strings.HasPrefix(w, ":"):
			v, ok := vals[w[1:]]
			if !ok {
				return "", fmt.Errorf("%s needs :%s, which the old screen doesn't have", Normalize(pattern), w[1:])
			}
			out = append(out, v)
		default:
			out = append(out, w)
		}
	}
	return "/" + strings.Join(out, "/"), nil
}

// Closest is the route in candidates most like r: same parameters first, then shared words
// (so /product/:id finds /products/:id or /item/:id). Empty when nothing is close.
func Closest(r Route, candidates []string) string {
	from := segs(r.Key())
	params := func(s []string) string {
		var ps []string
		for _, w := range s {
			if strings.HasPrefix(w, ":") || w == "*" {
				ps = append(ps, w)
			}
		}
		return strings.Join(ps, ",")
	}
	best, score := "", 0
	for _, c := range candidates {
		to := segs(c)
		s := 0
		if params(to) == params(from) {
			s += 4
		}
		if len(to) == len(from) {
			s += 2
		}
		for _, a := range from {
			if strings.HasPrefix(a, ":") || a == "*" {
				continue
			}
			for _, b := range to {
				if strings.EqualFold(a, b) {
					s += 3
				} else if len(a) > 3 && len(b) > 3 && (strings.HasPrefix(strings.ToLower(b), strings.ToLower(a[:4])) || strings.HasPrefix(strings.ToLower(a), strings.ToLower(b[:4]))) {
					s += 2
				}
			}
		}
		if s > score {
			best, score = c, s
		}
	}
	if score < 6 {
		return ""
	}
	return best
}
