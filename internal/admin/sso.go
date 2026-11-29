package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/safehttp"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* ── single sign-on providers per organisation (PRD 17.2) ──
 * Client secrets are sealed with the instance key. "SSO only" needs an owner who has signed in
 * with SSO, so a broken provider cannot lock everyone out. */

type rule struct {
	Claim string `json:"claim"`
	Value string `json:"value"`
	Role  string `json:"role"`
}

func (a *API) callback() string { return a.appURL() + "/api/auth/sso/callback" }

func (a *API) ssoAdmin(r *http.Request, orgID int64) string {
	role := auth.OrgRole(r.Context(), a.db(), a.who(r), orgID)
	if role == "owner" || role == "admin" {
		return role
	}
	return ""
}

const providerCols = `id, name, issuer, client_id, client_secret_enc IS NOT NULL, domains, default_role, role_rules, enabled, created_at`

func scanProvider(sc interface{ Scan(...any) error }) (map[string]any, error) {
	var id int64
	var name, issuer, client, domains, def, rules, created string
	var hasSecret, enabled bool
	if err := sc.Scan(&id, &name, &issuer, &client, &hasSecret, &domains, &def, &rules, &enabled, &created); err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "name": name, "issuer": issuer, "client_id": client, "has_secret": hasSecret, "domains": jsonOf(domains),
		"default_role": def, "role_rules": jsonOf(rules), "enabled": enabled, "created_at": created}, nil
}

func (a *API) ssoList(w http.ResponseWriter, r *http.Request) {
	orgID := intPath(r, "oid")
	if a.ssoAdmin(r, orgID) == "" {
		send(w, 404, bad("not_found", "Not found."))
		return
	}
	rows, err := a.db().QueryContext(r.Context(), `SELECT `+providerCols+` FROM oidc_providers WHERE organisation_id = ? ORDER BY id`, orgID)
	if err != nil {
		send(w, 500, bad("internal", "Providers could not be read."))
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	for rows.Next() {
		if p, err := scanProvider(rows); err == nil {
			list = append(list, p)
		}
	}
	var enforce bool
	a.db().QueryRowContext(r.Context(), `SELECT enforce_sso FROM organisations WHERE id = ?`, orgID).Scan(&enforce)
	send(w, 200, map[string]any{"providers": list, "enforce": enforce, "callback": a.callback()})
}

var domainRe = regexp.MustCompile(`^[a-z0-9.-]+\.[a-z]{2,}$`)

// discover checks the issuer answers with an OpenID configuration naming itself.
func discover(ctx context.Context, issuer string) error {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(issuer, "/")+"/.well-known/openid-configuration", nil)
	resp, err := safehttp.Client(safehttp.Options{Timeout: 8 * time.Second}).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("it answered %s", resp.Status)
	}
	var doc struct {
		Issuer                string `json:"issuer"`
		AuthorizationEndpoint string `json:"authorization_endpoint"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc) != nil || doc.AuthorizationEndpoint == "" {
		return errors.New("the answer is not an OpenID configuration")
	}
	if strings.TrimSuffix(doc.Issuer, "/") != strings.TrimSuffix(issuer, "/") {
		return fmt.Errorf("it names itself %s", doc.Issuer)
	}
	return nil
}

func (a *API) ssoAdd(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	orgID := intPath(r, "oid")
	if a.ssoAdmin(r, orgID) == "" {
		send(w, 404, bad("not_found", "Not found."))
		return
	}
	var b struct {
		Name         string           `json:"name"`
		Issuer       string           `json:"issuer"`
		ClientID     string           `json:"client_id"`
		ClientSecret string           `json:"client_secret"`
		Domains      []string         `json:"domains"`
		DefaultRole  string           `json:"default_role"`
		RoleRules    []map[string]any `json:"role_rules"`
	}
	read(r, &b)
	name := strings.TrimSpace(b.Name)
	if len([]rune(name)) > 80 {
		name = string([]rune(name)[:80])
	}
	u, err := url.Parse(strings.TrimSpace(b.Issuer))
	local := u != nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
	if err != nil || u.Host == "" || (u.Scheme != "https" && !(local && u.Scheme == "http")) {
		send(w, 400, bad("invalid_issuer", "Enter the issuer address, starting with https://.", "issuer"))
		return
	}
	issuer := strings.TrimSuffix(u.String(), "/")
	client := strings.TrimSpace(b.ClientID)
	if name == "" || client == "" {
		field := "client_id"
		if name == "" {
			field = "name"
		}
		send(w, 400, bad("missing_fields", "Give the provider a name and its client ID.", field))
		return
	}
	// check it answers before saving, so a typo shows now and not at someone's sign-in
	d := a.Discover
	if d == nil {
		d = discover
	}
	if err := d(ctx, issuer); err != nil {
		msg := err.Error()
		if len(msg) > 120 {
			msg = msg[:120]
		}
		send(w, 400, bad("discovery_failed", "That issuer did not answer with an OpenID configuration ("+msg+").", "issuer"))
		return
	}
	domains := []string{}
	seen := map[string]bool{}
	for _, x := range b.Domains {
		x = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(x)), "@")
		if domainRe.MatchString(x) && !seen[x] && len(domains) < 20 {
			seen[x] = true
			domains = append(domains, x)
		}
	}
	rules := []rule{}
	for _, x := range b.RoleRules {
		claim, _ := x["claim"].(string)
		if claim == "" {
			claim = "groups"
		}
		value, _ := x["value"].(string)
		role := "member"
		if x["role"] == "admin" {
			role = "admin"
		}
		if value != "" && len(rules) < 50 {
			rules = append(rules, rule{Claim: cut(claim, 60), Value: cut(value, 200), Role: role})
		}
	}
	def := "member"
	if b.DefaultRole == "admin" {
		def = "admin"
	}
	var sealed any
	if b.ClientSecret != "" {
		if a.Sealer == nil {
			send(w, 500, bad("internal", "This server has no key to store secrets with."))
			return
		}
		sealed = a.Sealer.Seal(b.ClientSecret)
	}
	dj, _ := json.Marshal(domains)
	rj, _ := json.Marshal(rules)
	res, err := a.db().ExecContext(ctx, `INSERT INTO oidc_providers (organisation_id, name, issuer, client_id, client_secret_enc, domains, default_role, role_rules) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		orgID, name, issuer, client, sealed, string(dj), def, string(rj))
	if err != nil {
		send(w, 500, bad("internal", "The provider could not be saved."))
		return
	}
	id, _ := res.LastInsertId()
	audit("sso_provider_added", "organisation_id", orgID, "provider_id", id, "by", a.who(r).UserID)
	p, _ := scanProvider(a.db().QueryRowContext(ctx, `SELECT `+providerCols+` FROM oidc_providers WHERE id = ?`, id))
	send(w, 200, p)
}

func cut(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func (a *API) ssoRemove(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	orgID, sid := intPath(r, "oid"), intPath(r, "sid")
	if a.ssoAdmin(r, orgID) == "" {
		send(w, 404, bad("not_found", "Not found."))
		return
	}
	var left int
	var enforce bool
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM oidc_providers WHERE organisation_id = ? AND enabled AND id <> ?`, orgID, sid).Scan(&left)
	a.db().QueryRowContext(ctx, `SELECT enforce_sso FROM organisations WHERE id = ?`, orgID).Scan(&enforce)
	if enforce && left == 0 {
		send(w, 409, bad("sso_enforced", `Turn off "SSO only" before removing the last provider.`))
		return
	}
	a.db().ExecContext(ctx, `UPDATE oidc_providers SET enabled = 0, updated_at = ? WHERE id = ? AND organisation_id = ?`, now(), sid, orgID)
	audit("sso_provider_removed", "organisation_id", orgID, "provider_id", sid, "by", a.who(r).UserID)
	send(w, 200, map[string]bool{"ok": true})
}

// ssoEnforce: "SSO only" needs a working provider and an owner who has signed in through it.
func (a *API) ssoEnforce(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	orgID := intPath(r, "oid")
	if a.ssoAdmin(r, orgID) != "owner" {
		send(w, 403, bad("forbidden", "Only owners can change how everyone signs in."))
		return
	}
	var b struct {
		Enforce bool `json:"enforce"`
	}
	read(r, &b)
	if b.Enforce {
		var one int
		err := a.db().QueryRowContext(ctx, `SELECT 1 FROM memberships m JOIN roles r ON r.id = m.role_id JOIN user_identities i ON i.user_id = m.user_id
			JOIN oidc_providers p ON p.id = i.provider_id AND p.enabled AND p.organisation_id = m.organisation_id
			WHERE m.organisation_id = ? AND r.name = 'owner' LIMIT 1`, orgID).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) || err != nil {
			send(w, 409, bad("owner_without_sso", "An owner has to sign in with SSO once first, so a broken provider cannot lock everyone out."))
			return
		}
	}
	a.db().ExecContext(ctx, `UPDATE organisations SET enforce_sso = ?, updated_at = ? WHERE id = ?`, b.Enforce, now(), orgID)
	audit("sso_enforce_changed", "organisation_id", orgID, "enforce", b.Enforce, "by", a.who(r).UserID)
	send(w, 200, map[string]bool{"ok": true})
}
