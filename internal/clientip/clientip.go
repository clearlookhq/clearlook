// Package clientip says which address a request came from (security PRD 3.2, 4.1 and 6.3).
//
// Forwarding headers are believed only from proxies the operator names, and only the header that
// proxy sets; from anyone else they are ignored, so a caller can't choose their own address to get
// round a per-address limit, a lockout or the country lookup.
//
//	trusted_proxies (--trusted-proxies, PLATFORM_TRUSTED_PROXIES)
//	  none          the default: the connection's own address, always
//	  cloudflare    CF-Connecting-IP, only from Cloudflare's published ranges (refreshed daily
//	                from cloudflare.com, with a built-in list until the first refresh)
//	  CIDRs, IPs    X-Forwarded-For (and X-Real-IP) from these proxies, e.g. 127.0.0.1 for a
//	                reverse proxy on the same machine
//
// Several can be combined with commas. Behind Cloudflare, also limit the server's port 443 to
// Cloudflare's ranges, so the proxy can't be gone round.
package clientip

import (
	"bufio"
	"context"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"
)

// Cloudflare's published ranges (cloudflare.com/ips) as built in; Refresh keeps them current.
var builtInCloudflare = []string{
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22", "141.101.64.0/18", "108.162.192.0/18",
	"190.93.240.0/20", "188.114.96.0/20", "197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32", "2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
}

type config struct {
	cloudflare bool
	cf         []netip.Prefix // current Cloudflare ranges
	proxies    []netip.Prefix // operator's own proxies (X-Forwarded-For)
}

var (
	mu  sync.RWMutex
	cfg = parse(os.Getenv("PLATFORM_TRUSTED_PROXIES"))
)

func prefixes(list []string) []netip.Prefix {
	var out []netip.Prefix
	for _, c := range list {
		c = strings.TrimSpace(c)
		if p, err := netip.ParsePrefix(c); err == nil {
			out = append(out, p.Masked())
		} else if a, err := netip.ParseAddr(c); err == nil {
			out = append(out, netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()))
		}
	}
	return out
}

func parse(spec string) config {
	var c config
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(strings.ToLower(part))
		switch part {
		case "", "none":
		case "cloudflare":
			c.cloudflare = true
			c.cf = prefixes(builtInCloudflare)
		default:
			c.proxies = append(c.proxies, prefixes([]string{part})...)
		}
	}
	return c
}

// Trust replaces the setting (the --trusted-proxies flag, and tests).
func Trust(spec string) {
	c := parse(spec)
	mu.Lock()
	cfg = c
	mu.Unlock()
}

// TrustsCloudflare says whether the Cloudflare ranges should be kept fresh.
func TrustsCloudflare() bool {
	mu.RLock()
	defer mu.RUnlock()
	return cfg.cloudflare
}

func in(list []netip.Prefix, a netip.Addr) bool {
	for _, p := range list {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// FromTrustedProxy says whether the connection itself came from a proxy the operator trusts, so
// that proxy's other headers (a country header, say) may be believed too.
func FromTrustedProxy(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer, err := netip.ParseAddr(strings.Trim(host, "[]"))
	if err != nil {
		return false
	}
	peer = peer.Unmap()
	mu.RLock()
	defer mu.RUnlock()
	return (cfg.cloudflare && in(cfg.cf, peer)) || in(cfg.proxies, peer)
}

// Of is the address the request came from.
func Of(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	host = strings.Trim(host, "[]")
	peer, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	peer = peer.Unmap()
	mu.RLock()
	c := cfg
	mu.RUnlock()
	if c.cloudflare && in(c.cf, peer) {
		if a, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("CF-Connecting-IP"))); err == nil {
			return a.Unmap().String()
		}
		return peer.String()
	}
	if in(c.proxies, peer) {
		// walk X-Forwarded-For from the right past our own proxies to the first outside address
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			parts := strings.Split(f, ",")
			for i := len(parts) - 1; i >= 0; i-- {
				a, err := netip.ParseAddr(strings.TrimSpace(parts[i]))
				if err != nil {
					break
				}
				if i == 0 || !in(c.proxies, a.Unmap()) {
					return a.Unmap().String()
				}
			}
		}
		if a, err := netip.ParseAddr(strings.TrimSpace(r.Header.Get("X-Real-IP"))); err == nil {
			return a.Unmap().String()
		}
	}
	return peer.String()
}

// Refresh keeps Cloudflare's ranges current from cloudflare.com/ips-v4 and ips-v6, once at start and
// then daily. A failed or odd-looking answer keeps the list we have.
func Refresh(ctx context.Context, client *http.Client) {
	fetch := func() { refreshOnce(ctx, client) }
	fetch()
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			fetch()
		}
	}
}

// refreshOnce fetches the lists once and keeps them if they look right.
func refreshOnce(ctx context.Context, client *http.Client) {
	{
		var got []string
		for _, u := range []string{"https://www.cloudflare.com/ips-v4", "https://www.cloudflare.com/ips-v6"} {
			req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
			res, err := client.Do(req)
			if err != nil {
				return
			}
			sc := bufio.NewScanner(res.Body)
			for sc.Scan() {
				if l := strings.TrimSpace(sc.Text()); l != "" {
					got = append(got, l)
				}
			}
			res.Body.Close()
			if res.StatusCode != 200 {
				return
			}
		}
		p := prefixes(got)
		if len(p) < 10 { // Cloudflare publishes ~22 ranges; fewer means something's wrong
			return
		}
		mu.Lock()
		cfg.cf = p
		mu.Unlock()
		slog.Info("trusted proxies: Cloudflare ranges refreshed", "ranges", len(p))
	}
}
