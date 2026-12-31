package diagnosis

import (
	"context"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

/* ─────────────────────────────────────────────────────────
 * WHAT THE PAGES POINT AT
 *   Pictures and films on the pages we read, and links from the homepage
 *   to pages we didn't. Asked for by their headers only (HEAD): is it
 *   there, and how much does it weigh. Nothing is downloaded.
 *
 *   Something is called missing only when its server says 404 or 410,
 *   and says it again when asked the ordinary way. A server that
 *   refuses, is slow, or doesn't know HEAD says nothing.
 * ───────────────────────────────────────────────────────── */

// File is something on the site that isn't there, or is there and heavy
type File struct {
	URL, On, Kind string // picture | film | page
	Text          string // the link's words, or the picture's description
	Missing       bool
	Bytes         int64
}

const (
	picturesAsked, pagesAsked = 30, 15
	heavyPicture, heavyFilm   = 3 << 20, 8 << 20
)

func (s *Service) files(ctx context.Context, in *Input) []File {
	var ask []File
	seen, read := map[string]bool{}, map[string]bool{}
	for i := range in.Pages {
		read[in.Pages[i].Path] = true
	}
	n := map[string]int{}
	add := func(f File, most int) {
		u, err := url.Parse(f.URL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
			return
		}
		u.Fragment = ""
		f.URL = u.String()
		if sameSite(u.Host, in.Host) {
			if in.Robots != nil && !in.Robots.Check("Clearlook-Check", u.EscapedPath()).Allowed {
				return
			}
		} else if _, why := PublicHost(f.URL); why != "" { // an address on somebody's own network is nobody's business
			return
		}
		group := f.Kind
		if group == "film" {
			group = "picture"
		}
		if seen[f.URL] || n[group] >= most {
			return
		}
		seen[f.URL] = true
		n[group]++
		ask = append(ask, f)
	}
	for round := 0; round < 2; round++ { // the homepage's first, then a few from every page
		for i := range in.Pages {
			l := &in.Pages[i]
			if l.Page == nil || l.Page.Shape == nil || !l.Browser.OK() || (l.Path == "/") != (round == 0) {
				continue
			}
			for k, p := range l.Page.Shape.Pics {
				if p.Src == "" || p.Lazy || round == 1 && k >= 4 {
					continue
				}
				kind := "picture"
				if p.Film {
					if kind = "film"; !p.Auto {
						continue // nobody downloads it until they press play
					}
				}
				add(File{URL: p.Src, On: l.Path, Kind: kind, Text: p.Alt}, map[int]int{0: picturesAsked * 2 / 3, 1: picturesAsked}[round])
			}
			if round == 0 {
				for _, a := range l.Page.Shape.Acts {
					u, err := url.Parse(a.Href)
					if err != nil || !sameSite(u.Host, in.Host) || u.Path == "" || a.Text == "" {
						continue
					}
					p := cleanPath(u.Path)
					if read[p] || private.MatchString(p) || strings.Contains(p, "/cdn-cgi/") {
						continue
					}
					u.RawQuery = ""
					add(File{URL: u.String(), On: l.Path, Kind: "page", Text: a.Text}, pagesAsked)
				}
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
			missing := func(f *Fetched) bool {
				return f.Problem == "" && (f.Status == 404 || f.Status == 410) && f.Header.Get("Cf-Mitigated") == ""
			}
			f := s.out()
			if u, err := url.Parse(x.URL); err == nil && sameSite(u.Host, in.Host) {
				f = s.Fetch
			}
			h := f.Head(ctx, x.URL)
			if missing(h) {
				x.Missing = missing(f.Get(ctx, x.URL)) // some servers only know the ordinary way of asking
			} else if h.OK() {
				x.Bytes, _ = strconv.ParseInt(h.Header.Get("Content-Length"), 10, 64)
			}
		}()
	}
	wg.Wait()
	var out []File
	for _, x := range ask {
		if x.Missing || x.Kind == "picture" && x.Bytes >= heavyPicture || x.Kind == "film" && x.Bytes >= heavyFilm {
			out = append(out, x)
		}
	}
	return out
}

/* ── email ── */

// Mail is how a domain is set up for email. Asked of DNS, which is there to be asked
type Mail struct {
	Takes bool // it has somewhere to deliver email
	SPF   bool
	DMARC bool
}

// mail looks up a domain's email records; nil when DNS didn't answer, or the site lives on somebody
// else's domain
func (s *Service) mail(ctx context.Context, host string) *Mail {
	domain, err := publicsuffix.EffectiveTLDPlusOne(strings.ToLower(hostOnly(host)))
	if err != nil {
		return nil
	}
	if _, icann := publicsuffix.PublicSuffix(domain); !icann {
		return nil
	}
	if s.Mail != nil {
		return s.Mail(ctx, domain)
	}
	ctx, stop := context.WithTimeout(ctx, 6*time.Second)
	defer stop()
	r := net.DefaultResolver
	none := func(err error) bool {
		d, ok := err.(*net.DNSError)
		return ok && d.IsNotFound
	}
	m := &Mail{}
	mx, err := r.LookupMX(ctx, domain+".")
	if err != nil && !none(err) {
		return nil
	}
	for _, x := range mx {
		m.Takes = m.Takes || x.Host != "." && x.Host != ""
	}
	if !m.Takes {
		return m
	}
	for at, want := range map[string]struct {
		like string
		got  *bool
	}{domain + ".": {"v=spf1", &m.SPF}, "_dmarc." + domain + ".": {"v=dmarc1", &m.DMARC}} {
		txt, err := r.LookupTXT(ctx, at)
		if err != nil && !none(err) {
			return nil
		}
		for _, t := range txt {
			*want.got = *want.got || strings.HasPrefix(strings.ToLower(strings.TrimSpace(t)), want.like)
		}
	}
	return m
}
