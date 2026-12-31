package diagnosis

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * WHERE THE SITE'S LINKS LEAD
 *   A portfolio that links to a project whose domain has lapsed shows
 *   a dead page to the one person who cared. At most 12 links to other
 *   sites, asked once each the way a browser would.
 *
 *   Only what is certain is kept: the name doesn't exist (asked twice),
 *   or the page answers 404 or 410. A site that is slow, refuses us or
 *   has a bad day says nothing.
 * ───────────────────────────────────────────────────────── */

// Outbound is a link to another site that leads nowhere
type Outbound struct {
	URL, Text, On string
	Problem       string // gone (no such domain) | missing (404, 410)
}

const outboundMost = 12

func (s *Service) out() *Fetcher {
	if s.Out != nil {
		return s.Out
	}
	return s.Fetch
}

func (s *Service) outbound(ctx context.Context, in *Input) []Outbound {
	var ask []Outbound
	seen := map[string]bool{}
	add := func(href, text, on string) {
		u, err := url.Parse(href)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || sameSite(u.Host, in.Host) || socialRe.MatchString(u.Host) || storeRe.MatchString(href) || mapsRe.MatchString(href) {
			return
		}
		if _, why := PublicHost(href); why != "" { // an address on somebody's own network is nobody's business
			return
		}
		u.Fragment = ""
		if k := u.Host + strings.TrimSuffix(u.Path, "/"); len(ask) < outboundMost && !seen[k] {
			seen[k] = true
			ask = append(ask, Outbound{URL: u.String(), Text: text, On: on})
		}
	}
	for i := range in.Pages {
		l := &in.Pages[i]
		if l.Page == nil || l.Page.Shape == nil || !l.Browser.OK() {
			continue
		}
		for _, r := range l.Page.Shape.Rows { // the work first
			for _, p := range r.Pieces {
				add(p.Href, either(p.Shown, p.Name), l.Path)
			}
		}
		if l.Path == "/" {
			for _, a := range l.Page.Shape.Acts {
				add(a.Href, a.Text, l.Path)
			}
		}
	}
	ctx, stop := context.WithTimeout(ctx, 25*time.Second)
	defer stop()
	var wg sync.WaitGroup
	for i := range ask {
		wg.Add(1)
		go func() {
			defer wg.Done()
			x := &ask[i]
			f := s.out().Get(ctx, x.URL)
			if f.Problem == "dns" {
				select {
				case <-ctx.Done():
					return
				case <-time.After(s.retry()):
				}
				if f = s.out().Get(ctx, x.URL); f.Problem == "dns" {
					x.Problem = "gone"
				}
			}
			if f.Problem == "" && (f.Status == 404 || f.Status == 410) && f.Header.Get("Cf-Mitigated") == "" {
				x.Problem = "missing"
			}
		}()
	}
	wg.Wait()
	var dead []Outbound
	for _, x := range ask {
		if x.Problem != "" {
			dead = append(dead, x)
		}
	}
	return dead
}

// nowhere: an icon for a profile that opens the social site itself, or the maker of the template
var platformRoot = map[string]string{"twitter.com": "X", "x.com": "X", "instagram.com": "Instagram", "facebook.com": "Facebook", "linkedin.com": "LinkedIn", "youtube.com": "YouTube", "tiktok.com": "TikTok", "github.com": "GitHub", "dribbble.com": "Dribbble", "behance.net": "Behance", "pinterest.com": "Pinterest"}
var templateMakers = map[string]bool{"envato": true, "themeforest": true, "squarespace": true, "wix": true, "wordpress": true, "wordpressdotcom": true, "shopify": true, "elementor": true, "webflow": true, "framer": true, "templatemonster": true}

func nowhere(href, host string) (name, opens string) {
	u, err := url.Parse(href)
	if err != nil {
		return "", ""
	}
	h := strings.TrimPrefix(strings.TrimPrefix(strings.ToLower(u.Host), "www."), "m.")
	name = platformRoot[h]
	if name == "" || strings.Contains(host, strings.SplitN(h, ".", 2)[0]) || u.RawQuery != "" || u.Fragment != "" {
		return "", ""
	}
	who := strings.ToLower(strings.TrimPrefix(strings.Trim(u.Path, "/"), "@"))
	switch {
	case who == "":
		return name, h
	case templateMakers[who] && !strings.Contains(strings.ToLower(host), who):
		return name, h + "/" + who
	}
	return "", ""
}
