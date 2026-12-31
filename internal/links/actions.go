package links

/* ─────────────────────────────────────────────────────────
 * LINKS FOR AI AGENTS (Deep Links PRD A11, DL-45)
 *
 *   action list   each app domain publishes the screens a person can be sent
 *                 to, so an AI assistant can hand them the right Clearlook link:
 *                   /.well-known/clearlook-links.json   (schema below, v1)
 *                   /llms.txt                           the same, in words
 *                 Built from the app's route map (DL-36); the owner can name,
 *                 describe or hide each screen. Each action's link is a long
 *                 link on the app's domain (fdl.go) to the app's own website,
 *                 the site its links already go to, so S1 holds.
 *   served        from memory (refreshed every 5 minutes), never rate limited
 *                 or challenged (P5), like the association files
 *   validates     ValidateActions checks a document against the schema; the
 *                 app page and check_link_actions run it on what is served
 *   AI-referred   taps from ChatGPT, Gemini, Claude, Perplexity and other
 *                 assistants are people, counted as clicks, with $ai_referrer
 *                 (visitor.go aiReferrer)
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/routemap"
)

const ActionsSchemaURL = "https://clearlook.dev/schemas/clearlook-links/v1.json"

// ActionsDoc is /.well-known/clearlook-links.json
type ActionsDoc struct {
	Schema    string       `json:"$schema"`
	Version   int          `json:"version"`
	App       ActionsApp   `json:"app"`
	Domain    string       `json:"domain"`
	How       string       `json:"how"`
	Actions   []LinkAction `json:"actions"`
	UpdatedAt string       `json:"updated_at"`
}

type ActionsApp struct {
	Name           string `json:"name"`
	AndroidPackage string `json:"android_package,omitempty"`
	IOSAppStoreID  string `json:"ios_app_store_id,omitempty"`
	Website        string `json:"website,omitempty"`
}

type LinkAction struct {
	ID          string        `json:"id"`
	Title       string        `json:"title"`
	Description string        `json:"description,omitempty"`
	Path        string        `json:"path"`             // the app's route, /products/{id}
	Link        string        `json:"link,omitempty"`   // the Clearlook link, {id} filled in by the assistant
	Params      []ActionParam `json:"params,omitempty"` // what goes in the braces
	Example     string        `json:"example,omitempty"`
	Hidden      bool          `json:"hidden,omitempty"` // only in the owner's view, never published
	File        string        `json:"file,omitempty"`   // only in the owner's view: where the route was found
	Route       string        `json:"route,omitempty"`  // only in the owner's view: the route as the map has it
}

type ActionParam struct {
	Name     string `json:"name"`
	Required bool   `json:"required"`
}

var paramRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,40}$`)

// actionOf turns a route into an action, with its owner's words if any
func actionOf(r routemap.Route, words map[string]LinkAction) (LinkAction, bool) {
	segs := strings.Split(strings.Trim(r.Path, "/"), "/")
	var out []string
	var params []ActionParam
	var named []string
	for _, s := range segs {
		switch {
		case s == "":
		case strings.HasPrefix(s, ":") || (strings.HasPrefix(s, "[") && strings.HasSuffix(s, "]")) || (strings.HasPrefix(s, "{") && strings.HasSuffix(s, "}")):
			n := strings.Trim(s, ":[]{}.")
			n = strings.TrimSuffix(n, "?")
			if !paramRe.MatchString(n) {
				return LinkAction{}, false
			}
			params = append(params, ActionParam{Name: n, Required: !strings.HasSuffix(s, "?")})
			out = append(out, "{"+n+"}")
		case s == "*" || strings.Contains(s, "*"):
			return LinkAction{}, false // wildcards name no one screen
		default:
			out = append(out, s)
			named = append(named, strings.ReplaceAll(strings.ReplaceAll(s, "-", " "), "_", " "))
		}
	}
	path := "/" + strings.Join(out, "/")
	a := LinkAction{Path: path, Params: params, File: r.File, Route: r.Path}
	// a readable id and title until the owner names it: "products by id" → "Open products (id)"
	id := strings.Trim(regexp.MustCompile(`[^a-z0-9]+`).ReplaceAllString(strings.ToLower(strings.Join(out, "_")), "_"), "_")
	a.ID = id
	if a.ID == "" {
		a.ID = "home"
	}
	switch {
	case len(named) == 0 && len(params) == 0:
		a.Title = "Open the app's home screen"
	default:
		t := "Open " + strings.Join(named, " ")
		if len(params) > 0 {
			var ns []string
			for _, p := range params {
				ns = append(ns, p.Name)
			}
			t += " (" + strings.Join(ns, ", ") + ")"
		}
		a.Title = strings.TrimSpace(t)
	}
	if w, ok := words[r.Path]; ok {
		if w.Title != "" {
			a.Title = w.Title
		}
		a.Description, a.Hidden = w.Description, w.Hidden
	}
	return a, true
}

// websiteOf: the site an app's links go to most, which its routes are paths of
func (s *Service) websiteOf(ctx context.Context, appID string) string {
	rows, err := s.db().QueryContext(ctx, `SELECT destination FROM links WHERE deleted_at IS NULL AND json_extract(app, '$.app_id') = ? ORDER BY created_at DESC LIMIT 500`, appID)
	if err != nil {
		return ""
	}
	defer rows.Close()
	count := map[string]int{}
	best := ""
	for rows.Next() {
		var d string
		if rows.Scan(&d) != nil {
			continue
		}
		u, err := url.Parse(d)
		if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
			continue
		}
		site := u.Scheme + "://" + strings.ToLower(u.Host)
		count[site]++
		if count[site] > count[best] {
			best = site
		}
	}
	return best
}

// Actions builds an app's action list: everything for the owner, or only what's published
func (s *Service) Actions(ctx context.Context, x *App, owner bool) *ActionsDoc {
	doc := &ActionsDoc{Schema: ActionsSchemaURL, Version: 1, Domain: x.Domain, Actions: []LinkAction{},
		App: ActionsApp{Name: x.Name, AndroidPackage: x.AndroidPackage, IOSAppStoreID: x.IOSAppStoreID}}
	m, at := s.routeMap(ctx, x.ID)
	doc.UpdatedAt = at
	if doc.UpdatedAt == "" {
		doc.UpdatedAt = x.UpdatedAt
	}
	site := s.websiteOf(ctx, x.ID)
	doc.App.Website = site
	words := map[string]LinkAction{}
	if rows, err := s.db().QueryContext(ctx, `SELECT path, title, description, hidden FROM link_actions WHERE app_id = ?`, x.ID); err == nil {
		for rows.Next() {
			var a LinkAction
			var path string
			if rows.Scan(&path, &a.Title, &a.Description, &a.Hidden) == nil {
				words[path] = a
			}
		}
		rows.Close()
	}
	seen := map[string]bool{}
	if m != nil {
		for _, r := range m.Routes {
			a, ok := actionOf(r, words)
			if !ok || seen[a.Path] || (a.Hidden && !owner) {
				continue
			}
			seen[a.Path] = true
			// the same id twice (/product/:id and /product/:slug): the second gets a number
			for n, base := 2, a.ID; ; n++ {
				dup := false
				for _, o := range doc.Actions {
					dup = dup || o.ID == a.ID
				}
				if !dup {
					break
				}
				a.ID = fmt.Sprintf("%s_%d", base, n)
			}
			if site != "" {
				a.Link = "https://" + x.Domain + "/?link=" + url.QueryEscape(site+a.Path)
				a.Link = strings.NewReplacer("%7B", "{", "%7D", "}").Replace(a.Link)
				ex := a.Path
				for _, p := range a.Params {
					ex = strings.Replace(ex, "{"+p.Name+"}", "42", 1)
				}
				a.Example = "https://" + x.Domain + "/?link=" + url.QueryEscape(site+ex)
			}
			if !owner {
				a.File, a.Route = "", ""
			}
			doc.Actions = append(doc.Actions, a)
		}
	}
	sort.SliceStable(doc.Actions, func(i, j int) bool { return doc.Actions[i].Path < doc.Actions[j].Path })
	if site != "" {
		doc.How = fmt.Sprintf("To send a person to a screen of %s, give them the action's link with each {param} filled in (URL-encoded). It opens the app at that screen, or the store or %s when the app isn't installed. Add &utm_source=<your name> so the visit is counted as yours.", x.Name, site)
	} else {
		doc.How = fmt.Sprintf("%s's links are made by its owner; ask them for a link to the screen. Each action names a screen of the app.", x.Name)
	}
	return doc
}

/* ── the schema, and checking a document against it ── */

// ActionsSchema is the JSON Schema of clearlook-links.json, v1 (served at /schemas/clearlook-links/v1.json)
const ActionsSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "` + ActionsSchemaURL + `",
  "title": "Clearlook links: an app's linkable screens, for AI assistants",
  "type": "object",
  "required": ["version", "app", "domain", "how", "actions"],
  "properties": {
    "$schema": {"type": "string"},
    "version": {"const": 1},
    "app": {"type": "object", "required": ["name"], "properties": {
      "name": {"type": "string", "minLength": 1},
      "android_package": {"type": "string"},
      "ios_app_store_id": {"type": "string"},
      "website": {"type": "string", "format": "uri"}}},
    "domain": {"type": "string", "minLength": 1},
    "how": {"type": "string", "minLength": 1},
    "updated_at": {"type": "string"},
    "actions": {"type": "array", "items": {"type": "object", "required": ["id", "title", "path"], "properties": {
      "id": {"type": "string", "pattern": "^[a-z0-9_]{1,80}$"},
      "title": {"type": "string", "minLength": 1, "maxLength": 120},
      "description": {"type": "string", "maxLength": 500},
      "path": {"type": "string", "pattern": "^/"},
      "link": {"type": "string", "pattern": "^https://"},
      "example": {"type": "string", "pattern": "^https://"},
      "params": {"type": "array", "items": {"type": "object", "required": ["name", "required"], "properties": {
        "name": {"type": "string", "pattern": "^[A-Za-z_][A-Za-z0-9_]{0,40}$"}, "required": {"type": "boolean"}}}}}}}
  }
}`

var actionIDRe = regexp.MustCompile(`^[a-z0-9_]{1,80}$`)

// ValidateActions checks a clearlook-links.json document; each problem names where and what to fix
func ValidateActions(raw []byte) []string {
	var probs []string
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		return []string{"The document isn't JSON: " + err.Error()}
	}
	var d ActionsDoc
	if err := json.Unmarshal(raw, &d); err != nil {
		return []string{"A field has the wrong type: " + err.Error()}
	}
	for _, k := range []string{"version", "app", "domain", "how", "actions"} {
		if _, ok := top[k]; !ok {
			probs = append(probs, k+" is missing.")
		}
	}
	if d.Version != 1 {
		probs = append(probs, "version must be 1.")
	}
	if d.App.Name == "" {
		probs = append(probs, "app.name is empty.")
	}
	if d.App.Website != "" {
		if u, err := url.Parse(d.App.Website); err != nil || u.Host == "" {
			probs = append(probs, "app.website isn't an address.")
		}
	}
	ids := map[string]bool{}
	for i, a := range d.Actions {
		at := fmt.Sprintf("actions[%d]", i)
		if !actionIDRe.MatchString(a.ID) {
			probs = append(probs, at+".id must be lower-case letters, digits and _.")
		}
		if ids[a.ID] {
			probs = append(probs, at+".id "+a.ID+" is used twice.")
		}
		ids[a.ID] = true
		if a.Title == "" || len(a.Title) > 120 {
			probs = append(probs, at+".title must be 1 to 120 characters.")
		}
		if len(a.Description) > 500 {
			probs = append(probs, at+".description is over 500 characters.")
		}
		if !strings.HasPrefix(a.Path, "/") {
			probs = append(probs, at+".path must start with /.")
		}
		holes := regexp.MustCompile(`\{([^}]*)\}`).FindAllStringSubmatch(a.Path, -1)
		if len(holes) != len(a.Params) {
			probs = append(probs, fmt.Sprintf("%s has %d {params} in its path and %d in params.", at, len(holes), len(a.Params)))
		}
		for j, p := range a.Params {
			if !paramRe.MatchString(p.Name) {
				probs = append(probs, fmt.Sprintf("%s.params[%d].name isn't a plain name.", at, j))
			}
			if !strings.Contains(a.Path, "{"+p.Name+"}") {
				probs = append(probs, fmt.Sprintf("%s.params[%d] %s isn't in the path.", at, j, p.Name))
			}
			if a.Link != "" && !strings.Contains(a.Link, "{"+p.Name+"}") {
				probs = append(probs, fmt.Sprintf("%s.link has no {%s} to fill in.", at, p.Name))
			}
		}
		for _, f := range []struct{ name, v string }{{"link", a.Link}, {"example", a.Example}} {
			if f.v == "" {
				continue
			}
			u, err := url.Parse(strings.NewReplacer("{", "", "}", "").Replace(f.v))
			if err != nil || u.Scheme != "https" || u.Host != d.Domain {
				probs = append(probs, fmt.Sprintf("%s.%s must be an https address on %s.", at, f.name, d.Domain))
			}
		}
		if a.Hidden || a.File != "" || a.Route != "" {
			probs = append(probs, at+" carries owner-only fields (hidden, file, route); publish without them.")
		}
	}
	return probs
}

/* ── served on the app domain, from memory ── */

type actionsCache struct {
	mu sync.Mutex
	m  map[string]actionsEntry
}

type actionsEntry struct {
	json, text []byte
	at         time.Time
}

func isActionsPath(p string) bool {
	return p == "/.well-known/clearlook-links.json" || p == "/llms.txt"
}

func (s *Service) servedActions(ctx context.Context, host string) (actionsEntry, bool) {
	s.actions.mu.Lock()
	if s.actions.m == nil {
		s.actions.m = map[string]actionsEntry{}
	}
	e, ok := s.actions.m[host]
	s.actions.mu.Unlock()
	if ok && time.Since(e.at) < 5*time.Minute {
		return e, e.json != nil
	}
	apps := s.appsNow().on(host)
	e = actionsEntry{at: time.Now()}
	if len(apps) > 0 {
		doc := s.Actions(ctx, apps[0], false)
		e.json, _ = json.MarshalIndent(doc, "", "  ")
		e.text = []byte(actionsText(doc))
	}
	s.actions.mu.Lock()
	s.actions.m[host] = e
	s.actions.mu.Unlock()
	return e, e.json != nil
}

// forgetActions drops the cached lists, after an owner changes the words or the routes
func (s *Service) forgetActions() {
	s.actions.mu.Lock()
	s.actions.m = nil
	s.actions.mu.Unlock()
}

func (s *Service) serveActions(w http.ResponseWriter, r *http.Request, host string) {
	e, ok := s.servedActions(r.Context(), host)
	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		w.Write([]byte(`{"error":"no app uses this domain"}`))
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if r.URL.Path == "/llms.txt" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write(e.text)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(e.json)
}

// actionsText: llms.txt, the same list in words (llmstxt.org layout)
func actionsText(d *ActionsDoc) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n> Links that open %s at a screen. %s\n\n", d.App.Name, d.App.Name, d.How)
	fmt.Fprintf(&b, "The same list as JSON: https://%s/.well-known/clearlook-links.json\n\n## Screens\n\n", d.Domain)
	if len(d.Actions) == 0 {
		b.WriteString("No screens are listed yet.\n")
	}
	for _, a := range d.Actions {
		fmt.Fprintf(&b, "- %s", a.Title)
		if a.Link != "" {
			fmt.Fprintf(&b, ": %s", a.Link)
		} else {
			fmt.Fprintf(&b, " (path %s)", a.Path)
		}
		if a.Description != "" {
			fmt.Fprintf(&b, ". %s", a.Description)
		}
		b.WriteString("\n")
	}
	return b.String()
}

/* ── HTTP for the owner ──
 * GET /api/projects/{id}/link-apps/{app}/actions    the list (hidden ones too), the published
 *                                                   URLs, and the check of what is served
 * PUT /api/projects/{id}/link-apps/{app}/actions    {"actions":[{"path","title","description","hidden"}]}
 * GET /schemas/clearlook-links/v1.json              the schema (no sign-in)
 */

func (a *API) mountActions(mux *http.ServeMux, guard Guard) {
	mux.HandleFunc("GET /api/projects/{id}/link-apps/{app}/actions", guard("viewer", a.getActions))
	mux.HandleFunc("PUT /api/projects/{id}/link-apps/{app}/actions", guard("editor", a.putActions))
	mux.HandleFunc("GET /schemas/clearlook-links/v1.json", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/schema+json")
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Write([]byte(ActionsSchema))
	})
}

func (a *API) ownApp(w http.ResponseWriter, r *http.Request) *App {
	x := a.S.appsNow().get(r.PathValue("app"))
	if x == nil || x.ProjectID != pid(r) {
		send(w, 404, problem("not_found", "No such app in this project."))
		return nil
	}
	return x
}

func (a *API) getActions(w http.ResponseWriter, r *http.Request) {
	x := a.ownApp(w, r)
	if x == nil {
		return
	}
	doc := a.S.Actions(r.Context(), x, true)
	pub := a.S.Actions(r.Context(), x, false)
	raw, _ := json.Marshal(pub)
	problems := ValidateActions(raw)
	if problems == nil {
		problems = []string{}
	}
	m, _ := a.S.routeMap(r.Context(), x.ID)
	send(w, 200, map[string]any{"doc": doc, "published": len(pub.Actions), "problems": problems, "has_routes": m != nil && len(m.Routes) > 0,
		"json_url": "https://" + x.Domain + "/.well-known/clearlook-links.json", "text_url": "https://" + x.Domain + "/llms.txt",
		"ai": a.aiReferred(r, x)})
}

func (a *API) putActions(w http.ResponseWriter, r *http.Request) {
	x := a.ownApp(w, r)
	if x == nil {
		return
	}
	var in struct {
		Actions []struct {
			Path        string `json:"path"`
			Title       string `json:"title"`
			Description string `json:"description"`
			Hidden      bool   `json:"hidden"`
		} `json:"actions"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		send(w, 400, problem("invalid_body", `Send {"actions":[{"path":"/products/:id","title":"Open a product","description":"","hidden":false}]}.`))
		return
	}
	m, _ := a.S.routeMap(r.Context(), x.ID)
	known := map[string]bool{}
	if m != nil {
		for _, rt := range m.Routes {
			known[rt.Path] = true
		}
	}
	for i, x := range in.Actions {
		f := fmt.Sprintf("actions[%d]", i)
		switch {
		case !known[x.Path]:
			send(w, 400, problem("unknown_path", f+".path "+x.Path+" isn't in the app's route map. Use a path from GET …/actions (route), or update the map with platform links routes.", f+".path"))
			return
		case len(x.Title) > 120:
			send(w, 400, problem("too_long", f+".title is over 120 characters.", f+".title"))
			return
		case len(x.Description) > 500:
			send(w, 400, problem("too_long", f+".description is over 500 characters.", f+".description"))
			return
		}
	}
	t := iso(now())
	for _, x2 := range in.Actions {
		a.db().ExecContext(r.Context(), `INSERT INTO link_actions (app_id, path, title, description, hidden, updated_at) VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(app_id, path) DO UPDATE SET title = excluded.title, description = excluded.description, hidden = excluded.hidden, updated_at = excluded.updated_at`,
			x.ID, x2.Path, strings.TrimSpace(x2.Title), strings.TrimSpace(x2.Description), x2.Hidden, t)
	}
	a.S.forgetActions()
	a.getActions(w, r)
}

// AIReferred: in the last 30 days, people AI assistants sent through this app's links, and app
// opens an assistant handed over (the SDK's $deep_link with $assistant: Siri, App Intents, Android)
type AIReferred struct {
	Days  int              `json:"days"`
	Taps  map[string]int64 `json:"taps"`
	Opens map[string]int64 `json:"opens"`
}

func (a *API) aiReferred(r *http.Request, x *App) AIReferred {
	out := AIReferred{Days: 30, Taps: map[string]int64{}, Opens: map[string]int64{}}
	if a.Events == nil {
		return out
	}
	since := now().AddDate(0, 0, -30)
	for _, row := range a.q(r, `SELECT json_extract_string(properties, '$."$ai_referrer"') AS who, `+tapCount+` AS n FROM events
		WHERE project_id = ? AND timestamp >= ? AND event = '$link_click' AND NOT is_bot AND json_extract_string(properties, '$."$link_app"') = ?
		AND coalesce(json_extract_string(properties, '$."$ai_referrer"'), '') <> '' GROUP BY 1`, uint64(x.ProjectID), since, x.ID) {
		out.Taps[fmt.Sprint(row["who"])] += num(row["n"])
	}
	for _, row := range a.q(r, `SELECT json_extract_string(properties, '$."$assistant"') AS who, count(*) AS n FROM events
		WHERE project_id = ? AND timestamp >= ? AND event = '$deep_link' AND coalesce(json_extract_string(properties, '$."$assistant"'), '') <> '' GROUP BY 1`, uint64(x.ProjectID), since) {
		out.Opens[fmt.Sprint(row["who"])] += num(row["n"])
	}
	return out
}
