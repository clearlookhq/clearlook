package links

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/quota"
	"github.com/clearlookhq/clearlook/internal/store"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	S      *Service
	Events store.EventStore
	Who    func(*http.Request) int64
	// KeyProjects lists the projects an API key works on (nil or empty for a person's session)
	KeyProjects func(*http.Request) []int64
	// Health is the daily link check (DL-26), shared so "Check now" alerts the same way
	Health *Health
	// Watch is the watcher (DL-43): open-rate drops, tap drops and the weekly summary
	Watch *Watch
	// Staff says whether a request comes from whoever runs the server (the /admin gate); nil = nobody
	Staff func(*http.Request) bool
	// PreviewClient fetches pages to draft previews (DL-37); nil uses the guarded public client
	PreviewClient *http.Client
}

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

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/links"
	mux.HandleFunc("GET "+p, guard("viewer", a.list))
	mux.HandleFunc("POST "+p, guard("editor", a.create))
	mux.HandleFunc("POST "+p+"/bulk", guard("editor", a.bulkCreate))
	mux.HandleFunc("GET "+p+"/templates", guard("viewer", a.templates))
	mux.HandleFunc("GET "+p+"/{lid}", guard("viewer", a.get))
	mux.HandleFunc("PATCH "+p+"/{lid}", guard("editor", a.edit))
	mux.HandleFunc("DELETE "+p+"/{lid}", guard("editor", a.remove))
	mux.HandleFunc("GET "+p+"/{lid}/qr", guard("viewer", a.qr))
	mux.HandleFunc("GET "+p+"/{lid}/stats", guard("viewer", a.stats))
	mux.HandleFunc("GET "+p+"/{lid}/after", guard("viewer", a.after))
	mux.HandleFunc("GET "+p+"/{lid}/explain", guard("viewer", a.explain))
	mux.HandleFunc("GET "+p+"/{lid}/outcomes", guard("viewer", a.linkOutcomes))
	mux.HandleFunc("GET "+p+"/{lid}/platforms", guard("viewer", a.v1Stats))
	mux.HandleFunc("GET "+p+"/{lid}/health", guard("viewer", a.linkHealth))
	mux.HandleFunc("GET "+p+"/{lid}/share", guard("viewer", a.share))
	mux.HandleFunc("POST "+p+"/{lid}/health", guard("viewer", a.checkLinkHealth))
	a.mountV1(mux, guard)
	d := "/api/projects/{id}/link-domains"
	mux.HandleFunc("GET "+d, guard("viewer", a.listDomains))
	mux.HandleFunc("POST "+d, guard("admin", a.addDomain))
	mux.HandleFunc("POST "+d+"/{host}/check", guard("admin", a.checkDomain))
	mux.HandleFunc("DELETE "+d+"/{host}", guard("admin", a.removeDomain))
	a.mountBio(mux, guard)
	a.mountWhatsApp(mux, guard)
	a.mountApps(mux, guard)
}

func (a *API) db() *sql.DB { return a.S.db() }

func (a *API) short(l *Link) string {
	if l.Domain != "" {
		return "https://" + l.Domain + "/" + l.Slug
	}
	return strings.TrimSuffix(a.S.BaseURL, "/") + "/l/" + l.Slug
}

func (a *API) out(l *Link) map[string]any {
	b, _ := json.Marshal(l)
	var m map[string]any
	json.Unmarshal(b, &m)
	m["short_url"] = a.short(l)
	return m
}

func (a *API) owned(w http.ResponseWriter, r *http.Request) *Link {
	l, err := scanLink(a.db().QueryRowContext(r.Context(), `SELECT `+linkCols+` FROM links WHERE id = ? AND deleted_at IS NULL`, r.PathValue("lid")))
	if err != nil || l.ProjectID != pid(r) {
		send(w, 404, problem("not_found", "That link does not exist."))
		return nil
	}
	return l
}

/* ── slugs (30.5) ── */

var (
	slugRe   = regexp.MustCompile(`^[a-z0-9]([a-z0-9_/-]{0,62}[a-z0-9])?$`)
	reserved = map[string]bool{"_pl": true, ".well-known": true, "api": true, "admin": true, "login": true, "robots.txt": true, "favicon.ico": true, "sitemap.xml": true, "apple-app-site-association": true}
)

const alphabet = "abcdefghijkmnpqrstuvwxyz23456789" // no l, o, 0, 1

func randomSlug(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b)
}

func (a *API) slugFree(ctx context.Context, domain, slug string) bool {
	return a.slugFreeIn(ctx, domain, slug, nil)
}

// slugFreeIn: free here and not already given out in the same batch
func (a *API) slugFreeIn(ctx context.Context, domain, slug string, taken map[string]bool) bool {
	if taken[domain+"/"+slug] {
		return false
	}
	var one int
	if a.db().QueryRowContext(ctx, `SELECT 1 FROM links WHERE domain = ? AND slug = ? AND deleted_at IS NULL`, domain, slug).Scan(&one) == nil {
		return false
	}
	if a.db().QueryRowContext(ctx, `SELECT 1 FROM link_old_names WHERE domain = ? AND slug = ?`, domain, slug).Scan(&one) == nil {
		return false
	}
	return a.db().QueryRowContext(ctx, `SELECT 1 FROM slug_holds WHERE domain = ? AND slug = ? AND until > ?`, domain, slug, iso(now())).Scan(&one) != nil
}

func (a *API) checkSlug(ctx context.Context, domain, slug string) (string, error) {
	return a.checkSlugIn(ctx, domain, slug, nil)
}

func (a *API) checkSlugIn(ctx context.Context, domain, slug string, taken map[string]bool) (string, error) {
	s := strings.ToLower(strings.Trim(strings.TrimSpace(slug), "/"))
	if s == "" {
		for _, n := range []int{7, 7, 7, 7, 7, 9} {
			c := randomSlug(n)
			if a.slugFreeIn(ctx, domain, c, taken) {
				return c, nil
			}
		}
		return "", errors.New("Could not find a free short name. Try again.")
	}
	if !slugRe.MatchString(s) || strings.Contains(s, "//") {
		return "", errors.New("Use letters, numbers, - and _ (and / between words), up to 64 characters.")
	}
	if reserved[strings.SplitN(s, "/", 2)[0]] {
		return "", errors.New("That name is reserved. Pick another.")
	}
	if taken[domain+"/"+s] {
		return "", errors.New("That name is used by another row of this upload.")
	}
	if !a.slugFree(ctx, domain, s) {
		return "", errors.New("That name is taken on this domain, or was used in the last 30 days.")
	}
	return s, nil
}

/* ── templates (30.7) ── */

type campaignTemplate struct {
	ID, Name, Source, Medium, Note string
}

var templates = []campaignTemplate{
	{"x", "X post", "x", "social", "One link per post shows which post sold."},
	{"x_bio", "X bio", "x", "bio", ""},
	{"instagram", "Instagram bio", "instagram", "bio", "Put it in your bio."},
	{"instagram_story", "Instagram story", "instagram", "story", "Use it as the story's link sticker."},
	{"whatsapp", "WhatsApp status", "whatsapp", "status", "WhatsApp sends no source, so without a link these sales show as Unknown."},
	{"whatsapp_broadcast", "WhatsApp broadcast or group", "whatsapp", "broadcast", ""},
	{"telegram", "Telegram", "telegram", "social", ""},
	{"tiktok", "TikTok bio", "tiktok", "bio", ""},
	{"facebook_ad", "Facebook or Instagram ad", "facebook", "paid_social", "Paste the link as the ad's website URL."},
	{"linkedin", "LinkedIn post or profile", "linkedin", "social", ""},
	{"google_ads", "Google Ads", "google", "cpc", "Paste the link as the ad's final URL."},
	{"newsletter", "Newsletter", "newsletter", "email", "Make one link per section to see which one people click."},
	{"youtube", "YouTube description", "youtube", "video", ""},
	{"podcast", "Podcast show notes", "podcast", "audio", ""},
	{"qr", "QR code", "qr", "offline", "Download the QR code as SVG for print."},
	{"flyer", "Printed flyer or poster", "print", "offline", "Download the QR code as SVG for print."},
}

func (a *API) templates(w http.ResponseWriter, r *http.Request) {
	out := []map[string]string{}
	for _, t := range templates {
		out = append(out, map[string]string{"id": t.ID, "name": t.Name, "source": t.Source, "medium": t.Medium, "note": t.Note})
	}
	send(w, 200, map[string]any{"templates": out})
}

/* ── create, edit, delete ── */

type input struct {
	Destination  *string           `json:"destination"`
	Domain       *string           `json:"domain"`
	Slug         *string           `json:"slug"`
	Title        *string           `json:"title"`
	Tags         *[]string         `json:"tags"`
	Campaign     *string           `json:"campaign"`
	UTM          map[string]string `json:"utm"`
	RedirectType *int              `json:"redirect_type"`
	Passthrough  *[]string         `json:"passthrough"`
	Template     string            `json:"template"`
	Status       *string           `json:"status"` // active | paused
	QRStyle      map[string]any    `json:"qr_style"`
	App          *LinkApp          `json:"app"` // opens an app; {"app_id": ""} makes it a plain link again

	source string // where an app link came from (api, fdl_import…); never read from the body
}

var utmKeys = map[string]bool{"source": true, "medium": true, "campaign": true, "term": true, "content": true}

func cleanUTM(m map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range m {
		k = strings.TrimPrefix(strings.ToLower(k), "utm_")
		if utmKeys[k] && strings.TrimSpace(v) != "" {
			out[k] = strings.TrimSpace(v)
		}
	}
	return out
}

func (a *API) domainOK(ctx context.Context, pid int64, d string) bool {
	if d == "" {
		return true
	}
	var p int64
	return a.db().QueryRowContext(ctx, `SELECT project_id FROM link_domains WHERE hostname = ? AND state = 'live'`, d).Scan(&p) == nil && p == pid
}

func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var in input
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil || in.Destination == nil {
		send(w, 400, problem("invalid_link", "Paste the page you want to share.", "destination"))
		return
	}
	l, status, p := a.makeLink(r, pid(r), in)
	if l == nil {
		send(w, status, p)
		return
	}
	send(w, 201, a.out(l))
}

// makeLink checks and saves one link; on failure it says the status and the problem to send.
func (a *API) makeLink(r *http.Request, project int64, in input) (*Link, int, map[string]any) {
	ctx := r.Context()
	pl, prob := a.prepareLink(ctx, project, in, nil)
	if prob != nil {
		return nil, 400, prob
	}
	if ok, msg := a.roomToMake(ctx, project); !ok {
		return nil, 429, problem("rate_limited", msg)
	}
	// app links are unlimited on the hosted server too (fair use counts taps, not links)
	if ok, msg := quota.RoomInProject(ctx, a.db(), project, "links"); !ok && pl.app == nil {
		return nil, 403, problem("quota_reached", msg)
	}
	if err := a.insertLink(ctx, a.db(), project, pl, a.who(r)); err != nil {
		return nil, 400, problem("invalid_link", "That name was just taken. Try again.", "slug")
	}
	a.S.forget(pl.domain, pl.slug) // a cached "not found" must not linger
	a.S.scanOne(ctx, pl.id, pl.dest)
	if pl.app != nil {
		// the platform pages are checked too (S3)
		for _, f := range pl.pages() {
			a.S.scanOne(ctx, pl.id, f)
		}
	}
	l, err := scanLink(a.db().QueryRowContext(ctx, `SELECT `+linkCols+` FROM links WHERE id = ?`, pl.id))
	if err != nil {
		return nil, 500, problem("internal", "The link was saved but could not be read back. Try listing your links.")
	}
	return l, 201, nil
}

// prepared is a link that passed every check and has its id and name, not yet saved
type prepared struct {
	id, domain, slug, dest, title, campaign string
	tags, utm, pass, appJSON                []byte
	rt                                      int
	app                                     *LinkApp
}

// pages: the app link's platform pages other than the destination, each scanned too (S3)
func (p *prepared) pages() []string {
	var out []string
	if p.app == nil {
		return out
	}
	for _, f := range []string{p.app.Android.Fallback, p.app.IOS.Fallback, p.app.IPadFallback, p.app.DesktopFallback} {
		if f != "" && f != p.dest {
			out = append(out, f)
		}
	}
	return out
}

// prepareLink runs every check a new link needs, without saving it. taken holds the names
// (domain + "/" + slug) already given out in the same batch; nil for a single link.
func (a *API) prepareLink(ctx context.Context, project int64, in input, taken map[string]bool) (*prepared, map[string]any) {
	if in.Destination == nil {
		return nil, problem("invalid_link", "Paste the page you want to share.", "destination")
	}
	dest, err := a.S.checkDestination(*in.Destination)
	if err != nil {
		return nil, problem("invalid_link", err.Error(), "destination")
	}
	domain := ""
	if in.Domain != nil {
		domain = strings.ToLower(strings.TrimSpace(*in.Domain))
	}
	app, domain, err := a.checkLinkApp(ctx, project, domain, dest, in.App)
	if err != nil {
		return nil, linkProblemOf(err)
	}
	// DL-36: a link to a screen the app doesn't have is stopped; imports keep what they bring
	if app != nil && in.source != "import" && in.source != "fdl_import" && in.source != "fdl_shim" {
		if x := a.S.appsNow().get(app.AppID); x != nil {
			if err := a.S.checkRoute(ctx, x, dest); err != nil {
				return nil, linkProblemOf(err)
			}
		}
	}
	if !a.domainOK(ctx, project, domain) {
		return nil, problem("invalid_link", "That domain is not live on this project yet.", "domain")
	}
	slug, err := a.checkSlugIn(ctx, domain, deref(in.Slug), taken)
	if err != nil {
		return nil, problem("invalid_link", err.Error(), "slug")
	}
	if app != nil && strings.TrimSpace(deref(in.Slug)) == "" {
		// an app link nobody named can't be guessed (S5): 12 characters
		for i := 0; i < 5; i++ {
			if c := randomSlug(12); a.slugFreeIn(ctx, domain, c, taken) {
				slug = c
				break
			}
		}
	}
	if taken != nil {
		taken[domain+"/"+slug] = true
	}
	utm := cleanUTM(in.UTM)
	campaign := deref(in.Campaign)
	if in.Template != "" {
		for _, t := range templates {
			if t.ID == in.Template {
				utm["source"], utm["medium"] = t.Source, t.Medium
				if campaign != "" {
					utm["campaign"] = campaign
				}
			}
		}
	}
	rt := 302
	if in.RedirectType != nil && (*in.RedirectType == 301 || *in.RedirectType == 307) {
		rt = *in.RedirectType
	}
	pl := &prepared{id: newID("lnk_"), domain: domain, slug: slug, dest: dest, title: deref(in.Title), campaign: campaign, rt: rt, app: app, appJSON: []byte("{}")}
	pl.tags, _ = json.Marshal(nonNil(in.Tags))
	pl.utm, _ = json.Marshal(utm)
	pl.pass, _ = json.Marshal(nonNil(in.Passthrough))
	if app != nil {
		if in.source != "" {
			app.Source = in.source
		}
		pl.appJSON, _ = json.Marshal(app)
	}
	return pl, nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// insertLink saves a prepared link
func (a *API) insertLink(ctx context.Context, db execer, project int64, pl *prepared, uid any) error {
	t := iso(now())
	_, err := db.ExecContext(ctx, `INSERT INTO links (id, project_id, domain, slug, destination, title, tags, campaign, utm, redirect_type, passthrough, created_by, created_at, updated_at, app)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, pl.id, project, pl.domain, pl.slug, pl.dest, pl.title, string(pl.tags), pl.campaign, string(pl.utm), pl.rt, string(pl.pass), uid, t, t, string(pl.appJSON))
	return err
}

func (a *API) linkProblem(w http.ResponseWriter, err error) { send(w, 400, linkProblemOf(err)) }

func linkProblemOf(err error) map[string]any {
	var re *routeError
	if errors.As(err, &re) {
		return problem("unknown_route", re.msg, "destination")
	}
	var fe *fieldError
	if errors.As(err, &fe) {
		return problem("invalid_link", fe.msg, fe.field)
	}
	return problem("invalid_link", err.Error())
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func nonNil(p *[]string) []string {
	if p == nil || *p == nil {
		return []string{}
	}
	return *p
}

func (a *API) get(w http.ResponseWriter, r *http.Request) {
	if l := a.owned(w, r); l != nil {
		send(w, 200, a.out(l))
	}
}

func (a *API) edit(w http.ResponseWriter, r *http.Request) {
	l := a.owned(w, r)
	if l == nil {
		return
	}
	var in input
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "The change could not be read."))
		return
	}
	ctx := r.Context()
	set := func(col string, v any) {
		a.db().ExecContext(ctx, `UPDATE links SET `+col+` = ?, updated_at = ? WHERE id = ?`, v, iso(now()), l.ID)
	}
	if in.Destination != nil {
		dest, err := a.S.checkDestination(*in.Destination)
		if err != nil {
			send(w, 400, problem("invalid_link", err.Error(), "destination"))
			return
		}
		if dest != l.Destination && l.App != nil {
			if x := a.S.appsNow().get(l.App.AppID); x != nil {
				if err := a.S.checkRoute(ctx, x, dest); err != nil {
					a.linkProblem(w, err)
					return
				}
			}
		}
		if dest != l.Destination {
			set("destination", dest)
			defer a.S.scanOne(context.Background(), l.ID, dest)
		}
	}
	if in.Slug != nil && strings.ToLower(strings.TrimSpace(*in.Slug)) != l.Slug {
		want := strings.ToLower(strings.TrimSpace(*in.Slug))
		var mine int
		back := a.db().QueryRowContext(ctx, `SELECT 1 FROM link_old_names WHERE domain = ? AND slug = ? AND link_id = ?`, l.Domain, want, l.ID).Scan(&mine) == nil
		if back { // going back to one of its own old names
			a.db().ExecContext(ctx, `DELETE FROM link_old_names WHERE domain = ? AND slug = ?`, l.Domain, want)
		}
		slug, err := a.checkSlug(ctx, l.Domain, *in.Slug)
		if err != nil {
			if back {
				a.db().ExecContext(ctx, `INSERT OR IGNORE INTO link_old_names (domain, slug, link_id, at) VALUES (?, ?, ?, ?)`, l.Domain, want, l.ID, iso(now()))
			}
			send(w, 400, problem("invalid_link", err.Error(), "slug"))
			return
		}
		// the old name keeps opening this link for good: printed QR codes and posted links never break
		a.db().ExecContext(ctx, `INSERT OR REPLACE INTO link_old_names (domain, slug, link_id, at) VALUES (?, ?, ?, ?)`, l.Domain, l.Slug, l.ID, iso(now()))
		set("slug", slug)
		a.S.forget(l.Domain, slug)
		a.S.forget(l.Domain, l.Slug)
	}
	if in.Title != nil {
		set("title", deref(in.Title))
	}
	if in.Tags != nil {
		t, _ := json.Marshal(nonNil(in.Tags))
		set("tags", string(t))
	}
	if in.Campaign != nil {
		set("campaign", deref(in.Campaign))
	}
	if in.UTM != nil {
		u, _ := json.Marshal(cleanUTM(in.UTM))
		set("utm", string(u))
	}
	if in.RedirectType != nil && (*in.RedirectType == 301 || *in.RedirectType == 302 || *in.RedirectType == 307) {
		set("redirect_type", *in.RedirectType)
	}
	if in.Passthrough != nil {
		p, _ := json.Marshal(nonNil(in.Passthrough))
		set("passthrough", string(p))
	}
	if in.Status != nil && (*in.Status == "active" || *in.Status == "paused") && l.Status != "flagged" {
		set("status", *in.Status)
	}
	if in.QRStyle != nil {
		q, _ := json.Marshal(in.QRStyle)
		set("qr_style", string(q))
	}
	if in.App != nil {
		dest := l.Destination
		if in.Destination != nil {
			dest, _ = a.S.checkDestination(*in.Destination)
		}
		app, _, err := a.checkLinkApp(ctx, pid(r), l.Domain, dest, in.App)
		if err != nil {
			a.linkProblem(w, err)
			return
		}
		j := []byte("{}")
		if app != nil {
			j, _ = json.Marshal(app)
		}
		set("app", string(j))
	}
	a.S.forget(l.Domain, l.Slug)
	n, _ := scanLink(a.db().QueryRowContext(ctx, `SELECT `+linkCols+` FROM links WHERE id = ?`, l.ID))
	send(w, 200, a.out(n))
}

// remove: gone from the cache and the store before the answer (fixes a stale redirect after delete)
func (a *API) remove(w http.ResponseWriter, r *http.Request) {
	l := a.owned(w, r)
	if l == nil {
		return
	}
	a.db().ExecContext(r.Context(), `UPDATE links SET deleted_at = ? WHERE id = ?`, iso(now()), l.ID)
	a.db().ExecContext(r.Context(), `INSERT OR REPLACE INTO slug_holds (domain, slug, until) VALUES (?, ?, ?)`, l.Domain, l.Slug, iso(now().Add(30*24*time.Hour)))
	a.S.forget(l.Domain, l.Slug)
	// its old names stop with it, and are held like its name
	if rows, err := a.db().QueryContext(r.Context(), `SELECT slug FROM link_old_names WHERE link_id = ?`, l.ID); err == nil {
		var old []string
		for rows.Next() {
			var s string
			if rows.Scan(&s) == nil {
				old = append(old, s)
			}
		}
		rows.Close()
		for _, s := range old {
			a.db().ExecContext(r.Context(), `INSERT OR REPLACE INTO slug_holds (domain, slug, until) VALUES (?, ?, ?)`, l.Domain, s, iso(now().Add(30*24*time.Hour)))
			a.S.forget(l.Domain, s)
		}
		a.db().ExecContext(r.Context(), `DELETE FROM link_old_names WHERE link_id = ?`, l.ID)
	}
	send(w, 200, map[string]bool{"ok": true})
}

/* ── QR ── */

func (a *API) qr(w http.ResponseWriter, r *http.Request) {
	l := a.owned(w, r)
	if l == nil {
		return
	}
	q := r.URL.Query()
	st := func(k, d string) string {
		if v := q.Get(k); v != "" {
			return v
		}
		if v, ok := l.QRStyle[k].(string); ok && v != "" {
			return v
		}
		return d
	}
	size, _ := strconv.Atoi(q.Get("size"))
	o := QROptions{FG: st("fg", "#000000"), BG: st("bg", "#ffffff"), Shape: st("shape", "square"), Level: st("ec", "Q"), Size: size}
	if Contrast(o.FG, o.BG) < 2 {
		send(w, 400, problem("low_contrast", "These colours are too close; phones may not read the code. Use a darker code on a lighter background."))
		return
	}
	content := a.short(l) + "?qr=1"
	name := strings.ReplaceAll(l.Slug, "/", "-")
	if q.Get("format") == "png" {
		b, err := PNG(content, o)
		if err != nil {
			send(w, 500, problem("internal", "The code could not be drawn."))
			return
		}
		w.Header().Set("Content-Type", "image/png")
		if q.Get("download") == "1" {
			w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-qr.png"`, name))
		}
		w.Write(b)
		return
	}
	b, err := SVG(content, o)
	if err != nil {
		send(w, 500, problem("internal", "The code could not be drawn."))
		return
	}
	w.Header().Set("Content-Type", "image/svg+xml")
	if q.Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s-qr.svg"`, name))
	}
	w.Write(b)
}

/* ── list and stats: clicks are $link_click events (30.8) ── */

func (a *API) q(r *http.Request, sqlText string, args ...any) []store.Row {
	res, err := a.Events.Query(r.Context(), []store.Plan{{SQL: sqlText, Args: args}}, store.Limits{Timeout: 10 * time.Second, MaxRows: 20000})
	if err != nil {
		slog.Warn("links: query", "err", err)
		return nil
	}
	if len(res) == 0 {
		return nil
	}
	return res[0]
}

const linkIDExpr = `json_extract_string(properties, '$."$link_id"')`

func num(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case int32:
		return int64(x)
	case float64:
		return int64(x)
	}
	n, _ := strconv.ParseInt(fmt.Sprint(v), 10, 64)
	return n
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	// a bio page's buttons ("@handle/…") are kept on the Bio page tab and WhatsApp codes on theirs, not in this list
	sqlText := `SELECT ` + linkCols + ` FROM links WHERE project_id = ? AND deleted_at IS NULL AND slug NOT LIKE '@%' AND tags NOT LIKE '%"whatsapp"%'`
	args := []any{pid(r)}
	if s := strings.TrimSpace(r.URL.Query().Get("q")); s != "" {
		sqlText += ` AND (slug LIKE ? OR destination LIKE ? OR title LIKE ? OR campaign LIKE ?)`
		like := "%" + s + "%"
		args = append(args, like, like, like, like)
	}
	rows, err := a.db().QueryContext(ctx, sqlText+` ORDER BY created_at DESC LIMIT 500`, args...)
	if err != nil {
		send(w, 500, problem("internal", "Links could not be read."))
		return
	}
	var list []map[string]any
	idx := map[string]map[string]any{}
	var ids []string
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			continue
		}
		m := a.out(l)
		m["clicks_30d"], m["trend"] = int64(0), make([]int64, 14)
		list = append(list, m)
		idx[l.ID] = m
		ids = append(ids, l.ID)
	}
	rows.Close()
	if len(ids) > 0 {
		start := now().Truncate(24*time.Hour).AddDate(0, 0, -13)
		for _, row := range a.q(r, `SELECT `+linkIDExpr+` AS id, `+tapCount+` AS n FROM events WHERE project_id = ? AND event = '$link_click' AND NOT is_bot AND timestamp >= ? AND list_contains(?, `+linkIDExpr+`) GROUP BY 1`,
			uint64(pid(r)), now().AddDate(0, 0, -30), ids) {
			if m := idx[fmt.Sprint(row["id"])]; m != nil {
				m["clicks_30d"] = num(row["n"])
			}
		}
		for _, row := range a.q(r, `SELECT `+linkIDExpr+` AS id, date_diff('day', CAST(? AS TIMESTAMP), date_trunc('day', timestamp)) AS d, `+tapCount+` AS n FROM events
			WHERE project_id = ? AND event = '$link_click' AND NOT is_bot AND timestamp >= ? AND list_contains(?, `+linkIDExpr+`) GROUP BY 1, 2`, start, uint64(pid(r)), start, ids) {
			if m := idx[fmt.Sprint(row["id"])]; m != nil {
				if d := num(row["d"]); d >= 0 && d < 14 {
					m["trend"].([]int64)[d] = num(row["n"])
				}
			}
		}
	}
	if list == nil {
		list = []map[string]any{}
	}
	domains := []string{}
	dr, _ := a.db().QueryContext(ctx, `SELECT hostname FROM link_domains WHERE project_id = ? AND state = 'live' ORDER BY hostname`, pid(r))
	if dr != nil {
		for dr.Next() {
			var h string
			dr.Scan(&h)
			domains = append(domains, h)
		}
		dr.Close()
	}
	send(w, 200, map[string]any{"links": list, "domains": domains, "instance_prefix": strings.TrimSuffix(a.S.BaseURL, "/") + "/l/", "scanning": a.S.RiskKey != "",
		// the fix is a server setting, so only whoever runs the server is told it
		"scan_key_missing": a.S.RiskKey == "" && a.Staff != nil && a.Staff(r)})
}

func (a *API) stats(w http.ResponseWriter, r *http.Request) {
	l := a.owned(w, r)
	if l == nil {
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 365 {
		days = 30
	}
	since := now().AddDate(0, 0, -days)
	base := `FROM events WHERE project_id = ? AND event = '$link_click' AND timestamp >= ? AND ` + linkIDExpr + ` = ?`
	args := []any{uint64(pid(r)), since, l.ID}
	out := map[string]any{}
	if rows := a.q(r, `SELECT `+tapsWhere("NOT is_bot")+` AS clicks, count(*) FILTER (WHERE is_bot) AS bots, count(DISTINCT device_id) FILTER (WHERE NOT is_bot) AS visitors,
		`+tapsWhere(`NOT is_bot AND json_extract_string(properties, '$."$link_via"') = 'qr'`)+` AS qr,
		`+tapsWhere(`NOT is_bot AND json_extract_string(properties, '$."$link_via"') = 'whatsapp'`)+` AS whatsapp `+base, args...); len(rows) > 0 {
		for k, v := range rows[0] {
			out[k] = num(v)
		}
	}
	series := a.q(r, `SELECT strftime(date_trunc('day', timestamp), '%Y-%m-%dT00:00:00Z') AS t, `+tapCount+` AS value `+base+` AND NOT is_bot GROUP BY 1 ORDER BY 1`, args...)
	if series == nil {
		series = []store.Row{}
	}
	out["series"] = series
	// clicks whose country, device or browser is not known count as "Unknown", so each card adds
	// up to the total
	unknown := func(col string) string {
		return "CASE WHEN coalesce(" + col + ", '') = '' THEN 'Unknown' ELSE " + col + " END"
	}
	for name, expr := range map[string]string{"countries": unknown("country_code"), "devices": unknown("device_type"), "browsers": unknown("browser"), "referrers": "CASE WHEN referrer_domain = '' THEN '(direct)' ELSE referrer_domain END"} {
		rows := a.q(r, `SELECT `+expr+` AS key, `+tapCount+` AS n `+base+` AND NOT is_bot GROUP BY 1 ORDER BY n DESC LIMIT 8`, args...)
		if rows == nil {
			rows = []store.Row{}
		}
		out[name] = rows
	}
	send(w, 200, out)
}

/* ── domains (30.4): one DNS record, verified by lookup ── */

var hostRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$`)

func (a *API) listDomains(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db().QueryContext(r.Context(), `SELECT hostname, state, verify_method, verify_token, coalesce(error,''), created_at FROM link_domains WHERE project_id = ? ORDER BY created_at`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Domains could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var h, st, m, tok, e, c string
		rows.Scan(&h, &st, &m, &tok, &e, &c)
		row := map[string]any{"hostname": h, "state": st, "record": a.record(h, m, tok), "error": e, "created_at": c}
		var ts string
		var te sql.NullString
		if a.db().QueryRowContext(r.Context(), `SELECT state, error FROM tls_status WHERE hostname = ?`, h).Scan(&ts, &te) == nil {
			row["https"] = map[string]string{"state": ts, "message": te.String}
		}
		out = append(out, row)
	}
	send(w, 200, map[string]any{"domains": out, "instance_prefix": strings.TrimSuffix(a.S.BaseURL, "/") + "/l/"})
}

func (a *API) record(h, method, tok string) map[string]string {
	if method == "txt" {
		return map[string]string{"type": "TXT", "name": "_platform-verify." + h, "value": tok}
	}
	return map[string]string{"type": "CNAME", "name": h, "value": a.S.instanceHost()}
}

func (a *API) addDomain(w http.ResponseWriter, r *http.Request) {
	var b struct{ Hostname string }
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&b)
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(b.Hostname, "https://"), "http://"))), "/")
	if !hostRe.MatchString(h) {
		send(w, 400, problem("invalid_domain", "Type a domain you own, like go.yourshop.com.", "hostname"))
		return
	}
	method := "cname"
	if strings.Count(h, ".") == 1 {
		method = "txt"
	}
	tok := "platform-verify=" + randomSlug(22)
	if _, err := a.db().ExecContext(r.Context(), `INSERT INTO link_domains (hostname, project_id, state, verify_method, verify_token, created_at) VALUES (?, ?, 'pending', ?, ?, ?)`, h, pid(r), method, tok, iso(now())); err != nil {
		send(w, 400, problem("invalid_domain", "That domain is already added.", "hostname"))
		return
	}
	send(w, 201, map[string]any{"hostname": h, "record": a.record(h, method, tok)})
}

func (a *API) checkDomain(w http.ResponseWriter, r *http.Request) {
	h := r.PathValue("host")
	var method, tok string
	var p int64
	if a.db().QueryRowContext(r.Context(), `SELECT project_id, verify_method, verify_token FROM link_domains WHERE hostname = ?`, h).Scan(&p, &method, &tok) != nil || p != pid(r) {
		send(w, 404, problem("not_found", "That domain is not on this project."))
		return
	}
	ok, msg := a.verify(r.Context(), h, method, tok)
	state := "pending"
	if ok {
		state = "live"
	}
	a.db().ExecContext(r.Context(), `UPDATE link_domains SET state = ?, last_checked_at = ?, error = ? WHERE hostname = ?`, state, iso(now()), nullIf(msg), h)
	a.S.reloadDomains(r.Context())
	send(w, 200, map[string]any{"live": ok, "message": msg})
}

func (a *API) verify(ctx context.Context, host, method, token string) (bool, string) {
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
		return false, "Waiting for your DNS change. It can take a few minutes, sometimes an hour."
	}
	if strings.TrimSuffix(strings.ToLower(cname), ".") == a.S.instanceHost() {
		return true, ""
	}
	return false, "It points to " + strings.TrimSuffix(cname, ".") + ", not to " + a.S.instanceHost() + "."
}

func (a *API) removeDomain(w http.ResponseWriter, r *http.Request) {
	a.db().ExecContext(r.Context(), `DELETE FROM link_domains WHERE hostname = ? AND project_id = ?`, r.PathValue("host"), pid(r))
	a.S.reloadDomains(r.Context())
	send(w, 200, map[string]bool{"ok": true})
}
