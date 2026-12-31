package links

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
)

/* ── the bio page editor's API ──────────────────────────
 *   GET    /api/projects/{id}/bio      viewer  the page (or null), its address and 7 days of views and taps
 *   PUT    /api/projects/{id}/bio      editor  save the whole page; each button's short link follows it
 *   DELETE /api/projects/{id}/bio      editor  the page and its buttons' links are gone at once
 *   GET    /api/projects/{id}/bio/qr   viewer  the page's QR code (?qr=1, so scans are told apart)
 * ───────────────────────────────────────────────────────── */

func (a *API) mountBio(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/bio"
	mux.HandleFunc("GET "+p, guard("viewer", a.getBio))
	mux.HandleFunc("PUT "+p, guard("editor", a.saveBio))
	mux.HandleFunc("DELETE "+p, guard("editor", a.removeBio))
	mux.HandleFunc("GET "+p+"/qr", guard("viewer", a.bioQR))
}

const maxBioButtons = 24

type bioInput struct {
	Handle      string      `json:"handle"`
	Domain      string      `json:"domain"`
	DisplayName string      `json:"display_name"`
	Bio         string      `json:"bio"`
	Buttons     []BioButton `json:"buttons"`
}

func (a *API) bioOut(r *http.Request, b *BioPage) map[string]any {
	out := map[string]any{"page": nil, "base": strings.TrimSuffix(a.S.BaseURL, "/") + "/@"}
	domains := []string{}
	if rows, _ := a.db().QueryContext(r.Context(), `SELECT hostname FROM link_domains WHERE project_id = ? AND state = 'live' ORDER BY hostname`, pid(r)); rows != nil {
		for rows.Next() {
			var h string
			rows.Scan(&h)
			domains = append(domains, h)
		}
		rows.Close()
	}
	out["domains"] = domains
	if b == nil {
		return out
	}
	out["page"] = b
	out["url"] = a.S.BioURL(b)
	out["stats"] = a.bioStats(r, b)
	return out
}

// bioStats: views of the page and taps on its buttons, last 7 days, people not bots
func (a *API) bioStats(r *http.Request, b *BioPage) map[string]any {
	st := map[string]any{"views": int64(0), "visitors": int64(0), "taps": int64(0), "buttons": map[string]int64{}, "referrers": []map[string]any{}}
	if a.Events == nil {
		return st
	}
	since := now().AddDate(0, 0, -7)
	if rows := a.q(r, `SELECT count(*) AS n, count(DISTINCT device_id) AS v FROM events WHERE project_id = ? AND event = '$pageview' AND NOT is_bot AND timestamp >= ? AND pathname = ?`,
		uint64(b.ProjectID), since, "/@"+b.Handle); len(rows) > 0 {
		st["views"], st["visitors"] = num(rows[0]["n"]), num(rows[0]["v"])
	}
	var ids []string
	byLink := map[string]string{}
	for _, x := range b.Buttons {
		if x.LinkID != "" {
			ids = append(ids, x.LinkID)
			byLink[x.LinkID] = x.ID
		}
	}
	if len(ids) > 0 {
		per := map[string]int64{}
		var total int64
		for _, row := range a.q(r, `SELECT `+linkIDExpr+` AS id, count(*) AS n FROM events WHERE project_id = ? AND event = '$link_click' AND NOT is_bot AND timestamp >= ? AND list_contains(?, `+linkIDExpr+`) GROUP BY 1`,
			uint64(b.ProjectID), since, ids) {
			n := num(row["n"])
			per[byLink[fmt.Sprint(row["id"])]] = n
			total += n
		}
		st["buttons"], st["taps"] = per, total
	}
	refs := []map[string]any{}
	for _, row := range a.q(r, `SELECT CASE WHEN referrer_domain = '' THEN '(direct)' ELSE referrer_domain END AS key, count(*) AS n FROM events
		WHERE project_id = ? AND event = '$pageview' AND NOT is_bot AND timestamp >= ? AND pathname = ? GROUP BY 1 ORDER BY n DESC LIMIT 5`, uint64(b.ProjectID), since, "/@"+b.Handle) {
		refs = append(refs, map[string]any{"key": row["key"], "n": num(row["n"])})
	}
	st["referrers"] = refs
	return st
}

func (a *API) getBio(w http.ResponseWriter, r *http.Request) {
	send(w, 200, a.bioOut(r, a.S.bioByProject(r.Context(), pid(r))))
}

type fieldErr struct{ field, msg string }

func (e *fieldErr) Error() string { return e.msg }

func (a *API) saveBio(w http.ResponseWriter, r *http.Request) {
	var in bioInput
	if err := json.NewDecoder(io.LimitReader(r.Body, 128<<10)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "The page could not be read."))
		return
	}
	b, err := a.S.SaveBio(r.Context(), pid(r), in)
	if err != nil {
		var fe *fieldErr
		if errors.As(err, &fe) {
			code := 400
			if fe.field == "handle" && strings.Contains(fe.msg, "taken") {
				code = 409
			}
			send(w, code, problem("invalid_bio", fe.msg, fe.field))
			return
		}
		send(w, 500, problem("internal", "The page could not be saved. Try again."))
		return
	}
	send(w, 200, a.bioOut(r, b))
}

// SaveBio checks and stores a project's whole bio page, and keeps one short link per button.
func (s *Service) SaveBio(ctx context.Context, pid int64, in bioInput) (*BioPage, error) {
	handle, err := CheckHandle(in.Handle)
	if err != nil {
		return nil, &fieldErr{"handle", err.Error()}
	}
	name := strings.TrimSpace(in.DisplayName)
	if len([]rune(name)) > 60 {
		return nil, &fieldErr{"display_name", "Keep the name under 60 characters."}
	}
	bio := strings.TrimSpace(in.Bio)
	if len([]rune(bio)) > 160 {
		return nil, &fieldErr{"bio", "Keep the bio under 160 characters."}
	}
	domain := strings.ToLower(strings.TrimSpace(in.Domain))
	if domain != "" {
		var p int64
		if s.db().QueryRowContext(ctx, `SELECT project_id FROM link_domains WHERE hostname = ? AND state = 'live'`, domain).Scan(&p) != nil || p != pid {
			return nil, &fieldErr{"domain", "That domain is not live on this project yet."}
		}
	}
	if len(in.Buttons) > maxBioButtons {
		return nil, &fieldErr{"buttons", fmt.Sprintf("A page holds up to %d buttons.", maxBioButtons)}
	}
	var taken int64
	if s.db().QueryRowContext(ctx, `SELECT project_id FROM bio_pages WHERE handle = ? AND project_id != ?`, handle, pid).Scan(&taken) == nil {
		return nil, &fieldErr{"handle", "That handle is taken. Pick another."}
	}
	old := s.bioByProject(ctx, pid)
	oldLinks := map[string]bool{}
	if old != nil {
		for _, x := range old.Buttons {
			if x.LinkID != "" {
				oldLinks[x.LinkID] = true
			}
		}
	}

	type planned struct {
		dest, channel string
	}
	seen := map[string]bool{}
	plans := make([]planned, len(in.Buttons))
	buttons := make([]BioButton, len(in.Buttons))
	for i, x := range in.Buttons {
		x.Kind = strings.TrimSpace(x.Kind)
		x.Label = strings.TrimSpace(x.Label)
		if len([]rune(x.Label)) > 60 {
			return nil, &fieldErr{fmt.Sprintf("buttons.%d.label", i), "Keep a button's words under 60 characters."}
		}
		if x.Kind == "link" && x.Label == "" {
			return nil, &fieldErr{fmt.Sprintf("buttons.%d.label", i), "Give the link a few words people will tap."}
		}
		dest, ch, err := s.buttonDestination(&x)
		if err != nil {
			return nil, &fieldErr{fmt.Sprintf("buttons.%d", i), err.Error()}
		}
		x.ID = strings.ToLower(x.ID)
		if !buttonIDRe.MatchString(x.ID) || seen[x.ID] {
			x.ID = randomSlug(6)
		}
		seen[x.ID] = true
		if !oldLinks[x.LinkID] {
			x.LinkID = "" // only this page's own links are reused
		}
		buttons[i], plans[i] = x, planned{dest, ch}
	}

	tx, err := s.db().BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	t := iso(now())
	kept := map[string]bool{}
	var scan [][2]string
	for i := range buttons {
		x := &buttons[i]
		tags := []string{"bio"}
		utm := map[string]string{"source": "bio", "medium": "social"}
		if plans[i].channel != "" {
			tags = append(tags, "contact:"+plans[i].channel)
			utm = map[string]string{}
		}
		tj, _ := json.Marshal(tags)
		uj, _ := json.Marshal(utm)
		slug := "@" + handle + "/" + x.ID
		title := "Bio: " + first(x.Label, defaultLabels[x.Kind])
		if x.LinkID != "" {
			if _, err := tx.ExecContext(ctx, `UPDATE links SET slug = ?, destination = ?, title = ?, tags = ?, utm = ?, campaign = ?, updated_at = ? WHERE id = ? AND project_id = ?`,
				slug, plans[i].dest, title, string(tj), string(uj), handle, t, x.LinkID, pid); err != nil {
				return nil, err
			}
		} else {
			x.LinkID = newID("lnk_")
			if _, err := tx.ExecContext(ctx, `INSERT INTO links (id, project_id, domain, slug, destination, title, tags, campaign, utm, redirect_type, passthrough, created_at, updated_at)
				VALUES (?, ?, '', ?, ?, ?, ?, ?, ?, 302, '[]', ?, ?)`, x.LinkID, pid, slug, plans[i].dest, title, string(tj), handle, string(uj), t, t); err != nil {
				return nil, err
			}
		}
		kept[x.LinkID] = true
		if plans[i].channel == "" {
			scan = append(scan, [2]string{x.LinkID, plans[i].dest})
		}
	}
	for id := range oldLinks {
		if !kept[id] {
			tx.ExecContext(ctx, `UPDATE links SET deleted_at = ? WHERE id = ? AND project_id = ?`, t, id, pid)
		}
	}
	bj, _ := json.Marshal(buttons)
	if _, err := tx.ExecContext(ctx, `INSERT INTO bio_pages (project_id, handle, domain, display_name, bio, buttons, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET handle = excluded.handle, domain = excluded.domain, display_name = excluded.display_name, bio = excluded.bio, buttons = excluded.buttons, updated_at = excluded.updated_at`,
		pid, handle, domain, name, bio, string(bj), t, t); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, &fieldErr{"handle", "That handle is taken. Pick another."}
		}
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	// cached answers for old and new button links go before the answer
	if old != nil {
		for _, x := range old.Buttons {
			s.forget("", "@"+old.Handle+"/"+x.ID)
		}
	}
	for _, x := range buttons {
		s.forget("", "@"+handle+"/"+x.ID)
	}
	for _, sc := range scan {
		go s.scanOne(context.Background(), sc[0], sc[1])
	}
	return s.bioByProject(ctx, pid), nil
}

func (a *API) removeBio(w http.ResponseWriter, r *http.Request) {
	b := a.S.bioByProject(r.Context(), pid(r))
	if b == nil {
		send(w, 404, problem("not_found", "This project has no bio page."))
		return
	}
	t := iso(now())
	for _, x := range b.Buttons {
		a.db().ExecContext(r.Context(), `UPDATE links SET deleted_at = ? WHERE id = ? AND project_id = ?`, t, x.LinkID, b.ProjectID)
		a.S.forget("", "@"+b.Handle+"/"+x.ID)
	}
	a.db().ExecContext(r.Context(), `DELETE FROM bio_pages WHERE project_id = ?`, b.ProjectID)
	send(w, 200, map[string]bool{"ok": true})
}

func (a *API) bioQR(w http.ResponseWriter, r *http.Request) {
	b := a.S.bioByProject(r.Context(), pid(r))
	if b == nil {
		send(w, 404, problem("not_found", "This project has no bio page."))
		return
	}
	q := r.URL.Query()
	size, _ := strconv.Atoi(q.Get("size"))
	o := QROptions{FG: "#000000", BG: "#ffffff", Shape: "square", Level: "Q", Size: size}
	content := a.S.BioURL(b) + "?qr=1"
	name := b.Handle + "-qr"
	w.Header().Set("Cache-Control", "private, max-age=60")
	if q.Get("format") == "png" {
		png, err := PNG(content, o)
		if err != nil {
			send(w, 500, problem("internal", "The code could not be drawn."))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		if q.Get("download") == "1" {
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.png"`, name))
		}
		w.Write(png)
		return
	}
	svg, err := SVG(content, o)
	if err != nil {
		send(w, 500, problem("internal", "The code could not be drawn."))
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	if q.Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.svg"`, name))
	}
	w.Write(svg)
}
