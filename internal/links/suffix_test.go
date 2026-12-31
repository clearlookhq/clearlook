package links

import (
	"strings"
	"testing"
)

// DL-46: the bare free app domain says who runs it, how to report abuse, and has a security.txt
func TestSuffixHome(t *testing.T) {
	e := appSetup(t)
	e.s.AppDomain = "clrlk.app"
	w := e.visit("clrlk.app", "/")
	if body := w.Body.String(); w.Code != 200 || !strings.Contains(body, `href="/_pl/report"`) || !strings.Contains(body, "abuse@clrlk.app") || strings.ContainsAny(body, "—–") {
		t.Fatalf("home: %d %s", w.Code, body)
	}
	w = e.visit("clrlk.app", "/.well-known/security.txt")
	if body := w.Body.String(); w.Code != 200 || !strings.HasPrefix(body, "Contact: mailto:security@clrlk.app\n") || !strings.Contains(body, "\nExpires: 20") {
		t.Fatalf("security.txt: %d %s", w.Code, body)
	}
	if w = e.visit("clrlk.app", "/_pl/report"); w.Code != 200 || !strings.Contains(w.Body.String(), "Send report") {
		t.Fatalf("report form: %d", w.Code)
	}
	if w = e.visit("clrlk.app", "/anything"); w.Code != 302 || w.Header().Get("Location") != "/" {
		t.Fatalf("other paths: %d %s", w.Code, w.Header().Get("Location"))
	}
}
