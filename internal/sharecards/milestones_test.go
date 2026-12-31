package sharecards

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMilestones(t *testing.T) {
	ctx := context.Background()
	clock := today
	// 40 visitors a day for 30 days: 1,200 so far, so 100, 500 and 1,000 are old news
	w := newWorld(t, 30, func(d time.Time) float64 {
		if d.After(today.AddDate(0, 0, -1)) {
			return 2000
		}
		return 40
	})
	w.Service.Now = func() time.Time { return clock }
	w.sales = func(d time.Time) float64 {
		if d.After(today.AddDate(0, 0, 1)) {
			return 0
		}
		return 1000
	}
	w.BaseURL = "https://app.example"
	w.LookForMilestones(ctx)
	if l := w.Milestones(ctx, 1); len(l) != 0 {
		t.Fatalf("the first look announced old news: %+v", l)
	}
	kept := func() (n int) {
		w.db.QueryRow(`SELECT count(*) FROM share_milestones WHERE metric = 'visitors'`).Scan(&n)
		return
	}
	if kept() != 3 {
		t.Errorf("%d visitors milestones kept, want 3", kept())
	}

	// the same day again finds nothing; the next night finds what today brought: 1,200 + 2,000 passes none
	// but 5,000 comes two days on
	for i := 0; i < 4; i++ {
		w.LookForMilestones(ctx)
	}
	w.perDay = func(d time.Time) float64 { return 400 }
	clock = today.AddDate(0, 0, 1)
	w.LookForMilestones(ctx)
	l := w.Milestones(ctx, 1)
	var got string
	for _, m := range l {
		if m.Metric == "visitors" {
			got = m.Text
		}
	}
	if got != "You just passed 10,000 visitors" {
		t.Fatalf("after a big day: %+v", l)
	}
	n := 0
	for _, m := range l {
		if m.Metric == "visitors" {
			n++
		}
	}
	if n != 1 {
		t.Errorf("5,000 and 10,000 passed in one night and %d were announced, want the bigger only", n)
	}

	// once only
	before := len(l)
	w.LookForMilestones(ctx)
	clock = today.AddDate(0, 0, 2)
	w.LookForMilestones(ctx)
	if l := w.Milestones(ctx, 1); len(l) != before {
		t.Errorf("announced again: %+v", l)
	}

	// the email: this week's card, and the round number; money never
	button, line, at := w.Week(ctx, 1)
	if button != "https://app.example/p/1/web?card=weekly" || !strings.HasPrefix(line, "You just passed 10,000 visitors") || at != "https://app.example/p/1/web?card=milestone&metric=visitors" {
		t.Errorf("email: %q %q %q", button, line, at)
	}
	w.db.Exec(`INSERT INTO share_milestones (project_id, metric, value, currency, found_at) VALUES (1, 'revenue', 1000000, 'NGN', ?)`, clock.AddDate(0, 0, 1).UTC().Format(time.RFC3339))
	if _, line, _ := w.Week(ctx, 1); strings.Contains(line, "₦") {
		t.Errorf("an amount went into an email: %q", line)
	}

	// put away, with the smaller ones
	if err := w.closeMilestone(ctx, 1, "visitors", 10000); err != nil {
		t.Fatal(err)
	}
	for _, m := range w.Milestones(ctx, 1) {
		if m.Metric == "visitors" {
			t.Errorf("still asks after it was put away: %+v", m)
		}
	}
	// seven days, then silence
	clock = clock.AddDate(0, 0, 9)
	if l := w.Milestones(ctx, 1); len(l) != 0 {
		t.Errorf("still asks after a week: %+v", l)
	}
	// turned off for the site
	w.db.Exec(`UPDATE projects SET settings = json_set(settings, '$.share_cards_off', 1)`)
	if b, _, _ := w.Week(ctx, 1); b != "" {
		t.Errorf("cards are off and the email has a button: %q", b)
	}
}

// a new site's first hundred on its first day is news, not history
func TestFirstDayIsNews(t *testing.T) {
	w := newWorld(t, 1, flat(150))
	w.LookForMilestones(context.Background())
	l := w.Milestones(context.Background(), 1)
	if len(l) != 1 || l[0].Text != "You just passed 100 visitors" {
		t.Errorf("%+v", l)
	}
}

func TestSignupsAreCountedByCard(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, 30, flat(40))
	s, err := w.Build(ctx, 1, Ask{Type: "weekly"})
	if err != nil {
		t.Fatal(err)
	}
	c, err := w.save(ctx, 1, 0, "Claude", s, Options{Look: "studio", Size: "wide", Theme: "light", Mode: Exact, Link: true})
	if err != nil {
		t.Fatal(err)
	}
	w.SignedUp(ctx, c.Code)
	w.SignedUp(ctx, strings.ToLower(c.Code))
	w.SignedUp(ctx, "ZZZZZZZZZ") // no such card
	w.SignedUp(ctx, "'; DROP")
	var rows, n int
	w.db.QueryRow(`SELECT count(*), sum(n) FROM share_signups`).Scan(&rows, &n)
	if rows != 1 || n != 2 {
		t.Errorf("%d rows, %d sign-ups", rows, n)
	}
	rec := httptest.NewRecorder()
	w.Report(rec, httptest.NewRequest("GET", "/api/staff/cards", nil))
	var rep struct {
		Cards   int `json:"cards_30d"`
		Sites   int `json:"sites_30d"`
		Signups int `json:"signups_30d"`
		ByCard  []struct {
			Code, Site string
			Signups    int
		} `json:"by_card"`
	}
	json.Unmarshal(rec.Body.Bytes(), &rep)
	if rep.Cards != 1 || rep.Sites != 1 || rep.Signups != 2 || len(rep.ByCard) != 1 || rep.ByCard[0].Code != c.Code || rep.ByCard[0].Signups != 2 {
		t.Errorf("the report: %s", rec.Body)
	}
	c, _ = scan(w.db.QueryRow(`SELECT `+cardCols+` FROM share_cards WHERE code = ?`, c.Code))
	if c.App != "Claude" {
		t.Errorf("made by %q", c.App)
	}
}
