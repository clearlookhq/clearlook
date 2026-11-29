package admin

// "Send to my developer" (PRD 34.5.4): one email with everything a developer needs (the script,
// the npm way, the error DSN) and a link to a page that shows, without signing in, whether the
// site sends data yet.

import (
	"context"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/scripts"
	"net/http"
	"net/mail"
	"net/url"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/notify"
)

const devMailsPerDay = 5

// installToken: the project's no-login check link, made on first use
func (a *API) installToken(ctx context.Context, pid int64) string {
	var tok string
	a.db().QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.install_token'), '') FROM projects WHERE id = ?`, pid).Scan(&tok)
	if tok == "" {
		tok = strings.ToLower(auth.Token(12))
		a.db().ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.install_token', ?) WHERE id = ?`, tok, pid)
	}
	return tok
}

func (a *API) sendToDeveloper(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	var b struct {
		To   string `json:"to"`
		Note string `json:"note"`
	}
	read(r, &b)
	to, err := mail.ParseAddress(strings.TrimSpace(b.To))
	if err != nil || !strings.Contains(to.Address, ".") {
		send(w, 400, bad("invalid_email", "Type your developer's email address.", "to"))
		return
	}
	if a.Mail.URL == "" {
		send(w, 503, bad("email_not_set_up", "This server can't send email yet. Copy the message instead."))
		return
	}
	var n int
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM connect_emails WHERE project_id = ? AND sent_at > ?`, pid, time.Now().UTC().Add(-24*time.Hour).Format(time.RFC3339Nano)).Scan(&n)
	if n >= devMailsPerDay {
		send(w, 429, bad("too_many", "You've sent 5 of these today. Copy the message instead."))
		return
	}
	who := a.who(r)
	var site, name, from string
	a.db().QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.site_url'), ''), name FROM projects WHERE id = ?`, pid).Scan(&site, &name)
	a.db().QueryRowContext(ctx, `SELECT coalesce(nullif(name, ''), email) FROM users WHERE id = ?`, who.UserID).Scan(&from)
	host := name
	if u, err := url.Parse(site); err == nil && u.Host != "" {
		host = u.Host
	}
	key, err := a.snippetKey(ctx, pid, who.UserID)
	if err != nil {
		send(w, 500, bad("internal", "The key could not be read."))
		return
	}
	base := strings.TrimSuffix(a.BaseURL, "/")
	e := mailtpl.Email{Preheader: "About two minutes of work.", Label: "From " + from, Title: "Add analytics to " + host, Art: "satellite",
		Body: []string{from + " asked you to add Clearlook to " + host + ". Put this in the <head> of every page:"},
		Pre:  scripts.Tag(base, key, a.flagAttrs(ctx, pid)...)}
	if note := strings.TrimSpace(b.Note); note != "" {
		e.Body = append([]string{"Their note: " + note}, e.Body...)
	}
	e.After = []string{fmt.Sprintf("Or with npm: npm install @platform/web, then init({ key: '%s', host: '%s' }).", key, base), "It is 2 KB, sets no cookies and needs no consent banner in its default mode."}
	var dsnKey string
	a.db().QueryRowContext(ctx, `SELECT public_key FROM dsn_keys WHERE project_id = ? AND revoked_at IS NULL ORDER BY created_at LIMIT 1`, pid).Scan(&dsnKey)
	if u, err := url.Parse(base); err == nil && dsnKey != "" {
		e.Rows = []mailtpl.Row{{Label: "Errors (any Sentry SDK), DSN", Value: fmt.Sprintf("%s://%s@%s/%d", u.Scheme, dsnKey, u.Host, pid)}}
	}
	e.Button = &mailtpl.Button{Label: "Check it worked", URL: base + "/install/" + a.installToken(ctx, pid)}
	e.Footnote = "The check page needs no sign-in. Reply to this email to reach " + from + "."
	html, text := mailtpl.Render(base, e)
	if _, err := notify.SendMail(ctx, a.Mail, []string{to.Address}, "Add analytics to "+host, text, html, map[string]string{"Reply-To": who.Email}); err != nil {
		send(w, 502, bad("email_failed", "The email could not be sent. Try again, or copy the message."))
		return
	}
	a.db().ExecContext(ctx, `INSERT INTO connect_emails (project_id, sent_by, sent_at) VALUES (?, ?, ?)`, pid, who.UserID, time.Now().UTC().Format(time.RFC3339Nano))
	audit("connect_email", "project_id", pid, "user_id", who.UserID)
	send(w, 200, map[string]any{"ok": true})
}

// installStatus: the no-login page's answer, by token: is data arriving yet?
func (a *API) installStatus(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tok := r.PathValue("token")
	var pid int64
	var site, name string
	if len(tok) < 12 || a.db().QueryRowContext(ctx, `SELECT id, coalesce(json_extract(settings, '$.site_url'), ''), name FROM projects WHERE json_extract(settings, '$.install_token') = ?`, tok).Scan(&pid, &site, &name) != nil {
		send(w, 404, bad("not_found", "This link is not valid. Ask for a new one."))
		return
	}
	host := name
	if u, err := url.Parse(site); err == nil && u.Host != "" {
		host = u.Host
	}
	out := map[string]any{"site": host, "receiving": a.hasData(ctx, pid)}
	if hs := a.recentHosts(ctx, pid); len(hs) > 0 {
		out["hosts"] = hs
	}
	w.Header().Set("Cache-Control", "no-store")
	send(w, 200, out)
}
