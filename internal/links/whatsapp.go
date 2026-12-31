package links

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

/* ─────────────────────────────────────────────────────────
 * WHATSAPP SOURCE CODES (see who visits, phase 3, feature 5)
 *   setup    one number and one message per project
 *   codes    a short link per place it is posted (Instagram bio,
 *            flyer …). It opens wa.me with the message and
 *            "(ref IG1)", so the chat itself says where it came from
 *   chats    the owner marks a chat answered against its code
 *   sales    go to revenue as manual sales with the link's campaign
 *            (whatsapp-ig1), so money follows the code there too
 *
 *   GET    /api/projects/{id}/whatsapp                  viewer
 *   PUT    /api/projects/{id}/whatsapp                  editor  number + message; every code's link follows
 *   POST   /api/projects/{id}/whatsapp/codes            editor  {place, source, prefix}
 *   DELETE /api/projects/{id}/whatsapp/codes/{lid}      editor
 *   POST   /api/projects/{id}/whatsapp/codes/{lid}/chats        editor  one chat answered
 *   DELETE /api/projects/{id}/whatsapp/codes/{lid}/chats/last   editor  undo the last one
 *
 * The links carry the tag contact:whatsapp, so a tap is a $link_click and a $contact with the
 * code's source; the number is only ever in the link's destination, never in events.
 * ───────────────────────────────────────────────────────── */

const (
	maxWhatsAppCodes = 60
	waWindowDays     = 30
)

var prefixRe = regexp.MustCompile(`^[A-Z]{1,3}$`)

type waSetup struct {
	Number  string `json:"number"`
	Message string `json:"message"`
}

func (a *API) mountWhatsApp(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/whatsapp"
	mux.HandleFunc("GET "+p, guard("viewer", a.getWhatsApp))
	mux.HandleFunc("PUT "+p, guard("editor", a.saveWhatsApp))
	mux.HandleFunc("POST "+p+"/codes", guard("editor", a.addCode))
	mux.HandleFunc("DELETE "+p+"/codes/{lid}", guard("editor", a.removeCode))
	mux.HandleFunc("POST "+p+"/codes/{lid}/chats", guard("editor", a.addChat))
	mux.HandleFunc("DELETE "+p+"/codes/{lid}/chats/last", guard("editor", a.undoChat))
}

func (s *Service) waSetup(ctx context.Context, pid int64) *waSetup {
	var w waSetup
	if s.db().QueryRowContext(ctx, `SELECT number, message FROM whatsapp_setup WHERE project_id = ?`, pid).Scan(&w.Number, &w.Message) != nil {
		return nil
	}
	return &w
}

// waURL: wa.me with the message and the code at its end, so the chat itself names the post
func waURL(number, message, code string) string {
	text := strings.TrimSpace(strings.TrimSpace(message) + " (ref " + code + ")")
	return "https://wa.me/" + number + "?text=" + url.QueryEscape(text)
}

func (a *API) getWhatsApp(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := map[string]any{"setup": nil, "codes": []any{}, "days": waWindowDays}
	if st := a.S.waSetup(ctx, pid(r)); st != nil {
		st.Number = "+" + st.Number
		out["setup"] = st
	}
	rows, err := a.db().QueryContext(ctx, `SELECT c.link_id, c.code, c.place, c.source, c.created_at, l.domain, l.slug, l.campaign FROM whatsapp_codes c
		JOIN links l ON l.id = c.link_id WHERE c.project_id = ? AND l.deleted_at IS NULL ORDER BY c.created_at`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "The codes could not be read."))
		return
	}
	var codes []map[string]any
	idx := map[string]map[string]any{}
	var ids []string
	for rows.Next() {
		var id, code, place, source, created, domain, slug, campaign string
		if rows.Scan(&id, &code, &place, &source, &created, &domain, &slug, &campaign) != nil {
			continue
		}
		m := map[string]any{"link_id": id, "code": code, "place": place, "source": source, "campaign": campaign, "created_at": created,
			"short_url": a.short(&Link{Domain: domain, Slug: slug}), "clicks": int64(0), "chats": int64(0)}
		codes = append(codes, m)
		idx[id] = m
		ids = append(ids, id)
	}
	rows.Close()
	since := now().AddDate(0, 0, -waWindowDays)
	if cr, err := a.db().QueryContext(ctx, `SELECT link_id, count(*) FROM whatsapp_chats WHERE project_id = ? AND at >= ? GROUP BY link_id`, pid(r), iso(since)); err == nil {
		for cr.Next() {
			var id string
			var n int64
			cr.Scan(&id, &n)
			if m := idx[id]; m != nil {
				m["chats"] = n
			}
		}
		cr.Close()
	}
	if len(ids) > 0 && a.Events != nil {
		for _, row := range a.q(r, `SELECT `+linkIDExpr+` AS id, count(*) AS n FROM events WHERE project_id = ? AND event = '$link_click' AND NOT is_bot AND timestamp >= ? AND list_contains(?, `+linkIDExpr+`) GROUP BY 1`,
			uint64(pid(r)), since, ids) {
			if m := idx[fmt.Sprint(row["id"])]; m != nil {
				m["clicks"] = num(row["n"])
			}
		}
	}
	if codes != nil {
		out["codes"] = codes
	}
	send(w, 200, out)
}

func (a *API) saveWhatsApp(w http.ResponseWriter, r *http.Request) {
	var in waSetup
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&in) != nil {
		send(w, 400, problem("invalid_body", "The number could not be read."))
		return
	}
	d, ok := digits(in.Number)
	if !ok {
		send(w, 400, problem("invalid_whatsapp", "Type the full number with its country code, like +234 801 234 5678.", "number"))
		return
	}
	msg := strings.TrimSpace(in.Message)
	if len([]rune(msg)) > 400 {
		send(w, 400, problem("invalid_whatsapp", "Keep the message under 400 characters.", "message"))
		return
	}
	ctx := r.Context()
	tx, err := a.db().BeginTx(ctx, nil)
	if err != nil {
		send(w, 500, problem("internal", "The number could not be saved."))
		return
	}
	defer tx.Rollback()
	t := iso(now())
	if _, err := tx.ExecContext(ctx, `INSERT INTO whatsapp_setup (project_id, number, message, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET number = excluded.number, message = excluded.message, updated_at = excluded.updated_at`, pid(r), d, msg, t); err != nil {
		send(w, 500, problem("internal", "The number could not be saved."))
		return
	}
	// every code's link opens the new number and message from the next tap
	type re struct{ id, code, domain, slug string }
	var all []re
	rows, err := tx.QueryContext(ctx, `SELECT c.link_id, c.code, l.domain, l.slug FROM whatsapp_codes c JOIN links l ON l.id = c.link_id WHERE c.project_id = ?`, pid(r))
	if err == nil {
		for rows.Next() {
			var x re
			rows.Scan(&x.id, &x.code, &x.domain, &x.slug)
			all = append(all, x)
		}
		rows.Close()
	}
	for _, x := range all {
		if _, err := tx.ExecContext(ctx, `UPDATE links SET destination = ?, updated_at = ? WHERE id = ? AND project_id = ?`, waURL(d, msg, x.code), t, x.id, pid(r)); err != nil {
			send(w, 500, problem("internal", "The number could not be saved."))
			return
		}
	}
	if err := tx.Commit(); err != nil {
		send(w, 500, problem("internal", "The number could not be saved."))
		return
	}
	for _, x := range all {
		a.S.forget(x.domain, x.slug)
	}
	a.getWhatsApp(w, r)
}

func (a *API) addCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Place  string `json:"place"`
		Source string `json:"source"`
		Prefix string `json:"prefix"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in) != nil {
		send(w, 400, problem("invalid_body", "The place could not be read."))
		return
	}
	ctx := r.Context()
	st := a.S.waSetup(ctx, pid(r))
	if st == nil {
		send(w, 409, problem("no_number", "Save your WhatsApp number first."))
		return
	}
	place := strings.TrimSpace(in.Place)
	if place == "" || len([]rune(place)) > 40 {
		send(w, 400, problem("invalid_place", "Name the place in a few words, like Instagram bio.", "place"))
		return
	}
	source := strings.TrimSpace(in.Source)
	if source == "" {
		source = place
	}
	if len([]rune(source)) > 40 {
		source = string([]rune(source)[:40])
	}
	prefix := strings.ToUpper(strings.TrimSpace(in.Prefix))
	if prefix == "" {
		prefix = initialsOf(place)
	}
	if !prefixRe.MatchString(prefix) {
		send(w, 400, problem("invalid_place", "A code starts with one to three letters.", "prefix"))
		return
	}
	var count int
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM whatsapp_codes c JOIN links l ON l.id = c.link_id WHERE c.project_id = ? AND l.deleted_at IS NULL`, pid(r)).Scan(&count)
	if count >= maxWhatsAppCodes {
		send(w, 400, problem("too_many", fmt.Sprintf("A project holds up to %d WhatsApp codes. Remove one you no longer use.", maxWhatsAppCodes)))
		return
	}
	code, err := a.nextCode(ctx, pid(r), prefix)
	if err != nil {
		send(w, 500, problem("internal", "The code could not be made."))
		return
	}
	slug, err := a.checkSlug(ctx, "", strings.ToLower(code)+"-"+randomSlug(4))
	if err != nil {
		slug, err = a.checkSlug(ctx, "", "")
	}
	if err != nil {
		send(w, 500, problem("internal", "The code could not be made."))
		return
	}
	id := newID("lnk_")
	campaign := "whatsapp-" + strings.ToLower(code)
	tags, _ := json.Marshal([]string{"whatsapp", "contact:whatsapp"})
	utm, _ := json.Marshal(map[string]string{"source": strings.ToLower(source), "medium": "whatsapp", "campaign": campaign})
	t := iso(now())
	tx, err := a.db().BeginTx(ctx, nil)
	if err != nil {
		send(w, 500, problem("internal", "The code could not be made."))
		return
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO links (id, project_id, domain, slug, destination, title, tags, campaign, utm, redirect_type, passthrough, created_by, created_at, updated_at)
		VALUES (?, ?, '', ?, ?, ?, ?, ?, ?, 302, '[]', ?, ?, ?)`, id, pid(r), slug, waURL(st.Number, st.Message, code), "WhatsApp: "+place, string(tags), campaign, string(utm), a.who(r), t, t); err != nil {
		send(w, 500, problem("internal", "The code could not be made."))
		return
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO whatsapp_codes (link_id, project_id, code, place, source, created_at) VALUES (?, ?, ?, ?, ?, ?)`, id, pid(r), code, place, source, t); err != nil {
		send(w, 500, problem("internal", "The code could not be made."))
		return
	}
	if err := tx.Commit(); err != nil {
		send(w, 500, problem("internal", "The code could not be made."))
		return
	}
	a.getWhatsApp(w, r)
}

func (a *API) who(r *http.Request) any {
	if a.Who == nil {
		return nil
	}
	if id := a.Who(r); id > 0 {
		return id
	}
	return nil
}

// nextCode: the prefix and the first number not used on this project, IG1, IG2 …
func (a *API) nextCode(ctx context.Context, pid int64, prefix string) (string, error) {
	for n := 1; n < 1000; n++ {
		c := fmt.Sprintf("%s%d", prefix, n)
		var x string
		err := a.db().QueryRowContext(ctx, `SELECT link_id FROM whatsapp_codes WHERE project_id = ? AND code = ?`, pid, c).Scan(&x)
		if errors.Is(err, sql.ErrNoRows) {
			return c, nil
		}
		if err != nil {
			return "", err
		}
	}
	return "", errors.New("no free code")
}

// initialsOf: IG for "Instagram bio", F for "Flyer"; letters only, at most three
func initialsOf(place string) string {
	var b strings.Builder
	for _, w := range strings.Fields(place) {
		for _, r := range w {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
				b.WriteRune(r)
				break
			}
		}
		if b.Len() == 3 {
			break
		}
	}
	if b.Len() == 0 {
		return "W"
	}
	return strings.ToUpper(b.String())
}

// codeLink: the code's link on this project, or a 404 sent
func (a *API) codeLink(w http.ResponseWriter, r *http.Request) (domain, slug string, ok bool) {
	err := a.db().QueryRowContext(r.Context(), `SELECT l.domain, l.slug FROM whatsapp_codes c JOIN links l ON l.id = c.link_id
		WHERE c.project_id = ? AND c.link_id = ? AND l.deleted_at IS NULL`, pid(r), r.PathValue("lid")).Scan(&domain, &slug)
	if err != nil {
		send(w, 404, problem("not_found", "That code is not on this project."))
		return "", "", false
	}
	return domain, slug, true
}

func (a *API) removeCode(w http.ResponseWriter, r *http.Request) {
	domain, slug, ok := a.codeLink(w, r)
	if !ok {
		return
	}
	// the link goes; the code row stays, so the number is never handed to a new place
	a.db().ExecContext(r.Context(), `UPDATE links SET deleted_at = ? WHERE id = ? AND project_id = ?`, iso(now()), r.PathValue("lid"), pid(r))
	a.S.forget(domain, slug)
	a.getWhatsApp(w, r)
}

func (a *API) addChat(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.codeLink(w, r); !ok {
		return
	}
	if _, err := a.db().ExecContext(r.Context(), `INSERT INTO whatsapp_chats (project_id, link_id, at) VALUES (?, ?, ?)`, pid(r), r.PathValue("lid"), iso(now())); err != nil {
		send(w, 500, problem("internal", "The chat could not be counted."))
		return
	}
	a.getWhatsApp(w, r)
}

func (a *API) undoChat(w http.ResponseWriter, r *http.Request) {
	if _, _, ok := a.codeLink(w, r); !ok {
		return
	}
	a.db().ExecContext(r.Context(), `DELETE FROM whatsapp_chats WHERE id = (SELECT max(id) FROM whatsapp_chats WHERE project_id = ? AND link_id = ?)`, pid(r), r.PathValue("lid"))
	a.getWhatsApp(w, r)
}
