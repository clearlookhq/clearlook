package sharecards

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/clientip"
)

/* The editor's routes. Only owners and admins may make, see or take back a card (PRD, Privacy
 * rules); everyone else's share buttons are hidden and the server says no as well. */

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg, field string) map[string]any {
	m := map[string]any{"code": code, "message": msg}
	if field != "" {
		m["field"] = field
	}
	return m
}

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func fail(w http.ResponseWriter, err error) {
	var r *Refusal
	if errors.As(err, &r) {
		send(w, r.Status, problem(r.Code, r.Message, r.Field))
		return
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	slog.Error("share card", "err", err)
	send(w, 500, problem("internal", "The card could not be made. Try again in a minute.", ""))
}

func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	s.ready()
	p := "/api/projects/{id}/share-cards"
	mux.HandleFunc("GET "+p, guard("admin", s.list))
	mux.HandleFunc("GET "+p+"/choices", guard("admin", s.on(s.choices)))
	mux.HandleFunc("POST "+p+"/preview", guard("editor", s.admins(s.on(s.preview))))
	mux.HandleFunc("POST "+p, guard("editor", s.admins(s.on(s.create))))
	mux.HandleFunc("PUT "+p+"/switch", guard("admin", s.turn))
	mux.HandleFunc("POST /api/projects/{id}/share-photos", guard("admin", s.on(s.addPhoto)))
	mux.HandleFunc("GET /api/projects/{id}/share-photos/{photo}", guard("admin", s.showPhoto))
	mux.HandleFunc("GET "+p+"/{code}/image", guard("admin", s.image))
	mux.HandleFunc("GET "+p+"/{code}/set", guard("admin", s.together))
	mux.HandleFunc("PATCH "+p+"/{code}", guard("admin", s.edit))
	mux.HandleFunc("DELETE "+p+"/{code}", guard("editor", s.admins(s.revoke)))
	mux.HandleFunc("GET "+setsAt+"{name}", serveSet)
	s.mountMilestones(mux, guard)
	s.mountPage(mux)
}

// admins keeps a route to owners and admins. An AI app or a key never holds more than an editor's
// rights, so for those it is the person it acts for who must be one
func (s *Service) admins(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.Admin == nil || !s.Admin(r) {
			send(w, 403, problem("forbidden", "Only owners and admins can make share cards.", ""))
			return
		}
		h(w, r)
	}
}

// on turns the route off with the site's switch
func (s *Service) on(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var off bool
		s.DB.QueryRowContext(r.Context(), `SELECT coalesce(json_extract(settings, '$.share_cards_off'), 0) FROM projects WHERE id = ?`, pid(r)).Scan(&off)
		if off {
			send(w, 403, problem("share_cards_off", "Share cards are turned off for this site. Turn them on in Settings.", ""))
			return
		}
		h(w, r)
	}
}

func (s *Service) turn(w http.ResponseWriter, r *http.Request) {
	var b struct{ On *bool }
	if json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&b) != nil || b.On == nil {
		send(w, 400, problem("invalid_body", "Say on or off.", "on"))
		return
	}
	v := `json_remove(settings, '$.share_cards_off')`
	if !*b.On {
		v = `json_set(settings, '$.share_cards_off', 1)`
	}
	if _, err := s.DB.ExecContext(r.Context(), `UPDATE projects SET settings = `+v+` WHERE id = ?`, pid(r)); err != nil {
		fail(w, err)
		return
	}
	slog.Info("audit", "action", "share_cards_switched", "project_id", pid(r), "user_id", s.UserID(r), "on", *b.On)
	send(w, 200, map[string]bool{"on": *b.On})
}

type choice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Group string `json:"group"`
	Money bool   `json:"money,omitempty"`
}

// choices is what this site has to put on a card: only numbers it really counts
func (s *Service) choices(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, err := s.project(ctx, pid(r))
	if err != nil {
		fail(w, err)
		return
	}
	now := s.now()
	en := &reader{s: s, p: p, w: &words{lang: "en"}}
	out := []choice{{ID: "visitors", Group: "Website"}, {ID: "visits", Group: "Website"}, {ID: "pageviews", Group: "Website"}, {ID: "countries", Group: "Website"}}
	from, to := midnight(now, p.loc, -29), midnight(now, p.loc, 1)
	for _, m := range []string{"whatsapp", "contacts", "ai", "installs"} {
		if v, err := en.value(ctx, m, from, to); err == nil && v > 0 {
			out = append(out, choice{ID: m, Group: map[bool]string{true: "App", false: "Website"}[m == "installs"]})
		}
	}
	var currencies []string
	if rows, err := s.DB.QueryContext(ctx, `SELECT currency FROM payments WHERE project_id = ? AND environment = 'production' AND status NOT IN ('seen','failed') GROUP BY currency ORDER BY count(*) DESC LIMIT 8`, p.id); err == nil {
		for rows.Next() {
			var c string
			if rows.Scan(&c) == nil {
				currencies = append(currencies, c)
			}
		}
		rows.Close()
	}
	if len(currencies) > 0 {
		out = append(out, choice{ID: "payments", Group: "Sales"}, choice{ID: "customers", Group: "Sales"}, choice{ID: "revenue", Group: "Sales", Money: true})
	}
	if v, _, err := en.calm(ctx, from, to); err == nil && v > 0 {
		out = append(out, choice{ID: "crash_free", Group: "App"})
	}
	for i := range out {
		out[i].Label = en.label(out[i].ID)
	}
	for _, g := range p.goals {
		if name := safeName(g.Name); name != "" {
			out = append(out, choice{ID: "goal:" + g.ID, Label: name, Group: "Goals"})
		}
	}
	if s.Checks != nil {
		ids, names := s.Checks(ctx, p.id)
		if len(ids) > 0 {
			out = append(out, choice{ID: "uptime", Label: "All checks", Group: "Uptime"})
		}
		for i, id := range ids {
			if name := safeName(names[i]); name != "" && len(ids) > 1 {
				out = append(out, choice{ID: "uptime:" + id, Label: name, Group: "Uptime"})
			}
		}
	}
	offers := func(ids ...string) bool {
		for _, c := range out {
			if has(ids, c.ID) {
				return true
			}
		}
		return false
	}
	types := []string{}
	for _, t := range Types {
		ok := true
		switch t {
		case "revenue", "first_sale":
			ok = len(currencies) > 0
		case "uptime":
			ok = offers("uptime")
		case "app":
			ok = offers("installs", "crash_free")
		}
		if ok {
			types = append(types, t)
		}
	}
	sets := []string{}
	for _, t := range types {
		if setOf[t] {
			sets = append(sets, t)
		}
	}
	send(w, 200, map[string]any{"metrics": out, "types": types, "sets": sets, "periods": periodsFor, "currencies": append([]string{}, currencies...), "site": p.site, "sample": p.sample,
		"hosted": s.Hosted, "looks": Looks, "colors": Swatches, "own_colors": ownColor, "languages": Languages, "page": s.printed("")})
}

type request struct {
	Ask
	Options
	ShowSiteP *bool  `json:"show_site"`
	LinkP     *bool  `json:"link"`
	Brand     string `json:"brand"` // the preview: the owner's own colour, to have ready
	// ConfirmAmount: the owner read that everyone who sees the card sees the money
	ConfirmAmount bool `json:"confirm_amount"`
}

func (s *Service) read(r *http.Request) (request, error) {
	var b request
	if json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&b) != nil {
		return b, &Refusal{Code: "invalid_body", Message: "The card could not be read.", Status: 400}
	}
	b.ShowSite, b.Link = b.ShowSiteP == nil || *b.ShowSiteP, b.LinkP == nil || *b.LinkP
	if b.Lang == "" {
		b.Lang, _, _ = strings.Cut(r.Header.Get("Accept-Language"), ",")
	}
	return b, nil
}

// preview: the numbers now, and the card laid out at every size in every mode, so the editor's
// other switches need no more questions. Nothing is kept
func (s *Service) preview(w http.ResponseWriter, r *http.Request) {
	b, err := s.read(r)
	if err != nil {
		fail(w, err)
		return
	}
	snap, err := s.Build(r.Context(), pid(r), b.Ask)
	if err != nil {
		fail(w, err)
		return
	}
	type view struct {
		Scenes map[string]Scene `json:"scenes"`
		Alt    string           `json:"alt"`
		Post   string           `json:"post"`
	}
	if !has(Looks, b.Look) {
		b.Look = Looks[0]
	}
	var ph *Photo
	if b.Look == "photo" || b.Look == "poster" {
		ph = s.about(r.Context(), pid(r), b.Photo)
	}
	hex, ok := seed(b.Color, snap.Type)
	if !ok {
		hex, _ = seed("", snap.Type)
	}
	lay := func(look, size string, m Mode) Scene {
		return Layout(snap, Design{Look: look, Size: size, Color: hex, Photo: ph, Slide: min(1, len(snap.Slides))}, m, s.Hosted, s.printed("•••••••••"))
	}
	views := map[Mode]view{}
	for _, m := range snap.modes() {
		if !m.OK {
			continue
		}
		v := view{Scenes: map[string]Scene{}, Alt: snap.alt(m.ID, true), Post: snap.post(m.ID)}
		for _, z := range Sizes {
			v.Scenes[z] = lay(b.Look, z, m.ID)
		}
		views[m.ID] = v
	}
	// every look at a glance, and every colour, so picking one shows at once
	looks := map[string]Scene{}
	for _, l := range Looks {
		if snap.Type == "year" {
			break
		}
		looks[l] = lay(l, "portrait", snap.DefaultMode())
	}
	inks := func(color string) map[string]map[string]string {
		hex, ok := seed(color, snap.Type)
		if !ok {
			hex, _ = seed("", snap.Type)
		}
		return map[string]map[string]string{"light": Inks(hex, "light"), "dark": Inks(hex, "dark")}
	}
	colors := map[string]any{}
	for _, c := range Swatches {
		colors[c.ID] = inks(c.ID)
	}
	for _, own := range []string{strings.ToLower(b.Color), strings.ToLower(b.Brand)} {
		if hexRe.MatchString(own) {
			colors[own] = inks(own)
		}
	}
	// a set's pictures at the size and in the mode asked for: all of them at every one is too much
	type picture struct {
		Kind  string `json:"kind"`
		Color string `json:"color"`
		Alt   string `json:"alt"`
		Scene Scene  `json:"scene"`
	}
	pictures := []picture{}
	if len(snap.Slides) > 0 {
		m, z := b.Mode, b.Size
		if !snap.allows(m) {
			m = snap.DefaultMode()
		}
		if !has(Sizes, z) {
			z = "portrait"
		}
		whole := snap.Slides
		snap.Slides = snap.shown(m)
		for i, x := range snap.Slides {
			color, look := snap.slideColor(i+1), hex
			if b.Color == "" {
				look, _ = seed(color, snap.Type)
			}
			pictures = append(pictures, picture{x.Kind, color, snap.slideAlt(x, m), Layout(snap, Design{Look: b.Look, Size: z, Color: look, Photo: ph, Slide: i + 1}, m, s.Hosted, s.printed("•••••••••"))})
		}
		snap.Slides = whole
	}
	notes := snap.Notes
	if notes == nil {
		notes = []Note{}
	}
	send(w, 200, map[string]any{"views": views, "modes": snap.modes(), "from": snap.Period.From.Format(time.DateOnly), "default_mode": snap.DefaultMode(), "looks": looks, "colors": colors, "color": ownColor[snap.Type], "notes": notes, "money": snap.money(), "pictures": pictures, "offers": snap.offers(b.Without), "rtl": snap.words().rtl(),
		"metric": snap.Metric, "period": snap.Period.ID, "sample": snap.Sample})
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	b, err := s.read(r)
	if err != nil {
		fail(w, err)
		return
	}
	if os.Getenv("PLATFORM_RATE_LIMITS") != "off" && !s.makes.Allow(fmt.Sprint(pid(r)), 30) {
		send(w, 429, problem("too_many", "That is a lot of cards at once. Wait a minute.", ""))
		return
	}
	snap, err := s.Build(ctx, pid(r), b.Ask)
	if err != nil {
		fail(w, err)
		return
	}
	if err := b.Options.check(snap); err != nil {
		fail(w, err)
		return
	}
	if snap.Slides != nil {
		snap.Slides = snap.shown(b.Mode)
	}
	if b.Mode == Hidden && snap.Type == "first_sale" {
		snap.Amount = 0 // kept nowhere; the coin still shows its currency
	}
	if snap.money() && b.Mode != Hidden {
		if !s.Person(r) {
			send(w, 403, problem("amount_needs_owner", "An amount of money can only be put on a card by a person, in the dashboard.", "numbers"))
			return
		}
		if !b.ConfirmAmount {
			send(w, 409, problem("confirm_amount", "Anyone who sees this card will see your revenue.", "confirm_amount"))
			return
		}
	}
	if b.Photo != "" && s.about(ctx, pid(r), b.Photo) == nil {
		send(w, 400, problem("photo_gone", "That photo is not here any more. Add it again.", "photo"))
		return
	}
	c, err := s.save(ctx, pid(r), s.UserID(r), s.app(r), snap, b.Options)
	if err != nil {
		fail(w, err)
		return
	}
	// the picture people will ask for next, drawn now so the tap on Share has it ready
	if _, err := s.Image(ctx, c, c.Opt.Size, 1); err != nil {
		fail(w, err)
		return
	}
	if c.Type == "milestone" || c.Type == "first_sale" {
		s.closeMilestone(ctx, c.Project, snap.Metric, snap.Value)
	}
	slog.Info("audit", "action", "share_card_made", "project_id", c.Project, "user_id", s.UserID(r), "type", c.Type, "numbers", string(c.Opt.Mode), "money", snap.money())
	send(w, 201, s.view(c))
}

func (s *Service) view(c *Card) map[string]any {
	img := fmt.Sprintf("/api/projects/%d/share-cards/%s/image", c.Project, c.Code)
	m := map[string]any{"code": c.Code, "type": c.Type, "title": c.Snap.title(), "period": c.Snap.Period.Label, "main": c.Snap.face(c.Opt.Mode).Main, "size": c.Opt.Size, "theme": c.Opt.Theme, "look": c.Opt.Look,
		"numbers": c.Opt.Mode, "image": img, "file": c.file(1), "alt": c.Snap.alt(c.Opt.Mode, c.Opt.ShowSite), "post": first(c.Opt.Caption, c.Snap.post(c.Opt.Mode)),
		"views": c.Views, "app": c.App, "indexed": c.Indexed, "revoked": c.Revoked, "created_at": c.CreatedAt.Format(time.RFC3339)}
	if n := len(c.Snap.Slides); n > 0 {
		alts := []string{}
		for _, x := range c.Snap.Slides {
			alts = append(alts, c.Snap.slideAlt(x, c.Opt.Mode))
		}
		m["pictures"] = alts
	}
	if c.Opt.Link {
		m["url"] = s.public() + "/v/" + c.Code
	}
	return m
}

func (c *Card) file(slide int) string {
	name := strings.Trim(strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(c.Snap.Site)), "-")
	if !c.Opt.ShowSite || name == "" {
		name = "card"
	}
	return name + "-" + strings.ReplaceAll(c.Type, "_", "-") + "-" + c.Snap.MadeAt.Format("2006-01-02") + map[string]string{"image/png": ".png", "image/jpeg": ".jpg"}[c.kind(slide)]
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.DB.QueryContext(r.Context(), `SELECT `+cardCols+` FROM share_cards WHERE project_id = ? AND revoked_at IS NULL ORDER BY created_at DESC LIMIT 200`, pid(r))
	if err != nil {
		fail(w, err)
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		if c, err := scan(rows); err == nil {
			out = append(out, s.view(c))
		}
	}
	var off bool
	s.DB.QueryRowContext(r.Context(), `SELECT coalesce(json_extract(settings, '$.share_cards_off'), 0) FROM projects WHERE id = ?`, pid(r)).Scan(&off)
	send(w, 200, map[string]any{"cards": out, "on": !off})
}

// mine reads a card of this project; another site's card doesn't exist here
func (s *Service) mine(w http.ResponseWriter, r *http.Request) *Card {
	c, err := scan(s.DB.QueryRowContext(r.Context(), `SELECT `+cardCols+` FROM share_cards WHERE code = ? AND project_id = ? AND revoked_at IS NULL`, clean(r.PathValue("code")), pid(r)))
	if err != nil {
		send(w, 404, problem("not_found", "That card does not exist.", ""))
		return nil
	}
	return c
}

func (s *Service) image(w http.ResponseWriter, r *http.Request) {
	c := s.mine(w, r)
	if c == nil {
		return
	}
	b, err := s.Image(r.Context(), c, r.URL.Query().Get("size"), slideOf(r))
	if err != nil {
		fail(w, err)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Header().Set("Content-Length", strconv.Itoa(len(b)))
	w.Write(b)
}

// slideOf is which picture of a set was asked for
func slideOf(r *http.Request) int { n, _ := strconv.Atoi(r.URL.Query().Get("slide")); return n }

func (s *Service) edit(w http.ResponseWriter, r *http.Request) {
	c := s.mine(w, r)
	if c == nil {
		return
	}
	var b struct{ Indexed *bool }
	if json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&b) != nil || b.Indexed == nil {
		send(w, 400, problem("frozen", "A card’s numbers and look can’t be changed. Make a new one.", ""))
		return
	}
	if _, err := s.DB.ExecContext(r.Context(), `UPDATE share_cards SET indexed = ? WHERE code = ?`, *b.Indexed, c.Code); err != nil {
		fail(w, err)
		return
	}
	c.Indexed = *b.Indexed
	send(w, 200, s.view(c))
}

func (s *Service) revoke(w http.ResponseWriter, r *http.Request) {
	c := s.mine(w, r)
	if c == nil {
		return
	}
	if _, err := s.DB.ExecContext(r.Context(), `UPDATE share_cards SET revoked_at = ? WHERE code = ?`, s.now().UTC().Format(time.RFC3339Nano), c.Code); err != nil {
		fail(w, err)
		return
	}
	s.recent.drop(prefix(c.Project, c.Code))
	if c.Opt.Photo != "" { // its photo goes too, unless another card still shows it
		s.DB.ExecContext(r.Context(), `DELETE FROM share_photos WHERE id = ?1 AND project_id = ?2 AND NOT EXISTS (SELECT 1 FROM share_cards WHERE project_id = ?2 AND revoked_at IS NULL AND json_extract(options_json, '$.photo') = ?1)`, c.Opt.Photo, c.Project)
	}
	if s.Bucket != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := s.Bucket.DeletePrefix(ctx, prefix(c.Project, c.Code)); err != nil {
				slog.Warn("share card: kept picture not removed", "code", c.Code, "err", err) // no page or address gives it out any more
			}
		}()
	}
	slog.Info("audit", "action", "share_card_revoked", "project_id", c.Project, "user_id", s.UserID(r))
	send(w, 200, map[string]bool{"ok": true})
}

// look counts a try at a code from an address. Codes can't be guessed (31 to the power of 9), and
// this keeps anyone from trying. Pages read through clearlook.dev's own worker share its address
func (s *Service) look(r *http.Request) bool {
	ip, most := clientip.Of(r), 60
	if strings.HasPrefix(ip, "2a06:98c0:3600:") {
		most = 6000
	}
	return s.looks.Allow(ip, most)
}
