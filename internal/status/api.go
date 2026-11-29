package status

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/quota"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string, field ...string) map[string]any {
	m := map[string]any{"code": code, "message": msg}
	if len(field) > 0 {
		m["field"] = field[0]
	}
	return m
}

func pid(r *http.Request) int64 {
	v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return v
}

func readJSON(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(v)
}

// Mount adds the admin routes (PRD 27.12).
func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/status-pages"
	mux.HandleFunc("GET "+p, guard("viewer", s.list))
	mux.HandleFunc("POST "+p, guard("editor", s.create))
	mux.HandleFunc("GET "+p+"/{sp}", guard("viewer", s.page(s.detail)))
	mux.HandleFunc("PATCH "+p+"/{sp}", guard("editor", s.page(s.edit)))
	mux.HandleFunc("DELETE "+p+"/{sp}", guard("admin", s.page(s.remove)))
	mux.HandleFunc("POST "+p+"/{sp}/components", guard("editor", s.page(s.addComponent)))
	mux.HandleFunc("PATCH "+p+"/{sp}/components/{cid}", guard("editor", s.page(s.editComponent)))
	mux.HandleFunc("DELETE "+p+"/{sp}/components/{cid}", guard("editor", s.page(s.removeComponent)))
	mux.HandleFunc("POST "+p+"/{sp}/incidents", guard("editor", s.page(s.addIncident)))
	mux.HandleFunc("POST "+p+"/{sp}/incidents/{iid}/updates", guard("editor", s.page(s.addUpdate)))
	mux.HandleFunc("DELETE "+p+"/{sp}/incidents/{iid}", guard("editor", s.page(s.removeIncident)))
	mux.HandleFunc("GET "+p+"/{sp}/incidents/{iid}/evidence", guard("viewer", s.page(s.evidence)))
	mux.HandleFunc("POST "+p+"/{sp}/domains", guard("admin", s.page(s.addDomain)))
	mux.HandleFunc("POST "+p+"/{sp}/domains/{host}/check", guard("admin", s.page(s.checkDomain)))
	mux.HandleFunc("DELETE "+p+"/{sp}/domains/{host}", guard("admin", s.page(s.removeDomain)))
	mux.HandleFunc("GET "+p+"/{sp}/subscribers", guard("viewer", s.page(s.subscribers)))
}

// page checks the page belongs to the project in the path.
func (s *Service) page(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p int64
		if s.db().QueryRowContext(r.Context(), `SELECT project_id FROM status_pages WHERE id = ?`, r.PathValue("sp")).Scan(&p) != nil || p != pid(r) {
			send(w, 404, problem("not_found", "That status page does not exist."))
			return
		}
		h(w, r)
	}
}

func (s *Service) refresh(ctx context.Context, r *http.Request) {
	s.RenderPage(ctx, r.PathValue("sp"))
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db().QueryContext(r.Context(), `SELECT p.id, p.name, p.slug, p.visibility, p.created_at,
		(SELECT count(*) FROM status_subscribers x WHERE x.page_id = p.id AND x.confirmed_at IS NOT NULL AND x.disabled_at IS NULL),
		(SELECT count(*) FROM status_components c WHERE c.page_id = p.id),
		(SELECT hostname FROM status_page_domains d WHERE d.page_id = p.id AND d.state IN ('verified','active') LIMIT 1)
		FROM status_pages p WHERE p.project_id = ? ORDER BY p.created_at`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Status pages could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, name, slug, vis, created string
		var subs, comps int
		var host sql.NullString
		rows.Scan(&id, &name, &slug, &vis, &created, &subs, &comps, &host)
		overall := "unknown"
		s.mu.RLock()
		if f := s.bySlug[slug]; f != nil {
			var j struct{ Overall string }
			json.Unmarshal(f.Body["status.json"], &j)
			overall = j.Overall
		}
		s.mu.RUnlock()
		item := map[string]any{"id": id, "name": name, "slug": slug, "url": s.base(slug), "visibility": vis, "subscribers": subs, "components": comps, "overall": overall, "created_at": created}
		if host.Valid {
			item["domain"] = host.String
		}
		out = append(out, item)
	}
	send(w, 200, map[string]any{"pages": out})
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name       string `json:"name"`
		Components []struct {
			Name       string   `json:"name"`
			MonitorIDs []string `json:"monitor_ids"`
		} `json:"components"`
	}
	readJSON(r, &b)
	name := strings.TrimSpace(b.Name)
	if name == "" {
		send(w, 400, problem("invalid_page", "Give the page a name, like your site's name.", "name"))
		return
	}
	if ok, msg := quota.RoomInProject(r.Context(), s.db(), pid(r), "status_pages"); !ok {
		send(w, 403, problem("quota_reached", msg))
		return
	}
	id := newID("sp_")
	slug := s.freeSlug(r.Context(), name)
	if _, err := s.db().ExecContext(r.Context(), `INSERT INTO status_pages (id, project_id, slug, name, created_at, updated_at, published_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		id, pid(r), slug, name, iso(now()), iso(now()), iso(now())); err != nil {
		send(w, 500, problem("internal", "The page could not be saved."))
		return
	}
	for i, c := range b.Components {
		s.insertComponent(r.Context(), id, pid(r), c.Name, "", "", "any_down", c.MonitorIDs, i)
	}
	s.RenderPage(r.Context(), id)
	send(w, 201, map[string]any{"id": id, "slug": slug, "url": s.base(slug)})
}

func (s *Service) insertComponent(ctx context.Context, pageID string, projectID int64, name, group, desc, rule string, monitors []string, pos int) (string, error) {
	cid := newID("cmp_")
	if _, err := s.db().ExecContext(ctx, `INSERT INTO status_components (id, page_id, group_name, name, description, position, rule, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		cid, pageID, nullIf(group), name, nullIf(desc), pos, rule, iso(now())); err != nil {
		return "", err
	}
	for _, m := range monitors {
		// only this project's monitors can be bound
		s.db().ExecContext(ctx, `INSERT OR IGNORE INTO status_component_monitors (component_id, monitor_id) SELECT ?, id FROM monitors WHERE id = ? AND project_id = ?`, cid, m, projectID)
	}
	return cid, nil
}

func nullIf(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return strings.TrimSpace(s)
}

func (s *Service) detail(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	snap, err := load(ctx, s.db(), r.PathValue("sp"))
	if err != nil {
		send(w, 500, problem("internal", "The page could not be read."))
		return
	}
	pg := snap.Page
	comps := []map[string]any{}
	for _, c := range snap.Components {
		mons := c.Monitors
		if mons == nil {
			mons = []string{}
		}
		comps = append(comps, map[string]any{"id": c.ID, "name": c.Name, "description": c.Description, "group": c.Group, "rule": c.Rule, "status": c.Status,
			"manual": c.Manual, "monitor_ids": mons, "uptime_90d": c.Uptime90, "show_uptime": c.ShowUptime, "days": c.Days})
	}
	incidents := []map[string]any{}
	rows, _ := s.db().QueryContext(ctx, `SELECT id, title, impact, state, components, created_at, coalesce(resolved_at,''), coalesce(starts_at,''), coalesce(ends_at,'') FROM status_incidents WHERE page_id = ? ORDER BY CASE WHEN state IN ('resolved','completed') THEN 1 ELSE 0 END, created_at DESC LIMIT 30`, pg.ID)
	if rows != nil {
		for rows.Next() {
			var id, title, impact, state, cj, created, resolved, starts, ends string
			rows.Scan(&id, &title, &impact, &state, &cj, &created, &resolved, &starts, &ends)
			var ids []string
			json.Unmarshal([]byte(cj), &ids)
			incidents = append(incidents, map[string]any{"id": id, "title": title, "impact": impact, "state": state, "components": ids, "created_at": created, "resolved_at": resolved, "starts_at": starts, "ends_at": ends})
		}
		rows.Close()
	}
	for _, inc := range incidents {
		ups := []map[string]any{}
		ur, _ := s.db().QueryContext(ctx, `SELECT state, body, at FROM status_incident_updates WHERE incident_id = ? ORDER BY at DESC`, inc["id"])
		if ur != nil {
			for ur.Next() {
				var st, body, at string
				ur.Scan(&st, &body, &at)
				ups = append(ups, map[string]any{"state": st, "body": body, "at": at})
			}
			ur.Close()
		}
		inc["updates"] = ups
	}
	domains := []map[string]any{}
	dr, _ := s.db().QueryContext(ctx, `SELECT hostname, state, verify_method, verify_token, last_checked_at, error FROM status_page_domains WHERE page_id = ?`, pg.ID)
	if dr != nil {
		for dr.Next() {
			var h, st, m, tok string
			var checked, e sql.NullString
			dr.Scan(&h, &st, &m, &tok, &checked, &e)
			domains = append(domains, map[string]any{"hostname": h, "state": st, "method": m, "record": s.record(h, m, tok), "last_checked_at": checked.String, "error": e.String})
		}
		dr.Close()
		for _, d := range domains {
			var ts string
			var te sql.NullString
			if s.db().QueryRowContext(ctx, `SELECT state, error FROM tls_status WHERE hostname = ?`, d["hostname"]).Scan(&ts, &te) == nil {
				d["https"] = map[string]string{"state": ts, "message": te.String}
			}
		}
	}
	var subs int
	s.db().QueryRowContext(ctx, `SELECT count(*) FROM status_subscribers WHERE page_id = ? AND confirmed_at IS NOT NULL AND disabled_at IS NULL`, pg.ID).Scan(&subs)
	send(w, 200, map[string]any{
		"page": map[string]any{"id": pg.ID, "name": pg.Name, "slug": pg.Slug, "url": s.base(pg.Slug), "visibility": pg.Visibility, "has_password": pg.PasswordHash != "",
			"theme": pg.Theme, "custom_css": pg.CustomCSS, "show_powered_by": pg.PoweredBy, "auto_post_mode": pg.AutoPost},
		"overall": snap.Overall, "components": comps, "incidents": incidents, "domains": domains, "subscribers": subs, "email_ready": s.Mail.URL != "",
	})
}

var slugOK = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{1,40}$`)

func (s *Service) edit(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Name          *string `json:"name"`
		Slug          *string `json:"slug"`
		Theme         *Theme  `json:"theme"`
		Visibility    *string `json:"visibility"`
		Password      *string `json:"password"`
		CustomCSS     *string `json:"custom_css"`
		ShowPoweredBy *bool   `json:"show_powered_by"`
		AutoPostMode  *string `json:"auto_post_mode"`
	}
	if err := readJSON(r, &b); err != nil {
		send(w, 400, problem("invalid_body", "The form could not be read."))
		return
	}
	id, ctx := r.PathValue("sp"), r.Context()
	set := func(col string, v any) {
		s.db().ExecContext(ctx, `UPDATE status_pages SET `+col+` = ?, updated_at = ? WHERE id = ?`, v, iso(now()), id)
	}
	if b.Name != nil && strings.TrimSpace(*b.Name) != "" {
		set("name", strings.TrimSpace(*b.Name))
	}
	if b.Slug != nil {
		v := strings.ToLower(strings.TrimSpace(*b.Slug))
		if !slugOK.MatchString(v) {
			send(w, 400, problem("invalid_page", "Use 2 to 41 lower-case letters, numbers or dashes.", "slug"))
			return
		}
		var other string
		if s.db().QueryRowContext(ctx, `SELECT id FROM status_pages WHERE slug = ? AND id <> ?`, v, id).Scan(&other) == nil {
			send(w, 400, problem("invalid_page", "That address is taken. Try another.", "slug"))
			return
		}
		set("slug", v)
	}
	if b.Theme != nil {
		t := *b.Theme
		t.Colour = safeColour(t.Colour)
		if t.Mode != "light" && t.Mode != "dark" {
			t.Mode = "auto"
		}
		for _, u := range []*string{&t.LogoURL, &t.Website} {
			if *u != "" && !strings.HasPrefix(*u, "https://") {
				send(w, 400, problem("invalid_page", "Links and logos must start with https://.", "theme"))
				return
			}
		}
		if len(t.Footer) > 200 {
			t.Footer = t.Footer[:200]
		}
		j, _ := json.Marshal(t)
		set("theme", string(j))
	}
	if b.Visibility != nil {
		if *b.Visibility == "password" {
			var has sql.NullString
			s.db().QueryRowContext(ctx, `SELECT password_hash FROM status_pages WHERE id = ?`, id).Scan(&has)
			if !has.Valid && (b.Password == nil || *b.Password == "") {
				send(w, 400, problem("invalid_page", "Set a password for the page.", "password"))
				return
			}
			set("visibility", "password")
		} else {
			set("visibility", "public")
		}
	}
	if b.Password != nil && *b.Password != "" {
		if len(*b.Password) < 8 {
			send(w, 400, problem("invalid_page", "Use at least 8 characters.", "password"))
			return
		}
		set("password_hash", auth.HashPassword(*b.Password))
	}
	if b.CustomCSS != nil {
		if len(*b.CustomCSS) > 50<<10 {
			send(w, 400, problem("invalid_page", "Custom CSS can be 50 KB at most.", "custom_css"))
			return
		}
		// CSS cannot close the style element
		set("custom_css", strings.ReplaceAll(*b.CustomCSS, "</", "<\\/"))
	}
	if b.ShowPoweredBy != nil {
		set("show_powered_by", *b.ShowPoweredBy)
	}
	if b.AutoPostMode != nil && (*b.AutoPostMode == "colour_only" || *b.AutoPostMode == "draft" || *b.AutoPostMode == "publish") {
		set("auto_post_mode", *b.AutoPostMode)
	}
	s.refresh(ctx, r)
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("sp")
	s.db().ExecContext(r.Context(), `DELETE FROM status_pages WHERE id = ?`, id)
	s.drop(id)
	send(w, 200, map[string]bool{"ok": true})
}

type compInput struct {
	Name         *string   `json:"name"`
	Group        *string   `json:"group"`
	Description  *string   `json:"description"`
	Rule         *string   `json:"rule"`
	MonitorIDs   *[]string `json:"monitor_ids"`
	ManualStatus *string   `json:"manual_status"` // "" clears it
	ShowUptime   *bool     `json:"show_uptime"`
	Position     *int      `json:"position"`
}

func rule(v *string) string {
	if v != nil && (*v == "all_down" || *v == "majority") {
		return *v
	}
	return "any_down"
}

func (s *Service) addComponent(w http.ResponseWriter, r *http.Request) {
	var b compInput
	readJSON(r, &b)
	if b.Name == nil || strings.TrimSpace(*b.Name) == "" {
		send(w, 400, problem("invalid_component", "Name it the way your customers would, like Checkout or API.", "name"))
		return
	}
	var n int
	s.db().QueryRowContext(r.Context(), `SELECT count(*) FROM status_components WHERE page_id = ?`, r.PathValue("sp")).Scan(&n)
	var mons []string
	if b.MonitorIDs != nil {
		mons = *b.MonitorIDs
	}
	str := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	cid, err := s.insertComponent(r.Context(), r.PathValue("sp"), pid(r), strings.TrimSpace(*b.Name), str(b.Group), str(b.Description), rule(b.Rule), mons, n)
	if err != nil {
		send(w, 500, problem("internal", "The component could not be saved."))
		return
	}
	s.refresh(r.Context(), r)
	send(w, 201, map[string]string{"id": cid})
}

func (s *Service) editComponent(w http.ResponseWriter, r *http.Request) {
	ctx, cid := r.Context(), r.PathValue("cid")
	var owner string
	if s.db().QueryRowContext(ctx, `SELECT page_id FROM status_components WHERE id = ?`, cid).Scan(&owner) != nil || owner != r.PathValue("sp") {
		send(w, 404, problem("not_found", "That component does not exist."))
		return
	}
	var b compInput
	readJSON(r, &b)
	set := func(col string, v any) {
		s.db().ExecContext(ctx, `UPDATE status_components SET `+col+` = ? WHERE id = ?`, v, cid)
	}
	if b.Name != nil && strings.TrimSpace(*b.Name) != "" {
		set("name", strings.TrimSpace(*b.Name))
	}
	if b.Group != nil {
		set("group_name", nullIf(*b.Group))
	}
	if b.Description != nil {
		set("description", nullIf(*b.Description))
	}
	if b.Rule != nil {
		set("rule", rule(b.Rule))
	}
	if b.ShowUptime != nil {
		set("show_uptime", *b.ShowUptime)
	}
	if b.Position != nil {
		set("position", *b.Position)
	}
	if b.ManualStatus != nil {
		if _, ok := Words[*b.ManualStatus]; ok && *b.ManualStatus != "unknown" {
			set("manual_status", *b.ManualStatus)
		} else {
			set("manual_status", nil)
		}
	}
	if b.MonitorIDs != nil {
		s.db().ExecContext(ctx, `DELETE FROM status_component_monitors WHERE component_id = ?`, cid)
		for _, m := range *b.MonitorIDs {
			s.db().ExecContext(ctx, `INSERT OR IGNORE INTO status_component_monitors (component_id, monitor_id) SELECT ?, id FROM monitors WHERE id = ? AND project_id = ?`, cid, m, pid(r))
		}
	}
	s.refresh(ctx, r)
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) removeComponent(w http.ResponseWriter, r *http.Request) {
	s.db().ExecContext(r.Context(), `DELETE FROM status_components WHERE id = ? AND page_id = ?`, r.PathValue("cid"), r.PathValue("sp"))
	s.refresh(r.Context(), r)
	send(w, 200, map[string]bool{"ok": true})
}

/* ── incident posts ── */

var states = map[string]bool{"investigating": true, "identified": true, "monitoring": true, "resolved": true, "scheduled": true, "in_progress": true, "completed": true}

func (s *Service) addIncident(w http.ResponseWriter, r *http.Request) {
	var b struct {
		Title      string   `json:"title"`
		Impact     string   `json:"impact"`
		State      string   `json:"state"`
		Components []string `json:"components"`
		Body       string   `json:"body"`
		Notify     *bool    `json:"notify"`
		StartsAt   string   `json:"starts_at"`
		EndsAt     string   `json:"ends_at"`
	}
	readJSON(r, &b)
	if strings.TrimSpace(b.Title) == "" || strings.TrimSpace(b.Body) == "" {
		send(w, 400, problem("invalid_incident", "Add a title and a message.", "title"))
		return
	}
	if !states[b.State] {
		b.State = "investigating"
	}
	if b.Impact != "none" && b.Impact != "major" && b.Impact != "critical" && b.Impact != "maintenance" {
		b.Impact = "minor"
	}
	// planned maintenance (IN-4): a start and an end, shown on the page in advance
	if b.Impact == "maintenance" {
		st, e1 := time.Parse(time.RFC3339, b.StartsAt)
		en, e2 := time.Parse(time.RFC3339, b.EndsAt)
		if e1 != nil || e2 != nil || !en.After(st) {
			send(w, 400, problem("invalid_incident", "Pick when the maintenance starts and ends.", "starts_at"))
			return
		}
		b.StartsAt, b.EndsAt = iso(st), iso(en)
		b.State = "scheduled"
		if !st.After(now()) {
			b.State = "in_progress"
		}
	} else if b.State == "scheduled" || b.State == "in_progress" || b.State == "completed" {
		b.State = "investigating"
	}
	if b.Components == nil {
		b.Components = []string{}
	}
	comps, _ := json.Marshal(b.Components)
	id := newID("inc_")
	if _, err := s.db().ExecContext(r.Context(), `INSERT INTO status_incidents (id, page_id, title, impact, state, components, starts_at, ends_at, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, r.PathValue("sp"), strings.TrimSpace(b.Title), b.Impact, b.State, string(comps), nullIf(b.StartsAt), nullIf(b.EndsAt), iso(now())); err != nil {
		send(w, 500, problem("internal", "The post could not be saved."))
		return
	}
	u := Update{State: b.State, Body: strings.TrimSpace(b.Body), At: iso(now())}
	s.db().ExecContext(r.Context(), `INSERT INTO status_incident_updates (id, incident_id, state, body, at) VALUES (?, ?, ?, ?, ?)`, newID("upd_"), id, u.State, u.Body, u.At)
	s.refresh(r.Context(), r)
	if b.Notify == nil || *b.Notify {
		go s.tellSubscribers(r.PathValue("sp"), id, u, strings.TrimSpace(b.Title))
	}
	s.audit(r, "status.incident.posted", "incident", id, "impact", b.Impact, "state", b.State)
	send(w, 201, map[string]string{"id": id})
}

func (s *Service) addUpdate(w http.ResponseWriter, r *http.Request) {
	ctx, iid := r.Context(), r.PathValue("iid")
	var title, page, state string
	if s.db().QueryRowContext(ctx, `SELECT title, page_id, state FROM status_incidents WHERE id = ?`, iid).Scan(&title, &page, &state) != nil || page != r.PathValue("sp") {
		send(w, 404, problem("not_found", "That post does not exist."))
		return
	}
	var b struct {
		State  string `json:"state"`
		Body   string `json:"body"`
		Notify *bool  `json:"notify"`
		Impact string `json:"impact"` // optional: the severity changes as more is known
	}
	readJSON(r, &b)
	if !states[b.State] {
		send(w, 400, problem("invalid_incident", "Pick where things stand.", "state"))
		return
	}
	if strings.TrimSpace(b.Body) == "" {
		send(w, 400, problem("invalid_incident", "Write a short message for your customers.", "body"))
		return
	}
	u := Update{State: b.State, Body: strings.TrimSpace(b.Body), At: iso(now())}
	if state == "draft" {
		// publishing a draft: its first words are replaced by these
		s.db().ExecContext(ctx, `DELETE FROM status_incident_updates WHERE incident_id = ?`, iid)
	}
	s.db().ExecContext(ctx, `INSERT INTO status_incident_updates (id, incident_id, state, body, at) VALUES (?, ?, ?, ?, ?)`, newID("upd_"), iid, u.State, u.Body, u.At)
	resolved := any(nil)
	if b.State == "resolved" || b.State == "completed" {
		resolved = iso(now())
	}
	s.db().ExecContext(ctx, `UPDATE status_incidents SET state = ?, resolved_at = coalesce(resolved_at, ?) WHERE id = ?`, b.State, resolved, iid)
	if b.Impact == "none" || b.Impact == "minor" || b.Impact == "major" || b.Impact == "critical" {
		s.db().ExecContext(ctx, `UPDATE status_incidents SET impact = ? WHERE id = ? AND impact <> 'maintenance'`, b.Impact, iid)
	}
	s.refresh(ctx, r)
	if b.Notify == nil || *b.Notify {
		go s.tellSubscribers(page, iid, u, title)
	}
	action := "status.incident.updated"
	if state == "draft" {
		action = "status.incident.published" // a draft made from an outage, approved by a person
	}
	s.audit(r, action, "incident", iid, "state", b.State, "impact", b.Impact)
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) removeIncident(w http.ResponseWriter, r *http.Request) {
	s.db().ExecContext(r.Context(), `DELETE FROM status_incidents WHERE id = ? AND page_id = ?`, r.PathValue("iid"), r.PathValue("sp"))
	s.audit(r, "status.incident.removed", "incident", r.PathValue("iid"))
	s.refresh(r.Context(), r)
	send(w, 200, map[string]bool{"ok": true})
}

/* ── custom domains: one DNS record, verified by lookup (27.7) ── */

var hostRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func (s *Service) instanceHost() string {
	u := strings.TrimPrefix(strings.TrimPrefix(s.BaseURL, "https://"), "http://")
	h, _, err := net.SplitHostPort(strings.TrimSuffix(u, "/"))
	if err != nil {
		return strings.TrimSuffix(u, "/")
	}
	return h
}

func (s *Service) record(host, method, token string) map[string]string {
	if method == "txt" {
		return map[string]string{"type": "TXT", "name": "_platform-verify." + host, "value": token}
	}
	return map[string]string{"type": "CNAME", "name": host, "value": s.instanceHost()}
}

func (s *Service) addDomain(w http.ResponseWriter, r *http.Request) {
	var b struct{ Hostname string }
	readJSON(r, &b)
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(b.Hostname, "https://"), "http://"))), "/")
	if !hostRe.MatchString(h) {
		send(w, 400, problem("invalid_domain", "Type the address you want, like status.example.com.", "hostname"))
		return
	}
	// a subdomain points with a CNAME; a bare domain cannot, so it proves ownership with a TXT record
	method := "cname"
	if strings.Count(h, ".") == 1 {
		method = "txt"
	}
	tok, _ := token()
	if _, err := s.db().ExecContext(r.Context(), `INSERT INTO status_page_domains (hostname, page_id, state, verify_method, verify_token, created_at) VALUES (?, ?, 'pending', ?, ?, ?)`,
		h, r.PathValue("sp"), method, "platform-verify="+tok[:22], iso(now())); err != nil {
		send(w, 400, problem("invalid_domain", "That address is already used by a status page.", "hostname"))
		return
	}
	send(w, 201, map[string]any{"hostname": h, "record": s.record(h, method, "platform-verify="+tok[:22])})
}

func (s *Service) checkDomain(w http.ResponseWriter, r *http.Request) {
	h := r.PathValue("host")
	var method, tok string
	if s.db().QueryRowContext(r.Context(), `SELECT verify_method, verify_token FROM status_page_domains WHERE hostname = ? AND page_id = ?`, h, r.PathValue("sp")).Scan(&method, &tok) != nil {
		send(w, 404, problem("not_found", "That address is not on this page."))
		return
	}
	ok, why := s.verify(r.Context(), h, method, tok)
	state := "pending"
	if ok {
		state = "verified"
	}
	s.db().ExecContext(r.Context(), `UPDATE status_page_domains SET state = ?, last_checked_at = ?, error = ? WHERE hostname = ?`, state, iso(now()), nullIf(why), h)
	if ok {
		s.refresh(r.Context(), r)
	}
	send(w, 200, map[string]any{"verified": ok, "message": why})
}

func (s *Service) verify(ctx context.Context, host, method, token string) (bool, string) {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var res net.Resolver
	if method == "txt" {
		txts, err := res.LookupTXT(ctx, "_platform-verify."+host)
		if err != nil {
			return false, "Waiting for your DNS change. It can take a few minutes, sometimes an hour."
		}
		for _, t := range txts {
			if strings.TrimSpace(t) == token {
				return true, ""
			}
		}
		return false, "We found a TXT record, but not ours. Check the value."
	}
	cname, err := res.LookupCNAME(ctx, host)
	if err != nil {
		var dnsErr *net.DNSError
		if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
			return false, "Waiting for your DNS change. It can take a few minutes, sometimes an hour."
		}
		return false, "We could not look it up. Try again in a minute."
	}
	if strings.TrimSuffix(strings.ToLower(cname), ".") == strings.ToLower(s.instanceHost()) {
		return true, ""
	}
	return false, "It points to " + strings.TrimSuffix(cname, ".") + ", not to " + s.instanceHost() + "."
}

func (s *Service) removeDomain(w http.ResponseWriter, r *http.Request) {
	s.db().ExecContext(r.Context(), `DELETE FROM status_page_domains WHERE hostname = ? AND page_id = ?`, r.PathValue("host"), r.PathValue("sp"))
	s.refresh(r.Context(), r)
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) subscribers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db().QueryContext(r.Context(), `SELECT kind, address, confirmed_at, disabled_at, created_at FROM status_subscribers WHERE page_id = ? ORDER BY created_at DESC LIMIT 500`, r.PathValue("sp"))
	if err != nil {
		send(w, 500, problem("internal", "Subscribers could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var kind, addr, created string
		var conf, dis sql.NullString
		rows.Scan(&kind, &addr, &conf, &dis, &created)
		state := "waiting for confirmation"
		if dis.Valid {
			state = "unsubscribed"
		} else if conf.Valid {
			state = "subscribed"
		}
		out = append(out, map[string]any{"kind": kind, "address": addr, "state": state, "created_at": created})
	}
	send(w, 200, map[string]any{"subscribers": out})
}

// audit records who changed a status page and how (IN-1), in the tamper-evident audit log
func (s *Service) audit(r *http.Request, action string, kv ...any) {
	var uid int64
	if s.UserID != nil {
		uid = s.UserID(r)
	}
	slog.Info("audit", append([]any{"action", action, "user_id", uid, "page", r.PathValue("sp")}, kv...)...)
}

// evidence: GET …/incidents/{iid}/evidence, the private side of an incident (IN-5): what was
// released just before, which errors fired, how many visitors were on the site and how many hit
// an error, all inside the incident's own window. Never shown on the public page.
func (s *Service) evidence(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var created, resolved, starts, ends sql.NullString
	if s.db().QueryRowContext(ctx, `SELECT created_at, resolved_at, starts_at, ends_at FROM status_incidents WHERE id = ? AND page_id = ?`, r.PathValue("iid"), r.PathValue("sp")).
		Scan(&created, &resolved, &starts, &ends) != nil {
		send(w, 404, problem("not_found", "That post does not exist."))
		return
	}
	from, to := parse(created.String), now()
	if resolved.Valid {
		to = parse(resolved.String)
	}
	if starts.Valid {
		from = parse(starts.String)
		if ends.Valid && parse(ends.String).Before(to) {
			to = parse(ends.String)
		}
	}
	if s.Evidence == nil || !to.After(from) {
		send(w, 200, map[string]any{"from": iso(from), "to": iso(to)})
		return
	}
	pid, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	ev, err := s.Evidence(ctx, pid, from, to)
	if err != nil {
		send(w, 500, problem("internal", "The evidence could not be read."))
		return
	}
	send(w, 200, ev)
}
