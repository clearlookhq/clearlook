package links

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

/* ─────────────────────────────────────────────────────────
 * WHERE LINKS MAY GO + HOW FAST THEY'RE MADE (Deep Links PRD DL-6)
 *   S1  the project's list of places its links may send people:
 *       long links follow only these (fdl.go), and app pages may
 *       fall back to them
 *   S2  no cloaking: an app link's Android, iPhone, iPad and computer
 *       pages sit on the same site as its main page, a store, or a
 *       place on the list; never a different site per platform
 *   S5  links are made by signed-in people and keys only, at most
 *       1,000 an hour per project (PLATFORM_LINK_CREATE_PER_HOUR)
 *   S7  a project with no domain or app of its own yet gets 100
 * ───────────────────────────────────────────────────────── */

var patternRe = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

// site: the registrable domain (shop.example for m.shop.example, shop.co.uk for a.shop.co.uk)
func site(host string) string {
	if s, err := publicsuffix.EffectiveTLDPlusOne(strings.TrimPrefix(host, "*.")); err == nil {
		return s
	}
	return host
}

// listed: the project's own list only (S2 needs a place someone chose, not one a link happens to use)
func (s *Service) listed(ctx context.Context, p int64) map[string]bool {
	m := map[string]bool{}
	rows, err := s.db().QueryContext(ctx, `SELECT pattern FROM allowed_destinations WHERE project_id = ?`, p)
	if err != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var v string
		if rows.Scan(&v) == nil {
			m[v] = true
		}
	}
	return m
}

// noCloak: every platform page of an app link on the main page's site, a store or the list (S2)
func (s *Service) noCloak(ctx context.Context, p int64, dest string, la *LinkApp) error {
	if la == nil {
		return nil
	}
	main := site(hostOf(dest))
	var list map[string]bool
	for _, f := range []struct{ v, field, name string }{
		{la.Android.Fallback, "android_fallback", "Android page"},
		{la.IOS.Fallback, "ios_fallback", "iPhone page"},
		{la.IPadFallback, "ipad_fallback", "iPad page"},
		{la.DesktopFallback, "desktop_fallback", "computer page"},
	} {
		h := hostOf(f.v)
		if f.v == "" || alwaysOK[h] || site(h) == main {
			continue
		}
		if list == nil {
			list = s.listed(ctx, p)
		}
		if hostAllowed(list, h) {
			continue
		}
		return &fieldError{f.field, "The " + f.name + " is on " + h + ", a different site from " + main + ". Add " + site(h) + " under Where links may go first, so a link can't show each phone a different place."}
	}
	return nil
}

func perHour() int {
	if n, err := strconv.Atoi(os.Getenv("PLATFORM_LINK_CREATE_PER_HOUR")); err == nil && n > 0 {
		return n
	}
	return 1000
}

// roomToMake: S5 and S7. Long links (~) are counted by their own cap
func (a *API) roomToMake(ctx context.Context, p int64) (bool, string) {
	limit := perHour()
	var own int
	a.db().QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM link_domains WHERE project_id = ? AND state = 'live' AND verify_token != 'managed')
		+ (SELECT COUNT(*) FROM link_apps WHERE project_id = ? AND deleted_at IS NULL)`, p, p).Scan(&own)
	if own == 0 && limit > 100 {
		limit = 100
	}
	var n int
	a.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM links WHERE project_id = ? AND created_at > ? AND slug NOT LIKE '~%'`, p, iso(now().Add(-time.Hour))).Scan(&n)
	if n < limit {
		return true, ""
	}
	msg := "This project made " + strconv.Itoa(n) + " links in the last hour, the most for now. Try again in an hour."
	if own == 0 {
		msg += " Adding your own domain or app raises the limit to " + strconv.Itoa(perHour()) + "."
	}
	return false, msg
}

/* ── the list, in the dashboard and the API ── */

func (a *API) mountAllowed(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/link-allowed"
	mux.HandleFunc("GET "+p, guard("viewer", a.listAllowed))
	mux.HandleFunc("POST "+p, guard("admin", a.addAllowed))
	mux.HandleFunc("DELETE "+p+"/{pattern}", guard("admin", a.removeAllowed))
}

func (a *API) listAllowed(w http.ResponseWriter, r *http.Request) {
	rows, err := a.db().QueryContext(r.Context(), `SELECT pattern, verified_by, created_at FROM allowed_destinations WHERE project_id = ? ORDER BY pattern`, pid(r))
	if err != nil {
		send(w, 500, problem("internal", "Couldn't read the list."))
		return
	}
	defer rows.Close()
	out := []map[string]string{}
	for rows.Next() {
		var p, v, c string
		rows.Scan(&p, &v, &c)
		out = append(out, map[string]string{"pattern": p, "verified_by": v, "created_at": c})
	}
	// what the project's own links already use: offered, never added on its own
	var sug []string
	seen := map[string]bool{}
	for _, o := range out {
		seen[o["pattern"]] = true
	}
	srows, err := a.db().QueryContext(r.Context(), `SELECT DISTINCT destination FROM links WHERE project_id = ? AND deleted_at IS NULL AND status = 'active' AND slug NOT LIKE '~%' ORDER BY created_at DESC LIMIT 200`, pid(r))
	if err == nil {
		for srows.Next() {
			var d string
			srows.Scan(&d)
			if s := site(hostOf(d)); s != "" && !seen[s] && len(sug) < 6 {
				seen[s] = true
				sug = append(sug, s)
			}
		}
		srows.Close()
	}
	send(w, 200, map[string]any{"allowed": out, "suggested": append([]string{}, sug...)})
}

func cleanPattern(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	v = strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://")
	v, _, _ = strings.Cut(v, "/")
	return v
}

func (a *API) addAllowed(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Pattern string `json:"pattern"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
	v := cleanPattern(in.Pattern)
	if !patternRe.MatchString(v) {
		send(w, 400, problem("invalid_pattern", "Use a site like shop.example, or *.shop.example for every subdomain.", "pattern"))
		return
	}
	if _, err := publicsuffix.EffectiveTLDPlusOne(strings.TrimPrefix(v, "*.")); err != nil {
		send(w, 400, problem("invalid_pattern", "That is a whole domain ending like .com or .co.uk. Name your own site.", "pattern"))
		return
	}
	var n int
	a.db().QueryRowContext(r.Context(), `SELECT COUNT(*) FROM allowed_destinations WHERE project_id = ?`, pid(r)).Scan(&n)
	if n >= 200 {
		send(w, 400, problem("too_many", "A project can list up to 200 places.", "pattern"))
		return
	}
	a.db().ExecContext(r.Context(), `INSERT OR IGNORE INTO allowed_destinations (project_id, pattern, verified_by, created_at) VALUES (?, ?, 'manual', ?)`, pid(r), v, iso(now()))
	forgetAllowed(pid(r))
	send(w, 201, map[string]string{"pattern": v})
}

func (a *API) removeAllowed(w http.ResponseWriter, r *http.Request) {
	a.db().ExecContext(r.Context(), `DELETE FROM allowed_destinations WHERE project_id = ? AND pattern = ?`, pid(r), cleanPattern(r.PathValue("pattern")))
	forgetAllowed(pid(r))
	send(w, 200, map[string]bool{"ok": true})
}
