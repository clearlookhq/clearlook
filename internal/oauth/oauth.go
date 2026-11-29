// Package oauth is the install's own OAuth 2.1 authorisation server for AI apps (PRD 41.6), so
// Claude, ChatGPT, Cursor, VS Code, Codex and the rest can connect to /mcp with a click.
//
//	who is asking   a client_id that is an https URL is a Client ID Metadata Document (CIMD), fetched
//	                safely and cached a day; otherwise a client registered here (DCR, still accepted)
//	redirects       exact match, except loopback (127.0.0.1, [::1], localhost) where any port works
//	PKCE            S256 only, always
//	consent         an app page (/oauth/approve) where the person picks projects and what it may
//	                read; nothing is shared until they approve
//	tokens          access 1 hour; refresh rotates on every use, 30 days idle, 90 days at most; a
//	                refresh token used twice revokes the whole connection; all stored as hashes and
//	                bound to this install's /mcp
//	headless        the device flow (RFC 8628): a code the person approves at /device
//	revoke          "Connected AI apps" in Settings, or POST /oauth/revoke
package oauth

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/clientip"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

const (
	accessTTL   = time.Hour
	refreshIdle = 30 * 24 * time.Hour
	absolute    = 90 * 24 * time.Hour
	codeTTL     = 10 * time.Minute
	deviceTTL   = 10 * time.Minute
	cimdCache   = 24 * time.Hour
)

// Scopes an AI app can be given (PRD 41.6.2), and whether each is ticked by default.
var Scopes = []struct {
	Name, Label, Says string
	On                bool
}{
	{"analytics:read", "Analytics", "Visitors, conversions, funnels, retention, paths and the governed metrics.", true},
	{"errors:read", "Errors", "Error issues, stacks and the releases they started in.", true},
	{"uptime:read", "Uptime", "Monitors, uptime and certificate expiry.", true},
	{"links:read", "Short links", "Clicks on your short links.", true},
	{"replays:read", "Session replays", "What happened in recorded visits, as text: pages, clicks, errors. Never what was on screen.", false},
	{"changes:write", "Make changes you confirm", "Add goals, alerts, monitors and short links, each only after you say yes to exactly what will change.", false},
	{"users:read", "Raw rows and people", "Individual events and who did them. Off means totals only.", false},
	{"query:sql", "SQL", "Run read-only SQL over the event views. Needs raw rows.", false},
}

type Server struct {
	DB      *sql.DB
	BaseURL string
	Who     func(*http.Request) *auth.Who
	Person  func(http.HandlerFunc) http.HandlerFunc
	Enabled func(context.Context) bool
	// Fetch reads a CIMD document; nil means the safe public-internet fetcher
	Fetch func(ctx context.Context, u string) ([]byte, error)
	// AllowLocalCIMD lets tests and development serve client documents from loopback
	AllowLocalCIMD bool

	mu   sync.Mutex
	regs map[string][]time.Time
}

func (s *Server) base() string     { return strings.TrimSuffix(s.BaseURL, "/") }
func (s *Server) resource() string { return s.base() + "/mcp" }
func (s *Server) on(ctx context.Context) bool {
	return s.Enabled == nil || s.Enabled(ctx)
}

func (s *Server) Mount(mux *http.ServeMux) {
	mux.HandleFunc("GET /.well-known/oauth-authorization-server", s.metadata)
	mux.HandleFunc("GET /.well-known/oauth-authorization-server/mcp", s.metadata)
	mux.HandleFunc("OPTIONS /oauth/{x}", s.preflight)
	mux.HandleFunc("OPTIONS /.well-known/{x...}", s.preflight)
	mux.HandleFunc("POST /oauth/register", s.register)
	mux.HandleFunc("GET /oauth/authorize", s.authorize)
	mux.HandleFunc("POST /oauth/token", s.token)
	mux.HandleFunc("POST /oauth/revoke", s.revoke)
	mux.HandleFunc("POST /oauth/device_authorization", s.deviceStart)
	mux.HandleFunc("GET /api/oauth/consent", s.Person(s.consentInfo))
	mux.HandleFunc("POST /api/oauth/consent", s.Person(s.consent))
	mux.HandleFunc("GET /api/oauth/device", s.Person(s.deviceInfo))
	mux.HandleFunc("POST /api/oauth/device", s.Person(s.deviceApprove))
	mux.HandleFunc("GET /api/ai/connections", s.Person(s.connections))
	mux.HandleFunc("DELETE /api/ai/connections/{cid}", s.Person(s.disconnect))
}

/* ── small things ────────────────────────────────────── */

func now() time.Time           { return time.Now().UTC() }
func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func cors(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, MCP-Protocol-Version")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
}

func (s *Server) preflight(w http.ResponseWriter, r *http.Request) { cors(w); w.WriteHeader(204) }

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// oauthErr is an RFC 6749 error
func oauthErr(w http.ResponseWriter, status int, code, desc string) {
	cors(w)
	send(w, status, map[string]string{"error": code, "error_description": desc})
}

func problem(w http.ResponseWriter, status int, code, msg string) {
	send(w, status, map[string]string{"code": code, "message": msg})
}

func pkce(verifier string) string {
	h := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(h[:])
}

// clientIP is the address the request came from; forwarding headers count only from a trusted proxy
func clientIP(r *http.Request) string { return clientip.Of(r) }

/* ── metadata (RFC 8414) ─────────────────────────────── */

func (s *Server) metadata(w http.ResponseWriter, r *http.Request) {
	if !s.on(r.Context()) {
		http.NotFound(w, r)
		return
	}
	cors(w)
	var scopes []string
	scopes = append(scopes, "mcp:read")
	for _, sc := range Scopes {
		scopes = append(scopes, sc.Name)
	}
	b := s.base()
	send(w, 200, map[string]any{
		"issuer":                                         b,
		"authorization_endpoint":                         b + "/oauth/authorize",
		"token_endpoint":                                 b + "/oauth/token",
		"registration_endpoint":                          b + "/oauth/register",
		"revocation_endpoint":                            b + "/oauth/revoke",
		"device_authorization_endpoint":                  b + "/oauth/device_authorization",
		"response_types_supported":                       []string{"code"},
		"response_modes_supported":                       []string{"query"},
		"grant_types_supported":                          []string{"authorization_code", "refresh_token", "urn:ietf:params:oauth:grant-type:device_code"},
		"code_challenge_methods_supported":               []string{"S256"},
		"token_endpoint_auth_methods_supported":          []string{"none"},
		"revocation_endpoint_auth_methods_supported":     []string{"none"},
		"scopes_supported":                               scopes,
		"client_id_metadata_document_supported":          true,
		"authorization_response_iss_parameter_supported": true,
		"service_documentation":                          b + "/connect-ai",
	})
}

/* ── clients ─────────────────────────────────────────── */

type client struct {
	ID        string   `json:"client_id"`
	Name      string   `json:"client_name"`
	Redirects []string `json:"redirect_uris"`
	Kind      string   `json:"-"`
	Host      string   `json:"-"` // the CIMD document's host, shown on the consent screen
}

var errNoClient = errors.New("unknown client")

// clientFor finds a registered client, or fetches (and caches) a CIMD document
func (s *Server) clientFor(ctx context.Context, id string) (*client, error) {
	if id == "" || len(id) > 2048 {
		return nil, errNoClient
	}
	var c client
	var redirects, fetched string
	err := s.DB.QueryRowContext(ctx, `SELECT id, kind, name, redirect_uris, coalesce(fetched_at, '') FROM oauth_clients WHERE id = ?`, id).Scan(&c.ID, &c.Kind, &c.Name, &redirects, &fetched)
	if err == nil {
		json.Unmarshal([]byte(redirects), &c.Redirects)
		if c.Kind != "cimd" {
			return &c, nil
		}
		if t, err := time.Parse(time.RFC3339Nano, fetched); err == nil && time.Since(t) < cimdCache {
			u, _ := url.Parse(id)
			c.Host = u.Hostname()
			return &c, nil
		}
	} else if err != sql.ErrNoRows {
		return nil, err
	}
	if !strings.HasPrefix(id, "https://") && !(s.AllowLocalCIMD && strings.HasPrefix(id, "http://")) {
		return nil, errNoClient
	}
	u, err := url.Parse(id)
	if err != nil || u.Path == "" || u.Path == "/" || u.Fragment != "" || u.User != nil {
		return nil, fmt.Errorf("a client_id URL needs a path, and no fragment or credentials")
	}
	fetch := s.Fetch
	if fetch == nil {
		fetch = s.safeFetch
	}
	body, err := fetch(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("the client's metadata document could not be read: %w", err)
	}
	var doc struct {
		ClientID   string   `json:"client_id"`
		Name       string   `json:"client_name"`
		Redirects  []string `json:"redirect_uris"`
		AuthMethod string   `json:"token_endpoint_auth_method"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("the client's metadata document is not JSON")
	}
	if doc.ClientID != id {
		return nil, fmt.Errorf("the metadata document's client_id does not match its own URL")
	}
	if len(doc.Redirects) == 0 {
		return nil, fmt.Errorf("the metadata document lists no redirect_uris")
	}
	name := strings.TrimSpace(doc.Name)
	if name == "" {
		name = u.Hostname()
	}
	c = client{ID: id, Name: trim(name, 80), Redirects: doc.Redirects, Kind: "cimd", Host: u.Hostname()}
	rb, _ := json.Marshal(c.Redirects)
	s.DB.ExecContext(ctx, `INSERT INTO oauth_clients (id, kind, name, redirect_uris, meta, fetched_at, created_at) VALUES (?, 'cimd', ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO UPDATE SET name = excluded.name, redirect_uris = excluded.redirect_uris, meta = excluded.meta, fetched_at = excluded.fetched_at`,
		id, c.Name, string(rb), trim(string(body), 64<<10), stamp(now()), stamp(now()))
	return &c, nil
}

func trim(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func loopback(u *url.URL) bool {
	h := u.Hostname()
	return u.Scheme == "http" && (h == "127.0.0.1" || h == "::1" || h == "localhost")
}

// redirectOK: exact, or a loopback address where only the port may differ (RFC 8252)
func (c *client) redirectOK(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" {
		return false
	}
	for _, reg := range c.Redirects {
		if reg == raw {
			return true
		}
		ru, err := url.Parse(reg)
		if err == nil && loopback(u) && loopback(ru) && ru.Hostname() == u.Hostname() && ru.Path == u.Path && ru.RawQuery == u.RawQuery {
			return true
		}
	}
	return false
}

// RFC 7591, kept for clients that do not yet send a CIMD URL
func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	cors(w)
	if !s.on(r.Context()) {
		http.NotFound(w, r)
		return
	}
	if !s.allowRegistration(clientIP(r)) {
		oauthErr(w, 429, "slow_down", "Too many registrations from this address; try again in an hour.")
		return
	}
	var in struct {
		Name       string   `json:"client_name"`
		Redirects  []string `json:"redirect_uris"`
		Grants     []string `json:"grant_types"`
		AuthMethod string   `json:"token_endpoint_auth_method"`
		AppType    string   `json:"application_type"`
		URI        string   `json:"client_uri"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
		oauthErr(w, 400, "invalid_client_metadata", "The registration could not be read.")
		return
	}
	if len(in.Redirects) == 0 || len(in.Redirects) > 10 {
		oauthErr(w, 400, "invalid_redirect_uri", "Give between 1 and 10 redirect_uris.")
		return
	}
	for _, ru := range in.Redirects {
		u, err := url.Parse(ru)
		if err != nil || u.Fragment != "" || u.Scheme == "" || (u.Scheme == "http" && !loopback(u)) || strings.EqualFold(u.Scheme, "javascript") || strings.EqualFold(u.Scheme, "data") {
			oauthErr(w, 400, "invalid_redirect_uri", "Each redirect_uri must be https, a loopback http address, or an app scheme.")
			return
		}
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "An AI app"
	}
	id := "dcr_" + auth.Token(16)
	rb, _ := json.Marshal(in.Redirects)
	meta, _ := json.Marshal(in)
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO oauth_clients (id, kind, name, redirect_uris, meta, created_ip, created_at) VALUES (?, 'dcr', ?, ?, ?, ?, ?)`,
		id, trim(name, 80), string(rb), string(meta), clientIP(r), stamp(now())); err != nil {
		oauthErr(w, 500, "server_error", "The client could not be registered.")
		return
	}
	appType := in.AppType
	if appType == "" {
		appType = "native"
	}
	send(w, 201, map[string]any{
		"client_id": id, "client_id_issued_at": now().Unix(), "client_name": trim(name, 80), "redirect_uris": in.Redirects,
		"grant_types": []string{"authorization_code", "refresh_token"}, "response_types": []string{"code"},
		"token_endpoint_auth_method": "none", "application_type": appType, "scope": scopeList(),
	})
}

func scopeList() string {
	out := []string{"mcp:read"}
	for _, sc := range Scopes {
		out = append(out, sc.Name)
	}
	return strings.Join(out, " ")
}

func (s *Server) allowRegistration(ip string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.regs == nil {
		s.regs = map[string][]time.Time{}
	}
	cut := time.Now().Add(-time.Hour)
	keep := s.regs[ip][:0]
	for _, t := range s.regs[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if len(keep) >= 30 {
		s.regs[ip] = keep
		return false
	}
	s.regs[ip] = append(keep, time.Now())
	return true
}

/* ── the authorization request ───────────────────────── */

type request struct {
	client    *client
	redirect  string
	state     string
	challenge string
	scopes    []string
	resource  string
}

type reqErr struct {
	code, desc string
	redirect   bool // safe to send back to the client's redirect_uri
}

// canonical resource: the scheme, host and path, nothing after (utm_ and the like are ignored)
func canonical(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.RawQuery, u.Fragment = "", ""
	return strings.TrimSuffix(u.String(), "/")
}

func (s *Server) parse(ctx context.Context, q url.Values) (*request, *reqErr) {
	c, err := s.clientFor(ctx, q.Get("client_id"))
	if err != nil {
		msg := "This app is not known here."
		if !errors.Is(err, errNoClient) {
			msg = err.Error()
		}
		return nil, &reqErr{"invalid_client", msg, false}
	}
	red := q.Get("redirect_uri")
	if red == "" && len(c.Redirects) == 1 {
		red = c.Redirects[0]
	}
	if !c.redirectOK(red) {
		return nil, &reqErr{"invalid_request", "The redirect address is not one this app registered.", false}
	}
	req := &request{client: c, redirect: red, state: q.Get("state"), challenge: q.Get("code_challenge")}
	if q.Get("response_type") != "code" {
		return req, &reqErr{"unsupported_response_type", "Only response_type=code is supported.", true}
	}
	if req.challenge == "" || q.Get("code_challenge_method") != "S256" || len(req.challenge) < 43 || len(req.challenge) > 128 {
		return req, &reqErr{"invalid_request", "PKCE with code_challenge_method=S256 is required.", true}
	}
	req.resource = s.resource()
	if res := q.Get("resource"); res != "" && canonical(res) != s.resource() {
		return req, &reqErr{"invalid_target", "Tokens here are only for " + s.resource() + ".", true}
	}
	asked := map[string]bool{"mcp:read": true}
	for _, sc := range strings.Fields(q.Get("scope")) {
		asked[sc] = true
	}
	req.scopes = []string{"mcp:read"}
	for _, sc := range Scopes {
		if asked[sc.Name] {
			req.scopes = append(req.scopes, sc.Name)
		}
	}
	return req, nil
}

func (s *Server) back(req *request, params url.Values) string {
	u, _ := url.Parse(req.redirect)
	q := u.Query()
	for k, v := range params {
		q[k] = v
	}
	if req.state != "" {
		q.Set("state", req.state)
	}
	q.Set("iss", s.base()) // RFC 9207
	u.RawQuery = q.Encode()
	return u.String()
}

// GET /oauth/authorize: check the request, then hand over to the consent page in the app
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) {
	if !s.on(r.Context()) {
		http.NotFound(w, r)
		return
	}
	req, e := s.parse(r.Context(), r.URL.Query())
	if e != nil {
		if e.redirect && req != nil {
			http.Redirect(w, r, s.back(req, url.Values{"error": {e.code}, "error_description": {e.desc}}), http.StatusFound)
			return
		}
		http.Redirect(w, r, "/oauth/approve?"+url.Values{"error": {e.code}, "error_description": {e.desc}}.Encode(), http.StatusFound)
		return
	}
	http.Redirect(w, r, "/oauth/approve?"+r.URL.RawQuery, http.StatusFound)
}

// the projects this person may share
type project struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Team string `json:"team"`
}

func (s *Server) projects(ctx context.Context, who *auth.Who) []project {
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id, p.name, o.name FROM projects p JOIN organisations o ON o.id = p.organisation_id ORDER BY o.name, p.name`)
	if err != nil {
		return nil
	}
	var all []project
	for rows.Next() {
		var p project
		rows.Scan(&p.ID, &p.Name, &p.Team)
		all = append(all, p)
	}
	rows.Close()
	var out []project
	for _, p := range all {
		if auth.ProjectRole(ctx, s.DB, who, p.ID) != "" {
			out = append(out, p)
		}
	}
	return out
}

func (s *Server) person(w http.ResponseWriter, r *http.Request) *auth.Who {
	who := s.Who(r)
	if who == nil || who.UserID == 0 || who.Via == "service" || who.Via == "mcp" || strings.HasPrefix(who.Via, "personal") {
		problem(w, 403, "forbidden", "Approve AI apps while signed in as yourself, not with a key.")
		return nil
	}
	return who
}

// GET /api/oauth/consent?…: what the consent page shows
func (s *Server) consentInfo(w http.ResponseWriter, r *http.Request) {
	who := s.person(w, r)
	if who == nil {
		return
	}
	req, e := s.parse(r.Context(), r.URL.Query())
	if e != nil {
		problem(w, 400, e.code, e.desc)
		return
	}
	ru, _ := url.Parse(req.redirect)
	host := req.client.Host
	warn := ""
	if req.client.Kind == "dcr" {
		warn = "This app registered itself; its name is not checked."
	}
	if loopback(ru) && req.client.Kind == "dcr" {
		warn = "This app registered itself and sends you back to your own computer. Approve only if you just started it."
	}
	var scopes []map[string]any
	for _, sc := range Scopes {
		on := sc.On
		if !on {
			for _, a := range req.scopes {
				on = on || a == sc.Name
			}
		}
		scopes = append(scopes, map[string]any{"name": sc.Name, "label": sc.Label, "says": sc.Says, "on": on})
	}
	send(w, 200, map[string]any{
		"client":   map[string]any{"name": req.client.Name, "host": host, "verified": req.client.Kind == "cimd", "redirect_host": ru.Host, "warning": warn},
		"scopes":   scopes,
		"projects": s.projects(r.Context(), who),
		"resource": req.resource,
	})
}

// sameSite guards the approve calls: the consent page is the only thing that may post them
func (s *Server) sameSite(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "same-origin" {
		return true
	}
	if o := r.Header.Get("Origin"); o != "" {
		return strings.EqualFold(strings.TrimSuffix(o, "/"), s.base())
	}
	return false
}

type grant struct {
	Projects []int64  `json:"projects"`
	Default  int64    `json:"default"`
	Scopes   []string `json:"scopes"`
	Approve  bool     `json:"approve"`
}

// checkGrant keeps only projects the person may share and scopes that exist
func (s *Server) checkGrant(ctx context.Context, who *auth.Who, g *grant) (projects []int64, def int64, scopes []string, err error) {
	allowed := map[int64]bool{}
	for _, p := range s.projects(ctx, who) {
		allowed[p.ID] = true
	}
	for _, id := range g.Projects {
		if allowed[id] {
			projects = append(projects, id)
		}
	}
	if len(projects) == 0 {
		return nil, 0, nil, errors.New("Pick at least one project.")
	}
	def = projects[0]
	for _, id := range projects {
		if id == g.Default {
			def = id
		}
	}
	known := map[string]bool{}
	for _, sc := range Scopes {
		known[sc.Name] = true
	}
	scopes = []string{"mcp:read"}
	sql, raw := false, false
	for _, sc := range g.Scopes {
		if known[sc] {
			scopes = append(scopes, sc)
			sql = sql || sc == "query:sql"
			raw = raw || sc == "users:read"
		}
	}
	if sql && !raw {
		return nil, 0, nil, errors.New("SQL needs raw rows: tick both or neither.")
	}
	return projects, def, scopes, nil
}

// POST /api/oauth/consent?…: approve or cancel; answers where to send the browser
func (s *Server) consent(w http.ResponseWriter, r *http.Request) {
	who := s.person(w, r)
	if who == nil {
		return
	}
	if !s.sameSite(r) {
		problem(w, 403, "forbidden", "Approve this from the consent page.")
		return
	}
	req, e := s.parse(r.Context(), r.URL.Query())
	if e != nil {
		problem(w, 400, e.code, e.desc)
		return
	}
	var g grant
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&g); err != nil {
		problem(w, 400, "invalid_body", "The answer could not be read.")
		return
	}
	if !g.Approve {
		send(w, 200, map[string]string{"redirect": s.back(req, url.Values{"error": {"access_denied"}, "error_description": {"The person cancelled."}})})
		return
	}
	projects, def, scopes, err := s.checkGrant(r.Context(), who, &g)
	if err != nil {
		problem(w, 400, "invalid_grant", err.Error())
		return
	}
	code := auth.Token(32)
	pb, _ := json.Marshal(projects)
	sb, _ := json.Marshal(scopes)
	if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, challenge, scopes, project_ids, default_project, resource, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		auth.Sha(code), req.client.ID, who.UserID, req.redirect, req.challenge, string(sb), string(pb), def, req.resource, stamp(now().Add(codeTTL))); err != nil {
		problem(w, 500, "internal", "The approval could not be saved.")
		return
	}
	send(w, 200, map[string]string{"redirect": s.back(req, url.Values{"code": {code}})})
}

/* ── tokens ──────────────────────────────────────────── */

type tokens struct {
	Access  string `json:"access_token"`
	Type    string `json:"token_type"`
	Expires int    `json:"expires_in"`
	Refresh string `json:"refresh_token"`
	Scope   string `json:"scope"`
}

func (s *Server) issue(ctx context.Context, tx *sql.Tx, connID int64, scopes string, connExpires time.Time) (tokens, error) {
	access, refresh := "mcp_"+auth.Token(32), "mcpr_"+auth.Token(32)
	rexp := now().Add(refreshIdle)
	if connExpires.Before(rexp) {
		rexp = connExpires
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO mcp_tokens (token_hash, connection_id, kind, expires_at, created_at) VALUES (?, ?, 'access', ?, ?), (?, ?, 'refresh', ?, ?)`,
		auth.Sha(access), connID, stamp(now().Add(accessTTL)), stamp(now()), auth.Sha(refresh), connID, stamp(rexp), stamp(now())); err != nil {
		return tokens{}, err
	}
	var list []string
	json.Unmarshal([]byte(scopes), &list)
	return tokens{Access: access, Type: "Bearer", Expires: int(accessTTL.Seconds()), Refresh: refresh, Scope: strings.Join(list, " ")}, nil
}

func (s *Server) connect(ctx context.Context, tx *sql.Tx, clientID string, userID int64, scopes, projects string, def int64) (int64, time.Time, error) {
	var name string
	tx.QueryRowContext(ctx, `SELECT name FROM oauth_clients WHERE id = ?`, clientID).Scan(&name)
	if name == "" {
		name = trim(clientID, 80)
	}
	exp := now().Add(absolute)
	res, err := tx.ExecContext(ctx, `INSERT INTO mcp_connections (client_id, client_name, user_id, scopes, project_ids, default_project, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		clientID, name, userID, scopes, projects, def, stamp(now()), stamp(exp))
	if err != nil {
		return 0, exp, err
	}
	id, _ := res.LastInsertId()
	return id, exp, nil
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	cors(w)
	if !s.on(r.Context()) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		oauthErr(w, 400, "invalid_request", "The request could not be read.")
		return
	}
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		oauthErr(w, 500, "server_error", "Try again.")
		return
	}
	defer tx.Rollback()
	var out tokens
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		var clientID, redirect, challenge, scopes, projects, resource, exp string
		var used sql.NullString
		var uid, def int64
		err := tx.QueryRowContext(ctx, `SELECT client_id, user_id, redirect_uri, challenge, scopes, project_ids, coalesce(default_project, 0), resource, expires_at, used_at FROM oauth_codes WHERE code_hash = ?`,
			auth.Sha(r.PostForm.Get("code"))).Scan(&clientID, &uid, &redirect, &challenge, &scopes, &projects, &def, &resource, &exp, &used)
		if err != nil || used.Valid || exp < stamp(now()) {
			oauthErr(w, 400, "invalid_grant", "That code is unknown, used or expired. Start again.")
			return
		}
		if r.PostForm.Get("client_id") != clientID || (r.PostForm.Get("redirect_uri") != "" && r.PostForm.Get("redirect_uri") != redirect) {
			oauthErr(w, 400, "invalid_grant", "The code was issued to another app or redirect.")
			return
		}
		if subtle.ConstantTimeCompare([]byte(pkce(r.PostForm.Get("code_verifier"))), []byte(challenge)) != 1 {
			oauthErr(w, 400, "invalid_grant", "The code_verifier does not match.")
			return
		}
		if res := r.PostForm.Get("resource"); res != "" && canonical(res) != resource {
			oauthErr(w, 400, "invalid_target", "Tokens here are only for "+resource+".")
			return
		}
		tx.ExecContext(ctx, `UPDATE oauth_codes SET used_at = ? WHERE code_hash = ?`, stamp(now()), auth.Sha(r.PostForm.Get("code")))
		connID, cexp, err := s.connect(ctx, tx, clientID, uid, scopes, projects, def)
		if err != nil {
			oauthErr(w, 500, "server_error", "Try again.")
			return
		}
		if out, err = s.issue(ctx, tx, connID, scopes, cexp); err != nil {
			oauthErr(w, 500, "server_error", "Try again.")
			return
		}
	case "refresh_token":
		var connID int64
		var exp, clientID, scopes, cexp string
		var used, revoked sql.NullString
		err := tx.QueryRowContext(ctx, `SELECT t.connection_id, t.expires_at, t.used_at, c.client_id, c.scopes, c.expires_at, c.revoked_at FROM mcp_tokens t JOIN mcp_connections c ON c.id = t.connection_id
			WHERE t.token_hash = ? AND t.kind = 'refresh'`, auth.Sha(r.PostForm.Get("refresh_token"))).Scan(&connID, &exp, &used, &clientID, &scopes, &cexp, &revoked)
		if err != nil {
			oauthErr(w, 400, "invalid_grant", "That refresh token is unknown. Sign in again.")
			return
		}
		if used.Valid {
			// a spent refresh token came back: someone has a copy, so the whole connection goes
			tx.ExecContext(ctx, `UPDATE mcp_connections SET revoked_at = ? WHERE id = ?`, stamp(now()), connID)
			tx.Commit()
			oauthErr(w, 400, "invalid_grant", "That refresh token was already used, so this connection was closed for safety. Sign in again.")
			return
		}
		if revoked.Valid || exp < stamp(now()) || cexp < stamp(now()) {
			oauthErr(w, 400, "invalid_grant", "This connection has ended. Sign in again.")
			return
		}
		if id := r.PostForm.Get("client_id"); id != "" && id != clientID {
			oauthErr(w, 400, "invalid_grant", "The refresh token belongs to another app.")
			return
		}
		tx.ExecContext(ctx, `UPDATE mcp_tokens SET used_at = ? WHERE token_hash = ?`, stamp(now()), auth.Sha(r.PostForm.Get("refresh_token")))
		t, _ := time.Parse(time.RFC3339Nano, cexp)
		if out, err = s.issue(ctx, tx, connID, scopes, t); err != nil {
			oauthErr(w, 500, "server_error", "Try again.")
			return
		}
	case "urn:ietf:params:oauth:grant-type:device_code":
		var clientID, status, exp, scopes string
		var projects, last sql.NullString
		var uid, def sql.NullInt64
		h := auth.Sha(r.PostForm.Get("device_code"))
		err := tx.QueryRowContext(ctx, `SELECT client_id, status, expires_at, scopes, project_ids, user_id, default_project, last_poll_at FROM oauth_device_codes WHERE device_hash = ?`, h).
			Scan(&clientID, &status, &exp, &scopes, &projects, &uid, &def, &last)
		if err != nil {
			oauthErr(w, 400, "invalid_grant", "That device code is unknown.")
			return
		}
		if id := r.PostForm.Get("client_id"); id != "" && id != clientID {
			oauthErr(w, 400, "invalid_grant", "The device code belongs to another app.")
			return
		}
		if exp < stamp(now()) {
			oauthErr(w, 400, "expired_token", "The code expired. Start again.")
			return
		}
		tx.ExecContext(ctx, `UPDATE oauth_device_codes SET last_poll_at = ? WHERE device_hash = ?`, stamp(now()), h)
		if last.Valid {
			if t, err := time.Parse(time.RFC3339Nano, last.String); err == nil && time.Since(t) < 4*time.Second && status == "pending" {
				tx.Commit()
				oauthErr(w, 400, "slow_down", "Poll every 5 seconds.")
				return
			}
		}
		switch status {
		case "pending":
			tx.Commit()
			oauthErr(w, 400, "authorization_pending", "Waiting for the person to approve.")
			return
		case "denied":
			oauthErr(w, 400, "access_denied", "The person said no.")
			return
		case "used":
			oauthErr(w, 400, "invalid_grant", "That device code was already used.")
			return
		}
		tx.ExecContext(ctx, `UPDATE oauth_device_codes SET status = 'used' WHERE device_hash = ?`, h)
		connID, cexp, err := s.connect(ctx, tx, clientID, uid.Int64, scopes, projects.String, def.Int64)
		if err != nil {
			oauthErr(w, 500, "server_error", "Try again.")
			return
		}
		if out, err = s.issue(ctx, tx, connID, scopes, cexp); err != nil {
			oauthErr(w, 500, "server_error", "Try again.")
			return
		}
	default:
		oauthErr(w, 400, "unsupported_grant_type", "Use authorization_code, refresh_token or the device code grant.")
		return
	}
	if err := tx.Commit(); err != nil {
		oauthErr(w, 500, "server_error", "Try again.")
		return
	}
	send(w, 200, out)
}

// POST /oauth/revoke (RFC 7009): either token ends the whole connection
func (s *Server) revoke(w http.ResponseWriter, r *http.Request) {
	cors(w)
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	r.ParseForm()
	s.DB.ExecContext(r.Context(), `UPDATE mcp_connections SET revoked_at = ? WHERE revoked_at IS NULL AND id = (SELECT connection_id FROM mcp_tokens WHERE token_hash = ?)`,
		stamp(now()), auth.Sha(r.PostForm.Get("token")))
	w.WriteHeader(200)
}

/* ── the device flow (RFC 8628) ──────────────────────── */

const userCodeSet = "BCDFGHJKLMNPQRSTVWXZ"

func userCode() string {
	t := auth.Token(16)
	var b strings.Builder
	for i := 0; i < 8; i++ {
		if i == 4 {
			b.WriteByte('-')
		}
		b.WriteByte(userCodeSet[int(t[i])%len(userCodeSet)])
	}
	return b.String()
}

func (s *Server) deviceStart(w http.ResponseWriter, r *http.Request) {
	cors(w)
	if !s.on(r.Context()) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	r.ParseForm()
	id := strings.TrimSpace(r.PostForm.Get("client_id"))
	if id == "" {
		oauthErr(w, 400, "invalid_client", "client_id is required.")
		return
	}
	name := id
	if c, err := s.clientFor(r.Context(), id); err == nil {
		name = c.Name
	} else if strings.HasPrefix(id, "https://") {
		oauthErr(w, 400, "invalid_client", err.Error())
		return
	} else {
		// a command-line client with no registration: remember its name so the consent screen can show it
		s.DB.ExecContext(r.Context(), `INSERT INTO oauth_clients (id, kind, name, created_ip, created_at) VALUES (?, 'preset', ?, ?, ?) ON CONFLICT (id) DO NOTHING`, trim(id, 200), trim(id, 80), clientIP(r), stamp(now()))
	}
	if !s.allowRegistration("device:" + clientIP(r)) {
		oauthErr(w, 429, "slow_down", "Too many codes from this address; try again later.")
		return
	}
	scopes := []string{"mcp:read"}
	asked := map[string]bool{}
	for _, sc := range strings.Fields(r.PostForm.Get("scope")) {
		asked[sc] = true
	}
	for _, sc := range Scopes {
		if asked[sc.Name] {
			scopes = append(scopes, sc.Name)
		}
	}
	sb, _ := json.Marshal(scopes)
	device := auth.Token(32)
	var code string
	for i := 0; i < 5; i++ {
		code = userCode()
		if _, err := s.DB.ExecContext(r.Context(), `INSERT INTO oauth_device_codes (device_hash, user_code, client_id, scopes, resource, expires_at) VALUES (?, ?, ?, ?, ?, ?)`,
			auth.Sha(device), code, trim(id, 200), string(sb), s.resource(), stamp(now().Add(deviceTTL))); err == nil {
			break
		} else if i == 4 {
			oauthErr(w, 500, "server_error", "Try again.")
			return
		}
	}
	_ = name
	send(w, 200, map[string]any{
		"device_code": device, "user_code": code,
		"verification_uri":          s.base() + "/device",
		"verification_uri_complete": s.base() + "/device?code=" + code,
		"expires_in":                int(deviceTTL.Seconds()), "interval": 5,
	})
}

func (s *Server) deviceRow(ctx context.Context, code string) (clientID, name, status string, scopes []string, ok bool) {
	code = strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), " ", ""))
	if len(code) == 8 {
		code = code[:4] + "-" + code[4:]
	}
	var sc, exp string
	err := s.DB.QueryRowContext(ctx, `SELECT d.client_id, coalesce(c.name, d.client_id), d.status, d.scopes, d.expires_at FROM oauth_device_codes d LEFT JOIN oauth_clients c ON c.id = d.client_id WHERE d.user_code = ?`, code).
		Scan(&clientID, &name, &status, &sc, &exp)
	if err != nil || exp < stamp(now()) {
		return "", "", "", nil, false
	}
	json.Unmarshal([]byte(sc), &scopes)
	return clientID, name, status, scopes, true
}

func (s *Server) deviceInfo(w http.ResponseWriter, r *http.Request) {
	who := s.person(w, r)
	if who == nil {
		return
	}
	_, name, status, asked, ok := s.deviceRow(r.Context(), r.URL.Query().Get("code"))
	if !ok {
		problem(w, 404, "not_found", "That code is wrong or expired. Check it, or start again on the other device.")
		return
	}
	if status != "pending" {
		problem(w, 409, "used", "That code was already used.")
		return
	}
	var scopes []map[string]any
	for _, sc := range Scopes {
		on := sc.On
		for _, a := range asked {
			on = on || a == sc.Name
		}
		scopes = append(scopes, map[string]any{"name": sc.Name, "label": sc.Label, "says": sc.Says, "on": on})
	}
	send(w, 200, map[string]any{"client": map[string]any{"name": name, "verified": false, "warning": "Approve only if you just started this sign-in yourself."},
		"scopes": scopes, "projects": s.projects(r.Context(), who), "resource": s.resource()})
}

func (s *Server) deviceApprove(w http.ResponseWriter, r *http.Request) {
	who := s.person(w, r)
	if who == nil {
		return
	}
	if !s.sameSite(r) {
		problem(w, 403, "forbidden", "Approve this from the device page.")
		return
	}
	var g struct {
		grant
		Code string `json:"code"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&g); err != nil {
		problem(w, 400, "invalid_body", "The answer could not be read.")
		return
	}
	_, _, status, _, ok := s.deviceRow(r.Context(), g.Code)
	if !ok || status != "pending" {
		problem(w, 404, "not_found", "That code is wrong, used or expired.")
		return
	}
	code := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(g.Code), " ", ""))
	if len(code) == 8 {
		code = code[:4] + "-" + code[4:]
	}
	if !g.Approve {
		s.DB.ExecContext(r.Context(), `UPDATE oauth_device_codes SET status = 'denied' WHERE user_code = ? AND status = 'pending'`, code)
		send(w, 200, map[string]bool{"ok": true})
		return
	}
	projects, def, scopes, err := s.checkGrant(r.Context(), who, &g.grant)
	if err != nil {
		problem(w, 400, "invalid_grant", err.Error())
		return
	}
	pb, _ := json.Marshal(projects)
	sb, _ := json.Marshal(scopes)
	s.DB.ExecContext(r.Context(), `UPDATE oauth_device_codes SET status = 'approved', user_id = ?, project_ids = ?, default_project = ?, scopes = ? WHERE user_code = ? AND status = 'pending'`,
		who.UserID, string(pb), def, string(sb), code)
	send(w, 200, map[string]bool{"ok": true})
}

/* ── connected AI apps ───────────────────────────────── */

func (s *Server) connections(w http.ResponseWriter, r *http.Request) {
	who := s.person(w, r)
	if who == nil {
		return
	}
	rows, err := s.DB.QueryContext(r.Context(), `SELECT c.id, c.client_id, c.client_name, c.scopes, c.project_ids, c.created_at, coalesce(c.last_used_at, ''), c.expires_at,
		(SELECT count(*) FROM mcp_calls m WHERE m.connection_id = c.id), coalesce(c.caps_json, '')
		FROM mcp_connections c WHERE c.user_id = ? AND c.revoked_at IS NULL AND c.expires_at > ? ORDER BY coalesce(c.last_used_at, c.created_at) DESC`, who.UserID, stamp(now()))
	if err != nil {
		problem(w, 500, "internal", "Connected apps could not be read.")
		return
	}
	defer rows.Close()
	names := map[int64]string{}
	for _, p := range s.projects(r.Context(), who) {
		names[p.ID] = p.Name
	}
	out := []map[string]any{}
	for rows.Next() {
		var id, calls int64
		var clientID, name, scopes, projects, created, used, exp, capsJSON string
		rows.Scan(&id, &clientID, &name, &scopes, &projects, &created, &used, &exp, &calls, &capsJSON)
		var caps map[string]bool
		json.Unmarshal([]byte(capsJSON), &caps)
		var sc []string
		var pids []int64
		json.Unmarshal([]byte(scopes), &sc)
		json.Unmarshal([]byte(projects), &pids)
		var pn []string
		for _, p := range pids {
			if n, ok := names[p]; ok {
				pn = append(pn, n)
			}
		}
		host := ""
		if u, err := url.Parse(clientID); err == nil && u.Scheme == "https" {
			host = u.Hostname()
		}
		out = append(out, map[string]any{"id": id, "name": name, "host": host, "scopes": sc, "projects": pn, "created_at": created, "last_used_at": used, "expires_at": exp, "calls": calls, "caps": caps})
	}
	send(w, 200, map[string]any{"connections": out})
}

func (s *Server) disconnect(w http.ResponseWriter, r *http.Request) {
	who := s.person(w, r)
	if who == nil {
		return
	}
	res, _ := s.DB.ExecContext(r.Context(), `UPDATE mcp_connections SET revoked_at = ? WHERE id = ? AND user_id = ? AND revoked_at IS NULL`, stamp(now()), r.PathValue("cid"), who.UserID)
	if n, _ := res.RowsAffected(); n == 0 {
		problem(w, 404, "not_found", "That connection does not exist.")
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

/* ── the safe fetcher for CIMD documents ─────────────── */

// publicOnly refuses any address that is not on the public internet (the same rules as site
// detection): checked on the address actually dialled, so redirects and DNS tricks cannot reach inside
func publicOnly(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	for _, p := range []string{"100.64.0.0/10", "0.0.0.0/8", "192.0.0.0/24", "198.18.0.0/15", "240.0.0.0/4", "64:ff9b::/96", "fc00::/7", "169.254.0.0/16"} {
		if netip.MustParsePrefix(p).Contains(ip) {
			return false
		}
	}
	return true
}

func (s *Server) safeFetch(ctx context.Context, raw string) ([]byte, error) {
	d := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || (!s.AllowLocalCIMD && !publicOnly(ip)) {
			return errors.New("that address is inside a private network")
		}
		return nil
	}}
	tr := &http.Transport{DialContext: d.DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 5 * time.Second, Proxy: nil}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirects are not followed") }}
	req, _ := http.NewRequestWithContext(ctx, "GET", raw, nil)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "platform-oauth/0.2")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("it answered %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<10))
}
