// Package vercel: Clearlook as a Vercel Marketplace integration (go-to-market PRD 8.1), the
// connectable kind: someone adds Clearlook in Vercel, signs in here, links their Vercel projects to
// Clearlook projects, and from then on every deploy becomes a release (PRD 4, R-3).
//
//	redirect  {base}/integrations/vercel: an app page (sign-in first, then this API) that trades
//	          Vercel's code for a token, links projects, writes the public key and DSN into each
//	          linked Vercel project, then sends the person back to Vercel
//	webhook   {base}/api/integrations/vercel/webhook: x-vercel-signature is HMAC-SHA1 of the body
//	          with the client secret; older than 5 minutes or seen before is refused; deployment
//	          events become releases, a removed integration drops its links
//	secrets   the Vercel token is sealed with the instance key and never sent to the browser
//	logs      a second integration, "Clearlook Logs" (Slug vercel-logs, Logs on), for Vercel Pro:
//	          it asks Vercel only for drains, so the main one stays installable on Hobby. The
//	          same steps at /integrations/vercel-logs, with its own client id and secret; linking
//	          makes the log and trace drains and writes no environment variables
package vercel

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/releases"
)

type API struct {
	DB           *sql.DB
	ClientID     string
	ClientSecret string
	Slug         string // "vercel" (the default) or "vercel-logs": the install page and API paths
	Logs         bool   // the drains-only integration: linking makes drains, not environment variables
	BaseURL      string
	App          http.Handler // the app's own routes, called as the signed-in person
	Seal         func(string) []byte
	Open         func([]byte) (string, error)
	Who          func(*http.Request) int64
	// Vercel is api.vercel.com; tests replace it
	Vercel string
	Client *http.Client
}

func (a *API) on() bool { return a.ClientID != "" && a.ClientSecret != "" }
func (a *API) slug() string {
	if a.Slug != "" {
		return a.Slug
	}
	return "vercel"
}
func (a *API) api() string {
	if a.Vercel != "" {
		return strings.TrimSuffix(a.Vercel, "/")
	}
	return "https://api.vercel.com"
}
func (a *API) client() *http.Client {
	if a.Client != nil {
		return a.Client
	}
	return &http.Client{Timeout: 20 * time.Second}
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// Mount: the install steps need someone signed in; the webhook is Vercel's, checked by signature.
func (a *API) Mount(mux *http.ServeMux, person func(http.HandlerFunc) http.HandlerFunc) {
	base := "/api/integrations/" + a.slug()
	mux.HandleFunc("POST "+base+"/install", person(a.install))
	mux.HandleFunc("POST "+base+"/links", person(a.link))
	mux.HandleFunc("POST "+base+"/webhook", a.webhook)
}

/* ── installing ── */

type vproject struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// install trades Vercel's one-time code for a token, keeps it sealed, and lists both sides' projects.
func (a *API) install(w http.ResponseWriter, r *http.Request) {
	if !a.on() {
		send(w, 404, problem("not_available", "The Vercel integration isn't set up on this server."))
		return
	}
	var in struct {
		Code            string `json:"code"`
		ConfigurationID string `json:"configurationId"`
		TeamID          string `json:"teamId"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in) != nil || in.Code == "" || in.ConfigurationID == "" {
		send(w, 400, problem("invalid_body", "This link from Vercel is incomplete. Start again from Vercel."))
		return
	}
	ctx := r.Context()
	uid := a.Who(r)
	var org int64
	a.DB.QueryRowContext(ctx, `SELECT m.organisation_id FROM memberships m JOIN roles ro ON ro.id = m.role_id WHERE m.user_id = ? AND ro.name IN ('owner', 'admin') ORDER BY m.organisation_id LIMIT 1`, uid).Scan(&org)
	if org == 0 {
		send(w, 403, problem("forbidden", "Only a team's owner or admin can connect Vercel."))
		return
	}
	form := url.Values{"client_id": {a.ClientID}, "client_secret": {a.ClientSecret}, "code": {in.Code}, "redirect_uri": {strings.TrimSuffix(a.BaseURL, "/") + "/integrations/" + a.slug()}}
	req, _ := http.NewRequestWithContext(ctx, "POST", a.api()+"/v2/oauth/access_token", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := a.client().Do(req)
	if err != nil {
		send(w, 502, problem("vercel_unreachable", "Vercel didn't answer. Try again from Vercel."))
		return
	}
	defer res.Body.Close()
	var tok struct {
		AccessToken string `json:"access_token"`
		TeamID      string `json:"team_id"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&tok) != nil || tok.AccessToken == "" {
		send(w, 400, problem("code_refused", "Vercel didn't accept this link (it works once, for a few minutes). Start again from Vercel."))
		return
	}
	team := orStr(tok.TeamID, in.TeamID)
	if _, err := a.DB.ExecContext(ctx, `INSERT INTO vercel_installations (configuration_id, vercel_team_id, user_id, organisation_id, token_sealed, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (configuration_id) DO UPDATE SET token_sealed = excluded.token_sealed, user_id = excluded.user_id, removed_at = NULL`,
		in.ConfigurationID, team, uid, org, a.Seal(tok.AccessToken), now()); err != nil {
		send(w, 500, problem("internal", "The connection could not be saved."))
		return
	}
	slog.Info("audit", "action", "vercel_installed", "user_id", uid, "organisation_id", org)
	projects, err := a.vercelProjects(ctx, tok.AccessToken, team)
	if err != nil {
		send(w, 502, problem("vercel_unreachable", "Connected, but Vercel's project list didn't load. Reload this page."))
		return
	}
	send(w, 200, map[string]any{"configuration_id": in.ConfigurationID, "vercel_projects": projects, "projects": a.ours(ctx, uid)})
}

func (a *API) vercelProjects(ctx context.Context, token, team string) ([]vproject, error) {
	u := a.api() + "/v9/projects?limit=100"
	if team != "" {
		u += "&teamId=" + url.QueryEscape(team)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", u, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := a.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	var out struct {
		Projects []vproject `json:"projects"`
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&out) != nil {
		return nil, fmt.Errorf("vercel projects: %d", res.StatusCode)
	}
	return out.Projects, nil
}

// ours: the Clearlook projects this person administers
func (a *API) ours(ctx context.Context, uid int64) []map[string]any {
	rows, err := a.DB.QueryContext(ctx, `SELECT p.id, p.name FROM projects p JOIN memberships m ON m.organisation_id = p.organisation_id JOIN roles ro ON ro.id = m.role_id
		WHERE m.user_id = ? AND ro.name IN ('owner', 'admin') AND json_extract(p.settings, '$.demo') IS NULL ORDER BY p.name`, uid)
	out := []map[string]any{}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name string
		rows.Scan(&id, &name)
		out = append(out, map[string]any{"id": id, "name": name})
	}
	return out
}

// link saves which Vercel project is which Clearlook project, and writes the public values into it.
func (a *API) link(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ConfigurationID string `json:"configuration_id"`
		Links           []struct {
			VercelProjectID string `json:"vercel_project_id"`
			VercelProject   string `json:"vercel_project"`
			ProjectID       int64  `json:"project_id"`
		} `json:"links"`
		// optional, off by default: Vercel bills drains to the user's team
		Logs   bool `json:"logs"`
		Traces bool `json:"traces"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in) != nil || len(in.Links) == 0 || len(in.Links) > 50 {
		send(w, 400, problem("invalid_body", "Pick at least one project to link."))
		return
	}
	if a.Logs && !in.Logs && !in.Traces {
		send(w, 400, problem("invalid_body", "Pick logs, traces or both."))
		return
	}
	ctx := r.Context()
	uid := a.Who(r)
	var sealed []byte
	var team string
	if a.DB.QueryRowContext(ctx, `SELECT token_sealed, coalesce(vercel_team_id, '') FROM vercel_installations WHERE configuration_id = ? AND user_id = ? AND removed_at IS NULL`, in.ConfigurationID, uid).Scan(&sealed, &team) != nil {
		send(w, 404, problem("not_found", "This Vercel connection isn't yours, or it was removed."))
		return
	}
	token, err := a.Open(sealed)
	if err != nil {
		send(w, 500, problem("internal", "The connection could not be read."))
		return
	}
	allowed := map[int64]bool{}
	for _, p := range a.ours(ctx, uid) {
		allowed[p["id"].(int64)] = true
	}
	var done []map[string]any
	for _, l := range in.Links {
		if !allowed[l.ProjectID] || l.VercelProjectID == "" {
			send(w, 404, problem("not_found", "One of those projects isn't one you administer."))
			return
		}
		a.DB.ExecContext(ctx, `INSERT INTO vercel_links (configuration_id, vercel_project_id, vercel_project, project_id, created_at) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT (configuration_id, vercel_project_id) DO UPDATE SET project_id = excluded.project_id, vercel_project = excluded.vercel_project`,
			in.ConfigurationID, l.VercelProjectID, clip(l.VercelProject, 120), l.ProjectID, now())
		var envs []string
		var key string
		if a.Logs { // drains only: the main integration owns the environment variables
			key = a.writeKey(r, l.ProjectID)
		} else {
			envs, key = a.writeEnv(r, token, team, l.VercelProjectID, l.ProjectID)
		}
		one := map[string]any{"vercel_project": l.VercelProject, "project_id": l.ProjectID, "env": envs}
		if (in.Logs || in.Traces) && key != "" {
			one["drains"] = a.drains(r, token, team, in.ConfigurationID, l.VercelProjectID, l.VercelProject, key, l.ProjectID, in.Logs, in.Traces)
		}
		done = append(done, one)
	}
	slog.Info("audit", "action", "vercel_linked", "integration", a.slug(), "user_id", uid, "links", len(done))
	send(w, 200, map[string]any{"linked": done})
}

// writeEnv puts the project's public write key and DSN into the Vercel project (never a secret key);
// it gives back the names written and the write key.
// writeKey is the project's public write key, as its own Connect page gives it (the person's session)
func (a *API) writeKey(r *http.Request, pid int64) string {
	req := httptest.NewRequestWithContext(r.Context(), "GET", fmt.Sprintf("/api/projects/%d/connect", pid), nil)
	req.Header = r.Header.Clone()
	req.RemoteAddr = r.RemoteAddr
	rec := httptest.NewRecorder()
	a.App.ServeHTTP(rec, req)
	var conn struct{ Key string }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &conn) != nil {
		return ""
	}
	return conn.Key
}

func (a *API) writeEnv(r *http.Request, token, team, vpid string, pid int64) ([]string, string) {
	get := func(path string, out any) bool {
		req := httptest.NewRequestWithContext(r.Context(), "GET", path, nil)
		req.Header = r.Header.Clone()
		req.RemoteAddr = r.RemoteAddr
		rec := httptest.NewRecorder()
		a.App.ServeHTTP(rec, req)
		return rec.Code == 200 && json.Unmarshal(rec.Body.Bytes(), out) == nil
	}
	var conn struct{ Key string }
	var errs struct{ DSN string }
	get(fmt.Sprintf("/api/projects/%d/connect", pid), &conn)
	get(fmt.Sprintf("/api/projects/%d/errors/setup", pid), &errs)
	vars := map[string]string{"NEXT_PUBLIC_CLEARLOOK_KEY": conn.Key, "NEXT_PUBLIC_CLEARLOOK_DSN": errs.DSN, "NEXT_PUBLIC_CLEARLOOK_HOST": strings.TrimSuffix(a.BaseURL, "/")}
	var body []map[string]any
	var names []string
	for k, v := range vars {
		if v == "" {
			continue
		}
		body = append(body, map[string]any{"key": k, "value": v, "type": "plain", "target": []string{"production", "preview", "development"}})
		names = append(names, k)
	}
	if len(body) == 0 {
		return nil, conn.Key
	}
	b, _ := json.Marshal(body)
	u := a.api() + "/v10/projects/" + url.PathEscape(vpid) + "/env?upsert=true"
	if team != "" {
		u += "&teamId=" + url.QueryEscape(team)
	}
	req, _ := http.NewRequestWithContext(r.Context(), "POST", u, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := a.client().Do(req)
	if err != nil || res.StatusCode >= 300 {
		if res != nil {
			res.Body.Close()
		}
		return nil, conn.Key
	}
	res.Body.Close()
	return names, conn.Key
}

// drains makes a log and/or trace drain from one Vercel project to Clearlook, signed with a fresh
// secret and carrying the write key. The secret and drain ids are kept only for drains Vercel
// accepted; otherwise the answer carries Vercel's own words and the page shows how to add it by hand.
func (a *API) drains(r *http.Request, token, team, cfg, vpid, vname, key string, pid int64, logs, traces bool) map[string]string {
	out := map[string]string{}
	// one secret per Clearlook site, so every Vercel project linked to it signs the same way
	var secret string
	a.DB.QueryRowContext(r.Context(), `SELECT drain_secret FROM vercel_links WHERE project_id = ? AND drain_secret <> '' LIMIT 1`, pid).Scan(&secret)
	if secret == "" {
		sec := make([]byte, 24)
		rand.Read(sec)
		secret = hex.EncodeToString(sec)
	}
	base := strings.TrimSuffix(a.BaseURL, "/")
	mk := func(kind string) (string, string) {
		body := map[string]any{"name": "Clearlook " + kind + " (" + clip(vname, 60) + ")", "projects": "some", "projectIds": []string{vpid}}
		if kind == "logs" {
			body["schemas"] = map[string]any{"log": map[string]string{"version": "v1"}}
			body["delivery"] = map[string]any{"type": "http", "endpoint": base + "/v1/logs", "encoding": "ndjson", "compression": "gzip",
				"headers": map[string]string{"Authorization": "Bearer " + key}, "secret": secret}
		} else {
			body["schemas"] = map[string]any{"trace": map[string]string{"version": "v1"}}
			body["delivery"] = map[string]any{"type": "otlphttp", "endpoint": base + "/v1/traces", "encoding": "proto",
				"headers": map[string]string{"Authorization": "Bearer " + key}, "secret": secret}
		}
		b, _ := json.Marshal(body)
		u := a.api() + "/v1/drains"
		if team != "" {
			u += "?teamId=" + url.QueryEscape(team)
		}
		req, _ := http.NewRequestWithContext(r.Context(), "POST", u, bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		res, err := a.client().Do(req)
		if err != nil {
			return "", "Vercel couldn't be reached: " + err.Error()
		}
		defer res.Body.Close()
		rb, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
		if res.StatusCode >= 300 {
			var e struct {
				Error struct{ Message string } `json:"error"`
			}
			json.Unmarshal(rb, &e)
			slog.Warn("vercel: drain refused", "kind", kind, "status", res.StatusCode, "body", clip(string(rb), 300))
			return "", fmt.Sprintf("Vercel refused it (%d): %s", res.StatusCode, orStr(e.Error.Message, clip(string(rb), 200)))
		}
		var d struct{ ID string }
		json.Unmarshal(rb, &d)
		return d.ID, ""
	}
	var logID, traceID string
	if logs {
		var msg string
		if logID, msg = mk("logs"); logID != "" {
			out["logs"] = "on"
		} else {
			out["logs"] = msg
		}
	}
	if traces {
		var msg string
		if traceID, msg = mk("traces"); traceID != "" {
			out["traces"] = "on"
		} else {
			out["traces"] = msg
		}
	}
	if logID != "" || traceID != "" {
		a.DB.ExecContext(r.Context(), `UPDATE vercel_links SET log_drain_id = CASE WHEN ? <> '' THEN ? ELSE log_drain_id END,
			trace_drain_id = CASE WHEN ? <> '' THEN ? ELSE trace_drain_id END, drain_secret = ? WHERE configuration_id = ? AND vercel_project_id = ?`,
			logID, logID, traceID, traceID, secret, cfg, vpid)
	}
	return out
}

/* ── the webhook ── */

// Verify checks Vercel's signature: hex HMAC-SHA1 of the raw body with the client secret.
func Verify(secret string, body []byte, sig string) bool {
	m := hmac.New(sha1.New, []byte(secret))
	m.Write(body)
	want := hex.EncodeToString(m.Sum(nil))
	return sig != "" && hmac.Equal([]byte(want), []byte(strings.ToLower(strings.TrimSpace(sig))))
}

type event struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	CreatedAt int64  `json:"createdAt"` // ms
	Payload   struct {
		Target     string `json:"target"`
		Deployment struct {
			ID   string            `json:"id"`
			URL  string            `json:"url"`
			Meta map[string]string `json:"meta"`
		} `json:"deployment"`
		Project struct {
			ID string `json:"id"`
		} `json:"project"`
		Links struct {
			Deployment string `json:"deployment"`
		} `json:"links"`
		Configuration struct {
			ID string `json:"id"`
		} `json:"configuration"`
	} `json:"payload"`
}

var deployStatus = map[string]string{
	"deployment.created": "building", "deployment.succeeded": "ready", "deployment.ready": "ready", "deployment.promoted": "ready",
	"deployment.error": "error", "deployment.canceled": "canceled", "deployment.rollback": "rolled_back",
}

func (a *API) webhook(w http.ResponseWriter, r *http.Request) {
	if !a.on() {
		send(w, 404, problem("not_available", "Not set up."))
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil || !Verify(a.ClientSecret, body, r.Header.Get("x-vercel-signature")) {
		send(w, 401, problem("bad_signature", "The signature doesn't match."))
		return
	}
	var ev event
	if json.Unmarshal(body, &ev) != nil || ev.ID == "" {
		send(w, 400, problem("invalid_body", "Not a Vercel event."))
		return
	}
	at := time.UnixMilli(ev.CreatedAt)
	if ev.CreatedAt == 0 || time.Since(at) > 5*time.Minute || time.Until(at) > time.Minute {
		send(w, 400, problem("stale", "The event is too old (or from the future)."))
		return
	}
	ctx := r.Context()
	a.DB.ExecContext(ctx, `DELETE FROM vercel_events WHERE received_at < ?`, time.Now().UTC().Add(-24*time.Hour).Format(time.RFC3339))
	if res, err := a.DB.ExecContext(ctx, `INSERT OR IGNORE INTO vercel_events (id, received_at) VALUES (?, ?)`, ev.ID, now()); err == nil {
		if n, _ := res.RowsAffected(); n == 0 {
			send(w, 200, map[string]any{"ok": true, "repeat": true})
			return
		}
	}
	switch {
	case ev.Type == "integration-configuration.removed":
		if id := ev.Payload.Configuration.ID; id != "" {
			a.DB.ExecContext(ctx, `UPDATE vercel_installations SET removed_at = ? WHERE configuration_id = ?`, now(), id)
			a.DB.ExecContext(ctx, `DELETE FROM vercel_links WHERE configuration_id = ?`, id)
		}
	case deployStatus[ev.Type] != "":
		// DISTINCT: a project linked by both integrations is one project
		rows, err := a.DB.QueryContext(ctx, `SELECT DISTINCT l.project_id FROM vercel_links l JOIN vercel_installations i ON i.configuration_id = l.configuration_id
			WHERE l.vercel_project_id = ? AND i.removed_at IS NULL`, ev.Payload.Project.ID)
		if err != nil {
			break
		}
		var pids []int64
		for rows.Next() {
			var p int64
			rows.Scan(&p)
			pids = append(pids, p)
		}
		rows.Close()
		d := ev.Payload.Deployment
		env := "preview"
		if ev.Payload.Target == "production" || ev.Type == "deployment.promoted" {
			env = "production"
		}
		link := ev.Payload.Links.Deployment
		if link == "" && d.URL != "" {
			link = "https://" + strings.TrimPrefix(d.URL, "https://")
		}
		sha := d.Meta["githubCommitSha"]
		if sha == "" {
			sha = d.Meta["gitlabCommitSha"]
		}
		version := ""
		if len(sha) >= 7 {
			version = sha[:7]
		} else {
			version = d.ID
		}
		for _, pid := range pids {
			_, err := releases.Record(ctx, a.DB, pid, releases.Input{Version: version, CommitSHA: sha, CommitMessage: d.Meta["githubCommitMessage"], Branch: d.Meta["githubCommitRef"],
				Author: d.Meta["githubCommitAuthorName"], Environment: env, Provider: "vercel", ProviderID: d.ID, URL: link, Status: deployStatus[ev.Type],
				ReadyAt: map[bool]string{true: at.UTC().Format(time.RFC3339), false: ""}[deployStatus[ev.Type] == "ready"]})
			if err != nil {
				slog.Warn("vercel: release not recorded", "project", pid, "err", err)
			}
		}
	}
	send(w, 200, map[string]any{"ok": true})
}

func orStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func clip(s string, n int) string {
	if len([]rune(s)) > n {
		return string([]rune(s)[:n])
	}
	return s
}

var _ = strconv.Itoa
