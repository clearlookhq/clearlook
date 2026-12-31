package webgoals

import "testing"

// a path goal for any page, however it was saved, is one the funnel can count
func TestAnyPage(t *testing.T) {
	for _, m := range []string{"*", " * ", "/*"} {
		g := Goal{Name: "Visited", Kind: "path", Match: m}
		if f, msg := Check(&g); msg != "" || g.Match != "/*" {
			t.Error(m, f, msg, g.Match)
		}
	}
	if _, msg := Check(&Goal{Kind: "path", Match: "pricing"}); msg == "" {
		t.Error("a path without a slash was let in")
	}
}
