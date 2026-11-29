// Package passkey: sign in with passkeys (WebAuthn), PRD 32.11.5 and 17.1.
//
//	setup     the owner makes one before their account exists: options carry a fresh user handle,
//	          the browser's answer rides along with POST /api/setup and is saved in the same transaction
//	sign in   discoverable credentials: no email typed, the authenticator names the person
//	settings  a signed-in person adds, lists and removes their passkeys
//
// Ceremony state lives in memory for 15 minutes (setup keeps it across three steps), keyed by a random ticket.
package passkey

import (
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"

	"github.com/clearlookhq/clearlook/internal/auth"
)

type Service struct {
	DB      *sql.DB
	BaseURL string // the RP ID is its host; the origin must match it
	Secure  bool   // session cookies over HTTPS only
	Who     func(*http.Request) int64

	once sync.Once
	wa   *webauthn.WebAuthn
	err  error

	mu      sync.Mutex
	pending map[string]ceremony
}

type ceremony struct {
	at      time.Time
	session webauthn.SessionData
	user    *person // registration only
}

// person is a webauthn.User.
type person struct {
	id          int64
	handle      []byte
	name, email string
	creds       []webauthn.Credential
}

func (p *person) WebAuthnID() []byte                         { return p.handle }
func (p *person) WebAuthnName() string                       { return p.email }
func (p *person) WebAuthnDisplayName() string                { return firstNonEmpty(p.name, p.email) }
func (p *person) WebAuthnCredentials() []webauthn.Credential { return p.creds }

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// Ready says whether passkeys can work here: browsers refuse an IP address as the RP ID.
func (s *Service) Ready() error {
	s.once.Do(func() {
		u, err := url.Parse(s.BaseURL)
		if err != nil || u.Hostname() == "" {
			s.err = errors.New("the base URL is not set")
			return
		}
		host := u.Hostname()
		if strings.Trim(host, "0123456789.") == "" || strings.Contains(host, ":") {
			s.err = errors.New("passkeys need a name, not an IP address; open this server by its domain (or localhost)")
			return
		}
		origin := u.Scheme + "://" + u.Host
		s.wa, s.err = webauthn.New(&webauthn.Config{RPID: host, RPDisplayName: "Clearlook", RPOrigins: []string{origin}})
		s.pending = map[string]ceremony{}
	})
	return s.err
}

func ticket() string {
	b := make([]byte, 18)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Service) keep(c ceremony) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.pending {
		if time.Since(v.at) > 15*time.Minute {
			delete(s.pending, k)
		}
	}
	t := ticket()
	c.at = time.Now()
	s.pending[t] = c
	return t
}

func (s *Service) take(t string) (ceremony, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.pending[t]
	delete(s.pending, t)
	return c, ok && time.Since(c.at) <= 15*time.Minute
}

var selection = webauthn.WithAuthenticatorSelection(protocol.AuthenticatorSelection{
	ResidentKey:      protocol.ResidentKeyRequirementRequired,
	UserVerification: protocol.VerificationPreferred,
})

/* ── registration ── */

// Registered is a checked passkey waiting to be saved.
type Registered struct {
	handle []byte
	cred   *webauthn.Credential
}

// SetupOptions starts a registration for the owner who does not exist yet.
func (s *Service) SetupOptions(name, email string) (any, string, error) {
	if err := s.Ready(); err != nil {
		return nil, "", err
	}
	h := make([]byte, 32)
	rand.Read(h)
	p := &person{handle: h, name: name, email: email}
	opts, sess, err := s.wa.BeginRegistration(p, selection)
	if err != nil {
		return nil, "", err
	}
	return opts, s.keep(ceremony{session: *sess, user: p}), nil
}

// Verify checks the browser's answer to a registration.
func (s *Service) Verify(t string, raw json.RawMessage) (*Registered, error) {
	if err := s.Ready(); err != nil {
		return nil, err
	}
	c, ok := s.take(t)
	if !ok || c.user == nil {
		return nil, errors.New("the passkey request expired; try again")
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(raw)
	if err != nil {
		return nil, errors.New("the passkey answer could not be read")
	}
	cred, err := s.wa.CreateCredential(c.user, c.session, parsed)
	if err != nil {
		return nil, errors.New("the passkey could not be checked")
	}
	return &Registered{handle: c.user.handle, cred: cred}, nil
}

type execer interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

// Save stores a checked passkey for a user, inside the caller's transaction when given one.
func Save(ctx context.Context, db execer, userID int64, r *Registered, name string) error {
	return save(ctx, db, userID, r, name, nil)
}

// SaveSignedIn stores a passkey that also signs the person in right now (the owner's first
// passkey at setup), so Settings shows it as used, matching the session it started.
func SaveSignedIn(ctx context.Context, db execer, userID int64, r *Registered, name string) error {
	return save(ctx, db, userID, r, name, time.Now().UTC().Format(time.RFC3339Nano))
}

func save(ctx context.Context, db execer, userID int64, r *Registered, name string, used any) error {
	js, _ := json.Marshal(r.cred)
	if name == "" {
		name = "Passkey"
	}
	_, err := db.ExecContext(ctx, `INSERT INTO passkeys (user_id, user_handle, credential_id, credential, name, last_used_at) VALUES (?, ?, ?, ?, ?, ?)`, userID, r.handle, r.cred.ID, string(js), name, used)
	return err
}

func (s *Service) load(ctx context.Context, where string, arg any) (*person, error) {
	p := &person{}
	err := s.DB.QueryRowContext(ctx, `SELECT u.id, coalesce(u.name, ''), u.email FROM users u WHERE `+where, arg).Scan(&p.id, &p.name, &p.email)
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT user_handle, credential FROM passkeys WHERE user_id = ?`, p.id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h []byte
		var js string
		rows.Scan(&h, &js)
		var c webauthn.Credential
		if json.Unmarshal([]byte(js), &c) == nil {
			p.creds = append(p.creds, c)
			p.handle = h
		}
	}
	if p.handle == nil {
		p.handle = make([]byte, 32)
		rand.Read(p.handle)
	}
	return p, nil
}

/* ── HTTP ── */

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }

func body(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v)
}

// Mount: signedIn wraps routes that need a session.
func (s *Service) Mount(mux *http.ServeMux, signedIn func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("POST /api/auth/passkey/options", s.loginOptions)
	mux.HandleFunc("POST /api/auth/passkey/login", s.login)
	mux.HandleFunc("GET /api/auth/passkeys", signedIn(s.list))
	mux.HandleFunc("POST /api/auth/passkeys/options", signedIn(s.addOptions))
	mux.HandleFunc("POST /api/auth/passkeys", signedIn(s.add))
	mux.HandleFunc("DELETE /api/auth/passkeys/{pk}", signedIn(s.remove))
}

func (s *Service) loginOptions(w http.ResponseWriter, r *http.Request) {
	if err := s.Ready(); err != nil {
		send(w, 400, problem("passkeys_unavailable", err.Error()))
		return
	}
	opts, sess, err := s.wa.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationPreferred))
	if err != nil {
		send(w, 500, problem("internal", "Passkey sign-in could not start."))
		return
	}
	send(w, 200, map[string]any{"options": opts, "ticket": s.keep(ceremony{session: *sess})})
}

func (s *Service) login(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Ticket     string          `json:"ticket"`
		Credential json.RawMessage `json:"credential"`
	}
	if body(r, &b) != nil || s.Ready() != nil {
		send(w, 400, problem("invalid_body", "The passkey answer could not be read."))
		return
	}
	c, ok := s.take(b.Ticket)
	if !ok {
		send(w, 400, problem("expired", "That took too long. Try again."))
		return
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(b.Credential)
	if err != nil {
		send(w, 400, problem("invalid_body", "The passkey answer could not be read."))
		return
	}
	var who *person
	user, cred, err := s.wa.ValidatePasskeyLogin(func(rawID, handle []byte) (webauthn.User, error) {
		p, err := s.load(r.Context(), `u.id = (SELECT user_id FROM passkeys WHERE credential_id = ? LIMIT 1)`, rawID)
		if err != nil {
			return nil, err
		}
		if !bytes.Equal(p.handle, handle) {
			return nil, errors.New("handle mismatch")
		}
		who = p
		return p, nil
	}, c.session, parsed)
	if err != nil || user == nil || who == nil {
		send(w, 401, problem("passkey_failed", "That passkey is not known here, or it could not be checked."))
		return
	}
	// keep the new sign counter, and when this passkey was last used to sign in
	js, _ := json.Marshal(cred)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := s.DB.ExecContext(r.Context(), `UPDATE passkeys SET credential = ?, last_used_at = ? WHERE credential_id = ? AND user_id = ?`, string(js), now, cred.ID, who.id)
	if n, _ := rowsOf(res, err); n == 0 {
		// the stored id and the answered one differ in form: match on the raw id the browser sent
		res, err = s.DB.ExecContext(r.Context(), `UPDATE passkeys SET credential = ?, last_used_at = ? WHERE credential_id = ? AND user_id = ?`, string(js), now, parsed.RawID, who.id)
		if n, _ := rowsOf(res, err); n == 0 {
			// passkeys saved by older builds keep the id as base64 text, or only inside the
			// credential's JSON: try each form
			ids := []any{base64.RawURLEncoding.EncodeToString(cred.ID), base64.URLEncoding.EncodeToString(cred.ID), base64.StdEncoding.EncodeToString(cred.ID), base64.RawStdEncoding.EncodeToString(cred.ID)}
			res, err = s.DB.ExecContext(r.Context(), `UPDATE passkeys SET credential = ?, last_used_at = ? WHERE user_id = ? AND (CAST(credential_id AS TEXT) IN (?, ?, ?, ?) OR json_extract(credential, '$.id') IN (?, ?, ?, ?))`,
				append(append([]any{string(js), now, who.id}, ids...), ids...)...)
			if n, _ := rowsOf(res, err); n == 0 {
				slog.Warn("passkey: sign-in not recorded on the passkey", "user", who.id, "err", err)
			}
		}
	}
	if err := auth.StartSession(r.Context(), s.DB, w, r, who.id, "passkey", s.Secure); err != nil {
		send(w, 500, problem("internal", "Signing in failed."))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

func rowsOf(res sql.Result, err error) (int64, error) {
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.QueryContext(r.Context(), `SELECT id, name, created_at, coalesce(last_used_at, '') FROM passkeys WHERE user_id = ? ORDER BY id`, s.Who(r))
	if err != nil {
		send(w, 500, problem("internal", "Passkeys could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var n, c, l string
		rows.Scan(&id, &n, &c, &l)
		out = append(out, map[string]any{"id": id, "name": n, "created_at": c, "last_used_at": l})
	}
	unavailable := ""
	if err := s.Ready(); err != nil {
		unavailable = err.Error()
	}
	send(w, 200, map[string]any{"passkeys": out, "unavailable": unavailable})
}

func (s *Service) addOptions(w http.ResponseWriter, r *http.Request) {
	if err := s.Ready(); err != nil {
		send(w, 400, problem("passkeys_unavailable", err.Error()))
		return
	}
	p, err := s.load(r.Context(), "u.id = ?", s.Who(r))
	if err != nil {
		send(w, 404, problem("not_found", "Your account could not be read."))
		return
	}
	var ex []protocol.CredentialDescriptor
	for _, c := range p.creds {
		ex = append(ex, c.Descriptor())
	}
	opts, sess, err := s.wa.BeginRegistration(p, selection, webauthn.WithExclusions(ex))
	if err != nil {
		send(w, 500, problem("internal", "Adding a passkey could not start."))
		return
	}
	send(w, 200, map[string]any{"options": opts, "ticket": s.keep(ceremony{session: *sess, user: p})})
}

func (s *Service) add(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Ticket     string          `json:"ticket"`
		Credential json.RawMessage `json:"credential"`
		Name       string          `json:"name"`
	}
	if body(r, &b) != nil {
		send(w, 400, problem("invalid_body", "The passkey answer could not be read."))
		return
	}
	reg, err := s.Verify(b.Ticket, b.Credential)
	if err != nil {
		send(w, 400, problem("passkey_failed", err.Error()))
		return
	}
	name := strings.TrimSpace(b.Name)
	if len(name) > 60 {
		name = name[:60]
	}
	if err := Save(r.Context(), s.DB, s.Who(r), reg, name); err != nil {
		send(w, 400, problem("passkey_failed", "That passkey is already saved."))
		return
	}
	// making a passkey checked this device with the person's fingerprint, face or screen lock: that
	// counts as this session's second step (security PRD 4.1)
	if c, err := r.Cookie(auth.Cookie); err == nil {
		s.DB.ExecContext(r.Context(), `UPDATE sessions SET mfa = 1 WHERE id = ? AND user_id = ?`, auth.Sha(c.Value), s.Who(r))
	}
	slog.Info("audit", "action", "passkey_added", "user_id", s.Who(r))
	send(w, 201, map[string]bool{"ok": true})
}

// remove keeps at least one way in: the last passkey of someone with no password stays.
func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	uid := s.Who(r)
	var n int
	var hasPw bool
	s.DB.QueryRowContext(r.Context(), `SELECT (SELECT count(*) FROM passkeys WHERE user_id = ?), (SELECT password_hash IS NOT NULL FROM users WHERE id = ?)`, uid, uid).Scan(&n, &hasPw)
	if n <= 1 && !hasPw {
		send(w, 400, problem("last_way_in", "This is your only way to sign in. Set a password or add another passkey first."))
		return
	}
	res, _ := s.DB.ExecContext(r.Context(), `DELETE FROM passkeys WHERE id = ? AND user_id = ?`, r.PathValue("pk"), uid)
	if c, _ := res.RowsAffected(); c == 0 {
		send(w, 404, problem("not_found", "That passkey does not exist."))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}
