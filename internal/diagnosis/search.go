package diagnosis

import (
	"context"
	"encoding/json"
	"html"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * WHAT PEOPLE FIND WHEN THEY LOOK THE SITE UP
 *   The first results for the site's name on Brave Search, asked when
 *   someone presses the button. Brave's terms don't allow results to be
 *   kept, so they live in memory for ten minutes and are never written
 *   to a report. Needs the operator's key; without one it isn't offered.
 * ───────────────────────────────────────────────────────── */

type Found struct {
	Title string `json:"title"`
	URL   string `json:"url"`
	Host  string `json:"host"`
	Text  string `json:"text"`
	Own   bool   `json:"own"` // the site itself
}

type Lookup struct {
	Query   string  `json:"query"`
	Results []Found `json:"results"`
	Own     int     `json:"own"` // where the site itself comes; 0 = not among them
	at      time.Time
}

const (
	lookupFor = 10 * time.Minute
	lookupMax = 400 // a day for everyone, under the free allowance's shadow
)

var tagRe = regexp.MustCompile(`<[^>]*>`)

func (p *Public) lookup(w http.ResponseWriter, r *http.Request) {
	host, why := PublicHost(r.PathValue("host"))
	if why != "" {
		no(w, refuse(why))
		return
	}
	if !p.On || p.BraveKey == "" {
		no(w, refuse("off"))
		return
	}
	v := p.view(r.Context(), host)
	if v.Refused != nil {
		no(w, v.Refused)
		return
	}
	if v.Report == nil { // only for sites somebody has just checked
		fail(w, 404, "none", "Check this site first.")
		return
	}
	now := p.now()
	p.mu.Lock()
	for k, l := range p.lookups {
		if now.Sub(l.at) > lookupFor {
			delete(p.lookups, k)
		}
	}
	kept := p.lookups[host]
	n := since(p.asked, now.Add(-24*time.Hour))
	if kept == nil && n < lookupMax {
		p.asked = append(p.asked[len(p.asked)-n:], now)
	}
	p.mu.Unlock()
	if kept != nil {
		send(w, 200, kept)
		return
	}
	if n >= lookupMax {
		no(w, refuse("busy"))
		return
	}
	l := p.brave(r.Context(), host, nameOf(v.Report, host))
	if l == nil {
		fail(w, 502, "failed", "Brave Search didn't answer. Try again in a minute.")
		return
	}
	l.at = now
	p.mu.Lock()
	if p.lookups == nil {
		p.lookups = map[string]*Lookup{}
	}
	p.lookups[host] = l
	p.mu.Unlock()
	send(w, 200, l)
}

// nameOf is what a person would type: the name the site gives itself, else its address
func nameOf(r *Report, host string) string {
	for _, b := range r.Bots {
		if b.Path == "/" && b.Page != nil {
			if n := strings.TrimSpace(b.Page.OG["og:site_name"]); n != "" && len([]rune(n)) <= 60 {
				return n
			}
		}
	}
	return host
}

func (p *Public) brave(ctx context.Context, host, name string) *Lookup {
	at := p.BraveURL
	if at == "" {
		at = "https://api.search.brave.com/res/v1/web/search"
	}
	ctx, stop := context.WithTimeout(ctx, 8*time.Second)
	defer stop()
	req, err := http.NewRequestWithContext(ctx, "GET", at+"?"+url.Values{"q": {name}, "count": {"8"}, "safesearch": {"strict"}}.Encode(), nil)
	if err != nil {
		return nil
	}
	req.Header.Set("X-Subscription-Token", p.BraveKey) // in a header, so it never lands in an error or a log
	req.Header.Set("Accept", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Warn("public check: brave didn't answer")
		return nil
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		slog.Warn("public check: brave", "status", res.StatusCode)
		return nil
	}
	var out struct {
		Web struct {
			Results []struct{ Title, URL, Description string }
		}
	}
	if json.NewDecoder(http.MaxBytesReader(nil, res.Body, 512<<10)).Decode(&out) != nil {
		return nil
	}
	plain := func(s string, n int) string { return clip(tidy(html.UnescapeString(tagRe.ReplaceAllString(s, ""))), n) }
	l := &Lookup{Query: name, Results: []Found{}}
	for _, x := range out.Web.Results {
		u, err := url.Parse(x.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || len(l.Results) == 6 {
			continue
		}
		f := Found{Title: plain(x.Title, 120), URL: x.URL, Host: bare(strings.ToLower(u.Hostname())), Text: plain(x.Description, 200), Own: within(u.Hostname(), host)}
		l.Results = append(l.Results, f)
		if f.Own && l.Own == 0 {
			l.Own = len(l.Results)
		}
	}
	return l
}
