package links

/* ─────────────────────────────────────────────────────────
 * SELF-HEALING LINKS (Deep Links PRD A6, DL-42)
 *
 * When the daily health check (DL-26) fails, the cause is found and one fix is proposed. Nothing
 * changes until a person applies it (in the app, the API, or an agent after the person says yes);
 * every applied fix can be undone. A fix nobody applied closes on its own when the check passes.
 *
 *   cause                         fix
 *   page removed, site down,      switch_page: send taps to a page that works (the link's own
 *   name gone, cert expired       fallback, or the site's home page) until it's back; when the
 *                                 old page answers again, offer to switch back
 *   screen removed from the app   switch_route: the nearest screen the app still has
 *   app gone from a store         add_fallbacks: people without the app get each link's web page
 *   association file changed      recheck, with what phones get against what this server serves
 *   cert on the app's domain      recheck, after pointing the domain straight here
 *   anything else                 manual: the exact step, from the check
 *
 *   GET  /api/projects/{id}/link-repairs?state=open|applied|closed   viewer
 *   POST /api/projects/{id}/link-repairs/{rid}  {action: apply|dismiss|undo}   editor
 * ───────────────────────────────────────────────────────── */

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/clearlookhq/clearlook/internal/routemap"
)

// Repair is one diagnosed failure with its proposed fix.
type Repair struct {
	ID        string     `json:"id"`
	Subject   string     `json:"subject"`
	LinkID    string     `json:"link_id,omitempty"`
	AppID     string     `json:"app_id,omitempty"`
	Name      string     `json:"name"` // the link's short name or the app's name
	Check     string     `json:"check"`
	Cause     string     `json:"cause"`
	State     string     `json:"state"`
	Title     string     `json:"title"`
	Diagnosis string     `json:"diagnosis"`
	Evidence  []Evidence `json:"evidence"`
	Fix       RepairFix  `json:"fix"`
	Back      bool       `json:"back,omitempty"`
	CreatedAt string     `json:"created_at"`
	UpdatedAt string     `json:"updated_at"`
	DecidedAt string     `json:"decided_at,omitempty"`
}

// Evidence is one thing looked at, and what was seen.
type Evidence struct {
	What string `json:"what"`
	Saw  string `json:"saw"`
	OK   bool   `json:"ok"`
}

type RepairFix struct {
	Kind   string `json:"kind"` // switch_page | switch_route | add_fallbacks | recheck | manual
	Title  string `json:"title"`
	Detail string `json:"detail"`
	// what applying does, for switch_page and switch_route
	Field string `json:"field,omitempty"` // destination | android_fallback | ios_fallback | ipad_fallback | desktop_fallback
	From  string `json:"from,omitempty"`
	To    string `json:"to,omitempty"`
	// add_fallbacks: which platform and how many links
	Platform string `json:"platform,omitempty"`
	Links    int    `json:"links,omitempty"`
	// can it be applied here (manual fixes are done elsewhere)
	Applies bool `json:"applies"`
}

var pageCauses = map[string]bool{"page_missing": true, "site_failing": true, "dns_gone": true, "cert_expired": true, "cert_name": true, "cert": true}

var fieldNames = map[string]string{"destination": "destination", "android_fallback": "Android fallback page", "ios_fallback": "iPhone fallback page", "ipad_fallback": "iPad page", "desktop_fallback": "computer page"}

// heal diagnoses each failed check of the subjects just kept, and closes fixes whose checks pass
func (h *Health) heal(ctx context.Context, project int64, subs []*subject) {
	for _, x := range subs {
		failing := map[string]bool{}
		if x.state() != healthWait {
			for _, c := range x.checks {
				if c.State != healthFail {
					continue
				}
				failing[c.ID] = true
				if r := h.diagnose(ctx, x, c); r != nil {
					h.propose(ctx, project, x.key, r)
				}
			}
		}
		if x.state() == healthWait {
			continue
		}
		// a proposal whose check passes now closes on its own
		rows, err := h.S.db().QueryContext(ctx, `SELECT id, check_id FROM link_repairs WHERE project_id = ? AND subject = ? AND state = 'proposed'`, project, x.key)
		if err != nil {
			continue
		}
		var done []string
		for rows.Next() {
			var id, check string
			if rows.Scan(&id, &check) == nil && !failing[check] {
				done = append(done, id)
			}
		}
		rows.Close()
		for _, id := range done {
			h.S.db().ExecContext(ctx, `UPDATE link_repairs SET state = 'resolved', updated_at = ? WHERE id = ?`, iso(now()), id)
		}
	}
	h.backAgain(ctx, project)
}

// propose keeps one open proposal per subject and check, refreshing it while the cause holds
func (h *Health) propose(ctx context.Context, project int64, key string, r *Repair) {
	ev, _ := json.Marshal(r.Evidence)
	fx, _ := json.Marshal(r.Fix)
	at := iso(now())
	var id, cause string
	err := h.S.db().QueryRowContext(ctx, `SELECT id, cause FROM link_repairs WHERE project_id = ? AND subject = ? AND check_id = ? AND state = 'proposed'`, project, key, r.Check).Scan(&id, &cause)
	if err == nil {
		h.S.db().ExecContext(ctx, `UPDATE link_repairs SET cause = ?, title = ?, diagnosis = ?, evidence_json = ?, fix_kind = ?, fix_title = ?, fix_detail = ?, fix_json = ?, updated_at = ? WHERE id = ?`,
			r.Cause, r.Title, r.Diagnosis, string(ev), r.Fix.Kind, r.Fix.Title, r.Fix.Detail, string(fx), at, id)
		return
	}
	h.S.db().ExecContext(ctx, `INSERT INTO link_repairs (id, project_id, subject, check_id, cause, state, title, diagnosis, evidence_json, fix_kind, fix_title, fix_detail, fix_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'proposed', ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		newID("rep_"), project, key, r.Check, r.Cause, r.Title, r.Diagnosis, string(ev), r.Fix.Kind, r.Fix.Title, r.Fix.Detail, string(fx), at, at)
}

/* ── finding the cause ── */

func (h *Health) diagnose(ctx context.Context, x *subject, c checkResult) *Repair {
	r := &Repair{Check: c.ID, Cause: c.Cause}
	if r.Cause == "" {
		r.Cause = "other"
	}
	switch {
	case x.link != nil && c.ID == "route":
		h.diagnoseRoute(ctx, x.link, c, r)
	case x.link != nil && fieldNames[c.ID] != "":
		h.diagnosePage(ctx, x, c, r)
	case x.app != nil && (c.ID == "play_store" || c.ID == "app_store"):
		h.diagnoseStore(ctx, x.app, c, r)
	case x.app != nil && (c.ID == "apple_file" || c.ID == "android_file"):
		h.diagnoseFile(ctx, x.app, c, r)
	default:
		r.Title = first(c.Title, "A check failed")
		r.Diagnosis = c.Detail
		r.Fix = RepairFix{Kind: "manual", Title: "Fix it where it lives", Detail: c.Detail}
	}
	return r
}

func pageOf(l *Link, field string) string {
	switch field {
	case "destination":
		return l.Destination
	}
	if l.App == nil {
		return ""
	}
	switch field {
	case "android_fallback":
		return l.App.Android.Fallback
	case "ios_fallback":
		return l.App.IOS.Fallback
	case "ipad_fallback":
		return l.App.IPadFallback
	case "desktop_fallback":
		return l.App.DesktopFallback
	}
	return ""
}

var causeTitle = map[string]string{
	"page_missing": "%s was removed", "site_failing": "the site behind %s is failing", "dns_gone": "%s's domain no longer exists",
	"cert_expired": "the certificate for %s expired", "cert_name": "%s has the wrong certificate", "cert": "%s's certificate is refused",
}

// a page a person lands on is broken: find a page that works and offer to send taps there
func (h *Health) diagnosePage(ctx context.Context, x *subject, c checkResult, r *Repair) {
	l := x.link
	from := pageOf(l, c.ID)
	u, _ := url.Parse(from)
	host := from
	if u != nil && u.Host != "" {
		host = u.Host
	}
	r.Title = fmt.Sprintf("The %s is broken: ", fieldNames[c.ID]) + fmt.Sprintf(first(causeTitle[c.Cause], "%s doesn't open"), host)
	r.Diagnosis = c.Detail
	r.Evidence = append(r.Evidence, Evidence{"The " + fieldNames[c.ID], from + ": " + c.Detail, false})
	var to, why string
	// the link's other pages that passed this run
	for _, o := range x.checks {
		if o.State != healthOK || fieldNames[o.ID] == "" || o.ID == c.ID {
			continue
		}
		if p := pageOf(l, o.ID); p != "" && p != from && strings.HasPrefix(p, "http") {
			to, why = p, "the link's own "+fieldNames[o.ID]+", which opens"
			r.Evidence = append(r.Evidence, Evidence{"The " + fieldNames[o.ID], p + " opens", true})
			break
		}
	}
	// a removed page on a site that is up: the site's home page
	if to == "" && c.Cause == "page_missing" && u != nil {
		home := u.Scheme + "://" + u.Host + "/"
		if home != from {
			hc := h.page(ctx, home)
			r.Evidence = append(r.Evidence, Evidence{"The site's home page", home + map[bool]string{true: " opens", false: ": " + hc.Detail}[hc.State == healthOK], hc.State == healthOK})
			if hc.State == healthOK {
				to, why = home, "the site's home page, which opens"
			}
		}
	}
	if to == "" {
		r.Fix = RepairFix{Kind: "manual", Title: "Fix the page, or point the link elsewhere", Detail: c.Detail +
			" No other page of this link opens, so there is nothing safe to switch to: change the " + fieldNames[c.ID] + " under Links."}
		return
	}
	r.Fix = RepairFix{Kind: "switch_page", Applies: true, Field: c.ID, From: from, To: to,
		Title:  "Send taps to " + to + " until it's back",
		Detail: "The link's " + fieldNames[c.ID] + " becomes " + to + " (" + why + "). Nothing else changes. When " + host + " answers again you'll be offered to switch back, and undo puts it back at once."}
}

// a screen the link opens is gone from the app: the nearest screen it still has
func (h *Health) diagnoseRoute(ctx context.Context, l *Link, c checkResult, r *Repair) {
	app := h.S.appsNow().get(l.App.AppID)
	u, err := url.Parse(l.Destination)
	if app == nil || err != nil {
		return
	}
	m, _ := h.S.routeMap(ctx, app.ID)
	r.Title = u.Path + " is no longer a screen in " + app.Name
	r.Diagnosis = c.Detail
	r.Evidence = append(r.Evidence, Evidence{"The link opens", u.Path, false})
	if m != nil {
		r.Evidence = append(r.Evidence, Evidence{"The app's screens (from " + sourceName[m.Source] + ")", strings.Join(clipList(m.Paths(), 8), ", "), true})
	}
	best := ""
	if m != nil {
		best = nearestRoute(*m, u.Path)
	}
	if best == "" {
		r.Fix = RepairFix{Kind: "manual", Title: "Put the screen back, or point the link at another",
			Detail: "No screen in " + app.Name + " is close to " + u.Path + ". Either add the screen back in the app's code (then run platform links routes in the app's folder), or change where the link goes under Links."}
		return
	}
	nu := *u
	nu.Path, nu.RawPath = best, ""
	to := nu.String()
	r.Fix = RepairFix{Kind: "switch_route", Applies: true, Field: "destination", From: l.Destination, To: to,
		Title:  "Open " + best + " instead",
		Detail: "The link opens " + best + ", the closest screen " + app.Name + " still has; the rest of its address stays. If the screen was removed by mistake, put it back in the app's code instead (then run platform links routes) and dismiss this. Undo puts the old path back."}
}

// nearestRoute: a route with as many parts as the path, each part the same, a placeholder, or a
// near spelling (product ↔ products); "" when nothing is close
func nearestRoute(m routemap.Map, path string) string {
	want := strings.Split(strings.Trim(path, "/"), "/")
	best, score := "", 0
	for _, rt := range m.Routes {
		parts := strings.Split(strings.Trim(rt.Path, "/"), "/")
		if len(parts) != len(want) || rt.Path == "/" {
			continue
		}
		s, out := 0, make([]string, len(parts))
		ok := true
		for i, p := range parts {
			switch {
			case p == want[i]:
				s += 3
				out[i] = p
			case strings.HasPrefix(p, ":") || strings.HasPrefix(p, "[") || p == "*":
				s++
				out[i] = want[i]
			case near(p, want[i]):
				s += 2
				out[i] = p
			default:
				ok = false
			}
		}
		if ok && s > score && s > len(parts) { // at least one part has to be more than a placeholder
			best, score = "/"+strings.Join(out, "/"), s
		}
	}
	return best
}

// near: one or two letters apart (a plural, a typo, a renamed tab)
func near(a, b string) bool {
	if a == "" || b == "" || a[0] != b[0] {
		return false
	}
	la, lb := len(a), len(b)
	if la-lb > 2 || lb-la > 2 {
		return false
	}
	prev := make([]int, lb+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		cur := make([]int, lb+1)
		cur[0] = i
		for j := 1; j <= lb; j++ {
			d := 1
			if a[i-1] == b[j-1] {
				d = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+d)
		}
		prev = cur
	}
	return prev[lb] <= 2
}

// the app is gone from a store: people without it get each link's web page instead
func (h *Health) diagnoseStore(ctx context.Context, x *App, c checkResult, r *Repair) {
	platform, store := "android", "Google Play"
	if c.ID == "app_store" {
		platform, store = "ios", "the App Store"
	}
	n := len(h.S.linksWithoutFallback(ctx, x, platform))
	r.Title = x.Name + " is gone from " + store
	r.Diagnosis = c.Detail
	r.Evidence = []Evidence{{"The store page", map[string]string{"android": playURL(x.AndroidPackage, ""), "ios": appStoreURL(x.IOSAppStoreID, nil)}[platform] + " answers not found", false},
		{"Links with no " + map[string]string{"android": "Android", "ios": "iPhone"}[platform] + " fallback", fmt.Sprint(n), n == 0}}
	if n == 0 {
		r.Fix = RepairFix{Kind: "manual", Title: "Fix the store details", Detail: "Every link already has a fallback page, so nobody lands on the missing store page. " + c.Detail}
		return
	}
	r.Fix = RepairFix{Kind: "add_fallbacks", Applies: true, Platform: platform, Links: n,
		Title: fmt.Sprintf("Send people without the app to each link's web page (%d links)", n),
		Detail: fmt.Sprintf("%d of %s's links send people without the app to %s, which has no such app. Each gets its own web page as the %s fallback instead. People with the app still open it. Undo takes the fallbacks off again. If the app was renamed, fix its details under Links › App links.",
			n, x.Name, store, map[string]string{"android": "Android", "ios": "iPhone"}[platform])}
}

// the association file phones get is wrong: compare it with what this server serves
func (h *Health) diagnoseFile(ctx context.Context, x *App, c checkResult, r *Repair) {
	path, name, build := "/.well-known/apple-app-site-association", "apple-app-site-association", appleAssociation
	if c.ID == "android_file" {
		path, name, build = "/.well-known/assetlinks.json", "assetlinks.json", assetLinks
	}
	ours := build(h.S.appsNow().on(x.Domain))
	r.Evidence = append(r.Evidence, Evidence{"What this server serves for " + x.Domain, map[bool]string{true: "lists " + x.Name, false: "nothing"}[ours != nil], ours != nil})
	switch c.Cause {
	case "cert_expired", "cert_name", "cert":
		r.Title = "Phones refuse " + x.Domain + "'s certificate"
		r.Diagnosis = c.Detail
		r.Evidence = append(r.Evidence, Evidence{"https://" + x.Domain + path, c.Detail, false})
		r.Fix = RepairFix{Kind: "recheck", Applies: true, Title: "Point " + x.Domain + " here, then check again",
			Detail: c.Detail + " This server makes and renews certificates for domains that point straight at it. Once the DNS record under Domains is in place, apply this to check again."}
		return
	}
	f := h.S.fetch(ctx, "https://"+x.Domain+path)
	saw := c.Detail
	if f.err == nil && f.status == 200 {
		saw = fmt.Sprintf("answers 200 (%s), %d bytes", first(f.ctype, "no type"), len(f.body))
	}
	r.Evidence = append(r.Evidence, Evidence{"What phones get from https://" + x.Domain + path, saw, false})
	different := f.err == nil && ours != nil && !bytes.Equal(bytes.TrimSpace(f.body), bytes.TrimSpace(ours))
	if different {
		r.Title = name + " on " + x.Domain + " changed"
		r.Diagnosis = "Phones get a different " + name + " from the one this server serves, so something in front of " + x.Domain +
			" (a CDN cache, a proxy rule, or another server) answers instead. " + c.Detail
		r.Evidence = append(r.Evidence, Evidence{"The two files", "differ", false})
		r.Fix = RepairFix{Kind: "recheck", Applies: true, Title: "Clear what answers in front of " + x.Domain + ", then check again",
			Detail: "Turn off caching and redirects for " + x.Domain + "/.well-known/* in your CDN or proxy and purge its cache, or point the domain straight at this server. Then apply this to check again. Phones read the file again within a day."}
		return
	}
	r.Title = name + " on " + x.Domain + " is wrong"
	r.Diagnosis = c.Detail
	r.Fix = RepairFix{Kind: "recheck", Applies: true, Title: "Fix it, then check again", Detail: c.Detail + " Then apply this to check again."}
}

/* ── when a switched page comes back ── */

func (h *Health) backAgain(ctx context.Context, project int64) {
	rows, err := h.S.db().QueryContext(ctx, `SELECT id, fix_json FROM link_repairs WHERE project_id = ? AND state = 'applied' AND fix_kind = 'switch_page' AND back = 0`, project)
	if err != nil {
		return
	}
	type one struct{ id, from string }
	var all []one
	for rows.Next() {
		var id, js string
		var f RepairFix
		if rows.Scan(&id, &js) == nil && json.Unmarshal([]byte(js), &f) == nil {
			all = append(all, one{id, f.From})
		}
	}
	rows.Close()
	for _, o := range all {
		if h.page(ctx, o.from).State == healthOK {
			h.S.db().ExecContext(ctx, `UPDATE link_repairs SET back = 1, updated_at = ? WHERE id = ?`, iso(now()), o.id)
		}
	}
}

/* ── applying ── */

type repairErr struct{ code, msg string }

func (e *repairErr) Error() string { return e.msg }

func (s *Service) linksWithoutFallback(ctx context.Context, x *App, platform string) []*Link {
	rows, err := s.db().QueryContext(ctx, `SELECT `+linkCols+` FROM links WHERE project_id = ? AND deleted_at IS NULL AND status = 'active' AND app LIKE ?`, x.ProjectID, `%"app_id":"`+x.ID+`"%`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*Link
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil || l.App == nil || l.App.AppID != x.ID {
			continue
		}
		if platform == "android" && l.App.Android.Fallback == "" || platform == "ios" && l.App.IOS.Fallback == "" {
			out = append(out, l)
		}
	}
	return out
}

func (s *Service) loadRepair(ctx context.Context, project int64, id string) (*Repair, string, error) {
	var r Repair
	var ev, fx string
	var undo sql.NullString
	err := s.db().QueryRowContext(ctx, `SELECT id, subject, check_id, cause, state, title, diagnosis, evidence_json, fix_json, coalesce(undo_json,''), back, created_at, updated_at, coalesce(decided_at,'')
		FROM link_repairs WHERE id = ? AND project_id = ?`, id, project).Scan(&r.ID, &r.Subject, &r.Check, &r.Cause, &r.State, &r.Title, &r.Diagnosis, &ev, &fx, &undo, &r.Back, &r.CreatedAt, &r.UpdatedAt, &r.DecidedAt)
	if err != nil {
		return nil, "", &repairErr{"not_found", "No fix called " + id + " in this project. List them with GET /api/projects/{id}/link-repairs."}
	}
	json.Unmarshal([]byte(ev), &r.Evidence)
	json.Unmarshal([]byte(fx), &r.Fix)
	if r.Evidence == nil {
		r.Evidence = []Evidence{}
	}
	if strings.HasPrefix(r.Subject, "link:") {
		r.LinkID = strings.TrimPrefix(r.Subject, "link:")
	} else {
		r.AppID = strings.TrimPrefix(r.Subject, "app:")
	}
	return &r, undo.String, nil
}

// setPage changes one page of a link and checks the new one as any change is (S3, DL-41)
func (s *Service) setPage(ctx context.Context, l *Link, field, to string) error {
	if to != "" {
		d, err := s.checkDestination(to)
		if err != nil {
			return &repairErr{"invalid_page", err.Error()}
		}
		to = d
	}
	at := iso(now())
	if field == "destination" {
		s.db().ExecContext(ctx, `UPDATE links SET destination = ?, updated_at = ? WHERE id = ?`, to, at, l.ID)
	} else {
		if l.App == nil {
			return &repairErr{"not_app_link", "The link no longer opens an app, so it has no " + fieldNames[field] + "."}
		}
		a := *l.App
		switch field {
		case "android_fallback":
			a.Android.Fallback = to
		case "ios_fallback":
			a.IOS.Fallback = to
		case "ipad_fallback":
			a.IPadFallback = to
		case "desktop_fallback":
			a.DesktopFallback = to
		}
		b, _ := json.Marshal(a)
		s.db().ExecContext(ctx, `UPDATE links SET app = ?, updated_at = ? WHERE id = ?`, string(b), at, l.ID)
	}
	s.forget(l.Domain, l.Slug)
	if to != "" {
		s.scanOne(ctx, l.ID, to)
	}
	return nil
}

func (s *Service) linkByID(ctx context.Context, project int64, id string) (*Link, error) {
	l, err := scanLink(s.db().QueryRowContext(ctx, `SELECT `+linkCols+` FROM links WHERE id = ? AND project_id = ? AND deleted_at IS NULL`, id, project))
	if err != nil {
		return nil, &repairErr{"link_gone", "The link was deleted, so there is nothing to fix. Dismiss this."}
	}
	return l, nil
}

type undoFallbacks struct {
	Platform string   `json:"platform"`
	Links    []string `json:"links"`
}

// ActRepair applies, dismisses or undoes a fix and says what happened, in words
func (h *Health) ActRepair(ctx context.Context, project int64, id, action string, by int64) (*Repair, string, error) {
	s := h.S
	r, undo, err := s.loadRepair(ctx, project, id)
	if err != nil {
		return nil, "", err
	}
	at := iso(now())
	settle := func(state, undoJSON string) {
		s.db().ExecContext(ctx, `UPDATE link_repairs SET state = ?, undo_json = coalesce(NULLIF(?, ''), undo_json), back = CASE WHEN ? = 'undone' THEN 0 ELSE back END, decided_at = ?, decided_by = ?, updated_at = ? WHERE id = ?`,
			state, undoJSON, state, at, by, at, id)
	}
	switch action {
	case "dismiss":
		if r.State != "proposed" {
			return nil, "", &repairErr{"not_open", "This fix is " + r.State + ", so there is nothing to dismiss."}
		}
		settle("dismissed", "")
		r, _, _ = s.loadRepair(ctx, project, id)
		return r, "Dismissed. The check keeps running; a new failure proposes a new fix.", nil
	case "apply":
		if r.State != "proposed" {
			return nil, "", &repairErr{"not_open", "This fix is " + r.State + ", so it can't be applied again."}
		}
		if !r.Fix.Applies {
			return nil, "", &repairErr{"manual_fix", "This fix is done outside Clearlook: " + r.Fix.Detail + " Dismiss it once done, or it closes when the check passes."}
		}
		msg := ""
		switch r.Fix.Kind {
		case "switch_page", "switch_route":
			l, err := s.linkByID(ctx, project, r.LinkID)
			if err != nil {
				return nil, "", err
			}
			if cur := pageOf(l, r.Fix.Field); cur != r.Fix.From {
				return nil, "", &repairErr{"changed", "Someone changed the link's " + fieldNames[r.Fix.Field] + " since this was proposed (it is " + first(cur, "empty") + " now). Dismiss this; the next check proposes again if needed."}
			}
			if err := s.setPage(ctx, l, r.Fix.Field, r.Fix.To); err != nil {
				return nil, "", err
			}
			msg = "Done: the link's " + fieldNames[r.Fix.Field] + " is " + r.Fix.To + " now."
		case "add_fallbacks":
			x := s.appsNow().get(r.AppID)
			if x == nil {
				return nil, "", &repairErr{"app_gone", "The app was removed, so there is nothing to fix. Dismiss this."}
			}
			field := r.Fix.Platform + "_fallback"
			var done []string
			for _, l := range s.linksWithoutFallback(ctx, x, r.Fix.Platform) {
				if !strings.HasPrefix(l.Destination, "http") {
					continue
				}
				if s.setPage(ctx, l, field, l.Destination) == nil {
					done = append(done, l.ID)
				}
			}
			b, _ := json.Marshal(undoFallbacks{r.Fix.Platform, done})
			settle("applied", string(b))
			r, _, _ = s.loadRepair(ctx, project, id)
			return r, fmt.Sprintf("Done: %d links now send people without the app to their web page.", len(done)), nil
		case "recheck":
			var subs []*subject
			if r.AppID != "" {
				x := s.appsNow().get(r.AppID)
				if x == nil {
					return nil, "", &repairErr{"app_gone", "The app was removed. Dismiss this."}
				}
				subs = []*subject{h.App(ctx, x)}
			}
			for _, x := range subs {
				for _, c := range x.checks {
					if c.ID == r.Check && c.State == healthFail {
						return nil, "", &repairErr{"still_failing", "Checked again: it still fails. " + c.Detail}
					}
				}
			}
			s.db().ExecContext(ctx, `UPDATE link_repairs SET state = 'resolved', decided_at = ?, decided_by = ?, updated_at = ? WHERE id = ?`, at, by, at, id)
			r, _, _ = s.loadRepair(ctx, project, id)
			return r, "Checked again: it passes now. Closed.", nil
		}
		settle("applied", "")
		r, _, _ = s.loadRepair(ctx, project, id)
		return r, msg, nil
	case "undo":
		if r.State != "applied" {
			return nil, "", &repairErr{"not_applied", "Only an applied fix can be undone; this one is " + r.State + "."}
		}
		switch r.Fix.Kind {
		case "switch_page", "switch_route":
			l, err := s.linkByID(ctx, project, r.LinkID)
			if err != nil {
				return nil, "", err
			}
			if cur := pageOf(l, r.Fix.Field); cur != r.Fix.To {
				return nil, "", &repairErr{"changed", "The link's " + fieldNames[r.Fix.Field] + " was changed since (it is " + first(cur, "empty") + " now), so undo would overwrite that. Change it under Links instead."}
			}
			if err := s.setPage(ctx, l, r.Fix.Field, r.Fix.From); err != nil {
				return nil, "", err
			}
		case "add_fallbacks":
			var u undoFallbacks
			json.Unmarshal([]byte(undo), &u)
			for _, lid := range u.Links {
				if l, err := s.linkByID(ctx, project, lid); err == nil && pageOf(l, u.Platform+"_fallback") == l.Destination {
					s.setPage(ctx, l, u.Platform+"_fallback", "")
				}
			}
		}
		settle("undone", "")
		r, _, _ = s.loadRepair(ctx, project, id)
		return r, "Undone: it is as it was before the fix.", nil
	}
	return nil, "", &repairErr{"invalid_action", "Pick apply, dismiss or undo."}
}

// Repairs lists fixes: open (proposed, and applied ones whose old page is back), applied, or closed
func (h *Health) Repairs(ctx context.Context, project int64, state string) ([]Repair, error) {
	q := `state = 'proposed' OR (state = 'applied' AND back = 1)`
	switch state {
	case "", "open":
	case "applied":
		q = `state = 'applied'`
	case "closed":
		q = `state IN ('dismissed','undone','resolved')`
	default:
		return nil, &repairErr{"invalid_state", "Pick open, applied or closed."}
	}
	rows, err := h.S.db().QueryContext(ctx, `SELECT id FROM link_repairs WHERE project_id = ? AND (`+q+`) ORDER BY created_at DESC LIMIT 200`, project)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	out := []Repair{}
	for _, id := range ids {
		r, _, err := h.S.loadRepair(ctx, project, id)
		if err != nil {
			continue
		}
		if r.LinkID != "" {
			if l, err := h.S.linkByID(ctx, project, r.LinkID); err == nil {
				r.Name = first(l.Domain, "") + "/" + l.Slug
				r.Name = strings.TrimPrefix(r.Name, "/")
			}
		} else if x := h.S.appsNow().get(r.AppID); x != nil {
			r.Name = x.Name
			r.AppID = x.ID
		}
		out = append(out, *r)
	}
	return out, nil
}

/* ── HTTP ── */

func (a *API) mountRepairs(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/link-repairs"
	mux.HandleFunc("GET "+p, guard("viewer", a.listRepairs))
	mux.HandleFunc("POST "+p+"/{rid}", guard("editor", a.actRepair))
}

func (a *API) listRepairs(w http.ResponseWriter, r *http.Request) {
	list, err := a.health().Repairs(r.Context(), pid(r), r.URL.Query().Get("state"))
	if err != nil {
		var re *repairErr
		if errors.As(err, &re) {
			send(w, 400, problem(re.code, re.msg))
			return
		}
		send(w, 500, problem("internal", "The fixes could not be read. Try again."))
		return
	}
	send(w, 200, map[string]any{"repairs": list})
}

func (a *API) actRepair(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
	}
	if json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in) != nil {
		send(w, 400, problem("invalid_body", `Send {"action": "apply"} (or dismiss, or undo).`))
		return
	}
	var by int64
	if u, ok := a.who(r).(int64); ok {
		by = u
	}
	rep, msg, err := a.health().ActRepair(r.Context(), pid(r), r.PathValue("rid"), in.Action, by)
	if err != nil {
		var re *repairErr
		if errors.As(err, &re) {
			status := 409
			if re.code == "not_found" {
				status = 404
			} else if re.code == "invalid_action" || re.code == "invalid_page" {
				status = 400
			}
			send(w, status, problem(re.code, re.msg))
			return
		}
		send(w, 500, problem("internal", "The fix could not be applied. Try again."))
		return
	}
	send(w, 200, map[string]any{"repair": rep, "message": msg})
}
