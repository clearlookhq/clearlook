package status

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/clientip"
	"github.com/clearlookhq/clearlook/internal/errpage"
	"github.com/clearlookhq/clearlook/internal/mailtpl"
	"github.com/clearlookhq/clearlook/internal/quota"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/notify"
	"github.com/clearlookhq/clearlook/internal/store"
)

type Service struct {
	Meta    store.MetaStore
	Sealer  *notify.Sealer
	Mail    notify.SMTP
	BaseURL string // where the app is reached; default page links are BaseURL/status/{slug}
	// Shared: the shared free instance; pages say so and carry a report link (PRD 34.4.7)
	Shared bool
	// UserID says who is signed in, for the audit log
	UserID func(*http.Request) int64
	// Evidence is the private side of an incident (IN-5): releases, errors and visitors in its window
	Evidence func(ctx context.Context, projectID int64, from, to time.Time) (any, error)

	mu      sync.RWMutex
	bySlug  map[string]*Files
	byHost  map[string]*Files
	pending map[int64]bool
	wake    chan struct{}
	fails   sync.Map // ip → []time.Time for password attempts
}

func (s *Service) db() *sql.DB { return s.Meta.DB() }

func (s *Service) base(slug string) string {
	return strings.TrimSuffix(s.BaseURL, "/") + "/status/" + slug
}

// Touch asks for the project's pages to be rendered again (debounced 2 s).
func (s *Service) Touch(projectID int64) {
	s.mu.Lock()
	if s.pending == nil {
		s.pending = map[int64]bool{}
	}
	s.pending[projectID] = true
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run renders on change and every 2 minutes, so generated_at stays fresh and day bars roll over.
func (s *Service) Run(ctx context.Context) {
	if s.Shared {
		sharedNotice = strings.TrimSuffix(s.BaseURL, "/") + "/_pl/report?link="
	}
	s.wake = make(chan struct{}, 1)
	s.renderAll(ctx)
	full := time.NewTicker(2 * time.Minute)
	defer full.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-full.C:
			s.renderAll(ctx)
		case <-s.wake:
			select {
			case <-time.After(2 * time.Second):
			case <-ctx.Done():
				return
			}
			s.mu.Lock()
			projects := s.pending
			s.pending = map[int64]bool{}
			s.mu.Unlock()
			for p := range projects {
				s.renderProject(ctx, p)
			}
		}
	}
}

func (s *Service) renderAll(ctx context.Context) {
	rows, err := s.db().QueryContext(ctx, `SELECT id FROM status_pages`)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		s.RenderPage(ctx, id)
	}
}

func (s *Service) renderProject(ctx context.Context, projectID int64) {
	rows, err := s.db().QueryContext(ctx, `SELECT id FROM status_pages WHERE project_id = ?`, projectID)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	for _, id := range ids {
		s.RenderPage(ctx, id)
	}
}

// RenderPage renders one page and swaps it into the in-memory table.
func (s *Service) RenderPage(ctx context.Context, id string) (*Files, error) {
	snap, err := load(ctx, s.db(), id)
	if err != nil {
		s.drop(id)
		return nil, err
	}
	f, err := render(snap, s.base(snap.Page.Slug))
	if err != nil {
		slog.Error("status: render failed", "page", id, "err", err)
		return nil, err
	}
	s.mu.Lock()
	if s.bySlug == nil {
		s.bySlug, s.byHost = map[string]*Files{}, map[string]*Files{}
	}
	for k, v := range s.bySlug {
		if v.PageID == id {
			delete(s.bySlug, k)
		}
	}
	for k, v := range s.byHost {
		if v.PageID == id {
			delete(s.byHost, k)
		}
	}
	s.bySlug[f.Slug] = f
	for _, h := range f.Domains {
		s.byHost[h] = f
	}
	s.mu.Unlock()
	return f, nil
}

func (s *Service) drop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.bySlug {
		if v.PageID == id {
			delete(s.bySlug, k)
		}
	}
	for k, v := range s.byHost {
		if v.PageID == id {
			delete(s.byHost, k)
		}
	}
}

/* ── public serving: bytes from memory, no database on the request path ── */

// Public serves /status/{slug}[/file] and, for verified custom domains, the whole host.
func (s *Service) Public(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := strings.ToLower(r.Host)
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		s.mu.RLock()
		byHost := s.byHost[host]
		s.mu.RUnlock()
		if byHost != nil {
			s.serve(w, r, byHost, strings.TrimPrefix(r.URL.Path, "/"), "")
			return
		}
		if rest, ok := strings.CutPrefix(r.URL.Path, "/status/"); ok {
			slug, file, _ := strings.Cut(rest, "/")
			s.mu.RLock()
			f := s.bySlug[slug]
			s.mu.RUnlock()
			if f == nil {
				errpage.Write(w, 404, errpage.Page{Art: errpage.NotFound, Title: "This status page does not exist", Body: "Check the address, or ask the team for the right link."})
				return
			}
			s.serve(w, r, f, file, "/status/"+slug)
			return
		}
		next.ServeHTTP(w, r)
	})
}

var pathOK = regexp.MustCompile(`^(index\.html|status\.json|feed\.atom|feed\.rss|badge\.svg|badge/cmp_[a-z0-9]+\.svg)?$`)

func (s *Service) serve(w http.ResponseWriter, r *http.Request, f *Files, file, prefix string) {
	switch file {
	case "subscribe":
		s.subscribe(w, r, f, prefix)
		return
	case "confirm", "unsubscribe":
		s.confirm(w, r, f, file)
		return
	case "unlock":
		s.unlock(w, r, f, prefix)
		return
	}
	if !pathOK.MatchString(file) {
		errpage.Write(w, 404, errpage.Page{Art: errpage.NotFound, Title: "Nothing here", Body: "This status page has no such file.", Button: &errpage.Button{Label: "Open the status page", Href: prefix + "/"}})
		return
	}
	if file == "" {
		file = "index.html"
	}
	if f.Protected && !s.unlocked(r, f) {
		if file == "index.html" {
			w.Header().Set("Cache-Control", "private, no-store")
			gate(w, f, prefix, "")
			return
		}
		errpage.Write(w, 401, errpage.Page{Art: errpage.Lock, Title: "This status page is private", Body: "Open it and enter the password first.", Button: &errpage.Button{Label: "Open the status page", Href: prefix + "/"}})
		return
	}
	body, ok := f.Body[file]
	if !ok {
		errpage.Write(w, 404, errpage.Page{Art: errpage.NotFound, Title: "Nothing here", Body: "This status page has no such file.", Button: &errpage.Button{Label: "Open the status page", Href: prefix + "/"}})
		return
	}
	if f.Protected {
		w.Header().Set("Cache-Control", "private, no-store")
	} else {
		// any CDN or browser keeps serving the last copy for a day if we go down (27.8)
		w.Header().Set("Cache-Control", "public, max-age=30, stale-while-revalidate=300, stale-if-error=86400")
	}
	if file == "status.json" || strings.HasSuffix(file, ".svg") {
		w.Header().Set("Access-Control-Allow-Origin", "*")
	}
	w.Header().Set("Content-Type", f.Type[file])
	w.Header().Set("ETag", f.ETag[file])
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Header.Get("If-None-Match") == f.ETag[file] {
		w.WriteHeader(304)
		return
	}
	w.Write(body)
}

/* ── password pages: one password, a 30 day cookie signed with the instance key ── */

func (s *Service) cookieValue(f *Files) string {
	return hex.EncodeToString(s.Sealer.MAC("status-page", []byte(f.PageID+"|"+f.PasswordHash)))
}

func (s *Service) unlocked(r *http.Request, f *Files) bool {
	c, err := r.Cookie("sp_" + f.PageID)
	return err == nil && hmac.Equal([]byte(c.Value), []byte(s.cookieValue(f)))
}

func (s *Service) unlock(w http.ResponseWriter, r *http.Request, f *Files, prefix string) {
	if r.Method != http.MethodPost || !f.Protected {
		http.Redirect(w, r, prefix+"/", 303)
		return
	}
	ip := clientIP(r)
	now := time.Now()
	var recent []time.Time
	if v, ok := s.fails.Load(ip); ok {
		for _, t := range v.([]time.Time) {
			if now.Sub(t) < 15*time.Minute {
				recent = append(recent, t)
			}
		}
	}
	if len(recent) >= 10 {
		gate(w, f, prefix, "Too many tries. Try again in 15 minutes.")
		return
	}
	if !auth.VerifyPassword(f.PasswordHash, r.FormValue("password")) {
		s.fails.Store(ip, append(recent, now))
		gate(w, f, prefix, "That password is not right.")
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "sp_" + f.PageID, Value: s.cookieValue(f), Path: "/", HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteLaxMode, MaxAge: 30 * 86400})
	http.Redirect(w, r, prefix+"/", 303)
}

var gateTpl = template.Must(template.New("g").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>Status</title>
<style>body{margin:0;min-height:100dvh;display:grid;place-items:center;background:#fff;color:#111;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif;-webkit-font-smoothing:antialiased}
main{width:min(360px,calc(100% - 32px))}h1{font-size:18px;margin:0 0 4px}p{color:#555;margin:0 0 16px}form{display:flex;gap:8px}
input{flex:1;font:inherit;padding:9px 12px;border:0;border-radius:8px;box-shadow:inset 0 0 0 1px #e5e7eb}button{border:0;border-radius:8px;background:#2563eb;color:#fff;font:inherit;font-weight:500;padding:9px 14px}
.err{color:#b91c1c;margin-top:10px}</style></head><body><main><h1>This status page is private</h1><p>Enter the password you were given.</p>
<form method="post" action="{{.Prefix}}/unlock"><input type="password" name="password" autofocus required aria-label="Password"><button>Open</button></form>{{if .Err}}<p class="err">{{.Err}}</p>{{end}}</main></body></html>`))

func gate(w http.ResponseWriter, f *Files, prefix, err string) {
	form := `<form method="post" action="` + template.HTMLEscapeString(prefix) + `/unlock"><input type="password" name="password" autofocus required aria-label="Password" placeholder="Password"><button>Open</button></form>`
	if err != "" {
		form += `<p class="err">` + template.HTMLEscapeString(err) + `</p>`
	}
	status := 200
	if err != "" {
		status = 401
	}
	errpage.Write(w, status, errpage.Page{Art: errpage.Lock, Title: "This status page is private", Body: "Enter the password you were given.", Extra: template.HTML(form)})
}

/* ── subscribers: email with double opt-in (48 h), one-click unsubscribe ── */

var emailRe = regexp.MustCompile(`^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$`)

var noteTpl = template.Must(template.New("n").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><title>{{.H}}</title>
<style>body{margin:0;min-height:100dvh;display:grid;place-items:center;background:#fff;color:#111;font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",sans-serif}main{width:min(420px,calc(100% - 32px))}h1{font-size:18px;margin:0 0 6px}p{color:#555;margin:0 0 16px}a{color:#2563eb}</style>
</head><body><main><h1>{{.H}}</h1><p>{{.B}}</p><a href="{{.Back}}">Back to the status page</a></main></body></html>`))

func note(w http.ResponseWriter, status int, heading, body, back string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	noteTpl.Execute(w, map[string]string{"H": heading, "B": body, "Back": back})
}

func token() (string, []byte) {
	b := make([]byte, 18)
	rand.Read(b)
	t := base64.RawURLEncoding.EncodeToString(b)
	h := sha256.Sum256([]byte(t))
	return t, h[:]
}

func (s *Service) subscribe(w http.ResponseWriter, r *http.Request, f *Files, prefix string) {
	back := prefix + "/"
	if r.Method != http.MethodPost {
		http.Redirect(w, r, back, 303)
		return
	}
	email := strings.ToLower(strings.TrimSpace(r.FormValue("email")))
	if !emailRe.MatchString(email) {
		note(w, 400, "That email address is not complete", "Go back and check it.", back)
		return
	}
	if s.Mail.URL == "" {
		note(w, 503, "Email updates are not set up here yet", "Follow the Atom or RSS feed on the status page instead.", back)
		return
	}
	tok, hash := token()
	_, err := s.db().ExecContext(r.Context(), `INSERT INTO status_subscribers (id, page_id, kind, address, token_hash, created_at) VALUES (?, ?, 'email', ?, ?, ?)
		ON CONFLICT (page_id, kind, address) DO UPDATE SET token_hash = excluded.token_hash, disabled_at = NULL`, newID("sub_"), f.PageID, email, hash, iso(now()))
	if err != nil {
		note(w, 500, "We could not save that", "Try again in a moment.", back)
		return
	}
	link := s.absolute(r, prefix) + "/confirm?t=" + tok
	var name string
	s.db().QueryRowContext(r.Context(), `SELECT name FROM status_pages WHERE id = ?`, f.PageID).Scan(&name)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		html, text := mailtpl.Render(s.BaseURL, mailtpl.Email{Preheader: "One click to start getting updates.", Label: name, Title: "Confirm status updates", Art: "envelope",
			Body:     []string{"Confirm that you want an email from " + name + " when something goes wrong, and when it is fixed."},
			Button:   &mailtpl.Button{Label: "Confirm", URL: link},
			Footnote: "The link works for 48 hours. If you did not ask for this, ignore this email."})
		notify.SendMail(ctx, s.Mail, []string{email}, "Confirm updates from "+name, text, html, nil)
	}()
	note(w, 200, "Check your email", "We sent a link to "+email+". Open it to start getting updates.", back)
}

func (s *Service) absolute(r *http.Request, prefix string) string {
	if prefix == "" {
		scheme := "https"
		if r.TLS == nil && strings.HasPrefix(s.BaseURL, "http://") {
			scheme = "http"
		}
		return scheme + "://" + r.Host
	}
	return strings.TrimSuffix(s.BaseURL, "/") + prefix
}

func (s *Service) confirm(w http.ResponseWriter, r *http.Request, f *Files, kind string) {
	sum := sha256.Sum256([]byte(r.URL.Query().Get("t")))
	var id, created string
	if s.db().QueryRowContext(r.Context(), `SELECT id, created_at FROM status_subscribers WHERE page_id = ? AND token_hash = ?`, f.PageID, sum[:]).Scan(&id, &created) != nil {
		note(w, 404, "This link does not work", "It may have been used already. Subscribe again from the status page.", "./")
		return
	}
	if kind == "unsubscribe" {
		s.db().ExecContext(r.Context(), `UPDATE status_subscribers SET disabled_at = ? WHERE id = ?`, iso(now()), id)
		note(w, 200, "You are unsubscribed", "You will not get more emails from this status page.", "./")
		return
	}
	if now().Sub(parse(created)) > 48*time.Hour {
		note(w, 410, "This link has expired", "Subscribe again from the status page.", "./")
		return
	}
	s.db().ExecContext(r.Context(), `UPDATE status_subscribers SET confirmed_at = coalesce(confirmed_at, ?) WHERE id = ?`, iso(now()), id)
	note(w, 200, "You are subscribed", "We will email you when something goes wrong and when it is fixed.", "./")
}

// tellSubscribers emails confirmed subscribers about one incident update, about 10 a second.
func (s *Service) tellSubscribers(pageID, incidentID string, u Update, title string) {
	if s.Mail.URL == "" {
		return
	}
	ctx := context.Background()
	var name, slug string
	s.db().QueryRowContext(ctx, `SELECT name, slug FROM status_pages WHERE id = ?`, pageID).Scan(&name, &slug)
	rows, err := s.db().QueryContext(ctx, `SELECT id, address FROM status_subscribers WHERE page_id = ? AND kind = 'email' AND confirmed_at IS NOT NULL AND disabled_at IS NULL`, pageID)
	if err != nil {
		return
	}
	type sub struct{ id, addr string }
	var subs []sub
	for rows.Next() {
		var x sub
		rows.Scan(&x.id, &x.addr)
		subs = append(subs, x)
	}
	rows.Close()
	page := s.base(slug)
	for _, x := range subs {
		tok, hash := token()
		s.db().ExecContext(ctx, `UPDATE status_subscribers SET token_hash = ? WHERE id = ?`, hash, x.id)
		unsub := page + "/unsubscribe?t=" + tok
		subject := fmt.Sprintf("[%s] %s: %s", name, stateWords[u.State], title)
		art := map[string]string{"resolved": "activity", "completed": "activity"}[u.State]
		if art == "" {
			art = "radar"
		}
		html, text := mailtpl.Render(s.BaseURL, mailtpl.Email{Preheader: stateWords[u.State], Label: name + " · " + stateWords[u.State], Title: title, Art: art,
			Body: strings.Split(strings.TrimSpace(u.Body), "\n\n"), Button: &mailtpl.Button{Label: "Open the status page", URL: page},
			Footnote: "You get this because you subscribed to " + name + "'s status page.", Unsub: unsub})
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		notify.SendMail(c, s.Mail, []string{x.addr}, subject, text, html, map[string]string{"List-Unsubscribe": "<" + unsub + ">", "List-Unsubscribe-Post": "List-Unsubscribe=One-Click"})
		cancel()
		time.Sleep(100 * time.Millisecond)
	}
}

/* ── automatic posts from monitors (27.4) ── */

// MonitorChanged is called when a monitor goes down or comes back. Pages bound to it re-render;
// in draft mode a draft is made for the owner to publish, in publish mode it is posted at once.
func (s *Service) MonitorChanged(ctx context.Context, projectID int64, monitorID string, down bool) {
	s.Touch(projectID)
	rows, err := s.db().QueryContext(ctx, `SELECT c.id, c.name, p.id, p.auto_post_mode FROM status_component_monitors cm JOIN status_components c ON c.id = cm.component_id JOIN status_pages p ON p.id = c.page_id WHERE cm.monitor_id = ?`, monitorID)
	if err != nil {
		return
	}
	type hit struct{ comp, name, page, mode string }
	var hits []hit
	for rows.Next() {
		var h hit
		rows.Scan(&h.comp, &h.name, &h.page, &h.mode)
		hits = append(hits, h)
	}
	rows.Close()
	for _, h := range hits {
		key := "monitor:" + monitorID
		var open, state string
		found := s.db().QueryRowContext(ctx, `SELECT id, state FROM status_incidents WHERE page_id = ? AND auto_from = ? AND state NOT IN ('resolved','completed')`, h.page, key).Scan(&open, &state) == nil
		switch {
		case down && !found && h.mode != "colour_only" && (maintenanceNow(ctx, s.db(), h.page)[h.comp] || maintenanceNow(ctx, s.db(), h.page)["*"]):
			// down inside a planned maintenance window: expected, no outage post
		case down && !found && h.mode != "colour_only":
			st := "draft"
			if h.mode == "publish" {
				st = "investigating"
			}
			id := newID("inc_")
			comps, _ := json.Marshal([]string{h.comp})
			body := "We are looking into problems with " + h.name + "."
			s.db().ExecContext(ctx, `INSERT INTO status_incidents (id, page_id, title, impact, state, components, auto_from, created_at) VALUES (?, ?, ?, 'major', ?, ?, ?, ?)`,
				id, h.page, "Problems with "+h.name, st, string(comps), key, iso(now()))
			s.db().ExecContext(ctx, `INSERT INTO status_incident_updates (id, incident_id, state, body, at) VALUES (?, ?, ?, ?, ?)`, newID("upd_"), id, map[bool]string{true: "investigating", false: "investigating"}[true], body, iso(now()))
			if st != "draft" {
				go s.tellSubscribers(h.page, id, Update{State: "investigating", Body: body}, "Problems with "+h.name)
			}
		case !down && found:
			if state == "draft" {
				// it fixed itself before anyone published: the draft is no longer news
				s.db().ExecContext(ctx, `DELETE FROM status_incidents WHERE id = ?`, open)
				continue
			}
			body := h.name + " is working again. We will keep watching it."
			s.db().ExecContext(ctx, `UPDATE status_incidents SET state = 'resolved', resolved_at = ? WHERE id = ?`, iso(now()), open)
			s.db().ExecContext(ctx, `INSERT INTO status_incident_updates (id, incident_id, state, body, at) VALUES (?, ?, 'resolved', ?, ?)`, newID("upd_"), open, body, iso(now()))
			go s.tellSubscribers(h.page, open, Update{State: "resolved", Body: body}, "Problems with "+h.name)
		}
	}
}

// EnsureDefault gives a project its first page when its first website is watched (27.10).
func (s *Service) EnsureDefault(ctx context.Context, projectID int64, monitorID, name string) {
	var n int
	s.db().QueryRowContext(ctx, `SELECT count(*) FROM status_pages WHERE project_id = ?`, projectID).Scan(&n)
	if ok, _ := quota.RoomInProject(ctx, s.db(), projectID, "status_pages"); n > 0 || !ok {
		return
	}
	pageID := newID("sp_")
	slug := s.freeSlug(ctx, name)
	if _, err := s.db().ExecContext(ctx, `INSERT INTO status_pages (id, project_id, slug, name, created_at, updated_at, published_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		pageID, projectID, slug, name, iso(now()), iso(now()), iso(now())); err != nil {
		slog.Error("status: default page", "err", err)
		return
	}
	cid := newID("cmp_")
	s.db().ExecContext(ctx, `INSERT INTO status_components (id, page_id, name, position, created_at) VALUES (?, ?, 'Website', 0, ?)`, cid, pageID, iso(now()))
	s.db().ExecContext(ctx, `INSERT INTO status_component_monitors (component_id, monitor_id) VALUES (?, ?)`, cid, monitorID)
	s.Touch(projectID)
}

var slugBad = regexp.MustCompile(`[^a-z0-9]+`)

func (s *Service) freeSlug(ctx context.Context, name string) string {
	base := strings.Trim(slugBad.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if base == "" {
		base = "status"
	}
	if len(base) > 40 {
		base = base[:40]
	}
	slug := base
	for i := 2; ; i++ {
		var one int
		if s.db().QueryRowContext(ctx, `SELECT 1 FROM status_pages WHERE slug = ?`, slug).Scan(&one) != nil {
			return slug
		}
		slug = base + "-" + strconv.Itoa(i)
	}
}

// clientIP is the address the request came from; forwarding headers count only from a trusted proxy
func clientIP(r *http.Request) string { return clientip.Of(r) }

// PageFor names the status page served at an address (its own domain, or /status/{slug}), or "".
func (s *Service) PageFor(u *url.URL) string {
	host := strings.ToLower(u.Hostname())
	s.mu.RLock()
	defer s.mu.RUnlock()
	if f := s.byHost[host]; f != nil {
		return f.PageID
	}
	if rest, ok := strings.CutPrefix(u.Path, "/status/"); ok {
		slug, _, _ := strings.Cut(rest, "/")
		if f := s.bySlug[slug]; f != nil {
			return f.PageID
		}
	}
	return ""
}

// Rerender renders every page of a project again now (after a takedown or a suspension).
func (s *Service) Rerender(ctx context.Context, projectID int64) { s.renderProject(ctx, projectID) }
