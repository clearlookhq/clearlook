package demo

import (
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/errors"
)

// The calm sample's maps resolve its errors' columns with the server's own parser: the error a
// release brought points at the line that throws, with that line as its context.
func TestSampleMaps(t *testing.T) {
	want := map[int]string{48213: "pinned.map", 91120: "throw new Error", 30451: "format(new Date(due)"}
	for _, m := range sampleMaps {
		sm, err := errors.ParseSourceMap(m.body())
		if err != nil {
			t.Fatalf("%s: %v", m.file, err)
		}
		for _, p := range m.points {
			o, ok := sm.Lookup(1, p.col)
			if !ok {
				t.Fatalf("%s:1:%d does not resolve", m.file, p.col)
			}
			if o.Source != m.sources[p.source] {
				t.Errorf("%s:1:%d → %s, want %s", m.file, p.col, o.Source, m.sources[p.source])
			}
			if w := want[p.col]; w != "" && !strings.Contains(o.Context, w) {
				t.Errorf("%s:1:%d → line %d %q, want a line with %q", m.file, p.col, o.Line, o.Context, w)
			}
		}
	}
	if got := vlq(-17) + vlq(0) + vlq(1234); got != "jBAktC" {
		t.Errorf("vlq: %s", got)
	}
}
