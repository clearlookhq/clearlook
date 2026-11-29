package capture

import (
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
)

func TestOriginAllowed(t *testing.T) {
	list := []string{"https://shop.example", "https://*.preview.example", "*.example.org"}
	for origin, want := range map[string]bool{
		"https://shop.example":            true,
		"http://shop.example":             false,
		"https://pr-7.preview.example":    true,
		"http://pr-7.preview.example":     false, // the wildcard names its scheme
		"https://preview.example":         false, // a wildcard never matches the bare domain
		"https://evilpreview.example":     false,
		"http://a.example.org":            true, // no scheme: any
		"https://a.b.example.org:8443":    true,
		"https://example.org.attacker.io": false,
	} {
		if got := OriginAllowed(list, origin); got != want {
			t.Errorf("%s: %v, want %v", origin, got, want)
		}
	}
}

func TestParseIPRule(t *testing.T) {
	for in, inside := range map[string]string{"203.0.113.7": "203.0.113.7", "203.0.113.0/24": "203.0.113.200", "2001:db8::/32": "2001:db8:1::5", "::ffff:198.51.100.1": "198.51.100.1"} {
		p, err := ParseIPRule(in)
		if err != nil {
			t.Fatalf("%s: %v", in, err)
		}
		a, _ := ParseIPRule(inside)
		if !p.Contains(a.Addr()) {
			t.Errorf("%s should contain %s", in, inside)
		}
	}
	if _, err := ParseIPRule("not an ip"); err == nil {
		t.Error("nonsense accepted")
	}
}

func TestGateIPAllowlist(t *testing.T) {
	var refused []string
	h := &Handler{Refused: func(_ int64, o string) { refused = append(refused, o) }}
	p, _ := ParseIPRule("203.0.113.0/24")
	info := &keyInfo{ProjectID: 1, AllowedIPs: []netip.Prefix{p}}
	ok := httptest.NewRequest("POST", "/v1/b", nil)
	ok.RemoteAddr = "203.0.113.9:5000"
	if code, _ := h.gate(ok, info); code != "" {
		t.Fatalf("a listed sender was refused: %s", code)
	}
	no := httptest.NewRequest("POST", "/v1/b", nil)
	no.RemoteAddr = "198.51.100.4:5000"
	if code, _ := h.gate(no, info); code != "ip_not_allowed" {
		t.Fatalf("an unlisted sender got through: %q", code)
	}
	if len(refused) != 1 || strings.Contains(refused[0], "198.51") {
		t.Fatalf("the refusal must be counted without the address: %v", refused)
	}
}
