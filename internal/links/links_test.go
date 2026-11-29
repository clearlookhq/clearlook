package links

import (
	"net/url"
	"testing"
)

// a click carries the link's own tags so a sale can be traced to this one post
func TestFinalURLNamesThePost(t *testing.T) {
	l := &Link{Slug: "status-nov20", Destination: "https://shop.example/shoes", UTM: map[string]string{"source": "whatsapp", "medium": "status"}}
	u, _ := url.Parse(finalURL(l, nil))
	q := u.Query()
	if q.Get("utm_source") != "whatsapp" || q.Get("utm_campaign") != "status-nov20" || q.Get("utm_content") != "status-nov20" {
		t.Fatalf("tags: %v", q)
	}
	l.Campaign = "black-friday"
	q = func() url.Values { u, _ := url.Parse(finalURL(l, nil)); return u.Query() }()
	if q.Get("utm_campaign") != "black-friday" || q.Get("utm_content") != "status-nov20" {
		t.Fatalf("campaign: %v", q)
	}
	// the destination's own tags win
	l.Destination = "https://shop.example/shoes?utm_campaign=mine&utm_content=hero"
	q = func() url.Values { u, _ := url.Parse(finalURL(l, nil)); return u.Query() }()
	if q.Get("utm_campaign") != "mine" || q.Get("utm_content") != "hero" {
		t.Fatalf("own tags: %v", q)
	}
}
