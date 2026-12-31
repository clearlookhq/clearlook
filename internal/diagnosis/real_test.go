package diagnosis

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Wrong answers found by checking 30 real sites against a browser (12 December 2026). Each stays fixed.

func issueOf(r *Report, id string) *Issue {
	for _, l := range [][]Issue{r.Issues, r.Possible} {
		for i := range l {
			if l[i].ID == id {
				return &l[i]
			}
		}
	}
	return nil
}

// gopaddi.com: React streams finished parts in hidden blocks, so 1,022 words were read as 14
func TestStreamedWordsCount(t *testing.T) {
	p := ReadPage([]byte(`<body><div id="a"></div><div hidden id="S:0"><p>`+strings.Repeat("bread ", 300)+`</p></div><div hidden><p>secret menu</p></div></body>`), http.Header{}, "https://a.dev/")
	if p.Words != 300 {
		t.Error(p.Words)
	}
}

// gopaddi.com: sent on to https://www.gopaddi.com:443/, which is not another site
func TestDefaultPortIsTheSameSite(t *testing.T) {
	for in, want := range map[string]string{"https://a.dev:443/x": "https://a.dev/x", "http://a.dev:80/": "http://a.dev/", "https://a.dev:8443/": "https://a.dev:8443/", "http://a.dev:443/": "http://a.dev:443/"} {
		if got := short(in); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestChooseMainPages(t *testing.T) {
	in := &Input{Visits: &Visits{}, Sitemap: map[string]bool{"/ar": true, "/ar/x": true, "/en/x": true, "/en/about": true, "/de": true, "/zebra": true, "/a/b": true}, Pages: []Looked{{Path: "/", URL: "https://a.dev/en", Page: &Page{
		Links: []string{"/en", "/pricing", "/login", "/brochure.pdf", "/fr", "/about", "/customer/account/"}}}}}
	if got := strings.Join((&Service{}).choose(in), " "); got != "/pricing /about /zebra /a/b /en/x /ar/x" {
		t.Error(got)
	}
}

// linear.app and vercel.com: /homepage naming / is right. A whole site naming / is the fault
func TestCanonicalToHome(t *testing.T) {
	in := site()
	in.Outside, in.Visits, in.Google = true, &Visits{}, &GoogleData{State: "none"}
	extra := page("/homepage", strings.Replace(doc("Ada's Bakery", "", long), "<head>", `<head><link rel="canonical" href="https://shop.example/">`, 1))
	extra.Page.Title = in.Pages[0].Page.Title
	in.Pages = append(in.Pages, extra)
	if i := issueOf(Diagnose(in), "A4"); i != nil {
		t.Error(i.Text)
	}
	for i := range in.Pages[1:] {
		in.Pages[i+1].Page.Canonical = "https://shop.example/"
	}
	if issueOf(Diagnose(in), "A4") == nil && len(in.Pages) > 3 {
		t.Error("every page names the homepage, and nobody said so")
	}
}

// jumia.com.ng: a closed wishlist page is not "your robots.txt keeps search engines out"
func TestClosedPrivatePages(t *testing.T) {
	in := site()
	in.Outside, in.Visits, in.Google = true, &Visits{}, &GoogleData{State: "none"}
	in.Pages = append(in.Pages, page("/customer/wishlist", doc("Wishlist", "", long)))
	in.Robots = ParseRobots(200, "User-agent: *\nDisallow: /customer/")
	if i := issueOf(Diagnose(in), "A1"); i != nil {
		t.Error(i.Title)
	}
	in.Robots = ParseRobots(200, "User-agent: *\nDisallow: /")
	if issueOf(Diagnose(in), "A1") == nil {
		t.Error("a closed site passed")
	}
}

// airbnb.com: a host that turns our Googlebot away checks identities, so our ChatGPT proves nothing
func TestImpostor(t *testing.T) {
	all := func(google bool) []Access {
		return []Access{{Name: "OAI-SearchBot", Purpose: "search", Status: BlockedHost, Away: true}, {Name: "GPTBot", Purpose: "training", Status: BlockedRobots}, {Name: "Googlebot", Purpose: "engine", Status: Unknown, Away: google}}
	}
	a := all(true)
	if impostor(a); a[0].Status != Unknown || a[1].Status != BlockedRobots {
		t.Error(a)
	}
	a = all(false)
	if impostor(a); a[0].Status != BlockedHost {
		t.Error(a)
	}
}

// gymshark.com: the bare name answers "Redirecting..." and moves people on with code
func TestMovedHomepage(t *testing.T) {
	s, x, _ := newService(t)
	stub := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(`<html><head><meta name="robots" content="noindex"></head><body>Redirecting...</body></html>`))
	}))
	defer stub.Close()
	p := &Public{DB: s.DB, Check: s, On: true, ended: func(string) (string, string) { return "127.0.0.1", "" }, room: func() bool { return true }, origin: func(h string) string {
		if strings.HasPrefix(h, "www.") {
			return x.srv.URL
		}
		return stub.URL
	}}
	p.start(context.Background(), "shop.dev", "1.1.1.1", "", false)
	v := settle(t, p, "shop.dev")
	if v.State != "ok" || issueOf(v.Report, "A2") != nil || v.Report.Saw == nil || v.Report.Saw.Pages < 2 {
		t.Fatalf("%+v", v.Report)
	}
}

// bbc.co.uk and vercel.com: our own slow line is not "a picture that doesn't load"
func TestSlowPictureIsNotBroken(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(200 * time.Millisecond) }))
	defer slow.Close()
	s := &Service{Fetch: &Fetcher{Gap: time.Microsecond, Timeout: 30 * time.Millisecond}}
	if i := s.image(context.Background(), slow.URL+"/a.png"); i != nil {
		t.Errorf("%+v", i)
	}
}

// pressing Check again looks again, even at a report made a minute ago
func TestCheckAgain(t *testing.T) {
	p, x, mux := newPublic(t)
	call(mux, "POST", "/api/check", `{"url":"shop.dev"}`)
	settle(t, p, "shop.dev")
	n := x.asked["/"]
	if _, out := call(mux, "POST", "/api/check", `{"url":"shop.dev","again":true}`); out["state"] != "checking" {
		t.Error(out["state"])
	}
	settle(t, p, "shop.dev")
	if x.asked["/"] == n {
		t.Error("nothing was looked at")
	}
}

// timothymaarv.me: opening with and without www is common. It is never the answer, and nothing at
// all when both copies name the same main address
func TestWithAndWithoutWWW(t *testing.T) {
	in := site()
	in.Outside, in.Visits, in.Google = true, &Visits{}, &GoogleData{State: "none"}
	twin := &Fetched{URL: "https://www.shop.example/", Status: 200, Chain: []Hop{{URL: "https://www.shop.example/"}}}
	in.Other, in.Twin = []*Fetched{twin}, &Page{}
	in.Pages[0].Page.Canonical = ""
	r := Diagnose(in)
	i := issueOf(r, "A5")
	if i == nil || i.Confidence != "low" || !strings.Contains(i.Text, "no rush") {
		t.Fatalf("%+v", i)
	}
	if r.Verdict.State != "healthy" || r.Verdict.Cause != "" || strings.Contains(r.Verdict.Text, "www") || r.Verdict.Next == nil || r.Verdict.Next.Kind != "install" {
		t.Errorf("%+v", r.Verdict)
	}
	// each copy naming itself settles nothing
	in.Pages[0].Page.Canonical, in.Twin.Canonical = "https://shop.example/", "https://www.shop.example/"
	if issueOf(Diagnose(in), "A5") == nil {
		t.Error("two copies that each name themselves passed")
	}
	in.Twin.Canonical = "https://shop.example/"
	r = Diagnose(in)
	if issueOf(r, "A5") != nil {
		t.Error("settled by the canonical, and still raised")
	}
	for _, c := range r.Checks {
		if c.ID == "A5" && c.Status != "pass" {
			t.Errorf("%+v", c)
		}
	}
}
