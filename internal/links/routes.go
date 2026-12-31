package links

/* ─────────────────────────────────────────────────────────
 * ROUTE MAPS (Deep Links PRD A2, DL-36)
 *
 * The screens an app opens, read from its code (internal/routemap: go_router, auto_route, React
 * Navigation, Expo Router, Android, iOS) by `platform links routes` or a coding agent, and kept
 * per app. Once an app has one, every new or changed link to it is checked: a deep link whose
 * path matches no screen is stopped with the screens it could use. Imports and the Firebase
 * shim are not checked, so links that already exist keep working (P2).
 *
 *   GET    /api/projects/{id}/link-apps/{aid}/routes    viewer
 *   PUT    /api/projects/{id}/link-apps/{aid}/routes    editor   {source, routes:[{path, prefix, file}]}
 *   DELETE /api/projects/{id}/link-apps/{aid}/routes    editor   stop checking
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/clearlookhq/clearlook/internal/routemap"
)

const maxRoutes = 2000

var routeSources = map[string]bool{"go_router": true, "auto_route": true, "react_navigation": true, "expo_router": true, "android": true, "ios": true, "manual": true}

func (s *Service) routeMap(ctx context.Context, appID string) (*routemap.Map, string) {
	var src, js, at string
	if s.db().QueryRowContext(ctx, `SELECT source, routes_json, updated_at FROM link_routes WHERE app_id = ?`, appID).Scan(&src, &js, &at) != nil {
		return nil, ""
	}
	m := &routemap.Map{Source: src}
	json.Unmarshal([]byte(js), &m.Routes)
	return m, at
}

// checkRoute stops a deep link to a screen the app doesn't have (when the app has a route map)
func (s *Service) checkRoute(ctx context.Context, x *App, dest string) error {
	m, _ := s.routeMap(ctx, x.ID)
	if m == nil || len(m.Routes) == 0 {
		return nil
	}
	u, err := url.Parse(dest)
	if err != nil {
		return nil
	}
	if m.Open(u.EscapedPath()) || m.Open(u.Path) {
		return nil
	}
	ps := m.Paths()
	list := ps
	more := ""
	if len(ps) > 6 {
		list = ps[:6]
		more = " and " + itoa(len(ps)-6) + " more"
	}
	return &routeError{u.Path + " isn't a screen in " + x.Name + ". Its screens (from " + sourceName[m.Source] + ") are " + strings.Join(list, ", ") + more +
		". Point the link at one of them, or if you just added the screen, update the routes: run platform links routes in the app's folder."}
}

// routeError: the link points at no screen of the app (code unknown_route)
type routeError struct{ msg string }

func (e *routeError) Error() string {
	return e.msg
}

var sourceName = map[string]string{"go_router": "go_router", "auto_route": "auto_route", "react_navigation": "React Navigation", "expo_router": "Expo Router", "android": "the Android manifest", "ios": "the iOS link handling", "manual": "the list you gave"}

func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

func (a *API) mountRoutes(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/link-apps/{aid}/routes"
	mux.HandleFunc("GET "+p, guard("viewer", a.getRoutes))
	mux.HandleFunc("PUT "+p, guard("editor", a.putRoutes))
	mux.HandleFunc("DELETE "+p, guard("editor", a.deleteRoutes))
}

func (a *API) routesOut(ctx context.Context, x *App) map[string]any {
	m, at := a.S.routeMap(ctx, x.ID)
	if m == nil {
		return map[string]any{"app_id": x.ID, "checking": false, "routes": []any{}, "paths": []string{}}
	}
	return map[string]any{"app_id": x.ID, "checking": true, "source": m.Source, "routes": m.Routes, "paths": m.Paths(), "updated_at": at}
}

func (a *API) getRoutes(w http.ResponseWriter, r *http.Request) {
	if x := a.ownedApp(w, r); x != nil {
		send(w, 200, a.routesOut(r.Context(), x))
	}
}

func (a *API) putRoutes(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	var in struct {
		Source string           `json:"source"`
		Routes []routemap.Route `json:"routes"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "Send {source, routes: [{path}]} as JSON."))
		return
	}
	if in.Source == "" {
		in.Source = "manual"
	}
	if !routeSources[in.Source] {
		send(w, 400, problem("invalid_routes", "source is go_router, auto_route, react_navigation, expo_router, android, ios or manual.", "source"))
		return
	}
	if len(in.Routes) == 0 {
		send(w, 400, problem("invalid_routes", "Send at least one route. To stop checking links, DELETE the routes instead.", "routes"))
		return
	}
	if len(in.Routes) > maxRoutes {
		send(w, 400, problem("invalid_routes", "Send at most 2,000 routes.", "routes"))
		return
	}
	seen := map[string]bool{}
	var keep []routemap.Route
	for _, rt := range in.Routes {
		p := strings.TrimSpace(rt.Path)
		if p == "" || len(p) > 300 || strings.Contains(p, "://") {
			send(w, 400, problem("invalid_routes", "Each route is a path like /product/:id (not a full address): "+clip(p, 80), "routes"))
			return
		}
		rt.Path = routemap.Normalize(p)
		rt.File = clip(rt.File, 200)
		k := rt.Path + map[bool]string{true: "*", false: ""}[rt.Prefix]
		if !seen[k] {
			seen[k] = true
			keep = append(keep, rt)
		}
	}
	b, _ := json.Marshal(keep)
	if _, err := a.db().ExecContext(r.Context(), `INSERT INTO link_routes (app_id, project_id, source, routes_json, updated_at, updated_by) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (app_id) DO UPDATE SET source = excluded.source, routes_json = excluded.routes_json, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
		x.ID, x.ProjectID, in.Source, string(b), iso(now()), a.who(r)); err != nil {
		send(w, 500, problem("internal", "The routes could not be saved."))
		return
	}
	out := a.routesOut(r.Context(), x)
	out["unmatched"] = a.unmatched(r.Context(), x)
	send(w, 200, out)
}

// unmatched: live links of the app that point at no screen in the new map (they keep working;
// the release guard, DL-38, warns before a release removes a screen)
func (a *API) unmatched(ctx context.Context, x *App) []map[string]any {
	m, _ := a.S.routeMap(ctx, x.ID)
	out := []map[string]any{}
	if m == nil {
		return out
	}
	rows, err := a.db().QueryContext(ctx, `SELECT `+linkCols+` FROM links WHERE project_id = ? AND deleted_at IS NULL AND json_extract(app, '$.app_id') = ? ORDER BY created_at DESC LIMIT 5000`, x.ProjectID, x.ID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			continue
		}
		if u, err := url.Parse(l.Destination); err == nil && !m.Open(u.Path) && len(out) < 100 {
			out = append(out, map[string]any{"id": l.ID, "short_url": a.short(l), "path": u.Path})
		}
	}
	return out
}

func (a *API) deleteRoutes(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	a.db().ExecContext(r.Context(), `DELETE FROM link_routes WHERE app_id = ?`, x.ID)
	send(w, 200, a.routesOut(r.Context(), x))
}
