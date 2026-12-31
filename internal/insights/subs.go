package insights

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/safehttp"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"time"
)

// Subscriptions (PRD 10.11): a dashboard or an insight sent on a schedule, daily, weekly or
// monthly at an hour in the project timezone, by email or to a Slack incoming webhook. Every
// minute due rows move next_run_at on first (so a restart never sends twice), then send with
// three tries; after the third, last_error is kept for the owner to see.

type Sched struct {
	Frequency  string // daily | weekly | monthly
	Hour       int
	Weekday    int // ISO: 1 Monday … 7 Sunday
	DayOfMonth int // 1 to 28
}

// NextRun is the first time after `after` that matches the schedule, in the zone
func NextRun(s Sched, tz string, after time.Time) (time.Time, error) {
	loc := zone(tz)
	l := after.In(loc)
	for i := 0; i < 70; i++ {
		day := time.Date(l.Year(), l.Month(), l.Day()+i, 12, 0, 0, 0, loc)
		dow := (int(day.Weekday())+6)%7 + 1
		if s.Frequency == "weekly" && dow != s.Weekday {
			continue
		}
		if s.Frequency == "monthly" && day.Day() != s.DayOfMonth {
			continue
		}
		at := time.Date(day.Year(), day.Month(), day.Day(), s.Hour, 0, 0, 0, loc)
		if at.After(after) {
			return at.UTC(), nil
		}
	}
	return time.Time{}, errors.New("no next run found")
}

var (
	slackHook = regexp.MustCompile(`^https://hooks\.slack\.com/services/[A-Za-z0-9/_-]+$`)
	emailRe   = regexp.MustCompile(`^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$`)
	hookTail  = regexp.MustCompile(`/[^/]{6,}$`)
)

type sub struct {
	ID, ProjectID, TargetID int64
	TargetType, Frequency   string
	Hour, Weekday, DOM      int
	Channel                 string
	Recipients              []string
	Webhook                 string
}

const subCols = `id, project_id, target_type, target_id, frequency, hour, weekday, day_of_month, channel, recipients, webhook_url, next_run_at, last_sent_at, last_error, failures, owner_name, deleted_at, created_at, updated_at`

func subOut(sc scanner) (map[string]any, *sub, error) {
	var s sub
	var rec, next, created, updated string
	var hook, last, lerr, owner, del sql.NullString
	var failures int
	if err := sc.Scan(&s.ID, &s.ProjectID, &s.TargetType, &s.TargetID, &s.Frequency, &s.Hour, &s.Weekday, &s.DOM, &s.Channel, &rec, &hook, &next, &last, &lerr, &failures, &owner, &del, &created, &updated); err != nil {
		return nil, nil, err
	}
	json.Unmarshal([]byte(rec), &s.Recipients)
	if s.Recipients == nil {
		s.Recipients = []string{}
	}
	s.Webhook = openHook(hook.String)
	ns := func(n sql.NullString) any {
		if n.Valid {
			return n.String
		}
		return nil
	}
	var masked any
	if hook.Valid && hook.String != "" {
		masked = hookTail.ReplaceAllString(hook.String, "/…")
	}
	return map[string]any{"id": s.ID, "project_id": s.ProjectID, "target_type": s.TargetType, "target_id": s.TargetID, "frequency": s.Frequency, "hour": s.Hour,
		"weekday": s.Weekday, "day_of_month": s.DOM, "channel": s.Channel, "recipients": s.Recipients, "webhook_url": masked, "next_run_at": next,
		"last_sent_at": ns(last), "last_error": ns(lerr), "failures": failures, "owner_name": ns(owner), "deleted_at": ns(del), "created_at": created, "updated_at": updated}, &s, nil
}

func (a *API) listSubs(w http.ResponseWriter, r *http.Request) {
	q := `SELECT ` + subCols + ` FROM subscriptions WHERE project_id = ? AND deleted_at IS NULL`
	args := []any{pid(r)}
	if tt, ti := r.URL.Query().Get("target_type"), r.URL.Query().Get("target_id"); tt != "" && ti != "" {
		q += ` AND target_type = ? AND target_id = ?`
		args = append(args, tt, ti)
	}
	rows, err := a.DB.QueryContext(r.Context(), q+` ORDER BY created_at`, args...)
	if err != nil {
		send(w, 500, problem("internal", "Subscriptions could not be read."))
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		if m, _, err := subOut(rows); err == nil {
			list = append(list, m)
		}
	}
	send(w, 200, map[string]any{"subscriptions": list, "email_ready": a.EmailReady && a.Mail != nil})
}

func (a *API) createSub(w http.ResponseWriter, r *http.Request) {
	var b struct {
		TargetType string `json:"target_type"`
		TargetID   any    `json:"target_id"`
		Frequency  string `json:"frequency"`
		Hour       any    `json:"hour"`
		Weekday    any    `json:"weekday"`
		DayOfMonth any    `json:"day_of_month"`
		Channel    string `json:"channel"`
		Recipients []any  `json:"recipients"`
		WebhookURL any    `json:"webhook_url"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&b)
	if b.TargetType != "dashboard" && b.TargetType != "insight" {
		send(w, 400, problem("invalid_target", "Send a dashboard or an insight."))
		return
	}
	if b.Frequency != "daily" && b.Frequency != "weekly" && b.Frequency != "monthly" {
		send(w, 400, problem("invalid_frequency", "Pick daily, weekly or monthly.", "frequency"))
		return
	}
	hour, okH := whole(b.Hour)
	if !okH || hour < 0 || hour > 23 {
		send(w, 400, problem("invalid_hour", "Pick an hour.", "hour"))
		return
	}
	weekday, dom := 1, 1
	if b.Weekday != nil {
		weekday, _ = whole(b.Weekday)
	}
	if b.DayOfMonth != nil {
		dom, _ = whole(b.DayOfMonth)
	}
	if weekday < 1 || weekday > 7 || dom < 1 || dom > 28 {
		send(w, 400, problem("invalid_day", "Pick a day."))
		return
	}
	recipients := []string{}
	var hook any
	switch b.Channel {
	case "email":
		for _, e := range b.Recipients {
			v := strings.ToLower(strings.TrimSpace(fmt.Sprint(e)))
			if v != "" && !contains(recipients, v) {
				recipients = append(recipients, v)
			}
		}
		ok := len(recipients) > 0 && len(recipients) <= 50
		for _, e := range recipients {
			ok = ok && emailRe.MatchString(e)
		}
		if !ok {
			send(w, 400, problem("invalid_recipients", "Add up to 50 email addresses, separated by commas.", "recipients"))
			return
		}
	case "slack":
		h := ""
		if b.WebhookURL != nil {
			h = strings.TrimSpace(fmt.Sprint(b.WebhookURL))
		}
		if !slackHook.MatchString(h) {
			send(w, 400, problem("invalid_webhook", "Paste a Slack incoming webhook address. It starts with https://hooks.slack.com/services/.", "webhook_url"))
			return
		}
		hook = sealHook(h)
	default:
		send(w, 400, problem("invalid_channel", "Send by email or to Slack."))
		return
	}
	target, _ := whole(b.TargetID)
	table := "insights"
	if b.TargetType == "dashboard" {
		table = "dashboards"
	}
	var one int
	if a.DB.QueryRowContext(r.Context(), `SELECT 1 FROM `+table+` WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, pid(r), target).Scan(&one) != nil {
		send(w, 404, problem("not_found", "That "+b.TargetType+" does not exist."))
		return
	}
	tz, _ := a.projectZone(r.Context(), pid(r))
	next, err := NextRun(Sched{b.Frequency, hour, weekday, dom}, tz, time.Now())
	if err != nil {
		send(w, 400, problem("invalid_day", "Pick a day."))
		return
	}
	rec, _ := json.Marshal(recipients)
	t := iso(now())
	res, err := a.DB.ExecContext(r.Context(), `INSERT INTO subscriptions (project_id, target_type, target_id, frequency, hour, weekday, day_of_month, channel, recipients, webhook_url, next_run_at, owner_name, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, pid(r), b.TargetType, target, b.Frequency, hour, weekday, dom, b.Channel, string(rec), hook, iso(next), a.who(r), t, t)
	if err != nil {
		send(w, 500, problem("internal", "The subscription could not be saved."))
		return
	}
	id, _ := res.LastInsertId()
	m, _, err := subOut(a.DB.QueryRowContext(r.Context(), `SELECT `+subCols+` FROM subscriptions WHERE id = ?`, id))
	if err != nil {
		send(w, 500, problem("internal", "The subscription could not be read."))
		return
	}
	send(w, 200, m)
}

func whole(v any) (int, bool) {
	switch x := v.(type) {
	case float64:
		return int(x), x == float64(int(x))
	case string:
		var n int
		_, err := fmt.Sscan(x, &n)
		return n, err == nil
	}
	return 0, false
}

func (a *API) deleteSub(w http.ResponseWriter, r *http.Request) {
	res, err := a.DB.ExecContext(r.Context(), `UPDATE subscriptions SET deleted_at = ? WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, iso(now()), pid(r), num(r, "sid"))
	if n, _ := rowsOf(res, err); n == 0 {
		send(w, 404, problem("not_found", "That subscription does not exist."))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// testSub sends one now, to check it works; the error comes back in words
func (a *API) testSub(w http.ResponseWriter, r *http.Request) {
	_, s, err := subOut(a.DB.QueryRowContext(r.Context(), `SELECT `+subCols+` FROM subscriptions WHERE project_id = ? AND id = ? AND deleted_at IS NULL`, pid(r), num(r, "sid")))
	if err != nil {
		send(w, 404, problem("not_found", "That subscription does not exist."))
		return
	}
	if err := a.deliver(r.Context(), s); err != nil {
		send(w, 502, problem("send_failed", err.Error()))
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE subscriptions SET last_sent_at = ?, last_error = NULL WHERE id = ?`, iso(now()), s.ID)
	send(w, 200, map[string]bool{"ok": true})
}

/* ── delivery ── */

func (a *API) deliver(ctx context.Context, s *sub) error {
	b, err := a.buildReport(ctx, s.ProjectID, s.TargetType, s.TargetID)
	if err != nil {
		return err
	}
	lines := []string{}
	for _, i := range b.Items {
		if i.Deleted {
			lines = append(lines, i.Name+": insight deleted")
		} else {
			lines = append(lines, i.Name+": "+i.Value+", "+i.Label)
		}
	}
	if s.Channel == "email" {
		if !a.EmailReady || a.Mail == nil {
			return errors.New("Email is not set up on this server. Start it with --smtp-url (and --smtp-from) and try again.")
		}
		summary := ""
		if b.Summary != "" {
			summary = b.Summary + "\n\n"
		}
		text := fmt.Sprintf("%s\n%s, %s\n\n%s%s\n\nOpen it: %s\n", b.Title, b.Project, b.When, summary, strings.Join(lines, "\n"), b.Link)
		var h strings.Builder
		fmt.Fprintf(&h, `<div style="font-family:Helvetica,Arial,sans-serif;color:#1d2433;max-width:640px"><h2 style="margin:0 0 4px;font-size:20px">%s</h2><p style="margin:0 0 12px;color:#6b7385">%s, %s</p>`, esc(b.Title), esc(b.Project), esc(b.When))
		if b.Summary != "" {
			fmt.Fprintf(&h, `<p style="margin:0 0 16px;line-height:1.55;color:#3b4252">%s</p>`, esc(b.Summary))
		}
		// the numbers as a table: mail clients do not show SVG, and they all read HTML
		h.WriteString(`<table cellpadding="0" cellspacing="0" style="width:100%;border-collapse:collapse;border:1px solid #e3e6ec;border-radius:12px">`)
		for k, i := range b.Items {
			top := ""
			if k > 0 {
				top = "border-top:1px solid #e3e6ec;"
			}
			fmt.Fprintf(&h, `<tr><td style="%spadding:14px 16px"><div style="font-size:14px;color:#6b7385">%s</div><div style="font-size:24px;font-weight:600;margin:2px 0">%s</div><div style="font-size:13px;color:#6b7385">%s</div></td></tr>`, top, esc(i.Name), esc(i.Value), esc(i.Label))
		}
		fmt.Fprintf(&h, `</table><p><a href="%s" style="color:#2f6fe4">Open in the app</a></p>`, esc(b.Link))
		if s.Frequency == "weekly" && a.Cards != nil {
			if button, line, at := a.Cards(ctx, s.ProjectID); button != "" {
				label := "Share this week"
				if line != "" {
					button, label = at, "Make the card"
					fmt.Fprintf(&h, `<p style="margin:20px 0 10px;color:#3b4252">%s</p>`, esc(line))
					text += "\n" + line + "\n"
				}
				fmt.Fprintf(&h, `<p><a href="%s" style="display:inline-block;padding:10px 20px;border-radius:999px;background:#1d2433;color:#ffffff;font-weight:600;font-size:14px;text-decoration:none">%s</a></p>`, esc(button), label)
				text += "\n" + label + ": " + button + "\n"
			}
		}
		h.WriteString("</div>")
		return a.Mail(ctx, s.Recipients, b.Title+", "+b.When, text, h.String())
	}
	if !slackHook.MatchString(s.Webhook) {
		return errors.New("The Slack webhook address is not valid.")
	}
	bullets := []string{}
	for _, l := range lines {
		bullets = append(bullets, "• "+l)
	}
	msg := map[string]any{
		"text": b.Title + ": " + strings.Join(lines, "; "),
		"blocks": []any{
			map[string]any{"type": "header", "text": map[string]any{"type": "plain_text", "text": cut(b.Title, 150)}},
			map[string]any{"type": "context", "elements": []any{map[string]any{"type": "mrkdwn", "text": b.Project + ", " + b.When}}},
			map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": cut(strings.Join(bullets, "\n"), 2900)}},
			map[string]any{"type": "actions", "elements": []any{map[string]any{"type": "button", "text": map[string]any{"type": "plain_text", "text": "Open in the app"}, "url": b.Link}}},
		},
	}
	body, _ := json.Marshal(msg)
	c := a.HTTP
	if c == nil {
		c = safehttp.Client(safehttp.Options{Timeout: 15 * time.Second, WebPorts: true})
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", s.Webhook, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("Slack could not be reached: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		t, _ := io.ReadAll(io.LimitReader(res.Body, 200))
		return fmt.Errorf("Slack answered %d: %s", res.StatusCode, t)
	}
	return nil
}

/* ── scheduler ── */

// Start runs the scheduler until ctx ends.
func (a *API) Start(ctx context.Context) {
	go func() {
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			a.tick(ctx, time.Now())
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// retry waits between tries: 1 and 2 minutes (exponential from 60 s, as the Node queue)
var retry = []time.Duration{time.Minute, 2 * time.Minute}

func (a *API) tick(ctx context.Context, at time.Time) []int64 {
	rows, err := a.DB.QueryContext(ctx, `SELECT `+subCols+` FROM subscriptions WHERE deleted_at IS NULL AND next_run_at <= ? ORDER BY next_run_at LIMIT 100`, iso(at))
	if err != nil {
		return nil
	}
	var due []*sub
	for rows.Next() {
		if _, s, err := subOut(rows); err == nil {
			due = append(due, s)
		}
	}
	rows.Close()
	var sent []int64
	for _, s := range due {
		tz, _ := a.projectZone(ctx, s.ProjectID)
		next, err := NextRun(Sched{s.Frequency, s.Hour, s.Weekday, s.DOM}, tz, at)
		if err != nil {
			continue
		}
		// move it on first, so a restart never sends twice
		if n, _ := rowsOf(a.DB.ExecContext(ctx, `UPDATE subscriptions SET next_run_at = ? WHERE id = ? AND next_run_at <= ?`, iso(next), s.ID, iso(at))); n == 0 {
			continue
		}
		sent = append(sent, s.ID)
		go a.sendWithRetries(ctx, s)
	}
	return sent
}

func (a *API) sendWithRetries(ctx context.Context, s *sub) {
	var err error
	for try := 0; try <= len(retry); try++ {
		if try > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(retry[try-1]):
			}
		}
		if err = a.deliver(ctx, s); err == nil {
			a.DB.ExecContext(ctx, `UPDATE subscriptions SET last_sent_at = ?, last_error = NULL, failures = 0 WHERE id = ?`, iso(now()), s.ID)
			return
		}
	}
	a.DB.ExecContext(ctx, `UPDATE subscriptions SET last_error = ?, failures = failures + 1 WHERE id = ?`, cut(err.Error(), 500), s.ID)
	slog.Warn("subscription failed 3 times", "id", s.ID, "error", err)
}

/* A Slack webhook address is a secret: whoever has it can post to the channel. It is kept sealed
 * with the instance key (security PRD 5.1, B8); rows saved before that stay readable. */

// Seal and Open are set at start from the instance's sealer.
var Seal func(plain string) []byte
var Open func(sealed []byte) (string, error)

func sealHook(h string) string {
	if h == "" || Seal == nil {
		return h
	}
	return "sealed:" + base64.StdEncoding.EncodeToString(Seal(h))
}

func openHook(h string) string {
	rest, ok := strings.CutPrefix(h, "sealed:")
	if !ok || Open == nil {
		return h
	}
	b, err := base64.StdEncoding.DecodeString(rest)
	if err != nil {
		return ""
	}
	v, err := Open(b)
	if err != nil {
		return ""
	}
	return v
}
