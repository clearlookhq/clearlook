package admin

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"github.com/clearlookhq/clearlook/internal/auth"
)

/* ─────────────────────────────────────────────────────────
 * SSO SIGN-IN (PRD 17.2), the Go side of apps/app/src/server/sso.ts
 *   start      by email domain or provider id; Authorization Code
 *              with PKCE, state and nonce kept 10 minutes in memory
 *   callback   redirect URL built from the base URL only, never from
 *              request headers; the person is found by provider and
 *              subject, then by email, else made on the spot, with the
 *              role the group rules give
 * ───────────────────────────────────────────────────────── */

type ssoProvider struct {
	ID, OrgID      int64
	Issuer, Client string
	Secret         []byte
	DefaultRole    string
	Rules          []struct{ Claim, Value, Role string }
}

type pending struct {
	provider        int64
	verifier, nonce string
	at              time.Time
}

var (
	ssoMu      sync.Mutex
	ssoPending = map[string]pending{}
	ssoCache   = map[int64]struct {
		at time.Time
		p  *oidc.Provider
	}{}
)

func (a *API) home(q string) string {
	if q == "" {
		return strings.TrimSuffix(a.BaseURL, "/") + "/"
	}
	return strings.TrimSuffix(a.BaseURL, "/") + "/?" + q
}

func randomString(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (a *API) loadProvider(ctx context.Context, where string, arg any) (*ssoProvider, error) {
	var p ssoProvider
	var rules string
	err := a.db().QueryRowContext(ctx, `SELECT id, organisation_id, issuer, client_id, client_secret_enc, default_role, role_rules FROM oidc_providers WHERE enabled = 1 AND `+where+` ORDER BY id LIMIT 1`, arg).
		Scan(&p.ID, &p.OrgID, &p.Issuer, &p.Client, &p.Secret, &p.DefaultRole, &rules)
	if err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(rules), &p.Rules)
	return &p, nil
}

func (a *API) oidcFor(ctx context.Context, p *ssoProvider) (*oidc.Provider, *oauth2.Config, error) {
	ssoMu.Lock()
	hit, ok := ssoCache[p.ID]
	ssoMu.Unlock()
	var prov *oidc.Provider
	if ok && time.Since(hit.at) < time.Hour {
		prov = hit.p
	} else {
		dctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		var err error
		if prov, err = oidc.NewProvider(dctx, p.Issuer); err != nil {
			return nil, nil, err
		}
		ssoMu.Lock()
		ssoCache[p.ID] = struct {
			at time.Time
			p  *oidc.Provider
		}{time.Now(), prov}
		ssoMu.Unlock()
	}
	secret := ""
	if len(p.Secret) > 0 {
		op, ok := a.Sealer.(interface{ Open([]byte) (string, error) })
		if !ok {
			return nil, nil, errors.New("client secret cannot be opened")
		}
		s, err := op.Open(p.Secret)
		if err != nil {
			return nil, nil, fmt.Errorf("open client secret: %w", err)
		}
		secret = s
	}
	cfg := &oauth2.Config{ClientID: p.Client, ClientSecret: secret, Endpoint: prov.Endpoint(), RedirectURL: a.callback(), Scopes: []string{oidc.ScopeOpenID, "email", "profile"}}
	if secret != "" {
		cfg.Endpoint.AuthStyle = oauth2.AuthStyleInParams // client_secret_post, as Node did
	}
	return prov, cfg, nil
}

func (a *API) ssoStart(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	var p *ssoProvider
	var err error
	if id := r.URL.Query().Get("provider"); id != "" && id != "0" {
		p, err = a.loadProvider(r.Context(), "id = ?", id)
	} else {
		p, err = a.loadProvider(r.Context(), "EXISTS (SELECT 1 FROM json_each(domains) WHERE lower(value) = ?)", domain)
	}
	if err != nil {
		q := "sso=none"
		if domain != "" {
			q += "&domain=" + url.QueryEscape(domain)
		}
		http.Redirect(w, r, a.home(q), http.StatusFound)
		return
	}
	_, cfg, err := a.oidcFor(r.Context(), p)
	if err != nil {
		slog.Warn("sso start failed", "provider", p.ID, "err", err)
		http.Redirect(w, r, a.home("sso=unreachable"), http.StatusFound)
		return
	}
	state, nonce, verifier := randomString(24), randomString(24), oauth2.GenerateVerifier()
	ssoMu.Lock()
	for k, v := range ssoPending { // forget anything older than 10 minutes
		if time.Since(v.at) > 10*time.Minute {
			delete(ssoPending, k)
		}
	}
	ssoPending[state] = pending{provider: p.ID, verifier: verifier, nonce: nonce, at: time.Now()}
	ssoMu.Unlock()
	http.Redirect(w, r, cfg.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier)), http.StatusFound)
}

func (a *API) ssoCallback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	state := r.URL.Query().Get("state")
	ssoMu.Lock()
	saved, ok := ssoPending[state]
	delete(ssoPending, state)
	ssoMu.Unlock()
	if !ok || state == "" || time.Since(saved.at) > 10*time.Minute {
		http.Redirect(w, r, a.home("sso=expired"), http.StatusFound)
		return
	}
	p, err := a.loadProvider(ctx, "id = ?", saved.provider)
	if err != nil {
		http.Redirect(w, r, a.home("sso=none"), http.StatusFound)
		return
	}
	fail := func(why string, err error) {
		slog.Warn("sso callback failed", "provider", p.ID, "err", err)
		slog.Info("audit", "action", "login_failed", "method", "sso", "provider_id", p.ID)
		http.Redirect(w, r, a.home("sso="+why), http.StatusFound)
	}
	if e := r.URL.Query().Get("error"); e != "" {
		fail("failed", errors.New(e+": "+r.URL.Query().Get("error_description")))
		return
	}
	prov, cfg, err := a.oidcFor(ctx, p)
	if err != nil {
		fail("unreachable", err)
		return
	}
	tok, err := cfg.Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(saved.verifier))
	if err != nil {
		fail("failed", err)
		return
	}
	raw, _ := tok.Extra("id_token").(string)
	idt, err := prov.Verifier(&oidc.Config{ClientID: p.Client}).Verify(ctx, raw)
	if err != nil {
		fail("failed", err)
		return
	}
	if idt.Nonce != saved.nonce {
		fail("failed", errors.New("nonce mismatch"))
		return
	}
	var claims map[string]any
	idt.Claims(&claims)
	email := strings.ToLower(strings.TrimSpace(fmt.Sprint(claims["email"])))
	if claims["email"] == nil || email == "" {
		http.Redirect(w, r, a.home("sso=no_email"), http.StatusFound)
		return
	}
	if v, ok := claims["email_verified"].(bool); ok && !v {
		http.Redirect(w, r, a.home("sso=unverified_email"), http.StatusFound)
		return
	}
	name, _ := claims["name"].(string)
	if name == "" {
		g, _ := claims["given_name"].(string)
		f, _ := claims["family_name"].(string)
		name = strings.TrimSpace(g + " " + f)
	}
	role := ssoRole(p, claims)
	uid, err := a.ssoUser(ctx, p, idt.Subject, email, name, role)
	if err != nil {
		fail("failed", err)
		return
	}
	if err := auth.StartSession(ctx, a.db(), w, r, uid, "sso", strings.HasPrefix(a.BaseURL, "https://")); err != nil {
		fail("failed", err)
		return
	}
	http.Redirect(w, r, a.home(""), http.StatusFound)
}

// ssoRole: the strongest role a group rule gives, else the provider's default.
func ssoRole(p *ssoProvider, claims map[string]any) string {
	values := func(claim string) []string {
		switch v := claims[claim].(type) {
		case nil:
			return nil
		case []any:
			out := make([]string, len(v))
			for i, x := range v {
				out[i] = fmt.Sprint(x)
			}
			return out
		default:
			return []string{fmt.Sprint(v)}
		}
	}
	has := func(role string) bool {
		for _, r := range p.Rules {
			if role != "" && r.Role != role {
				continue
			}
			for _, v := range values(r.Claim) {
				if v == r.Value {
					return true
				}
			}
		}
		return false
	}
	switch {
	case has("admin"):
		return "admin"
	case has(""):
		return "member"
	}
	return p.DefaultRole
}

func (a *API) ssoUser(ctx context.Context, p *ssoProvider, sub, email, name, role string) (int64, error) {
	tx, err := a.db().BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var uid int64
	if err := tx.QueryRowContext(ctx, `SELECT user_id FROM user_identities WHERE provider_id = ? AND subject = ?`, p.ID, sub).Scan(&uid); err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			return 0, err
		}
		if tx.QueryRowContext(ctx, `SELECT id FROM users WHERE email = ?`, email).Scan(&uid) != nil {
			var n any
			if name != "" {
				n = name
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO users (email, name, email_verified_at) VALUES (?, ?, ?)`, email, n, time.Now().UTC().Format(time.RFC3339Nano))
			if err != nil {
				return 0, err
			}
			uid, _ = res.LastInsertId()
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_identities (provider_id, subject, user_id) VALUES (?, ?, ?)`, p.ID, sub, uid); err != nil {
			return 0, err
		}
	}
	// join on first sign-in; a rule can change a role but never demotes an owner
	var cur string
	err = tx.QueryRowContext(ctx, `SELECT r.name FROM memberships m JOIN roles r ON r.id = m.role_id WHERE m.user_id = ? AND m.organisation_id = ?`, uid, p.OrgID).Scan(&cur)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if err := auth.JoinOrg(ctx, tx, uid, p.OrgID, role); err != nil {
			return 0, err
		}
	case err != nil:
		return 0, err
	case cur != "owner" && cur != role && len(p.Rules) > 0:
		if err := auth.JoinOrg(ctx, tx, uid, p.OrgID, role); err != nil {
			return 0, err
		}
	}
	return uid, tx.Commit()
}
