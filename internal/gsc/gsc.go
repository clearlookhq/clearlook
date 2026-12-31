// Package gsc reads Google Search Console for a project (Databuddy PRD DD-2): searches, landing
// pages, "nearly page one" terms, results people see but skip, and the money Google visitors bring
// per landing page. Read-only (webmasters.readonly); the refresh token is sealed with the server
// key; numbers are asked live and kept for an hour.
package gsc

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/revenue"
	"golang.org/x/oauth2"
)

const scope = "https://www.googleapis.com/auth/webmasters.readonly"

type API struct {
	DB *sql.DB
	// Events: the event store, for how Google visitors fared on each page (speed, errors); nil skips it
	Events                 *sql.DB
	BaseURL                string
	ClientID, ClientSecret string
	Seal                   func(string) []byte
	Open                   func([]byte) (string, error)
	UserID                 func(*http.Request) int64
	// tests point these at a fake
	AuthURL, TokenURL, APIBase string
	HTTP                       *http.Client
	// Changed is told when a project's property is picked, or the connection is removed (Diagnosis keeps
	// a day's figures, which go when the connection goes); nil = nobody
	Changed func(ctx context.Context, project int64, connected bool)

	mu      sync.Mutex
	pending map[string]pend
	cache   map[string]cached
}

type pend struct {
	project, user int64
	verifier      string
	at            time.Time
}
type cached struct {
	at time.Time
	v  any
}

func (a *API) Ready() bool { return a.ClientID != "" && a.ClientSecret != "" }

func (a *API) oauth() *oauth2.Config {
	auth, tok := a.AuthURL, a.TokenURL
	if auth == "" {
		auth = "https://accounts.google.com/o/oauth2/v2/auth"
	}
	if tok == "" {
		tok = "https://oauth2.googleapis.com/token"
	}
	return &oauth2.Config{ClientID: a.ClientID, ClientSecret: a.ClientSecret, RedirectURL: strings.TrimSuffix(a.BaseURL, "/") + "/oauth/google/callback",
		Scopes: []string{scope, "email"}, Endpoint: oauth2.Endpoint{AuthURL: auth, TokenURL: tok}}
}

func (a *API) api() string {
	if a.APIBase != "" {
		return a.APIBase
	}
	return "https://www.googleapis.com/webmasters/v3"
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
func problem(code, msg string) map[string]string {
	return map[string]string{"code": code, "message": msg}
}
func pid(r *http.Request) int64 {
	var n int64
	fmt.Sscan(r.PathValue("id"), &n)
	return n
}

// Mount: connect, pick the property, disconnect, and the numbers
func (a *API) Mount(mux *http.ServeMux, guard func(string, http.HandlerFunc) http.HandlerFunc) {
	p := "/api/projects/{id}/search"
	mux.HandleFunc("GET "+p+"/connection", guard("viewer", a.connection))
	mux.HandleFunc("POST "+p+"/connect", guard("admin", a.connect))
	mux.HandleFunc("PUT "+p+"/site", guard("admin", a.pickSite))
	mux.HandleFunc("DELETE "+p+"/connection", guard("admin", a.disconnect))
	mux.HandleFunc("GET "+p, guard("viewer", a.report))
}

func (a *API) connection(w http.ResponseWriter, r *http.Request) {
	var site, email string
	err := a.DB.QueryRowContext(r.Context(), `SELECT site_url, email FROM gsc_connections WHERE project_id = ?`, pid(r)).Scan(&site, &email)
	out := map[string]any{"ready": a.Ready(), "connected": err == nil, "site": site, "email": email}
	if err == nil && site == "" {
		if sites, err := a.sites(r.Context(), pid(r)); err == nil {
			out["sites"] = sites
		}
	}
	send(w, 200, out)
}

// connect starts Google's consent page (PKCE); the shared callback finishes it
func (a *API) connect(w http.ResponseWriter, r *http.Request) {
	if !a.Ready() {
		send(w, 409, problem("not_ready", "This server has no Google sign-in set up."))
		return
	}
	b := make([]byte, 16)
	rand.Read(b)
	state := "s_" + base64.RawURLEncoding.EncodeToString(b)
	verifier := oauth2.GenerateVerifier()
	a.mu.Lock()
	if a.pending == nil {
		a.pending = map[string]pend{}
	}
	for k, v := range a.pending {
		if time.Since(v.at) > 15*time.Minute {
			delete(a.pending, k)
		}
	}
	a.pending[state] = pend{pid(r), a.UserID(r), verifier, time.Now()}
	a.mu.Unlock()
	u := a.oauth().AuthCodeURL(state, oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent"), oauth2.S256ChallengeOption(verifier))
	send(w, 200, map[string]string{"url": u})
}

// Callback finishes a Search Console connect on the shared address; false for states it didn't make
func (a *API) Callback(w http.ResponseWriter, r *http.Request) bool {
	state := r.URL.Query().Get("state")
	if !strings.HasPrefix(state, "s_") {
		return false
	}
	a.mu.Lock()
	st, ok := a.pending[state]
	delete(a.pending, state)
	a.mu.Unlock()
	done := func(ok bool, msg string) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprintf(w, `<!doctype html><meta name="viewport" content="width=device-width,initial-scale=1"><title>Search Console</title><body style="font:16px/1.5 system-ui;display:grid;place-items:center;min-height:90vh;margin:0;background:#f6f6f7;color:#18181b"><p style="max-width:420px;padding:24px;background:#fff;border-radius:14px;box-shadow:0 0 0 1px #e4e4e7">%s</p><script>try{window.opener&&window.opener.postMessage({type:"clearlook:gsc",ok:%v},location.origin)}catch(e){};setTimeout(function(){window.close()},1500)</script>`, msg, ok)
	}
	if !ok || time.Since(st.at) > 15*time.Minute || (a.UserID != nil && a.UserID(r) != 0 && a.UserID(r) != st.user) {
		done(false, "That link has run out. Start again from Clearlook.")
		return true
	}
	if r.URL.Query().Get("error") != "" {
		done(false, "You closed Google's page, so nothing changed.")
		return true
	}
	ctx := context.WithValue(r.Context(), oauth2.HTTPClient, a.client())
	tok, err := a.oauth().Exchange(ctx, r.URL.Query().Get("code"), oauth2.VerifierOption(st.verifier))
	if err != nil || tok.RefreshToken == "" {
		slog.Info("search console connect failed", "err", err)
		done(false, "Google didn't let Clearlook read Search Console. Try again.")
		return true
	}
	email := ""
	if idt, ok := tok.Extra("id_token").(string); ok {
		email = jwtEmail(idt)
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO gsc_connections (project_id, refresh_sealed, email, connected_by, created_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET refresh_sealed = excluded.refresh_sealed, email = excluded.email, connected_by = excluded.connected_by, site_url = ''`,
		st.project, a.Seal(tok.RefreshToken), email, st.user, time.Now().UTC().Format(time.RFC3339)); err != nil {
		done(false, "The connection could not be saved.")
		return true
	}
	slog.Info("audit", "action", "search_console_connected", "project_id", st.project, "user_id", st.user)
	done(true, "Search Console is connected. You can close this window.")
	return true
}

func jwtEmail(t string) string {
	parts := strings.Split(t, ".")
	if len(parts) < 2 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var c struct {
		Email string `json:"email"`
	}
	json.Unmarshal(b, &c)
	return c.Email
}

func (a *API) client() *http.Client {
	if a.HTTP != nil {
		return a.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// authed is an HTTP client for the project's Google account
func (a *API) authed(ctx context.Context, project int64) (*http.Client, string, error) {
	var sealed []byte
	var site string
	if err := a.DB.QueryRowContext(ctx, `SELECT refresh_sealed, site_url FROM gsc_connections WHERE project_id = ?`, project).Scan(&sealed, &site); err != nil {
		return nil, "", err
	}
	refresh, err := a.Open(sealed)
	if err != nil {
		return nil, "", err
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, a.client())
	return a.oauth().Client(ctx, &oauth2.Token{RefreshToken: refresh}), site, nil
}

func (a *API) sites(ctx context.Context, project int64) ([]string, error) {
	c, _, err := a.authed(ctx, project)
	if err != nil {
		return nil, err
	}
	res, err := c.Get(a.api() + "/sites")
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		SiteEntry []struct {
			SiteURL         string `json:"siteUrl"`
			PermissionLevel string `json:"permissionLevel"`
		} `json:"siteEntry"`
	}
	json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&out)
	list := []string{}
	for _, s := range out.SiteEntry {
		if s.PermissionLevel != "siteUnverifiedUser" {
			list = append(list, s.SiteURL)
		}
	}
	sort.Strings(list)
	return list, nil
}

func (a *API) pickSite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Site string `json:"site"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
	sites, err := a.sites(r.Context(), pid(r))
	if err != nil {
		send(w, 502, problem("google", "Google didn't answer. Try again."))
		return
	}
	found := false
	for _, s := range sites {
		found = found || s == in.Site
	}
	if !found {
		send(w, 400, problem("unknown_site", "That property isn't in this Google account."))
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE gsc_connections SET site_url = ? WHERE project_id = ?`, in.Site, pid(r))
	a.forget(pid(r))
	if a.Changed != nil {
		a.Changed(r.Context(), pid(r), true)
	}
	send(w, 200, map[string]any{"site": in.Site})
}

func (a *API) forget(project int64) {
	a.mu.Lock()
	for k := range a.cache {
		if strings.HasPrefix(k, fmt.Sprintf("%d|", project)) {
			delete(a.cache, k)
		}
	}
	a.mu.Unlock()
}

func (a *API) disconnect(w http.ResponseWriter, r *http.Request) {
	a.forget(pid(r))
	a.DB.ExecContext(r.Context(), `DELETE FROM gsc_connections WHERE project_id = ?`, pid(r))
	if a.Changed != nil {
		a.Changed(r.Context(), pid(r), false)
	}
	slog.Info("audit", "action", "search_console_disconnected", "project_id", pid(r))
	send(w, 200, map[string]any{"ok": true})
}

type gRow struct {
	Keys        []string `json:"keys"`
	Clicks      float64  `json:"clicks"`
	Impressions float64  `json:"impressions"`
	CTR         float64  `json:"ctr"`
	Position    float64  `json:"position"`
}

// Row is one search term or page
type Row struct {
	Key         string  `json:"key"`
	Clicks      float64 `json:"clicks"`
	Impressions float64 `json:"impressions"`
	CTR         float64 `json:"ctr"`
	Position    float64 `json:"position"`
	Revenue     float64 `json:"revenue,omitempty"`
	LCP         float64 `json:"lcp,omitempty"`    // ms, p75, for visitors from Google search
	Errors      int     `json:"errors,omitempty"` // errors in visits from Google search that landed here
}

func (a *API) query(ctx context.Context, c *http.Client, site string, from, to time.Time, dim string, limit int) ([]gRow, error) {
	body := map[string]any{"startDate": from.Format("2006-01-02"), "endDate": to.Format("2006-01-02"), "rowLimit": limit, "dataState": "final"}
	if dim != "" {
		body["dimensions"] = []string{dim}
	}
	b, _ := json.Marshal(body)
	res, err := c.Post(a.api()+"/sites/"+url.PathEscape(site)+"/searchAnalytics/query", "application/json", strings.NewReader(string(b)))
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("search console: %s", res.Status)
	}
	var out struct {
		Rows []gRow `json:"rows"`
	}
	err = json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&out)
	return out.Rows, err
}

func rows(in []gRow) []Row {
	out := make([]Row, 0, len(in))
	for _, r := range in {
		k := ""
		if len(r.Keys) > 0 {
			k = r.Keys[0]
		}
		out = append(out, Row{Key: k, Clicks: r.Clicks, Impressions: r.Impressions, CTR: math.Round(r.CTR*1000) / 10, Position: math.Round(r.Position*10) / 10})
	}
	return out
}

// report: totals, a line per day, top searches and pages, nearly page one, seen but skipped
func (a *API) report(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	project := pid(r)
	// Search Console's figures settle about two days after the day
	to := time.Now().UTC().AddDate(0, 0, -2)
	from := to.AddDate(0, 0, -27)
	if d, err := time.Parse("2006-01-02", r.URL.Query().Get("from")); err == nil {
		from = d
	}
	if d, err := time.Parse("2006-01-02", r.URL.Query().Get("to")); err == nil && d.Before(to) {
		to = d
	}
	key := fmt.Sprintf("%d|%s|%s", project, from.Format("20060102"), to.Format("20060102"))
	a.mu.Lock()
	if a.cache == nil {
		a.cache = map[string]cached{}
	}
	if c, ok := a.cache[key]; ok && time.Since(c.at) < time.Hour {
		a.mu.Unlock()
		send(w, 200, c.v)
		return
	}
	a.mu.Unlock()
	c, site, err := a.authed(ctx, project)
	if err != nil {
		send(w, 404, problem("not_connected", "Search Console isn't connected for this project."))
		return
	}
	if site == "" {
		send(w, 409, problem("no_site", "Pick which Search Console property to read."))
		return
	}
	total, err := a.query(ctx, c, site, from, to, "", 1)
	if err != nil {
		send(w, 502, problem("google", "Search Console didn't answer. Try again in a minute."))
		return
	}
	days, _ := a.query(ctx, c, site, from, to, "date", 500)
	queries, _ := a.query(ctx, c, site, from, to, "query", 500)
	pages, _ := a.query(ctx, c, site, from, to, "page", 200)
	out := map[string]any{"site": site, "from": from.Format("2006-01-02"), "to": to.Format("2006-01-02")}
	if len(total) > 0 {
		t := rows(total)[0]
		out["totals"] = t
	}
	out["days"] = rows(days)
	q := rows(queries)
	top := append([]Row{}, q...)
	if len(top) > 50 {
		top = top[:50]
	}
	out["queries"] = top
	// nearly page one: ranked 8 to 20 with people seeing them; a nudge moves them onto page one
	near := []Row{}
	for _, x := range q {
		if x.Position >= 8 && x.Position <= 20 && x.Impressions >= 20 {
			near = append(near, x)
		}
	}
	sort.Slice(near, func(i, j int) bool { return near[i].Impressions > near[j].Impressions })
	if len(near) > 20 {
		near = near[:20]
	}
	out["nearly_page_one"] = near
	// seen but skipped: on page one, often shown, rarely clicked (title and description to fix)
	skip := []Row{}
	for _, x := range q {
		if x.Position <= 10 && x.Impressions >= 100 && x.CTR < 2 {
			skip = append(skip, x)
		}
	}
	sort.Slice(skip, func(i, j int) bool { return skip[i].Impressions > skip[j].Impressions })
	if len(skip) > 20 {
		skip = skip[:20]
	}
	out["seen_but_skipped"] = skip
	// pages, with the money Google visitors who landed there brought (first touch)
	pg := rows(pages)
	money := a.revenueByPage(ctx, project, from, to.Add(24*time.Hour))
	for i := range pg {
		if u, err := url.Parse(pg[i].Key); err == nil {
			pg[i].Revenue = money[u.Path]
		}
	}
	if len(pg) > 50 {
		pg = pg[:50]
	}
	// how Google visitors fared on each page: load speed (LCP, p75) and the errors their visits hit
	if fare := a.fare(ctx, project, from, to.Add(24*time.Hour)); fare != nil {
		for i := range pg {
			if u, err := url.Parse(pg[i].Key); err == nil {
				if f, ok := fare[u.Path]; ok {
					pg[i].LCP, pg[i].Errors = f.lcp, f.errors
				}
			}
		}
	}
	out["pages"] = pg
	a.mu.Lock()
	a.cache[key] = cached{time.Now(), out}
	a.mu.Unlock()
	send(w, 200, out)
}

// revenueByPage: confirmed revenue from customers Google first sent, by the page they landed on
func (a *API) revenueByPage(ctx context.Context, project int64, from, to time.Time) map[string]float64 {
	out := map[string]float64{}
	rep, err := revenue.BuildReport(ctx, &revenue.API{DB: a.DB}, project, revenue.ReportQuery{From: from, To: to, Net: true})
	if err != nil || rep.Revenue == 0 {
		return out
	}
	rs, err := a.DB.QueryContext(ctx, `SELECT first_page, amount_minor - refunded_minor, currency, paid_at FROM payments
		WHERE project_id = ? AND environment = 'production' AND first_source = 'Google' AND status NOT IN ('seen', 'failed') AND paid_at >= ? AND paid_at < ?`,
		project, from.Format(time.RFC3339Nano), to.Format(time.RFC3339Nano))
	if err != nil {
		return out
	}
	defer rs.Close()
	for rs.Next() {
		var page, cur, at string
		var minor int64
		rs.Scan(&page, &minor, &cur, &at)
		day, _ := time.Parse(time.RFC3339Nano, at)
		v, _, err := revenue.Convert(ctx, a.DB, minor, cur, rep.Currency, day)
		if err != nil {
			if !strings.EqualFold(cur, rep.Currency) {
				continue
			}
			v = revenue.Major(minor, cur)
		}
		out[page] += v
	}
	return out
}

type fared struct {
	lcp    float64
	errors int
}

// fare: per landing page, for visits from Google search (channel Organic Search): LCP at the 75th
// percentile (5 or more loads) and the errors those visits hit
func (a *API) fare(ctx context.Context, project int64, from, to time.Time) map[string]fared {
	if a.Events == nil {
		return nil
	}
	out := map[string]fared{}
	pid := uint64(project)
	if rows, err := a.Events.QueryContext(ctx, `SELECT pathname, quantile_cont(TRY_CAST(json_extract_string(properties, '$."$lcp"') AS DOUBLE), 0.75)
		FROM events WHERE project_id = ? AND environment = 'production' AND event = '$web_vitals' AND channel = 'Organic Search' AND timestamp >= ? AND timestamp < ?
		GROUP BY 1 HAVING count(*) >= 5`, pid, from, to); err == nil {
		for rows.Next() {
			var p string
			var v sql.NullFloat64
			rows.Scan(&p, &v)
			out[p] = fared{lcp: math.Round(v.Float64)}
		}
		rows.Close()
	}
	if rows, err := a.Events.QueryContext(ctx, `SELECT s.landing, sum(x.occurrences) FROM error_events x
		JOIN (SELECT session_id, arg_min(pathname, timestamp) AS landing FROM events
			WHERE project_id = ? AND environment = 'production' AND channel = 'Organic Search' AND session_id <> '' AND timestamp >= ? AND timestamp < ?
			GROUP BY session_id) s ON s.session_id = x.session_id
		WHERE x.project_id = ? AND x.environment = 'production' AND x.timestamp >= ? AND x.timestamp < ?
		GROUP BY 1`, pid, from, to, pid, from, to); err == nil {
		for rows.Next() {
			var p string
			var n int
			rows.Scan(&p, &n)
			f := out[p]
			f.errors = n
			out[p] = f
		}
		rows.Close()
	}
	return out
}
