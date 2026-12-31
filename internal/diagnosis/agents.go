package diagnosis

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * AI ACCESS (F2): can each assistant reach the site?
 *
 *   allowed        a visit from the operator's own addresses in the
 *                  last 14 days. Nothing else earns this word
 *   blocked_robots robots.txt tells it to stay out; the line is shown
 *   blocked_host   the host answers a browser but turns this name away
 *   probably       allowed on paper, yet no visit in 30 days on a site
 *                  that reports its crawlers
 *   unknown        nothing reports crawler visits here
 *
 *   A test request carries a crawler's name from our address, so a
 *   host that checks addresses turns it away while letting the real
 *   one in. That is why a pass never reads Allowed, and why search
 *   engines (which hosts check most) are never called blocked by one.
 * ───────────────────────────────────────────────────────── */

const (
	Allowed       = "allowed"
	BlockedRobots = "blocked_robots"
	BlockedHost   = "blocked_host"
	Probably      = "probably_blocked"
	Unknown       = "unknown"
)

// Access is one assistant's row
type Access struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Operator string `json:"operator"`
	Purpose  string `json:"purpose"` // search | fetch | training | engine
	Status   string `json:"status"`
	// why, in words, and the robots.txt line or the host's answer behind it
	Why        string `json:"why"`
	Line       int    `json:"line,omitempty"`
	Text       string `json:"text,omitempty"`
	Cloudflare bool   `json:"cloudflare,omitempty"`
	PayPer     bool   `json:"pay_per_crawl,omitempty"`
	LastSeen   string `json:"last_seen,omitempty"` // the last visit from the operator's own addresses
	Away       bool   `json:"away,omitempty"`      // the host refused this name in our test
}

// Hidden says this row keeps the site out of an assistant's answers (training never does)
func (a Access) Hidden() bool {
	return a.Purpose == "search" && (a.Status == BlockedRobots || a.Status == BlockedHost)
}

// Seen is what the crawler log knows: last verified visit per bot, and whether anything reports
type Seen struct {
	Reports bool                 // the site's server or host reports crawlers with their addresses
	Last    map[string]time.Time // verified visits only
	Visits  int                  // verified visits in the last 28 days, all crawlers
}

// turnedAway says a host refused a crawler's name while letting a browser in
func turnedAway(bot, browser *Fetched) (bool, bool) {
	if !browser.OK() || bot == nil || bot.Problem != "" {
		return false, false
	}
	pay := bot.Status == 402 && (bot.Header.Get("Crawler-Price") != "" || bot.Header.Get("Crawler-Exact-Price") != "")
	challenge := strings.EqualFold(bot.Header.Get("Cf-Mitigated"), "challenge") && browser.Header.Get("Cf-Mitigated") == ""
	return bot.Status == 403 || bot.Status == 402 || bot.Status == 401 || challenge, pay
}

// AccessFor decides one assistant's row
func AccessFor(a Agent, robots *Robots, bot, browser *Fetched, seen Seen, now time.Time) Access {
	out := Access{Name: a.Name, Label: a.Label, Operator: a.Operator, Purpose: a.Purpose}
	last, visited := seen.Last[a.Name]
	if visited {
		out.LastSeen = last.UTC().Format(time.RFC3339)
	}
	d := robots.Check(a.Name, "/")
	if !d.Allowed && d.Reason == "" {
		out.Status, out.Line, out.Text, out.Cloudflare = BlockedRobots, d.Line, d.Text, d.Cloudflare
		out.Why = "Your robots.txt tells it to stay out."
		if d.Cloudflare {
			out.Why = "Cloudflare added a line to your robots.txt that tells it to stay out."
		}
		return out
	}
	if a.RobotsOnly {
		out.Status, out.Why = Unknown, "Your robots.txt doesn't keep it out. It never visits; it only reads that file."
		return out
	}
	if visited && now.Sub(last) < 14*24*time.Hour {
		out.Status, out.Why = Allowed, "It visited from its own address."
		return out
	}
	away, pay := turnedAway(bot, browser)
	if out.Away = away; away {
		if a.Purpose == "engine" {
			out.Status, out.Why = Unknown, "Your host turned our test away, which is normal: it checks that search engines are who they say."
			return out
		}
		out.Status, out.PayPer = BlockedHost, pay
		out.Why = "Your host opens the page for a browser and turns this name away."
		if pay {
			out.Why = "Your host asks it to pay for each page (pay per crawl)."
		}
		return out
	}
	if seen.Reports && a.Purpose != "fetch" && (!visited || now.Sub(last) > 30*24*time.Hour) {
		out.Status, out.Why = Probably, "Nothing we can see stops it, yet it hasn't visited in 30 days."
		return out
	}
	out.Status = Unknown
	switch {
	case d.Reason == "unreachable":
		out.Why = "Your robots.txt didn't load, so most crawlers wait until it does."
	case seen.Reports:
		out.Why = "Nothing stops it. It comes when someone asks about you."
	default:
		out.Why = "Nothing we can see stops it. Connect your server's crawler visits to be sure."
	}
	return out
}

/* ── the operators' published addresses (R2.6) ── */

// Ranges knows which addresses belong to which crawler; refreshed daily, kept in memory only
type Ranges struct {
	HTTP *http.Client // only ever asked for the operators' lists in rules.yaml
	mu   sync.RWMutex
	nets map[string][]netip.Prefix
	at   time.Time
}

// Refresh reads the lists again when they are a day old. A list that fails keeps its last copy.
func (r *Ranges) Refresh(ctx context.Context) {
	r.mu.RLock()
	fresh := time.Since(r.at) < 24*time.Hour
	r.mu.RUnlock()
	if fresh {
		return
	}
	c := r.HTTP
	if c == nil {
		c = &http.Client{Timeout: 15 * time.Second}
	}
	got := map[string][]netip.Prefix{}
	byURL := map[string][]netip.Prefix{}
	for _, a := range R.Agents {
		if a.Published == "" {
			continue
		}
		if _, done := byURL[a.Published]; !done {
			byURL[a.Published] = readRanges(ctx, c, a.Published)
		}
		if n := byURL[a.Published]; len(n) > 0 {
			got[a.Name] = n
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.nets == nil {
		r.nets = map[string][]netip.Prefix{}
	}
	for k, v := range got {
		r.nets[k] = v
	}
	if len(got) > 0 {
		r.at = time.Now()
	} else {
		r.at = time.Now().Add(-23 * time.Hour) // none answered: try again in an hour
	}
}

func readRanges(ctx context.Context, c *http.Client, u string) []netip.Prefix {
	req, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", Mark)
	res, err := c.Do(req)
	if err != nil {
		slog.Info("crawler addresses not read", "url", u, "err", err)
		return nil
	}
	defer res.Body.Close()
	var in struct {
		Prefixes []struct {
			V4 string `json:"ipv4Prefix"`
			V6 string `json:"ipv6Prefix"`
		} `json:"prefixes"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&in) != nil {
		slog.Info("crawler addresses not read", "url", u, "status", res.StatusCode)
		return nil
	}
	var out []netip.Prefix
	for _, p := range in.Prefixes {
		if n, err := netip.ParsePrefix(p.V4 + p.V6); err == nil {
			out = append(out, n)
		}
	}
	return out
}

// Verify says whether ip is one of a crawler's published addresses
func (r *Ranges) Verify(bot, ip string) bool {
	a, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return false
	}
	a = a.Unmap()
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, n := range r.nets[bot] {
		if n.Contains(a) {
			return true
		}
	}
	return false
}
