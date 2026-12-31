package diagnosis

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * WHAT THE WEB SAYS ABOUT A SITE
 *   Four open sources that need no key, asked about the domain and
 *   nothing else: the Wayback Machine (since when, and how often it
 *   changed), Hacker News, GitHub and Wikipedia (who links to it).
 *
 *   - only said when found. A young site has no mentions and that is
 *     nothing to fix, so silence is never a finding
 *   - a source that fails, or an owner who opted out of it, is left out
 *   - off unless the instance turns it on: it tells four services which
 *     domain is being looked at
 * ───────────────────────────────────────────────────────── */

type Web struct {
	Since  string    `json:"since,omitempty"` // first seen by the Wayback Machine, 2006-01
	Last   string    `json:"last,omitempty"`
	Years  []WebYear `json:"years,omitempty"`
	Talk   *Mentions `json:"talk,omitempty"` // Hacker News
	Code   *Mentions `json:"code,omitempty"` // GitHub
	Wiki   *Mentions `json:"wiki,omitempty"` // Wikipedia, in English
	Asked  []string  `json:"asked"`          // the ones that answered
	At     string    `json:"at"`
	Domain string    `json:"domain,omitempty"` // when the domain was registered, 2006-01
	Ends   string    `json:"ends,omitempty"`   // and when it runs out, 2006-01-02
	Moved  string    `json:"moved,omitempty"`  // the last month its homepage was seen to change
	// the GitHub account the site links to, and whether it links back
	GitHub     string `json:"github,omitempty"`
	GitHubBack bool   `json:"github_back,omitempty"`
	// where it stands among all websites by how many lead to it (Open PageRank); 0 = not known
	Rank int `json:"rank,omitempty"`
}

type WebYear struct {
	Year    int `json:"year"`
	Seen    int `json:"seen"`    // months it was looked at
	Changed int `json:"changed"` // of those, months the homepage had changed
}

type Mentions struct {
	N    int       `json:"n"`
	More bool      `json:"more,omitempty"` // at least N
	Top  []Mention `json:"top"`
}

type Mention struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Note  string `json:"note,omitempty"`
}

var webAsks = map[string]string{
	"wayback":   "https://web.archive.org/cdx/search/cdx?url=%s&output=json&fl=timestamp,digest&filter=statuscode:200&collapse=timestamp:6&limit=400",
	"hn":        "https://hn.algolia.com/api/v1/search?query=%s&restrictSearchableAttributes=url&tags=story&hitsPerPage=50",
	"github":    "https://api.github.com/search/repositories?q=%%22%s%%22+in:readme&sort=stars&per_page=5",
	"wikipedia": "https://en.wikipedia.org/w/api.php?action=query&list=exturlusage&euprotocol=https&euquery=%s&eunamespace=0&eulimit=50&format=json",
}

// mentions asks the four at once. It never fails: what didn't answer is left out
func (s *Service) mentions(ctx context.Context, pid int64, in *Input, home *Page) *Web {
	if !s.AskWeb {
		return nil
	}
	host := hostOnly(bare(strings.ToLower(in.Host)))
	if _, why := PublicHost(host); why != "" {
		return nil
	}
	w := &Web{}
	key := "web"
	if pid == 0 {
		key = host + "|web"
	}
	if at, ok := s.cached(ctx, pid, key, w); ok && in.Now.Sub(at) < 7*24*time.Hour {
		return w
	}
	w = &Web{At: in.Now.UTC().Format(time.RFC3339), Asked: []string{}}
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	var mu sync.Mutex
	var wg sync.WaitGroup
	asks := map[string]string{}
	for name, at := range webAsks {
		asks[name] = strings.Replace(at, "%s", url.QueryEscape(host), 1)
	}
	if who := theirGitHub(home); who != "" {
		asks["github_user"] = "https://api.github.com/users/" + url.PathEscape(who)
		w.GitHub = who
	}
	if s.RankKey != "" {
		asks["rank"] = "https://openpagerank.com/api/v1.0/getPageRank?domains%5B0%5D=" + url.QueryEscape(host)
	}
	for name, at := range asks {
		if x := s.webAt[name]; x != "" {
			at = strings.Replace(x, "%s", url.QueryEscape(host), 1)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			var f *Fetched
			if name == "rank" {
				f = s.out().With(ctx, at, http.Header{"Api-Opr": {s.RankKey}})
			} else {
				f = s.out().As(ctx, at, "Clearlook-Check/1.0")
			}
			if f.Problem != "" || f.Status != 200 || f.Cut {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			if w.take(name, host, f.Body) {
				w.Asked = append(w.Asked, name)
			}
		}()
	}
	wg.Wait()
	sort.Strings(w.Asked)
	if !contains(w.Asked, "github_user") { // not asked, or no answer: nothing is said about it
		w.GitHub = ""
	}
	if len(w.Asked) == 0 {
		return nil
	}
	s.keep(context.WithoutCancel(ctx), pid, key, w)
	return w
}

func (w *Web) take(name, host string, body []byte) bool {
	switch name {
	case "wayback":
		var rows [][]string
		if json.Unmarshal(body, &rows) != nil {
			return false
		}
		was, years := "", map[int]*WebYear{}
		for _, r := range rows {
			if len(r) < 2 || len(r[0]) < 6 || r[0] == "timestamp" {
				continue
			}
			at, err := time.Parse("200601", r[0][:6])
			if err != nil {
				continue
			}
			if w.Since == "" {
				w.Since = at.Format("2006-01")
			}
			if r[1] != was {
				w.Moved = at.Format("2006-01")
			}
			w.Last = at.Format("2006-01")
			y := years[at.Year()]
			if y == nil {
				y = &WebYear{Year: at.Year()}
				years[at.Year()] = y
			}
			if y.Seen++; was != "" && r[1] != was {
				y.Changed++
			}
			was = r[1]
		}
		for _, y := range years {
			w.Years = append(w.Years, *y)
		}
		sort.Slice(w.Years, func(i, j int) bool { return w.Years[i].Year < w.Years[j].Year })
	case "hn":
		var out struct {
			Hits []struct {
				Title, URL, ObjectID string
				Points               int
				Comments             int    `json:"num_comments"`
				At                   string `json:"created_at"`
			}
		}
		if json.Unmarshal(body, &out) != nil {
			return false
		}
		m := &Mentions{Top: []Mention{}}
		sort.SliceStable(out.Hits, func(i, j int) bool { return out.Hits[i].Points > out.Hits[j].Points })
		for _, h := range out.Hits {
			u, err := url.Parse(h.URL)
			// the search matches parts of words: only this site counts
			if err != nil || !within(u.Hostname(), host) || h.Points < 2 {
				continue
			}
			if m.N++; len(m.Top) < 3 {
				m.Top = append(m.Top, Mention{clip(h.Title, 120), "https://news.ycombinator.com/item?id=" + url.QueryEscape(h.ObjectID), fmt.Sprintf("%s points, %s", commas(h.Points), yearOf(h.At))})
			}
		}
		if m.More = len(out.Hits) == 50; m.N > 0 {
			w.Talk = m
		}
	case "github":
		var out struct {
			Total int `json:"total_count"`
			Items []struct {
				Name  string `json:"full_name"`
				URL   string `json:"html_url"`
				Stars int    `json:"stargazers_count"`
			}
		}
		if json.Unmarshal(body, &out) != nil {
			return false
		}
		m := &Mentions{N: out.Total, Top: []Mention{}}
		for _, r := range out.Items {
			if len(m.Top) < 3 && strings.HasPrefix(r.URL, "https://github.com/") {
				m.Top = append(m.Top, Mention{clip(r.Name, 120), r.URL, commas(r.Stars) + " stars"})
			}
		}
		if m.N > 0 {
			w.Code = m
		}
	case "github_user":
		var out struct{ Login, Blog, Bio, Company string }
		if json.Unmarshal(body, &out) != nil || out.Login == "" {
			return false
		}
		w.GitHubBack = strings.Contains(strings.ToLower(out.Blog+" "+out.Bio+" "+out.Company), host)
	case "rank":
		var out struct {
			Response []struct {
				Status int `json:"status_code"`
				Rank   string
			}
		}
		if json.Unmarshal(body, &out) != nil || len(out.Response) == 0 || out.Response[0].Status != 200 {
			return false
		}
		w.Rank, _ = strconv.Atoi(out.Response[0].Rank)
	case "wikipedia":
		var out struct {
			Continue any
			Query    struct {
				Links []struct{ Title, URL string } `json:"exturlusage"`
			}
		}
		if json.Unmarshal(body, &out) != nil {
			return false
		}
		m, seen := &Mentions{More: out.Continue != nil, Top: []Mention{}}, map[string]bool{}
		for _, l := range out.Query.Links {
			if l.Title == "" || seen[l.Title] {
				continue
			}
			seen[l.Title] = true
			if m.N++; len(m.Top) < 3 {
				m.Top = append(m.Top, Mention{clip(l.Title, 120), "https://en.wikipedia.org/wiki/" + url.PathEscape(strings.ReplaceAll(l.Title, " ", "_")), ""})
			}
		}
		if m.N > 0 {
			w.Wiki = m
		}
	}
	return true
}

// theirGitHub is the one GitHub account a homepage links to; two different ones, and we can't say
// which is theirs
func theirGitHub(p *Page) string {
	if p == nil || p.Shape == nil {
		return ""
	}
	who := ""
	for _, a := range p.Shape.Acts {
		u, err := url.Parse(a.Href)
		if err != nil || bare(strings.ToLower(u.Host)) != "github.com" {
			continue
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if parts[0] == "" || contains([]string{"orgs", "sponsors", "features", "about", "login", "topics"}, parts[0]) {
			continue
		}
		if who != "" && !strings.EqualFold(who, parts[0]) {
			return ""
		}
		who = parts[0]
	}
	return who
}

func within(h, host string) bool {
	h = strings.ToLower(h)
	return h == host || strings.HasSuffix(h, "."+host)
}

func yearOf(at string) string {
	if len(at) < 4 {
		return ""
	}
	return at[:4]
}
