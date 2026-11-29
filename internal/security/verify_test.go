package security

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func fakeDNS(records map[string]map[string][]string) []Resolver {
	var rs []Resolver
	for _, name := range []string{"system", "1.1.1.1", "9.9.9.9"} {
		n := name
		rs = append(rs, Resolver{Name: n, Lookup: func(_ context.Context, q string) ([]string, error) { return records[n][q], nil }})
	}
	return rs
}

func TestProveDNS(t *testing.T) {
	tok := "abc"
	all := map[string][]string{"_platform-verification.example.com": {"platform-verification=abc"}}
	c := &Checker{Resolvers: fakeDNS(map[string]map[string][]string{"system": all, "1.1.1.1": all, "9.9.9.9": all})}
	if p := c.proveDNS(context.Background(), "example.com", tok); !p.OK || p.Domain != "example.com" || !strings.Contains(p.Evidence, "9.9.9.9") {
		t.Fatalf("all agree: %+v", p)
	}
	// one resolver disagrees (a spoofed or slow answer): not verified, and it says which
	c.Resolvers = fakeDNS(map[string]map[string][]string{"system": all, "1.1.1.1": all})
	if p := c.proveDNS(context.Background(), "example.com", tok); p.OK || !strings.Contains(p.Problem, "9.9.9.9") {
		t.Fatalf("partial: %+v", p)
	}
	apex := map[string][]string{"example.com": {"v=spf1 -all", "platform-verification=wrong"}}
	c.Resolvers = fakeDNS(map[string]map[string][]string{"system": apex, "1.1.1.1": apex, "9.9.9.9": apex})
	if p := c.proveDNS(context.Background(), "example.com", tok); p.OK || !strings.Contains(p.Problem, "could not find") {
		t.Fatalf("wrong token: %+v", p)
	}
}

func TestMetaToken(t *testing.T) {
	for page, want := range map[string]string{
		`<html><head><meta charset="utf-8"><meta name="platform-verification" content="tok1"></head><body></body>`: "tok1",
		`<head><META content=" tok2 " NAME="Platform-Verification"/></head>`:                                       "tok2",
		`<head></head><body><meta name="platform-verification" content="late"></body>`:                             "",
		`<html><body><meta name="platform-verification" content="body"></body>`:                                    "",
	} {
		if got := metaToken(page); got != want {
			t.Errorf("%s: got %q want %q", page, got, want)
		}
	}
}

// a TLS test server the checker trusts, at 127.0.0.1:<port>
func tlsSite(t *testing.T, h http.HandlerFunc) *Checker {
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	return &Checker{AllowLocal: true, TLS: &tls.Config{RootCAs: pool}, Port: ":" + u.Port(), Resolvers: fakeDNS(nil)}
}

func TestProveFileAndMeta(t *testing.T) {
	c := tlsSite(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case wellKnownPath:
			w.Write([]byte("tok\nanything else\n"))
		case "/":
			w.Write([]byte(`<html><head><meta name="platform-verification" content="tok"></head></html>`))
		case "/away":
			http.Redirect(w, r, "https://evil.example/x", 302)
		}
	})
	ctx := context.Background()
	if p := c.proveFile(ctx, "127.0.0.1", "tok"); !p.OK || p.Domain != "127.0.0.1" {
		t.Fatalf("file: %+v", p)
	}
	if p := c.proveFile(ctx, "127.0.0.1", "other"); p.OK || !strings.Contains(p.Problem, "first line") {
		t.Fatalf("file, wrong token: %+v", p)
	}
	if p := c.proveMeta(ctx, "127.0.0.1", "tok"); !p.OK {
		t.Fatalf("meta: %+v", p)
	}
	if _, _, err := c.fetch(ctx, "127.0.0.1", "/away", 100); err == nil || !strings.Contains(err.Error(), "another site") {
		t.Fatalf("redirect to another host followed: %v", err)
	}
	// with no method, DNS fails here, then the file works
	if p := c.Prove(ctx, "127.0.0.1", "tok", ""); !p.OK || p.Method != "file" {
		t.Fatalf("prove: %+v", p)
	}
}

func TestVerificationFlow(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	os.MkdirAll(filepath.Join(dir, "x"), 0o755)
	db := meta.DB()
	db.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme'), (2, 'Other', 'other')`)
	db.Exec(`INSERT INTO projects (id, organisation_id, name, settings) VALUES (1, 1, 'Shop', '{"site_url":"https://shop.example.com"}'), (2, 2, 'Copy', '{"site_url":"https://shop.example.com"}')`)

	records := map[string][]string{}
	shared := map[string]map[string][]string{"system": records, "1.1.1.1": records, "9.9.9.9": records}
	offline := roundTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("offline") })
	s := &Service{DB: db, Checker: &Checker{Resolvers: fakeDNS(shared), Transport: offline}, pause: 1}
	var notices []string
	s.Notice = func(_ context.Context, pid int64, key, sev, title, _ string) {
		notices = append(notices, sev+":"+title)
	}
	mux := http.NewServeMux()
	s.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	call := func(method, path, body string) map[string]any {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		var out map[string]any
		json.Unmarshal(w.Body.Bytes(), &out)
		return out
	}

	v := call("GET", "/api/projects/1/security/verification", "")
	txt, _ := v["txt"].(map[string]any)
	if v["base"] != "example.com" || txt["name"] != "example.com" || !strings.HasPrefix(txt["value"].(string), "clearlook-verification=") || len(v["token"].(string)) != 52 {
		t.Fatalf("instructions: %v", v)
	}
	if out := call("POST", "/api/projects/1/security/verification/check", `{"method":"dns"}`); out["verified"] != false || !strings.Contains(out["problem"].(string), "5 minutes") {
		t.Fatalf("before the record: %v", out)
	}

	records["example.com"] = []string{txt["value"].(string)}
	s.last = nil // the 10-second limit
	if out := call("POST", "/api/projects/1/security/verification/check", `{}`); out["verified"] != true || out["domain"] != "example.com" {
		t.Fatalf("after the record: %v", out)
	}
	if d, m, ok := s.Covering(ctx, 1, "shop.example.com"); !ok || d != "example.com" || m != "dns" {
		t.Fatalf("DNS proof does not cover the subdomain: %s %s %v", d, m, ok)
	}
	// another organisation pasting the same site proves nothing: its token differs
	if _, _, ok := s.Covering(ctx, 2, "shop.example.com"); ok {
		t.Fatal("verification leaked to another organisation")
	}
	v2 := call("GET", "/api/projects/2/security/verification", "")
	if v2["token"] == v["token"] || v2["verified"] != nil {
		t.Fatalf("organisation 2: %v", v2)
	}
	if v := call("GET", "/api/projects/1/security/verification", ""); v["verified"] == nil {
		t.Fatalf("verified not shown: %v", v)
	}

	// a file proof covers only its own host
	db.Exec(`INSERT INTO verified_domains (organisation_id, domain, token, method, state, created_at) VALUES (2, 'shop.example.com', 'x', 'file', 'verified', ?)`, stamp(time.Now()))
	if _, _, ok := s.Covering(ctx, 2, "www.shop.example.com"); ok {
		t.Fatal("a file proof covered another host")
	}

	// three failed daily re-checks lapse it and alert; finding it again resolves the alert
	delete(records, "example.com")
	for i := 0; i < lapseAfter; i++ {
		db.Exec(`UPDATE verified_domains SET last_check_at = '2000-01-01T00:00:00Z' WHERE organisation_id = 1`)
		s.verifyDue(ctx)
	}
	if _, _, ok := s.Covering(ctx, 1, "shop.example.com"); ok {
		t.Fatal("not lapsed after 3 failures")
	}
	if len(notices) == 0 || !strings.HasPrefix(notices[len(notices)-1], "warning:") {
		t.Fatalf("no lapse alert: %v", notices)
	}
	records["example.com"] = []string{txt["value"].(string)}
	s.last = nil
	call("POST", "/api/projects/1/security/verification/check", `{}`)
	if !strings.HasPrefix(notices[len(notices)-1], "info:") {
		t.Fatalf("lapse alert not resolved: %v", notices)
	}
}

func TestLockedUntilVerified(t *testing.T) {
	c := tlsSite(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("<html></html>")) })
	// Check only reaches 127.0.0.1 on 443, which the test server is not; the gate is what matters
	r := c.Check(context.Background(), "https://127.0.0.1", Options{})
	for _, f := range r.Findings {
		if f.Area == "email" || f.Area == "dns" {
			t.Fatalf("a verified check ran unverified: %+v", f)
		}
	}
	if r.Error == "" && len(r.Locked) != len(LockedChecks) {
		t.Fatalf("locked list missing: %+v", r)
	}
}
