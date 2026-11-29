package admin

import (
	"net/http"
	"reflect"
	"testing"
)

func TestInstallBlockers(t *testing.T) {
	ours := "https://stats.example.test"
	cases := []struct {
		header, meta string
		want         []string
	}{
		{"", "", nil},
		{"default-src 'self'", "", []string{"script", "connect"}},
		{"default-src 'self'; script-src 'self' https://stats.example.test", "", []string{"connect"}},
		{"script-src *.example.test; connect-src https:", "", nil},
		{"frame-ancestors 'none'", "", nil}, // no script or default rule: nothing blocked
		{"", `<meta http-equiv="Content-Security-Policy" content="script-src 'self'">`, []string{"script"}},
	}
	for _, c := range cases {
		h := http.Header{}
		if c.header != "" {
			h.Set("Content-Security-Policy", c.header)
		}
		if got := cspBlocks(h, c.meta, "https://shop.test/", ours); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q %q: got %v, want %v", c.header, c.meta, got, c.want)
		}
	}
	if consentManager(`<script src="https://consent.cookiebot.com/uc.js"></script>`) != "Cookiebot" || consentManager(`<p>hello</p>`) != "" {
		t.Error("consent manager")
	}
}
