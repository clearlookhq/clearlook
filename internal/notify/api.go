package notify

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/errpage"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Guard wraps a handler with the project check; Who returns the signed-in user's id.
type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string, field ...string) map[string]any {
	m := map[string]any{"code": code, "message": msg}
	if len(field) > 0 {
		m["field"] = field[0]
	}
	return m
}

func pid(r *http.Request) int64 {
	v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return v
}

// Mount adds the channel and alert routes and the one-tap action page.
func (h *Hub) Mount(mux *http.ServeMux, guard Guard, who func(*http.Request) int64) {
	h.who = who
	c := "/api/projects/{id}/channels"
	mux.HandleFunc("GET "+c, guard("viewer", h.listChannels))
	mux.HandleFunc("POST "+c, guard("admin", h.addChannel))
	mux.HandleFunc("PATCH "+c+"/{cid}", guard("admin", h.editChannel))
	mux.HandleFunc("DELETE "+c+"/{cid}", guard("admin", h.removeChannel))
	mux.HandleFunc("POST "+c+"/{cid}/test", guard("editor", h.testChannel))
	mux.HandleFunc("GET /api/projects/{id}/slack/install", guard("admin", h.slackInstall))

	a := "/api/projects/{id}/alerts"
	mux.HandleFunc("GET "+a, guard("viewer", h.listAlerts))
	mux.HandleFunc("GET "+a+"/{aid}", guard("viewer", h.alertDetail))
	mux.HandleFunc("POST "+a+"/{aid}/ack", guard("editor", func(w http.ResponseWriter, r *http.Request) {
		if !h.ownsAlert(w, r) {
			return
		}
		h.Ack(r.Context(), r.PathValue("aid"), who(r), "app")
		send(w, 200, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("POST "+a+"/{aid}/resolve", guard("editor", func(w http.ResponseWriter, r *http.Request) {
		if !h.ownsAlert(w, r) {
			return
		}
		h.Close(r.Context(), r.PathValue("aid"), who(r))
		send(w, 200, map[string]bool{"ok": true})
	}))

	mux.HandleFunc("GET /a/{token}", h.actionPage)
	mux.HandleFunc("POST /a/{token}", h.actionPage)
}

/* ── channels ── */

var kinds = map[string]string{"push": "Phone", "email": "Email", "slack_webhook": "Slack", "discord": "Discord", "teams": "Microsoft Teams", "google_chat": "Google Chat", "telegram_bot": "Telegram", "webhook": "Webhook", "ntfy": "ntfy", "pagerduty": "PagerDuty"}

func (h *Hub) listChannels(w http.ResponseWriter, r *http.Request) {
	rows, err := h.db().QueryContext(r.Context(), `SELECT id, kind, name, config_json, min_severity, status, failing_since, last_error, last_sent_at, created_at FROM notify_channels WHERE project_id = ? ORDER BY created_at`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Channels could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, kind, name, cfg, min, status, created string
		var failing, lastErr, lastSent sql.NullString
		rows.Scan(&id, &kind, &name, &cfg, &min, &status, &failing, &lastErr, &lastSent, &created)
		var config map[string]any
		json.Unmarshal([]byte(cfg), &config)
		delete(config, "signing_secret")
		out = append(out, map[string]any{"id": id, "kind": kind, "kind_label": kinds[kind], "name": name, "config": config, "min_severity": min, "status": status,
			"failing_since": ns(failing), "last_error": ns(lastErr), "last_sent_at": ns(lastSent), "created_at": created})
	}
	send(w, 200, map[string]any{"channels": out, "email_ready": h.Mail.URL != "", "slack_app": h.slackOn()})
}

type channelInput struct {
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	URL         string `json:"url"`     // webhook URLs, ntfy topic URL
	Token       string `json:"token"`   // Telegram bot token, ntfy access token
	ChatID      string `json:"chat_id"` // Telegram
	To          string `json:"to"`      // email addresses
	MinSeverity string `json:"min_severity"`
}

// hosts each chat app's webhook must point at, so a pasted URL cannot send alerts somewhere else
var webhookHosts = map[string][]string{
	"slack_webhook": {"hooks.slack.com"},
	"discord":       {"discord.com", "discordapp.com"},
	"google_chat":   {"chat.googleapis.com"},
}

func (in channelInput) check() (secret string, config map[string]any, err error) {
	config = map[string]any{}
	bad := func(field, msg string) (string, map[string]any, error) { return "", nil, &fieldErr{field, msg} }
	switch in.Kind {
	case "slack_webhook", "discord", "google_chat", "teams", "webhook", "ntfy":
		u, e := url.Parse(strings.TrimSpace(in.URL))
		if e != nil || u.Host == "" || (u.Scheme != "https" && !(in.Kind == "webhook" || in.Kind == "ntfy")) {
			return bad("url", "Paste the full address, starting with https://.")
		}
		if hosts, ok := webhookHosts[in.Kind]; ok && !contains(hosts, u.Hostname()) {
			return bad("url", fmt.Sprintf("That is not a %s webhook address. It should start with https://%s/.", kinds[in.Kind], hosts[0]))
		}
		if in.Kind == "teams" && !(strings.HasSuffix(u.Hostname(), ".logic.azure.com") || strings.HasSuffix(u.Hostname(), ".powerplatform.com") || strings.HasSuffix(u.Hostname(), ".webhook.office.com")) {
			return bad("url", "Paste the Workflows webhook address from Teams.")
		}
		if in.Kind == "webhook" {
			config["signing_secret"] = NewSigningSecret()
		}
		if in.Kind == "ntfy" && in.Token != "" {
			config["token"] = in.Token
		}
		return u.String(), config, nil
	case "pagerduty":
		k := strings.TrimSpace(in.Token)
		if len(k) != 32 || strings.ContainsAny(k, " /:") {
			return bad("token", "Paste the Integration Key from PagerDuty (Service › Integrations › Events API v2). It is 32 characters.")
		}
		return k, config, nil
	case "telegram_bot":
		if !strings.Contains(in.Token, ":") {
			return bad("token", "Paste the bot token from @BotFather. It looks like 123456:ABC-DEF.")
		}
		if strings.TrimSpace(in.ChatID) == "" {
			return bad("chat_id", "Add the chat ID the bot should write to.")
		}
		config["chat_id"] = strings.TrimSpace(in.ChatID)
		return strings.TrimSpace(in.Token), config, nil
	case "email":
		to := toList(in.To)
		if len(to) == 0 {
			return bad("to", "Add at least one email address.")
		}
		config["to"] = to
		return "", config, nil
	case "push":
		return "", config, nil // the people are added by addChannel: the person adding it
	}
	return bad("kind", "Pick where to send alerts.")
}

type fieldErr struct{ field, msg string }

func (e *fieldErr) Error() string { return e.msg }

func (h *Hub) addChannel(w http.ResponseWriter, r *http.Request) {
	var in channelInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "The form could not be read."))
		return
	}
	secret, config, err := in.check()
	if fe, ok := err.(*fieldErr); ok {
		send(w, 400, problem("invalid_channel", fe.msg, fe.field))
		return
	}
	if in.MinSeverity != "critical" && in.MinSeverity != "info" {
		in.MinSeverity = "warning"
	}
	name := strings.TrimSpace(in.Name)
	if in.Kind == "push" {
		// a phone channel reaches the phones of whoever adds it
		uid := h.who(r)
		config["user_ids"] = []int64{uid}
		var n string
		h.db().QueryRowContext(r.Context(), `SELECT coalesce(nullif(name, ''), email) FROM users WHERE id = ?`, uid).Scan(&n)
		if name == "" && n != "" {
			name = n + "'s phone"
		}
	}
	if name == "" {
		name = kinds[in.Kind]
	}
	var sealed []byte
	if secret != "" {
		sealed = h.Sealer.Seal(secret)
	}
	id := newID("nch_")
	cfg, _ := json.Marshal(config)
	if _, err := h.db().ExecContext(r.Context(), `INSERT INTO notify_channels (id, project_id, kind, name, config_json, secret_enc, min_severity, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, pid(r), in.Kind, name, string(cfg), sealed, in.MinSeverity, iso(now()), iso(now())); err != nil {
		send(w, 500, problem("internal", "The channel could not be saved."))
		return
	}
	out := map[string]any{"id": id}
	if s, ok := config["signing_secret"]; ok {
		out["signing_secret"] = s // shown once, to verify our signatures
	}
	send(w, 201, out)
}

func (h *Hub) ownsChannel(w http.ResponseWriter, r *http.Request) bool {
	var p int64
	if h.db().QueryRowContext(r.Context(), `SELECT project_id FROM notify_channels WHERE id = ?`, r.PathValue("cid")).Scan(&p) != nil || p != pid(r) {
		send(w, 404, problem("not_found", "That channel does not exist."))
		return false
	}
	return true
}

func (h *Hub) editChannel(w http.ResponseWriter, r *http.Request) {
	if !h.ownsChannel(w, r) {
		return
	}
	var b struct {
		Name        *string `json:"name"`
		MinSeverity *string `json:"min_severity"`
		Disabled    *bool   `json:"disabled"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&b)
	id := r.PathValue("cid")
	if b.Name != nil && strings.TrimSpace(*b.Name) != "" {
		h.db().ExecContext(r.Context(), `UPDATE notify_channels SET name = ?, updated_at = ? WHERE id = ?`, strings.TrimSpace(*b.Name), iso(now()), id)
	}
	if b.MinSeverity != nil && (*b.MinSeverity == "critical" || *b.MinSeverity == "warning" || *b.MinSeverity == "info") {
		h.db().ExecContext(r.Context(), `UPDATE notify_channels SET min_severity = ?, updated_at = ? WHERE id = ?`, *b.MinSeverity, iso(now()), id)
	}
	if b.Disabled != nil {
		status := "ok"
		if *b.Disabled {
			status = "disabled"
		}
		h.db().ExecContext(r.Context(), `UPDATE notify_channels SET status = ?, failing_since = NULL, updated_at = ? WHERE id = ?`, status, iso(now()), id)
	}
	send(w, 200, map[string]bool{"ok": true})
}

func (h *Hub) removeChannel(w http.ResponseWriter, r *http.Request) {
	if !h.ownsChannel(w, r) {
		return
	}
	h.db().ExecContext(r.Context(), `DELETE FROM notifications WHERE channel_id = ? AND status = 'queued'`, r.PathValue("cid"))
	h.db().ExecContext(r.Context(), `DELETE FROM notify_channels WHERE id = ?`, r.PathValue("cid"))
	send(w, 200, map[string]bool{"ok": true})
}

// testChannel sends a real sample and shows the provider's answer (28.4).
func (h *Hub) testChannel(w http.ResponseWriter, r *http.Request) {
	if !h.ownsChannel(w, r) {
		return
	}
	ch, err := h.channel(r.Context(), r.PathValue("cid"))
	if err != nil {
		send(w, 500, problem("internal", err.Error()))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	m := Message{Event: "test", ProjectID: pid(r), Severity: "warning", Status: "triggered", Source: "test", Title: "Test alert",
		Summary: "This is a test from your platform. If you can read it, alerts will reach you here.", FirstAt: now(),
		Link: fmt.Sprintf("%s/p/%d/alerts", strings.TrimSuffix(h.BaseURL, "/"), pid(r))}
	reply, err := h.sendTo(ctx, ch, m)
	id := newID("ntf_")
	status := "sent"
	var msg any
	if err != nil {
		status, msg = "failed", Plain(ch.Kind, reply, err)
	}
	h.db().ExecContext(r.Context(), `INSERT INTO notifications (id, channel_id, purpose, event, status, attempts, provider_reply, last_error, created_at, sent_at) VALUES (?, ?, 'test', 'test', ?, 1, ?, ?, ?, ?)`,
		id, ch.ID, status, reply.Body, msg, iso(now()), iso(now()))
	if err != nil {
		h.db().ExecContext(r.Context(), `UPDATE notify_channels SET status = 'failing', failing_since = coalesce(failing_since, ?), last_error = ? WHERE id = ? AND status <> 'disabled'`, iso(now()), msg, ch.ID)
		send(w, 200, map[string]any{"ok": false, "message": msg, "reply": reply.Body, "status": reply.Status})
		return
	}
	h.db().ExecContext(r.Context(), `UPDATE notify_channels SET status = 'ok', failing_since = NULL, last_error = NULL, last_sent_at = ? WHERE id = ? AND status <> 'disabled'`, iso(now()), ch.ID)
	send(w, 200, map[string]any{"ok": true, "message": "Sent. Check " + kinds[ch.Kind] + ".", "reply": reply.Body, "status": reply.Status})
}

/* ── alerts ── */

func (h *Hub) ownsAlert(w http.ResponseWriter, r *http.Request) bool {
	var p int64
	if h.db().QueryRowContext(r.Context(), `SELECT project_id FROM alerts WHERE id = ?`, r.PathValue("aid")).Scan(&p) != nil || p != pid(r) {
		send(w, 404, problem("not_found", "That alert does not exist."))
		return false
	}
	return true
}

func (h *Hub) listAlerts(w http.ResponseWriter, r *http.Request) {
	q := `SELECT id, source, source_ref, severity, status, title, coalesce(summary,''), count, first_at, last_at, ack_at, resolved_at, links_json FROM alerts WHERE project_id = ?`
	if r.URL.Query().Get("status") != "all" {
		q += ` AND (status <> 'resolved' OR resolved_at > ?)`
	}
	q += ` ORDER BY CASE status WHEN 'triggered' THEN 0 WHEN 'acknowledged' THEN 1 ELSE 2 END, last_at DESC LIMIT 200`
	args := []any{pid(r)}
	if r.URL.Query().Get("status") != "all" {
		args = append(args, iso(now().Add(-7*24*time.Hour)))
	}
	rows, err := h.db().QueryContext(r.Context(), q, args...)
	if err != nil {
		send(w, 500, problem("internal", "Alerts could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, source, sev, status, title, summary, first, last, links string
		var ref, ack, res sql.NullString
		var count int
		rows.Scan(&id, &source, &ref, &sev, &status, &title, &summary, &count, &first, &last, &ack, &res, &links)
		var l map[string]string
		json.Unmarshal([]byte(links), &l)
		out = append(out, map[string]any{"id": id, "source": source, "source_ref": ns(ref), "severity": sev, "status": status, "title": title, "summary": summary,
			"count": count, "first_at": first, "last_at": last, "ack_at": ns(ack), "resolved_at": ns(res), "links": l})
	}
	send(w, 200, map[string]any{"alerts": out})
}

func (h *Hub) alertDetail(w http.ResponseWriter, r *http.Request) {
	if !h.ownsAlert(w, r) {
		return
	}
	id := r.PathValue("aid")
	events := []map[string]any{}
	rows, _ := h.db().QueryContext(r.Context(), `SELECT at, kind, actor, via, detail_json FROM alert_events WHERE alert_id = ? ORDER BY at`, id)
	if rows != nil {
		for rows.Next() {
			var at, kind string
			var actor, via, detail sql.NullString
			rows.Scan(&at, &kind, &actor, &via, &detail)
			var d any
			json.Unmarshal([]byte(detail.String), &d)
			events = append(events, map[string]any{"at": at, "kind": kind, "actor": ns(actor), "via": ns(via), "detail": d})
		}
		rows.Close()
	}
	deliveries := []map[string]any{}
	rows, _ = h.db().QueryContext(r.Context(), `SELECT n.created_at, n.sent_at, n.event, n.status, n.attempts, n.last_error, n.provider_reply, c.name, c.kind FROM notifications n LEFT JOIN notify_channels c ON c.id = n.channel_id WHERE n.alert_id = ? ORDER BY n.created_at`, id)
	if rows != nil {
		for rows.Next() {
			var created, event, status string
			var attempts int
			var sent, lastErr, reply, name, kind sql.NullString
			rows.Scan(&created, &sent, &event, &status, &attempts, &lastErr, &reply, &name, &kind)
			deliveries = append(deliveries, map[string]any{"created_at": created, "sent_at": ns(sent), "event": event, "status": status, "attempts": attempts,
				"last_error": ns(lastErr), "reply": ns(reply), "channel": ns(name), "kind": ns(kind)})
		}
		rows.Close()
	}
	send(w, 200, map[string]any{"events": events, "deliveries": deliveries})
}

/* ── the one-tap page: a GET shows a button (link scanners open links), the POST acts ── */

var page = template.Must(template.New("a").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Heading}}</title><style>
body{margin:0;min-height:100dvh;display:grid;place-items:center;background:#fff;color:#111;font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;-webkit-font-smoothing:antialiased}
main{width:min(420px,calc(100% - 32px))}h1{font-size:20px;font-weight:600;margin:0 0 6px;letter-spacing:-.01em;text-wrap:balance}p{margin:0 0 20px;color:#555;text-wrap:pretty}
button{appearance:none;border:0;border-radius:10px;background:#2563eb;color:#fff;font:inherit;font-weight:500;padding:12px 18px;width:100%;cursor:pointer;transition:scale .15s}
button:active{scale:.97}.ok{color:#15803d}</style></head><body><main>
<h1 class="{{if .Done}}ok{{end}}">{{.Heading}}</h1><p>{{.Body}}</p>
{{if .Ask}}<form method="post"><button type="submit">{{or .Action "Acknowledge"}}</button></form>{{end}}</main></body></html>`))

func (h *Hub) actionPage(w http.ResponseWriter, r *http.Request) {
	sum := sha256.Sum256([]byte(r.PathValue("token")))
	var alertID, action, expires string
	var used sql.NullString
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if h.db().QueryRowContext(r.Context(), `SELECT alert_id, action, expires_at, used_at FROM action_tokens WHERE token_hash = ?`, sum[:]).Scan(&alertID, &action, &expires, &used) != nil || parse(expires).Before(now()) {
		errpage.Write(w, 404, errpage.Page{Art: errpage.NotFound, Title: "This link has expired", Body: "Open the alert in the app to acknowledge it.", Button: &errpage.Button{Label: "Open the app", Href: "/"}})
		return
	}
	var title, status string
	h.db().QueryRowContext(r.Context(), `SELECT title, status FROM alerts WHERE id = ?`, alertID).Scan(&title, &status)
	if action == "mute" {
		if r.Method == http.MethodGet {
			if status == "resolved" {
				page.Execute(w, map[string]any{"Heading": "Already fixed", "Body": title + " is resolved. Nothing to mute.", "Done": true})
				return
			}
			page.Execute(w, map[string]any{"Heading": title, "Body": "Mute it for 24 hours: no reminders, and no message if it fires again in that time. It still shows in the app.", "Ask": true, "Action": "Mute for 24 hours"})
			return
		}
		changed, _ := h.Mute(r.Context(), alertID, "link")
		h.db().ExecContext(r.Context(), `UPDATE action_tokens SET used_at = ? WHERE token_hash = ?`, iso(now()), sum[:])
		if changed {
			page.Execute(w, map[string]any{"Heading": "Muted for 24 hours", "Body": title + " stays quiet until " + now().Add(MuteFor).UTC().Format("Mon 15:04 UTC") + ".", "Done": true})
		} else {
			page.Execute(w, map[string]any{"Heading": "Nothing to mute", "Body": title + " is already fixed.", "Done": true})
		}
		return
	}
	if r.Method == http.MethodGet {
		switch status {
		case "resolved":
			page.Execute(w, map[string]any{"Heading": "Already fixed", "Body": title + " is resolved. Nothing to do.", "Done": true})
		case "acknowledged":
			page.Execute(w, map[string]any{"Heading": "Someone has it", "Body": title + " was already acknowledged.", "Done": true})
		default:
			page.Execute(w, map[string]any{"Heading": title, "Body": "Acknowledge to stop reminders and let the team know you are on it.", "Ask": true})
		}
		return
	}
	changed, _ := h.Ack(r.Context(), alertID, 0, "link")
	h.db().ExecContext(r.Context(), `UPDATE action_tokens SET used_at = ? WHERE token_hash = ?`, iso(now()), sum[:])
	if changed {
		page.Execute(w, map[string]any{"Heading": "Acknowledged", "Body": "Reminders are off. " + title, "Done": true})
		return
	}
	page.Execute(w, map[string]any{"Heading": "Someone has it", "Body": title + " was already acknowledged or fixed.", "Done": true})
}

func ns(n sql.NullString) any {
	if n.Valid {
		return n.String
	}
	return nil
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// AddEmailChannel sends a project's alerts to one address (a new site's first channel, PRD 34.5.2).
func (h *Hub) AddEmailChannel(ctx context.Context, projectID int64, to string) error {
	var n int
	h.db().QueryRowContext(ctx, `SELECT count(*) FROM notify_channels WHERE project_id = ?`, projectID).Scan(&n)
	if n > 0 {
		return nil
	}
	cfg, _ := json.Marshal(map[string]any{"to": []string{to}})
	_, err := h.db().ExecContext(ctx, `INSERT INTO notify_channels (id, project_id, kind, name, config_json, min_severity, created_at, updated_at) VALUES (?, ?, 'email', ?, ?, 'warning', ?, ?)`,
		newID("nch_"), projectID, to, string(cfg), iso(now()), iso(now()))
	return err
}
