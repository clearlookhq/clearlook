package links

// The public links API (Deep Links PRD DL-11): one address per action under /api/v1/links, for a
// project key or a personal key. The project comes from the key when it names one project, else
// from the X-Clearlook-Project header (or ?project=). Every call runs through the same role check
// as the app's own API, and every error names the field and the fix (P7).
//
//	POST /api/v1/links                 make a link (a deep link when app_id is given)
//	GET  /api/v1/links                 list them
//	GET  /api/v1/links/{lid}           one link
//	GET  /api/v1/links/{lid}/stats     clicks, store redirects, installs, first opens, re-opens by platform
//	GET  /api/v1/links/{lid}/qr        its QR code (svg, or ?format=png)
//	GET  /api/v1/links/{lid}/explain   where it sends each kind of visitor (the ?d=1 page as data)
//	GET  /api/v1/links/{lid}/outcomes  people reached, first sign-ins and payments after the link
//	GET  /api/v1/links/export          everything, in the documented format (?format=csv for events or links)
//	POST /api/v1/links/import          the same format back in (?dry_run=1 to look first)
//
// The export format is written down in docs/site/link-export.md, so any tool can read it (P2).

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

const ExportFormat = "clearlook-links-export"

func (a *API) mountV1(mux *http.ServeMux, guard Guard) {
	v := func(need string, h http.HandlerFunc) http.HandlerFunc { return a.v1Project(guard(need, h)) }
	mux.HandleFunc("POST /api/v1/links", v("editor", a.v1Create))
	mux.HandleFunc("GET /api/v1/links", v("viewer", a.v1List))
	mux.HandleFunc("GET /api/v1/links/export", v("viewer", a.v1Export))
	mux.HandleFunc("POST /api/v1/links/import", v("editor", a.v1Import))
	mux.HandleFunc("POST /api/v1/links/bulk", v("editor", a.bulkCreate))
	mux.HandleFunc("GET /api/v1/links/{lid}", v("viewer", a.v1Get))
	mux.HandleFunc("GET /api/v1/links/{lid}/stats", v("viewer", a.v1Stats))
	mux.HandleFunc("GET /api/v1/links/{lid}/qr", v("viewer", a.qr))
	mux.HandleFunc("GET /api/v1/links/{lid}/explain", v("viewer", a.explain))
	mux.HandleFunc("GET /api/v1/links/{lid}/outcomes", v("viewer", a.linkOutcomes))
	mux.HandleFunc("GET /api/v1/links/{lid}/health", v("viewer", a.linkHealth))
	mux.HandleFunc("GET /api/v1/links/{lid}/share", v("viewer", a.share))
	mux.HandleFunc("POST /api/v1/links/{lid}/health", v("viewer", a.checkLinkHealth))
	// Firebase's REST calls, unchanged but for the host (DL-12)
	mux.HandleFunc("POST /v1/shortLinks", fdlCall(v("editor", a.fdlShortLinks)))
	mux.HandleFunc("POST /v1/managedShortLinks:create", fdlCall(v("editor", a.fdlShortLinks)))
	mux.HandleFunc("GET /v1/{link}/linkStats", fdlCall(v("viewer", a.fdlStats)))
}

// v1Project finds the project a call is for and hands it on as the {id} the guard reads.
func (a *API) v1Project(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimSpace(first(r.Header.Get("X-Clearlook-Project"), r.URL.Query().Get("project")))
		if p == "" && a.KeyProjects != nil {
			if list := a.KeyProjects(r); len(list) == 1 {
				p = strconv.FormatInt(list[0], 10)
			} else if len(list) > 1 {
				send(w, 400, problem("project_needed", "This key works on more than one project. Send the project's number in the X-Clearlook-Project header.", "project"))
				return
			}
		}
		if p == "" {
			send(w, 400, problem("project_needed", "Say which project: send its number in the X-Clearlook-Project header, or use a project key.", "project"))
			return
		}
		if _, err := strconv.ParseInt(p, 10, 64); err != nil {
			send(w, 400, problem("project_needed", "X-Clearlook-Project takes the project's number, like 12. It is in Settings › Project.", "project"))
			return
		}
		r.SetPathValue("id", p)
		next(w, r)
	}
}

/* ── make ── */

// v1Input is the PRD's shape: the deep-link fields sit at the top, not inside "app".
type v1Input struct {
	AppID           *string           `json:"app_id"`
	DeepLink        *string           `json:"deep_link"`
	Destination     *string           `json:"destination"` // the same as deep_link, for a plain link
	Domain          *string           `json:"domain"`
	Slug            *string           `json:"slug"`
	Title           *string           `json:"title"`
	Tags            *[]string         `json:"tags"`
	Campaign        *string           `json:"campaign"`
	UTM             map[string]string `json:"utm"`
	Android         *v1Platform       `json:"android"`
	IOS             *v1Platform       `json:"ios"`
	IPadFallback    *string           `json:"ipad_fallback"`
	DesktopFallback *string           `json:"desktop_fallback"`
	SkipPreview     *bool             `json:"skip_preview"`
	DesktopWeb      *bool             `json:"desktop_web"` // computers go straight to the website, no QR page
	StoreParams     map[string]string `json:"store_params"`
	Social          *Social           `json:"social"`
}

type v1Platform struct {
	Fallback   string `json:"fallback"`
	MinVersion string `json:"min_version"`
	Scheme     string `json:"scheme"`
	AppStoreID string `json:"app_store_id"` // the app's, set under Links › App links; checked, not stored per link
}

func (a *API) v1Create(w http.ResponseWriter, r *http.Request) {
	var b v1Input
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&b); err != nil {
		msg := "Send the link as JSON, like {\"deep_link\":\"https://yourapp.com/product/42\",\"app_id\":\"app_…\"}."
		if f := unknownField(err); f != "" {
			msg = f + " is not a link field. See the API reference for the fields."
		}
		send(w, 400, problem("invalid_body", msg))
		return
	}
	in, p := a.v1ToInput(r.Context(), pid(r), b)
	if p != nil {
		send(w, 400, p)
		return
	}
	l, status, p := a.makeLink(r, pid(r), in)
	if l == nil {
		send(w, status, p)
		return
	}
	send(w, 201, a.v1Out(l))
}

func unknownField(err error) string {
	const pre = "json: unknown field "
	if s := err.Error(); strings.HasPrefix(s, pre) {
		return strings.Trim(s[len(pre):], `"`)
	}
	return ""
}

func (a *API) v1ToInput(ctx context.Context, project int64, b v1Input) (input, map[string]any) {
	dest := first(deref(b.DeepLink), deref(b.Destination))
	if dest == "" {
		return input{}, problem("invalid_link", "Send deep_link: the web address of the screen the link opens, like https://yourapp.com/product/42.", "deep_link")
	}
	in := input{Destination: &dest, Domain: b.Domain, Slug: b.Slug, Title: b.Title, Tags: b.Tags, Campaign: b.Campaign, UTM: b.UTM, source: "api"}
	app := deref(b.AppID)
	if app == "" {
		for _, f := range []struct {
			set  bool
			name string
		}{{b.Android != nil, "android"}, {b.IOS != nil, "ios"}, {b.DesktopFallback != nil, "desktop_fallback"}, {b.Social != nil, "social"}, {b.SkipPreview != nil, "skip_preview"}, {b.DesktopWeb != nil, "desktop_web"}} {
			if f.set {
				return input{}, problem("invalid_link", f.name+" only works on a deep link. Add app_id (from Links › App links, or GET the app list).", "app_id")
			}
		}
		return in, nil
	}
	la := &LinkApp{AppID: app}
	if x := a.S.appsNow().get(app); x != nil && x.ProjectID == project && b.IOS != nil && b.IOS.AppStoreID != "" {
		want := strings.TrimPrefix(strings.ToLower(x.IOSAppStoreID), "id")
		if strings.TrimPrefix(strings.ToLower(strings.TrimSpace(b.IOS.AppStoreID)), "id") != want {
			return input{}, problem("invalid_link", "ios.app_store_id doesn't match "+x.Name+"'s App Store ID ("+first(x.IOSAppStoreID, "none set")+"). Change it under Links › App links, or leave it out.", "ios.app_store_id")
		}
	}
	if b.Android != nil {
		la.Android = AppPlatform{Fallback: b.Android.Fallback, MinVersion: b.Android.MinVersion}
	}
	if b.IOS != nil {
		la.IOS = AppPlatform{Fallback: b.IOS.Fallback, MinVersion: b.IOS.MinVersion, Scheme: b.IOS.Scheme}
	}
	la.IPadFallback, la.DesktopFallback = deref(b.IPadFallback), deref(b.DesktopFallback)
	if b.SkipPreview != nil {
		la.SkipPreview = *b.SkipPreview
	}
	if b.DesktopWeb != nil {
		la.DesktopWeb = *b.DesktopWeb
	}
	la.StoreParams = b.StoreParams
	if b.Social != nil {
		la.Social = *b.Social
	}
	in.App = la
	return in, nil
}

func (a *API) v1Out(l *Link) map[string]any {
	m := a.out(l)
	short := a.short(l)
	base := strings.TrimSuffix(a.S.BaseURL, "/")
	m["qr_url"] = base + "/api/v1/links/" + l.ID + "/qr?project=" + strconv.FormatInt(l.ProjectID, 10)
	m["debug_url"] = short + "?d=1"
	if l.App != nil {
		m["deep_link"] = l.Destination
	}
	return m
}

/* ── read ── */

func (a *API) v1Get(w http.ResponseWriter, r *http.Request) {
	if l := a.owned(w, r); l != nil {
		send(w, 200, a.v1Out(l))
	}
}

func (a *API) v1List(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	sqlText := `SELECT ` + linkCols + ` FROM links WHERE project_id = ? AND deleted_at IS NULL`
	args := []any{pid(r)}
	if c := q.Get("cursor"); c != "" {
		// newest first; the cursor is the last link's created_at and id
		at, id, _ := strings.Cut(c, "|")
		sqlText += ` AND (created_at < ? OR (created_at = ? AND id < ?))`
		args = append(args, at, at, id)
	}
	if app := q.Get("app_id"); app != "" {
		sqlText += ` AND json_extract(app, '$.app_id') = ?`
		args = append(args, app)
	}
	rows, err := a.db().QueryContext(r.Context(), sqlText+` ORDER BY created_at DESC, id DESC LIMIT ?`, append(args, limit+1)...)
	if err != nil {
		send(w, 500, problem("internal", "Links could not be read. Try again."))
		return
	}
	defer rows.Close()
	list := []map[string]any{}
	var last *Link
	more := false
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			continue
		}
		if len(list) == limit {
			more = true
			break
		}
		list = append(list, a.v1Out(l))
		last = l
	}
	out := map[string]any{"links": list}
	if more && last != nil {
		out["next_cursor"] = last.CreatedAt + "|" + last.ID
	}
	send(w, 200, out)
}

/* ── stats: what a link did, by platform ── */

// platformExpr: the platform the click page saw, else the phone's own OS (installs and opens)
const platformExpr = `coalesce(nullif(json_extract_string(properties, '$."$link_platform"'), ''),
	CASE WHEN lower(os) LIKE 'android%' THEN 'android' WHEN lower(os) LIKE 'ios%' OR lower(os) LIKE 'ipados%' THEN 'ios' ELSE 'other' END)`

func (a *API) v1Stats(w http.ResponseWriter, r *http.Request) {
	l := a.owned(w, r)
	if l == nil {
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 365 {
		days = 30
	}
	since := now().AddDate(0, 0, -days)
	total, by := a.platformCounts(r, pid(r), l, since)
	platforms := map[string]any{}
	for k, v := range by {
		platforms[k] = v
	}
	_, window := outcomeParams(r)
	send(w, 200, map[string]any{"link_id": l.ID, "days": days, "since": iso(since), "totals": total, "platforms": platforms,
		"outcomes": a.outcomes(r, pid(r), l, days, window),
		"sources":  a.sourceOpens(r, pid(r), l, since),
		"note":     "Previews are link-preview bots, crawlers and AI assistants, kept out of clicks."})
}

type counts struct {
	Clicks         int64 `json:"clicks"`
	StoreRedirects int64 `json:"store_redirects"`
	Installs       int64 `json:"installs"`
	FirstOpens     int64 `json:"first_opens"`
	Reopens        int64 `json:"reopens"`
	Previews       int64 `json:"previews"`
}

// platformCounts: a link's clicks, store visits, installs, first opens and re-opens, by phone
func (a *API) platformCounts(r *http.Request, project int64, l *Link, since time.Time) (*counts, map[string]*counts) {
	by := map[string]*counts{}
	total := &counts{}
	for _, row := range a.q(r, `SELECT event, `+platformExpr+` AS platform, is_bot,
		coalesce(json_extract_string(properties, '$."$link_to"'), '') AS to_, `+tapCount+` AS n
		FROM events WHERE project_id = ? AND timestamp >= ? AND `+linkIDExpr+` = ?
		AND event IN ('$link_click', '$link_store', '$install', '$deep_link') AND coalesce(json_extract_string(properties, '$."$link_replay"'), '') != 'true'
		GROUP BY 1, 2, 3, 4`, uint64(project), since, l.ID) {
		p := fmt.Sprint(row["platform"])
		c := by[p]
		if c == nil {
			c = &counts{}
			by[p] = c
		}
		n := num(row["n"])
		bot, _ := row["is_bot"].(bool)
		for _, x := range []*counts{c, total} {
			switch ev := fmt.Sprint(row["event"]); {
			case ev == "$link_click" && (bot || row["to_"] == "preview"):
				x.Previews += n
			case ev == "$link_click":
				x.Clicks += n
			case ev == "$link_store" && !bot:
				x.StoreRedirects += n
			case ev == "$install":
				x.FirstOpens += n
			case ev == "$deep_link":
				x.Reopens += n
			}
		}
	}
	// an install is a first open that came through the store from this link: Android's install
	// referrer (counted once per click), or iPhone's opt-in copy (P1: nothing else is matched)
	var installs sql.NullInt64
	a.db().QueryRowContext(r.Context(), `SELECT count(*) FROM link_installs WHERE link_id = ? AND first_at >= ?`, l.ID, iso(since)).Scan(&installs)
	total.Installs = installs.Int64
	if c := by["android"]; c != nil {
		c.Installs = installs.Int64
	} else if installs.Int64 > 0 {
		by["android"] = &counts{Installs: installs.Int64}
	}
	return total, by
}

// sourceOpen: taps from one app (Instagram, WhatsApp…) or browser, and how many opened the app
type sourceOpen struct {
	Source string `json:"source"`
	Name   string `json:"name"`
	Taps   int64  `json:"taps"`
	Opened int64  `json:"opened"`
}

// sourceOpens: phone taps by the app they came from, each counted as opened when the app reported
// that same tap (its click id) opening it. Opens with no tap before them are the phone handing the
// link straight to the app, which no page sees, so where they came from is not known.
func (a *API) sourceOpens(r *http.Request, project int64, l *Link, since time.Time) []sourceOpen {
	rows := map[string]*sourceOpen{}
	var order []string
	get := func(src, name string) *sourceOpen {
		if rows[src] == nil {
			rows[src] = &sourceOpen{Source: src, Name: name}
			order = append(order, src)
		}
		return rows[src]
	}
	from := map[string]string{} // click id → source
	opened := map[string]bool{}
	for _, row := range a.q(r, `SELECT event, coalesce(json_extract_string(properties, '$."$click_id"'), '') AS click,
		coalesce(json_extract_string(properties, '$."$link_in_app"'), '') AS in_app, coalesce(browser, '') AS browser
		FROM events WHERE project_id = ? AND timestamp >= ? AND `+linkIDExpr+` = ? AND NOT is_bot AND `+platformExpr+` IN ('android', 'ios')
		AND (event = '$deep_link' OR (event = '$link_click' AND coalesce(json_extract_string(properties, '$."$link_to"'), '') NOT IN ('web', 'preview')))
		AND coalesce(json_extract_string(properties, '$."$link_replay"'), '') != 'true'
		ORDER BY timestamp LIMIT 50000`, uint64(project), since, l.ID) {
		click := fmt.Sprint(row["click"])
		if row["event"] == "$link_click" {
			src, name := browserSource(fmt.Sprint(row["browser"]))
			if id := fmt.Sprint(row["in_app"]); id != "" && inAppName(id) != "" {
				src, name = id, inAppName(id)
			}
			get(src, name).Taps++
			if click != "" {
				from[click] = src
			}
			continue
		}
		if src, ok := from[click]; ok && click != "" {
			if !opened[click] {
				opened[click] = true
				rows[src].Opened++
			}
			continue
		}
		d := get("direct", "Straight from the tap")
		d.Taps++
		d.Opened++
	}
	out := make([]sourceOpen, 0, len(order))
	for _, k := range order {
		out = append(out, *rows[k])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Taps > out[j].Taps })
	return out
}

/* ── export: everything a project's links need, in a documented format (P2) ── */

type ExportDoc struct {
	Format     string          `json:"format"`
	Version    int             `json:"version"`
	ExportedAt string          `json:"exported_at"`
	Source     ExportSource    `json:"source"`
	Domains    []ExportDomain  `json:"domains"`
	Apps       []ExportApp     `json:"apps"`
	Allowed    []ExportAllowed `json:"allowed_destinations"`
	Links      []ExportLink    `json:"links"`
}

type ExportSource struct {
	BaseURL   string `json:"base_url"`
	ProjectID int64  `json:"project_id"`
}

type ExportDomain struct {
	Hostname string `json:"hostname"`
	Kind     string `json:"kind"` // custom | clearlook_subdomain
	State    string `json:"state"`
}

type ExportApp struct {
	ID             string   `json:"id"`
	Name           string   `json:"name"`
	Domain         string   `json:"domain"`
	AndroidPackage string   `json:"android_package"`
	AndroidSHA256  []string `json:"android_sha256"`
	IOSBundleID    string   `json:"ios_bundle_id"`
	IOSTeamID      string   `json:"ios_team_id"`
	IOSAppStoreID  string   `json:"ios_app_store_id"`
	IOSDeferral    bool     `json:"ios_deferral"`
}

type ExportAllowed struct {
	Pattern    string `json:"pattern"`
	VerifiedBy string `json:"verified_by"`
}

type ExportLink struct {
	ID           string            `json:"id"`
	ShortURL     string            `json:"short_url"`
	Domain       string            `json:"domain"`
	Slug         string            `json:"slug"`
	Destination  string            `json:"destination"`
	Title        string            `json:"title"`
	Tags         []string          `json:"tags"`
	Campaign     string            `json:"campaign"`
	UTM          map[string]string `json:"utm"`
	RedirectType int               `json:"redirect_type"`
	Passthrough  []string          `json:"passthrough"`
	Status       string            `json:"status"`
	QRStyle      map[string]any    `json:"qr_style"`
	App          *LinkApp          `json:"app,omitempty"`
	CreatedAt    string            `json:"created_at"`
}

func (a *API) exportDoc(ctx context.Context, p int64) (*ExportDoc, error) {
	d := &ExportDoc{Format: ExportFormat, Version: 1, ExportedAt: iso(now()), Source: ExportSource{BaseURL: a.S.BaseURL, ProjectID: p},
		Domains: []ExportDomain{}, Apps: []ExportApp{}, Allowed: []ExportAllowed{}, Links: []ExportLink{}}
	rows, err := a.db().QueryContext(ctx, `SELECT hostname, state, verify_token FROM link_domains WHERE project_id = ? ORDER BY hostname`, p)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var x ExportDomain
		var tok string
		rows.Scan(&x.Hostname, &x.State, &tok)
		x.Kind = "custom"
		if tok == "managed" {
			x.Kind = "clearlook_subdomain"
		}
		d.Domains = append(d.Domains, x)
	}
	rows.Close()
	if rows, err = a.db().QueryContext(ctx, `SELECT `+appCols+` FROM link_apps WHERE project_id = ? AND deleted_at IS NULL ORDER BY created_at`, p); err != nil {
		return nil, err
	}
	for rows.Next() {
		if x, err := scanApp(rows); err == nil {
			d.Apps = append(d.Apps, ExportApp{x.ID, x.Name, x.Domain, x.AndroidPackage, x.AndroidSHA256, x.IOSBundleID, x.IOSTeamID, x.IOSAppStoreID, x.IOSDeferral})
		}
	}
	rows.Close()
	if rows, err = a.db().QueryContext(ctx, `SELECT pattern, verified_by FROM allowed_destinations WHERE project_id = ? ORDER BY pattern`, p); err != nil {
		return nil, err
	}
	for rows.Next() {
		var x ExportAllowed
		rows.Scan(&x.Pattern, &x.VerifiedBy)
		d.Allowed = append(d.Allowed, x)
	}
	rows.Close()
	if rows, err = a.db().QueryContext(ctx, `SELECT `+linkCols+` FROM links WHERE project_id = ? AND deleted_at IS NULL ORDER BY created_at, id`, p); err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			continue
		}
		d.Links = append(d.Links, ExportLink{l.ID, a.short(l), l.Domain, l.Slug, l.Destination, l.Title, l.Tags, l.Campaign, l.UTM, l.RedirectType, l.Passthrough, l.Status, l.QRStyle, l.App, l.CreatedAt})
	}
	return d, nil
}

func (a *API) v1Export(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	q := r.URL.Query()
	stamp := now().Format("2006-01-02")
	switch q.Get("format") {
	case "", "json":
		d, err := a.exportDoc(ctx, pid(r))
		if err != nil {
			send(w, 500, problem("internal", "The export could not be read. Try again."))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="clearlook-links-export-v1-`+stamp+`.json"`)
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		enc.Encode(d)
	case "csv":
		switch q.Get("what") {
		case "", "links":
			a.exportRows(w, r, false)
		case "events":
			a.exportEvents(w, r)
		default:
			send(w, 400, problem("invalid_query", "what is links or events.", "what"))
		}
	case "jsonl":
		a.exportRows(w, r, true)
	default:
		send(w, 400, problem("invalid_query", "format is json, csv or jsonl.", "format"))
	}
}

// safeCell keeps a spreadsheet from running a cell as a formula
func safeCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func (a *API) exportEvents(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 || days > 3650 {
		days = 365
	}
	res, err := a.Events.Query(r.Context(), []store.Plan{{SQL: `SELECT strftime(timestamp, '%Y-%m-%dT%H:%M:%SZ') AS t, ` + linkIDExpr + ` AS link_id, event,
		` + platformExpr + ` AS platform, coalesce(json_extract_string(properties, '$."$link_to"'), '') AS to_,
		coalesce(json_extract_string(properties, '$."$click_id"'), '') AS click_id, coalesce(country_code, '') AS country, is_bot
		FROM events WHERE project_id = ? AND timestamp >= ? AND event IN ('$link_click', '$link_store', '$install', '$deep_link') AND ` + linkIDExpr + ` IS NOT NULL
		ORDER BY timestamp`, Args: []any{uint64(pid(r)), now().AddDate(0, 0, -days)}}}, store.Limits{Timeout: 60 * time.Second, MaxRows: 1_000_000})
	if err != nil {
		send(w, 500, problem("internal", "Events could not be read. Try a shorter time with ?days=30."))
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="clearlook-link-events-`+now().Format("2006-01-02")+`.csv"`)
	c := csv.NewWriter(w)
	c.Write([]string{"time", "link_id", "event", "platform", "to", "click_id", "country", "bot"})
	names := map[string]string{"$link_click": "click", "$link_store": "store_redirect", "$install": "first_open", "$deep_link": "reopen"}
	if len(res) > 0 {
		for _, row := range res[0] {
			bot, _ := row["is_bot"].(bool)
			c.Write([]string{fmt.Sprint(row["t"]), fmt.Sprint(row["link_id"]), names[fmt.Sprint(row["event"])], fmt.Sprint(row["platform"]), fmt.Sprint(row["to_"]), fmt.Sprint(row["click_id"]), fmt.Sprint(row["country"]), strconv.FormatBool(bot)})
		}
	}
	c.Flush()
}

/* ── import: an export back in, here or on any other Clearlook ── */

type importResult struct {
	DryRun   bool             `json:"dry_run"`
	Domains  []map[string]any `json:"domains"`
	Apps     []map[string]any `json:"apps"`
	Links    map[string]int   `json:"links"` // created, exists, waiting, failed, skipped
	Problems []map[string]any `json:"problems"`
	Moves    []map[string]any `json:"moves,omitempty"`    // page.link links and where they go now
	Warnings []string         `json:"warnings,omitempty"` // things to check by hand (Firebase Auth links)
	From     []string         `json:"from,omitempty"`     // Branch or OneLink, when the files held theirs
}

// v1Import reads an export and makes what's missing. It can run again and again: what exists is
// left alone, so after a domain goes live, the same file brings in the links that waited for it.
//
// It takes Clearlook's JSON export, Clearlook's CSV or JSON Lines, Google's Firebase export (one
// CSV per domain; send several as a form with one "file" each), or Branch's or AppsFlyer OneLink's
// links (DL-40) as CSV, JSON Lines or one long link a line. ?web= is the page for links that name
// none; ?app= the app for links that name none (the project's only app when it has one).
func (a *API) v1Import(w http.ResponseWriter, r *http.Request) {
	files, err := importFiles(r)
	if err != nil || len(files) == 0 {
		send(w, 400, problem("invalid_body", "Send the export file (up to 64 MB): Clearlook's JSON, CSV or JSON Lines, or Google's Firebase CSV."))
		return
	}
	if len(files) == 1 {
		var d ExportDoc
		if json.Unmarshal(bytes.TrimSpace(files[0]), &d) == nil && d.Format != "" {
			if d.Format != ExportFormat || d.Version != 1 {
				send(w, 400, problem("invalid_body", "This isn't a Clearlook links export (format "+ExportFormat+", version 1).", "format"))
				return
			}
			a.importDoc(w, r, d)
			return
		}
	}
	var rows []map[string]string
	var pre vendorImport
	for i, f := range files {
		// Branch or AppsFlyer OneLink (DL-40): their rows in Google's columns, then the one importer
		if raw, head, err := readRaw(f); err == nil && len(raw) > 0 {
			if v := vendorOf(head, raw); v != "" {
				out, probs, dropped := vendorRows(v, raw, strings.TrimSpace(r.URL.Query().Get("web")))
				rows = append(rows, out...)
				pre.add(v, probs, dropped)
				continue
			}
		}
		rs, err := readRows(f)
		if err != nil {
			send(w, 400, problem("invalid_body", fmt.Sprintf("File %d can't be read: %s. Send Google's Firebase CSV, or Clearlook's CSV, JSON Lines or JSON.", i+1, err.Error())))
			return
		}
		if len(rs) > 0 && rs[0]["shortlink"] == "" && rs[0]["domain"] == "" {
			send(w, 400, problem("invalid_body", fmt.Sprintf("File %d has no Short link column. Its first row should name the columns, like Google's export: Short link, link, apn, …", i+1)))
			return
		}
		rows = append(rows, rs...)
	}
	a.importFDL(w, r, rows, pre)
}

func (a *API) importDoc(w http.ResponseWriter, r *http.Request, d ExportDoc) {
	ctx := r.Context()
	p := pid(r)
	dry := r.URL.Query().Get("dry_run") == "1"
	res := importResult{DryRun: dry, Domains: []map[string]any{}, Apps: []map[string]any{}, Links: map[string]int{}, Problems: []map[string]any{}}

	// domains: live here already, a free name this server gives out, or one to verify by DNS
	live := map[string]bool{"": true}
	for _, x := range d.Domains {
		out := a.importDomain(r, p, x.Hostname, dry)
		live[fmt.Sprint(out["hostname"])] = out["status"] == "live" || out["status"] == "added"
		res.Domains = append(res.Domains, out)
	}
	if !dry {
		a.S.reloadDomains(ctx)
	}

	// allowed destinations (S1) come before the links that need them
	if !dry {
		for _, x := range d.Allowed {
			if v := cleanPattern(x.Pattern); v != "" {
				a.db().ExecContext(ctx, `INSERT OR IGNORE INTO allowed_destinations (project_id, pattern, verified_by, created_at) VALUES (?, ?, 'manual', ?)`, p, v, iso(now()))
			}
		}
	}

	// apps: the same app here (same domain and package or bundle) is reused, else made with a new id
	appIDs := map[string]string{}
	for _, x := range d.Apps {
		var id string
		a.db().QueryRowContext(ctx, `SELECT id FROM link_apps WHERE project_id = ? AND deleted_at IS NULL AND domain = ? AND android_package = ? AND ios_bundle_id = ?`,
			p, strings.ToLower(x.Domain), x.AndroidPackage, x.IOSBundleID).Scan(&id)
		if id != "" {
			appIDs[x.ID] = id
			res.Apps = append(res.Apps, map[string]any{"name": x.Name, "status": "exists", "id": id})
			continue
		}
		if !live[strings.ToLower(x.Domain)] {
			res.Apps = append(res.Apps, map[string]any{"name": x.Name, "status": "waiting", "fix": "Its domain " + x.Domain + " isn't live here yet."})
			continue
		}
		app := &App{ProjectID: p, AndroidSHA256: []string{}}
		name, pkg, fps, bundle, team, store, defer_ := x.Name, x.AndroidPackage, x.AndroidSHA256, x.IOSBundleID, x.IOSTeamID, x.IOSAppStoreID, x.IOSDeferral
		in := appInput{Name: &name, AndroidPackage: &pkg, AndroidSHA256: &fps, IOSBundleID: &bundle, IOSTeamID: &team, IOSAppStoreID: &store, IOSDeferral: &defer_}
		if err := in.apply(app); err != nil {
			res.Apps = append(res.Apps, map[string]any{"name": x.Name, "status": "failed", "fix": err.Error()})
			continue
		}
		if dry {
			appIDs[x.ID] = "new"
			res.Apps = append(res.Apps, map[string]any{"name": x.Name, "status": "would_add"})
			continue
		}
		app.ID, app.Domain = newID("app_"), strings.ToLower(x.Domain)
		fp, _ := json.Marshal(app.AndroidSHA256)
		if _, err := a.db().ExecContext(ctx, `INSERT INTO link_apps (id, project_id, name, domain, android_package, android_sha256, ios_bundle_id, ios_team_id, ios_app_store_id, ios_deferral, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, app.ID, p, app.Name, app.Domain, app.AndroidPackage, string(fp), app.IOSBundleID, app.IOSTeamID, app.IOSAppStoreID, app.IOSDeferral, iso(now()), iso(now())); err != nil {
			res.Apps = append(res.Apps, map[string]any{"name": x.Name, "status": "failed", "fix": "It could not be saved. Try again."})
			continue
		}
		appIDs[x.ID] = app.ID
		res.Apps = append(res.Apps, map[string]any{"name": x.Name, "status": "added", "id": app.ID})
	}
	if !dry {
		a.S.reloadApps(ctx)
	}

	// links: one for one, same domain and short name, so printed codes and old posts keep working
	for _, l := range d.Links {
		dom := strings.ToLower(l.Domain)
		if strings.HasPrefix(l.Slug, "~") {
			res.Links["skipped"]++ // a Firebase long link: made again on its first tap
			continue
		}
		var have string
		a.db().QueryRowContext(ctx, `SELECT destination FROM links WHERE project_id = ? AND domain = ? AND slug = ? AND deleted_at IS NULL`, p, dom, l.Slug).Scan(&have)
		if have != "" {
			res.Links["exists"]++
			continue
		}
		if !live[dom] {
			res.Links["waiting"]++
			continue
		}
		dest, slug, title, campaign, tags, pass := l.Destination, l.Slug, l.Title, l.Campaign, nonNilS(l.Tags), nonNilS(l.Passthrough)
		rt := l.RedirectType
		in := input{Destination: &dest, Domain: &dom, Slug: &slug, Title: &title, Campaign: &campaign, Tags: &tags, UTM: l.UTM, RedirectType: &rt, Passthrough: &pass, QRStyle: l.QRStyle, source: "import"}
		if l.App != nil && l.App.AppID != "" {
			id, ok := appIDs[l.App.AppID]
			if !ok {
				res.Links["waiting"]++
				continue
			}
			c := *l.App
			c.AppID = id
			in.App = &c
		}
		if dry {
			res.Links["would_add"]++
			continue
		}
		made, _, pr := a.makeLink(r, p, in)
		if made == nil {
			res.Links["failed"]++
			if len(res.Problems) < 50 {
				pr["link"] = l.ShortURL
				res.Problems = append(res.Problems, pr)
			}
			continue
		}
		if l.Status == "paused" {
			a.db().ExecContext(ctx, `UPDATE links SET status = 'paused' WHERE id = ?`, made.ID)
			a.S.forget(made.Domain, made.Slug)
		}
		res.Links["created"]++
	}
	sort.SliceStable(res.Domains, func(i, j int) bool { return res.Domains[i]["status"] == "taken" && res.Domains[j]["status"] != "taken" })
	send(w, 200, res)
}

func nonNilS(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// explain: the ?d=1 page as data, plus anything that would stop the link working
func (a *API) explain(w http.ResponseWriter, r *http.Request) {
	l := a.owned(w, r)
	if l == nil {
		return
	}
	var app *App
	if l.App != nil {
		app = a.S.appsNow().get(l.App.AppID)
	}
	out := map[string]any{"link_id": l.ID, "short_url": a.short(l), "status": l.Status, "routes": routes(l, app, finalURL(l, nil))}
	var warn []string
	switch {
	case l.Status == "paused":
		warn = append(warn, "The link is paused: everyone gets a not-found page. Turn it back on under Links.")
	case l.Status == "flagged" && l.FlagReason == "in_review":
		warn = append(warn, "The link is held while its site is checked (new sites are checked once). It opens on its own once cleared.")
	case l.Status == "flagged":
		warn = append(warn, "The link was stopped by the safety check: "+first(flagWords(l.FlagReason), "its page may be unsafe")+". Change where it goes, or report a mistake.")
	}
	if l.App != nil && app == nil {
		warn = append(warn, "Its app was removed, so it opens the web page everywhere. Add the app again under Links › App links.")
	}
	if app != nil && !app.android() && !app.ios() {
		warn = append(warn, app.Name+" has no Android or iOS details yet, so the link opens the web page. Add them under Links › App links.")
	}
	out["warnings"] = nonNilS(warn)
	if l.App != nil {
		out["preview"] = map[string]string{"title": first(l.App.Social.Title, l.Title), "description": l.App.Social.Description, "image": l.App.Social.Image}
	}
	send(w, 200, out)
}
