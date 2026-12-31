package checkup

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

type sent struct{ to, subject, text string }

func setup(t *testing.T, now time.Time) (*Service, *[]sent) {
	t.Helper()
	meta, _, err := tiny.OpenMeta(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { meta.Close() })
	d := meta.DB()
	d.Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Shop', 'shop')`)
	d.Exec(`INSERT INTO projects (id, organisation_id, name, timezone) VALUES (1, 1, 'Tandem', 'Africa/Lagos')`)
	d.Exec(`INSERT INTO users (id, email, email_verified_at) VALUES (1, 'ada@example.com', '2026-01-01'), (2, 'bo@example.com', '2026-01-01')`)
	var role int64
	d.QueryRow(`SELECT id FROM roles LIMIT 1`).Scan(&role)
	d.Exec(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (1, 1, ?), (2, 1, ?)`, role, role)
	var box []sent
	s := &Service{DB: d, BaseURL: "https://app.example", Now: func() time.Time { return now },
		Mail: func(_ context.Context, to []string, subject, text, _ string) error {
			box = append(box, sent{to[0], subject, text})
			return nil
		}}
	return s, &box
}

func TestWeeklyOncePerWeek(t *testing.T) {
	// Monday 09:30 in Lagos
	mon := time.Date(2026, 11, 30, 8, 30, 0, 0, time.UTC)
	s, box := setup(t, mon)
	// last week 300 visitors, the week before 200; X up from 40 to 120
	s.Run = func(_ context.Context, _ int64, raw json.RawMessage) (any, error) {
		var spec map[string]any
		json.Unmarshal(raw, &spec)
		from := spec["range"].(map[string]any)["from"].(string)
		last := from >= "2026-11-22"
		switch spec["kind"] {
		case "web_overview":
			return [][]map[string]any{{{"visitors": 300.0, "visits": 400.0, "bounce_rate": 30.0}}, {{"visitors": 200.0, "visits": 260.0, "bounce_rate": 31.0}}}, nil
		case "web_breakdown":
			if spec["dimension"] == "channel" {
				if last {
					return [][]map[string]any{{{"key": "Organic Social", "visitors": 120.0}, {"key": "Direct", "visitors": 100.0}}}, nil
				}
				return [][]map[string]any{{{"key": "Organic Social", "visitors": 40.0}, {"key": "Direct", "visitors": 100.0}}}, nil
			}
		}
		return [][]map[string]any{{}}, nil
	}
	s.Tick(context.Background())
	s.Tick(context.Background()) // ten minutes later: nothing more
	if len(*box) != 2 {
		t.Fatalf("sent %d, want one each to two members", len(*box))
	}
	m := (*box)[0]
	if m.subject != "Tandem: your week" || !strings.Contains(m.text, "300 visitors last week, up 50% on the week before.") ||
		!strings.Contains(m.text, "Organic Social sent more visitors") || !strings.Contains(m.text, "/checkup/unsubscribe?t=") {
		t.Fatalf("email:\n%s", m.text)
	}
}

func TestQuietWeekAndNotOnTuesday(t *testing.T) {
	tue := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	s, box := setup(t, tue)
	s.Tick(context.Background())
	if len(*box) != 0 {
		t.Fatal("sent on a Tuesday")
	}
	headline, fs := "No visitors last week.", []Finding(nil)
	_, text := renderText(WeeklyEmail("https://app.example", 1, "Tandem", headline, fs))
	if !strings.Contains(text, "A quiet week: nothing moved enough to call out.") {
		t.Fatalf("quiet week:\n%s", text)
	}
}

func TestBigNewsLimits(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	s, box := setup(t, now)
	at := now.Add(-30 * time.Minute).Format(time.RFC3339)
	for i, m := range []string{"visitors", "visitors", "errors", "pageviews"} {
		s.DB.Exec(`INSERT INTO anomalies (id, project_id, metric, label, direction, window_from, window_to, expected, actual, score, summary, status, created_at)
			VALUES (?, 1, ?, ?, 'up', ?, ?, 10, 90, ?, 'Visitors rose to 90 against a usual 10.', 'open', ?)`, "an"+string(rune('a'+i)), m, m, at, at, 9.0-float64(i), at)
	}
	s.Tick(context.Background())
	s.Tick(context.Background())
	subjects := map[string]int{}
	for _, m := range *box {
		subjects[m.subject]++
	}
	// two members × at most two alerts a day, and the second "visitors" one is the same incident
	if len(*box) != 4 || subjects["Tandem: something big"] != 4 {
		t.Fatalf("big: %d %v", len(*box), subjects)
	}
}

func TestUnsubscribeOneClick(t *testing.T) {
	s, _ := setup(t, time.Now())
	tok, on := s.pref(context.Background(), 1, 1, "weekly")
	if !on {
		t.Fatal("weekly should start on")
	}
	mux := http.NewServeMux()
	s.Mount(mux, func(*http.Request) int64 { return 1 }, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h })
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest("POST", "/checkup/unsubscribe?t="+tok, nil))
	if _, on := s.pref(context.Background(), 1, 1, "weekly"); on || rec.Code != 200 {
		t.Fatal("still subscribed")
	}
	to, _ := s.recipients(context.Background(), 1, "weekly")
	if len(to) != 1 || to["bo@example.com"] == "" {
		t.Fatalf("recipients: %v", to)
	}
}

func renderText(m mailtpl.Email) (string, string) { return mailtpl.Render("https://app.example", m) }

func TestWeeklyDiagnosis(t *testing.T) {
	mon := time.Date(2026, 11, 30, 8, 30, 0, 0, time.UTC)
	s, box := setup(t, mon)
	s.Run = func(context.Context, int64, json.RawMessage) (any, error) { return [][]map[string]any{}, nil }
	var since time.Time
	s.Diagnosis = func(_ context.Context, _ int64, at time.Time) *Week {
		since = at
		return &Week{Verdict: "Your homepage asks Google not to list it.", Lines: []string{"Proven: Link previews. Visits rose from 28 to between 74 and 106 a week.", "Found went from working to blocked."}, Next: "Remove the noindex tag."}
	}
	s.Tick(context.Background())
	if len(*box) != 2 {
		t.Fatalf("%d emails", len(*box))
	}
	m := (*box)[0].text
	if mon.Sub(since) != 7*24*time.Hour || strings.Contains(m, "quiet week") {
		t.Fatalf("%v %s", since, m)
	}
	for _, want := range []string{"asks Google not to list it", "Proven", "between 74 and 106", "Remove the noindex tag"} {
		if !strings.Contains(m, want) {
			t.Errorf("no %q in\n%s", want, m)
		}
	}
	// nothing changed: the email says nothing about it
	*box = nil
	s.Diagnosis = func(context.Context, int64, time.Time) *Week { return nil }
	s.Now = func() time.Time { return mon.AddDate(0, 0, 7) }
	s.Tick(context.Background())
	if len(*box) != 2 || strings.Contains((*box)[0].text, "Why people come") {
		t.Fatalf("%+v", *box)
	}
}
