// Package mfa is the second step at sign-in (security PRD 4.1, B11): an authenticator app with
// recovery codes, beside passkeys (which count as both steps on their own). No text messages:
// SIM swaps make them weak.
//
//	GET  /api/auth/mfa                     what this person has set up, and whether it's required
//	POST /api/auth/mfa/totp/start          a new secret and its QR code text, pending
//	POST /api/auth/mfa/totp/confirm        the first code turns it on; ten recovery codes, shown once
//	POST /api/auth/mfa/totp/off            a current code (or recovery code) turns it off
//	POST /api/auth/mfa/recovery            a current code makes ten new recovery codes
//	POST /api/auth/mfa/verify              the second step of a sign-in: ticket + code
package mfa

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"github.com/clearlookhq/clearlook/internal/links"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

type Sealer interface {
	Seal(plain string) []byte
	Open(sealed []byte) (string, error)
}

type Service struct {
	DB     *sql.DB
	Sealer Sealer
	Issuer string // the name the app shows, e.g. "Clearlook"
	Secure bool
	Who    func(*http.Request) *auth.Who
	// Required says whether this person must have a second step (admins of real data)
	Required func(ctx context.Context, userID int64) bool
}

func (s *Service) Mount(mux *http.ServeMux, signedIn func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/auth/mfa", signedIn(s.state))
	mux.HandleFunc("POST /api/auth/mfa/totp/start", signedIn(s.start))
	mux.HandleFunc("POST /api/auth/mfa/totp/confirm", signedIn(s.confirm))
	mux.HandleFunc("POST /api/auth/mfa/totp/off", signedIn(s.off))
	mux.HandleFunc("POST /api/auth/mfa/recovery", signedIn(s.recovery))
	mux.HandleFunc("POST /api/auth/mfa/verify", s.verify)
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func problem(code, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }
func body(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(v)
}
func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func (s *Service) state(w http.ResponseWriter, r *http.Request) {
	who := s.Who(r)
	ctx := r.Context()
	var on sql.NullString
	var passkeys, left int
	s.DB.QueryRowContext(ctx, `SELECT totp_on_at FROM users WHERE id = ?`, who.UserID).Scan(&on)
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM passkeys WHERE user_id = ?`, who.UserID).Scan(&passkeys)
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM recovery_codes WHERE user_id = ? AND used_at IS NULL`, who.UserID).Scan(&left)
	send(w, 200, map[string]any{
		"totp": on.Valid, "totp_since": on.String, "passkeys": passkeys, "recovery_left": left,
		"required": s.Required != nil && s.Required(ctx, who.UserID), "this_session": who.MFA,
	})
}

func (s *Service) start(w http.ResponseWriter, r *http.Request) {
	who := s.Who(r)
	if who.Via == "key" || strings.HasPrefix(who.Via, "mcp") {
		send(w, 403, problem("forbidden", "Set this up from the app, signed in."))
		return
	}
	secret := NewSecret()
	if _, err := s.DB.ExecContext(r.Context(), `UPDATE users SET totp_pending = ? WHERE id = ?`, s.Sealer.Seal(secret), who.UserID); err != nil {
		send(w, 500, problem("internal", "That did not save. Try again."))
		return
	}
	uri := URI(s.Issuer, who.Email, secret)
	qr, _ := links.SVG(uri, links.QROptions{FG: "#18181b", BG: "#ffffff", Shape: "square", Level: "M"})
	send(w, 200, map[string]string{"secret": secret, "uri": uri, "qr": "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(qr)})
}

// open reads a sealed secret column for a person.
func (s *Service) open(ctx context.Context, col string, uid int64) string {
	var sealed []byte
	s.DB.QueryRowContext(ctx, `SELECT `+col+` FROM users WHERE id = ?`, uid).Scan(&sealed)
	if len(sealed) == 0 {
		return ""
	}
	v, _ := s.Sealer.Open(sealed)
	return v
}

func (s *Service) confirm(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	who := s.Who(r)
	var b struct{ Code string }
	body(r, &b)
	secret := s.open(ctx, "totp_pending", who.UserID)
	if secret == "" {
		send(w, 400, problem("not_started", "Start again: scan a new code."))
		return
	}
	step, ok := Check(secret, b.Code, time.Now())
	if !ok {
		send(w, 400, problem("wrong_code", "That code didn't match. Check the time on your phone, then type the newest code."))
		return
	}
	codes := newCodes()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		send(w, 500, problem("internal", "That did not save. Try again."))
		return
	}
	defer tx.Rollback()
	tx.ExecContext(ctx, `UPDATE users SET totp_secret = ?, totp_pending = NULL, totp_on_at = ?, totp_last_step = ? WHERE id = ?`, s.Sealer.Seal(secret), now(), step, who.UserID)
	tx.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, who.UserID)
	for _, c := range codes {
		tx.ExecContext(ctx, `INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)`, who.UserID, auth.Sha(norm(c)))
	}
	// this session just proved the second step
	tx.ExecContext(ctx, `UPDATE sessions SET mfa = 1 WHERE id = ?`, who.SessionID)
	if err := tx.Commit(); err != nil {
		send(w, 500, problem("internal", "That did not save. Try again."))
		return
	}
	slog.Info("audit", "action", "mfa_totp_on", "user_id", who.UserID)
	send(w, 200, map[string]any{"ok": true, "recovery_codes": codes})
}

// proves says whether a typed code is this person's current app code, or one of their unused
// recovery codes (which is then spent). It returns which kind matched.
func (s *Service) proves(ctx context.Context, uid int64, typed string) (string, bool) {
	typed = strings.TrimSpace(typed)
	if secret := s.open(ctx, "totp_secret", uid); secret != "" {
		if step, ok := Check(secret, typed, time.Now()); ok {
			// a code works once: the step must be newer than the last one used
			res, err := s.DB.ExecContext(ctx, `UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step < ?`, step, uid, step)
			if n, _ := rowsAffected(res, err); n == 1 {
				return "totp", true
			}
			return "", false
		}
	}
	if len(norm(typed)) == 10 {
		res, err := s.DB.ExecContext(ctx, `UPDATE recovery_codes SET used_at = ? WHERE user_id = ? AND code_hash = ? AND used_at IS NULL`, now(), uid, auth.Sha(norm(typed)))
		if n, _ := rowsAffected(res, err); n == 1 {
			slog.Info("audit", "action", "mfa_recovery_used", "user_id", uid)
			return "recovery", true
		}
	}
	return "", false
}

func rowsAffected(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Service) off(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	who := s.Who(r)
	var b struct{ Code string }
	body(r, &b)
	if _, ok := s.proves(ctx, who.UserID, b.Code); !ok {
		send(w, 400, problem("wrong_code", "Type a current code from your app, or a recovery code."))
		return
	}
	if s.Required != nil && s.Required(ctx, who.UserID) {
		var passkeys int
		s.DB.QueryRowContext(ctx, `SELECT count(*) FROM passkeys WHERE user_id = ?`, who.UserID).Scan(&passkeys)
		if passkeys == 0 {
			send(w, 400, problem("mfa_required", "You run real data here, so you need a second step. Add a passkey first, then turn this off."))
			return
		}
	}
	s.DB.ExecContext(ctx, `UPDATE users SET totp_secret = NULL, totp_pending = NULL, totp_on_at = NULL WHERE id = ?`, who.UserID)
	s.DB.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, who.UserID)
	slog.Info("audit", "action", "mfa_totp_off", "user_id", who.UserID)
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) recovery(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	who := s.Who(r)
	var b struct{ Code string }
	body(r, &b)
	if kind, ok := s.proves(ctx, who.UserID, b.Code); !ok || kind != "totp" {
		send(w, 400, problem("wrong_code", "Type a current code from your app."))
		return
	}
	codes := newCodes()
	s.DB.ExecContext(ctx, `DELETE FROM recovery_codes WHERE user_id = ?`, who.UserID)
	for _, c := range codes {
		s.DB.ExecContext(ctx, `INSERT INTO recovery_codes (user_id, code_hash) VALUES (?, ?)`, who.UserID, auth.Sha(norm(c)))
	}
	slog.Info("audit", "action", "mfa_recovery_new", "user_id", who.UserID)
	send(w, 200, map[string]any{"recovery_codes": codes})
}

// verify finishes a sign-in whose first step returned a ticket.
func (s *Service) verify(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var b struct{ Ticket, Code string }
	body(r, &b)
	var uid int64
	var method, exp string
	var tries int
	err := s.DB.QueryRowContext(ctx, `SELECT user_id, method, tries, expires_at FROM mfa_tickets WHERE token_hash = ? AND method <> 'lock'`, auth.Sha(b.Ticket)).Scan(&uid, &method, &tries, &exp)
	if err != nil || exp < now() || tries >= 5 {
		send(w, 401, problem("ticket_expired", "That took too long. Sign in again."))
		return
	}
	kind, ok := s.proves(ctx, uid, b.Code)
	if !ok {
		s.DB.ExecContext(ctx, `UPDATE mfa_tickets SET tries = tries + 1 WHERE token_hash = ?`, auth.Sha(b.Ticket))
		if tries+1 >= 5 {
			slog.Warn("audit", "action", "mfa_failed_burst", "user_id", uid, "method", method)
		}
		send(w, 401, problem("wrong_code", "That code didn't match. Type the newest code from your app, or a recovery code."))
		return
	}
	s.DB.ExecContext(ctx, `DELETE FROM mfa_tickets WHERE token_hash = ? OR expires_at < ?`, auth.Sha(b.Ticket), now())
	if err := auth.StartSession(ctx, s.DB, w, r, uid, method+"+"+kind, s.Secure); err != nil {
		send(w, 500, problem("internal", "Signing in failed. Try again."))
		return
	}
	slog.Info("audit", "action", "signed_in", "user_id", uid, "method", method+"+"+kind)
	send(w, 200, map[string]bool{"ok": true})
}

// codes like "k7m2-x9qd-4t" are easy to read out; stored without the dashes
const alphabet = "23456789abcdefghjkmnpqrstuvwxyz"

func newCodes() []string {
	out := make([]string, 10)
	for i := range out {
		var b strings.Builder
		for j := 0; j < 10; j++ {
			if j == 4 || j == 8 {
				b.WriteByte('-')
			}
			n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
			b.WriteByte(alphabet[n.Int64()])
		}
		out[i] = b.String()
	}
	return out
}

func norm(c string) string {
	return strings.ToLower(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(c)))
}
