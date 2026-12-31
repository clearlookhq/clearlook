// Package server wires the web and query roles: the embedded UI, the management API, auth and
// the first-run setup (PRD 32.3). In tiny mode it shares one listener with capture.
package server

import (
	"bytes"
	"context"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/errpage"
	"html"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/passkey"
	"github.com/clearlookhq/clearlook/internal/query"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/webgoals"
)

type Server struct {
	// answers: dashboard answers kept briefly in memory (answercache.go)
	answersOnce sync.Once
	answersMem  *answerCache

	// SelfKey is the internal project's write key (PLATFORM_SELF_KEY, admin spec AD-0): when set,
	// the app's own pages carry Clearlook's script, so we see our own funnel; empty on any other install
	SelfKey string
	// StaffSees says whether a request may even see that /admin exists (admin spec AD-1); nil = nobody
	StaffSees func(*http.Request) bool

	// WebRemote answers web questions for sites whose numbers live elsewhere (a Cloudflare
	// collector); handled false means the event store answers
	WebRemote func(ctx context.Context, project int64, spec query.Spec) ([][]store.Row, bool, error)

	// ReplayLink says whether /r/{token} is a live recording link (set when replay is on)
	ReplayLink func(ctx context.Context, token string) bool

	Meta   store.MetaStore
	Events store.EventStore
	Queue  store.Queue
	UI     fs.FS // the built React app, embedded

	pagesOnce sync.Once // the build's list of files, read when the first page is sent (first.go)
	pages     map[string]chunk

	BaseURL string
	Secure  bool // cookies over HTTPS only
	// NeedsSetupLink: the first owner needs the one-time link printed at start (always, outside --dev)
	NeedsSetupLink bool
	// SetupCode: a code the hosting template generated (PLATFORM_SETUP_CODE) that stands in for the
	// setup link where nobody reads the server's output (Railway, Render, Fly, cloud templates)
	SetupCode string
	Version   string
	Started   time.Time
	// NodeAuth (development only): while the port is under way, the dev UI signs in against the Node
	// server; this asks it who the cookie belongs to, so ported screens work beside unported ones.
	NodeAuth string
	// Passkeys lets the first owner make a passkey instead of (or as well as) a password
	Passkeys *passkey.Service
	// Wizard: which first-run steps apply (an address when none is set, email when none is set)
	Wizard struct{ Address, Email bool }
	// Legal: who runs this install, for the terms, privacy notice and DPA (PRD 34.4.8)
	Script *ScriptState // the tracking script's integrity watch (WatchScript)

	// MFARequired, when set, says whether this person must sign in with a second step (security PRD
	// 4.1): their session then reaches only the pages that set one up until it has one
	MFARequired func(ctx context.Context, userID int64) bool

	Legal struct {
		Shared                    bool
		Operator, Contact, Region string
	}
}

type ctxKey int

const (
	whoKey ctxKey = iota
	roleKey
)

func (s *Server) db() *sql.DB { return s.Meta.DB() }

// Register mounts the web routes.
func (s *Server) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/security.txt", s.securityTxt)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { send(w, 200, map[string]string{"status": "ok"}) })
	// the hosting templates' health check (Railway, Render, Fly, load balancers)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { send(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /readyz", s.ready)

	mux.HandleFunc("GET /api/bootstrap", s.bootstrap)
	mux.HandleFunc("POST /api/setup", s.setup)
	mux.HandleFunc("POST /api/setup/passkey", s.setupPasskey)
	mux.HandleFunc("POST /api/auth/login", s.login)
	mux.HandleFunc("POST /api/auth/logout", s.logout)
	mux.HandleFunc("GET /api/auth/me", s.signedIn(s.me))
	mux.HandleFunc("GET /api/sites/summary", s.signedIn(s.sitesSummary))
	mux.HandleFunc("POST /api/projects/{id}/query", s.project("viewer", s.query))
	mux.HandleFunc("POST /api/projects/{id}/query/batch", s.project("viewer", s.queryBatch))

	// anything else under /api is not built yet in this binary: say so plainly instead of a 404 page
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		send(w, 501, problem("not_available", "This part is not in the Go server yet. It is being ported."))
	})
	mux.Handle("/", s.ui())
}

/* ── helpers ── */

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

func read(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

func whoOf(r *http.Request) *auth.Who { return r.Context().Value(whoKey).(*auth.Who) }

func (s *Server) signedIn(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who, err := auth.FromRequest(r.Context(), s.db(), r)
		if err != nil {
			send(w, 401, problem("signed_out", "Sign in to continue."))
			return
		}
		if code, msg := s.secondStepGate(r, who); code != "" {
			send(w, 403, problem(code, msg))
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), whoKey, who)))
	}
}

// the pages a person who still owes a second step can reach: who they are, setting one up, leaving
var setupPaths = []string{"/api/auth/me", "/api/auth/mfa", "/api/auth/passkeys", "/api/auth/logout", "/api/bootstrap", "/api/legal"}

// secondStepGate stops a signed-in admin of real data whose session has no second step.
func (s *Server) secondStepGate(r *http.Request, who *auth.Who) (string, string) {
	if s.MFARequired == nil || who.SessionID == nil || who.MFA {
		return "", ""
	}
	for _, p := range setupPaths {
		if r.URL.Path == p || strings.HasPrefix(r.URL.Path, p+"/") {
			return "", ""
		}
	}
	if !s.MFARequired(r.Context(), who.UserID) {
		return "", ""
	}
	var have int
	s.db().QueryRowContext(r.Context(), `SELECT (SELECT count(*) FROM passkeys WHERE user_id = ?) + (SELECT count(*) FROM users WHERE id = ? AND totp_on_at IS NOT NULL)`, who.UserID, who.UserID).Scan(&have)
	if have == 0 {
		return "mfa_required", "You look after real data here, so your account needs a second step. Add a passkey or an authenticator app to carry on."
	}
	return "mfa_step_up", "Sign in again with your passkey or your authenticator app to carry on."
}

// MFARequiredFor is the rule: instance admins, and owners or admins of a team with a project that
// isn't sample data.
func MFARequiredFor(db *sql.DB) func(ctx context.Context, userID int64) bool {
	return func(ctx context.Context, userID int64) bool {
		var n int
		db.QueryRowContext(ctx, `SELECT
			(SELECT count(*) FROM users WHERE id = ? AND is_instance_admin = 1) +
			(SELECT count(*) FROM memberships m JOIN roles ro ON ro.id = m.role_id
				JOIN projects p ON p.organisation_id = m.organisation_id
				WHERE m.user_id = ? AND ro.name IN ('owner', 'admin') AND json_extract(p.settings, '$.demo') IS NULL)`, userID, userID).Scan(&n)
		return n > 0
	}
}

// project: a project you cannot see does not exist, as far as you can tell (404, not 403).
func (s *Server) project(need string, h http.HandlerFunc) http.HandlerFunc {
	if s.NodeAuth != "" {
		return s.nodeProject(need, h)
	}
	return s.signedIn(func(w http.ResponseWriter, r *http.Request) {
		id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
		role := ""
		if err == nil {
			role = auth.ProjectRole(r.Context(), s.db(), whoOf(r), id)
		}
		if role == "" {
			send(w, 404, problem("not_found", "That project does not exist."))
			return
		}
		if auth.Rank(role) < auth.Rank(need) {
			msg := "Viewers can look but not change things. Ask an admin for editor access."
			if need == "admin" {
				msg = "Only project admins can change this."
			}
			send(w, 403, problem("forbidden", msg))
			return
		}
		h(w, r.WithContext(context.WithValue(r.Context(), roleKey, role)))
	})
}

func pid(r *http.Request) int64 {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id
}

/* ── health ── */

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	checks := map[string]string{}
	if err := s.db().PingContext(ctx); err != nil {
		checks["meta"] = err.Error()
	} else {
		checks["meta"] = "ok"
	}
	if _, err := s.Events.Query(ctx, []store.Plan{{SQL: "SELECT 1 AS ok"}}, store.Limits{}); err != nil {
		checks["events"] = err.Error()
	} else {
		checks["events"] = "ok"
	}
	checks["queue"] = "ok"
	ok := true
	for _, v := range checks {
		ok = ok && v == "ok"
	}
	status := 200
	if !ok {
		status = 503
	}
	send(w, status, map[string]any{"status": map[bool]string{true: "ready", false: "not_ready"}[ok], "checks": checks, "queue_depth": s.Queue.Depth(), "engine": s.Events.Engine(), "version": s.Version})
}

/* ── first run (PRD 32.11.5) ── */

// state counts organisations and users. A failed read is an error, never "empty": an empty count
// shows the first-run setup screen, and a database hiccup on 12-17 locked everyone out with it.
func (s *Server) state(ctx context.Context) (orgs, users int, err error) {
	err = s.db().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM organisations), (SELECT count(*) FROM users)`).Scan(&orgs, &users)
	return
}

func (s *Server) bootstrap(w http.ResponseWriter, r *http.Request) {
	orgs, users, err := s.state(r.Context())
	if err != nil {
		slog.Error("bootstrap: cannot read accounts", "err", err)
		send(w, 503, map[string]string{"code": "unavailable", "message": "The server can't read its accounts right now. Try again in a minute."})
		return
	}
	var setup any
	if orgs == 0 {
		setup = "organisation"
	} else if users == 0 {
		setup = "owner"
	}
	out := map[string]any{"setup": setup, "publicUrl": s.BaseURL, "wizard": map[string]bool{"address": s.Wizard.Address, "email": s.Wizard.Email},
		"legal": map[string]any{"shared": s.Legal.Shared, "operator": s.Legal.Operator, "contact": s.Legal.Contact, "region": s.Legal.Region}}
	if setup != nil && s.NeedsSetupLink {
		out["needsLink"] = true
		out["linkOk"] = s.setupTokenOK(r.Context(), r.URL.Query().Get("setup"))
	}
	send(w, 200, out)
}

// setupPasskey: registration options for the owner who does not exist yet (needs the setup link)
func (s *Server) setupPasskey(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name, Email string
		SetupToken  string `json:"setup_token"`
	}
	if err := read(r, &b); err != nil || s.Passkeys == nil {
		send(w, 400, problem("invalid_body", "The form could not be read."))
		return
	}
	if !s.setupTokenOK(r.Context(), b.SetupToken) {
		send(w, 403, problem("setup_link_needed", "Open the setup link printed when the server started. Make a new one with: platform setup-link"))
		return
	}
	var users int
	if err := s.db().QueryRowContext(r.Context(), `SELECT count(*) FROM users`).Scan(&users); err != nil {
		send(w, 503, problem("unavailable", "The server can't read its accounts right now. Try again in a minute."))
		return
	}
	if users > 0 {
		send(w, 409, problem("already_set_up", "This install already has an owner."))
		return
	}
	email := strings.ToLower(strings.TrimSpace(b.Email))
	if !emailRe.MatchString(email) {
		send(w, 400, problem("invalid_email", "Enter a valid email address.", "email"))
		return
	}
	opts, t, err := s.Passkeys.SetupOptions(strings.TrimSpace(b.Name), email)
	if err != nil {
		send(w, 400, problem("passkeys_unavailable", err.Error()))
		return
	}
	send(w, 200, map[string]any{"options": opts, "ticket": t})
}

func (s *Server) setupTokenOK(ctx context.Context, token string) bool {
	if !s.NeedsSetupLink {
		return true
	}
	if token == "" {
		return false
	}
	if len(s.SetupCode) >= 16 && subtle.ConstantTimeCompare([]byte(token), []byte(s.SetupCode)) == 1 {
		users := -1 // a failed read never counts as "no owner yet"
		s.db().QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&users)
		return users == 0
	}
	var one int
	return s.db().QueryRowContext(ctx, `SELECT 1 FROM setup_tokens WHERE token_hash = ? AND used_at IS NULL AND expires_at > ?`,
		hexSha(token), time.Now().UTC().Format(time.RFC3339Nano)).Scan(&one) == nil
}

// MakeSetupLink makes a one-time link for the first owner, valid 24 hours; "" once there is an owner.
func (s *Server) MakeSetupLink(ctx context.Context) (string, error) {
	if _, users, err := s.state(ctx); err != nil {
		return "", err
	} else if users > 0 {
		return "", nil
	}
	tok := auth.Token(24)
	if _, err := s.db().ExecContext(ctx, `INSERT INTO setup_tokens (token_hash, expires_at) VALUES (?, ?)`,
		hexSha(tok), time.Now().UTC().Add(24*time.Hour).Format(time.RFC3339Nano)); err != nil {
		return "", err
	}
	return strings.TrimSuffix(s.BaseURL, "/") + "/?setup=" + tok, nil
}

var emailRe = regexp.MustCompile(`^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$`)

func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Org, Project, Timezone, Email, Name, Password, Describes string
		Interests                                                []string
		SetupToken                                               string `json:"setup_token"`
		Passkey                                                  *struct {
			Ticket     string          `json:"ticket"`
			Credential json.RawMessage `json:"credential"`
		} `json:"passkey"`
	}
	if err := read(r, &b); err != nil {
		send(w, 400, problem("invalid_body", "The form could not be read."))
		return
	}
	if !s.setupTokenOK(r.Context(), b.SetupToken) {
		send(w, 403, problem("setup_link_needed", "Open the setup link printed when the server started. Make a new one with: platform setup-link"))
		return
	}
	email := strings.ToLower(strings.TrimSpace(b.Email))
	if !emailRe.MatchString(email) {
		send(w, 400, problem("invalid_email", "Enter a valid email address.", "email"))
		return
	}
	// a passkey stands in for the password; with one, a password is optional
	var reg *passkey.Registered
	if b.Passkey != nil && s.Passkeys != nil {
		var err error
		if reg, err = s.Passkeys.Verify(b.Passkey.Ticket, b.Passkey.Credential); err != nil {
			send(w, 400, problem("passkey_failed", err.Error(), "passkey"))
			return
		}
	}
	if reg == nil || b.Password != "" {
		if p := auth.PasswordProblem(b.Password); p != "" {
			send(w, 400, problem("weak_password", p, "password"))
			return
		}
	}
	var pwHash any
	if b.Password != "" {
		pwHash = auth.HashPassword(b.Password)
	}
	tz := b.Timezone
	if _, err := time.LoadLocation(tz); tz == "" || err != nil {
		tz = "UTC"
	}
	var projectID int64
	var key string
	err := s.Meta.Tx(r.Context(), func(tx *sql.Tx) error {
		var orgs, users int
		if err := tx.QueryRowContext(r.Context(), `SELECT (SELECT count(*) FROM organisations), (SELECT count(*) FROM users)`).Scan(&orgs, &users); err != nil {
			return err
		}
		if users > 0 {
			return errAlreadySetUp
		}
		profile, _ := json.Marshal(map[string]any{"describes": trim(b.Describes, 60), "interests": b.Interests})
		res, err := tx.ExecContext(r.Context(), `INSERT INTO users (email, name, password_hash, is_instance_admin, email_verified_at, profile) VALUES (?, ?, ?, 1, ?, ?)`,
			email, nullable(trim(strings.TrimSpace(b.Name), 120)), pwHash, time.Now().UTC().Format(time.RFC3339Nano), string(profile))
		if err != nil {
			return err
		}
		uid, _ := res.LastInsertId()
		if reg != nil {
			if err := passkey.SaveSignedIn(r.Context(), tx, uid, reg, "First passkey"); err != nil {
				return err
			}
		}
		if orgs == 0 {
			org, project := strings.TrimSpace(b.Org), strings.TrimSpace(b.Project)
			if org == "" || project == "" {
				field := "org"
				if org != "" {
					field = "project"
				}
				return &fieldErr{field, "Give the organisation and the project a name."}
			}
			res, err := tx.ExecContext(r.Context(), `INSERT INTO organisations (name, slug) VALUES (?, ?)`, org, slug(org)+"-"+auth.Token(3))
			if err != nil {
				return err
			}
			oid, _ := res.LastInsertId()
			res, err = tx.ExecContext(r.Context(), `INSERT INTO projects (id, organisation_id, name, timezone) VALUES (`+store.NextSite+`, ?, ?, ?)`, oid, project, tz)
			if err != nil {
				return err
			}
			projectID, _ = res.LastInsertId()
			for _, env := range []string{"production", "staging", "development"} {
				if _, err := tx.ExecContext(r.Context(), `INSERT INTO environments (project_id, name) VALUES (?, ?)`, projectID, env); err != nil {
					return err
				}
			}
			key = auth.NewWriteKey()
			if _, err := tx.ExecContext(r.Context(), `INSERT INTO api_keys (project_id, organisation_id, kind, prefix, key_hash, created_by, name) VALUES (?, ?, 'write', ?, ?, ?, 'Default write key')`,
				projectID, oid, key[:12], auth.Sha(key), uid); err != nil {
				return err
			}
			// the snippet shows this key later too (write keys are public)
			tx.ExecContext(r.Context(), `UPDATE projects SET settings = json_set(settings, '$.snippet_key', ?) WHERE id = ?`, key, projectID)
		}
		// the owner owns every organisation on the install
		rows, err := tx.QueryContext(r.Context(), `SELECT id FROM organisations`)
		if err != nil {
			return err
		}
		var ids []int64
		for rows.Next() {
			var id int64
			rows.Scan(&id)
			ids = append(ids, id)
		}
		rows.Close()
		for _, id := range ids {
			if err := auth.JoinOrg(r.Context(), tx, uid, id, "owner"); err != nil {
				return err
			}
		}
		if b.SetupToken != "" {
			tx.ExecContext(r.Context(), `UPDATE setup_tokens SET used_at = ? WHERE token_hash = ?`, time.Now().UTC().Format(time.RFC3339Nano), hexSha(b.SetupToken))
		}
		return nil
	})
	var fe *fieldErr
	switch {
	case errors.Is(err, errAlreadySetUp):
		send(w, 409, problem("already_set_up", "This install is set up. Sign in, or ask an owner for an invitation."))
		return
	case errors.As(err, &fe):
		send(w, 400, problem("missing_fields", fe.msg, fe.field))
		return
	case err != nil:
		slog.Error("setup failed", "err", err)
		send(w, 500, problem("internal", "Setup could not be saved. The error is in the server log."))
		return
	}
	var uid int64
	s.db().QueryRowContext(r.Context(), `SELECT id FROM users WHERE email = ?`, email).Scan(&uid)
	method := "password"
	if reg != nil {
		method = "passkey"
	}
	auth.StartSession(r.Context(), s.db(), w, r, uid, method, s.Secure)
	send(w, 200, map[string]any{"projectId": projectID, "writeKey": key})
}

var errAlreadySetUp = errors.New("already set up")

type fieldErr struct{ field, msg string }

func (e *fieldErr) Error() string { return e.msg }

/* ── sign in ── */

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var b struct{ Email, Password string }
	read(r, &b)
	email := strings.ToLower(strings.TrimSpace(b.Email))
	if email == "" || b.Password == "" {
		send(w, 400, problem("missing_fields", "Enter your email and password."))
		return
	}
	// 5 failed tries in 15 minutes for one email locks it for 15 minutes
	since := time.Now().UTC().Add(-15 * time.Minute).Format(time.RFC3339Nano)
	var fails int
	s.db().QueryRowContext(r.Context(), `SELECT count(*) FROM login_attempts WHERE email = ? AND ok = 0 AND at > ?`, email, since).Scan(&fails)
	if fails >= 5 {
		send(w, 429, problem("locked", "Too many tries. Try again in 15 minutes."))
		return
	}
	var uid int64
	var hash sql.NullString
	var ssoOnly sql.NullInt64
	s.db().QueryRowContext(r.Context(), `SELECT u.id, u.password_hash, max(o.enforce_sso) FROM users u
		LEFT JOIN memberships m ON m.user_id = u.id LEFT JOIN organisations o ON o.id = m.organisation_id WHERE u.email = ? GROUP BY u.id`, email).Scan(&uid, &hash, &ssoOnly)
	ok := hash.Valid && auth.VerifyPassword(hash.String, b.Password)
	s.db().ExecContext(r.Context(), `INSERT INTO login_attempts (email, ok, at) VALUES (?, ?, ?)`, email, ok, time.Now().UTC().Format(time.RFC3339Nano))
	if !ok {
		send(w, 401, problem("wrong_password", "That email and password do not match."))
		return
	}
	if ssoOnly.Int64 == 1 {
		send(w, 403, problem("sso_required", `Your organisation signs in with single sign-on. Use "Continue with SSO".`))
		return
	}
	// with an authenticator app, the password is only the first step: the code comes next
	if auth.NeedsSecondStep(r.Context(), s.db(), uid) {
		t, err := auth.Ticket(r.Context(), s.db(), uid, "password")
		if err != nil {
			send(w, 500, problem("internal", "Could not sign you in. Try again."))
			return
		}
		send(w, 200, map[string]any{"mfa_required": true, "ticket": t})
		return
	}
	if err := auth.StartSession(r.Context(), s.db(), w, r, uid, "password", s.Secure); err != nil {
		send(w, 500, problem("internal", "Could not sign you in. Try again."))
		return
	}
	slog.Info("audit", "action", "signed_in", "user_id", uid, "method", "password")
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	auth.EndSession(r.Context(), s.db(), w, r)
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	who := whoOf(r)
	ctx := r.Context()
	var u struct {
		id          int64
		email       string
		name        sql.NullString
		admin       int
		verified    sql.NullString
		hasPassword int
		profile     string
	}
	if err := s.db().QueryRowContext(ctx, `SELECT id, email, name, is_instance_admin, email_verified_at, password_hash IS NOT NULL, profile FROM users WHERE id = ?`, who.UserID).
		Scan(&u.id, &u.email, &u.name, &u.admin, &u.verified, &u.hasPassword, &u.profile); err != nil {
		send(w, 400, problem("not_a_person", "Service keys have no profile."))
		return
	}
	orgs, projects := s.visible(ctx, who)
	var profile any
	json.Unmarshal([]byte(u.profile), &profile)
	send(w, 200, map[string]any{
		"user": map[string]any{"id": u.id, "email": u.email, "name": nullString(u.name), "admin": u.admin == 1, "verified": u.verified.Valid,
			"hasPassword": u.hasPassword == 1, "via": who.Via, "profile": profile},
		"organisations": orgs,
		"projects":      projects,
	})
}

type meOrg struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	EnforceSso bool   `json:"enforceSso"`
}

type meProject struct {
	ID           int64   `json:"id"`
	Name         string  `json:"name"`
	Timezone     string  `json:"timezone"`
	TrackingMode string  `json:"trackingMode"`
	Org          string  `json:"org"`
	OrgID        int64   `json:"orgId"`
	KeyPrefix    *string `json:"keyPrefix"`
	Role         string  `json:"role"`
	// New: a website added in the last 30 days, which opens on Diagnosis instead of Web
	New bool `json:"new"`
	// Cards: owners and admins may turn its numbers into share cards (Settings can switch that off)
	Cards bool `json:"cards"`
}

// visible: the organisations a person belongs to and every project in them they may read. The
// projects list (/api/auth/me) and the all-sites summary both use it, so they never disagree.
func (s *Server) visible(ctx context.Context, who *auth.Who) ([]meOrg, []meProject) {
	orgs := []meOrg{}
	q := `SELECT o.id, o.name, r.name, o.enforce_sso FROM memberships m JOIN organisations o ON o.id = m.organisation_id JOIN roles r ON r.id = m.role_id WHERE m.user_id = ? ORDER BY o.id`
	args := []any{who.UserID}
	if who.Admin && auth.OperatorAllTeams {
		q, args = `SELECT o.id, o.name, 'owner', o.enforce_sso FROM organisations o ORDER BY o.id`, nil
	} else if who.Admin {
		// the operator's own teams, and any team a live support grant opens (as admin)
		q = `SELECT o.id, o.name, r.name, o.enforce_sso FROM memberships m JOIN organisations o ON o.id = m.organisation_id JOIN roles r ON r.id = m.role_id WHERE m.user_id = ?
			UNION SELECT o.id, o.name, 'admin', o.enforce_sso FROM support_access g JOIN organisations o ON o.id = g.organisation_id
			WHERE g.user_id = ? AND g.ended_at IS NULL AND g.expires_at > ? AND o.id NOT IN (SELECT organisation_id FROM memberships WHERE user_id = ?)
			ORDER BY 1`
		args = []any{who.UserID, who.UserID, time.Now().UTC().Format(time.RFC3339Nano), who.UserID}
	}
	rows, err := s.db().QueryContext(ctx, q, args...)
	if err == nil {
		for rows.Next() {
			var o meOrg
			var sso int
			rows.Scan(&o.ID, &o.Name, &o.Role, &sso)
			o.EnforceSso = sso == 1
			orgs = append(orgs, o)
		}
		rows.Close()
	}
	projects := []meProject{}
	for _, o := range orgs {
		rows, err := s.db().QueryContext(ctx, `SELECT p.id, p.name, p.timezone, p.tracking_mode_default,
			(SELECT prefix FROM api_keys k WHERE k.project_id = p.id AND k.kind = 'write' AND k.revoked_at IS NULL ORDER BY id LIMIT 1),
			p.created_at > ? AND coalesce(json_extract(p.settings, '$.site_url'), '') <> '' AND json_extract(p.settings, '$.demo') IS NULL,
			coalesce(json_extract(p.settings, '$.share_cards_off'), 0) = 0
			FROM projects p WHERE p.organisation_id = ? ORDER BY p.id`, time.Now().UTC().AddDate(0, 0, -30).Format(time.RFC3339), o.ID)
		if err != nil {
			continue
		}
		var list []meProject
		for rows.Next() {
			p := meProject{Org: o.Name, OrgID: o.ID}
			var prefix sql.NullString
			rows.Scan(&p.ID, &p.Name, &p.Timezone, &p.TrackingMode, &prefix, &p.New, &p.Cards)
			if prefix.Valid {
				p.KeyPrefix = &prefix.String
			}
			list = append(list, p)
		}
		rows.Close()
		for _, p := range list {
			if p.Role = auth.ProjectRole(ctx, s.db(), who, p.ID); p.Role != "" {
				projects = append(projects, p)
			}
		}
	}
	return orgs, projects
}

/* ── questions ── */

func (s *Server) query(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	status, out := s.cachedAnswer(r.Context(), pid(r), raw)
	send(w, status, out)
}

// queryBatch: POST /api/projects/{id}/query/batch {"queries":[spec, ...]} answers up to 40
// questions in one request, each as {"status", "body"} exactly as /query would. A dashboard asks
// ~40 questions at once; as separate requests the browser queues all but 6, and each queued one
// pays a round trip. Three run at a time, so a small server is not swamped.
func (s *Server) queryBatch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Queries []json.RawMessage `json:"queries"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 4<<20)).Decode(&in); err != nil || len(in.Queries) == 0 {
		send(w, 400, problem("invalid_query", "Send {\"queries\": [...]}."))
		return
	}
	if len(in.Queries) > 40 {
		send(w, 400, problem("too_many", "Ask at most 40 questions at once."))
		return
	}
	type one struct {
		Status int `json:"status"`
		Body   any `json:"body"`
	}
	out := make([]one, len(in.Queries))
	p := pid(r)
	sem := make(chan struct{}, 3)
	var wg sync.WaitGroup
	for i, q := range in.Queries {
		wg.Add(1)
		go func(i int, q []byte) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			st, b := s.cachedAnswer(r.Context(), p, q)
			out[i] = one{st, b}
		}(i, q)
	}
	wg.Wait()
	send(w, 200, map[string]any{"answers": out})
}

// answer: one question, as the status and body /query sends
func (s *Server) answer(ctx context.Context, project int64, raw []byte) (int, any) {
	spec, err := query.Parse(raw)
	if err != nil {
		return 400, problem("invalid_query", "The question could not be read.")
	}
	if s.WebRemote != nil {
		started := time.Now()
		results, handled, err := s.WebRemote(ctx, project, spec)
		if handled {
			var qe *query.Error
			switch {
			case errors.As(err, &qe):
				status := 400
				if qe.Code == "not_available" {
					status = 501
				} else if qe.Code == "collector" {
					status = 502
				}
				return status, problem(qe.Code, qe.Message)
			case err != nil:
				return 502, problem("collector", err.Error())
			default:
				return 200, map[string]any{"results": results, "ms": time.Since(started).Milliseconds(), "engine": "cloudflare", "computed_at": time.Now().UTC().Format(time.RFC3339)}
			}
		}
	}
	spec.PathRules = webgoals.PathRules(s.db(), project) // path cleaning applies to every question
	spec.RolledUntil, spec.RolledTZ = query.Rolled(s.db(), project, "production")
	plans, err := query.Compile(spec, store.Scope{ProjectID: project, Environment: "production"})
	var qe *query.Error
	if errors.As(err, &qe) {
		status := 400
		if qe.Code == "not_available" {
			status = 501
		}
		return status, problem(qe.Code, qe.Message)
	}
	started := time.Now()
	results, err := s.Events.Query(ctx, plans, store.Limits{Timeout: 30 * time.Second, MaxRows: 50000})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return 504, problem("timeout", "This question took longer than 30 seconds. Try a shorter date range or fewer breakdowns.")
		}
		if strings.Contains(err.Error(), "Out of Memory") {
			slog.Error("query ran out of memory", "kind", spec.Kind, "err", err)
			return 503, problem("out_of_memory", "This question needs more memory than the event store may use. Start the server with a larger --duck-memory, or ask over a shorter range.")
		}
		slog.Error("query failed", "kind", spec.Kind, "err", err)
		return 500, problem("query_failed", "This question could not be answered. Check the filters and try again.")
	}
	return 200, map[string]any{"results": results, "ms": time.Since(started).Milliseconds(), "engine": s.Events.Engine(), "computed_at": time.Now().UTC().Format(time.RFC3339)}
}

/* ── the UI: files from the embedded build, index.html for every app route ── */

func (s *Server) ui() http.Handler {
	files := http.FileServerFS(s.UI)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if p != "" && !strings.HasSuffix(p, ".br") && !strings.HasSuffix(p, ".gz") {
			if f, err := s.UI.Open(p); err == nil {
				st, _ := f.Stat()
				f.Close()
				if st != nil && !st.IsDir() {
					// content-hashed assets never change; index.html always revalidates
					if strings.HasPrefix(p, "assets/") {
						w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
					} else if p == "sw.js" {
						w.Header().Set("Cache-Control", "no-cache") // a new service worker must reach phones
					}
					w.Header().Add("Vary", "Accept-Encoding")
					// the build writes .br and .gz next to each file: send the smallest the browser takes
					ae := r.Header.Get("Accept-Encoding")
					for _, enc := range []struct{ ext, name string }{{".br", "br"}, {".gz", "gzip"}} {
						if !strings.Contains(ae, enc.name) {
							continue
						}
						if b, err := fs.ReadFile(s.UI, p+enc.ext); err == nil {
							if ct := mime.TypeByExtension(path.Ext(p)); ct != "" {
								w.Header().Set("Content-Type", ct)
							}
							w.Header().Set("Content-Encoding", enc.name)
							w.Header().Set("Content-Length", strconv.Itoa(len(b)))
							if r.Method != http.MethodHead {
								w.Write(b)
							}
							return
						}
					}
					files.ServeHTTP(w, r)
					return
				}
			}
		}
		// /admin: a plain 404 for everyone but the install's admins, the same as any missing page
		if p := r.URL.Path; (p == "/admin" || strings.HasPrefix(p, "/admin/")) && (s.StaffSees == nil || !s.StaffSees(r)) {
			errpage.Write(w, 404, errpage.Page{Art: errpage.NotFound, Title: "Page not found", Body: "There is nothing at this address."})
			return
		}
		index, err := fs.ReadFile(s.UI, "index.html")
		if err != nil {
			errpage.Write(w, 503, errpage.Page{Art: errpage.Broken, Title: "The app is missing from this build", Body: "Build it with npm run build:web, then rebuild the server."})
			return
		}
		// a shared recording (SR-30): a dead link is a real 404, not the app saying so
		if tok, ok := strings.CutPrefix(r.URL.Path, "/r/"); ok {
			if s.ReplayLink == nil || !s.ReplayLink(r.Context(), strings.Trim(tok, "/")) {
				errpage.Write(w, 404, errpage.Page{Art: errpage.NotFound, Title: "This recording is not shared", Body: "The link ran out or was turned off. Ask whoever sent it for a new one."})
				return
			}
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			w.Header().Set("Referrer-Policy", "no-referrer")
		}
		// approving an AI app (PRD 41.6.2): never inside another site's frame, so a click cannot be stolen
		if strings.HasPrefix(r.URL.Path, "/oauth/approve") || r.URL.Path == "/device" || r.URL.Path == "/connect/site" {
			w.Header().Set("Content-Security-Policy", appCSP+"; frame-ancestors 'none'")
			w.Header().Set("X-Frame-Options", "DENY")
			w.Header().Set("Referrer-Policy", "no-referrer")
		}
		// shared analytics pages: never indexed, and they may be embedded anywhere (?embed=1)
		if strings.HasPrefix(r.URL.Path, "/share/") {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			w.Header().Set("Content-Security-Policy", appCSP+"; frame-ancestors *")
		}
		// a report sent to a client: for whoever has the link, and for no search engine
		if strings.HasPrefix(r.URL.Path, "/client/") {
			w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			w.Header().Set("Referrer-Policy", "no-referrer")
		}
		// every other app page: only this site may frame it (our own "Am I safe?" checks, PRD 31)
		if w.Header().Get("Content-Security-Policy") == "" {
			w.Header().Set("Content-Security-Policy", appCSP+"; frame-ancestors 'self'")
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		// our own script on our own app, never on shared pages, recordings or the AI approval screens
		if s.SelfKey != "" && !strings.HasPrefix(r.URL.Path, "/share/") && !strings.HasPrefix(r.URL.Path, "/client/") && !strings.HasPrefix(r.URL.Path, "/r/") && !strings.HasPrefix(r.URL.Path, "/oauth/") && r.URL.Path != "/device" && r.URL.Path != "/connect/site" {
			index = bytes.Replace(index, []byte("</head>"), []byte(`<script defer src="/s/latest/w.js" data-key="`+html.EscapeString(s.SelfKey)+`"></script></head>`), 1)
		}
		if r.Method == http.MethodGet {
			var private bool
			if index, private = s.first(index, r); private {
				w.Header().Set("Cache-Control", "no-store") // it names the person signed in: the Back button must not bring it up after they leave
			}
		}
		w.Write(index)
	})
}

/* ── small things ── */

func trim(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullString(n sql.NullString) any {
	if n.Valid {
		return n.String
	}
	return nil
}

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slug(s string) string {
	v := strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if v == "" {
		return "org"
	}
	return v
}

func hexSha(s string) string { return hex.EncodeToString(auth.Sha(s)) }

// Guard is the project check for routes other packages mount: a project you cannot see is a 404.
func (s *Server) Guard(need string, h http.HandlerFunc) http.HandlerFunc { return s.project(need, h) }

/* ── the development bridge to the Node server ── */

type nodeMe struct {
	User struct {
		ID    int64  `json:"id"`
		Email string `json:"email"`
		Admin bool   `json:"admin"`
	} `json:"user"`
	Projects []struct {
		ID       int64  `json:"id"`
		Name     string `json:"name"`
		Timezone string `json:"timezone"`
		OrgID    int64  `json:"orgId"`
		Org      string `json:"org"`
		Role     string `json:"role"`
	} `json:"projects"`
}

func (s *Server) nodeProject(need string, h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequestWithContext(r.Context(), "GET", strings.TrimSuffix(s.NodeAuth, "/")+"/api/auth/me", nil)
		req.Header.Set("Cookie", r.Header.Get("Cookie"))
		if a := r.Header.Get("Authorization"); a != "" {
			req.Header.Set("Authorization", a)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			send(w, 503, problem("unavailable", "The Node server is not answering on "+s.NodeAuth+"."))
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			send(w, 401, problem("signed_out", "Sign in to continue."))
			return
		}
		var me nodeMe
		json.NewDecoder(resp.Body).Decode(&me)
		id := pid(r)
		role := ""
		for _, p := range me.Projects {
			if p.ID == id {
				role = p.Role
				// mirror the organisation and project so this store's rows can point at them
				s.db().ExecContext(r.Context(), `INSERT INTO organisations (id, name, slug) VALUES (?, ?, ?) ON CONFLICT (id) DO UPDATE SET name = excluded.name`, p.OrgID, p.Org, fmt.Sprintf("node-%d", p.OrgID))
				s.db().ExecContext(r.Context(), `INSERT INTO projects (id, organisation_id, name, timezone) VALUES (?, ?, ?, ?) ON CONFLICT (id) DO UPDATE SET name = excluded.name, timezone = excluded.timezone`, p.ID, p.OrgID, p.Name, p.Timezone)
			}
		}
		if role == "" {
			send(w, 404, problem("not_found", "That project does not exist."))
			return
		}
		if auth.Rank(role) < auth.Rank(need) {
			send(w, 403, problem("forbidden", "Viewers can look but not change things. Ask an admin for editor access."))
			return
		}
		who := &auth.Who{UserID: me.User.ID, Email: me.User.Email, Admin: me.User.Admin, Via: "node"}
		ctx := context.WithValue(context.WithValue(r.Context(), whoKey, who), roleKey, role)
		h(w, r.WithContext(ctx))
	}
}

// Person guards a route that needs someone signed in (or a key) but no project: organisations,
// personal keys, sessions. In development with --node-auth, Node says who the cookie belongs to.
func (s *Server) Person(h http.HandlerFunc) http.HandlerFunc {
	if s.NodeAuth == "" {
		return s.signedIn(h)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		req, _ := http.NewRequestWithContext(r.Context(), "GET", strings.TrimSuffix(s.NodeAuth, "/")+"/api/auth/me", nil)
		req.Header.Set("Cookie", r.Header.Get("Cookie"))
		if a := r.Header.Get("Authorization"); a != "" {
			req.Header.Set("Authorization", a)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			send(w, 503, problem("unavailable", "The Node server is not answering on "+s.NodeAuth+"."))
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			send(w, 401, problem("signed_out", "Sign in to continue."))
			return
		}
		var me nodeMe
		json.NewDecoder(resp.Body).Decode(&me)
		who := &auth.Who{UserID: me.User.ID, Email: me.User.Email, Admin: me.User.Admin, Via: "node"}
		h(w, r.WithContext(context.WithValue(r.Context(), whoKey, who)))
	}
}

// WhoOf is who is asking on a guarded request, or nil.
func WhoOf(r *http.Request) *auth.Who {
	w, _ := r.Context().Value(whoKey).(*auth.Who)
	return w
}

// RoleOf is the project role a guarded project request runs with.
func RoleOf(r *http.Request) string {
	v, _ := r.Context().Value(roleKey).(string)
	return v
}

// UserID is the signed-in person on a guarded request (0 for keys without a person).
func UserID(r *http.Request) int64 {
	if w, ok := r.Context().Value(whoKey).(*auth.Who); ok {
		return w.UserID
	}
	return 0
}

// appCSP is the app's Content Security Policy (security PRD 3.4, B7): scripts only from this server,
// so a visitor's text that slipped past escaping still cannot run. Replays rebuild the visitor's
// page in a frame that shares this policy, so its styles, images and fonts may come from https
// sites and inline styles are allowed; scripts never are. Each page adds its own frame-ancestors.
const appCSP = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline' https:; img-src 'self' data: blob: https:; " +
	"font-src 'self' data: https:; media-src 'self' blob:; connect-src 'self'; worker-src 'self' blob:; frame-src 'self'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'"

// SafeHeaders adds the headers every response should carry: browsers never guess file types,
// and page addresses do not leak in full to other sites. (Framing rules are per page, above.)
func SafeHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		// no camera, microphone, location or payment from any page here; passkeys stay on
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), interest-cohort=()")
		// HTTPS that a proxy in front ended still counts: tell browsers to keep using it
		if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
			if h.Get("Strict-Transport-Security") == "" {
				h.Set("Strict-Transport-Security", "max-age=31536000")
			}
		}
		if h.Get("Referrer-Policy") == "" {
			h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		}
		next.ServeHTTP(w, r)
	})
}

// securityTxt: GET /.well-known/security.txt (RFC 9116). The shared server sends reports to Clearlook's
// security inbox; a self-hosted one to the contact its operator set, and has none without one.
func (s *Server) securityTxt(w http.ResponseWriter, r *http.Request) {
	contact, policy := s.Legal.Contact, ""
	if s.Legal.Shared {
		contact, policy = "security@clearlook.dev", "https://clearlook.dev/security"
	}
	if contact == "" {
		http.NotFound(w, r)
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Contact: mailto:%s\n", contact)
	fmt.Fprintf(&b, "Expires: %s\n", time.Now().UTC().AddDate(1, 0, 0).Truncate(24*time.Hour).Format(time.RFC3339))
	b.WriteString("Preferred-Languages: en\n")
	if policy != "" {
		fmt.Fprintf(&b, "Policy: %s\n", policy)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Write([]byte(b.String()))
}
