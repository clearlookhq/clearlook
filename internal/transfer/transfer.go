// Package transfer moves a site (a project) to another organisation with all its data (Databuddy
// PRD DD-9): for agencies handing a site to a client, or a team moving between accounts.
//
//	start    an owner or admin of the site's organisation makes a link (7 days, once), after typing
//	         the site's name; if they also run the receiving organisation it can move at once
//	accept   an owner or admin of the receiving organisation opens the link and picks it
//	moves    every event, recording, chart, key and setting: the project keeps its id, so write
//	         keys, the script, links and webhooks keep working
//	stays    people: the old organisation's members lose access unless they're in the new one;
//	         its organisation-wide keys and AI connections stop reaching the site; the old
//	         organisation's Vercel link is removed (Vercel installs belong to an organisation)
package transfer

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	DB      *sql.DB
	BaseURL string
	UserID  func(*http.Request) int64
	// Admin: an instance admin may run any organisation
	Admin func(*http.Request) bool
	Now   func() time.Time
}

func (a *API) now() time.Time {
	if a.Now != nil {
		return a.Now()
	}
	return time.Now()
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
func pid(r *http.Request) int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }
func hash(tok string) string    { h := sha256.Sum256([]byte(tok)); return hex.EncodeToString(h[:]) }

func (a *API) Mount(mux *http.ServeMux, guard Guard, person func(http.HandlerFunc) http.HandlerFunc) {
	p := "/api/projects/{id}/transfer"
	mux.HandleFunc("GET "+p, guard("admin", a.status))
	mux.HandleFunc("POST "+p, guard("admin", a.start))
	mux.HandleFunc("DELETE "+p, guard("admin", a.cancel))
	mux.HandleFunc("GET /api/transfers/{token}", person(a.look))
	mux.HandleFunc("POST /api/transfers/{token}/accept", person(a.accept))
}

type org struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// runs: the organisations a person is an owner or admin of
func (a *API) runs(ctx context.Context, r *http.Request) []org {
	q := `SELECT o.id, o.name FROM memberships m JOIN roles ro ON ro.id = m.role_id JOIN organisations o ON o.id = m.organisation_id
		WHERE m.user_id = ? AND ro.name IN ('owner', 'admin') ORDER BY o.name`
	args := []any{a.UserID(r)}
	if a.Admin != nil && a.Admin(r) {
		q, args = `SELECT id, name FROM organisations ORDER BY name`, nil
	}
	rows, err := a.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []org{}
	for rows.Next() {
		var o org
		rows.Scan(&o.ID, &o.Name)
		out = append(out, o)
	}
	return out
}

func runsOrg(list []org, id int64) bool {
	for _, o := range list {
		if o.ID == id {
			return true
		}
	}
	return false
}

type site struct {
	ID      int64
	Name    string
	Org     int64
	OrgName string
}

func (a *API) site(ctx context.Context, id int64) (site, error) {
	var s site
	err := a.DB.QueryRowContext(ctx, `SELECT p.id, p.name, p.organisation_id, o.name FROM projects p JOIN organisations o ON o.id = p.organisation_id WHERE p.id = ?`, id).
		Scan(&s.ID, &s.Name, &s.Org, &s.OrgName)
	return s, err
}

// Summary is what moves and what doesn't, for the confirmation
type Summary struct {
	LoseAccess int `json:"lose_access"` // people of the old organisation who won't see it
	Channels   int `json:"alert_channels"`
	Shares     int `json:"shared_links"`
	Monitors   int `json:"monitors"`
	Revenue    int `json:"payment_connections"`
	Vercel     int `json:"vercel_links"`
}

func (a *API) summary(ctx context.Context, s site, to int64) Summary {
	var m Summary
	c := func(dst *int, q string, args ...any) { a.DB.QueryRowContext(ctx, q, args...).Scan(dst) }
	c(&m.LoseAccess, `SELECT count(*) FROM memberships WHERE organisation_id = ? AND user_id NOT IN (SELECT user_id FROM memberships WHERE organisation_id = ?)`, s.Org, to)
	c(&m.Channels, `SELECT count(*) FROM notify_channels WHERE project_id = ?`, s.ID)
	c(&m.Shares, `SELECT count(*) FROM web_shares WHERE project_id = ? AND revoked_at IS NULL`, s.ID)
	c(&m.Monitors, `SELECT count(*) FROM monitors WHERE project_id = ?`, s.ID)
	c(&m.Revenue, `SELECT count(*) FROM revenue_connections WHERE project_id = ?`, s.ID)
	c(&m.Vercel, `SELECT count(*) FROM vercel_links WHERE project_id = ?`, s.ID)
	return m
}

// orgAdmin: owners and admins of the site's own organisation start a move (a project admin given
// the role on this one project can't give the site away)
func (a *API) orgAdmin(r *http.Request, s site) bool {
	return runsOrg(a.runs(r.Context(), r), s.Org)
}

func (a *API) status(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s, err := a.site(ctx, pid(r))
	if err != nil {
		send(w, 404, problem("not_found", "That project does not exist."))
		return
	}
	others := []org{}
	for _, o := range a.runs(ctx, r) {
		if o.ID != s.Org {
			others = append(others, o)
		}
	}
	out := map[string]any{"can_move": a.orgAdmin(r, s), "organisation": s.OrgName, "your_organisations": others, "summary": a.summary(ctx, s, 0)}
	var exp string
	if a.DB.QueryRowContext(ctx, `SELECT expires_at FROM project_transfers WHERE project_id = ? AND accepted_at IS NULL AND cancelled_at IS NULL AND expires_at > ?`,
		s.ID, a.now().UTC().Format(time.RFC3339)).Scan(&exp) == nil {
		out["pending"] = map[string]any{"expires_at": exp}
	}
	send(w, 200, out)
}

func (a *API) start(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	s, err := a.site(ctx, pid(r))
	if err != nil {
		send(w, 404, problem("not_found", "That project does not exist."))
		return
	}
	if !a.orgAdmin(r, s) {
		send(w, 403, problem("forbidden", "Only an owner or admin of "+s.OrgName+" can move this site."))
		return
	}
	var in struct {
		Confirm string `json:"confirm"`
		To      int64  `json:"to"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
	if !strings.EqualFold(strings.TrimSpace(in.Confirm), strings.TrimSpace(s.Name)) {
		send(w, 400, map[string]string{"code": "confirm", "field": "confirm", "message": "Type the site's name, " + s.Name + ", to confirm."})
		return
	}
	// straight to an organisation this person also runs
	if in.To != 0 {
		if in.To == s.Org || !runsOrg(a.runs(ctx, r), in.To) {
			send(w, 403, map[string]string{"code": "forbidden", "field": "to", "message": "You can only move it straight to an organisation you own or run. Make a link for anyone else."})
			return
		}
		if err := Move(ctx, a.DB, s.ID, s.Org, in.To); err != nil {
			send(w, 500, problem("internal", "The site could not be moved. Nothing changed."))
			return
		}
		a.DB.ExecContext(ctx, `UPDATE project_transfers SET cancelled_at = ? WHERE project_id = ? AND accepted_at IS NULL AND cancelled_at IS NULL`, a.now().UTC().Format(time.RFC3339), s.ID)
		slog.Info("audit", "action", "project_transferred", "project_id", s.ID, "from_org", s.Org, "to_org", in.To, "user_id", a.UserID(r), "via", "direct")
		send(w, 200, map[string]any{"moved": true, "to": in.To})
		return
	}
	b := make([]byte, 24)
	rand.Read(b)
	tok := "tr_" + base64.RawURLEncoding.EncodeToString(b)
	idb := make([]byte, 8)
	rand.Read(idb)
	now := a.now().UTC()
	tx, err := a.DB.BeginTx(ctx, nil)
	if err != nil {
		send(w, 500, problem("internal", "The link could not be made."))
		return
	}
	defer tx.Rollback()
	tx.ExecContext(ctx, `UPDATE project_transfers SET cancelled_at = ? WHERE project_id = ? AND accepted_at IS NULL AND cancelled_at IS NULL`, now.Format(time.RFC3339), s.ID)
	if _, err := tx.ExecContext(ctx, `INSERT INTO project_transfers (id, project_id, token_hash, from_org, created_by, created_at, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"trf_"+hex.EncodeToString(idb), s.ID, hash(tok), s.Org, a.UserID(r), now.Format(time.RFC3339), now.Add(7*24*time.Hour).Format(time.RFC3339)); err != nil || tx.Commit() != nil {
		send(w, 500, problem("internal", "The link could not be made."))
		return
	}
	slog.Info("audit", "action", "project_transfer_link", "project_id", s.ID, "user_id", a.UserID(r))
	send(w, 200, map[string]any{"url": strings.TrimSuffix(a.BaseURL, "/") + "/transfer/" + tok, "expires_at": now.Add(7 * 24 * time.Hour).Format(time.RFC3339)})
}

func (a *API) cancel(w http.ResponseWriter, r *http.Request) {
	s, err := a.site(r.Context(), pid(r))
	if err != nil || !a.orgAdmin(r, s) {
		send(w, 403, problem("forbidden", "Only an owner or admin of the site's organisation can do this."))
		return
	}
	a.DB.ExecContext(r.Context(), `UPDATE project_transfers SET cancelled_at = ? WHERE project_id = ? AND accepted_at IS NULL AND cancelled_at IS NULL`, a.now().UTC().Format(time.RFC3339), s.ID)
	send(w, 200, map[string]any{"ok": true})
}

type pending struct {
	id      string
	project int64
	from    int64
}

func (a *API) open(ctx context.Context, tok string) (pending, error) {
	var p pending
	err := a.DB.QueryRowContext(ctx, `SELECT id, project_id, from_org FROM project_transfers WHERE token_hash = ? AND accepted_at IS NULL AND cancelled_at IS NULL AND expires_at > ?`,
		hash(tok), a.now().UTC().Format(time.RFC3339)).Scan(&p.id, &p.project, &p.from)
	return p, err
}

// look: what the link moves, for the person who may accept it
func (a *API) look(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := a.open(ctx, r.PathValue("token"))
	if err != nil {
		send(w, 404, problem("not_found", "This link was used, turned off or ran out. Ask for a new one."))
		return
	}
	s, err := a.site(ctx, p.project)
	if err != nil || s.Org != p.from {
		send(w, 404, problem("not_found", "This link was used, turned off or ran out. Ask for a new one."))
		return
	}
	yours := []org{}
	for _, o := range a.runs(ctx, r) {
		if o.ID != s.Org {
			yours = append(yours, o)
		}
	}
	send(w, 200, map[string]any{"site": s.Name, "from": s.OrgName, "your_organisations": yours, "summary": a.summary(ctx, s, 0)})
}

func (a *API) accept(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var in struct {
		To int64 `json:"to"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&in)
	p, err := a.open(ctx, r.PathValue("token"))
	if err != nil {
		send(w, 404, problem("not_found", "This link was used, turned off or ran out. Ask for a new one."))
		return
	}
	s, err := a.site(ctx, p.project)
	if err != nil || s.Org != p.from {
		send(w, 404, problem("not_found", "This link was used, turned off or ran out. Ask for a new one."))
		return
	}
	if in.To == 0 || in.To == s.Org || !runsOrg(a.runs(ctx, r), in.To) {
		send(w, 403, map[string]string{"code": "forbidden", "field": "to", "message": "Pick an organisation you own or run."})
		return
	}
	// claim the link first, so it moves the site once
	now := a.now().UTC().Format(time.RFC3339)
	res, err := a.DB.ExecContext(ctx, `UPDATE project_transfers SET accepted_at = ?, accepted_by = ?, to_org = ? WHERE id = ? AND accepted_at IS NULL AND cancelled_at IS NULL`, now, a.UserID(r), in.To, p.id)
	if n, _ := res.RowsAffected(); err != nil || n != 1 {
		send(w, 409, problem("used", "This link was just used."))
		return
	}
	if err := Move(ctx, a.DB, s.ID, s.Org, in.To); err != nil {
		a.DB.ExecContext(ctx, `UPDATE project_transfers SET accepted_at = NULL, accepted_by = NULL, to_org = NULL WHERE id = ?`, p.id)
		send(w, 500, problem("internal", "The site could not be moved. Nothing changed; try again."))
		return
	}
	slog.Info("audit", "action", "project_transferred", "project_id", s.ID, "from_org", s.Org, "to_org", in.To, "user_id", a.UserID(r), "via", "link")
	send(w, 200, map[string]any{"moved": true, "project_id": s.ID})
}

func stripID(raw string, id int64) (string, bool) {
	var ids []int64
	if json.Unmarshal([]byte(raw), &ids) != nil {
		return raw, false
	}
	out := ids[:0]
	changed := false
	for _, x := range ids {
		if x == id {
			changed = true
			continue
		}
		out = append(out, x)
	}
	if !changed {
		return raw, false
	}
	b, _ := json.Marshal(out)
	return string(b), true
}

// Move gives a project to another organisation in one transaction. Data stays where it is (it's
// keyed by the project); access follows the organisation.
func Move(ctx context.Context, db *sql.DB, project, from, to int64) error {
	if from == to {
		return errors.New("same organisation")
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, `UPDATE projects SET organisation_id = ? WHERE id = ? AND organisation_id = ?`, to, project, from)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n != 1 {
		return fmt.Errorf("the project is no longer in organisation %d", from)
	}
	// project roles of people who aren't in the new organisation
	if _, err := tx.ExecContext(ctx, `DELETE FROM project_roles WHERE project_id = ? AND user_id NOT IN (SELECT user_id FROM memberships WHERE organisation_id = ?)`, project, to); err != nil {
		return err
	}
	// the old organisation's keys and AI connections stop naming the project
	strip := func(table, where string, args ...any) error {
		rows, err := tx.QueryContext(ctx, `SELECT rowid, project_ids FROM `+table+` WHERE project_ids IS NOT NULL AND `+where, args...)
		if err != nil {
			return err
		}
		type fix struct {
			id  int64
			ids string
		}
		var fixes []fix
		for rows.Next() {
			var f fix
			var raw string
			rows.Scan(&f.id, &raw)
			if s, ok := stripID(raw, project); ok {
				f.ids = s
				fixes = append(fixes, f)
			}
		}
		rows.Close()
		for _, f := range fixes {
			if _, err := tx.ExecContext(ctx, `UPDATE `+table+` SET project_ids = ? WHERE rowid = ?`, f.ids, f.id); err != nil {
				return err
			}
		}
		return nil
	}
	if err := strip("api_keys", "project_id IS NULL AND (organisation_id = ? OR (organisation_id IS NULL AND created_by NOT IN (SELECT user_id FROM memberships WHERE organisation_id = ?)))", from, to); err != nil {
		return err
	}
	if err := strip("mcp_connections", "user_id NOT IN (SELECT user_id FROM memberships WHERE organisation_id = ?)", to); err != nil {
		return err
	}
	tx.ExecContext(ctx, `UPDATE mcp_connections SET default_project = NULL WHERE default_project = ? AND user_id NOT IN (SELECT user_id FROM memberships WHERE organisation_id = ?)`, project, to)
	// a Vercel install belongs to the old organisation's Vercel account
	if _, err := tx.ExecContext(ctx, `DELETE FROM vercel_links WHERE project_id = ?`, project); err != nil {
		return err
	}
	// emails go to the new organisation's people only
	tx.ExecContext(ctx, `DELETE FROM checkup_prefs WHERE project_id = ? AND user_id NOT IN (SELECT user_id FROM memberships WHERE organisation_id = ?)`, project, to)
	return tx.Commit()
}
