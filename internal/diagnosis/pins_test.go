package diagnosis

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// what Lighthouse answered for timothymaarv.me on 13 December 2026, cut to the parts we use
const lighthouse = `{"lighthouseResult":{"fullPageScreenshot":{"screenshot":{"data":"data:image/webp;base64,AAAA","width":412,"height":5247}},"audits":{
"largest-contentful-paint":{"numericValue":2100},
"layout-shifts":{"details":{"items":[{"node":{"type":"node","boundingRect":{"top":374,"left":38,"width":336,"height":48},"nodeLabel":"You can reach me at @timothymaarv on x or reach me"}}]}},
"dom-size-insight":{"details":{"items":[{"node":{"type":"node","boundingRect":{"top":521,"left":32,"width":348,"height":4528},"nodeLabel":"CONSTRUCTING\n01\nCONSTRUCTING\n02\nCONSTRUCTING\n03\nCO…"}},{"node":{"boundingRect":{"top":0,"left":0,"width":412,"height":5247},"nodeLabel":"html constructing 01"}},{"node":{"boundingRect":{"top":405,"left":279,"width":7,"height":7},"nodeLabel":"span.copy-email__icon > span"}}]}},
"target-size":{"details":{"items":[{"node":{"boundingRect":{"top":900,"left":10,"width":60,"height":20},"nodeLabel":"Shop Men"}},{"node":{"boundingRect":{"top":2000,"left":10,"width":60,"height":20},"nodeLabel":"Shop Men"}},{"node":{"boundingRect":{"top":900,"left":-900,"width":60,"height":20},"nodeLabel":"Far away"}}]}}}}}`

func TestMarksOnThePicture(t *testing.T) {
	s, _, _ := newService(t)
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, lighthouse) }))
	defer g.Close()
	s.PageSpeedKey, s.PageSpeedURL = "k", g.URL
	lab, _, err := s.pagespeed(context.Background(), "https://x.example/")
	if err != nil || lab.Tall != 12.735 || len(lab.Places) != 4 {
		t.Fatalf("%+v %v", lab, err)
	}
	for q, want := range map[string]float64{
		"constructing 01": 9.9, // its list, not the whole page
		"Constructing 03": 9.9,
		"You can reach me at @timothymaarv on x or reach me at hello@example.com": 7.1,
		"Shop Men": -1, // in two places: which one?
		"Far away": -1, // not on the picture
		"01":       -1,
		"not here": -1,
	} {
		p, ok := where(q, lab.Places)
		if ok != (want >= 0) || ok && p.Y != want {
			t.Errorf("%q: %+v %v, want %v", q, p, ok, want)
		}
	}
	d := &diag{in: &Input{Lab: map[string]*Lab{"/": lab}}, r: &Report{Issues: []Issue{
		{ID: "W1", Pages: []string{"/"}, Quotes: []string{"constructing 01", "constructing 02"}},
		{ID: "W2", Pages: []string{"/about"}, Quotes: []string{"constructing 01"}},
		{ID: "W3", Pages: []string{"/"}, Quotes: []string{"not here"}},
	}}}
	d.mark()
	if m := d.r.Issues[0].Marks; m == nil || len(m.Boxes) != 1 || m.Boxes[0].W != 84.5 {
		t.Errorf("%+v", m)
	}
	if d.r.Issues[1].Marks != nil || d.r.Issues[2].Marks != nil {
		t.Error("a mark without a place")
	}
}
