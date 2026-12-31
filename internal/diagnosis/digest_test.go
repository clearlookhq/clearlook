package diagnosis

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestWeek(t *testing.T) {
	ctx := context.Background()
	s, x, _, clock := proving(t)
	s.Check(ctx, 1)
	*clock = at.AddDate(0, 0, 7)
	s.Check(ctx, 1)
	*clock = at.AddDate(0, 0, 8)
	// nothing changed: nothing to say
	if d := s.Week(ctx, 1, clock.AddDate(0, 0, -7)); d != nil {
		t.Fatalf("a quiet week spoke: %+v", d)
	}
	if d := s.Week(ctx, 2, clock.AddDate(0, 0, -7)); d != nil {
		t.Fatal("the sample project gets no email")
	}
	// a noindex arrives: the verdict and the stage are news
	*clock = at.AddDate(0, 0, 9)
	x.set(func() { x.home = doc("Ada's Bakery", `<meta name="robots" content="noindex">`, long) })
	s.Check(ctx, 1)
	d := s.Week(ctx, 1, clock.AddDate(0, 0, -7))
	if d == nil || !strings.Contains(strings.Join(d.Lines, "|"), "Found is now blocked") || d.Next == "" || d.Verdict == "" {
		t.Fatalf("%+v", d)
	}
	t.Logf("%+v", d)
	// fixed, and an alert that was held back on a busy day
	*clock = at.AddDate(0, 0, 10)
	x.set(func() { x.home = doc("Ada's Bakery", "", long) })
	s.Check(ctx, 1)
	s.note(ctx, 1, Event{At: *clock, Kind: "held", Text: "Links to shop.example lost their picture"})
	d = s.Week(ctx, 1, clock.AddDate(0, 0, -7))
	all := strings.Join(d.Lines, "|")
	if !strings.HasPrefix(all, "Fixed: No noindex on your pages.") || !strings.Contains(all, "lost their picture, on 22 December") {
		t.Fatalf("%+v", d)
	}
	// a result arrives
	s.DB.Exec(`UPDATE diagnosis_proofs SET state = 'proven', answered_at = ?, outcome = '{"metric":"search","was":28,"now":88,"low":74,"high":106,"weeks":2,"compared":"x"}'`, clock.Format(time.RFC3339))
	d = s.Week(ctx, 1, clock.AddDate(0, 0, -7))
	if !strings.HasPrefix(d.Lines[0], "Proven: ") || !strings.Contains(d.Lines[0], "between 74 and 106") {
		t.Fatalf("%+v", d)
	}
	t.Logf("%+v", d)
	if strings.ContainsAny(all+d.Lines[0], "—–") {
		t.Fatal("dashes")
	}
}
