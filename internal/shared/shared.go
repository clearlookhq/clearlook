// Package shared runs what only the shared free instance needs (PRD 34.4, 34.5): sign-up with a
// 4-digit email code, sign-in by email code, the waitlist while sign-ups are paused, the automatic
// pause, and the daily email budget. Email-code sign-in also works on a self-hosted install, for
// people who already have an account and when email is set up; new accounts only on the shared one.
package shared

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/clientip"
	"log/slog"
	"math/big"
	"net/http"
	"net/mail"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/notify"
)

const (
	codeLife     = 15 * time.Minute
	maxTries     = 5
	perEmailHour = 3
	perIPDay     = 20
	slotHold     = 72 * time.Hour
)

// Service holds the sign-up and pause state. Shared is the --shared-instance switch.
type Service struct {
	DB      *sql.DB
	Mail    notify.SMTP
	BaseURL string
	Secure  bool
	Shared  bool
	Dev     bool   // development: with no email set up, codes are logged instead of sent
	PerDay  int    // emails a day across providers (0 = no budget)
	DataDir string // for the disk trigger
	// ActiveTenants counts organisations that sent an event in 30 days (nil = not checked)
	ActiveTenants func(ctx context.Context) (int, error)
	// Limits for the automatic pause; zero values take the PRD's targets
	DiskPct, TenantCap int
	RSSBytes           uint64
	// Google: "Continue with Google" (the instance's Google client); empty turns the button off
	Google GoogleLogin
	// FromCard hears which share card brought a new account; nil counts nothing
	FromCard func(ctx context.Context, code string)

	mu      sync.Mutex
	since   map[string]time.Time // trigger → when it started holding
	reasons []string             // triggers held 15 minutes: sign-ups are paused for these
	rss     []uint64             // one sample a minute for an hour
	now     func() time.Time
	sent    func(email, code string) // tests: catch the code instead of sending it
}

func (s *Service) clock() time.Time {
	if s.now != nil {
		return s.now()
	}
	return time.Now().UTC()
}

func ts(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

// Mount adds the public sign-up routes and the operator's switch. person guards routes that need a
// signed-in person; admin answers whether that person runs the instance.
func (s *Service) Mount(mux *http.ServeMux, person func(http.HandlerFunc) http.HandlerFunc, admin func(r *http.Request) bool) {
	mux.HandleFunc("GET /api/signup/v1/state", s.state)
	mux.HandleFunc("GET /api/signup/v1/google", s.googleStart)
	mux.HandleFunc("POST /api/signup/v1/start", s.start)
	mux.HandleFunc("POST /api/signup/v1/verify", s.verify)
	mux.HandleFunc("GET /api/instance/signups", person(func(w http.ResponseWriter, r *http.Request) {
		if !admin(r) {
			send(w, 403, bad("forbidden", "Only the person who runs this server can see this."))
			return
		}
		s.overview(w, r)
	}))
	mux.HandleFunc("PATCH /api/instance/signups", person(func(w http.ResponseWriter, r *http.Request) {
		if !admin(r) {
			send(w, 403, bad("forbidden", "Only the person who runs this server can change this."))
			return
		}
		s.setPaused(w, r)
	}))
}

/* ── state ── */

// Paused says whether new accounts wait, and why ("manual", "disk", "tenants", "memory", "email").
func (s *Service) Paused(ctx context.Context) (bool, []string) {
	var why []string
	var v string
	if s.DB.QueryRowContext(ctx, `SELECT value FROM instance_state WHERE key = 'signups_paused'`).Scan(&v) == nil && v == "1" {
		why = append(why, "manual")
	}
	s.mu.Lock()
	why = append(why, s.reasons...)
	s.mu.Unlock()
	if s.PerDay > 0 && !s.budgetLeft(ctx, "signup") {
		why = append(why, "email")
	}
	return len(why) > 0, why
}

func (s *Service) mailReady() bool { return s.Mail.URL != "" || s.Dev }

func (s *Service) state(w http.ResponseWriter, r *http.Request) {
	paused, _ := s.Paused(r.Context())
	send(w, 200, map[string]any{
		"shared": s.Shared,
		"open":   s.Shared && !paused && s.mailReady(), // new accounts can be made right now
		"codes":  s.mailReady(),                        // email-code sign-in works
		"google": s.googleOn(),                         // "Continue with Google"
	})
}

/* ── start: send a code ── */

type startBody struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Timezone string `json:"timezone"`
	Language string `json:"language"`
	Accept   bool   `json:"accept_terms"` // the terms and DPA, ticked on the sign-up form
	Intent   string `json:"intent"`       // "signin" from the sign-in-by-code form
}

// TermsVersion is the date of the terms and DPA a new account agrees to (apps/app/web/pages/Legal.tsx)
const TermsVersion = "2026-11-23"

func (s *Service) start(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var b startBody
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&b) != nil {
		send(w, 400, bad("invalid_body", "The form could not be read."))
		return
	}
	email, ok := cleanEmail(b.Email)
	if !ok {
		send(w, 400, bad("invalid_email", "Type your email address, like you@example.com.", "email"))
		return
	}
	name := clip(strings.TrimSpace(b.Name), 120)
	if !s.mailReady() {
		send(w, 503, bad("email_not_set_up", "This server can't send email yet, so codes can't be sent. Sign in with your password."))
		return
	}
	ip := clientIP(r)
	now := s.clock()
	var byEmail, byIP int
	s.DB.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM code_sends WHERE email = ? AND at > ?), (SELECT count(*) FROM code_sends WHERE ip = ? AND at > ?)`,
		email, ts(now.Add(-time.Hour)), ip, ts(now.Add(-24*time.Hour))).Scan(&byEmail, &byIP)
	if byEmail >= perEmailHour {
		send(w, 429, bad("too_many_codes", "We've sent 3 codes to this email in the last hour. Use the newest one, or try again later."))
		return
	}
	if byIP >= perIPDay {
		send(w, 429, bad("too_many_codes", "Too many codes from this network today. Try again tomorrow."))
		return
	}

	var uid int64
	exists := s.DB.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, email).Scan(&uid) == nil
	purpose := "signin"
	if !exists {
		if !s.Shared {
			// no new accounts here; say the same as for a real account, so emails can't be tested
			send(w, 200, map[string]any{"sent": true})
			return
		}
		if b.Intent == "signin" {
			// someone signing in who has no account: say so plainly, and offer sign-up (a
			// private server answers above as for a real account, so it can't be probed)
			send(w, 404, bad("no_account", "There's no Clearlook account for this email. Check the address, or create an account.", "email"))
			return
		}
		if !b.Accept {
			send(w, 400, bad("terms_needed", "Tick the box to agree to the terms and the data processing agreement.", "accept_terms"))
			return
		}
		if disposable(email) {
			send(w, 400, bad("disposable_email", "Throwaway email addresses can't sign up. Use your own email.", "email"))
			return
		}
		if paused, _ := s.Paused(ctx); paused && !s.hasSlot(ctx, email) {
			s.DB.ExecContext(ctx, `INSERT INTO waitlist (email, name, timezone) VALUES (?, ?, ?) ON CONFLICT (email) DO NOTHING`, email, nullable(name), nullable(b.Timezone))
			var place int
			s.DB.QueryRowContext(ctx, `SELECT count(*) FROM waitlist WHERE joined_at IS NULL AND id <= (SELECT id FROM waitlist WHERE email = ?)`, email).Scan(&place)
			send(w, 200, map[string]any{"waitlisted": true, "place": place})
			return
		}
		purpose = "signup"
	}
	if s.PerDay > 0 && !s.budgetLeft(ctx, purpose) {
		send(w, 429, bad("email_budget", "We've sent all the email we can today. Try again after midnight UTC."))
		return
	}

	code := fourDigits()
	tz, lang := clip(b.Timezone, 64), clip(b.Language, 35)
	if _, err := time.LoadLocation(tz); tz == "" || err != nil {
		tz = ""
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO email_codes (email, purpose, name, code_hash, tries, timezone, language, expires_at, created_at)
		VALUES (?, ?, ?, ?, 0, ?, ?, ?, ?)
		ON CONFLICT (email) DO UPDATE SET purpose = excluded.purpose, name = coalesce(excluded.name, email_codes.name), code_hash = excluded.code_hash,
			tries = 0, timezone = excluded.timezone, language = excluded.language, expires_at = excluded.expires_at, created_at = excluded.created_at`,
		email, purpose, nullable(name), codeHash(email, code), nullable(tz), nullable(lang), ts(now.Add(codeLife)), ts(now)); err != nil {
		send(w, 500, bad("internal", "The code could not be made. Try again."))
		return
	}
	s.DB.ExecContext(ctx, `INSERT INTO code_sends (email, ip, at) VALUES (?, ?, ?)`, email, ip, ts(now))
	if err := s.sendCode(ctx, email, code, purpose); err != nil {
		slog.Warn("email code not sent", "err", err)
		send(w, 502, bad("email_failed", "The email could not be sent. Try again in a minute."))
		return
	}
	s.spend(ctx, purpose)
	send(w, 200, map[string]any{"sent": true})
}

func (s *Service) sendCode(ctx context.Context, email, code, purpose string) error {
	if s.sent != nil {
		s.sent(email, code)
		return nil
	}
	if s.Mail.URL == "" && s.Dev {
		slog.Info("development: email code (no email set up)", "email", email, "code", code)
		return nil
	}
	e := mailtpl.Email{Preheader: "It works for 15 minutes.", Label: "Sign in", Title: "Your code", Code: code, Art: "key",
		Body:     []string{"Type it on the page to sign in. It works for 15 minutes."},
		Footnote: "If you didn't ask for this, ignore this email. Nobody can sign in without the code."}
	if purpose == "signup" {
		e.Label, e.Art = "Welcome to Clearlook", "envelope"
		e.Body = []string{"Type it on the page to finish signing up. It works for 15 minutes."}
	}
	html, text := mailtpl.Render(s.BaseURL, e)
	_, err := notify.SendMail(ctx, s.Mail, []string{email}, code+" is your code", text, html, nil)
	return err
}

/* ── verify: check the code, make the account or sign in ── */

func (s *Service) verify(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var b struct {
		Email string `json:"email"`
		Code  string `json:"code"`
		Card  string `json:"card"` // the share card whose page sent them here, if one did
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&b) != nil {
		send(w, 400, bad("invalid_body", "The form could not be read."))
		return
	}
	email, ok := cleanEmail(b.Email)
	code := strings.Map(func(r rune) rune {
		if unicode.IsDigit(r) {
			return r
		}
		return -1
	}, b.Code)
	if !ok || len(code) != 4 {
		send(w, 400, bad("invalid_code", "Type the 4 numbers from the email.", "code"))
		return
	}
	var purpose, expires string
	var name, tz, lang sql.NullString
	var hash []byte
	var tries int
	if s.DB.QueryRowContext(ctx, `SELECT purpose, name, code_hash, tries, timezone, language, expires_at FROM email_codes WHERE email = ?`, email).
		Scan(&purpose, &name, &hash, &tries, &tz, &lang, &expires) != nil {
		send(w, 400, bad("code_expired", "That code has expired. Send a new one."))
		return
	}
	if exp, _ := time.Parse(time.RFC3339Nano, expires); s.clock().After(exp) || tries >= maxTries {
		s.DB.ExecContext(ctx, `DELETE FROM email_codes WHERE email = ?`, email)
		send(w, 400, bad("code_expired", "That code has expired. Send a new one."))
		return
	}
	if subtle.ConstantTimeCompare(hash, codeHash(email, code)) != 1 {
		s.DB.ExecContext(ctx, `UPDATE email_codes SET tries = tries + 1 WHERE email = ?`, email)
		left := maxTries - tries - 1
		if left <= 0 {
			s.DB.ExecContext(ctx, `DELETE FROM email_codes WHERE email = ?`, email)
			send(w, 400, bad("code_expired", "Too many wrong tries. Send a new code."))
			return
		}
		send(w, 400, bad("wrong_code", fmt.Sprintf("That code isn't right. %d %s left.", left, plural(left, "try", "tries")), "code"))
		return
	}
	// the code is spent whether or not what follows works, so it can't be replayed
	res, _ := s.DB.ExecContext(ctx, `DELETE FROM email_codes WHERE email = ? AND code_hash = ?`, email, hash)
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 400, bad("code_expired", "That code was already used. Send a new one."))
		return
	}

	var uid int64
	created := false
	if s.DB.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, email).Scan(&uid) != nil {
		if purpose != "signup" || !s.Shared {
			send(w, 400, bad("code_expired", "That code has expired. Send a new one."))
			return
		}
		var err error
		uid, err = s.makeAccount(ctx, email, name.String, tz.String, lang.String)
		if err != nil {
			slog.Error("signup", "err", err)
			send(w, 500, bad("internal", "Your account could not be made. Try again."))
			return
		}
		created = true
		s.fromCard(ctx, b.Card)
	} else {
		var sso sql.NullInt64
		s.DB.QueryRowContext(ctx, `SELECT max(o.enforce_sso) FROM memberships m JOIN organisations o ON o.id = m.organisation_id WHERE m.user_id = ?`, uid).Scan(&sso)
		if sso.Int64 == 1 {
			send(w, 403, bad("sso_required", `Your organisation signs in with single sign-on. Use "Continue with SSO".`))
			return
		}
		s.DB.ExecContext(ctx, `UPDATE users SET email_verified_at = coalesce(email_verified_at, ?) WHERE id = ?`, ts(s.clock()), uid)
	}
	// with an authenticator app, the email code is only the first step: the app's code comes next
	if !created && auth.NeedsSecondStep(ctx, s.DB, uid) {
		t, err := auth.Ticket(ctx, s.DB, uid, "email_code")
		if err != nil {
			send(w, 500, bad("internal", "Could not sign you in. Try again."))
			return
		}
		send(w, 200, map[string]any{"mfa_required": true, "ticket": t})
		return
	}
	if err := auth.StartSession(ctx, s.DB, w, r, uid, "email_code", s.Secure); err != nil {
		send(w, 500, bad("internal", "Could not sign you in. Try again."))
		return
	}
	slog.Info("audit", "action", map[bool]string{true: "signup", false: "signin_code"}[created], "user_id", uid)
	send(w, 200, map[string]any{"ok": true, "created": created})
}

// fromCard counts a new account for the share card that brought it: the card, never the person
func (s *Service) fromCard(ctx context.Context, card string) {
	if s.FromCard != nil && card != "" {
		s.FromCard(ctx, clip(card, 40))
	}
}

// makeAccount makes the person and their own organisation, with them as owner.
func (s *Service) makeAccount(ctx context.Context, email, name, tz, lang string) (int64, error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	profile, _ := json.Marshal(map[string]string{"timezone": tz, "language": lang, "terms": TermsVersion, "terms_at": ts(s.clock())})
	now := ts(s.clock())
	res, err := tx.ExecContext(ctx, `INSERT INTO users (email, name, email_verified_at, profile) VALUES (?, ?, ?, ?)`, email, nullable(name), now, string(profile))
	if err != nil {
		return 0, err
	}
	uid, _ := res.LastInsertId()
	org := orgName(name, email)
	res, err = tx.ExecContext(ctx, `INSERT INTO organisations (name, slug, data_region, settings) VALUES (?, ?, 'shared', json_object('timezone', ?))`,
		org, slugOf(org)+"-"+strings.ToLower(auth.Token(3)), nullable(tz))
	if err != nil {
		return 0, err
	}
	oid, _ := res.LastInsertId()
	if err := auth.JoinOrg(ctx, tx, uid, oid, "owner"); err != nil {
		return 0, err
	}
	tx.ExecContext(ctx, `UPDATE waitlist SET joined_at = ? WHERE email = ?`, now, email)
	return uid, tx.Commit()
}

/* ── the operator's view ── */

func (s *Service) overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	paused, why := s.Paused(ctx)
	var waiting, invited int
	s.DB.QueryRowContext(ctx, `SELECT count(*) FILTER (WHERE invited_at IS NULL AND joined_at IS NULL), count(*) FILTER (WHERE invited_at IS NOT NULL AND joined_at IS NULL) FROM waitlist`).Scan(&waiting, &invited)
	day := s.clock().Format("2006-01-02")
	sent := map[string]int{}
	rows, err := s.DB.QueryContext(ctx, `SELECT kind, sent FROM email_budget WHERE day = ?`, day)
	if err == nil {
		for rows.Next() {
			var k string
			var n int
			rows.Scan(&k, &n)
			sent[k] = n
		}
		rows.Close()
	}
	send(w, 200, map[string]any{"shared": s.Shared, "paused": paused, "reasons": why, "waiting": waiting, "invited": invited,
		"email": map[string]any{"per_day": s.PerDay, "sent": sent}})
}

func (s *Service) setPaused(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Paused bool `json:"paused"`
	}
	if json.NewDecoder(r.Body).Decode(&b) != nil {
		send(w, 400, bad("invalid_body", "The form could not be read."))
		return
	}
	v := "0"
	if b.Paused {
		v = "1"
	}
	s.DB.ExecContext(r.Context(), `INSERT INTO instance_state (key, value, updated_at) VALUES ('signups_paused', ?, ?) ON CONFLICT (key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`, v, ts(s.clock()))
	slog.Info("audit", "action", "signups_paused", "value", b.Paused)
	s.overview(w, r)
}

/* ── the email budget (34.4.4): codes for new accounts 60%, sign-in codes 20%, alerts 20% ── */

var shares = map[string]int{"signup": 60, "signin": 20, "alert": 20, "waitlist": 0}

func (s *Service) budgetLeft(ctx context.Context, kind string) bool {
	if s.PerDay <= 0 {
		return true
	}
	day := s.clock().Format("2006-01-02")
	var sent, all int
	s.DB.QueryRowContext(ctx, `SELECT coalesce(sum(sent) FILTER (WHERE kind = ?), 0), coalesce(sum(sent), 0) FROM email_budget WHERE day = ?`, kind, day).Scan(&sent, &all)
	if all >= s.PerDay {
		return false
	}
	share := shares[kind]
	if share == 0 { // waitlist invites use what codes have not
		return all < s.PerDay*80/100
	}
	return sent < s.PerDay*share/100
}

func (s *Service) spend(ctx context.Context, kind string) {
	s.DB.ExecContext(ctx, `INSERT INTO email_budget (day, kind, sent) VALUES (?, ?, 1) ON CONFLICT (day, kind) DO UPDATE SET sent = sent + 1`, s.clock().Format("2006-01-02"), kind)
}

// AllowAlertEmail is for the alert sender: whether an alert email fits today's budget (and counts it).
func (s *Service) AllowAlertEmail(ctx context.Context) bool {
	if !s.budgetLeft(ctx, "alert") {
		return false
	}
	s.spend(ctx, "alert")
	return true
}

/* ── helpers ── */

func (s *Service) hasSlot(ctx context.Context, email string) bool {
	var n int
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM waitlist WHERE email = ? AND slot_until > ? AND joined_at IS NULL`, email, ts(s.clock())).Scan(&n)
	return n > 0
}

func cleanEmail(raw string) (string, bool) {
	e := strings.ToLower(strings.TrimSpace(raw))
	a, err := mail.ParseAddress(e)
	if err != nil || a.Address != e || len(e) > 254 || !strings.Contains(e[strings.LastIndex(e, "@")+1:], ".") {
		return "", false
	}
	return e, true
}

func codeHash(email, code string) []byte {
	h := sha256.Sum256([]byte(strings.ToLower(email) + "|" + code))
	return h[:]
}

func fourDigits() string {
	n, _ := rand.Int(rand.Reader, big.NewInt(10000))
	return fmt.Sprintf("%04d", n.Int64())
}

// orgName: "Ada's team" from "Ada Lovelace", else from the email ("ada's team")
func orgName(name, email string) string {
	first := strings.Fields(name)
	n := ""
	if len(first) > 0 {
		n = first[0]
	} else {
		n = email[:strings.Index(email, "@")]
	}
	n = clip(n, 40)
	if strings.HasSuffix(strings.ToLower(n), "s") {
		return n + "' team"
	}
	return n + "'s team"
}

func slugOf(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) {
			b.WriteRune(r)
			dash = false
		} else if !dash && b.Len() > 0 {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		out = "team"
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// clientIP is the address the request came from; forwarding headers count only from a trusted proxy
func clientIP(r *http.Request) string { return clientip.Of(r) }

type problemBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
}

func bad(code, msg string, field ...string) problemBody {
	p := problemBody{Code: code, Message: msg}
	if len(field) > 0 {
		p.Field = field[0]
	}
	return p
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
