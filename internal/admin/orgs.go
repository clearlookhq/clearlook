package admin

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // project time zones must resolve on hosts without a zoneinfo directory

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/quota"
)

var orgRoles = map[string]bool{"owner": true, "admin": true, "member": true}
var projectRoles = map[string]bool{"admin": true, "editor": true, "viewer": true}

var Scopes = []string{
	"events:write", "query:read", "query:sql", "insights:read", "insights:write", "dashboards:read", "dashboards:write", "users:read", "users:delete",
	"exports:read", "exports:write", "imports:write", "releases:write", "audit:read", "members:write", "settings:write",
}

// needOrgAdmin: owners and admins pass; members get 403; anyone else 404.
func (a *API) needOrgAdmin(w http.ResponseWriter, r *http.Request, orgID int64) string {
	role := auth.OrgRole(r.Context(), a.db(), a.who(r), orgID)
	if role == "owner" || role == "admin" {
		return role
	}
	if role != "" {
		send(w, 403, bad("forbidden", "Only organisation admins can manage members."))
	} else {
		send(w, 404, bad("not_found", "That organisation does not exist."))
	}
	return ""
}

func (a *API) ownerCount(r *http.Request, orgID int64) int {
	var n int
	a.db().QueryRowContext(r.Context(), `SELECT count(*) FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.organisation_id = ? AND r.name = 'owner'`, orgID).Scan(&n)
	return n
}

func (a *API) memberRole(r *http.Request, uid, orgID int64) string {
	var role string
	a.db().QueryRowContext(r.Context(), `SELECT r.name FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.user_id = ? AND m.organisation_id = ?`, uid, orgID).Scan(&role)
	return role
}

/* ── members ── */

func (a *API) members(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	orgID := intPath(r, "oid")
	you := auth.OrgRole(ctx, a.db(), a.who(r), orgID)
	if you == "" {
		send(w, 404, bad("not_found", "That organisation does not exist."))
		return
	}
	rows, err := a.db().QueryContext(ctx, `
		SELECT u.id, u.email, u.name, u.last_login_at, u.password_hash IS NOT NULL, r.name,
		       EXISTS (SELECT 1 FROM user_identities i WHERE i.user_id = u.id),
		       EXISTS (SELECT 1 FROM passkeys k WHERE k.user_id = u.id),
		       coalesce((SELECT s.method FROM sessions s WHERE s.user_id = u.id AND s.method IN ('password', 'passkey', 'sso', 'phone') ORDER BY s.created_at DESC LIMIT 1), ''),
		       coalesce((SELECT json_group_object(pr.project_id, pr.role) FROM project_roles pr JOIN projects p ON p.id = pr.project_id WHERE pr.user_id = u.id AND p.organisation_id = ?), '{}')
		  FROM memberships m JOIN users u ON u.id = m.user_id JOIN roles r ON r.id = m.role_id
		 WHERE m.organisation_id = ?
		 ORDER BY CASE r.name WHEN 'owner' THEN 0 WHEN 'admin' THEN 1 ELSE 2 END, lower(coalesce(u.name, u.email))`, orgID, orgID)
	if err != nil {
		send(w, 500, bad("internal", "Members could not be read."))
		return
	}
	members := []map[string]any{}
	for rows.Next() {
		var id int64
		var email, role, projects string
		var name, last sql.NullString
		var hasPw, sso, passkey bool
		var lastMethod string
		rows.Scan(&id, &email, &name, &last, &hasPw, &role, &sso, &passkey, &lastMethod, &projects)
		login := "password"
		if sso {
			login = "SSO"
			if hasPw {
				login = "password and SSO"
			}
		}
		members = append(members, map[string]any{"id": id, "email": email, "name": nullStr(name), "last_login_at": nullStr(last), "has_password": hasPw,
			"role": role, "sso": sso, "projects": jsonOf(projects), "login": login,
			// how they signed in most recently, and whether they have a passkey at all
			"last_method": lastMethod, "passkey": passkey})
	}
	rows.Close()
	invites := []map[string]any{}
	if you != "member" {
		ir, err := a.db().QueryContext(ctx, `SELECT hex(token_hash), email, org_role, project_roles, expires_at, created_at FROM auth_tokens
			WHERE organisation_id = ? AND kind = 'invite' AND used_at IS NULL AND expires_at > ? ORDER BY created_at DESC`, orgID, now())
		if err == nil {
			for ir.Next() {
				var id, email, pr, exp, created string
				var role sql.NullString
				ir.Scan(&id, &email, &role, &pr, &exp, &created)
				invites = append(invites, map[string]any{"id": strings.ToLower(id), "email": email, "org_role": nullStr(role), "project_roles": jsonOf(pr), "expires_at": exp, "created_at": created})
			}
			ir.Close()
		}
	}
	projects := []map[string]any{}
	pr, err := a.db().QueryContext(ctx, `SELECT id, name, default_member_role FROM projects WHERE organisation_id = ? ORDER BY id`, orgID)
	if err == nil {
		for pr.Next() {
			var id int64
			var name, def string
			pr.Scan(&id, &name, &def)
			projects = append(projects, map[string]any{"id": id, "name": name, "defaultRole": def})
		}
		pr.Close()
	}
	send(w, 200, map[string]any{"you": you, "members": members, "invites": invites, "projects": projects})
}

func (a *API) invite(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	orgID := intPath(r, "oid")
	me := a.needOrgAdmin(w, r, orgID)
	if me == "" {
		return
	}
	var b struct {
		Email        string            `json:"email"`
		Role         string            `json:"role"`
		ProjectRoles map[string]string `json:"project_roles"`
	}
	read(r, &b)
	email := strings.ToLower(strings.TrimSpace(b.Email))
	if !emailRe.MatchString(email) {
		send(w, 400, bad("invalid_email", "Enter a valid email address.", "email"))
		return
	}
	role := b.Role
	if !orgRoles[role] {
		role = "member"
	}
	if role == "owner" && me != "owner" {
		send(w, 403, bad("forbidden", "Only owners can invite owners."))
		return
	}
	var one int
	if a.db().QueryRowContext(ctx, `SELECT 1 FROM memberships m JOIN users u ON u.id = m.user_id WHERE u.email = ? AND m.organisation_id = ?`, email, orgID).Scan(&one) == nil {
		send(w, 409, bad("already_member", email+" is already a member.", "email"))
		return
	}
	if ok, msg := quota.Room(ctx, a.db(), orgID, "seats"); !ok {
		send(w, 403, bad("quota_reached", msg))
		return
	}
	pr := map[string]string{}
	for k, v := range b.ProjectRoles {
		if n, err := strconv.ParseInt(k, 10, 64); err == nil && projectRoles[v] {
			pr[strconv.FormatInt(n, 10)] = v
		}
	}
	prj, _ := json.Marshal(pr)
	who := a.who(r)
	tok := auth.Token(32)
	var by any
	if who.UserID != 0 {
		by = who.UserID
	}
	if _, err := a.db().ExecContext(ctx, `INSERT INTO auth_tokens (token_hash, kind, email, organisation_id, org_role, project_roles, invited_by, expires_at) VALUES (?, 'invite', ?, ?, ?, ?, ?, ?)`,
		auth.Sha(tok), email, orgID, role, string(prj), by, ts(time.Now().Add(7*24*time.Hour))); err != nil {
		send(w, 500, bad("internal", "The invitation could not be saved."))
		return
	}
	var org string
	a.db().QueryRowContext(ctx, `SELECT name FROM organisations WHERE id = ?`, orgID).Scan(&org)
	link := a.appURL() + "/join?token=" + tok
	inviter := who.Name
	if inviter == "" {
		inviter = who.Email
	}
	emailed, err := a.mail(ctx, email, "Join "+org, mailtpl.Email{Preheader: "The link works for 7 days.", Label: "Invitation", Title: "Join " + org + " on Clearlook", Art: "invite",
		Body:   []string{inviter + " invited you to " + org + ". You'll see its sites' analytics, uptime and errors."},
		Button: &mailtpl.Button{Label: "Accept the invitation", URL: link}, Footnote: "The link works for 7 days. If you weren't expecting this, ignore it."})
	if err != nil {
		audit("mail_failed", "to", email, "error", err.Error())
	}
	audit("member_invited", "organisation_id", orgID, "email", email, "role", role, "by", who.UserID)
	send(w, 200, map[string]any{"ok": true, "link": link, "emailed": emailed || (a.Mail.URL != "" && err == nil)})
}

func (a *API) cancelInvite(w http.ResponseWriter, r *http.Request) {
	orgID := intPath(r, "oid")
	if a.needOrgAdmin(w, r, orgID) == "" {
		return
	}
	id := r.PathValue("iid")
	if !hexID.MatchString(id) {
		send(w, 404, bad("not_found", "That invitation does not exist."))
		return
	}
	h, _ := hex.DecodeString(id)
	a.db().ExecContext(r.Context(), `UPDATE auth_tokens SET used_at = ? WHERE token_hash = ? AND organisation_id = ? AND kind = 'invite'`, now(), h, orgID)
	send(w, 200, map[string]bool{"ok": true})
}

func (a *API) changeMember(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	orgID, uid := intPath(r, "oid"), intPath(r, "uid")
	me := a.needOrgAdmin(w, r, orgID)
	if me == "" {
		return
	}
	var b struct {
		Role         *string            `json:"role"`
		ProjectRoles map[string]*string `json:"project_roles"`
	}
	read(r, &b)
	cur := a.memberRole(r, uid, orgID)
	if cur == "" {
		send(w, 404, bad("not_found", "That member does not exist."))
		return
	}
	if b.Role != nil {
		role := *b.Role
		if !orgRoles[role] {
			send(w, 400, bad("invalid_role", "Pick owner, admin or member."))
			return
		}
		if (role == "owner" || cur == "owner") && me != "owner" {
			send(w, 403, bad("forbidden", "Only owners can change who is an owner."))
			return
		}
		if cur == "owner" && role != "owner" && a.ownerCount(r, orgID) <= 1 {
			send(w, 409, bad("last_owner", "Every organisation needs an owner. Make someone else an owner first."))
			return
		}
		a.db().ExecContext(ctx, `UPDATE memberships SET role_id = (SELECT id FROM roles WHERE organisation_id IS NULL AND name = ?) WHERE user_id = ? AND organisation_id = ?`, role, uid, orgID)
		audit("member_role_changed", "organisation_id", orgID, "user_id", uid, "from", cur, "to", role, "by", a.who(r).UserID)
	}
	for k, v := range b.ProjectRoles {
		pid, err := strconv.ParseInt(k, 10, 64)
		if err != nil {
			continue
		}
		var one int
		if a.db().QueryRowContext(ctx, `SELECT 1 FROM projects WHERE id = ? AND organisation_id = ?`, pid, orgID).Scan(&one) != nil {
			continue
		}
		switch {
		case v == nil || *v == "default":
			a.db().ExecContext(ctx, `DELETE FROM project_roles WHERE project_id = ? AND user_id = ?`, pid, uid)
		case projectRoles[*v]:
			a.db().ExecContext(ctx, `INSERT INTO project_roles (project_id, user_id, role) VALUES (?, ?, ?) ON CONFLICT (project_id, user_id) DO UPDATE SET role = excluded.role`, pid, uid, *v)
		}
	}
	send(w, 200, map[string]bool{"ok": true})
}

func (a *API) removeMember(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	orgID, uid := intPath(r, "oid"), intPath(r, "uid")
	me := a.needOrgAdmin(w, r, orgID)
	if me == "" {
		return
	}
	cur := a.memberRole(r, uid, orgID)
	if cur == "" {
		send(w, 404, bad("not_found", "That member does not exist."))
		return
	}
	if cur == "owner" && me != "owner" {
		send(w, 403, bad("forbidden", "Only owners can remove an owner."))
		return
	}
	if cur == "owner" && a.ownerCount(r, orgID) <= 1 {
		send(w, 409, bad("last_owner", "Every organisation needs an owner. Make someone else an owner first."))
		return
	}
	a.db().ExecContext(ctx, `DELETE FROM project_roles WHERE user_id = ? AND project_id IN (SELECT id FROM projects WHERE organisation_id = ?)`, uid, orgID)
	a.db().ExecContext(ctx, `DELETE FROM memberships WHERE user_id = ? AND organisation_id = ?`, uid, orgID)
	// nothing left to reach: their keys and sessions end too
	var one int
	if a.db().QueryRowContext(ctx, `SELECT 1 FROM memberships WHERE user_id = ?`, uid).Scan(&one) != nil {
		a.db().ExecContext(ctx, `UPDATE api_keys SET revoked_at = ? WHERE created_by = ? AND kind = 'personal' AND revoked_at IS NULL`, now(), uid)
		a.db().ExecContext(ctx, `UPDATE sessions SET revoked_at = ? WHERE user_id = ? AND revoked_at IS NULL`, now(), uid)
	}
	audit("member_removed", "organisation_id", orgID, "user_id", uid, "by", a.who(r).UserID)
	send(w, 200, map[string]bool{"ok": true})
}

/* ── project settings ── */

func (a *API) settings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	var b struct {
		DefaultMemberRole *string `json:"default_member_role"`
		Name              *string `json:"name"`
		Timezone          *string `json:"timezone"`
		SiteURL           *string `json:"site_url"`
		Currency          *string `json:"currency"`
	}
	read(r, &b)
	if b.SiteURL != nil && strings.TrimSpace(*b.SiteURL) != "" {
		u, err := siteURL(*b.SiteURL)
		if err != nil {
			send(w, 400, bad("invalid_url", "Type the site's address, like example.com.", "site_url"))
			return
		}
		v := u.Scheme + "://" + u.Host
		b.SiteURL = &v
	}
	if b.Currency != nil {
		if c := strings.ToUpper(strings.TrimSpace(*b.Currency)); len(c) != 3 || strings.Trim(c, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
			send(w, 400, bad("invalid_currency", "Pick a currency.", "currency"))
			return
		} else {
			b.Currency = &c
		}
	}
	if b.SiteURL != nil {
		a.db().ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.site_url', ?), updated_at = ? WHERE id = ?`, strings.TrimSpace(*b.SiteURL), now(), pid)
	}
	if b.Currency != nil {
		a.db().ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.currency', ?), updated_at = ? WHERE id = ?`, *b.Currency, now(), pid)
	}
	if b.DefaultMemberRole != nil {
		if v := *b.DefaultMemberRole; v != "none" && v != "viewer" && v != "editor" {
			send(w, 400, bad("invalid_role", "Pick none, viewer or editor."))
			return
		}
	}
	if b.Timezone != nil {
		if _, err := time.LoadLocation(*b.Timezone); err != nil || *b.Timezone == "" || *b.Timezone == "Local" {
			send(w, 400, bad("invalid_timezone", "That timezone is not known."))
			return
		}
	}
	if b.DefaultMemberRole != nil {
		a.db().ExecContext(ctx, `UPDATE projects SET default_member_role = ?, updated_at = ? WHERE id = ?`, *b.DefaultMemberRole, now(), pid)
	}
	if b.Name != nil && strings.TrimSpace(*b.Name) != "" {
		name := strings.TrimSpace(*b.Name)
		if len([]rune(name)) > 120 {
			name = string([]rune(name)[:120])
		}
		a.db().ExecContext(ctx, `UPDATE projects SET name = ?, updated_at = ? WHERE id = ?`, name, now(), pid)
	}
	if b.Timezone != nil {
		a.db().ExecContext(ctx, `UPDATE projects SET timezone = ?, updated_at = ? WHERE id = ?`, *b.Timezone, now(), pid)
	}
	audit("project_settings_changed", "project_id", pid, "by", a.who(r).UserID)
	send(w, 200, map[string]bool{"ok": true})
}

/* ── personal and service keys ── */

const keyAlpha = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

func secret(prefix string) string {
	b := make([]byte, 32)
	rand.Read(b)
	for i := range b {
		b[i] = keyAlpha[int(b[i])%len(keyAlpha)]
	}
	return prefix + "_" + string(b)
}

func (a *API) keys(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	who := a.who(r)
	rows, err := a.db().QueryContext(ctx, `
		SELECT k.id, k.kind, k.name, k.prefix, k.scopes, k.project_ids, k.organisation_id, k.expires_at, k.last_used_at, k.created_at, u.name, u.email
		  FROM api_keys k LEFT JOIN users u ON u.id = k.created_by
		 WHERE k.revoked_at IS NULL AND ((k.kind = 'personal' AND k.created_by = ?)
		    OR (k.kind = 'service' AND k.organisation_id IN (SELECT m.organisation_id FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.user_id = ? AND r.name IN ('owner','admin'))))
		 ORDER BY k.created_at DESC, k.id DESC`, who.UserID, who.UserID)
	if err != nil {
		send(w, 500, bad("internal", "Keys could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id int64
		var kind, prefix, scopes, created string
		var name, projects, exp, last, creator, creatorEmail sql.NullString
		var org sql.NullInt64
		rows.Scan(&id, &kind, &name, &prefix, &scopes, &projects, &org, &exp, &last, &created, &creator, &creatorEmail)
		var pids any
		if projects.Valid && projects.String != "" {
			pids = jsonOf(projects.String)
		}
		var o any
		if org.Valid {
			o = org.Int64
		}
		out = append(out, map[string]any{"id": id, "kind": kind, "name": nullStr(name), "prefix": prefix, "scopes": jsonOf(scopes), "project_ids": pids,
			"organisation_id": o, "expires_at": nullStr(exp), "last_used_at": nullStr(last), "created_at": created, "creator": nullStr(creator), "creator_email": nullStr(creatorEmail)})
	}
	send(w, 200, map[string]any{"keys": out, "scopes": Scopes})
}

func (a *API) makeKey(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	who := a.who(r)
	if who.Via == "personal" || who.Via == "service" {
		send(w, 403, bad("session_needed", "Make keys from the app, signed in."))
		return
	}
	var b struct {
		Kind        string   `json:"kind"`
		Name        string   `json:"name"`
		Scopes      []string `json:"scopes"`
		ProjectIDs  []int64  `json:"project_ids"`
		OrgID       int64    `json:"org_id"`
		ExpiresDays float64  `json:"expires_days"`
	}
	read(r, &b)
	name := strings.TrimSpace(b.Name)
	if len([]rune(name)) > 80 {
		name = string([]rune(name)[:80])
	}
	if name == "" {
		send(w, 400, bad("missing_name", "Give the key a name, so you know what uses it.", "name"))
		return
	}
	known := map[string]bool{}
	for _, s := range Scopes {
		known[s] = true
	}
	scopes := []string{}
	seen := map[string]bool{}
	for _, s := range b.Scopes {
		if known[s] && !seen[s] {
			seen[s] = true
			scopes = append(scopes, s)
		}
	}
	if len(scopes) == 0 {
		send(w, 400, bad("missing_scopes", "Pick at least one thing the key can do.", "scopes"))
		return
	}
	projects := []int64{}
	pseen := map[int64]bool{}
	for _, p := range b.ProjectIDs {
		if !pseen[p] {
			pseen[p] = true
			projects = append(projects, p)
		}
	}
	var orgID any
	prefix := "pat"
	switch b.Kind {
	case "service":
		prefix = "svc"
		role := auth.OrgRole(ctx, a.db(), who, b.OrgID)
		if role != "owner" && role != "admin" {
			send(w, 403, bad("forbidden", "Only organisation admins can make service keys."))
			return
		}
		for _, p := range projects {
			var one int
			if a.db().QueryRowContext(ctx, `SELECT 1 FROM projects WHERE id = ? AND organisation_id = ?`, p, b.OrgID).Scan(&one) != nil {
				send(w, 400, bad("invalid_project", "A project is not in this organisation."))
				return
			}
		}
		orgID = b.OrgID
	case "personal":
		// viewers cannot make secret keys: every project needs editor or admin
		list := projects
		if len(list) == 0 {
			rows, _ := a.db().QueryContext(ctx, `SELECT p.id FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id WHERE m.user_id = ?`, who.UserID)
			if rows != nil {
				for rows.Next() {
					var id int64
					rows.Scan(&id)
					list = append(list, id)
				}
				rows.Close()
			}
		}
		some, allOK := false, true
		for _, p := range list {
			role := auth.ProjectRole(ctx, a.db(), who, p)
			if role == "editor" || role == "admin" {
				some = true
			} else {
				allOK = false
			}
		}
		if !some || (len(projects) > 0 && !allOK) {
			send(w, 403, bad("forbidden", "Viewers cannot make secret keys. Ask an admin for editor access."))
			return
		}
	default:
		send(w, 400, bad("invalid_kind", "A key is personal or a service key."))
		return
	}
	var exp any
	if b.ExpiresDays > 0 {
		d := int(b.ExpiresDays)
		if d < 1 {
			d = 1
		}
		if d > 730 {
			d = 730
		}
		exp = ts(time.Now().Add(time.Duration(d) * 24 * time.Hour))
	}
	key := secret(prefix)
	sj, _ := json.Marshal(scopes)
	var pj any
	if len(projects) > 0 {
		b, _ := json.Marshal(projects)
		pj = string(b)
	}
	var by any
	if who.UserID != 0 {
		by = who.UserID
	}
	res, err := a.db().ExecContext(ctx, `INSERT INTO api_keys (kind, name, prefix, key_hash, scopes, project_ids, organisation_id, created_by, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.Kind, name, key[:12], auth.Sha(key), string(sj), pj, orgID, by, exp)
	if err != nil {
		send(w, 500, bad("internal", "The key could not be saved."))
		return
	}
	id, _ := res.LastInsertId()
	audit("key_created", "key_id", id, "kind", b.Kind, "scopes", scopes, "by", who.UserID)
	// shown once: only the hash stays
	send(w, 200, map[string]any{"id": id, "key": key})
}

func (a *API) revokeKey(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	who := a.who(r)
	id := intPath(r, "kid")
	var kind string
	var by, org sql.NullInt64
	err := a.db().QueryRowContext(ctx, `SELECT kind, created_by, organisation_id FROM api_keys WHERE id = ? AND revoked_at IS NULL AND kind IN ('personal','service')`, id).Scan(&kind, &by, &org)
	mine := err == nil && kind == "personal" && by.Int64 == who.UserID && who.UserID != 0
	admin := false
	if err == nil && kind == "service" {
		role := auth.OrgRole(ctx, a.db(), who, org.Int64)
		admin = role == "owner" || role == "admin"
	}
	if !mine && !admin {
		send(w, 404, bad("not_found", "That key does not exist."))
		return
	}
	a.db().ExecContext(ctx, `UPDATE api_keys SET revoked_at = ? WHERE id = ?`, now(), id)
	audit("key_revoked", "key_id", id, "by", who.UserID)
	send(w, 200, map[string]bool{"ok": true})
}

/* ── project write keys ── */

func (a *API) writeKeys(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db().QueryContext(r.Context(), `SELECT id, name, prefix, allowed_origins, expires_at, last_used_at, created_at, allowed_ips FROM api_keys
		WHERE project_id = ? AND kind = 'write' AND revoked_at IS NULL AND (expires_at IS NULL OR expires_at > ?) ORDER BY created_at, id`, intPath(r, "id"), now())
	if err != nil {
		send(w, 500, bad("internal", "Keys could not be read."))
		return
	}
	defer rows.Close()
	keys := []map[string]any{}
	for rows.Next() {
		var id int64
		var prefix, created string
		var name, origins, exp, last, ips sql.NullString
		rows.Scan(&id, &name, &prefix, &origins, &exp, &last, &created, &ips)
		var o any
		if origins.Valid && origins.String != "" {
			o = jsonOf(origins.String)
		}
		var ip any
		if ips.Valid && ips.String != "" {
			ip = jsonOf(ips.String)
		}
		keys = append(keys, map[string]any{"id": id, "name": nullStr(name), "prefix": prefix, "allowed_origins": o, "allowed_ips": ip, "expires_at": nullStr(exp), "last_used_at": nullStr(last), "created_at": created})
	}
	send(w, 200, map[string]any{"keys": keys})
}

// rotate: a new write key; the old one keeps working for the overlap (0 to 30 days), then stops.
// makeWriteKey: a new write key for a project (shown once). A project can be left without one
// (all revoked, or made elsewhere), and rotating needs one to start from.
func (a *API) makeWriteKey(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	var b struct{ Name string }
	read(r, &b)
	name := strings.TrimSpace(b.Name)
	if name == "" {
		name = "Write key"
	}
	if len(name) > 80 {
		name = name[:80]
	}
	var org int64
	if a.db().QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, pid).Scan(&org) != nil {
		send(w, 404, bad("not_found", "That project does not exist."))
		return
	}
	var live int
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE project_id = ? AND kind = 'write' AND revoked_at IS NULL`, pid).Scan(&live)
	if live >= 10 {
		send(w, 400, bad("too_many", "A project can have 10 write keys. Revoke one first."))
		return
	}
	who := a.who(r)
	var by any
	if who.UserID != 0 {
		by = who.UserID
	}
	key := auth.NewWriteKey()
	res, err := a.db().ExecContext(ctx, `INSERT INTO api_keys (project_id, organisation_id, kind, name, prefix, key_hash, created_by) VALUES (?, ?, 'write', ?, ?, ?, ?)`,
		pid, org, name, key[:12], auth.Sha(key), by)
	if err != nil {
		send(w, 500, bad("internal", "The key could not be made."))
		return
	}
	id, _ := res.LastInsertId()
	audit("write_key_made", "project_id", pid, "key_id", id, "by", who.UserID)
	send(w, 201, map[string]any{"id": id, "key": key})
}

func (a *API) rotate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid, kid := intPath(r, "id"), intPath(r, "kid")
	var b struct {
		OverlapDays *float64 `json:"overlap_days"`
	}
	read(r, &b)
	days := 7
	if b.OverlapDays != nil {
		days = int(*b.OverlapDays)
	}
	if days < 0 {
		days = 0
	}
	if days > 30 {
		days = 30
	}
	var org sql.NullInt64
	var origins, name, ips sql.NullString
	if a.db().QueryRowContext(ctx, `SELECT organisation_id, allowed_origins, name, allowed_ips FROM api_keys WHERE id = ? AND project_id = ? AND kind = 'write' AND revoked_at IS NULL`, kid, pid).Scan(&org, &origins, &name, &ips) != nil {
		send(w, 404, bad("not_found", "That key does not exist."))
		return
	}
	if !name.Valid {
		name = sql.NullString{String: "Write key", Valid: true}
	}
	who := a.who(r)
	var by any
	if who.UserID != 0 {
		by = who.UserID
	}
	key := auth.NewWriteKey()
	err := a.Meta.Tx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO api_keys (project_id, organisation_id, kind, name, prefix, key_hash, allowed_origins, allowed_ips, created_by, rotated_from) VALUES (?, ?, 'write', ?, ?, ?, ?, ?, ?, ?)`,
			pid, org, name.String, key[:12], auth.Sha(key), origins, ips, by, kid); err != nil {
			return err
		}
		if days == 0 {
			_, err := tx.ExecContext(ctx, `UPDATE api_keys SET revoked_at = ? WHERE id = ?`, now(), kid)
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE api_keys SET expires_at = ? WHERE id = ?`, ts(time.Now().Add(time.Duration(days)*24*time.Hour)), kid)
		return err
	})
	if err != nil {
		send(w, 500, bad("internal", "The key could not be rotated."))
		return
	}
	audit("write_key_rotated", "project_id", pid, "key_id", kid, "overlap_days", days, "by", who.UserID)
	send(w, 200, map[string]any{"key": key, "overlap_days": days})
}

func (a *API) revokeWriteKey(w http.ResponseWriter, r *http.Request) {
	pid, kid := intPath(r, "id"), intPath(r, "kid")
	res, err := a.db().ExecContext(r.Context(), `UPDATE api_keys SET revoked_at = ? WHERE id = ? AND project_id = ? AND kind = 'write' AND revoked_at IS NULL`, now(), kid, pid)
	if err != nil || affected(res) == 0 {
		send(w, 404, bad("not_found", "That key does not exist."))
		return
	}
	audit("write_key_revoked", "project_id", pid, "key_id", kid, "by", a.who(r).UserID)
	send(w, 200, map[string]bool{"ok": true})
}

func affected(res sql.Result) int64 {
	if res == nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return n
}
