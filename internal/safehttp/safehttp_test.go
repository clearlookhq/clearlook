package safehttp

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

func TestAddresses(t *testing.T) {
	cases := []struct {
		ip            string
		shared, owned bool // allowed on the shared instance, allowed when self-hosted
	}{
		{"8.8.8.8", true, true},
		{"2606:4700:4700::1111", true, true},
		{"169.254.169.254", false, false}, // cloud metadata
		{"::ffff:169.254.169.254", false, false},
		{"fe80::1", false, false},
		{"0.0.0.0", false, false},
		{"::", false, false},
		{"224.0.0.1", false, false},
		{"127.0.0.1", false, true},
		{"::1", false, true},
		{"::ffff:127.0.0.1", false, true},
		{"10.1.2.3", false, true},
		{"172.16.0.9", false, true},
		{"192.168.1.1", false, true},
		{"100.64.0.1", false, true}, // CGNAT
		{"fd00::1", false, true},
		{"fec0::1", false, true},
		{"::7f00:1", false, true},             // an old way to write 127.0.0.1
		{"64:ff9b::a9fe:a9fe", false, true},   // NAT64 to cloud metadata
		{"64:ff9b:1::7f00:1", false, true},    // local NAT64
		{"2002:7f00:1::", false, true},        // 6to4 round 127.0.0.1
		{"2001:0:a00:1::", false, true},       // Teredo
		{"::ffff:0:7f00:1", false, true},      // SIIT
		{"64:ff9b::a9fe:a9fe%1", false, true}, // a zone hides nothing
		{"fe80::1%en0", false, false},
		{"::1%lo0", false, true},
		{"2001:4860:4860::8888", true, true}, // not Teredo
	}
	for _, c := range cases {
		ip := netip.MustParseAddr(c.ip)
		if got := allowed(ip, false); got != c.shared {
			t.Errorf("shared %s: got %v", c.ip, got)
		}
		if got := allowed(ip, true); got != c.owned {
			t.Errorf("self-hosted %s: got %v", c.ip, got)
		}
	}
}

// The real bypasses: names that resolve to blocked addresses, other spellings of 127.0.0.1, and
// a public page that redirects inward. All are stopped at connect time.
func TestBypasses(t *testing.T) {
	inside := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("secret")) }))
	defer inside.Close()
	_, port, _ := net.SplitHostPort(inside.Listener.Addr().String())

	c := Client(Options{Timeout: 3 * time.Second})
	for _, u := range []string{
		inside.URL,                  // 127.0.0.1
		"http://localhost:" + port,  // a name for it
		"http://2130706433:" + port, // decimal 127.0.0.1
		"http://0x7f000001:" + port, // hex
		"http://[::ffff:127.0.0.1]:" + port,
		"http://127.1:" + port,
	} {
		res, err := c.Get(u)
		if err == nil {
			res.Body.Close()
			t.Errorf("%s reached a private address", u)
		}
	}
	// a redirect to the inside server: the first hop would need to be public, so check the guard
	// on the hop directly
	if err := CheckURL(mustURL("file:///etc/passwd"), false); err == nil {
		t.Error("file scheme allowed")
	}
	if err := CheckURL(mustURL("http://user:pw@example.com"), false); err == nil {
		t.Error("credentials allowed")
	}
	if err := CheckURL(mustURL("http://example.com:22"), true); err == nil {
		t.Error("port 22 allowed for webhooks")
	}
	if err := CheckURL(mustURL("https://example.com:8443"), true); err != nil {
		t.Error("port 8443 refused")
	}
}

func TestRedirectInwardRefused(t *testing.T) {
	AllowPrivate = true // the test server is on loopback; let the first hop through
	defer func() { AllowPrivate = false }()
	out := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
	}))
	defer out.Close()
	res, err := Client(Options{Timeout: 3 * time.Second}).Get(out.URL)
	if err == nil {
		res.Body.Close()
		t.Fatal("redirect to cloud metadata was followed")
	}
	if !Blocked(err) {
		t.Fatalf("want the guard's error, got %v", err)
	}
}

func TestDialTCP(t *testing.T) {
	if _, err := DialContext(context.Background(), "tcp", "127.0.0.1:1", time.Second); !Blocked(err) {
		t.Fatalf("loopback TCP dial: %v", err)
	}
}

func mustURL(s string) *url.URL { u, _ := url.Parse(s); return u }
