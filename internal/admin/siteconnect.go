package admin

// Site plugins (PRD 34.3, RP-17): the WordPress plugin opens this instance in a popup, the
// signed-in person picks a project (or makes one for the site) and approves, and the plugin
// gets the project's write key through a one-time code. Nobody copies or pastes a key.
//
//   GET  /api/site-connect?…          what the approve page shows
//   POST /api/site-connect?…          approve or cancel; answers where to send the popup
//   POST /api/site-connect/token      {code, code_verifier} → key, host, project (server to server)
//
// The query is app, site (the site's home address), return (where the popup goes back to, on
// the same site), state (handed back untouched), challenge (PKCE S256) and, for shops, woo=1
// and currency. A code lives 10 minutes, works once, and only with the verifier, which never
// leaves the WordPress server; so a code seen in a browser history is worth nothing.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"github.com/clearlookhq/clearlook/internal/scripts"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/integrations/wordpress"
	"github.com/clearlookhq/clearlook/internal/auth"
)

const siteCodeTTL = 10 * time.Minute

var (
	challengeRe = regexp.MustCompile(`^[A-Za-z0-9_-]{43,128}$`)
	currencyRe  = regexp.MustCompile(`^[A-Z]{3}$`)
	siteApps    = map[string]string{"wordpress": "WordPress"}
)

type siteAsk struct {
	App, AppName, State, Challenge, Currency string
	Site, Return                             *url.URL
	Woo                                      bool
}

// parseSiteAsk checks the popup's query; the message is shown on the page as it is.
func parseSiteAsk(q url.Values) (*siteAsk, error) {
	a := &siteAsk{App: q.Get("app"), State: q.Get("state"), Challenge: q.Get("challenge"), Woo: q.Get("woo") == "1", Currency: strings.ToUpper(q.Get("currency"))}
	a.AppName = siteApps[a.App]
	if a.AppName == "" {
		return nil, errors.New("This plugin is not one we know.")
	}
	site, err := siteURL(q.Get("site"))
	if err != nil {
		return nil, errors.New("The plugin did not say which site it is on.")
	}
	ret, err := url.Parse(q.Get("return"))
	if err != nil || (ret.Scheme != "https" && ret.Scheme != "http") || ret.User != nil || !sameSiteHost(site.Hostname(), ret.Hostname()) {
		return nil, errors.New("The plugin asked to send you back to a different site, so this was stopped.")
	}
	if !challengeRe.MatchString(a.Challenge) || len(a.State) > 200 {
		return nil, errors.New("The plugin's request is incomplete. Start again from WordPress.")
	}
	if !currencyRe.MatchString(a.Currency) {
		a.Currency = ""
	}
	site.Path, site.RawQuery = strings.TrimSuffix(site.Path, "/"), ""
	a.Site, a.Return = site, ret
	return a, nil
}

// sameSiteHost: the admin can live on www. while the site does not, or the other way round.
func sameSiteHost(a, b string) bool {
	a, b = strings.ToLower(strings.TrimPrefix(a, "www.")), strings.ToLower(strings.TrimPrefix(b, "www."))
	return a != "" && a == b
}

func (a *API) siteConnectPerson(w http.ResponseWriter, r *http.Request) *auth.Who {
	who := a.who(r)
	if who == nil || who.UserID == 0 || who.Via == "service" || who.Via == "mcp" || strings.HasPrefix(who.Via, "personal") {
		send(w, 403, bad("forbidden", "Approve this while signed in as yourself, not with a key."))
		return nil
	}
	return who
}

type siteProject struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Team  string `json:"team"`
	Site  string `json:"site_url"`
	Match bool   `json:"match"`
}

// siteChoices: projects the person administers (they hand out a key), the one whose site this
// is first; and the teams they may add a project to.
func (a *API) siteChoices(ctx context.Context, who *auth.Who, host string) (ps []siteProject, orgs []map[string]any) {
	rows, err := a.db().QueryContext(ctx, `SELECT p.id, p.name, o.name, coalesce(json_extract(p.settings, '$.site_url'), '') FROM projects p JOIN organisations o ON o.id = p.organisation_id ORDER BY o.name, p.name`)
	if err == nil {
		var all []siteProject
		for rows.Next() {
			var p siteProject
			rows.Scan(&p.ID, &p.Name, &p.Team, &p.Site)
			all = append(all, p)
		}
		rows.Close()
		for _, p := range all {
			if auth.ProjectRole(ctx, a.db(), who, p.ID) != "admin" {
				continue
			}
			if u, err := url.Parse(p.Site); err == nil && p.Site != "" {
				p.Match = sameSiteHost(u.Hostname(), host)
			}
			if p.Match {
				ps = append([]siteProject{p}, ps...)
			} else {
				ps = append(ps, p)
			}
		}
	}
	rows, err = a.db().QueryContext(ctx, `SELECT id, name FROM organisations ORDER BY name`)
	if err == nil {
		type org struct {
			id   int64
			name string
		}
		var all []org
		for rows.Next() {
			var o org
			rows.Scan(&o.id, &o.name)
			all = append(all, o)
		}
		rows.Close()
		for _, o := range all {
			if role := auth.OrgRole(ctx, a.db(), who, o.id); role == "owner" || role == "admin" {
				orgs = append(orgs, map[string]any{"id": o.id, "name": o.name})
			}
		}
	}
	return ps, orgs
}

// GET /api/site-connect?…
func (a *API) siteConnectInfo(w http.ResponseWriter, r *http.Request) {
	who := a.siteConnectPerson(w, r)
	if who == nil {
		return
	}
	ask, err := parseSiteAsk(r.URL.Query())
	if err != nil {
		send(w, 400, bad("invalid_request", err.Error()))
		return
	}
	ps, orgs := a.siteChoices(r.Context(), who, ask.Site.Hostname())
	if ps == nil {
		ps = []siteProject{}
	}
	if orgs == nil {
		orgs = []map[string]any{}
	}
	send(w, 200, map[string]any{
		"app": ask.App, "app_name": ask.AppName,
		"site": ask.Site.String(), "host": strings.TrimPrefix(ask.Site.Hostname(), "www."),
		"shop": ask.Woo, "projects": ps, "orgs": orgs,
	})
}

func (a *API) sameOrigin(r *http.Request) bool {
	if r.Header.Get("Sec-Fetch-Site") == "same-origin" {
		return true
	}
	o := r.Header.Get("Origin")
	return o != "" && strings.EqualFold(strings.TrimSuffix(o, "/"), a.appURL())
}

// back: the plugin's return address with the answer added.
func (ask *siteAsk) back(v url.Values) string {
	u := *ask.Return
	q := u.Query()
	for k, vs := range v {
		q[k] = vs
	}
	if ask.State != "" {
		q.Set("state", ask.State)
	}
	u.RawQuery = q.Encode()
	return u.String()
}

// POST /api/site-connect?…  {approve, project_id} or {approve, org_id} for a new project
func (a *API) siteConnect(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	who := a.siteConnectPerson(w, r)
	if who == nil {
		return
	}
	if !a.sameOrigin(r) {
		send(w, 403, bad("forbidden", "Approve this from the connect page."))
		return
	}
	ask, err := parseSiteAsk(r.URL.Query())
	if err != nil {
		send(w, 400, bad("invalid_request", err.Error()))
		return
	}
	var b struct {
		Approve   bool  `json:"approve"`
		ProjectID int64 `json:"project_id"`
		OrgID     int64 `json:"org_id"`
	}
	if read(r, &b) != nil {
		send(w, 400, bad("invalid_body", "The answer could not be read."))
		return
	}
	if !b.Approve {
		send(w, 200, map[string]string{"redirect": ask.back(url.Values{"error": {"access_denied"}})})
		return
	}
	pid := b.ProjectID
	if pid == 0 {
		if role := auth.OrgRole(ctx, a.db(), who, b.OrgID); role != "owner" && role != "admin" {
			send(w, 403, bad("forbidden", "Only an owner or admin can add a website to this team."))
			return
		}
		if closed, _ := a.SiteGate.Closed(); closed {
			send(w, 503, bad("site_waitlist", "New hosted sites are on a short waitlist while the free server makes room. Add the site from Clearlook to keep your place, or use your own Cloudflare."))
			return
		}
		if pid, err = a.newSiteProject(ctx, b.OrgID, "", ask.Site); err != nil {
			var full errFull
			if errors.As(err, &full) {
				send(w, 403, bad("quota_reached", full.msg))
				return
			}
			send(w, 500, bad("internal", "The project could not be made."))
			return
		}
		audit("project_create", "project_id", pid, "via", ask.App, "user_id", who.UserID)
		a.setUpSite(pid, ask.Site.Scheme+"://"+ask.Site.Host, who.UserID)
	} else if auth.ProjectRole(ctx, a.db(), who, pid) != "admin" {
		send(w, 403, bad("forbidden", "You need to be an admin of that project to connect a site to it."))
		return
	}
	if _, err := a.liveSnippetKey(ctx, pid, who.UserID); err != nil {
		send(w, 500, bad("internal", "The project's key could not be made."))
		return
	}
	// remember the site, and for a shop count its orders as revenue from the first one
	a.db().ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.site_url', coalesce(json_extract(settings, '$.site_url'), ?)), updated_at = ? WHERE id = ?`, ask.Site.String(), now(), pid)
	if ask.Woo {
		a.purchaseGoal(ctx, pid, who.UserID, ask.Currency)
	}
	code := auth.Token(32)
	if _, err := a.db().ExecContext(ctx, `INSERT INTO site_connect_codes (code_hash, app, user_id, project_id, site, challenge, expires_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		auth.Sha(code), ask.App, who.UserID, pid, ask.Site.String(), ask.Challenge, ts(time.Now().Add(siteCodeTTL)), now()); err != nil {
		send(w, 500, bad("internal", "The approval could not be saved."))
		return
	}
	audit("site_connect_approve", "app", ask.App, "project_id", pid, "site", ask.Site.Host, "user_id", who.UserID)
	send(w, 200, map[string]string{"redirect": ask.back(url.Values{"code": {code}})})
}

// liveSnippetKey: the project's website key if it still works, else a new one.
func (a *API) liveSnippetKey(ctx context.Context, pid, uid int64) (string, error) {
	var key string
	a.db().QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.snippet_key'), '') FROM projects WHERE id = ?`, pid).Scan(&key)
	if key != "" {
		var live int
		a.db().QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE project_id = ? AND kind = 'write' AND revoked_at IS NULL AND key_hash = ?`, pid, auth.Sha(key)).Scan(&live)
		if live > 0 {
			return key, nil
		}
	}
	return a.snippetKey(ctx, pid, uid)
}

// purchaseGoal adds a "Purchases" goal on the plugin's purchase event, with its revenue, once.
func (a *API) purchaseGoal(ctx context.Context, pid, uid int64, currency string) {
	var n int
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM web_goals WHERE project_id = ? AND kind = 'event' AND match = 'purchase' AND deleted_at IS NULL`, pid).Scan(&n)
	if n > 0 {
		return
	}
	if currency == "" {
		a.db().QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.currency'), 'USD') FROM projects WHERE id = ?`, pid).Scan(&currency)
	}
	id := "gol_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(auth.Sha(auth.Token(16))[:10]))
	a.db().ExecContext(ctx, `INSERT INTO web_goals (id, project_id, name, kind, match, revenue_prop, currency, created_by) VALUES (?, ?, 'Purchases', 'event', 'purchase', 'revenue', ?, ?)`, id, pid, currency, uid)
}

// POST /api/site-connect/token {code, code_verifier}: called by the plugin's server.
func (a *API) siteConnectToken(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var b struct {
		Code     string `json:"code"`
		Verifier string `json:"code_verifier"`
	}
	if read(r, &b) != nil || b.Code == "" || len(b.Verifier) < 43 || len(b.Verifier) > 128 {
		send(w, 400, bad("invalid_request", "Send the code and its verifier."))
		return
	}
	tx, err := a.db().BeginTx(ctx, nil)
	if err != nil {
		send(w, 500, bad("internal", "Try again."))
		return
	}
	defer tx.Rollback()
	var pid int64
	var site, challenge, expires string
	var used sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT project_id, site, challenge, expires_at, used_at FROM site_connect_codes WHERE code_hash = ?`, auth.Sha(b.Code)).Scan(&pid, &site, &challenge, &expires, &used)
	if err != nil || used.Valid || expires < now() {
		send(w, 400, bad("invalid_grant", "This code has expired or was already used. Connect again from WordPress."))
		return
	}
	sum := sha256.Sum256([]byte(b.Verifier))
	if base64.RawURLEncoding.EncodeToString(sum[:]) != challenge {
		send(w, 400, bad("invalid_grant", "The verifier does not match."))
		return
	}
	if _, err := tx.ExecContext(ctx, `UPDATE site_connect_codes SET used_at = ? WHERE code_hash = ?`, now(), auth.Sha(b.Code)); err != nil || tx.Commit() != nil {
		send(w, 500, bad("internal", "Try again."))
		return
	}
	key, err := a.liveSnippetKey(ctx, pid, 0)
	if err != nil {
		send(w, 500, bad("internal", "The project's key could not be read."))
		return
	}
	var name string
	a.db().QueryRowContext(ctx, `SELECT name FROM projects WHERE id = ?`, pid).Scan(&name)
	audit("site_connect_done", "project_id", pid, "site", site)
	send(w, 200, map[string]any{
		"key": key, "host": a.appURL(), "project_id": pid, "project_name": name,
		"script": a.appURL() + "/s/latest/w.js", "snippet": scripts.Tag(a.appURL(), key, a.flagAttrs(ctx, pid)...), "dashboard": a.appURL() + "/p/" + strconv.FormatInt(pid, 10) + "/web",
	})
}

// GET /downloads/wordpress.zip: the plugin, with this install's address inside.
func (a *API) wordpressZip(w http.ResponseWriter, r *http.Request) {
	b, err := wordpress.Zip(a.appURL())
	if err != nil {
		send(w, 500, bad("internal", "The plugin could not be packed."))
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+wordpress.Dir+`.zip"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}
