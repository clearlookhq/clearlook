package diagnosis

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestBesideOneCompetitor(t *testing.T) {
	asked := 0
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		switch {
		case strings.HasPrefix(r.URL.Path, "/closed.com/robots.txt"):
			w.Write([]byte("User-agent: Clearlook-Check\nDisallow: /"))
		case strings.HasSuffix(r.URL.Path, "/robots.txt"):
			http.NotFound(w, r)
		default:
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte(software("Plans from $9 a month")))
		}
	}))
	defer other.Close()
	s, site, _ := newService(t)
	site.home = software("Read more")
	s.peerAt = func(h string) string { return other.URL + "/" + h }
	p := &Public{DB: s.DB, Check: s, On: true, origin: func(string) string { return site.srv.URL }, ended: func(string) (string, string) { return "mine.com", "" }, room: func() bool { return true }}
	mux := http.NewServeMux()
	p.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h }, nil)

	if code, _ := call(mux, "POST", "/api/check/mine.com/beside", `{"url":"rival.com"}`); code != 409 {
		t.Fatal("compared a site nobody checked", code)
	}
	p.start(context.Background(), "mine.com", "1.1.1.1", "", false)
	if v := settle(t, p, "mine.com"); v.Report == nil || v.Report.Face == nil || v.Report.Face.State != "ok" {
		t.Fatalf("%+v", v)
	}
	for _, c := range []struct {
		url  string
		code int
	}{{"mine.com", 400}, {"www.mine.com/x", 400}, {"127.0.0.1", 400}, {"localhost", 400}, {"", 400}} {
		if code, out := call(mux, "POST", "/api/check/mine.com/beside", `{"url":"`+c.url+`"}`); code != c.code {
			t.Errorf("%q: %d %v", c.url, code, out)
		}
	}
	if asked != 0 {
		t.Fatal("read something for a refused address")
	}
	code, out := call(mux, "POST", "/api/check/mine.com/beside", `{"url":"https://rival.com/pricing"}`)
	them, _ := out["them"].(map[string]any)
	if code != 200 || them["host"] != "rival.com" || them["state"] != "ok" || them["has"].(map[string]any)["price"] != true {
		t.Fatal(code, out)
	}
	was := asked
	if call(mux, "POST", "/api/check/mine.com/beside", `{"url":"rival.com"}`); asked != was {
		t.Error("read the same homepage twice in a week")
	}
	if _, out := call(mux, "POST", "/api/check/mine.com/beside", `{"url":"closed.com"}`); out["them"].(map[string]any)["state"] != "refused" {
		t.Error(out)
	}
	// clearlook.dev sends these from another address, so the browser asks first
	for _, what := range []string{"beside", "said", "private"} {
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest("OPTIONS", "/api/check/mine.com/"+what, nil))
		if rec.Code != 204 || rec.Header().Get("Access-Control-Allow-Origin") != "*" || rec.Header().Get("Access-Control-Allow-Headers") != "Content-Type" {
			t.Errorf("%s: a browser would refuse it (%d)", what, rec.Code)
		}
	}
	last := 0
	for i := range besideHour + 1 {
		last, _ = call(mux, "POST", "/api/check/mine.com/beside", `{"url":"r`+string(rune('a'+i))+`.com"}`)
	}
	if last != 429 {
		t.Error("no limit", last)
	}
}
