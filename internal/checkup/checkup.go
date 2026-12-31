// Package checkup sends each project's weekly check-up and its "something big" emails (Databuddy
// PRD 7, PI-1 to PI-3 and PI-6): Monday 08:00 in the project's timezone, what changed and why it
// matters, each finding with its numbers, a link to the evidence and a next step. Worded from
// templates, so it reads well with no AI key; a quiet week says so in one line. Big news is an
// unusual hour the anomaly finder flagged with a strong score, at most two a day per project and
// never twice for one incident. Every email has a one-click unsubscribe.
package checkup

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/revenue"
)

type Service struct {
	DB      *sql.DB
	BaseURL string
	// Run asks the event store a question (the app's own query compiler)
	Run func(ctx context.Context, projectID int64, spec json.RawMessage) (any, error)
	// Mail sends one email; nil when the server has no mail set up
	Mail func(ctx context.Context, to []string, subject, text, html string) error
	Now  func() time.Time
	// Words is the server's own model, for plain wording (PI-4); nil keeps the template wording
	Words Words
	// Diagnosis is what changed in a site's diagnosis since a moment, in finished sentences; nil when
	// nothing did. Never reworded, as its ranges have to stay as they are
	Diagnosis func(ctx context.Context, project int64, since time.Time) *Week
	// Cards is the address of this week's share card, and a round number just passed; empty when off
	Cards func(ctx context.Context, project int64) (button, line, lineURL string)

	refMu   sync.Mutex
	refused map[refKey]int
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// Finding is one thing worth knowing: what, by how much, where to look, what to do
type Finding struct {
	Title, Detail, Link, Next string
}

// Week is the diagnosis part of the email: the verdict, what changed, one next step
type Week struct {
	Verdict string
	Lines   []string
	Next    string
}

// Start runs the check every 10 minutes
func (s *Service) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(10 * time.Minute)
		defer t.Stop()
		for {
			s.Tick(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// Tick sends what is due now
func (s *Service) Tick(ctx context.Context) {
	if s.Mail == nil {
		return
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, name, timezone FROM projects`)
	if err != nil {
		return
	}
	type proj struct {
		id       int64
		name, tz string
	}
	var ps []proj
	for rows.Next() {
		var p proj
		rows.Scan(&p.id, &p.name, &p.tz)
		ps = append(ps, p)
	}
	rows.Close()
	for _, p := range ps {
		loc, err := time.LoadLocation(p.tz)
		if err != nil {
			loc = time.UTC
		}
		local := s.now().In(loc)
		// Monday from 08:00, once per ISO week
		if local.Weekday() == time.Monday && local.Hour() >= 8 {
			y, w := local.ISOWeek()
			if s.claim(ctx, p.id, "weekly", fmt.Sprintf("%d-W%02d", y, w)) {
				if err := s.SendWeekly(ctx, p.id, p.name, loc); err != nil {
					slog.Warn("checkup: weekly not sent", "project_id", p.id, "err", err)
				}
			}
		}
		s.big(ctx, p.id, p.name)
		s.health(ctx, p.id, p.name, p.tz)
	}
}

// claim records a send before it happens, so a restart never sends twice
func (s *Service) claim(ctx context.Context, project int64, kind, key string) bool {
	res, err := s.DB.ExecContext(ctx, `INSERT INTO checkup_log (project_id, kind, key, sent_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		project, kind, key, s.now().UTC().Format(time.RFC3339))
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

// recipients: the project's organisation members who haven't turned this email off, with their tokens
func (s *Service) recipients(ctx context.Context, project int64, kind string) (map[string]string, error) {
	col := "weekly"
	if kind == "big" || kind == "tracking" {
		col = kind
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT u.id, u.email FROM users u JOIN memberships m ON m.user_id = u.id JOIN projects p ON p.organisation_id = m.organisation_id
		WHERE p.id = ? AND u.email_verified_at IS NOT NULL`, project)
	if err != nil {
		return nil, err
	}
	type who struct {
		id    int64
		email string
	}
	var ws []who
	for rows.Next() {
		var w who
		rows.Scan(&w.id, &w.email)
		ws = append(ws, w)
	}
	rows.Close()
	out := map[string]string{}
	for _, w := range ws {
		if tok, on := s.pref(ctx, w.id, project, col); on {
			out[w.email] = tok
		}
	}
	return out, nil
}

func newToken() string {
	b := make([]byte, 18)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// pref reads (or starts) a person's choice for a project
func (s *Service) pref(ctx context.Context, user, project int64, col string) (string, bool) {
	s.DB.ExecContext(ctx, `INSERT INTO checkup_prefs (user_id, project_id, token) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, user, project, newToken())
	var tok string
	var on bool
	s.DB.QueryRowContext(ctx, `SELECT token, `+col+` = 1 FROM checkup_prefs WHERE user_id = ? AND project_id = ?`, user, project).Scan(&tok, &on)
	return tok, on
}

/* ── the weekly check-up ── */

type overview struct{ Visitors, Visits, Bounce float64 }

func num(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int64:
		return float64(x)
	case int:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case string:
		var f float64
		fmt.Sscan(x, &f)
		return f
	}
	return 0
}

// results reads the app's query answer: one list of rows per question
func results(v any) [][]map[string]any {
	b, _ := json.Marshal(v)
	var out [][]map[string]any
	json.Unmarshal(b, &out)
	return out
}

func (s *Service) ask(ctx context.Context, project int64, spec map[string]any) [][]map[string]any {
	if s.Run == nil {
		return nil
	}
	b, _ := json.Marshal(spec)
	v, err := s.Run(ctx, project, b)
	if err != nil {
		return nil
	}
	return results(v)
}

func rng(from, to time.Time, tz string) map[string]any {
	return map[string]any{"from": from.UTC().Format(time.RFC3339), "to": to.UTC().Format(time.RFC3339), "timezone": tz}
}

func pct(a, b float64) float64 {
	if b < 1 {
		return math.NaN()
	}
	return (a - b) / b * 100
}

func signed(p float64) string {
	if math.IsNaN(p) {
		return "new"
	}
	return fmt.Sprintf("%+.0f%%", p)
}

// Findings works out the week's check-up: the last 7 full days against the 7 before
func (s *Service) Findings(ctx context.Context, project int64, loc *time.Location) (headline string, fs []Finding) {
	return s.findings(ctx, project, loc, 4)
}

// findings: last week in plain words, at most max of them, the most useful first
func (s *Service) findings(ctx context.Context, project int64, loc *time.Location, max int) (headline string, fs []Finding) {
	now := s.now().In(loc)
	end := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	start := end.AddDate(0, 0, -7)
	prev := start.AddDate(0, 0, -7)
	tz := loc.String()
	cur, old := rng(start, end, tz), rng(prev, start, tz)
	base := strings.TrimSuffix(s.BaseURL, "/")
	page := func(p string) string { return fmt.Sprintf("%s/p/%d/%s", base, project, p) }

	ov := s.ask(ctx, project, map[string]any{"kind": "web_overview", "range": cur, "compare": old})
	var c, o overview
	if len(ov) > 0 && len(ov[0]) > 0 {
		r := ov[0][0]
		c = overview{num(r["visitors"]), num(r["visits"]), num(r["bounce_rate"])}
	}
	if len(ov) > 1 && len(ov[1]) > 0 {
		r := ov[1][0]
		o = overview{num(r["visitors"]), num(r["visits"]), num(r["bounce_rate"])}
	}
	ch := pct(c.Visitors, o.Visitors)
	switch {
	case c.Visitors == 0:
		headline = "No visitors last week."
	case math.IsNaN(ch):
		headline = fmt.Sprintf("%s visitors last week.", comma(c.Visitors))
	case math.Abs(ch) < 5:
		headline = fmt.Sprintf("%s visitors last week, about the same as the week before.", comma(c.Visitors))
	case ch > 0:
		headline = fmt.Sprintf("%s visitors last week, up %.0f%% on the week before.", comma(c.Visitors), ch)
	default:
		headline = fmt.Sprintf("%s visitors last week, down %.0f%% on the week before.", comma(c.Visitors), -ch)
	}

	// contacts (script 0.4.0): who reached out, how, and from where
	if f := s.contactsFinding(ctx, project, cur, old, page); f != nil {
		fs = append(fs, *f)
	}
	if f := s.readingFinding(ctx, project, cur, page); f != nil {
		fs = append(fs, *f)
	}
	// sources: the one that moved most, up or down
	if m := s.mover(ctx, project, "channel", cur, old); m != nil {
		dir, next := "more", "See what brought them, and do more of it."
		if m.change < 0 {
			dir, next = "fewer", "Check whether something changed there: a link, an ad, a ranking."
		}
		fs = append(fs, Finding{
			Title:  fmt.Sprintf("%s sent %s visitors", m.key, dir),
			Detail: fmt.Sprintf("%s visitors from %s, %s on the week before (%s).", comma(m.now), m.key, signed(m.change), comma(m.before)),
			Link:   page("web"), Next: next,
		})
	}
	// pages: the page that gained most
	if m := s.mover(ctx, project, "pathname", cur, old); m != nil && m.change > 0 {
		fs = append(fs, Finding{
			Title:  fmt.Sprintf("%s drew more people", m.key),
			Detail: fmt.Sprintf("%s visitors on %s, %s on the week before.", comma(m.now), m.key, signed(m.change)),
			Link:   page("web"), Next: "Link to it from your home page or a newsletter while it's warm.",
		})
	}
	// bounce rate moving by 5 points or more
	if o.Visits >= 50 && math.Abs(c.Bounce-o.Bounce) >= 5 {
		title, next := "Fewer people left after one page", "People are staying longer: keep doing what changed."
		if c.Bounce > o.Bounce {
			title, next = "More people left after one page", "Open the pages people land on most and check they load fast and say what they need."
		}
		fs = append(fs, Finding{Title: title, Detail: fmt.Sprintf("Bounce rate %.1f%%, was %.1f%%.", c.Bounce, o.Bounce), Link: page("web"), Next: next})
	}
	// money: last week's confirmed revenue and the source that brought most
	if rep, err := revenue.BuildReport(ctx, &revenue.API{DB: s.DB}, project, revenue.ReportQuery{From: start, To: end, Net: true}); err == nil && rep.Revenue > 0 && len(rep.Sources) > 0 {
		top := rep.Sources[0]
		money := fmt.Sprintf("%s %s from %d %s last week", rep.Currency, comma(rep.Revenue), rep.Customers, plural(rep.Customers, "customer", "customers"))
		if top.Source == "" || strings.EqualFold(top.Source, "unknown") {
			// no source to credit: say what came in, and how to see where from
			fs = append(fs, Finding{Title: money, Detail: "Where these customers came from isn't known yet.", Link: page("revenue"), Next: "Link payments to visits in Revenue, and next week shows the post or link behind each one."})
		} else {
			fs = append(fs, Finding{
				Title:  fmt.Sprintf("%s brought the most money", top.Source),
				Detail: fmt.Sprintf("%s; %s of it from %s.", money, share(top.Revenue, rep.Revenue), top.Source),
				Link:   page("revenue"), Next: "Open Revenue to see the posts and links behind it.",
			})
		}
	}
	// AI (Databuddy PRD DD-1, the weekly AI digest): people AI assistants sent, and what AI crawlers read
	if f := s.aiFinding(ctx, project, cur, old, start, end, page); f != nil {
		fs = append(fs, *f)
	}
	// unusual hours the anomaly finder flagged during the week
	var n int
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM anomalies WHERE project_id = ? AND created_at >= ? AND created_at < ?`, project, start.UTC().Format(time.RFC3339), end.UTC().Format(time.RFC3339)).Scan(&n)
	if n > 0 {
		fs = append(fs, Finding{Title: fmt.Sprintf("%d unusual %s", n, plural(n, "hour", "hours")), Detail: "Clearlook flagged hours that didn't look like the usual for that time.", Link: page("alerts"), Next: "Ask your AI: \"What happened in Clearlook last week?\""})
	}
	if len(fs) > max {
		fs = fs[:max]
	}
	return headline, fs
}

type move struct {
	key                 string
	now, before, change float64
}

// mover: the key whose visitors moved most between the two weeks, if it moved enough to matter
// (20 visitors in either week and 30% either way)
func (s *Service) mover(ctx context.Context, project int64, dim string, cur, old map[string]any) *move {
	a := s.ask(ctx, project, map[string]any{"kind": "web_breakdown", "range": cur, "dimension": dim, "limit": 20})
	b := s.ask(ctx, project, map[string]any{"kind": "web_breakdown", "range": old, "dimension": dim, "limit": 50})
	if len(a) == 0 {
		return nil
	}
	before := map[string]float64{}
	if len(b) > 0 {
		for _, r := range b[0] {
			before[fmt.Sprint(r["key"])] = num(r["visitors"])
		}
	}
	var best *move
	for _, r := range a[0] {
		k := fmt.Sprint(r["key"])
		n, p := num(r["visitors"]), before[fmt.Sprint(r["key"])]
		if n < 20 && p < 20 {
			continue
		}
		ch := pct(n, p)
		if math.IsNaN(ch) {
			if n < 30 {
				continue
			}
			ch = 100
		}
		if math.Abs(ch) < 30 {
			continue
		}
		m := &move{k, n, p, ch}
		if best == nil || math.Abs(m.change)*math.Log(m.now+m.before) > math.Abs(best.change)*math.Log(best.now+best.before) {
			best = m
		}
	}
	return best
}

// SendWeekly builds and sends one project's check-up
func (s *Service) SendWeekly(ctx context.Context, project int64, name string, loc *time.Location) error {
	to, err := s.recipients(ctx, project, "weekly")
	if err != nil || len(to) == 0 {
		return err
	}
	headline, fs := s.Findings(ctx, project, loc)
	headline, fs, ai := Reword(ctx, s.Words, headline, fs)
	e := WeeklyEmail(s.BaseURL, project, name, headline, fs)
	if ai {
		e.After = append(e.After, "Worded by AI from the numbers above, and checked: it can't add a number of its own.")
	}
	if s.Diagnosis != nil {
		if d := s.Diagnosis(ctx, project, s.now().AddDate(0, 0, -7)); d != nil {
			withDiagnosis(&e, d, len(fs) == 0)
		}
	}
	if s.Cards != nil {
		button, line, at := s.Cards(ctx, project)
		if button != "" {
			e.Second = &mailtpl.Button{Label: "Share this week", URL: button}
		}
		if line != "" {
			e.Rows = append([]mailtpl.Row{{Label: "Worth sharing", Value: line}}, e.Rows...)
			e.Second = &mailtpl.Button{Label: "Make the card", URL: at}
		}
	}
	return s.send(ctx, to, name+": your week", e, "You get this because you're on "+name+".")
}

// withDiagnosis puts what changed in the diagnosis first: why people come, or don't, outranks the week's figures
func withDiagnosis(e *mailtpl.Email, d *Week, quiet bool) {
	rows := []mailtpl.Row{{Label: "Why people come, or don't", Value: d.Verdict}}
	for i, l := range d.Lines {
		if i == 4 {
			rows = append(rows, mailtpl.Row{Label: "And", Value: fmt.Sprintf("%d more in Diagnosis.", len(d.Lines)-4)})
			break
		}
		label := "Changed"
		for _, k := range []string{"Proven", "Fixed", "New"} {
			if rest, ok := strings.CutPrefix(l, k+": "); ok {
				label, l = k, rest
			}
		}
		rows = append(rows, mailtpl.Row{Label: label, Value: l})
	}
	if d.Next != "" {
		rows = append(rows, mailtpl.Row{Label: "Next", Value: d.Next})
	}
	e.Rows = append(rows, e.Rows...)
	if quiet && len(e.Body) > 1 { // not a quiet week after all
		e.Body = e.Body[:1]
	}
}

// WeeklyEmail is the check-up's email (a quiet week says so in one line)
func WeeklyEmail(base string, project int64, name, headline string, fs []Finding) mailtpl.Email {
	base = strings.TrimSuffix(base, "/")
	e := mailtpl.Email{Label: "Weekly check-up", Title: name, Art: "report", Preheader: headline, Body: []string{headline},
		Button: &mailtpl.Button{Label: "Open " + name, URL: fmt.Sprintf("%s/p/%d/web", base, project)}}
	if len(fs) == 0 {
		e.Body = append(e.Body, "A quiet week: nothing moved enough to call out.")
	}
	for _, f := range fs {
		e.Rows = append(e.Rows, mailtpl.Row{Label: f.Title, Value: f.Detail + " " + f.Next})
	}
	return e
}

func (s *Service) send(ctx context.Context, to map[string]string, subject string, e mailtpl.Email, why string) error {
	base := strings.TrimSuffix(s.BaseURL, "/")
	for addr, tok := range to {
		m := e
		m.Footnote = why
		m.Unsub = base + "/checkup/unsubscribe?t=" + tok
		htm, text := mailtpl.Render(base, m)
		if err := s.Mail(ctx, []string{addr}, subject, text, htm); err != nil {
			slog.Warn("checkup: email not sent", "err", err)
		}
	}
	return nil
}

/* ── something big ── */

// BigScore is how unusual an hour must be to email about it right away
var BigScore = 6.0

func (s *Service) big(ctx context.Context, project int64, name string) {
	since := s.now().Add(-2 * time.Hour).UTC().Format(time.RFC3339)
	rows, err := s.DB.QueryContext(ctx, `SELECT id, metric, summary FROM anomalies WHERE project_id = ? AND created_at >= ? AND abs(score) >= ? ORDER BY abs(score) DESC`, project, since, BigScore)
	if err != nil {
		return
	}
	type an struct{ id, metric, summary string }
	var list []an
	for rows.Next() {
		var a an
		rows.Scan(&a.id, &a.metric, &a.summary)
		list = append(list, a)
	}
	rows.Close()
	day := s.now().UTC().Format("2006-01-02")
	for _, a := range list {
		// at most two a day per project, and one per metric in 12 hours (one incident, one email)
		var today, recent int
		s.DB.QueryRowContext(ctx, `SELECT count(*) FROM checkup_log WHERE project_id = ? AND kind = 'big' AND sent_at >= ?`, project, day).Scan(&today)
		if today >= 2 {
			return
		}
		s.DB.QueryRowContext(ctx, `SELECT count(*) FROM checkup_log WHERE project_id = ? AND kind = 'big' AND key LIKE ? AND sent_at >= ?`,
			project, a.metric+"|%", s.now().Add(-12*time.Hour).UTC().Format(time.RFC3339)).Scan(&recent)
		if recent > 0 || !s.claim(ctx, project, "big", a.metric+"|"+a.id) {
			continue
		}
		to, err := s.recipients(ctx, project, "big")
		if err != nil || len(to) == 0 {
			continue
		}
		base := strings.TrimSuffix(s.BaseURL, "/")
		e := mailtpl.Email{Label: "Something big", Title: name, Art: "activity", Preheader: a.summary, Body: []string{a.summary},
			Button: &mailtpl.Button{Label: "See what happened", URL: fmt.Sprintf("%s/p/%d/web", base, project)},
			After:  []string{"Ask your AI: \"Investigate anomaly " + a.id + " in Clearlook\"."}}
		s.send(ctx, to, name+": something big", e, "You get this because you're on "+name+". At most two a day.")
	}
}

/* ── one-click unsubscribe and preferences ── */

// Mount: /checkup/unsubscribe (one click; POST for mail clients' one-click) and each person's choices
func (s *Service) Mount(mux *http.ServeMux, who func(*http.Request) int64, guard func(string, http.HandlerFunc) http.HandlerFunc) {
	unsub := func(w http.ResponseWriter, r *http.Request) {
		col := "weekly = 0, big = 0, tracking = 0"
		switch r.URL.Query().Get("only") {
		case "tracking":
			col = "tracking = 0"
		case "big":
			col = "big = 0"
		case "weekly":
			col = "weekly = 0"
		}
		var n int64
		if res, err := s.DB.ExecContext(r.Context(), `UPDATE checkup_prefs SET `+col+` WHERE token = ?`, r.URL.Query().Get("t")); err == nil {
			n, _ = res.RowsAffected()
		}
		msg := "You won't get Clearlook check-ups for this project any more. You can turn them back on in the project's settings."
		if n == 0 {
			msg = "That link isn't valid any more."
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><meta name="viewport" content="width=device-width,initial-scale=1"><title>Clearlook</title><body style="font:16px/1.5 system-ui;display:grid;place-items:center;min-height:90vh;margin:0;background:#f6f6f7;color:#18181b"><p style="max-width:420px;padding:24px;background:#fff;border-radius:14px;box-shadow:0 0 0 1px #e4e4e7">%s</p>`, html.EscapeString(msg))
	}
	mux.HandleFunc("GET /checkup/unsubscribe", unsub)
	mux.HandleFunc("POST /checkup/unsubscribe", unsub)
	read := func(r *http.Request) int64 {
		var pid int64
		fmt.Sscan(r.PathValue("id"), &pid)
		return pid
	}
	// visit stories (See who visits, phase 2): last week in plain words for the Web page, the same
	// findings as the Monday email, up to four (what the card holds)
	mux.HandleFunc("GET /api/projects/{id}/stories", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		body := s.stories(r.Context(), read(r))
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "private, max-age=600")
		w.Write(body)
	}))
	// stories are worked out on a site's first visit of the day, not all at start: a restart costs
	// nothing extra, and the small server never works on sites nobody opens
	mux.HandleFunc("GET /api/projects/{id}/checkup", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		_, weekly := s.pref(r.Context(), who(r), read(r), "weekly")
		_, big := s.pref(r.Context(), who(r), read(r), "big")
		_, tracking := s.pref(r.Context(), who(r), read(r), "tracking")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"weekly": weekly, "big": big, "tracking": tracking, "email_ready": s.Mail != nil})
	}))
	mux.HandleFunc("PUT /api/projects/{id}/checkup", guard("viewer", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Weekly, Big, Tracking *bool }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&in)
		pid := read(r)
		s.pref(r.Context(), who(r), pid, "weekly")
		if in.Weekly != nil {
			s.DB.ExecContext(r.Context(), `UPDATE checkup_prefs SET weekly = ? WHERE user_id = ? AND project_id = ?`, *in.Weekly, who(r), pid)
		}
		if in.Tracking != nil {
			s.DB.ExecContext(r.Context(), `UPDATE checkup_prefs SET tracking = ? WHERE user_id = ? AND project_id = ?`, *in.Tracking, who(r), pid)
		}
		if in.Big != nil {
			s.DB.ExecContext(r.Context(), `UPDATE checkup_prefs SET big = ? WHERE user_id = ? AND project_id = ?`, *in.Big, who(r), pid)
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"ok":true}`))
	}))
}

func comma(v float64) string {
	n := int64(math.Round(v))
	if n < 0 {
		return "-" + comma(-v)
	}
	s := fmt.Sprint(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func share(part, whole float64) string {
	if whole <= 0 {
		return "0%"
	}
	return fmt.Sprintf("%.0f%%", part/whole*100)
}

// aiFinding: visitors from AI assistants this week against last, and the crawlers that read most
func (s *Service) aiFinding(ctx context.Context, project int64, cur, old map[string]any, start, end time.Time, page func(string) string) *Finding {
	count := func(rng map[string]any) float64 {
		for _, r := range firstRows(s.ask(ctx, project, map[string]any{"kind": "web_breakdown", "range": rng, "dimension": "channel", "limit": 30})) {
			if fmt.Sprint(r["key"]) == "AI Assistants" {
				return num(r["visitors"])
			}
		}
		return 0
	}
	now, before := count(cur), count(old)
	var reads int
	var bots []string
	if rows, err := s.DB.QueryContext(ctx, `SELECT bot, sum(reads) FROM ai_reads WHERE project_id = ? AND day >= ? AND day < ? GROUP BY bot ORDER BY 2 DESC`,
		project, start.UTC().Format("2006-01-02"), end.UTC().Format("2006-01-02")); err == nil {
		for rows.Next() {
			var b string
			var n int
			rows.Scan(&b, &n)
			reads += n
			if len(bots) < 2 {
				bots = append(bots, b)
			}
		}
		rows.Close()
	}
	if now < 5 && reads < 20 {
		return nil
	}
	var parts []string
	title := "AI read your site"
	if now >= 5 {
		title = fmt.Sprintf("AI assistants sent %s visitors", comma(now))
		if before >= 5 {
			parts = append(parts, fmt.Sprintf("%s visitors from ChatGPT, Claude, Perplexity and others, %s on the week before.", comma(now), signed(pct(now, before))))
		} else {
			parts = append(parts, fmt.Sprintf("%s visitors came from ChatGPT, Claude, Perplexity and others.", comma(now)))
		}
	}
	if reads >= 20 {
		parts = append(parts, fmt.Sprintf("AI crawlers read %s %s, most by %s.", comma(float64(reads)), plural(reads, "page", "pages"), strings.Join(bots, " and ")))
	}
	return &Finding{Title: title, Detail: strings.Join(parts, " "), Link: page("agents"), Next: "Open AI agents to see the pages AI reads and where its visitors land."}
}

func firstRows(v [][]map[string]any) []map[string]any {
	if len(v) == 0 {
		return nil
	}
	return v[0]
}

var channelWords = map[string]string{"whatsapp": "on WhatsApp", "phone": "by phone", "sms": "by text", "email": "by email", "telegram": "on Telegram",
	"messenger": "on Messenger", "instagram": "by Instagram DM", "x": "by X DM", "viber": "on Viber", "form": "through a form"}

// contactsFinding: people who tapped to WhatsApp, call, text or email last week, the ways they used,
// and the source that sent most of them
func (s *Service) contactsFinding(ctx context.Context, project int64, cur, old map[string]any, page func(string) string) *Finding {
	now := s.ask(ctx, project, map[string]any{"kind": "web_contacts", "range": cur})
	if len(now) < 4 || len(now[0]) == 0 {
		return nil
	}
	people := num(now[0][0]["contacted"])
	if people == 0 {
		return nil
	}
	var before float64
	if was := s.ask(ctx, project, map[string]any{"kind": "web_contacts", "range": old}); len(was) > 0 && len(was[0]) > 0 {
		before = num(was[0][0]["contacted"])
	}
	title := fmt.Sprintf("%s %s reached out", comma(people), plural(int(people), "person", "people"))
	if before >= 1 {
		if ch := pct(people, before); !math.IsNaN(ch) && math.Abs(ch) >= 5 {
			title += fmt.Sprintf(", %s on the week before", signed(ch))
		}
	}
	var ways []string
	for i, r := range now[1] {
		if i == 2 {
			break
		}
		if w, ok := channelWords[fmt.Sprint(r["key"])]; ok {
			ways = append(ways, fmt.Sprintf("%s %s", comma(num(r["contacts"])), w))
		}
	}
	detail := ""
	if len(ways) > 0 {
		detail = strings.Join(ways, ", ") + "."
	}
	if len(now[2]) > 0 && num(now[2][0]["contacts"]) >= 2 {
		detail += fmt.Sprintf(" Most taps were on %s.", now[2][0]["key"])
	}
	if len(now[3]) > 0 {
		top := now[3][0]
		if k := fmt.Sprint(top["key"]); k != "" && num(top["contacts"]) > 0 {
			detail += fmt.Sprintf(" Most came from %s.", k)
		}
	}
	return &Finding{Title: title, Detail: strings.TrimSpace(detail), Link: page("web"), Next: "Post more of what sent them, and answer fast: a quick reply wins the sale."}
}

// readingFinding: how many read the most read page to the end (script 0.4.0), with 20 reads or more
func (s *Service) readingFinding(ctx context.Context, project int64, cur map[string]any, page func(string) string) *Finding {
	r := s.ask(ctx, project, map[string]any{"kind": "web_reading", "range": cur})
	if len(r) < 2 || len(r[1]) == 0 {
		return nil
	}
	top := r[1][0]
	reads := num(top["reads"])
	if reads < 20 {
		return nil
	}
	end := num(top["read_to_end"])
	next := "Link to it from your other pages: people finish it."
	if end < 30 {
		next = "Most stop early. Put the key point and the contact button near the top."
	}
	return &Finding{
		Title:  fmt.Sprintf("%.0f%% read %s to the end", end, top["key"]),
		Detail: fmt.Sprintf("%s reads, %.0f%% of the page on average.", comma(reads), num(top["depth"])),
		Link:   page("web"), Next: next,
	}
}

/* ─────────────────────────────────────────────────────────
 * STORIES CACHE: last week's stories change once a day
 *   Kept per project for its local day. The first ask of a new day gets yesterday's copy at once
 *   while today's is worked out in the background (one at a time per project); a project never
 *   seen before waits once. Every project is worked out a minute after the server starts.
 * ───────────────────────────────────────────────────────── */

type storyEntry struct {
	day     string // the project's local date the body was worked out for
	body    []byte
	working bool
}

var (
	storyMu    sync.Mutex
	storyCache = map[int64]*storyEntry{}
)

// stories answers the Web page's "Last week" card for a project from the day's copy when it can
func (s *Service) stories(ctx context.Context, pid int64) []byte {
	tz := "UTC"
	s.DB.QueryRowContext(ctx, `SELECT timezone FROM projects WHERE id = ?`, pid).Scan(&tz)
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	today := s.now().In(loc).Format("2006-01-02") + "|" + tz

	storyMu.Lock()
	e := storyCache[pid]
	if e != nil && e.body != nil {
		if e.day != today && !e.working {
			e.working = true
			go s.refreshStories(pid, loc, today)
		}
		b := e.body
		storyMu.Unlock()
		return b
	}
	storyMu.Unlock()
	return s.refreshStories(pid, loc, today)
}

func (s *Service) refreshStories(pid int64, loc *time.Location, day string) []byte {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	headline, fs := s.findings(ctx, pid, loc, 4)
	if fs == nil {
		fs = []Finding{}
	}
	body, _ := json.Marshal(map[string]any{"headline": headline, "stories": fs})
	storyMu.Lock()
	storyCache[pid] = &storyEntry{day: day, body: body}
	storyMu.Unlock()
	return body
}
