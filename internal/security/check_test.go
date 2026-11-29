package security

import (
	"context"
	"net/http"
	"testing"
)

func ids(fs []Finding) map[string]string {
	m := map[string]string{}
	for _, f := range fs {
		m[f.ID] = f.Severity
	}
	return m
}

func TestHeadersCookiesBanners(t *testing.T) {
	var got []Finding
	add := func(f Finding) { got = append(got, f) }
	h := http.Header{}
	h.Set("Strict-Transport-Security", "max-age=300")
	h.Set("Server", "nginx/1.18.0 (Ubuntu)")
	h.Add("Set-Cookie", "session_id=abc; Path=/")
	h.Add("Set-Cookie", "theme=dark; Path=/; Secure; SameSite=Lax")
	checkHeaders(h, add)
	checkCookies(h, add)
	checkBanners(h, add)
	m := ids(got)
	for id, sev := range map[string]string{"short_hsts": "low", "no_csp": "low", "no_nosniff": "low", "no_frame": "low", "no_referrer": "low",
		"cookie_secure": "medium", "cookie_httponly": "medium", "cookie_samesite": "low", "banner": "low"} {
		if m[id] != sev {
			t.Errorf("%s: got %q want %q", id, m[id], sev)
		}
	}
	got = nil
	good := http.Header{}
	good.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	good.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'self'")
	good.Set("X-Content-Type-Options", "nosniff")
	good.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	good.Set("Server", "cloudflare")
	good.Add("Set-Cookie", "sid=1; Secure; HttpOnly; SameSite=Lax")
	checkHeaders(good, add)
	checkCookies(good, add)
	checkBanners(good, add)
	for _, f := range got {
		if f.Severity != "pass" {
			t.Errorf("good site flagged: %+v", f)
		}
	}
}

func TestGrade(t *testing.T) {
	if s, g := grade([]Finding{{Severity: "pass"}}); s != 100 || g != "A" {
		t.Fatal(s, g)
	}
	if _, g := grade([]Finding{{Severity: "high"}}); g != "C" {
		t.Fatal("one serious problem should not grade above C:", g)
	}
	if _, g := grade([]Finding{{Severity: "medium"}, {Severity: "medium"}, {Severity: "low"}}); g != "B" {
		t.Fatal(g)
	}
}

func TestDNSRecords(t *testing.T) {
	c := &Checker{DoH: func(_ context.Context, name, typ string) (dohAnswer, error) {
		var a dohAnswer
		if typ == "SOA" {
			a.AD = name == "signed.test"
		}
		if typ == "CAA" && name == "signed.test" {
			a.Answer = append(a.Answer, struct {
				Type int    `json:"type"`
				Data string `json:"data"`
			}{257, `0 issue "letsencrypt.org"`})
		}
		return a, nil
	}}
	var got []Finding
	c.checkDNS(context.Background(), "signed.test", func(f Finding) { got = append(got, f) })
	c.checkDNS(context.Background(), "plain.test", func(f Finding) { got = append(got, f) })
	m := ids(got)
	if m["caa_ok"] != "pass" || m["dnssec_ok"] != "pass" || m["no_caa"] != "low" || m["no_dnssec"] != "low" {
		t.Fatalf("%v", m)
	}
}
