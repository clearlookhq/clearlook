package clientip

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func req(remote string, h map[string]string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = remote
	for k, v := range h {
		r.Header.Set(k, v)
	}
	return r
}

func TestDefaultTrustsNobody(t *testing.T) {
	Trust("")
	for _, h := range []map[string]string{{"X-Forwarded-For": "1.2.3.4"}, {"X-Real-IP": "1.2.3.4"}, {"CF-Connecting-IP": "1.2.3.4"}} {
		if got := Of(req("127.0.0.1:1", h)); got != "127.0.0.1" {
			t.Errorf("default believed %v: %s", h, got)
		}
		if got := Of(req("203.0.113.9:1", h)); got != "203.0.113.9" {
			t.Errorf("default believed %v from outside: %s", h, got)
		}
	}
}

func TestCloudflare(t *testing.T) {
	Trust("cloudflare")
	defer Trust("")
	if got := Of(req("172.68.1.1:443", map[string]string{"CF-Connecting-IP": "198.51.100.8", "X-Forwarded-For": "6.6.6.6"})); got != "198.51.100.8" {
		t.Errorf("from Cloudflare: %s", got)
	}
	// from Cloudflare, X-Forwarded-For alone is not believed
	if got := Of(req("172.68.1.1:443", map[string]string{"X-Forwarded-For": "6.6.6.6"})); got != "172.68.1.1" {
		t.Errorf("Cloudflare XFF believed: %s", got)
	}
	// not from Cloudflare: the header is someone's guess
	if got := Of(req("203.0.113.9:1", map[string]string{"CF-Connecting-IP": "198.51.100.8"})); got != "203.0.113.9" {
		t.Errorf("forged CF-Connecting-IP believed: %s", got)
	}
}

func TestOwnProxy(t *testing.T) {
	Trust("127.0.0.1, 10.0.0.0/8")
	defer Trust("")
	if got := Of(req("127.0.0.1:1", map[string]string{"X-Forwarded-For": "6.6.6.6, 198.51.100.7, 10.0.0.2"})); got != "198.51.100.7" {
		t.Errorf("behind own proxies: %s", got)
	}
	if got := Of(req("203.0.113.9:1", map[string]string{"X-Forwarded-For": "1.2.3.4"})); got != "203.0.113.9" {
		t.Errorf("forged XFF believed: %s", got)
	}
}

func TestRefresh(t *testing.T) {
	Trust("cloudflare")
	defer Trust("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "v4") {
			w.Write([]byte(strings.Repeat("", 0) + "203.0.113.0/24\n" + strings.Join(builtInCloudflare[:14], "\n")))
		} else {
			w.Write([]byte(strings.Join(builtInCloudflare[15:], "\n")))
		}
	}))
	defer srv.Close()
	c := srv.Client()
	c.Transport = rewrite{srv.URL, c.Transport}
	refreshOnce(context.Background(), c)
	if got := Of(req("203.0.113.5:1", map[string]string{"CF-Connecting-IP": "198.51.100.9"})); got != "198.51.100.9" {
		t.Errorf("a range added by Cloudflare wasn't picked up: %s", got)
	}
}

type rewrite struct {
	to   string
	base http.RoundTripper
}

func (r rewrite) RoundTrip(q *http.Request) (*http.Response, error) {
	n := q.Clone(q.Context())
	n.URL.Scheme, n.URL.Host = "http", strings.TrimPrefix(r.to, "http://")
	return r.base.RoundTrip(n)
}
