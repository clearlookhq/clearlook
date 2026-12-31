package shields

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func service(t *testing.T) (*Service, *http.ServeMux) {
	t.Helper()
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	s := &Service{DB: meta.DB()}
	mux := http.NewServeMux()
	s.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	return s, mux
}

func call(mux *http.ServeMux, method, path, body string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.RemoteAddr = "198.51.100.7:4411"
	mux.ServeHTTP(w, r)
	return w
}

// WA-14: a list of 500 CIDR ranges leaves out a hit inside one and counts it under the rule
func TestFiveHundredRanges(t *testing.T) {
	s, mux := service(t)
	var b strings.Builder
	for i := 0; i < 500; i++ {
		fmt.Fprintf(&b, "10.%d.%d.0/24\n", i/250, i%250)
	}
	b.WriteString("2001:db8::/32 # the office\n")
	body := fmt.Sprintf(`{"kind":"ip","name":"Office","items":%q}`, b.String())
	if w := call(mux, "POST", "/api/projects/1/shields", body); w.Code != 201 {
		t.Fatalf("create: %d %s", w.Code, w.Body)
	}
	ctx := context.Background()
	if s.Match(ctx, 1, Hit{IP: "10.1.120.9"}) == 0 {
		t.Fatal("an address inside a listed range should be left out")
	}
	if s.Match(ctx, 1, Hit{IP: "2001:db8:1::5"}) == 0 {
		t.Fatal("IPv6 inside the range should be left out")
	}
	if s.Match(ctx, 1, Hit{IP: "10.2.0.1"}) != 0 || s.Match(ctx, 2, Hit{IP: "10.1.120.9"}) != 0 {
		t.Fatal("outside the ranges, or another project, should count")
	}
	w := call(mux, "GET", "/api/projects/1/shields", "")
	if !strings.Contains(w.Body.String(), `"hits_30d":2`) || !strings.Contains(w.Body.String(), `"count":501`) || !strings.Contains(w.Body.String(), `"your_ip":"198.51.100.7"`) {
		t.Fatalf("list: %s", w.Body)
	}
}

func TestCountriesPathsHosts(t *testing.T) {
	s, mux := service(t)
	for _, b := range []string{
		`{"kind":"country","items":"gb, us"}`,
		`{"kind":"path","items":"/admin/*\nstaging"}`,
		`{"kind":"host","items":"https://www.preview.example.com/\n*.vercel.app"}`,
	} {
		if w := call(mux, "POST", "/api/projects/1/shields", b); w.Code != 201 {
			t.Fatalf("create %s: %d %s", b, w.Code, w.Body)
		}
	}
	ctx := context.Background()
	cases := []struct {
		h    Hit
		left bool
	}{
		{Hit{Country: "GB"}, true},
		{Hit{Country: "FR"}, false},
		{Hit{Path: "/admin/users"}, true},
		{Hit{Path: "/staging"}, true},
		{Hit{Path: "/administrator"}, false},
		{Hit{Host: "preview.example.com"}, true},
		{Hit{Host: "my-app-git-main.vercel.app"}, true},
		{Hit{Host: "example.com"}, false},
	}
	for _, c := range cases {
		if got := s.Match(ctx, 1, c.h) != 0; got != c.left {
			t.Errorf("%+v left out = %v, want %v", c.h, got, c.left)
		}
	}
}

func TestBadLinesAreRefused(t *testing.T) {
	_, mux := service(t)
	w := call(mux, "POST", "/api/projects/1/shields", `{"kind":"ip","items":"10.0.0.0/8\nnot-an-ip"}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "not-an-ip") {
		t.Fatalf("a bad line should be named: %d %s", w.Code, w.Body)
	}
	if w := call(mux, "POST", "/api/projects/1/shields", `{"kind":"country","items":"Britain"}`); w.Code != 400 {
		t.Fatalf("a country name is not a code: %d", w.Code)
	}
}

// "team" leaves out the addresses the project's own team signed in from lately, and only those
func TestTeamShield(t *testing.T) {
	ctx := context.Background()
	s, _ := service(t)
	db := s.DB
	for _, q := range []string{
		`INSERT INTO organisations (id, name, slug) VALUES (1, 'Us', 'us'), (2, 'Them', 'them')`,
		`INSERT INTO projects (id, organisation_id, name) VALUES (9, 1, 'Clearlook (internal)')`,
		`INSERT INTO users (id, email, name) VALUES (1, 'me@example.test', 'Me'), (2, 'them@example.test', 'Them')`,
		`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (1, 1, 1), (2, 2, 1)`,
		`INSERT INTO sessions (id, user_id, ip, last_seen_at, expires_at) VALUES (x'01', 1, '203.0.113.7', strftime('%Y-%m-%dT%H:%M:%fZ','now'), '2999-01-01'),
			(x'02', 2, '198.51.100.9', strftime('%Y-%m-%dT%H:%M:%fZ','now'), '2999-01-01'),
			(x'03', 1, '192.0.2.44', '2020-01-01T00:00:00Z', '2999-01-01')`,
		`INSERT INTO shields (project_id, kind, name, items, created_at) VALUES (9, 'team', 'Our team', '', '2026-01-01')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(q, err)
		}
	}
	if s.Match(ctx, 9, Hit{IP: "203.0.113.7"}) == 0 {
		t.Fatal("our own recent address was counted")
	}
	if s.Match(ctx, 9, Hit{IP: "198.51.100.9"}) != 0 {
		t.Fatal("another team's address was left out")
	}
	if s.Match(ctx, 9, Hit{IP: "192.0.2.44"}) != 0 {
		t.Fatal("an address from an old session was left out")
	}
}
