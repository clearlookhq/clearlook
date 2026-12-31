package links

/* ─────────────────────────────────────────────────────────
 * RELEASE GUARD (Deep Links PRD A5, DL-38)
 *
 * A CI step on every app build sends the screens the new build opens (read from its code by
 * `platform links guard`). The answer compares them with the app's live links: a screen the
 * release drops that live links still open fails the check, with how many links and how many
 * taps last week, and the two fixes: keep the screen, or move the links to the screen that
 * replaced it. Links that already opened no screen are listed, and don't fail the check.
 *
 *   POST /api/projects/{id}/link-apps/{aid}/routes/check   viewer  {source, routes, allow}
 *   POST /api/projects/{id}/link-apps/{aid}/routes/move    editor  {from, to, dry_run}
 *
 * The check changes nothing. A key with any :read scope can run it, so CI needs no write key.
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/routemap"
)

func (a *API) mountGuard(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/link-apps/{aid}/routes/"
	mux.HandleFunc("POST "+p+"check", guard("viewer", a.checkRelease))
	mux.HandleFunc("POST "+p+"move", guard("editor", a.moveScreen))
}

type dropped struct {
	Route    string           `json:"route"`
	File     string           `json:"file,omitempty"` // where the screen was, in the saved map
	Links    int              `json:"links"`
	Taps     int64            `json:"taps_7d"`
	Examples []map[string]any `json:"examples"`
	MoveTo   string           `json:"move_to,omitempty"` // the new screen most like it
	Allowed  bool             `json:"allowed"`
	Message  string           `json:"message"`
}

// appLinks: the app's live links (not deleted, not paused or flagged)
func (a *API) appLinks(ctx context.Context, x *App) []*Link {
	rows, err := a.db().QueryContext(ctx, `SELECT `+linkCols+` FROM links WHERE project_id = ? AND deleted_at IS NULL AND status = 'active' AND json_extract(app, '$.app_id') = ? ORDER BY created_at LIMIT 50000`, x.ProjectID, x.ID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*Link
	for rows.Next() {
		if l, err := scanLink(rows); err == nil {
			out = append(out, l)
		}
	}
	return out
}

// tapsByLink: taps by people (not bots) in the last 7 days, per link id
func (a *API) tapsByLink(r *http.Request, project int64) map[string]int64 {
	out := map[string]int64{}
	if a.Events == nil {
		return out
	}
	rows := a.q(r, `SELECT `+linkIDExpr+` AS id, `+tapCount+` AS n FROM events WHERE project_id = ? AND event = '$link_click' AND timestamp >= ? AND NOT is_bot GROUP BY 1`,
		uint64(project), now().Add(-7*24*time.Hour))
	for _, row := range rows {
		out[fmt.Sprint(row["id"])] = num(row["n"])
	}
	return out
}

func count(n int64, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return commas(n) + " " + many
}

func commas(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func (a *API) checkRelease(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	var in struct {
		Source string           `json:"source"`
		Routes []routemap.Route `json:"routes"`
		Allow  []string         `json:"allow"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "Send {source, routes: [{path}]} as JSON: the screens the new build opens."))
		return
	}
	if len(in.Routes) == 0 {
		send(w, 400, problem("invalid_routes", "Send the screens the new build opens. platform links guard reads them from the app's code.", "routes"))
		return
	}
	if len(in.Routes) > maxRoutes {
		send(w, 400, problem("invalid_routes", "Send at most 2,000 routes.", "routes"))
		return
	}
	next := routemap.Map{Source: in.Source}
	for _, rt := range in.Routes {
		if p := strings.TrimSpace(rt.Path); p != "" && !strings.Contains(p, "://") {
			rt.Path = routemap.Normalize(p)
			next.Routes = append(next.Routes, rt)
		}
	}
	allow := map[string]bool{}
	for _, p := range in.Allow {
		allow[routemap.Normalize(p)] = true
	}
	prev, _ := a.S.routeMap(r.Context(), x.ID)
	links := a.appLinks(r.Context(), x)
	taps := a.tapsByLink(r, x.ProjectID)

	groups := map[string]*dropped{}
	var order []string
	already := []map[string]any{}
	var alreadyTaps int64
	for _, l := range links {
		u, err := url.Parse(l.Destination)
		if err != nil {
			continue
		}
		path := u.Path
		if next.Open(path) {
			continue
		}
		// the screen this link opens today; with no saved map, the link's own path stands for it
		key, file := path, ""
		if prev != nil && len(prev.Routes) > 0 {
			old, ok := prev.Best(path)
			if !ok {
				if len(already) < 20 {
					already = append(already, map[string]any{"id": l.ID, "short_url": a.short(l), "path": path})
				}
				alreadyTaps += taps[l.ID]
				continue
			}
			key, file = old.Key(), old.File
		}
		g := groups[key]
		if g == nil {
			g = &dropped{Route: key, File: file, Examples: []map[string]any{}, Allowed: allow[routemap.Normalize(key)]}
			groups[key] = g
			order = append(order, key)
		}
		g.Links++
		g.Taps += taps[l.ID]
		if len(g.Examples) < 5 {
			g.Examples = append(g.Examples, map[string]any{"id": l.ID, "short_url": a.short(l), "path": path, "taps_7d": taps[l.ID]})
		}
	}
	// what's new in this build: where dropped screens' links could go
	var added []string
	for _, p := range next.Paths() {
		if prev == nil || !containsStr(prev.Paths(), p) {
			added = append(added, p)
		}
	}
	candidates := added
	if len(candidates) == 0 {
		candidates = next.Paths()
	}
	out := []*dropped{}
	failing := 0
	for _, k := range order {
		g := groups[k]
		g.MoveTo = routemap.Closest(routemap.Route{Path: g.Route}, candidates)
		what := "screen"
		if prev == nil || len(prev.Routes) == 0 {
			what = "path"
		}
		g.Message = fmt.Sprintf("This release removes %s, used by %s with %s last week.", g.Route, count(int64(g.Links), "live link", "live links"), count(g.Taps, "tap", "taps"))
		if what == "path" {
			g.Message = fmt.Sprintf("This release opens no screen at %s, used by %s with %s last week.", g.Route, count(int64(g.Links), "live link", "live links"), count(g.Taps, "tap", "taps"))
		}
		if g.MoveTo != "" {
			g.Message += fmt.Sprintf(" Keep the %s, or move the links to %s: platform links move %s %s.", what, g.MoveTo, g.Route, g.MoveTo)
		} else {
			g.Message += fmt.Sprintf(" Keep the %s, or move the links to a screen the release has: platform links move %s <new screen>.", what, g.Route)
		}
		if g.Allowed {
			g.Message = "Allowed: " + g.Message
		} else {
			failing++
		}
		out = append(out, g)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Allowed != out[j].Allowed {
			return !out[i].Allowed
		}
		return out[i].Taps > out[j].Taps || out[i].Taps == out[j].Taps && out[i].Links > out[j].Links
	})
	if added == nil {
		added = []string{}
	}
	summary := fmt.Sprintf("%s opens all %s it has. Safe to release.", x.Name, count(int64(len(links)), "live link", "live links"))
	if failing > 0 {
		var lines []string
		for _, g := range out {
			if !g.Allowed {
				lines = append(lines, g.Message)
			}
		}
		summary = strings.Join(lines, "\n")
	} else if len(out) > 0 {
		summary = fmt.Sprintf("%s opens all its live links except the screens you allowed. Safe to release.", x.Name)
	}
	send(w, 200, map[string]any{
		"ok": failing == 0, "app_id": x.ID, "app": x.Name, "checked_links": len(links), "screens": len(next.Paths()),
		"saved_map": prev != nil && len(prev.Routes) > 0, "removed": out, "added": added,
		"already": map[string]any{"links": len(already), "taps_7d": alreadyTaps, "examples": already},
		"message": summary,
	})
}

// moveScreen points every live link that opens one screen at another, keeping its values
// (/product/42 → /item/42), its query and its short address. Dry run lists without changing.
func (a *API) moveScreen(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	var in struct {
		From   string `json:"from"`
		To     string `json:"to"`
		DryRun bool   `json:"dry_run"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&in); err != nil || strings.TrimSpace(in.From) == "" || strings.TrimSpace(in.To) == "" {
		send(w, 400, problem("invalid_body", "Send {from, to}: the old screen and the new one, like /product/:id and /item/:id."))
		return
	}
	from, to := routemap.Normalize(in.From), routemap.Normalize(in.To)
	if strings.Contains(in.To, "://") {
		send(w, 400, problem("invalid_move", "to is a screen's path like /item/:id, not a full address.", "to"))
		return
	}
	// the new screen must exist in the saved map, when there is one
	if m, _ := a.S.routeMap(r.Context(), x.ID); m != nil && len(m.Routes) > 0 && !in.DryRun {
		probe, _ := routemap.Fill(to, anyValues(to), "x")
		if !m.Open(probe) {
			send(w, 400, problem("invalid_move", to+" isn't a screen in "+x.Name+"'s saved map. Save the new build's screens first (platform links guard --save, or platform links routes), then move.", "to"))
			return
		}
	}
	type moved struct {
		ID       string `json:"id"`
		ShortURL string `json:"short_url"`
		From     string `json:"from"`
		To       string `json:"to"`
	}
	list := []moved{}
	for _, l := range a.appLinks(r.Context(), x) {
		u, err := url.Parse(l.Destination)
		if err != nil {
			continue
		}
		vals, rest, ok := routemap.Params(from, u.Path)
		if !ok {
			continue
		}
		np, err := routemap.Fill(to, vals, rest)
		if err != nil {
			send(w, 400, problem("invalid_move", err.Error()+". Use the same :names in both, like /product/:id and /item/:id.", "to"))
			return
		}
		if np == u.Path {
			continue
		}
		nu := *u
		nu.Path, nu.RawPath = np, ""
		list = append(list, moved{l.ID, a.short(l), l.Destination, nu.String()})
		if !in.DryRun {
			a.db().ExecContext(r.Context(), `UPDATE links SET destination = ?, updated_at = ? WHERE id = ?`, nu.String(), iso(now()), l.ID)
			a.S.forget(l.Domain, l.Slug)
		}
	}
	msg := fmt.Sprintf("Moved %s from %s to %s. %s the same.", count(int64(len(list)), "link", "links"), from, to, map[bool]string{true: "Its short address stays", false: "Their short addresses stay"}[len(list) == 1])
	if in.DryRun {
		msg = fmt.Sprintf("Would move %s from %s to %s. Nothing changed yet.", count(int64(len(list)), "link", "links"), from, to)
	}
	if len(list) == 0 {
		msg = fmt.Sprintf("No live link of %s opens %s, so nothing moved.", x.Name, from)
	}
	send(w, 200, map[string]any{"moved": len(list), "dry_run": in.DryRun, "links": list, "message": msg})
}

// anyValues: a value for each :name in pattern, to test that the screen exists
func anyValues(pattern string) map[string]string {
	v := map[string]string{}
	for _, s := range strings.Split(pattern, "/") {
		if strings.HasPrefix(s, ":") {
			v[s[1:]] = "x"
		}
	}
	return v
}
