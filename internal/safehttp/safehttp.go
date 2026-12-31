// Package safehttp is the one outbound HTTP client for every URL a person types: uptime monitors,
// webhooks, alert channels, SSO discovery and report subscriptions (security PRD 6.4, B5).
//
// The address is checked at connect time, after DNS has resolved it (net.Dialer.Control), so a
// name that resolves to a private address (169.254.169.254.nip.io), a decimal or IPv6 form of it,
// a redirect to it and DNS rebinding are all refused the same way. Redirects are never followed
// blindly: each hop is checked again, up to a limit.
//
// AllowPrivate is set by the server at start: false on the shared instance, true by default when
// self-hosted (an operator may monitor their own internal services). Cloud metadata and other
// link-local addresses are refused either way.
package safehttp

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"syscall"
	"time"
)

// AllowPrivate lets private (RFC 1918, loopback, unique-local) addresses through. Link-local
// addresses, which include cloud metadata at 169.254.169.254, are never allowed.
var AllowPrivate = false

// ErrBlocked says the address is not allowed; its text is shown to people as is.
var ErrBlocked = errors.New("That address points inside a private network, so Clearlook won't connect to it.")

var never = prefixes("169.254.0.0/16", "fe80::/10", "0.0.0.0/8", "224.0.0.0/4", "ff00::/8", "240.0.0.0/4", "255.255.255.255/32")
var private = prefixes("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "::1/128", "fc00::/7",
	"100.64.0.0/10", "192.0.0.0/24", "198.18.0.0/15", "64:ff9b::/96", "64:ff9b:1::/48", "::/96",
	// tunnels that carry an IPv4 address inside (6to4, Teredo), and old site-local addresses
	"2002::/16", "2001::/32", "fec0::/10", "::ffff:0:0:0/96")

func prefixes(s ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(s))
	for i, p := range s {
		out[i] = netip.MustParsePrefix(p)
	}
	return out
}

// Allowed says whether a connection to ip may be made, given AllowPrivate.
func Allowed(ip netip.Addr) bool { return allowed(ip, AllowPrivate) }

func allowed(ip netip.Addr, allowPrivate bool) bool {
	// a zone (fe80::1%eth0) makes every range check below say no, so it goes first
	ip = ip.WithZone("").Unmap()
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	for _, p := range never {
		if p.Contains(ip) {
			return false
		}
	}
	if allowPrivate {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() {
		return false
	}
	for _, p := range private {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

// Dialer refuses blocked addresses after DNS resolution, just before connecting.
func Dialer(timeout time.Duration) *net.Dialer {
	return dialer(timeout, AllowPrivate)
}

func dialer(timeout time.Duration, allowPrivate bool) *net.Dialer {
	return &net.Dialer{Timeout: timeout, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return ErrBlocked
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || !allowed(ip, allowPrivate) {
			return ErrBlocked
		}
		return nil
	}}
}

// Options shape a client. The zero value gives 10 second timeouts and 3 redirects.
type Options struct {
	Timeout      time.Duration // whole request; default 10s
	MaxRedirects int           // default 3; -1 follows none
	// WebPorts limits URLs to ports 80, 443 and 8000–9999 (webhooks, alert channels)
	WebPorts         bool
	DisableKeepAlive bool
	// PublicOnly refuses private addresses even where AllowPrivate lets them through, and any port
	// but 80 and 443: for addresses a stranger typed (Diagnosis PRD, SSRF)
	PublicOnly bool
}

// Transport is a transport whose every connection goes through the guarded dialer and no proxy.
func Transport(o Options) *http.Transport {
	t := o.Timeout
	if t <= 0 {
		t = 10 * time.Second
	}
	headers := int64(256 << 10)
	if o.PublicOnly {
		headers = 64 << 10
	}
	return &http.Transport{
		DialContext:           dialer(t, AllowPrivate && !o.PublicOnly).DialContext,
		Proxy:                 nil,
		TLSHandshakeTimeout:   t,
		ResponseHeaderTimeout: t,
		DisableKeepAlives:     o.DisableKeepAlive,
		MaxIdleConns:          20,
		// Go allows 10 MB of headers, which unpack to far more in memory
		MaxResponseHeaderBytes: headers,
		IdleConnTimeout:        30 * time.Second,
	}
}

// Client is an http.Client that checks every hop: scheme, port (with WebPorts) and, at connect
// time, the address.
func Client(o Options) *http.Client {
	t := o.Timeout
	if t <= 0 {
		t = 10 * time.Second
	}
	max := o.MaxRedirects
	if max == 0 {
		max = 3
	}
	return &http.Client{
		Timeout:   t,
		Transport: &guard{base: Transport(o), webPorts: o.WebPorts, publicOnly: o.PublicOnly},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if max < 0 || len(via) > max {
				return http.ErrUseLastResponse
			}
			return CheckURL(req.URL, o.WebPorts)
		},
	}
}

// guard checks the URL of every request before it is sent (the dialer checks the address).
type guard struct {
	base       http.RoundTripper
	webPorts   bool
	publicOnly bool
}

func (g *guard) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := CheckURL(r.URL, g.webPorts); err != nil {
		return nil, err
	}
	if p := r.URL.Port(); g.publicOnly && p != "" && p != "80" && p != "443" {
		return nil, errors.New("We can only check websites on the usual ports, 80 and 443.")
	}
	return g.base.RoundTrip(r)
}

// CheckURL refuses anything but http(s), credentials in the URL, and (with webPorts) unusual ports.
// It is the early, friendly check; the dialer is the one that cannot be talked around.
func CheckURL(u *url.URL, webPorts bool) error {
	if u == nil || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("Only http and https addresses work here.")
	}
	if u.User != nil {
		return errors.New("Take the name and password out of the address; add them as a header instead.")
	}
	if u.Hostname() == "" {
		return errors.New("That address has no host.")
	}
	if webPorts {
		if p := u.Port(); p != "" && p != "80" && p != "443" {
			n, err := strconv.Atoi(p)
			if err != nil || n < 8000 || n > 9999 {
				return errors.New("Use port 80, 443 or one from 8000 to 9999.")
			}
		}
	}
	return nil
}

// Blocked says whether err came from the address guard, wherever it was wrapped.
func Blocked(err error) bool { return errors.Is(err, ErrBlocked) }

// DialContext dials through the guard (TCP monitors).
func DialContext(ctx context.Context, network, address string, timeout time.Duration) (net.Conn, error) {
	return Dialer(timeout).DialContext(ctx, network, address)
}
