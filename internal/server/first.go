package server

// THE FIRST ANSWER. Opening the app used to take one trip to the server after another: the page, its
// script, "is this set up?", "who is this?", then the page's own code. Far from the server each trip is
// a third of a second. The server knows all of it when it sends the page, so it goes along:
//
//	#first          what /api/bootstrap and /api/auth/me would say, as data the app reads once
//	modulepreload   the code of the page this address opens, fetched beside the app's own script
//
// Never on shared pages, recordings or client reports, which are for people who are not signed in here.

import (
	"bytes"
	"encoding/json"
	"html"
	"io/fs"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// pageFiles is the file under apps/app/web/pages that each section of a site opens (App.tsx)
var pageFiles = map[string]string{
	"web": "Web", "diagnosis": "Diagnosis", "map": "Map", "app": "MobileApp", "revenue": "Revenue", "agents": "AIAgents", "search": "Search",
	"flags": "Flags", "replays": "Replays", "heatmaps": "Heatmaps", "uptime": "Uptime", "errors": "Errors", "logs": "Logs", "security": "Security",
	"links": "Links", "alerts": "Alerts", "insights": "Insights", "dashboards": "Dashboards", "people": "People", "data": "Data",
	"settings": "Settings", "connect": "Connect",
}

var sectionRe = regexp.MustCompile(`^/p/\d+(?:/([a-z]+))?`)

// chunk is one entry of the build's list of files (apps/app/web.vite.config.ts writes pages.json)
type chunk struct {
	File    string   `json:"file"`
	Entry   bool     `json:"isEntry"`
	Imports []string `json:"imports"`
	CSS     []string `json:"css"`
}

// answered keeps what a handler says instead of sending it
type answered struct {
	h      http.Header
	status int
	bytes.Buffer
}

func (a *answered) Header() http.Header { return a.h }
func (a *answered) WriteHeader(c int)   { a.status = c }

func ask(h http.HandlerFunc, r *http.Request, path string) (int, []byte) {
	a := &answered{h: http.Header{}, status: 200}
	q := r.Clone(r.Context())
	q.URL = &url.URL{Path: path, RawQuery: r.URL.RawQuery}
	h(a, q)
	return a.status, bytes.TrimSpace(a.Bytes())
}

// first adds what the app would ask for next; private says the page now holds someone's details
func (s *Server) first(index []byte, r *http.Request) (out []byte, private bool) {
	p := r.URL.Path
	for _, open := range []string{"/share/", "/r/", "/client/", "/install/", "/legal", "/phone", "/reset", "/join", "/setup/"} {
		if strings.HasPrefix(p, open) {
			return index, false
		}
	}
	status, boot := ask(s.bootstrap, r, "/api/bootstrap")
	if status != 200 || s.NodeAuth != "" {
		return index, false
	}
	say := map[string]json.RawMessage{"boot": boot}
	file := "Auth"
	switch status, me := ask(s.signedIn(s.me), r, "/api/auth/me"); status {
	case 200:
		say["me"], private = me, true
		file = ""
		if p == "/" {
			file = "Web"
		} else if m := sectionRe.FindStringSubmatch(p); m != nil {
			if file = pageFiles[m[1]]; m[1] == "" {
				file = "Web"
			}
		}
	case 401:
		say["me"] = json.RawMessage(`"out"`)
	}
	b, err := json.Marshal(say) // <, > and & leave as < and so on, so nothing in a name can end the script
	if err != nil {
		return index, false
	}
	var head bytes.Buffer
	for _, f := range s.filesOf(file) {
		if strings.HasSuffix(f, ".css") {
			head.WriteString(`<link rel="preload" as="style" crossorigin href="/` + html.EscapeString(f) + `">`)
		} else {
			head.WriteString(`<link rel="modulepreload" crossorigin href="/` + html.EscapeString(f) + `">`)
		}
	}
	head.WriteString(`<script type="application/json" id="first">`)
	head.Write(b)
	head.WriteString(`</script></head>`)
	return bytes.Replace(index, []byte("</head>"), head.Bytes(), 1), private
}

// filesOf lists a page's code and what that code needs, less what the app's own script brings
func (s *Server) filesOf(page string) (out []string) {
	if page == "" {
		return nil
	}
	s.pagesOnce.Do(func() {
		if b, err := fs.ReadFile(s.UI, "pages.json"); err == nil {
			json.Unmarshal(b, &s.pages)
		}
	})
	seen := map[string]bool{}
	var walk func(k string, keep bool)
	walk = func(k string, keep bool) {
		c, ok := s.pages[k]
		if !ok || seen[k] {
			return
		}
		seen[k] = true
		if keep {
			out = append(append(out, c.File), c.CSS...)
		}
		for _, i := range c.Imports {
			walk(i, keep)
		}
	}
	for k, c := range s.pages {
		if c.Entry {
			walk(k, false)
		}
	}
	key := "pages/" + page + ".tsx"
	if _, ok := s.pages[key]; !ok { // a page other pages take pieces from is listed by its file instead
		for k := range s.pages {
			if strings.HasPrefix(k, "_"+page+"-") {
				key = k
			}
		}
	}
	walk(key, true)
	return out
}
