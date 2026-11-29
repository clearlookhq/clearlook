package export

// Cloudflare R2 in one step. The person gives us a short-lived way into their Cloudflare account:
// either an OAuth popup (when this install has a Cloudflare OAuth client) or one token made from
// a link that opens Cloudflare's token page already filled in. With it we:
//
//	1. create a private bucket for the copy
//	2. make an account token that reaches only that bucket (Bucket Item Read and Write)
//	3. turn it into S3 credentials as Cloudflare documents: the key id is the token's id, the
//	   secret is the SHA-256 of its value (developers.cloudflare.com/r2/api/tokens)
//	4. write the connection check
//	5. give the broad access back: the setup token is deleted, the OAuth grant revoked
//
// so what we keep is a key to one bucket, the same as when someone types the keys in.

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// Cloudflare is this install's optional OAuth client (PLATFORM_CLOUDFLARE_CLIENT_ID and _SECRET).
type Cloudflare struct {
	ClientID, ClientSecret string
	RedirectURL            string // <base>/oauth/cloudflare/callback
	// Scopes asked for; read the names from GET /client/v4/oauth/scopes when registering the client
	Scopes string
	// tests point these at a fake
	API, AuthURL, TokenURL, RevokeURL string
}

func (c Cloudflare) OAuthReady() bool { return c.ClientID != "" && c.ClientSecret != "" }

func (c Cloudflare) api() string {
	if c.API != "" {
		return c.API
	}
	return "https://api.cloudflare.com/client/v4"
}

// TemplateURL opens Cloudflare's token page with the two permissions setup needs already ticked
func TemplateURL() string {
	perms := `[{"key":"workers_r2","type":"edit"},{"key":"account_api_tokens","type":"edit"}]`
	return "https://dash.cloudflare.com/?to=/:account/api-tokens&permissionGroupKeys=" + url.QueryEscape(perms) +
		"&name=" + url.QueryEscape("Clearlook setup (deleted after use)")
}

type cfAccount struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type cfClient struct {
	api    string
	bearer string
	hc     *http.Client
}

type cfResp struct {
	Success bool `json:"success"`
	Errors  []struct {
		Code    int
		Message string
	} `json:"errors"`
	Result json.RawMessage `json:"result"`
}

func (c *cfClient) do(ctx context.Context, method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, c.api+path, r)
	req.Header.Set("Authorization", "Bearer "+c.bearer)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.hc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	var cr cfResp
	json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&cr)
	if res.StatusCode/100 != 2 || !cr.Success {
		msg := res.Status
		if len(cr.Errors) > 0 {
			msg = cr.Errors[0].Message
		}
		err := fmt.Errorf("Cloudflare said: %s", msg)
		if res.StatusCode == 401 || res.StatusCode == 403 {
			return classed{"auth_revoked", err}
		}
		return err
	}
	if out != nil && len(cr.Result) > 0 {
		return json.Unmarshal(cr.Result, out)
	}
	return nil
}

// ErrPickAccount: the access reaches more than one Cloudflare account; the screen asks which
type ErrPickAccount struct{ Accounts []cfAccount }

func (e ErrPickAccount) Error() string { return "pick a Cloudflare account" }

var nonSlug = regexp.MustCompile(`[^a-z0-9-]+`)

func bucketName(site string) string {
	s := strings.Trim(nonSlug.ReplaceAllString(strings.ToLower(site), "-"), "-")
	if len(s) > 40 {
		s = strings.Trim(s[:40], "-")
	}
	b := make([]byte, 3)
	rand.Read(b)
	name := "clearlook-copy-" + hex.EncodeToString(b)
	if s != "" {
		name = "clearlook-" + s + "-" + hex.EncodeToString(b)
	}
	return name
}

// provisionR2 does steps 1 to 4 with the broad access in c; it returns the destination's config and
// the S3 secret. account may be empty when the access reaches exactly one account.
func (e *Engine) provisionR2(ctx context.Context, c *cfClient, account, site, prefix string) (Config, string, string, error) {
	if account == "" {
		var accts []cfAccount
		if err := c.do(ctx, "GET", "/accounts?per_page=50", nil, &accts); err != nil {
			return Config{}, "", "", err
		}
		switch len(accts) {
		case 0:
			return Config{}, "", "", errors.New("this access reaches no Cloudflare account")
		case 1:
			account = accts[0].ID
		default:
			return Config{}, "", "", ErrPickAccount{accts}
		}
	}
	bucket := bucketName(site)
	if err := c.do(ctx, "POST", "/accounts/"+account+"/r2/buckets", map[string]string{"name": bucket}, nil); err != nil {
		return Config{}, "", "", fmt.Errorf("creating the bucket: %w", err)
	}
	var groups []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := c.do(ctx, "GET", "/accounts/"+account+"/tokens/permission_groups", nil, &groups); err != nil {
		return Config{}, "", "", fmt.Errorf("reading permission groups: %w", err)
	}
	var ids []map[string]string
	for _, g := range groups {
		if g.Name == "Workers R2 Storage Bucket Item Write" || g.Name == "Workers R2 Storage Bucket Item Read" {
			ids = append(ids, map[string]string{"id": g.ID})
		}
	}
	if len(ids) != 2 {
		return Config{}, "", "", errors.New("Cloudflare did not offer the bucket permissions this needs")
	}
	var tok struct {
		ID    string `json:"id"`
		Value string `json:"value"`
	}
	policy := map[string]any{
		"name": "Clearlook data copy for " + site,
		"policies": []map[string]any{{
			"effect":            "allow",
			"permission_groups": ids,
			"resources":         map[string]string{"com.cloudflare.edge.r2.bucket." + account + "_default_" + bucket: "*"},
		}},
	}
	if err := c.do(ctx, "POST", "/accounts/"+account+"/tokens", policy, &tok); err != nil {
		return Config{}, "", "", fmt.Errorf("making the bucket key: %w", err)
	}
	sum := sha256.Sum256([]byte(tok.Value))
	secret := hex.EncodeToString(sum[:])
	endpoint := "https://" + account + ".r2.cloudflarestorage.com"
	if e.r2Endpoint != nil {
		endpoint = e.r2Endpoint(account)
	}
	cfg := Config{Endpoint: endpoint, Bucket: bucket, Region: "auto", Prefix: prefix, AccessKeyID: tok.ID}
	// a new token takes a few seconds to reach R2
	d, err := newKeyDest(cfg, secret, e.AllowLocal)
	if err != nil {
		return Config{}, "", "", err
	}
	var last error
	for i := 0; i < 10; i++ {
		if last = connectionCheck(ctx, d, true); last == nil {
			return cfg, secret, account, nil
		}
		select {
		case <-ctx.Done():
			return Config{}, "", "", ctx.Err()
		case <-time.After(e.r2Wait()):
		}
	}
	return Config{}, "", "", fmt.Errorf("the new bucket key did not work: %s", describe(last))
}

func (e *Engine) r2Wait() time.Duration {
	if e.NoDelay {
		return time.Millisecond
	}
	return 2 * time.Second
}

// dropSetupToken deletes the token the person pasted, which can reach every bucket
func dropSetupToken(ctx context.Context, c *cfClient, account string) error {
	var v struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, "GET", "/accounts/"+account+"/tokens/verify", nil, &v); err != nil || v.ID == "" {
		return errors.New("could not look up the setup token")
	}
	return c.do(ctx, "DELETE", "/accounts/"+account+"/tokens/"+v.ID, nil, nil)
}

/* ── the screens ── */

func (a *API) cfClient(bearer string) *cfClient {
	return &cfClient{api: a.E.Cloudflare.api(), bearer: bearer, hc: &http.Client{Transport: transport(a.E.AllowLocal), Timeout: 30 * time.Second}}
}

func (a *API) siteHost(ctx context.Context, project int64) string {
	var site string
	a.E.Meta.QueryRowContext(ctx, `SELECT coalesce(nullif(json_extract(settings, '$.site_url'), ''), name) FROM projects WHERE id = ?`, project).Scan(&site)
	if u, err := url.Parse(site); err == nil && u.Host != "" {
		return u.Host
	}
	return site
}

// cloudflareSetup: GET destinations/cloudflare
func (a *API) cloudflareSetup(w http.ResponseWriter, r *http.Request) {
	send(w, 200, map[string]any{"template_url": TemplateURL(), "oauth": a.E.Cloudflare.OAuthReady()})
}

// connectR2 provisions with the broad access, saves the one-bucket key, and answers
func (a *API) connectR2(ctx context.Context, project, user int64, c *cfClient, account string) (int64, string, error) {
	cfg, secret, account, err := a.E.provisionR2(ctx, c, account, a.siteHost(ctx, project), a.prefix(project))
	if err != nil {
		return 0, account, err
	}
	id, err := a.create(ctx, project, user, "s3_key", "r2", "Cloudflare R2", cfg, secret)
	if err != nil {
		return 0, account, err
	}
	a.E.Kick(id)
	return id, account, nil
}

// cloudflareToken: POST destinations/cloudflare/token {token, account_id?}
func (a *API) cloudflareToken(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Token   string `json:"token"`
		Account string `json:"account_id"`
	}
	readJSON(r, &in)
	tok := strings.TrimSpace(in.Token)
	if tok == "" || strings.Contains(tok, " ") {
		send(w, 400, bad("missing", "Paste the token Cloudflare showed after you clicked Create Token."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	c := a.cfClient(tok)
	id, account, err := a.connectR2(ctx, pid(r), a.UserID(r), c, strings.TrimSpace(in.Account))
	var pick ErrPickAccount
	switch {
	case errors.As(err, &pick):
		send(w, 409, map[string]any{"code": "pick_account", "message": "This token reaches more than one Cloudflare account. Pick the one for the copy.", "accounts": pick.Accounts})
		return
	case err != nil:
		msg := err.Error()
		if classify(err) == "auth_revoked" {
			msg = "Cloudflare did not accept that token. Make it from the link, which ticks R2 Storage Edit and API Tokens Edit, and paste it whole."
		}
		send(w, 422, bad("cloudflare_failed", msg))
		return
	}
	// the setup token can reach every bucket: delete it now that the one-bucket key works
	dropped := dropSetupToken(ctx, c, account) == nil
	audit("destination.created", "destination_id", id, "via", "cloudflare_token", "setup_token_deleted", dropped)
	out := map[string]any{"id": id, "setup_token_deleted": dropped}
	if !dropped {
		out["note"] = "Delete the setup token in Cloudflare (My Profile › API Tokens): we no longer need it."
	}
	send(w, 201, out)
}

/* ── OAuth popup, when this install has a Cloudflare OAuth client ── */

type cfPending struct {
	project, user int64
	verifier      string
	access        string // after the exchange, while the person picks an account
	at            time.Time
}

func (a *API) cfOAuth() *oauthConfig {
	c := a.E.Cloudflare
	auth, tok := c.AuthURL, c.TokenURL
	if auth == "" {
		auth = "https://dash.cloudflare.com/oauth2/auth"
	}
	if tok == "" {
		tok = "https://dash.cloudflare.com/oauth2/token"
	}
	return newOAuth(c.ClientID, c.ClientSecret, c.RedirectURL, auth, tok, strings.Fields(c.Scopes))
}

func (a *API) cloudflareStart(w http.ResponseWriter, r *http.Request) {
	if !a.E.Cloudflare.OAuthReady() {
		send(w, 409, bad("cloudflare_not_ready", "Use the token link instead."))
		return
	}
	state, verifier := random32(), random32()
	a.mu.Lock()
	if a.cfPending == nil {
		a.cfPending = map[string]*cfPending{}
	}
	for k, v := range a.cfPending {
		if time.Since(v.at) > 15*time.Minute {
			delete(a.cfPending, k)
		}
	}
	a.cfPending[state] = &cfPending{project: pid(r), user: a.UserID(r), verifier: verifier, at: time.Now()}
	a.mu.Unlock()
	send(w, 200, map[string]string{"url": a.cfOAuth().authURL(state, verifier)})
}

func (a *API) cfDone(w http.ResponseWriter, ok bool, title, body string, extra map[string]any) {
	msg := map[string]any{"type": "clearlook:cloudflare", "ok": ok}
	for k, v := range extra {
		msg[k] = v
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	closePage.Execute(w, map[string]any{"Title": title, "Body": body, "Msg": msg, "Origin": a.base(), "Delay": map[bool]int{true: 800, false: 4000}[ok]})
}

var pickPage = template.Must(template.New("pick").Parse(`<!doctype html><meta charset="utf-8"><title>Pick an account</title>
<body style="font:15px/1.5 system-ui,sans-serif;display:grid;place-items:center;min-height:90vh;margin:0;color:#1a1a1a"><div style="max-width:360px;padding:16px">
<h1 style="font-size:18px;font-weight:600;margin:0 0 8px">Which Cloudflare account?</h1>
{{range .Accounts}}<p style="margin:6px 0"><a style="color:#1a1a1a" href="/oauth/cloudflare/callback?state={{$.State}}&account={{.ID}}">{{.Name}}</a></p>{{end}}</div>`))

// cloudflareCallback: GET /oauth/cloudflare/callback (and its account picker)
func (a *API) cloudflareCallback(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	q := r.URL.Query()
	state := q.Get("state")
	a.mu.Lock()
	p := a.cfPending[state]
	a.mu.Unlock()
	if p == nil || p.user != a.UserID(r) || time.Since(p.at) > 15*time.Minute {
		a.cfDone(w, false, "Cloudflare was not connected", "This link has expired. Start again from Clearlook.", nil)
		return
	}
	if e := q.Get("error"); e != "" {
		a.mu.Lock()
		delete(a.cfPending, state)
		a.mu.Unlock()
		a.cfDone(w, false, "Cloudflare was not connected", "You closed Cloudflare's page, so nothing changed.", map[string]any{"class": "cancelled"})
		return
	}
	if p.access == "" {
		tok, err := a.cfOAuth().exchange(ctx, q.Get("code"), p.verifier, a.E.AllowLocal)
		if err != nil {
			a.cfDone(w, false, "Cloudflare was not connected", "Cloudflare did not finish the sign-in. Try again, or use the token link.", nil)
			return
		}
		p.access = tok
	}
	c := a.cfClient(p.access)
	id, _, err := a.connectR2(ctx, p.project, p.user, c, q.Get("account"))
	var pick ErrPickAccount
	if errors.As(err, &pick) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		pickPage.Execute(w, map[string]any{"Accounts": pick.Accounts, "State": state})
		return
	}
	a.mu.Lock()
	delete(a.cfPending, state)
	a.mu.Unlock()
	a.cfOAuth().revoke(ctx, p.access, a.E.Cloudflare.RevokeURL, a.E.AllowLocal) // we keep only the one-bucket key
	if err != nil {
		a.cfDone(w, false, "Cloudflare was not connected", err.Error(), nil)
		return
	}
	audit("destination.created", "destination_id", id, "via", "cloudflare_oauth")
	a.cfDone(w, true, "Cloudflare R2 is connected", "Your first copy is starting. You can close this window.", map[string]any{"id": id})
}

/* ── a small OAuth 2 client (Authorization Code with PKCE) ── */

type oauthConfig struct{ c *oauth2.Config }

func newOAuth(id, secret, redirect, auth, token string, scopes []string) *oauthConfig {
	return &oauthConfig{&oauth2.Config{ClientID: id, ClientSecret: secret, RedirectURL: redirect, Scopes: scopes,
		Endpoint: oauth2.Endpoint{AuthURL: auth, TokenURL: token}}}
}

func random32() string { return oauth2.GenerateVerifier() }

func (o *oauthConfig) authURL(state, verifier string) string {
	return o.c.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier))
}

func (o *oauthConfig) exchange(ctx context.Context, code, verifier string, allowLocal bool) (string, error) {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, &http.Client{Transport: transport(allowLocal), Timeout: 20 * time.Second})
	t, err := o.c.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return "", err
	}
	return t.AccessToken, nil
}

func (o *oauthConfig) revoke(ctx context.Context, token, revokeURL string, allowLocal bool) {
	if revokeURL == "" {
		revokeURL = "https://dash.cloudflare.com/oauth2/revoke"
	}
	req, _ := http.NewRequestWithContext(ctx, "POST", revokeURL, strings.NewReader(url.Values{"token": {token}, "token_type_hint": {"access_token"}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(o.c.ClientID, o.c.ClientSecret)
	if res, err := (&http.Client{Transport: transport(allowLocal), Timeout: 10 * time.Second}).Do(req); err == nil {
		res.Body.Close()
	}
}
