// Package shares: read-only links to a project's web analytics (PRD 9.12, WA-28).
//
//	link      /share/{token}: 128 random bits, public or behind a password (Argon2 hash)
//	safety    only the web analytics questions run through a link (aggregates, never a person);
//	          pages and answers carry noindex; revoking takes effect on the next request
//	password  a right password sets a signed cookie for that link, valid 24 hours; wrong ones are
//	          slowed (5 a minute per link and address)
//	embed     the same page with ?embed=1, allowed in any frame
package shares

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/clearlookhq/clearlook/internal/clientip"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/query"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/webgoals"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	DB      *sql.DB
	Events  store.EventStore
	BaseURL string
	MAC     func(purpose string, data []byte) []byte
	Who     func(*http.Request) int64

	mu    sync.Mutex
	tries map[string][]time.Time
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/shares"
	mux.HandleFunc("GET "+p, guard("viewer", a.list))
	mux.HandleFunc("POST "+p, guard("editor", a.create))
	mux.HandleFunc("DELETE "+p+"/{sid}", guard("editor", a.revoke))
	// what a link may do, signed in or not
	mux.HandleFunc("GET /api/share/{token}", a.info)
	a.mountBadges(mux)
	mux.HandleFunc("POST /api/share/{token}/unlock", a.unlock)
	mux.HandleFunc("POST /api/share/{token}/query", a.query)
	mux.HandleFunc("GET /api/share/{token}/goals", a.goals)
	mux.HandleFunc("GET /api/share/{token}/web-funnels", a.funnels)
}

/* ── managing links ── */

func (a *API) url(tok string) string { return strings.TrimSuffix(a.BaseURL, "/") + "/share/" + tok }

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.QueryContext(r.Context(), `SELECT id, token, name, password_hash IS NOT NULL, coalesce(timezone, ''), created_at FROM web_shares WHERE project_id = ? AND revoked_at IS NULL ORDER BY created_at`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Links could not be read."))
		return
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id, tok, name, tz, created string
		var pw bool
		rows.Scan(&id, &tok, &name, &pw, &tz, &created)
		out = append(out, map[string]any{"id": id, "url": a.url(tok), "name": name, "has_password": pw, "timezone": tz, "created_at": created,
			"embed": `<iframe src="` + a.url(tok) + `?embed=1" width="100%" height="900" style="border:0" loading="lazy"></iframe>`})
	}
	send(w, 200, map[string]any{"shares": out})
}

func token() string {
	b := make([]byte, 16) // 128 bits
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var b struct{ Name, Password, Timezone string }
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&b)
	var tz any
	if t := strings.TrimSpace(b.Timezone); t != "" {
		if _, err := time.LoadLocation(t); err != nil || len(t) > 64 {
			send(w, 400, map[string]any{"code": "invalid_timezone", "message": "That timezone is not known.", "field": "timezone"})
			return
		}
		tz = t
	}
	name := strings.TrimSpace(b.Name)
	if name == "" {
		name = "Shared link"
	}
	if len(name) > 80 {
		name = name[:80]
	}
	var hash any
	if b.Password != "" {
		if len(b.Password) < 8 {
			send(w, 400, map[string]any{"code": "weak_password", "message": "Use at least 8 characters.", "field": "password"})
			return
		}
		hash = auth.HashPassword(b.Password)
	}
	var n int
	a.DB.QueryRowContext(r.Context(), `SELECT count(*) FROM web_shares WHERE project_id = ? AND revoked_at IS NULL`, pid(r)).Scan(&n)
	if n >= 20 {
		send(w, 400, problem("too_many", "A project can have 20 links. Revoke one first."))
		return
	}
	id, tok := "shr_"+token()[:16], token()
	var by any
	if a.Who != nil {
		if u := a.Who(r); u > 0 {
			by = u
		}
	}
	if _, err := a.DB.ExecContext(r.Context(), `INSERT INTO web_shares (id, project_id, token, name, password_hash, created_by, timezone) VALUES (?, ?, ?, ?, ?, ?, ?)`, id, pid(r), tok, name, hash, by, tz); err != nil {
		send(w, 500, problem("internal", "The link could not be made."))
		return
	}
	send(w, 201, map[string]any{"id": id, "url": a.url(tok)})
}

func (a *API) revoke(w http.ResponseWriter, r *http.Request) {
	res, _ := a.DB.ExecContext(r.Context(), `UPDATE web_shares SET revoked_at = ? WHERE id = ? AND project_id = ? AND revoked_at IS NULL`, now(), r.PathValue("sid"), pid(r))
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 404, problem("not_found", "That link does not exist."))
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

/* ── using a link ── */

type link struct {
	id, name, pwHash string
	projectID        int64
	project, tz      string
}

// find reads the link on every request, so a revoke takes effect at once.
func (a *API) find(ctx context.Context, tok string) (*link, error) {
	if len(tok) < 16 || len(tok) > 64 {
		return nil, errors.New("no link")
	}
	var l link
	var pw sql.NullString
	err := a.DB.QueryRowContext(ctx, `SELECT s.id, s.name, s.password_hash, s.project_id, p.name, coalesce(s.timezone, p.timezone) FROM web_shares s JOIN projects p ON p.id = s.project_id
		WHERE s.token = ? AND s.revoked_at IS NULL`, tok).Scan(&l.id, &l.name, &pw, &l.projectID, &l.project, &l.tz)
	if err != nil {
		return nil, err
	}
	l.pwHash = pw.String
	return &l, nil
}

func (a *API) cookieName(l *link) string { return "psh_" + l.id[4:] }

// unlocked: no password, or a valid signed cookie for this link (and this password, so changing it locks old cookies out)
func (a *API) unlocked(r *http.Request, l *link) bool {
	if l.pwHash == "" {
		return true
	}
	c, err := r.Cookie(a.cookieName(l))
	if err != nil {
		return false
	}
	exp, sig, ok := strings.Cut(c.Value, ".")
	if !ok {
		return false
	}
	t, err := strconv.ParseInt(exp, 10, 64)
	if err != nil || time.Now().Unix() > t {
		return false
	}
	want := hex.EncodeToString(a.MAC("share", []byte(l.id+"|"+l.pwHash+"|"+exp)))
	return hmac.Equal([]byte(sig), []byte(want))
}

func (a *API) withLink(w http.ResponseWriter, r *http.Request) *link {
	l, err := a.find(r.Context(), r.PathValue("token"))
	if err != nil {
		send(w, 404, problem("not_found", "This link does not exist or was turned off."))
		return nil
	}
	return l
}

func (a *API) info(w http.ResponseWriter, r *http.Request) {
	l := a.withLink(w, r)
	if l == nil {
		return
	}
	// the link's name is the owner's label ("Only you see it"), so visitors never get it
	out := map[string]any{"needs_password": !a.unlocked(r, l)}
	if a.unlocked(r, l) {
		out["project"] = map[string]any{"id": l.projectID, "name": l.project, "timezone": l.tz}
	}
	send(w, 200, out)
}

// clientIP is the address the request came from; forwarding headers count only from a trusted proxy
func clientIP(r *http.Request) string { return clientip.Of(r) }

func (a *API) unlock(w http.ResponseWriter, r *http.Request) {
	l := a.withLink(w, r)
	if l == nil {
		return
	}
	key := l.id + "|" + clientIP(r)
	a.mu.Lock()
	if a.tries == nil {
		a.tries = map[string][]time.Time{}
	}
	recent := a.tries[key][:0]
	for _, t := range a.tries[key] {
		if time.Since(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	a.tries[key] = recent
	slow := len(recent) >= 5
	a.mu.Unlock()
	if slow {
		send(w, 429, problem("too_many_tries", "Too many tries. Wait a minute, then try again."))
		return
	}
	var b struct{ Password string }
	json.NewDecoder(io.LimitReader(r.Body, 1<<10)).Decode(&b)
	if l.pwHash == "" || !auth.VerifyPassword(l.pwHash, b.Password) {
		a.mu.Lock()
		a.tries[key] = append(a.tries[key], time.Now())
		a.mu.Unlock()
		send(w, 401, problem("wrong_password", "That password is not right."))
		return
	}
	exp := strconv.FormatInt(time.Now().Add(24*time.Hour).Unix(), 10)
	sig := hex.EncodeToString(a.MAC("share", []byte(l.id+"|"+l.pwHash+"|"+exp)))
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(l), Value: exp + "." + sig, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(a.BaseURL, "https://"), SameSite: http.SameSiteLaxMode, MaxAge: 86400})
	send(w, 200, map[string]bool{"ok": true})
}

// only the web analytics questions: aggregates, never a person
var allowed = map[string]bool{"web_overview": true, "web_series": true, "web_buckets": true, "web_breakdown": true, "web_live": true, "web_goals": true, "web_funnel": true, "web_contacts": true, "web_reading": true}

func (a *API) query(w http.ResponseWriter, r *http.Request) {
	l := a.withLink(w, r)
	if l == nil {
		return
	}
	if !a.unlocked(r, l) {
		send(w, 401, problem("password_needed", "This link needs its password."))
		return
	}
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	spec, err := query.Parse(raw)
	if err != nil || !allowed[spec.Kind] {
		send(w, 400, problem("invalid_query", "A shared link shows the web analytics page only."))
		return
	}
	if spec.Kind == "web_goals" { // the project's own goals, never ones a visitor makes up
		gs, err := webgoals.List(a.DB, l.projectID)
		if err != nil || len(gs) == 0 {
			send(w, 200, map[string]any{"results": [][]store.Row{{}, {}}})
			return
		}
		spec.Goals = gs
	}
	if spec.Kind == "web_funnel" { // steps must be the project's own goals, in the order asked
		gs, _ := webgoals.List(a.DB, l.projectID)
		byID := map[string]webgoals.Goal{}
		for _, g := range gs {
			byID[g.ID] = g
		}
		for i, g := range spec.Goals {
			own, ok := byID[g.ID]
			if !ok {
				send(w, 400, problem("invalid_query", "A funnel step is not one of this project's goals."))
				return
			}
			spec.Goals[i] = own
		}
	}
	spec.PathRules = webgoals.PathRules(a.DB, l.projectID)
	spec.RolledUntil, spec.RolledTZ = query.Rolled(a.DB, l.projectID, "production")
	plans, err := query.Compile(spec, store.Scope{ProjectID: l.projectID, Environment: "production"})
	if err != nil {
		send(w, 400, problem("invalid_query", "That question could not be read."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	res, err := a.Events.Query(ctx, plans, store.Limits{Timeout: 30 * time.Second, MaxRows: 10000})
	if err != nil {
		send(w, 500, problem("query_failed", "This could not be answered right now."))
		return
	}
	send(w, 200, map[string]any{"results": res, "computed_at": time.Now().UTC().Format(time.RFC3339)})
}

func (a *API) goals(w http.ResponseWriter, r *http.Request) {
	l := a.withLink(w, r)
	if l == nil {
		return
	}
	if !a.unlocked(r, l) {
		send(w, 401, problem("password_needed", "This link needs its password."))
		return
	}
	gs, _ := webgoals.List(a.DB, l.projectID)
	if gs == nil {
		gs = []webgoals.Goal{}
	}
	send(w, 200, map[string]any{"goals": gs})
}

func (a *API) funnels(w http.ResponseWriter, r *http.Request) {
	l := a.withLink(w, r)
	if l == nil {
		return
	}
	if !a.unlocked(r, l) {
		send(w, 401, problem("password_needed", "This link needs its password."))
		return
	}
	fs, _ := webgoals.Funnels(a.DB, l.projectID)
	if fs == nil {
		fs = []webgoals.Funnel{}
	}
	send(w, 200, map[string]any{"funnels": fs})
}
