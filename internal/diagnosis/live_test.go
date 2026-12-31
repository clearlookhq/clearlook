package diagnosis

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestLive reads real sites (LIVE="a.com b.com") and prints what we would say about each, for checking
// against a browser. Never part of a normal run
func TestLive(t *testing.T) {
	if os.Getenv("LIVE") == "" {
		t.Skip("set LIVE to a list of sites")
	}
	for _, h := range strings.Fields(os.Getenv("LIVE")) {
		t.Run(h, func(t *testing.T) {
			t.Parallel()
			s, _, _ := newService(t)
			s.Fetch, s.Now = &Fetcher{PublicOnly: true}, nil
			ctx, stop := context.WithTimeout(context.Background(), 6*time.Minute)
			defer stop()
			in, err := s.gather(ctx, 0, h, scope{outside: true}, func(string) {})
			if err != nil {
				fmt.Printf("== %s: %v\n", h, err)
				return
			}
			r := Diagnose(in)
			var b strings.Builder
			fmt.Fprintf(&b, "== %s | %s\n", h, r.Verdict.Title)
			if g := r.Goal; g == nil {
				fmt.Fprintf(&b, "   not judged (%d words)\n", in.Pages[0].Page.words())
			} else {
				fmt.Fprintf(&b, "   kind %s sure=%v read=%d %v\n   opens: %s\n", g.Kind, g.Sure, g.Read, g.Because, g.Opening)
				for _, f := range g.First {
					fmt.Fprintf(&b, "   %s: %s %q\n", f.ID, f.Answer, f.Quote)
				}
				for _, i := range g.Of(g.Kind) {
					fmt.Fprintf(&b, "   - %s%s [%s] %s | %s %v\n", i.ID, i.Variant, i.Confidence, i.Title, i.Text, i.Evidence)
				}
			}
			fmt.Print(b.String())
		})
	}
}

func (p *Page) words() int {
	if p == nil {
		return 0
	}
	return p.Words
}
