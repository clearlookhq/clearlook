// Package auth: passwords, sessions, keys and roles (PRD 17.2, 17.3, 17.5).
//
//   - passwords are Argon2id in PHC strings, the format the Node server wrote, so accounts carry over
//   - a session is an opaque cookie (pp_session); only its SHA-256 is stored
//   - org roles: owner, admin, member; project roles: admin, editor, viewer. Owners and admins of an
//     organisation are admin on every project in it; members get their project role or the default
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/clientip"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/argon2"
)

const (
	Cookie       = "pp_session"
	IdleDays     = 14
	AbsoluteDays = 30
)

/* ── passwords: Argon2id, OWASP's minimum (19 MiB, 2 passes, 1 lane) ── */

func HashPassword(pw string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	const m, t, p = 19456, 2, 1
	h := argon2.IDKey([]byte(pw), salt, t, m, p, 32)
	b := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", m, t, p, b.EncodeToString(salt), b.EncodeToString(h))
}

func VerifyPassword(phc, pw string) bool {
	parts := strings.Split(phc, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	b := base64.RawStdEncoding
	salt, err1 := b.DecodeString(parts[4])
	want, err2 := b.DecodeString(parts[5])
	if err1 != nil || err2 != nil {
		return false
	}
	got := argon2.IDKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}

// PasswordProblem says what is wrong with a new password, or "".
func PasswordProblem(pw string) string {
	if len(pw) < 12 {
		return "Use at least 12 characters."
	}
	if len(pw) > 256 {
		return "Use at most 256 characters."
	}
	return ""
}

/* ── tokens ── */

func Token(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func Sha(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

/* ── who is asking ── */

type Who struct {
	UserID    int64
	Email     string
	Name      string
	Admin     bool // instance admin
	Via       string
	SessionID []byte
	// keys only: what the key may do, and where (nil = no narrowing)
	Scopes      []string
	KeyProjects []int64
	KeyOrg      int64
	// AI apps (PRD 41): the consent this token came from
	Connection int64
	// MFA: this session passed a second step (a passkey, SSO, or a code after the first step)
	MFA bool
}

/* ── a second step (security PRD 4.1, B11) ── */

// Country, when set, names the country an address is in (for the session list and sign-in emails).
var Country func(ip string) string

// OnNewSignIn, when set, hears about a sign-in from a device and country this person hasn't used.
var OnNewSignIn func(ctx context.Context, userID int64, device, country string)

// SecondStep says whether a sign-in method is strong on its own or came with a second step.
func SecondStep(method string) bool {
	return method == "passkey" || method == "sso" || strings.HasSuffix(method, "+totp") || strings.HasSuffix(method, "+recovery")
}

// NeedsSecondStep says whether this person has an authenticator app, so a password or an email
// code alone is not enough.
func NeedsSecondStep(ctx context.Context, db *sql.DB, userID int64) bool {
	var on sql.NullString
	db.QueryRowContext(ctx, `SELECT totp_on_at FROM users WHERE id = ?`, userID).Scan(&on)
	return on.Valid && on.String != ""
}

// TicketMinutes is how long the first step stays good while the person finds their app.
const TicketMinutes = 10

// Ticket records a passed first step and returns the token the second step brings back.
func Ticket(ctx context.Context, db *sql.DB, userID int64, method string) (string, error) {
	tok := Token(24)
	_, err := db.ExecContext(ctx, `INSERT INTO mfa_tickets (token_hash, user_id, method, expires_at) VALUES (?, ?, ?, ?)`,
		Sha(tok), userID, method, time.Now().UTC().Add(TicketMinutes*time.Minute).Format(time.RFC3339Nano))
	return tok, err
}

// StartSession makes a session and sets the cookie.
func StartSession(ctx context.Context, db *sql.DB, w http.ResponseWriter, r *http.Request, userID int64, method string, secure bool) error {
	tok := Token(32)
	exp := time.Now().UTC().Add(AbsoluteDays * 24 * time.Hour)
	ua := truncate(r.UserAgent(), 300)
	country := ""
	if Country != nil {
		country = Country(clientip.Of(r))
	}
	// a sign-in from a browser and a country this person hasn't used before gets an email
	var before, known int
	db.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(user_agent = ? OR (? <> '' AND country = ?)), 0) FROM sessions WHERE user_id = ?`,
		ua, country, country, userID).Scan(&before, &known)
	mfa := 0
	if SecondStep(method) {
		mfa = 1
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO sessions (id, user_id, ip, user_agent, method, last_seen_at, expires_at, mfa, country) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		Sha(tok), userID, "", ua, method, now(), exp.Format(time.RFC3339Nano), mfa, country); err != nil {
		return err
	}
	if before > 0 && known == 0 && OnNewSignIn != nil {
		go OnNewSignIn(context.WithoutCancel(ctx), userID, ua, country)
	}
	db.ExecContext(ctx, `UPDATE users SET last_login_at = ? WHERE id = ?`, now(), userID)
	http.SetCookie(w, &http.Cookie{Name: Cookie, Value: tok, Path: "/", HttpOnly: true, Secure: secure, SameSite: http.SameSiteLaxMode, Expires: exp})
	return nil
}

// EndSession revokes the current session and clears the cookie.
func EndSession(ctx context.Context, db *sql.DB, w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(Cookie); err == nil {
		db.ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE id = ?`, now(), Sha(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: Cookie, Value: "", Path: "/", MaxAge: -1, HttpOnly: true})
}

var ErrNoSession = errors.New("not signed in")

// FromRequest reads the session cookie (or a personal/service key) and says who is asking.
func FromRequest(ctx context.Context, db *sql.DB, r *http.Request) (*Who, error) {
	if a := r.Header.Get("Authorization"); strings.HasPrefix(a, "Bearer pat_") || strings.HasPrefix(a, "Bearer svc_") {
		return fromKey(ctx, db, strings.TrimSpace(a[7:]))
	} else if strings.HasPrefix(a, "Bearer mcp_") {
		// an AI app's token is bound to /mcp (PRD 41.6.3): it works only on the calls the MCP server makes
		// in-process on its behalf, never sent straight to the API
		if r.Context().Value(mcpKey{}) == nil {
			return nil, ErrNoSession
		}
		return FromMCPToken(ctx, db, strings.TrimSpace(a[7:]))
	}
	c, err := r.Cookie(Cookie)
	if err != nil || c.Value == "" {
		return nil, ErrNoSession
	}
	id := Sha(c.Value)
	var who Who
	var admin int
	var lastSeen, method string
	var mfa int
	err = db.QueryRowContext(ctx, `
		SELECT s.user_id, u.email, u.is_instance_admin, s.last_seen_at, s.method, s.mfa FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.revoked_at IS NULL AND s.expires_at > ?`, id, now()).Scan(&who.UserID, &who.Email, &admin, &lastSeen, &method, &mfa)
	if err != nil {
		return nil, ErrNoSession
	}
	if t, err := time.Parse(time.RFC3339Nano, lastSeen); err == nil {
		if time.Since(t) > IdleDays*24*time.Hour {
			return nil, ErrNoSession
		}
		if time.Since(t) > time.Minute {
			db.ExecContext(ctx, `UPDATE sessions SET last_seen_at = ? WHERE id = ?`, now(), id)
		}
	}
	who.Admin, who.Via, who.SessionID, who.MFA = admin == 1, method, id, mfa == 1
	return &who, nil
}

type mcpKey struct{}

// ForMCP marks a request the MCP server makes in-process, the only place an mcp_ token is accepted.
func ForMCP(ctx context.Context) context.Context { return context.WithValue(ctx, mcpKey{}, true) }

// FromMCPToken reads an AI app's access token: who approved it, the projects they ticked and the read
// scopes they granted. Reads only, so every project role is capped at viewer.
func FromMCPToken(ctx context.Context, db *sql.DB, tok string) (*Who, error) {
	var who Who
	var connID int64
	var scopes, projects string
	var admin int
	var name sql.NullString
	err := db.QueryRowContext(ctx, `SELECT c.id, c.user_id, c.scopes, c.project_ids, u.email, u.name, u.is_instance_admin FROM mcp_tokens t
		JOIN mcp_connections c ON c.id = t.connection_id JOIN users u ON u.id = c.user_id
		WHERE t.token_hash = ? AND t.kind = 'access' AND t.expires_at > ? AND c.revoked_at IS NULL AND c.expires_at > ?`,
		Sha(tok), now(), now()).Scan(&connID, &who.UserID, &scopes, &projects, &who.Email, &name, &admin)
	if err != nil {
		return nil, ErrNoSession
	}
	db.ExecContext(ctx, `UPDATE mcp_connections SET last_used_at = ? WHERE id = ? AND (last_used_at IS NULL OR last_used_at < ?)`, now(), connID, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano))
	who.Scopes = []string{}
	json.Unmarshal([]byte(scopes), &who.Scopes)
	json.Unmarshal([]byte(projects), &who.KeyProjects)
	who.Name, who.Via, who.Connection = name.String, "mcp", connID
	_ = admin // an instance admin's AI app reads like anyone else's: only what was ticked at consent
	return &who, nil
}

func fromKey(ctx context.Context, db *sql.DB, key string) (*Who, error) {
	var who Who
	var id int64
	var uid, pid, oid sql.NullInt64
	var kind, scopes string
	var projects sql.NullString
	err := db.QueryRowContext(ctx, `SELECT id, kind, created_by, scopes, project_ids, project_id, organisation_id FROM api_keys
		WHERE key_hash = ? AND kind IN ('personal','service') AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?)`,
		Sha(key), now()).Scan(&id, &kind, &uid, &scopes, &projects, &pid, &oid)
	if err != nil {
		return nil, ErrNoSession
	}
	db.ExecContext(ctx, `UPDATE api_keys SET last_used_at = ? WHERE id = ? AND (last_used_at IS NULL OR last_used_at < ?)`, now(), id, time.Now().UTC().Add(-time.Minute).Format(time.RFC3339Nano))
	who.Scopes = []string{}
	json.Unmarshal([]byte(scopes), &who.Scopes)
	if projects.Valid && projects.String != "" && projects.String != "null" {
		json.Unmarshal([]byte(projects.String), &who.KeyProjects)
	} else if pid.Valid {
		who.KeyProjects = []int64{pid.Int64}
	}
	if kind == "personal" {
		if !uid.Valid {
			return nil, ErrNoSession
		}
		who.UserID = uid.Int64
		var admin int
		var name sql.NullString
		db.QueryRowContext(ctx, `SELECT email, name, is_instance_admin FROM users WHERE id = ?`, uid.Int64).Scan(&who.Email, &name, &admin)
		who.Admin, who.Name = admin == 1, name.String
	} else {
		who.KeyOrg = oid.Int64
	}
	who.Via = kind
	return &who, nil
}

/* ── roles ── */

var rank = map[string]int{"viewer": 1, "editor": 2, "admin": 3}

func Rank(role string) int { return rank[role] }

// capByScopes narrows a role to what a key's scopes allow; "" when they allow nothing here.
func capByScopes(role string, scopes []string) string {
	if scopes == nil || role == "" {
		return role
	}
	writes, reads := false, false
	for _, s := range scopes {
		if s == "settings:write" {
			return role
		}
		if s == "*" || strings.HasSuffix(s, ":write") {
			writes = true
		}
		if strings.HasSuffix(s, ":read") {
			reads = true
		}
	}
	cap := ""
	if writes {
		cap = "editor"
	} else if reads {
		cap = "viewer"
	}
	if cap == "" {
		return ""
	}
	if rank[cap] < rank[role] {
		return cap
	}
	return role
}

// OrgRole is the person's role in an organisation, or "".
func OrgRole(ctx context.Context, db *sql.DB, who *Who, orgID int64) string {
	if who.Via == "service" {
		for _, s := range who.Scopes {
			if s == "members:write" && who.KeyOrg == orgID {
				return "admin"
			}
		}
		return ""
	}
	var role string
	db.QueryRowContext(ctx, `SELECT r.name FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.user_id = ? AND m.organisation_id = ?`, who.UserID, orgID).Scan(&role)
	if role == "" && who.Admin {
		if OperatorAllTeams {
			return "owner"
		}
		if SupportGranted(ctx, db, who.UserID, orgID) {
			return "admin"
		}
	}
	return role
}

// OperatorAllTeams gives the server's operator every team, as an owner (PLATFORM_OPERATOR_ALL_TEAMS=on:
// a self-hosted server whose owner looks after everyone's data). Off, the operator is in their own
// teams only, and reaches a customer's team through a support grant.
var OperatorAllTeams bool

// SupportGranted: a live support grant (not ended, not expired) for this operator and team
func SupportGranted(ctx context.Context, db *sql.DB, uid, orgID int64) bool {
	var n int
	db.QueryRowContext(ctx, `SELECT count(*) FROM support_access WHERE user_id = ? AND organisation_id = ? AND ended_at IS NULL AND expires_at > ?`,
		uid, orgID, time.Now().UTC().Format(time.RFC3339Nano)).Scan(&n)
	return n > 0
}

// ProjectRole is what the person may do on a project: admin, editor, viewer, or "" (cannot see it).
func ProjectRole(ctx context.Context, db *sql.DB, who *Who, projectID int64) string {
	if who.KeyProjects != nil {
		in := false
		for _, p := range who.KeyProjects {
			in = in || p == projectID
		}
		if !in {
			return ""
		}
	}
	var orgID int64
	var def string
	if err := db.QueryRowContext(ctx, `SELECT organisation_id, default_member_role FROM projects WHERE id = ?`, projectID).Scan(&orgID, &def); err != nil {
		return ""
	}
	if who.Via == "service" {
		if who.KeyProjects == nil && orgID != who.KeyOrg {
			return ""
		}
		return capByScopes("admin", who.Scopes)
	}
	return capByScopes(personRole(ctx, db, who, projectID, orgID, def), who.Scopes)
}

// PersonIsAdmin says whether the person behind a key or an AI app is an admin of the project, whatever
// the key itself is capped at. For the few changes an admin may hand to an app; the route still asks for
// the key's own right to change things. A key with no person is nobody's admin.
func PersonIsAdmin(ctx context.Context, db *sql.DB, who *Who, projectID int64) bool {
	if who == nil || who.UserID <= 0 || who.Via == "service" {
		return false
	}
	person := *who
	person.Scopes = nil
	return ProjectRole(ctx, db, &person, projectID) == "admin"
}

func personRole(ctx context.Context, db *sql.DB, who *Who, projectID, orgID int64, def string) string {
	switch OrgRole(ctx, db, who, orgID) {
	case "owner", "admin":
		return "admin"
	case "member":
		var role string
		if db.QueryRowContext(ctx, `SELECT role FROM project_roles WHERE project_id = ? AND user_id = ?`, projectID, who.UserID).Scan(&role) == nil {
			return role
		}
		if def == "none" {
			return ""
		}
		return def
	}
	return ""
}

// JoinOrg makes a membership with a built-in role.
func JoinOrg(ctx context.Context, tx *sql.Tx, userID, orgID int64, role string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO memberships (user_id, organisation_id, role_id)
		VALUES (?, ?, (SELECT id FROM roles WHERE organisation_id IS NULL AND name = ?))
		ON CONFLICT (user_id, organisation_id) DO UPDATE SET role_id = excluded.role_id`, userID, orgID, role)
	return err
}

/* ── write keys ── */

// NewWriteKey makes a public write key: pk_live_ plus 24 random characters.
func NewWriteKey() string { return "pk_live_" + Token(18) }

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
