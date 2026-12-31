package checkup

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestMuted(t *testing.T) {
	muted := []string{"https://staging.shop.example", "*.vercel.app"}
	for origin, want := range map[string]bool{
		"https://staging.shop.example":  true,
		"https://shop-git-x.vercel.app": true,
		"https://vercel.app":            true,
		"https://shop.example":          false,
		"https://evilvercel.app":        false,
	} {
		if Muted(origin, muted) != want {
			t.Errorf("%s: want %v", origin, want)
		}
	}
}

func TestRefusedOriginEmail(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 26, 14, 30, 0, 0, time.UTC)
	s, box := setup(t, now)
	for i := 0; i < 25; i++ {
		s.Refused(1, "https://shop.example")
		s.Refused(1, "https://pr-12.vercel.app")
	}
	s.DB.Exec(`INSERT INTO tracking_muted (project_id, origin, created_at) VALUES (1, '*.vercel.app', '')`)
	s.health(ctx, 1, "Tandem", "UTC")
	if len(*box) != 2 || !strings.Contains((*box)[0].subject, "refused from https://shop.example") {
		t.Fatalf("emails: %+v", *box)
	}
	// once a day per origin
	s.health(ctx, 1, "Tandem", "UTC")
	if len(*box) != 2 {
		t.Fatalf("sent again: %d", len(*box))
	}
	// a person who turned tracking emails off gets none
	var n int
	s.DB.QueryRow(`SELECT sum(n) FROM tracking_refusals WHERE project_id = 1`).Scan(&n)
	if n != 50 {
		t.Fatalf("counted %d", n)
	}
}

func TestTrackingStopped(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 26, 14, 5, 0, 0, time.UTC)
	s, box := setup(t, now)
	// the last 2 hours: nobody; the week before: 1,000 visitors (about 12 every 2 hours)
	s.Run = func(_ context.Context, _ int64, spec json.RawMessage) (any, error) {
		var q struct {
			Range struct{ From string } `json:"range"`
		}
		json.Unmarshal(spec, &q)
		from, _ := time.Parse(time.RFC3339, q.Range.From)
		v := 0
		if now.Sub(from) > 3*time.Hour {
			v = 1000
		}
		return [][]map[string]any{{{"visitors": v}}}, nil
	}
	s.DB.Exec(`UPDATE checkup_prefs SET tracking = 0 WHERE user_id = 2`)
	s.pref(ctx, 2, 1, "tracking")
	s.DB.Exec(`UPDATE checkup_prefs SET tracking = 0 WHERE user_id = 2`)
	s.health(ctx, 1, "Tandem", "UTC")
	if len(*box) != 1 || (*box)[0].to != "ada@example.com" || !strings.Contains((*box)[0].subject, "no visits for 2 hours") {
		t.Fatalf("emails: %+v", *box)
	}
	s.health(ctx, 1, "Tandem", "UTC")
	if len(*box) != 1 {
		t.Fatal("sent twice in a day")
	}
}

func TestQuietSiteIsNotStopped(t *testing.T) {
	now := time.Date(2026, 11, 26, 14, 5, 0, 0, time.UTC)
	s, box := setup(t, now)
	// a tiny site: 100 visitors a week, about 1 every 2 hours; nobody in the last 2 is normal
	s.Run = func(_ context.Context, _ int64, spec json.RawMessage) (any, error) {
		var q struct {
			Range struct{ From string } `json:"range"`
		}
		json.Unmarshal(spec, &q)
		from, _ := time.Parse(time.RFC3339, q.Range.From)
		v := 0
		if now.Sub(from) > 3*time.Hour {
			v = 100
		}
		return [][]map[string]any{{{"visitors": v}}}, nil
	}
	s.health(context.Background(), 1, "Tandem", "UTC")
	if len(*box) != 0 {
		t.Fatalf("emailed a quiet site: %+v", *box)
	}
}

func TestWeeklyAISection(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	s, _ := setup(t, now)
	end := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	start := end.AddDate(0, 0, -7)
	cur, old := rng(start, end, "UTC"), rng(start.AddDate(0, 0, -7), start, "UTC")
	s.Run = func(_ context.Context, _ int64, spec json.RawMessage) (any, error) {
		v := 40
		if strings.Contains(string(spec), start.AddDate(0, 0, -7).Format("2006-01-02")) {
			v = 20
		}
		return [][]map[string]any{{{"key": "Direct", "visitors": 900}, {"key": "AI Assistants", "visitors": v}}}, nil
	}
	s.DB.Exec(`INSERT INTO ai_reads (project_id, day, bot, path, reads, last_at) VALUES (1, '2026-11-25', 'GPTBot', '/pricing', 30, ''), (1, '2026-11-26', 'ClaudeBot', '/docs', 12, '')`)
	f := s.aiFinding(ctx, 1, cur, old, start, end, func(p string) string { return "/p/1/" + p })
	if f == nil || f.Title != "AI assistants sent 40 visitors" || !strings.Contains(f.Detail, "+100%") || !strings.Contains(f.Detail, "42 pages, most by GPTBot and ClaudeBot") {
		t.Fatalf("finding: %+v", f)
	}
	// a quiet week says nothing
	s.Run = func(context.Context, int64, json.RawMessage) (any, error) {
		return [][]map[string]any{{{"key": "AI Assistants", "visitors": 2}}}, nil
	}
	s.DB.Exec(`DELETE FROM ai_reads`)
	if f := s.aiFinding(ctx, 1, cur, old, start, end, func(p string) string { return p }); f != nil {
		t.Fatalf("a quiet week: %+v", f)
	}
}

func TestWeeklyContacts(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	s, _ := setup(t, now)
	end := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	start := end.AddDate(0, 0, -7)
	cur, old := rng(start, end, "UTC"), rng(start.AddDate(0, 0, -7), start, "UTC")
	s.Run = func(_ context.Context, _ int64, spec json.RawMessage) (any, error) {
		if strings.Contains(string(spec), start.AddDate(0, 0, -7).Format("2006-01-02")) {
			return [][]map[string]any{{{"contacts": 12, "contacted": 10, "visitors": 900}}, {}, {}, {}}, nil
		}
		return [][]map[string]any{
			{{"contacts": 27, "contacted": 24, "visitors": 1000}},
			{{"key": "whatsapp", "contacts": 18}, {"key": "phone", "contacts": 6}, {"key": "email", "contacts": 3}},
			{},
			{{"key": "Instagram", "contacts": 14}, {"key": "Direct", "contacts": 9}},
		}, nil
	}
	f := s.contactsFinding(ctx, 1, cur, old, func(p string) string { return "/p/1/" + p })
	if f == nil || f.Title != "24 people reached out, +140% on the week before" || f.Detail != "18 on WhatsApp, 6 by phone. Most came from Instagram." {
		t.Fatalf("finding: %+v", f)
	}
	// nobody reached out: nothing to say
	s.Run = func(context.Context, int64, json.RawMessage) (any, error) {
		return [][]map[string]any{{{"contacts": 0, "contacted": 0, "visitors": 50}}, {}, {}, {}}, nil
	}
	if f := s.contactsFinding(ctx, 1, cur, old, func(p string) string { return p }); f != nil {
		t.Fatalf("a quiet week: %+v", f)
	}
}

func TestWeeklyReading(t *testing.T) {
	ctx := context.Background()
	s, _ := setup(t, time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC))
	cur := rng(time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC), "UTC")
	s.Run = func(context.Context, int64, json.RawMessage) (any, error) {
		return [][]map[string]any{{{"reads": 300}}, {{"key": "/pricing", "reads": 120, "read_to_end": 22.5, "depth": 48}}}, nil
	}
	f := s.readingFinding(ctx, 1, cur, func(p string) string { return p })
	if f == nil || f.Title != "22% read /pricing to the end" || f.Detail != "120 reads, 48% of the page on average." || !strings.Contains(f.Next, "near the top") {
		t.Fatalf("finding: %+v", f)
	}
	s.Run = func(context.Context, int64, json.RawMessage) (any, error) {
		return [][]map[string]any{{{"reads": 9}}, {{"key": "/a", "reads": 9, "read_to_end": 50, "depth": 70}}}, nil
	}
	if f := s.readingFinding(ctx, 1, cur, func(p string) string { return p }); f != nil {
		t.Fatalf("too few reads: %+v", f)
	}
}
