// Package admin is the settings side of the management API, ported from the Node server with the
// same JSON shapes (PRD 17.2 to 17.5, 7.6, 10.9):
//
//	members     organisation roles (owner, admin, member) plus a role per project; invitations by
//	            email or a copied link; the last owner can never be removed or demoted
//	keys        personal (pat_) and service (svc_) keys with scopes, shown once, stored as SHA-256;
//	            project write keys with rotation and an overlap window
//	sessions    your own sessions, signed out one by one; name and password
//	sso         OIDC providers per organisation and "SSO only"
//	people      links between user ids, erasure with a certificate, export as JSON Lines
package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/notify"
	"github.com/clearlookhq/clearlook/internal/shared"
	"github.com/clearlookhq/clearlook/internal/store"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

// Sealer encrypts secrets at rest (the instance key); notify.Sealer is one.
type Sealer interface {
	Seal(plain string) []byte
}

type API struct {
	Shared bool // the free hosted server: llms.txt links its pricing and limits
	// SiteGate: the safety switch; while closed, new hosted sites wait (PRD 7.5). nil = always open
	SiteGate *shared.SiteGate
	// CopyErase sends a deletion to the team's own copies (export.Engine.Erase); nil: none
	CopyErase func(ctx context.Context, project int64, what, cond string, args []any, kinds []string) error
	// ForgetCards removes a deleted site's kept share card pictures
	ForgetCards func(ctx context.Context, project int64) error
	// ReplayDelete removes recordings (replay.Service.Delete); an erasure uses it for the person's visits
	ReplayDelete func(ctx context.Context, project int64, sessions []string) (int, error)
	Meta         store.MetaStore
	Events       store.EventStore
	BaseURL      string
	Mail         notify.SMTP
	Sealer       Sealer
	// Person guards routes that need someone signed in but no project (server.Person).
	Person func(http.HandlerFunc) http.HandlerFunc
	// Who reads who is asking from a guarded request (server.WhoOf).
	Who func(*http.Request) *auth.Who
	// Discover fetches an issuer's OpenID configuration; nil uses HTTP (tests replace it).
	Discover func(ctx context.Context, issuer string) error
	// NewSite sets up the rest for a website just added (uptime, status page, alerts: PRD 34.5.2)
	NewSite func(ctx context.Context, projectID int64, siteURL string, userID int64)
	// DataDir is where exports are written (<data-dir>/exports)
	DataDir string
	// AIEnabled is the install's AI switch (PLATFORM_AI=off): /SKILL.md, /skills and /llms.txt answer 404 when off
	AIEnabled func(ctx context.Context) bool
	// DSNKey makes or reads the project's error DSN key (errors.API.DSNKey); nil leaves DSNs to the Errors page
	DSNKey func(ctx context.Context, projectID int64) string
	// EventsDB is the event store's database: deleting an account purges a removed site's rows from it
	EventsDB *sql.DB
	// ReplayDir holds recordings on disk, one folder per site (replay.Service.Dir); "" = none
	ReplayDir string
}

func (a *API) db() *sql.DB { return a.Meta.DB() }

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := a.Person
	// organisations
	mux.HandleFunc("GET /api/auth/sso/start", a.ssoStart)
	mux.HandleFunc("GET /api/auth/sso/callback", a.ssoCallback)
	mux.HandleFunc("GET /api/orgs/{oid}/members", p(a.members))
	mux.HandleFunc("GET /api/orgs/{oid}/audit", p(a.auditLog))
	mux.HandleFunc("PATCH /api/orgs/{oid}/members/{uid}", p(a.changeMember))
	mux.HandleFunc("DELETE /api/orgs/{oid}/members/{uid}", p(a.removeMember))
	mux.HandleFunc("POST /api/orgs/{oid}/invites", p(a.invite))
	mux.HandleFunc("DELETE /api/orgs/{oid}/invites/{iid}", p(a.cancelInvite))
	mux.HandleFunc("GET /api/orgs/{oid}/sso", p(a.ssoList))
	mux.HandleFunc("POST /api/orgs/{oid}/sso", p(a.ssoAdd))
	mux.HandleFunc("PATCH /api/orgs/{oid}/sso", p(a.ssoEnforce))
	mux.HandleFunc("DELETE /api/orgs/{oid}/sso/{sid}", p(a.ssoRemove))
	mux.HandleFunc("POST /api/orgs/{oid}/projects", p(a.addSite))
	mux.HandleFunc("GET /api/orgs/{oid}/site-waitlist", p(a.siteWaitlist))
	mux.HandleFunc("GET /api/site-connect", p(a.siteConnectInfo))
	mux.HandleFunc("POST /api/site-connect", p(a.siteConnect))
	mux.HandleFunc("POST /api/site-connect/token", a.siteConnectToken)
	mux.HandleFunc("GET /downloads/wordpress.zip", a.wordpressZip)
	mux.HandleFunc("PATCH /api/orgs/{oid}", p(a.renameOrg))
	mux.HandleFunc("POST /api/orgs/{oid}/exports", p(a.startExport))
	mux.HandleFunc("GET /api/orgs/{oid}/exports", p(a.listExports))
	mux.HandleFunc("GET /api/orgs/{oid}/exports/{eid}/download", p(a.downloadExport))
	// joining by invitation (no session yet)
	mux.HandleFunc("GET /api/auth/invite-info", a.inviteInfo)
	mux.HandleFunc("POST /api/auth/signup", a.signup)
	// you
	mux.HandleFunc("PATCH /api/auth/me", p(a.changeMe))
	mux.HandleFunc("GET /api/auth/me/close", p(a.closeInfo))
	mux.HandleFunc("POST /api/auth/me/close", p(a.closeAccount))
	mux.HandleFunc("GET /api/auth/sessions", p(a.sessions))
	mux.HandleFunc("DELETE /api/auth/sessions/{sid}", p(a.endSession))
	mux.HandleFunc("GET /api/keys", p(a.keys))
	mux.HandleFunc("POST /api/keys", p(a.makeKey))
	mux.HandleFunc("DELETE /api/keys/{kid}", p(a.revokeKey))
	// a project
	pr := "/api/projects/{id}"
	mux.HandleFunc("PATCH "+pr+"/settings", guard("admin", a.settings))
	mux.HandleFunc("GET "+pr+"/connect", guard("viewer", a.connectInfo))
	mux.HandleFunc("POST "+pr+"/connect/check", guard("editor", a.connectCheck))
	mux.HandleFunc("POST "+pr+"/connect/send", guard("editor", a.sendToDeveloper))
	mux.HandleFunc("GET /api/install/{token}", a.installStatus)
	mux.HandleFunc("GET "+pr+"/setup-checklist", guard("viewer", a.setupChecklist))
	mux.HandleFunc("GET "+pr+"/script-version", guard("viewer", a.scriptVersion))
	mux.HandleFunc("GET /api/instance/script-versions", p(a.scriptVersions))
	mux.HandleFunc("POST "+pr+"/setup-checklist/dismiss", guard("editor", a.dismissChecklist))
	mux.HandleFunc("POST "+pr+"/setup-checklist/skip", guard("editor", a.skipChecklist))
	mux.HandleFunc("POST "+pr+"/setup-code", guard("editor", a.makeSetupCode))
	mux.HandleFunc("GET /SKILL.md", a.skillMD)
	mux.HandleFunc("GET /setup.md", a.setupMD)
	mux.HandleFunc("GET /skills/{name}/SKILL.md", a.frameworkSkill)
	mux.HandleFunc("GET /llms.txt", a.llmsTxt)
	mux.HandleFunc("GET "+pr+"/keys", guard("viewer", a.writeKeys))
	mux.HandleFunc("POST "+pr+"/keys", guard("admin", a.makeWriteKey))
	mux.HandleFunc("POST "+pr+"/keys/{kid}/rotate", guard("admin", a.rotate))
	mux.HandleFunc("PATCH "+pr+"/keys/{kid}", guard("admin", a.limitKey))
	mux.HandleFunc("DELETE "+pr+"/keys/{kid}", guard("admin", a.revokeWriteKey))
	mux.HandleFunc("GET "+pr+"/persons/link-preview", guard("viewer", a.linkPreview))
	mux.HandleFunc("POST "+pr+"/persons/link", guard("editor", a.link))
	mux.HandleFunc("GET "+pr+"/persons/links", guard("viewer", a.links))
	mux.HandleFunc("DELETE "+pr+"/persons/links/{lid}", guard("editor", a.unlink))
	mux.HandleFunc("GET "+pr+"/persons/{pid}/export", guard("admin", a.export))
	mux.HandleFunc("GET "+pr+"/erasures", guard("admin", a.erasures))
	mux.HandleFunc("POST "+pr+"/erasures", guard("admin", a.erase))
	mux.HandleFunc("POST "+pr+"/erasures/purge", guard("admin", a.purge))
	mux.HandleFunc("GET "+pr+"/erasures/{eid}/certificate", guard("admin", a.certificate))
}

/* ── helpers ── */

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func bad(code, msg string, field ...string) map[string]any {
	m := map[string]any{"code": code, "message": msg}
	if len(field) > 0 && field[0] != "" {
		m["field"] = field[0]
	}
	return m
}

func read(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(v)
}

func intPath(r *http.Request, name string) int64 {
	v, _ := strconv.ParseInt(r.PathValue(name), 10, 64)
	return v
}

const stamp = "2006-01-02T15:04:05.000Z"

func ts(t time.Time) string { return t.UTC().Format(stamp) }
func now() string           { return ts(time.Now()) }

var emailRe = regexp.MustCompile(`^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$`)
var hexID = regexp.MustCompile(`^[a-f0-9]{64}$`)

func nullStr(n sql.NullString) any {
	if n.Valid {
		return n.String
	}
	return nil
}

func jsonOf(s string) any {
	var v any
	if json.Unmarshal([]byte(s), &v) != nil {
		return nil
	}
	return v
}

// audit writes structured lines from v0.1, so history exists before the audit log screen (PRD 17.4).
func audit(action string, kv ...any) {
	slog.Info("audit", append([]any{"action", action}, kv...)...)
}

func (a *API) who(r *http.Request) *auth.Who {
	if w := a.Who(r); w != nil {
		return w
	}
	return &auth.Who{}
}

func (a *API) secure() bool { return strings.HasPrefix(a.BaseURL, "https://") }

func (a *API) mail(ctx context.Context, to, subject string, e mailtpl.Email) (bool, error) {
	html, text := mailtpl.Render(a.BaseURL, e)
	if a.Mail.URL == "" {
		slog.Info("mail not set up; the link is in this log", "to", to, "subject", subject, "text", text)
		return false, nil
	}
	_, err := notify.SendMail(ctx, a.Mail, []string{to}, subject, text, html, nil)
	return err == nil, err
}

func (a *API) appURL() string { return strings.TrimSuffix(a.BaseURL, "/") }
