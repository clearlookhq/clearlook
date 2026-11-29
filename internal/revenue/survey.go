package revenue

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

/* The after-payment question (revenue PRD 6): one tap, right after a successful payment, shown by
 * the script once per customer; off until the team turns it on. Answers are grouped ("twitter",
 * "a tweet" → X; "my sister" → A friend) and shown beside the tracked source, never instead of it. */

// DefaultOptions are the answers offered unless the team changes them
var DefaultOptions = []string{"X", "Instagram", "WhatsApp", "TikTok", "A friend", "Google", "YouTube"}

// SurveyQuestion is what the buyer is asked
const SurveyQuestion = "How did you hear about us?"

type Survey struct {
	On      bool     `json:"on"`
	Options []string `json:"options"`
}

// SurveyFor reads the project's question settings (projects.settings → payment_survey)
func SurveyFor(ctx context.Context, db *sql.DB, project int64) Survey {
	var raw sql.NullString
	db.QueryRowContext(ctx, `SELECT json_extract(settings, '$.payment_survey') FROM projects WHERE id = ?`, project).Scan(&raw)
	s := Survey{Options: DefaultOptions}
	if raw.Valid && raw.String != "" {
		json.Unmarshal([]byte(raw.String), &s)
	}
	if len(s.Options) == 0 {
		s.Options = DefaultOptions
	}
	return s
}

var groups = []struct {
	name string
	re   *regexp.Regexp
}{
	{"X", regexp.MustCompile(`(?i)\b(x|twitter|tweet|tweets|t\.co)\b`)},
	{"Instagram", regexp.MustCompile(`(?i)\b(instagram|insta|ig|reel|reels)\b`)},
	{"WhatsApp", regexp.MustCompile(`(?i)\b(whatsapp|whats app|wa|status|broadcast)\b`)},
	{"TikTok", regexp.MustCompile(`(?i)\b(tiktok|tik tok)\b`)},
	{"Facebook", regexp.MustCompile(`(?i)\b(facebook|fb)\b`)},
	{"YouTube", regexp.MustCompile(`(?i)\b(youtube|yt|video)\b`)},
	{"Google", regexp.MustCompile(`(?i)\b(google|search|searched|bing)\b`)},
	{"LinkedIn", regexp.MustCompile(`(?i)\b(linkedin)\b`)},
	{"A friend", regexp.MustCompile(`(?i)\b(friend|friends|sister|brother|mum|mom|dad|family|colleague|cousin|wife|husband|word of mouth|someone|referral|referred)\b`)},
}

// Group puts an answer in a group: an offered option as it is, free text by keyword, else Other
func Group(answer string, options []string) string {
	a := strings.TrimSpace(answer)
	for _, o := range options {
		if strings.EqualFold(o, a) {
			return o
		}
	}
	for _, g := range groups {
		if g.re.MatchString(a) {
			return g.name
		}
	}
	return "Other"
}

// RecordSurvey keeps answers sent as $payment_survey {provider, reference, answer}
func RecordSurvey(ctx context.Context, db *sql.DB, projectID int64, env string, events []store.Event) {
	var opts []string
	for _, e := range events {
		if e.Event != "$payment_survey" || e.IsBot {
			continue
		}
		prov, _ := e.Properties["provider"].(string)
		ref, _ := e.Properties["reference"].(string)
		ans, _ := e.Properties["answer"].(string)
		ans = clip(strings.TrimSpace(ans), 80)
		if ref == "" || ans == "" || len(ref) > 200 {
			continue
		}
		if opts == nil {
			opts = SurveyFor(ctx, db, projectID).Options
		}
		if prov == "" {
			prov = "paystack"
		}
		db.ExecContext(ctx, `INSERT INTO survey_answers (project_id, environment, provider, reference, device_id, answer, grp, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, projectID, env, strings.ToLower(prov), ref, e.DeviceID, ans, Group(ans, opts), time.UnixMilli(e.Timestamp).UTC().Format(time.RFC3339Nano))
	}
}

func (a *API) getSurvey(w http.ResponseWriter, r *http.Request) {
	s := SurveyFor(r.Context(), a.DB, pid(r))
	send(w, 200, map[string]any{"on": s.On, "options": s.Options, "question": SurveyQuestion, "defaults": DefaultOptions})
}

func (a *API) putSurvey(w http.ResponseWriter, r *http.Request) {
	var in Survey
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&in) != nil {
		send(w, 400, problem("invalid_body", "Send on and options."))
		return
	}
	clean := []string{}
	seen := map[string]bool{}
	for _, o := range in.Options {
		o = clip(strings.TrimSpace(o), 40)
		if o == "" || seen[strings.ToLower(o)] {
			continue
		}
		seen[strings.ToLower(o)] = true
		clean = append(clean, o)
	}
	if len(clean) == 0 {
		clean = DefaultOptions
	}
	if len(clean) > len(DefaultOptions)+3 {
		send(w, 400, problem("too_many", "Up to 10 answers."))
		return
	}
	b, _ := json.Marshal(Survey{On: in.On, Options: clean})
	if _, err := a.DB.ExecContext(r.Context(), `UPDATE projects SET settings = json_set(coalesce(settings, '{}'), '$.payment_survey', json(?)) WHERE id = ?`, string(b), pid(r)); err != nil {
		send(w, 500, problem("internal", "The question could not be saved."))
		return
	}
	send(w, 200, map[string]any{"on": in.On, "options": clean, "question": SurveyQuestion})
}
