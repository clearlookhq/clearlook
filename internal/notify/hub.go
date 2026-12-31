// Package notify is the notification hub (PRD 28.3): every product sends a Signal, and the hub
// alone decides who hears about it, when and how.
//
//	signal → alert      one alert per problem: repeats while it is open only count; a resolved
//	                    alert that fires again within 5 minutes reopens instead of duplicating;
//	                    more than 4 changes in 30 minutes is flapping: one notice, then quiet
//	alert → route       v0.1: the project's shared channels at or above their severity
//	route → deliveries  one notifications row per channel; a loop sends due rows every 5 s and
//	                    retries on the 28.10 schedule (now, 30 s, 2 min, 10 min, 30 min, 2 h, 6 h, 12 h)
//	reminders           unacknowledged critical alerts are re-sent every 30 minutes, 3 times at most
//	acknowledge         from the app or a signed one-tap link in any message; the first one wins
package notify

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

const (
	reopenWithin   = 5 * time.Minute
	flapChanges    = 4
	flapWindow     = 30 * time.Minute
	renotifyEvery  = 30 * time.Minute
	renotifyMax    = 3
	actionLinkLife = 7 * 24 * time.Hour
)

var retrySchedule = []time.Duration{0, 30 * time.Second, 2 * time.Minute, 10 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour}

// Signal is what a product sends the hub.
type Signal struct {
	ProjectID int64
	Source    string // uptime | errors | analytics | security | platform
	SourceRef string // e.g. the monitor id
	DedupKey  string
	Severity  string // critical | warning | info
	Firing    bool   // false = the problem is over
	Title     string
	Summary   string
	Link      string // path in the app, e.g. /p/1/uptime/mon_x
	// Digest is a summary, not a problem (the weekly links summary, Deep Links DL-43): sent once to
	// the chat and email Places whatever their lowest severity, never to pagers or phones, and kept
	// closed so it never waits in the bell to be acknowledged. DedupKey keeps it to one per period.
	Digest bool
}

type Hub struct {
	Meta    store.MetaStore
	Sealer  *Sealer
	BaseURL string
	Mail    SMTP
	// Push delivers to people's phones (internal/push); nil leaves "push" channels failing politely
	Push func(ctx context.Context, userIDs []int64, title, body, link, tag, ack string, critical bool) (int, error)
	// Slack is this server's Slack app, for "Add to Slack"; empty keeps pasting a webhook
	Slack SlackApp
	who   func(*http.Request) int64
	wake  chan struct{}
}

// sendTo sends through one channel; "push" goes to the people's phones, the rest through Send.
func (h *Hub) sendTo(ctx context.Context, ch Channel, m Message) (Reply, error) {
	if ch.Kind != "push" {
		return Send(ctx, ch, m, h.Mail)
	}
	if h.Push == nil {
		return Reply{Permanent: true}, errors.New("phone push is not available on this server")
	}
	var ids []int64
	if list, ok := ch.Config["user_ids"].([]any); ok {
		for _, v := range list {
			if f, ok := v.(float64); ok && f > 0 {
				ids = append(ids, int64(f))
			}
		}
	}
	body := m.Summary
	if m.Event == "alert.resolved" {
		body = "Resolved. " + body
	}
	n, err := h.Push(ctx, ids, m.headline(), body, m.Link, m.DedupKey, m.AckURL, m.Severity == "critical")
	if err != nil {
		return Reply{}, err
	}
	return Reply{Status: 201, Body: fmt.Sprintf("sent to %d phone(s)", n)}, nil
}

func now() time.Time           { return time.Now().UTC() }
func iso(t time.Time) string   { return t.UTC().Format(time.RFC3339Nano) }
func parse(s string) time.Time { t, _ := time.Parse(time.RFC3339Nano, s); return t }

func newID(prefix string) string {
	b := make([]byte, 10)
	rand.Read(b)
	return prefix + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))[:16]
}

func (h *Hub) db() *sql.DB { return h.Meta.DB() }

func (h *Hub) poke() {
	if h.wake == nil {
		return
	}
	select {
	case h.wake <- struct{}{}:
	default:
	}
}

// Emit takes a signal from a product.
func (h *Hub) Emit(ctx context.Context, s Signal) {
	var err error
	if s.Digest {
		err = h.digest(ctx, s)
	} else if s.Firing {
		err = h.fire(ctx, s)
	} else {
		err = h.resolve(ctx, s.ProjectID, s.DedupKey, "auto", s.Summary)
	}
	if err != nil {
		slog.Error("notify: signal not recorded", "key", s.DedupKey, "err", err)
	}
	h.poke()
}

func (h *Hub) event(ctx context.Context, tx *sql.Tx, alertID, kind, actor, via string, detail any) {
	d, _ := json.Marshal(detail)
	tx.ExecContext(ctx, `INSERT INTO alert_events (id, alert_id, at, kind, actor, via, detail_json) VALUES (?, ?, ?, ?, ?, ?, ?)`, newID("aev_"), alertID, iso(now()), kind, actor, via, string(d))
}

func (h *Hub) fire(ctx context.Context, s Signal) error {
	return h.Meta.Tx(ctx, func(tx *sql.Tx) error {
		t := now()
		var id, status string
		err := tx.QueryRowContext(ctx, `SELECT id, status FROM alerts WHERE project_id = ? AND dedup_key = ? AND status <> 'resolved'`, s.ProjectID, s.DedupKey).Scan(&id, &status)
		if err == nil {
			// still open: count it, tell nobody (28.8)
			tx.ExecContext(ctx, `UPDATE alerts SET count = count + 1, last_at = ?, summary = ? WHERE id = ?`, iso(t), s.Summary, id)
			h.event(ctx, tx, id, "refired", "system", "", map[string]string{"summary": s.Summary})
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		links, _ := json.Marshal(map[string]string{"source": s.Link})
		// fired again soon after it was fixed: reopen the same alert
		var resolvedAt string
		err = tx.QueryRowContext(ctx, `SELECT id, resolved_at FROM alerts WHERE project_id = ? AND dedup_key = ? AND status = 'resolved' ORDER BY resolved_at DESC LIMIT 1`, s.ProjectID, s.DedupKey).Scan(&id, &resolvedAt)
		reopen := err == nil && t.Sub(parse(resolvedAt)) < reopenWithin
		if reopen {
			tx.ExecContext(ctx, `UPDATE alerts SET status = 'triggered', count = count + 1, last_at = ?, summary = ?, resolved_at = NULL, resolve_reason = NULL, ack_by = NULL, ack_at = NULL WHERE id = ?`, iso(t), s.Summary, id)
			h.event(ctx, tx, id, "reopened", "system", "", nil)
			tx.ExecContext(ctx, `UPDATE inbox_state SET archived_at = NULL WHERE alert_id = ?`, id) // back in the bell
		} else {
			id = newID("alt_")
			if _, err := tx.ExecContext(ctx, `INSERT INTO alerts (id, project_id, source, source_ref, dedup_key, severity, status, title, summary, links_json, first_at, last_at)
				VALUES (?, ?, ?, ?, ?, ?, 'triggered', ?, ?, ?, ?, ?)`, id, s.ProjectID, s.Source, s.SourceRef, s.DedupKey, s.Severity, s.Title, s.Summary, string(links), iso(t), iso(t)); err != nil {
				return err
			}
			h.event(ctx, tx, id, "fired", "system", "", map[string]string{"summary": s.Summary})
		}
		// flapping: too many changes lately means one notice, then quiet until it settles
		var changes int
		tx.QueryRowContext(ctx, `SELECT count(*) FROM alert_events WHERE alert_id = ? AND kind IN ('fired','reopened','resolved') AND at > ?`, id, iso(t.Add(-flapWindow))).Scan(&changes)
		var flapping int
		tx.QueryRowContext(ctx, `SELECT flapping FROM alerts WHERE id = ?`, id).Scan(&flapping)
		if changes > flapChanges {
			if flapping == 1 {
				return nil
			}
			tx.ExecContext(ctx, `UPDATE alerts SET flapping = 1 WHERE id = ?`, id)
			h.event(ctx, tx, id, "flapping", "system", "", nil)
			return h.queue(ctx, tx, id, s.ProjectID, s.Severity, "alert.flapping", "instant")
		}
		// muted from a message ("Mute this"): recorded, nobody told until the day is up
		var muted int
		tx.QueryRowContext(ctx, `SELECT count(*) FROM alerts WHERE project_id = ? AND dedup_key = ? AND snoozed_until > ?`, s.ProjectID, s.DedupKey, iso(t)).Scan(&muted)
		if muted > 0 {
			return nil
		}
		if s.Severity == "critical" {
			tx.ExecContext(ctx, `UPDATE alerts SET next_renotify_at = ?, renotified = 0 WHERE id = ?`, iso(t.Add(renotifyEvery)), id)
		}
		return h.queue(ctx, tx, id, s.ProjectID, s.Severity, "alert.triggered", "instant")
	})
}

// digest records a summary as a closed alert and sends it once (DedupKey: once per period)
func (h *Hub) digest(ctx context.Context, s Signal) error {
	return h.Meta.Tx(ctx, func(tx *sql.Tx) error {
		var n int
		tx.QueryRowContext(ctx, `SELECT count(*) FROM alerts WHERE project_id = ? AND dedup_key = ?`, s.ProjectID, s.DedupKey).Scan(&n)
		if n > 0 {
			return nil // this period's summary went already
		}
		t := iso(now())
		id := newID("alt_")
		links, _ := json.Marshal(map[string]string{"source": s.Link})
		if _, err := tx.ExecContext(ctx, `INSERT INTO alerts (id, project_id, source, source_ref, dedup_key, severity, status, title, summary, links_json, first_at, last_at, resolved_at, resolve_reason)
			VALUES (?, ?, ?, ?, ?, 'info', 'resolved', ?, ?, ?, ?, ?, ?, 'digest')`, id, s.ProjectID, s.Source, s.SourceRef, s.DedupKey, s.Title, s.Summary, string(links), t, t, t); err != nil {
			return err
		}
		h.event(ctx, tx, id, "digest", "system", "", nil)
		rows, err := tx.QueryContext(ctx, `SELECT id FROM notify_channels WHERE project_id = ? AND status <> 'disabled' AND kind NOT IN ('pagerduty','push')`, s.ProjectID)
		if err != nil {
			return err
		}
		var ids []string
		for rows.Next() {
			var c string
			if rows.Scan(&c) == nil {
				ids = append(ids, c)
			}
		}
		rows.Close()
		for _, c := range ids {
			if _, err := tx.ExecContext(ctx, `INSERT INTO notifications (id, alert_id, channel_id, purpose, event, status, next_attempt_at, created_at) VALUES (?, ?, ?, 'update', 'digest', 'queued', ?, ?)`,
				newID("ntf_"), id, c, t, t); err != nil {
				return err
			}
		}
		return nil
	})
}

func (h *Hub) resolve(ctx context.Context, projectID int64, key, reason, summary string) error {
	return h.Meta.Tx(ctx, func(tx *sql.Tx) error {
		var id, sev string
		var flapping int
		if err := tx.QueryRowContext(ctx, `SELECT id, severity, flapping FROM alerts WHERE project_id = ? AND dedup_key = ? AND status <> 'resolved'`, projectID, key).Scan(&id, &sev, &flapping); err != nil {
			return nil // nothing open: nothing to say
		}
		tx.ExecContext(ctx, `UPDATE alerts SET status = 'resolved', resolved_at = ?, resolve_reason = ?, next_renotify_at = NULL, summary = coalesce(?, summary) WHERE id = ?`, iso(now()), reason, nullable(summary), id)
		h.event(ctx, tx, id, "resolved", "system", "", map[string]string{"reason": reason})
		if flapping == 1 {
			return nil // a flapping alert stays quiet; it settles when it holds for 10 minutes
		}
		return h.queue(ctx, tx, id, projectID, sev, "alert.resolved", "update")
	})
}

// queue makes one delivery row per channel that wants this severity.
func (h *Hub) queue(ctx context.Context, tx *sql.Tx, alertID string, projectID int64, severity, event, purpose string) error {
	rank := map[string]int{"info": 1, "warning": 2, "critical": 3}
	rows, err := tx.QueryContext(ctx, `SELECT id, min_severity FROM notify_channels WHERE project_id = ? AND status <> 'disabled'`, projectID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id, min string
		rows.Scan(&id, &min)
		if rank[severity] >= rank[min] {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, ch := range ids {
		if _, err := tx.ExecContext(ctx, `INSERT INTO notifications (id, alert_id, channel_id, purpose, event, status, next_attempt_at, created_at) VALUES (?, ?, ?, ?, ?, 'queued', ?, ?)`,
			newID("ntf_"), alertID, ch, purpose, event, iso(now()), iso(now())); err != nil {
			return err
		}
	}
	return nil
}

// Run sends due deliveries and reminders until ctx ends.
func (h *Hub) Run(ctx context.Context) {
	h.wake = make(chan struct{}, 1)
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		h.reminders(ctx)
		h.deliver(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-h.wake:
		}
	}
}

func (h *Hub) reminders(ctx context.Context) {
	rows, err := h.db().QueryContext(ctx, `SELECT id, project_id, severity, renotified FROM alerts WHERE status = 'triggered' AND next_renotify_at IS NOT NULL AND next_renotify_at <= ?`, iso(now()))
	if err != nil {
		return
	}
	type due struct {
		id, sev string
		pid     int64
		n       int
	}
	var list []due
	for rows.Next() {
		var d due
		rows.Scan(&d.id, &d.pid, &d.sev, &d.n)
		list = append(list, d)
	}
	rows.Close()
	for _, d := range list {
		h.Meta.Tx(ctx, func(tx *sql.Tx) error {
			next := any(iso(now().Add(renotifyEvery)))
			if d.n+1 >= renotifyMax {
				next = nil
			}
			tx.ExecContext(ctx, `UPDATE alerts SET renotified = renotified + 1, next_renotify_at = ? WHERE id = ?`, next, d.id)
			return h.queue(ctx, tx, d.id, d.pid, d.sev, "alert.reminder", "reminder")
		})
	}
}

func (h *Hub) deliver(ctx context.Context) {
	rows, err := h.db().QueryContext(ctx, `SELECT n.id, n.alert_id, n.channel_id, n.event, n.attempts FROM notifications n WHERE n.status = 'queued' AND n.next_attempt_at <= ? ORDER BY n.next_attempt_at LIMIT 50`, iso(now()))
	if err != nil {
		return
	}
	type job struct {
		id, alert, channel, event string
		attempts                  int
	}
	var jobs []job
	for rows.Next() {
		var j job
		var alert sql.NullString
		rows.Scan(&j.id, &alert, &j.channel, &j.event, &j.attempts)
		j.alert = alert.String
		jobs = append(jobs, j)
	}
	rows.Close()
	for _, j := range jobs {
		ch, err := h.channel(ctx, j.channel)
		if err != nil {
			h.db().ExecContext(ctx, `UPDATE notifications SET status = 'failed', last_error = ? WHERE id = ?`, "the channel is gone", j.id)
			continue
		}
		msg, skip, err := h.message(ctx, j.alert, j.event)
		if err != nil {
			h.db().ExecContext(ctx, `UPDATE notifications SET status = 'failed', last_error = ? WHERE id = ?`, err.Error(), j.id)
			continue
		}
		if skip != "" {
			// acknowledged or resolved before a reminder went out: nobody needs it now
			h.db().ExecContext(ctx, `UPDATE notifications SET status = 'suppressed', suppress_reason = ? WHERE id = ?`, skip, j.id)
			continue
		}
		reply, err := h.sendTo(ctx, ch, msg)
		h.record(ctx, j.id, j.alert, ch, j.attempts+1, reply, err)
	}
}

func (h *Hub) record(ctx context.Context, id, alertID string, ch Channel, attempts int, reply Reply, sendErr error) {
	body := reply.Body
	if len(body) > 2048 {
		body = body[:2048]
	}
	if sendErr == nil {
		h.db().ExecContext(ctx, `UPDATE notifications SET status = 'sent', attempts = ?, sent_at = ?, provider_reply = ?, last_error = NULL WHERE id = ?`, attempts, iso(now()), body, id)
		h.db().ExecContext(ctx, `UPDATE notify_channels SET status = 'ok', failing_since = NULL, last_error = NULL, last_sent_at = ? WHERE id = ? AND status <> 'disabled'`, iso(now()), ch.ID)
		if alertID != "" {
			h.Meta.Tx(ctx, func(tx *sql.Tx) error {
				h.event(ctx, tx, alertID, "notified", "system", ch.Kind, map[string]string{"channel": ch.Name})
				return nil
			})
		}
		return
	}
	msg := Plain(ch.Kind, reply, sendErr)
	if reply.Permanent || attempts >= len(retrySchedule) {
		h.db().ExecContext(ctx, `UPDATE notifications SET status = 'failed', attempts = ?, provider_reply = ?, last_error = ? WHERE id = ?`, attempts, body, msg, id)
	} else {
		h.db().ExecContext(ctx, `UPDATE notifications SET attempts = ?, next_attempt_at = ?, provider_reply = ?, last_error = ? WHERE id = ?`, attempts, iso(now().Add(retrySchedule[attempts])), body, msg, id)
	}
	h.db().ExecContext(ctx, `UPDATE notify_channels SET status = CASE WHEN status = 'disabled' THEN status ELSE 'failing' END, failing_since = coalesce(failing_since, ?), last_error = ? WHERE id = ?`, iso(now()), msg, ch.ID)
	slog.Warn("notify: delivery failed", "channel", ch.Name, "attempt", attempts, "err", msg)
}

// Plain says what went wrong and what to do, in the channel's terms (28.6).
func Plain(kind string, r Reply, err error) string {
	name := map[string]string{"slack_webhook": "Slack", "discord": "Discord", "teams": "Teams", "google_chat": "Google Chat", "telegram_bot": "Telegram", "ntfy": "ntfy", "webhook": "Your endpoint", "email": "Email", "pagerduty": "PagerDuty"}[kind]
	switch {
	case r.Status == 404 || r.Status == 410:
		return fmt.Sprintf("%s says this address was deleted. Make a new one and paste it here.", name)
	case r.Status == 401 || r.Status == 403:
		return fmt.Sprintf("%s refused us. Check the token or address and paste it again.", name)
	case r.Status == 429:
		return fmt.Sprintf("%s asked us to slow down. We will retry.", name)
	case r.Status >= 500:
		return fmt.Sprintf("%s had a problem on its side (%d). We will retry.", name, r.Status)
	case err != nil && kind == "email":
		return err.Error()
	case err != nil:
		return fmt.Sprintf("We could not reach %s: %v", name, err)
	}
	return "Unknown problem."
}

func (h *Hub) channel(ctx context.Context, id string) (Channel, error) {
	var c Channel
	var cfg string
	var sealed []byte
	if err := h.db().QueryRowContext(ctx, `SELECT id, kind, name, config_json, secret_enc FROM notify_channels WHERE id = ?`, id).Scan(&c.ID, &c.Kind, &c.Name, &cfg, &sealed); err != nil {
		return c, err
	}
	json.Unmarshal([]byte(cfg), &c.Config)
	if len(sealed) > 0 {
		s, err := h.Sealer.Open(sealed)
		if err != nil {
			return c, errors.New("the channel's secret cannot be read; was instance.key replaced?")
		}
		c.Secret = s
	}
	return c, nil
}

// message builds the words for one delivery; skip is set when it should not go out any more.
func (h *Hub) message(ctx context.Context, alertID, event string) (Message, string, error) {
	m := Message{Event: event}
	if alertID == "" {
		return m, "", nil
	}
	var status, links, first string
	err := h.db().QueryRowContext(ctx, `SELECT project_id, severity, status, source, title, coalesce(summary, ''), dedup_key, count, first_at, links_json FROM alerts WHERE id = ?`, alertID).
		Scan(&m.ProjectID, &m.Severity, &status, &m.Source, &m.Title, &m.Summary, &m.DedupKey, &m.Count, &first, &links)
	if err != nil {
		return m, "", err
	}
	if event == "alert.reminder" && status != "triggered" {
		return m, status, nil
	}
	m.AlertID, m.Status, m.FirstAt = alertID, status, parse(first)
	base := strings.TrimSuffix(h.BaseURL, "/")
	m.Link = fmt.Sprintf("%s/p/%d/alerts/%s", base, m.ProjectID, alertID)
	if event == "alert.flapping" {
		m.Title = "Flapping: " + m.Title
		m.Summary = "It keeps going down and up. We will stay quiet until it settles for 10 minutes."
	}
	if status != "resolved" {
		tok, err := h.ActionToken(ctx, alertID, "ack")
		if err == nil {
			m.AckURL = base + "/a/" + tok
		}
		if tok, err := h.ActionToken(ctx, alertID, "mute"); err == nil {
			m.MuteURL = base + "/a/" + tok
		}
	}
	m.InvestigateURL, m.ReplayURL, m.AskURL = followUps(base, m, links)
	if event == "digest" && m.InvestigateURL != "" {
		m.Link = m.InvestigateURL // a summary opens on its page, not as an alert
	}
	return m, "", nil
}

// followUps: the page the alert is about (its source's own link, else the alert), recordings
// from around when it started (sources where visitors see the problem), and the alert handed to
// the person's own Claude with Clearlook's tools (no model keys in Clearlook)
func followUps(base string, m Message, linksJSON string) (investigate, replay, ask string) {
	var l map[string]string
	json.Unmarshal([]byte(linksJSON), &l)
	investigate = m.Link
	if src := l["source"]; strings.HasPrefix(src, "/") {
		investigate = base + src
	} else if strings.HasPrefix(src, "https://") || strings.HasPrefix(src, "http://") {
		investigate = src
	}
	switch m.Source {
	case "errors":
		replay = fmt.Sprintf("%s/p/%d/replays?show=errors&days=1", base, m.ProjectID)
	case "analytics", "rules":
		replay = fmt.Sprintf("%s/p/%d/replays?days=1", base, m.ProjectID)
	}
	q := fmt.Sprintf("In Clearlook, for the project with id %d: investigate alert %s (%s). What changed, since when, and what should I check first? Use the Clearlook tools and give each number with its link.", m.ProjectID, m.AlertID, m.Title)
	ask = "https://claude.ai/new?q=" + url.QueryEscape(q)
	return
}

// MuteFor is how long "Mute this" silences an alert, and the same alert firing again
const MuteFor = 24 * time.Hour

// Mute silences an alert for a day: no reminders, and no new message if it fires again meanwhile.
func (h *Hub) Mute(ctx context.Context, alertID, via string) (bool, error) {
	var changed bool
	err := h.Meta.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE alerts SET snoozed_until = ?, next_renotify_at = NULL WHERE id = ? AND status <> 'resolved'`, iso(now().Add(MuteFor)), alertID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		changed = n > 0
		if changed {
			h.event(ctx, tx, alertID, "snoozed", "", via, map[string]string{"until": iso(now().Add(MuteFor))})
		}
		return nil
	})
	return changed, err
}

// ActionToken makes a signed one-tap link token for an alert action (stored as a hash).
func (h *Hub) ActionToken(ctx context.Context, alertID, action string) (string, error) {
	b := make([]byte, 18)
	rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(tok))
	_, err := h.db().ExecContext(ctx, `INSERT INTO action_tokens (token_hash, alert_id, action, expires_at) VALUES (?, ?, ?, ?)`, sum[:], alertID, action, iso(now().Add(actionLinkLife)))
	return tok, err
}

// Ack acknowledges an open alert; the first acknowledgement wins (28.9).
func (h *Hub) Ack(ctx context.Context, alertID string, userID int64, via string) (bool, error) {
	var changed bool
	err := h.Meta.Tx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE alerts SET status = 'acknowledged', ack_by = ?, ack_at = ?, ack_via = ?, next_renotify_at = NULL WHERE id = ? AND status = 'triggered'`, nullID(userID), iso(now()), via, alertID)
		if err != nil {
			return err
		}
		n, _ := res.RowsAffected()
		changed = n > 0
		if changed {
			h.event(ctx, tx, alertID, "acked", fmt.Sprint(userID), via, nil)
		}
		return nil
	})
	return changed, err
}

// Close resolves an alert by hand.
func (h *Hub) Close(ctx context.Context, alertID string, userID int64) error {
	var pid int64
	var key string
	if err := h.db().QueryRowContext(ctx, `SELECT project_id, dedup_key FROM alerts WHERE id = ?`, alertID).Scan(&pid, &key); err != nil {
		return err
	}
	err := h.resolve(ctx, pid, key, "manual", "")
	h.poke()
	return err
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullID(id int64) any {
	if id == 0 {
		return nil
	}
	return id
}
