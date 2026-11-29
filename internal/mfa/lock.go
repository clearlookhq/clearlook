package mfa

import (
	"context"
	"html"
	"log/slog"
	"net/http"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* "This wasn't me" (security PRD 4.1): the new-sign-in email carries a link that locks the account.
 * Opening the link only shows a button (mail scanners open links); pressing it ends every session,
 * removes the password and cancels pending second steps. The person gets back in with an email
 * code, a passkey or SSO, which a thief without their inbox or device doesn't have. */

const lockDays = 7

// LockLink makes the link for a new-sign-in email.
func (s *Service) LockLink(ctx context.Context, base string, uid int64) string {
	tok := auth.Token(24)
	s.DB.ExecContext(ctx, `INSERT INTO mfa_tickets (token_hash, user_id, method, expires_at) VALUES (?, ?, 'lock', ?)`,
		auth.Sha(tok), uid, time.Now().UTC().Add(lockDays*24*time.Hour).Format(time.RFC3339Nano))
	return base + "/lock?t=" + tok
}

func (s *Service) MountLock(mux *http.ServeMux) {
	mux.HandleFunc("GET /lock", s.lockPage)
	mux.HandleFunc("POST /lock", s.lock)
}

func page(w http.ResponseWriter, status int, title, body, form string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.WriteHeader(status)
	w.Write([]byte(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>` + html.EscapeString(title) + ` · Clearlook</title>
<style>body{margin:0;min-height:100vh;display:grid;place-items:center;background:#f6f7f8;color:#17191c;font:16px/1.55 system-ui,-apple-system,sans-serif}main{max-width:420px;padding:32px;background:#fff;border-radius:16px;box-shadow:0 0 0 1px #e3e5e8}h1{font-size:22px;font-weight:600;margin:0 0 8px}p{color:#5c6370;margin:0 0 20px}button{font:inherit;font-weight:500;color:#fff;background:#c23030;border:0;border-radius:8px;padding:9px 14px;cursor:pointer}</style></head>
<body><main><h1>` + html.EscapeString(title) + `</h1><p>` + html.EscapeString(body) + `</p>` + form + `</main></body></html>`))
}

func (s *Service) lockPage(w http.ResponseWriter, r *http.Request) {
	t := r.URL.Query().Get("t")
	page(w, 200, "Wasn't you?", "This signs you out everywhere and removes your password. You can get back in with a code sent to your email, or your passkey. Then add an authenticator app in Settings, Security.",
		`<form method="post" action="/lock"><input type="hidden" name="t" value="`+html.EscapeString(t)+`"><button type="submit">Lock my account</button></form>`)
}

func (s *Service) lock(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	t := r.FormValue("t")
	var uid int64
	var exp string
	err := s.DB.QueryRowContext(ctx, `SELECT user_id, expires_at FROM mfa_tickets WHERE token_hash = ? AND method = 'lock'`, auth.Sha(t)).Scan(&uid, &exp)
	if err != nil || exp < now() {
		page(w, 400, "This link has expired", "Sign in and check your sessions in Settings, Security. If you can't sign in, write to the person who runs this server.", "")
		return
	}
	at := now()
	s.DB.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, at, uid)
	s.DB.ExecContext(ctx, `UPDATE users SET password_hash = NULL, updated_at = ? WHERE id = ?`, at, uid)
	s.DB.ExecContext(ctx, `DELETE FROM mfa_tickets WHERE user_id = ?`, uid)
	// AI apps signed in as this person lose their access too
	s.DB.ExecContext(ctx, `DELETE FROM mcp_tokens WHERE connection_id IN (SELECT id FROM mcp_connections WHERE user_id = ?)`, uid)
	slog.Warn("audit", "action", "account_locked", "user_id", uid, "by", "wasnt_me_link")
	page(w, 200, "Your account is locked", "Every session has ended and your password is gone. Sign in with an email code or your passkey, then add an authenticator app.", "")
}
