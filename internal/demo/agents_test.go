package demo

import (
	"testing"

	"github.com/clearlookhq/clearlook/internal/ua"
)

// every sample agent is reachable (in-app browsers sit at the end of the list), and reads back as itself
func TestAgents(t *testing.T) {
	g := &gen{r: newRand(1)}
	seen := map[string]int{}
	for i := 0; i < 20000; i++ {
		seen[g.pickAgent().ua]++
	}
	for _, a := range agents {
		if seen[a.ua] == 0 {
			t.Errorf("%s is never picked", a.name)
		}
		if got := ua.Parse(a.ua).Browser; got != a.name {
			t.Errorf("%s reads back as %q", a.name, got)
		}
	}
}
