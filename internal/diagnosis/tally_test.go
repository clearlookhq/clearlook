package diagnosis

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

const iphone = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148 Safari/604.1"

func askAs(mux http.Handler, path, body, ua, cc string) int {
	r := httptest.NewRequest("POST", path, strings.NewReader(body))
	r.Header.Set("User-Agent", ua)
	r.Header.Set("X-Country", cc)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	return w.Code
}

func TestUses(t *testing.T) {
	p, _, mux := newPublic(t)
	p.Loose = true
	p.Country = func(r *http.Request) string { return r.Header.Get("X-Country") }
	askAs(mux, "/api/check/did", `{"what":"opened","key":"https://www.google.com/search?q=secret"}`, iphone, "NG")
	askAs(mux, "/api/check/did", `{"what":"opened","key":""}`, "Mozilla/5.0 (Macintosh) Safari", "GB")
	askAs(mux, "/api/check/did", `{"what":"opened","key":""}`, "Googlebot/2.1", "US") // a robot
	askAs(mux, "/api/check/did", `{"what":"shared","key":"nonsense"}`, iphone, "NG")  // not a way to share
	askAs(mux, "/api/check/did", `{"what":"asked_country","key":"NG"}`, iphone, "NG") // the page can't say where it is
	askAs(mux, "/api/check/did", `{"what":"shared","key":"whatsapp"}`, iphone, "NG")
	askAs(mux, "/api/check", `{"url":"shop.dev","from":"news.ycombinator.com"}`, iphone, "NG")
	settle(t, p, "shop.dev")
	askAs(mux, "/api/check", `{"url":"shop.dev"}`, iphone, "NG")  // shown the one we have
	askAs(mux, "/api/check", `{"url":"localhost"}`, iphone, "GB") // refused
	u, err := p.Uses(context.Background(), 30)
	if err != nil {
		t.Fatal(err)
	}
	get := func(list, key string) int {
		for _, x := range u.Lists[list] {
			if x.Key == key {
				return x.N
			}
		}
		return 0
	}
	for _, w := range []struct {
		list, key string
		n         int
	}{
		{"opened_country", "NG", 1}, {"opened_country", "GB", 1}, {"opened_country", "US", 0}, {"opened_source", "google.com", 1}, {"opened_source", "direct", 1},
		{"asked_country", "NG", 2}, {"asked_country", "GB", 1}, {"asked_source", "ycombinator.com", 1}, {"asked_device", "phone", 3},
		{"refused", "not_public", 1}, {"answered", "new", 1}, {"answered", "kept", 1}, {"shared", "whatsapp", 1}, {"shared", "nonsense", 0}, {"finished", "page", 1},
	} {
		if got := get(w.list, w.key); got != w.n {
			t.Errorf("%s %s: %d, want %d", w.list, w.key, got, w.n)
		}
	}
	if u.Now["opened"] != 2 || u.Now["asked"] != 3 || u.Now["finished"] != 1 || u.Now["new"] != 1 || u.AllSites != 1 || len(u.Sites) != 1 || u.Sites[0].Host != "shop.dev" || len(u.ByDay) != 30 || u.ByDay[29].Asked != 3 {
		t.Errorf("%+v", u)
	}
	for _, x := range u.Lists["finding"] {
		if x.Name == "" || strings.Contains(x.Name, "{") {
			t.Errorf("finding %s has no plain name: %q", x.Key, x.Name)
		}
	}
	// nothing kept says who asked, or what was checked from where
	var leaks int
	p.DB.QueryRow(`SELECT count(*) FROM public_check_counts WHERE key LIKE '%shop.dev%' OR key LIKE '%secret%' OR key LIKE '%192.0.2%' OR key LIKE '%iPhone%'`).Scan(&leaks)
	if leaks != 0 {
		t.Error("a total names a site or a person")
	}
	// a flood of made-up sources
	for i := 0; i < mostKeys+20; i++ {
		p.count(tick{"opened_source", strings.Repeat("a", i%50+1) + string(rune('a'+i/50)) + ".com"})
	}
	var kinds int
	p.DB.QueryRow(`SELECT count(*) FROM public_check_counts WHERE what = 'opened_source'`).Scan(&kinds)
	if kinds > mostKeys+1 {
		t.Errorf("%d sources in a day", kinds)
	}
}

func TestEveryFindingHasAName(t *testing.T) {
	for id := range en.Issues {
		base, _, _ := strings.Cut(id, "_")
		if n := R.Check(base).Title; n == "" || strings.Contains(n, "{") {
			t.Errorf("%s: %q", id, n)
		}
	}
}

// the first fill reads the reports kept before we counted
func TestCountsFirstFill(t *testing.T) {
	p, x, mux := newPublic(t)
	x.home = spaHome
	p.Loose = true
	askAs(mux, "/api/check", `{"url":"shop.dev"}`, iphone, "")
	settle(t, p, "shop.dev")
	had := tallies(t, p.DB, `'new','state','platform','site_kind','finding'`)
	b, err := os.ReadFile("../migrate/sqlite/0106_public_check_counts.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DB.Exec(`DROP TABLE public_check_counts;` + string(b)); err != nil {
		t.Fatal(err)
	}
	if got := tallies(t, p.DB, `'new','state','platform','site_kind','finding'`); got != had || !strings.Contains(got, "finding") {
		t.Errorf("filled:\n%s\ncounted:\n%s", got, had)
	}
}

func tallies(t *testing.T, db *sql.DB, whats string) string {
	var out string
	if err := db.QueryRow(`SELECT coalesce(group_concat(x, char(10)), '') FROM (SELECT what || ' ' || key || ' ' || n AS x FROM public_check_counts WHERE what IN (` + whats + `) ORDER BY 1)`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}
