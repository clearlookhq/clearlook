package sources

import "testing"

func TestName(t *testing.T) {
	for in, want := range map[string]string{"t.co": "X", "www.x.com": "X", "l.instagram.com": "Instagram", "google.com.ng": "Google",
		"gemini.google.com": "Gemini", "ig": "Instagram", "news.ycombinator.com": "Hacker News", "github.com": "GitHub", "Shop.Example": "shop.example", "": ""} {
		if got := Name(in); got != want {
			t.Errorf("%q = %q, want %q", in, got, want)
		}
	}
}
