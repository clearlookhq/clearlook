package diagnosis

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/safehttp"
)

/* ─────────────────────────────────────────────────────────
 * THE FETCHER (DX-1): reads HTML, never runs it
 *
 *   safe      every connection goes through safehttp, which checks
 *             the resolved address as it connects, on every hop, so
 *             private networks, cloud metadata, rebinding and
 *             redirects inside are all refused the same way
 *   small     10 s and 2 MB a page, 5 redirects
 *   polite    one request a second per site, two sites at a time
 *   honest    says it is Clearlook, in every request, including the
 *             ones that ask "what would you send this crawler?", so
 *             those never count as that crawler's visits
 *   nothing   no cookies, no credentials, no headers from anyone
 * ───────────────────────────────────────────────────────── */

// Mark is in every request's User-Agent
const Mark = "Clearlook-Check/1.0"

const browserUA = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 " + Mark + " (+https://clearlook.dev/scanner-info)"

const maxBody, maxHops = 2 << 20, 5

// headersRead are the only headers kept: a page is remembered until its whole site is read
var headersRead = []string{"Content-Type", "Cf-Mitigated", "Crawler-Price", "Crawler-Exact-Price", "Location", "Server", "X-Powered-By", "X-Shopid", "X-Shopify-Stage", "X-Robots-Tag", "Content-Length"}

// Hop is one answer on the way to the page
type Hop struct {
	URL    string `json:"url"`
	Status int    `json:"status"`
}

// Fetched is one page as a server sent it
type Fetched struct {
	URL     string // where it ended
	Status  int
	Header  http.Header
	Body    []byte
	Cut     bool // longer than 2 MB
	Chain   []Hop
	Loop    bool // redirects that never end
	Took    time.Duration
	Problem string // dns | certificate | timeout | refused | private | unreachable
	// the certificate it came with
	CertFrom, CertTo time.Time
}

// Chain0 is the address that was asked for
func (f *Fetched) Chain0() string {
	if len(f.Chain) > 0 {
		return f.Chain[0].URL
	}
	return f.URL
}

func (f *Fetched) OK() bool { return f != nil && f.Problem == "" && f.Status >= 200 && f.Status < 300 }

// HTML says whether the answer is a web page
func (f *Fetched) HTML() bool {
	if f == nil {
		return false
	}
	ct := strings.ToLower(f.Header.Get("Content-Type"))
	return strings.Contains(ct, "html") || (ct == "" && bytes.HasPrefix(bytes.TrimSpace(f.Body), []byte("<")))
}

// Fetcher fetches pages politely
type Fetcher struct {
	// PublicOnly is for addresses a stranger typed: no private networks even where self-hosters may
	PublicOnly bool
	Gap        time.Duration // between requests to one site; 0 = one second
	Timeout    time.Duration // per page; 0 = 10 seconds
	Slots      int           // requests at once, over all sites; 0 = 2
	client     *http.Client
	once       sync.Once
	slots      chan struct{}
	mu         sync.Mutex
	next       map[string]time.Time
}

func (f *Fetcher) init() {
	f.once.Do(func() {
		t := f.Timeout
		if t == 0 {
			t = 10 * time.Second
		}
		f.client = safehttp.Client(safehttp.Options{Timeout: t, MaxRedirects: -1, PublicOnly: f.PublicOnly, DisableKeepAlive: true})
		f.slots = make(chan struct{}, max(f.Slots, 2))
		f.next = map[string]time.Time{}
	})
}

// wait holds a request until its site may be asked again
func (f *Fetcher) wait(ctx context.Context, host string, light bool) error {
	gap := f.Gap
	if gap == 0 {
		gap = time.Second
	}
	if light { // no page has to be made for it
		gap = gap * 3 / 10
	}
	f.mu.Lock()
	now := time.Now()
	at := f.next[host]
	if at.Before(now) {
		at = now
	}
	f.next[host] = at.Add(gap)
	if len(f.next) > 5000 {
		for k, v := range f.next {
			if v.Before(now) {
				delete(f.next, k)
			}
		}
	}
	f.mu.Unlock()
	if d := time.Until(at); d > 0 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(d):
		}
	}
	return nil
}

// Get fetches a page as a browser would be answered
func (f *Fetcher) Get(ctx context.Context, u string) *Fetched { return f.As(ctx, u, browserUA) }

// As fetches a page the way a given crawler would be answered
func (f *Fetcher) As(ctx context.Context, raw, ua string) *Fetched {
	return f.ask(ctx, "GET", raw, ua)
}

// Head asks whether something is there, and how big it is, without taking it
func (f *Fetcher) Head(ctx context.Context, u string) *Fetched {
	return f.ask(ctx, "HEAD", u, browserUA)
}

type headersKey struct{}

// With sends a service its own headers, such as the instance's key
func (f *Fetcher) With(ctx context.Context, u string, h http.Header) *Fetched {
	return f.ask(context.WithValue(ctx, headersKey{}, h), "GET", u, "Clearlook-Check/1.0")
}

func (f *Fetcher) ask(ctx context.Context, method, raw, ua string) *Fetched {
	f.init()
	if !strings.Contains(ua, Mark) {
		ua += " " + Mark
	}
	out := &Fetched{URL: raw, Header: http.Header{}}
	seen := map[string]bool{}
	start := time.Now()
	// https://shop.com:443/ is https://shop.com/ written long: asked for as given, remembered short, or
	// everything that compares addresses would see two sites
	defer func() {
		out.URL = short(out.URL)
		for i := range out.Chain {
			out.Chain[i].URL = short(out.Chain[i].URL)
		}
	}()
	for {
		u, err := url.Parse(out.URL)
		if err != nil || safehttp.CheckURL(u, false) != nil {
			out.Problem = "unreachable"
			return out
		}
		if seen[out.URL] || len(out.Chain) > maxHops {
			out.Loop = true
			return out
		}
		seen[out.URL] = true
		if f.wait(ctx, u.Host, method == "HEAD") != nil {
			out.Problem = "timeout"
			return out
		}
		// the site's turn comes first, then a slot: sites waiting their second don't hold others up
		select {
		case f.slots <- struct{}{}:
		case <-ctx.Done():
			out.Problem = "timeout"
			return out
		}
		next := f.one(ctx, method, u, ua, out)
		<-f.slots
		if next == "" {
			out.Took = time.Since(start)
			return out
		}
		out.URL = next
	}
}

// one makes a single request; a redirect's address is returned to follow, anything else ends here
func (f *Fetcher) one(ctx context.Context, method string, u *url.URL, ua string, out *Fetched) string {
	req, err := http.NewRequestWithContext(ctx, method, out.URL, nil)
	if err != nil {
		out.Problem = "unreachable"
		return ""
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*;q=0.8")
	req.Header.Set("Accept-Language", "en;q=0.9,*;q=0.5")
	if h, ok := ctx.Value(headersKey{}).(http.Header); ok && len(out.Chain) == 0 { // never carried on to where a redirect leads
		for k, v := range h {
			req.Header[k] = v
		}
	}
	res, err := f.client.Do(req)
	if err != nil {
		out.Problem = problemOf(err)
		// only of sites out on the internet: a name from somebody's own network isn't sent anywhere
		if out.Problem == "dns" && f.PublicOnly && !noSuchName(ctx, u.Hostname()) {
			out.Problem = "unreachable"
		}
		return ""
	}
	defer res.Body.Close()
	if res.TLS != nil && len(res.TLS.PeerCertificates) > 0 {
		c := res.TLS.PeerCertificates[0]
		out.CertFrom, out.CertTo = c.NotBefore, c.NotAfter
	}
	out.Status, out.Header = res.StatusCode, http.Header{}
	for _, k := range headersRead {
		if v := res.Header.Values(k); len(v) > 0 {
			out.Header[k] = v[:min(len(v), 20)]
		}
	}
	out.Chain = append(out.Chain, Hop{out.URL, res.StatusCode})
	if loc := res.Header.Get("Location"); res.StatusCode >= 300 && res.StatusCode < 400 && loc != "" {
		to, err := u.Parse(loc)
		if err != nil {
			out.Problem = "unreachable"
			return ""
		}
		to.Fragment = ""
		if len(to.String()) > longest {
			out.Problem = "unreachable"
			return ""
		}
		return to.String()
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil && len(b) == 0 {
		out.Problem = problemOf(err)
		return ""
	}
	if len(b) > maxBody {
		b, out.Cut = b[:maxBody], true
	}
	out.Body = b
	return ""
}

// askAgain is who else knows every name. A busy resolver says "no such name" about sites that are fine
var askAgain = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) {
	return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "udp", "1.1.1.1:53")
}}

// noSuchName is true only when a second resolver agrees. No answer from it is not agreement
func noSuchName(ctx context.Context, host string) bool {
	if strings.HasSuffix(host, ".example") || strings.HasSuffix(host, ".invalid") || strings.HasSuffix(host, ".test") {
		return true // kept free for ever
	}
	ctx, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	_, err := askAgain.LookupIPAddr(ctx, host+".")
	var no *net.DNSError
	return errors.As(err, &no) && no.IsNotFound
}

func problemOf(err error) string {
	var dns *net.DNSError
	var ua x509.UnknownAuthorityError
	var hn x509.HostnameError
	var ci x509.CertificateInvalidError
	var cv *tls.CertificateVerificationError
	var ne net.Error
	switch {
	case safehttp.Blocked(err):
		return "private"
	case errors.As(err, &dns) && dns.IsNotFound:
		return "dns"
	case errors.As(err, &ua), errors.As(err, &hn), errors.As(err, &ci), errors.As(err, &cv):
		return "certificate"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &ne) && ne.Timeout():
		return "timeout"
	case strings.Contains(err.Error(), "refused"):
		return "refused"
	}
	return "unreachable"
}
