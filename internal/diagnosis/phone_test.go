package diagnosis

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// Google takes its time with each page, so the three are asked at once and nothing waits in line
func TestPhoneTestsRunTogether(t *testing.T) {
	const each = 400 * time.Millisecond
	google := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(each)
		w.Write([]byte(`{"lighthouseResult":{"audits":{"largest-contentful-paint":{"numericValue":2100},"total-byte-weight":{"numericValue":900000}}}}`))
	}))
	defer google.Close()
	p, _, _ := newPublic(t)
	s := p.Check
	s.PageSpeedKey, s.PageSpeedURL = "k", google.URL
	in := &Input{Now: time.Now(), Origin: "https://shop.dev", Host: "shop.dev", Lab: map[string]*Lab{}}
	x := &phoneTests{s: s, ctx: context.Background(), in: in, sc: scope{outside: true}}
	began := time.Now()
	for _, path := range []string{"/", "/a", "/b"} {
		x.start(path)
	}
	if d := time.Since(began); d > each/2 {
		t.Errorf("asking held everything else up for %s", d)
	}
	x.wait()
	if d := time.Since(began); d > 2*each {
		t.Errorf("three tests took %s, one after another", d)
	}
	if len(in.Lab) != 3 || in.Lab["/"].LCP != 2100 {
		t.Errorf("%+v", in.Lab)
	}
}
