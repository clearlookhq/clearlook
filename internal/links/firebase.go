package links

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/store"
)

/* ─────────────────────────────────────────────────────────
 * FIREBASE, BOTH WAYS (Deep Links PRD DL-12, DL-13)
 *   columns     Google's FDL export has 29 columns; Clearlook's own
 *               export uses the same 29 in the same order, then six of
 *               its own, so one file goes into Clearlook, Firebase
 *               style tools or a spreadsheet
 *   import      a Google export (one CSV per domain), Clearlook's CSV
 *               or JSON Lines. Headers match loosely. Archived links
 *               come in switched off. page.link links move to the
 *               app's domain, same short name
 *   shortLinks  POST /v1/shortLinks and GET /v1/{link}/linkStats take
 *               and give Google's REST fields, so an FDL backend only
 *               changes its host. Unknown fields are never refused
 * ───────────────────────────────────────────────────────── */

// fdlColumns: Google's export, in Google's order
var fdlColumns = []string{"Short link", "link", "apn", "afl", "amv", "ibi", "ifl", "ius", "ipfl", "ipbi", "isi", "imv", "efr", "ofl", "st", "sd", "si",
	"utm_source", "utm_medium", "utm_campaign", "utm_term", "utm_content", "at", "ct", "mt", "pt", "archived status", "link name", "creation timestamp"}

// ownColumns: Clearlook's, after Google's
var ownColumns = []string{"domain", "path", "routes_json", "rules_json", "expires_at", "taps_total"}

// colKey matches headers loosely: "Short link", "short_link" and "SHORT LINK" are one column
func colKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// googleHost: a domain only Google can serve, so its links move to one of the project's
func googleHost(h string) bool {
	return strings.HasSuffix(h, ".page.link") || strings.HasSuffix(h, ".app.goo.gl") || h == "goo.gl"
}

/* ── export rows ── */

func (a *API) fdlRow(l *Link, taps int64) map[string]string {
	row := map[string]string{"Short link": a.short(l), "link": l.Destination, "link name": l.Title, "creation timestamp": l.CreatedAt,
		"domain": l.Domain, "path": l.Slug, "rules_json": "[]", "taps_total": strconv.FormatInt(taps, 10)}
	if l.Domain == "" {
		row["domain"] = a.S.instanceHost()
	}
	if l.Status == "paused" {
		row["archived status"] = "archived"
	}
	for k, v := range l.UTM {
		row["utm_"+k] = v
	}
	var app *App
	if la := l.App; la != nil {
		app = a.S.appsNow().get(la.AppID)
		if app != nil {
			row["apn"], row["ibi"], row["isi"] = app.AndroidPackage, app.IOSBundleID, app.IOSAppStoreID
		}
		row["afl"], row["amv"], row["ifl"], row["imv"], row["ius"] = la.Android.Fallback, la.Android.MinVersion, la.IOS.Fallback, la.IOS.MinVersion, la.IOS.Scheme
		row["ipfl"], row["ofl"] = la.IPadFallback, la.DesktopFallback
		if la.SkipPreview {
			row["efr"] = "1"
		}
		row["st"], row["sd"], row["si"] = la.Social.Title, la.Social.Description, la.Social.Image
		for k, v := range la.StoreParams {
			row[k] = v
		}
	}
	// the same on every server: the link's own id here is a placeholder, like the click's
	rs, _ := json.Marshal(routes(l, app, finalURL(l, nil)))
	row["routes_json"] = strings.ReplaceAll(string(rs), l.ID, "\u003clink\u003e")
	return row
}

// linkTaps: every person's tap on each of the project's links, all time (bots and previews left out)
func (a *API) linkTaps(r *http.Request, project int64) map[string]int64 {
	out := map[string]int64{}
	if a.Events == nil {
		return out
	}
	res, err := a.Events.Query(r.Context(), []store.Plan{{SQL: `SELECT ` + linkIDExpr + ` AS id, ` + tapCount + ` AS n FROM events
		WHERE project_id = ? AND event = '$link_click' AND NOT is_bot GROUP BY 1`, Args: []any{uint64(project)}}}, store.Limits{Timeout: 60 * time.Second, MaxRows: 2_000_000})
	if err != nil || len(res) == 0 {
		return out
	}
	for _, row := range res[0] {
		out[fmt.Sprint(row["id"])] = num(row["n"])
	}
	return out
}

func (a *API) exportRows(w http.ResponseWriter, r *http.Request, jsonl bool) {
	d, err := a.exportDoc(r.Context(), pid(r))
	if err != nil {
		send(w, 500, problem("internal", "The export could not be read. Try again."))
		return
	}
	taps := a.linkTaps(r, pid(r))
	stamp := now().Format("2006-01-02")
	cols := append(append([]string{}, fdlColumns...), ownColumns...)
	if jsonl {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Content-Disposition", `attachment; filename="clearlook-links-`+stamp+`.jsonl"`)
		enc := json.NewEncoder(w)
		for _, x := range d.Links {
			l := &Link{ID: x.ID, Domain: x.Domain, Slug: x.Slug, Destination: x.Destination, Title: x.Title, UTM: x.UTM, Status: x.Status, App: x.App, CreatedAt: x.CreatedAt}
			enc.Encode(a.fdlRow(l, taps[x.ID]))
		}
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="clearlook-links-`+stamp+`.csv"`)
	c := csv.NewWriter(w)
	c.Write(cols)
	for _, x := range d.Links {
		l := &Link{ID: x.ID, Domain: x.Domain, Slug: x.Slug, Destination: x.Destination, Title: x.Title, UTM: x.UTM, Status: x.Status, App: x.App, CreatedAt: x.CreatedAt}
		row := a.fdlRow(l, taps[x.ID])
		out := make([]string, len(cols))
		for i, k := range cols {
			out[i] = safeCell(row[k])
		}
		c.Write(out)
	}
	c.Flush()
}

/* ── import: Google's export, or Clearlook's CSV or JSON Lines ── */

// readRows turns one file into rows keyed by colKey; ok is false when it isn't rows at all
func readRows(b []byte) ([]map[string]string, error) {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")) // a spreadsheet's byte order mark
	t := bytes.TrimSpace(b)
	if len(t) > 0 && t[0] == '{' {
		var rows []map[string]string
		dec := json.NewDecoder(bytes.NewReader(t))
		for dec.More() {
			var m map[string]any
			if err := dec.Decode(&m); err != nil {
				return nil, fmt.Errorf("line %d isn't JSON", len(rows)+1)
			}
			row := map[string]string{}
			for k, v := range m {
				if v != nil {
					row[colKey(k)] = fmt.Sprint(v)
				}
			}
			rows = append(rows, row)
		}
		return rows, nil
	}
	c := csv.NewReader(bytes.NewReader(t))
	c.FieldsPerRecord = -1
	c.LazyQuotes = true
	recs, err := c.ReadAll()
	if err != nil || len(recs) == 0 {
		return nil, fmt.Errorf("it isn't a CSV file")
	}
	head := make([]string, len(recs[0]))
	for i, h := range recs[0] {
		head[i] = colKey(h)
	}
	var rows []map[string]string
	for _, rec := range recs[1:] {
		row := map[string]string{}
		for i, v := range rec {
			if i < len(head) && head[i] != "" {
				row[head[i]] = unsafeCell(strings.TrimSpace(v))
			}
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// unsafeCell undoes safeCell, so an export goes back in as it came out
func unsafeCell(s string) string {
	if len(s) > 1 && s[0] == '\'' && strings.ContainsRune("=+-@\t\r", rune(s[1])) {
		return s[1:]
	}
	return s
}

// importFiles: the body as one file, or a form with several (Google gives one CSV per domain)
func importFiles(r *http.Request) ([][]byte, error) {
	mt, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "multipart/form-data" {
		b, err := io.ReadAll(io.LimitReader(r.Body, 64<<20))
		return [][]byte{b}, err
	}
	var out [][]byte
	mr := multipart.NewReader(io.LimitReader(r.Body, 128<<20), params["boundary"])
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return nil, err
		}
		if p.FileName() == "" && p.FormName() != "file" {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(p, 64<<20))
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
}

func archived(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "archived", "true", "yes", "1", "disabled":
		return true
	}
	return false
}

func parseWhen(v string) (time.Time, bool) {
	v = strings.TrimSpace(v)
	for _, f := range []string{time.RFC3339Nano, "2006-01-02 15:04:05.999999999 MST", "2006-01-02 15:04:05 MST", "2006-01-02T15:04:05", "2006-01-02 15:04:05", "2006-01-02"} {
		if t, err := time.Parse(f, v); err == nil {
			return t.UTC(), true
		}
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 1e9 {
		if n > 1e12 {
			return time.UnixMilli(n).UTC(), true
		}
		return time.Unix(n, 0).UTC(), true
	}
	return time.Time{}, false
}

// fdlQuery: a row's FDL parameters as a long link's would be
func fdlQuery(row map[string]string) url.Values {
	q := url.Values{}
	for _, c := range fdlColumns[1:26] {
		if v := row[colKey(c)]; v != "" {
			q.Set(c, v)
		}
	}
	return q
}

// importFDL brings in rows one for one. Like the JSON import it can run again and again.
// vendorImport: what reading Branch or OneLink files found before the import
type vendorImport struct {
	vendors  map[string]bool
	problems []vendorProblem
	dropped  map[string]int
}

func (v *vendorImport) add(vendor string, probs []vendorProblem, dropped map[string]int) {
	if v.vendors == nil {
		v.vendors, v.dropped = map[string]bool{}, map[string]int{}
	}
	v.vendors[vendor] = true
	v.problems = append(v.problems, probs...)
	for k, n := range dropped {
		v.dropped[k] += n
	}
}

func (a *API) importFDL(w http.ResponseWriter, r *http.Request, rows []map[string]string, pre vendorImport) {
	ctx := r.Context()
	p := pid(r)
	dry := r.URL.Query().Get("dry_run") == "1"
	res := importResult{DryRun: dry, Domains: []map[string]any{}, Apps: []map[string]any{}, Links: map[string]int{}, Problems: []map[string]any{}}
	moves := map[[2]string]int{}
	missing := map[string]int{}
	domains := map[string]map[string]any{}
	live := map[string]bool{}
	var apps []*App
	for _, x := range a.S.appsNow().all() {
		if x.ProjectID == p {
			apps = append(apps, x)
		}
	}
	appFor := func(apn, ibi string) *App {
		for _, x := range apps {
			if (apn != "" && x.AndroidPackage == apn) || (ibi != "" && x.IOSBundleID == ibi) {
				return x
			}
		}
		return nil
	}
	note := func(link string, pr map[string]any) {
		if len(res.Problems) < 50 {
			pr["link"] = link
			res.Problems = append(res.Problems, pr)
		}
	}
	// Branch and OneLink links don't name the app: ?app=, or the project's only one
	var vendorApp *App
	if want := strings.TrimSpace(r.URL.Query().Get("app")); want != "" {
		for _, x := range apps {
			if x.ID == want || x.AndroidPackage == want || x.IOSBundleID == want || strings.EqualFold(x.Name, want) {
				vendorApp = x
			}
		}
		if vendorApp == nil {
			send(w, 400, problem("not_found", "No app "+want+" on this project. Use its name, Android package or iOS bundle ID from Links › App links.", "app"))
			return
		}
	} else if len(apps) == 1 {
		vendorApp = apps[0]
	}
	for _, pr := range pre.problems {
		res.Links["failed"]++
		note(pr.link, problem(pr.code, pr.msg, pr.field))
	}
	from := map[string]bool{}
	for v := range pre.vendors {
		from[v] = true
	}
	allowed := map[string]bool{}
	for _, row := range rows {
		vendor := row["vendor"]
		short := row["shortlink"]
		u, err := url.Parse(short)
		host, path := "", ""
		if err == nil {
			host, path = strings.ToLower(u.Hostname()), u.Path
		}
		if v := row["domain"]; v != "" {
			host = strings.ToLower(v)
		}
		if v := row["path"]; v != "" {
			path = v
		}
		slug := strings.ToLower(strings.Trim(path, "/"))
		dest := row["link"]
		if host == "" || slug == "" || dest == "" {
			res.Links["failed"]++
			note(short, problem("invalid_row", "A row needs its short link and its link (the page it opens).", "Short link"))
			continue
		}
		apn, ibi := row["apn"], first(row["ibi"], row["ipbi"])
		var app *App
		if vendor != "" && apn == "" && ibi == "" {
			if vendorApp == nil {
				res.Links["waiting"]++
				missing["the app these links open (with several apps, name it: app in the API)"]++
				continue
			}
			app = vendorApp
		} else if apn != "" || ibi != "" {
			if app = appFor(apn, ibi); app == nil {
				missing[first(apn, ibi)]++
				res.Links["waiting"]++
				continue
			}
		}
		// where it lives here: page.link can't move, so its links go to the app's domain
		dom := host
		if elsewhere(host) != "" {
			switch {
			case app != nil:
				dom = app.Domain
			case a.S.AppDomain != "":
				dom = strings.SplitN(host, ".", 2)[0] + "." + a.S.AppDomain
			default:
				res.Links["waiting"]++
				note(short, problem("domain_needed", "Links on "+host+" need a domain of yours here. Add one under Links › Domains, then run this import again.", "domain"))
				continue
			}
			moves[[2]string{host, dom}]++
		}
		if app != nil && dom != app.Domain {
			res.Links["failed"]++
			note(short, problem("invalid_link", app.Name+" lives on "+app.Domain+" here, so links on "+dom+" can't open it. Move the app's domain under Links › App links, or keep these links as web links.", "domain"))
			continue
		}
		if _, seen := domains[dom]; !seen {
			d := a.importDomain(r, p, dom, dry)
			domains[dom] = d
			live[dom] = d["status"] == "live" || d["status"] == "added"
		}
		var have string
		a.db().QueryRowContext(ctx, `SELECT destination FROM links WHERE project_id = ? AND domain = ? AND slug = ? AND deleted_at IS NULL`, p, dom, slug).Scan(&have)
		if have != "" {
			res.Links["exists"]++
			continue
		}
		if !live[dom] {
			res.Links["waiting"]++
			continue
		}
		q := fdlQuery(row)
		source := "fdl_import"
		if vendor != "" {
			source = vendor + "_import"
		}
		var la *LinkApp
		utm := map[string]string{}
		if app != nil {
			la, utm = linkAppFrom(q, source)
			la.AppID = app.ID
		} else {
			_, utm = linkAppFrom(q, source)
		}
		// the places these links already send people are the project's own choice (S1, S2)
		for _, k := range []string{"link", "afl", "ifl", "ipfl", "ofl"} {
			if h := hostOf(q.Get(k)); h != "" && !alwaysOK[h] {
				allowed[site(h)] = true
			}
		}
		if dry {
			res.Links["would_add"]++
			continue
		}
		for s := range allowed {
			a.db().ExecContext(ctx, `INSERT OR IGNORE INTO allowed_destinations (project_id, pattern, verified_by, created_at) VALUES (?, ?, 'links', ?)`, p, s, iso(now()))
		}
		forgetAllowed(p)
		allowed = map[string]bool{}
		title := clip(row["linkname"], 200)
		in := input{Destination: &dest, Domain: &dom, Slug: &slug, Title: &title, UTM: utm, App: la, source: source}
		made, _, pr := a.makeLink(r, p, in)
		if made == nil {
			res.Links["failed"]++
			note(short, pr)
			continue
		}
		if archived(row["archivedstatus"]) {
			a.db().ExecContext(ctx, `UPDATE links SET status = 'paused' WHERE id = ?`, made.ID)
		}
		if t, ok := parseWhen(row["creationtimestamp"]); ok {
			a.db().ExecContext(ctx, `UPDATE links SET created_at = ? WHERE id = ?`, iso(t), made.ID)
		}
		a.S.forget(made.Domain, made.Slug)
		res.Links["created"]++
	}
	if !dry {
		a.S.reloadDomains(ctx)
	}
	for _, d := range domains {
		res.Domains = append(res.Domains, d)
	}
	sort.Slice(res.Domains, func(i, j int) bool {
		return fmt.Sprint(res.Domains[i]["hostname"]) < fmt.Sprint(res.Domains[j]["hostname"])
	})
	for k, n := range missing {
		res.Apps = append(res.Apps, map[string]any{"name": k, "status": "needed", "links": n,
			"fix": "Add the app " + k + " under Links › App links (with its signing key and Team ID), then run this import again. " + plural(n, "link waits", "links wait") + " for it."})
	}
	for k, n := range moves {
		note := "Google turns " + k[0] + " off, so these links move to " + k[1] + " with the same short names. Update printed codes and posts that use the old address."
		if who := elsewhere(k[0]); who != "Google" {
			note = k[0] + " belongs to " + who + ", so these links move to " + k[1] + " with the same short names. Old " + k[0] + " links work only while your " + who + " account does: update printed codes and posts that use them."
		}
		res.Moves = append(res.Moves, map[string]any{"from": k[0], "to": k[1], "links": n, "note": note})
	}
	if len(pre.dropped) > 0 {
		var ks []string
		for k, n := range pre.dropped {
			ks = append(ks, fmt.Sprintf("%s (%d)", k, n))
		}
		sort.Strings(ks)
		res.Warnings = append(res.Warnings, "Left out, as Clearlook has no such setting: "+strings.Join(ks, ", ")+".")
	}
	for k := range from {
		res.From = append(res.From, k)
	}
	sort.Strings(res.From)
	sort.Slice(res.Moves, func(i, j int) bool { return fmt.Sprint(res.Moves[i]["from"]) < fmt.Sprint(res.Moves[j]["from"]) })
	for h := range domains {
		if elsewhere(h) == "" && len(pre.vendors) == 0 && !strings.HasSuffix(h, "."+a.S.AppDomain) {
			res.Warnings = append(res.Warnings, "If "+h+" also carries Firebase Auth email links (/__/auth/…), keep those on Firebase Hosting. Clearlook never answers them.")
		}
	}
	sort.Strings(res.Warnings)
	send(w, 200, res)
}

// importDomain: live here already, a free name this server gives out, or one to verify by DNS
func (a *API) importDomain(r *http.Request, p int64, h string, dry bool) map[string]any {
	ctx := r.Context()
	h = strings.ToLower(strings.TrimSpace(h))
	if h == a.S.instanceHost() {
		return map[string]any{"hostname": h, "status": "live"}
	}
	var owner int64
	var state string
	err := a.db().QueryRowContext(ctx, `SELECT project_id, state FROM link_domains WHERE hostname = ?`, h).Scan(&owner, &state)
	switch {
	case err == nil && owner != p:
		return map[string]any{"hostname": h, "status": "taken", "fix": h + " belongs to another project on this server. Remove it there first."}
	case err == nil && state == "live":
		return map[string]any{"hostname": h, "status": "live"}
	case err == nil:
		return map[string]any{"hostname": h, "status": "waiting", "fix": "Finish the DNS step for " + h + " under Links › Domains, then run this import again."}
	case a.S.AppDomain != "" && strings.HasSuffix(h, "."+a.S.AppDomain) && labelRe.MatchString(strings.TrimSuffix(h, "."+a.S.AppDomain)):
		if !dry {
			a.db().ExecContext(ctx, `INSERT OR IGNORE INTO link_domains (hostname, project_id, state, verify_method, verify_token, created_at) VALUES (?, ?, 'live', 'cname', 'managed', ?)`, h, p, iso(now()))
		}
		return map[string]any{"hostname": h, "status": "added"}
	case !hostRe.MatchString(h):
		return map[string]any{"hostname": h, "status": "skipped", "fix": "Not a domain name."}
	}
	method := "cname"
	if strings.Count(h, ".") == 1 {
		method = "txt"
	}
	tok := "platform-verify=" + randomSlug(22)
	out := map[string]any{"hostname": h, "status": "waiting", "fix": "Point " + h + " at this server and verify it under Links › Domains, then run this import again."}
	if !dry {
		a.db().ExecContext(ctx, `INSERT OR IGNORE INTO link_domains (hostname, project_id, state, verify_method, verify_token, created_at) VALUES (?, ?, 'pending', ?, ?, ?)`, h, p, method, tok, iso(now()))
		out["record"] = a.record(h, method, tok)
	}
	return out
}

/* ── the FDL REST shim (DL-12) ── */

type fdlBody struct {
	LongDynamicLink string `json:"longDynamicLink"`
	DynamicLinkInfo *struct {
		DomainURIPrefix   string `json:"domainUriPrefix"`
		DynamicLinkDomain string `json:"dynamicLinkDomain"`
		Link              string `json:"link"`
		AndroidInfo       struct {
			AndroidPackageName           string `json:"androidPackageName"`
			AndroidFallbackLink          string `json:"androidFallbackLink"`
			AndroidMinPackageVersionCode string `json:"androidMinPackageVersionCode"`
		} `json:"androidInfo"`
		IOSInfo struct {
			IOSBundleID         string `json:"iosBundleId"`
			IOSFallbackLink     string `json:"iosFallbackLink"`
			IOSCustomScheme     string `json:"iosCustomScheme"`
			IOSIpadFallbackLink string `json:"iosIpadFallbackLink"`
			IOSIpadBundleID     string `json:"iosIpadBundleId"`
			IOSAppStoreID       string `json:"iosAppStoreId"`
			IOSMinimumVersion   string `json:"iosMinimumVersion"`
		} `json:"iosInfo"`
		NavigationInfo struct {
			EnableForcedRedirect bool `json:"enableForcedRedirect"`
		} `json:"navigationInfo"`
		AnalyticsInfo struct {
			GooglePlayAnalytics struct {
				UTMSource   string `json:"utmSource"`
				UTMMedium   string `json:"utmMedium"`
				UTMCampaign string `json:"utmCampaign"`
				UTMTerm     string `json:"utmTerm"`
				UTMContent  string `json:"utmContent"`
			} `json:"googlePlayAnalytics"`
			ItunesConnectAnalytics struct {
				At string `json:"at"`
				Ct string `json:"ct"`
				Mt string `json:"mt"`
				Pt string `json:"pt"`
			} `json:"itunesConnectAnalytics"`
		} `json:"analyticsInfo"`
		SocialMetaTagInfo struct {
			SocialTitle       string `json:"socialTitle"`
			SocialDescription string `json:"socialDescription"`
			SocialImageLink   string `json:"socialImageLink"`
		} `json:"socialMetaTagInfo"`
		DesktopInfo struct {
			DesktopFallbackLink string `json:"desktopFallbackLink"`
		} `json:"desktopInfo"`
	} `json:"dynamicLinkInfo"`
	Suffix struct {
		Option       string `json:"option"`
		CustomSuffix string `json:"customSuffix"`
	} `json:"suffix"`
	Name string `json:"name"` // managedShortLinks:create
}

// fdlKnown: the fields read; anything else is reported as a warning, never refused
var fdlKnown = map[string]map[string]bool{
	"":                {"longDynamicLink": true, "dynamicLinkInfo": true, "suffix": true, "sdkVersion": true, "name": true},
	"dynamicLinkInfo": {"domainUriPrefix": true, "dynamicLinkDomain": true, "link": true, "androidInfo": true, "iosInfo": true, "navigationInfo": true, "analyticsInfo": true, "socialMetaTagInfo": true, "desktopInfo": true},
}

type fdlWarning struct {
	Code    string `json:"warningCode"`
	Message string `json:"warningMessage"`
}

// fdlError answers in Google's shape, so an FDL client reads it as before
func fdlError(w http.ResponseWriter, code int, msg string) {
	status := map[int]string{400: "INVALID_ARGUMENT", 401: "UNAUTHENTICATED", 403: "PERMISSION_DENIED", 404: "NOT_FOUND", 429: "RESOURCE_EXHAUSTED"}[code]
	if status == "" {
		status = "INTERNAL"
	}
	send(w, code, map[string]any{"error": map[string]any{"code": code, "message": msg, "status": status}})
}

// fdlShape turns Clearlook's own errors ({"code","message"}) into Google's on the way out
type fdlWriter struct {
	http.ResponseWriter
	status int
	buf    bytes.Buffer
}

func (f *fdlWriter) WriteHeader(c int) {
	f.status = c
	if c < 400 {
		f.ResponseWriter.WriteHeader(c)
	}
}

func (f *fdlWriter) Write(b []byte) (int, error) {
	if f.status >= 400 {
		return f.buf.Write(b)
	}
	return f.ResponseWriter.Write(b)
}

// fdlCall: Google's ?key= carries a Clearlook API key, and errors come back in Google's shape
func fdlCall(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if k := r.URL.Query().Get("key"); k != "" && r.Header.Get("Authorization") == "" {
			r.Header.Set("Authorization", "Bearer "+k)
			q := r.URL.Query()
			q.Del("key")
			r.URL.RawQuery = q.Encode()
		}
		fw := &fdlWriter{ResponseWriter: w}
		next(fw, r)
		if fw.status < 400 {
			return
		}
		var p struct {
			Message string `json:"message"`
			Error   any    `json:"error"`
		}
		json.Unmarshal(fw.buf.Bytes(), &p)
		if p.Error != nil { // already Google's shape
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(fw.status)
			w.Write(fw.buf.Bytes())
			return
		}
		msg := p.Message
		if msg == "" {
			msg = strings.TrimSpace(fw.buf.String())
		}
		if fw.status == 401 {
			msg = "Send a Clearlook API key as ?key= (where the Firebase Web API key went), or as Authorization: Bearer. Make one under Settings › API keys."
		}
		fdlError(w, fw.status, msg)
	}
}

func (a *API) fdlShortLinks(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	var b fdlBody
	if err := json.Unmarshal(raw, &b); err != nil {
		fdlError(w, 400, "Send the request as JSON, the same body as Firebase's shortLinks call.")
		return
	}
	var warn []fdlWarning
	var top map[string]json.RawMessage
	json.Unmarshal(raw, &top)
	for k := range top {
		if !fdlKnown[""][k] {
			warn = append(warn, fdlWarning{"UNRECOGNIZED_PARAM", "Ignored " + k + "."})
		}
	}
	if info, ok := top["dynamicLinkInfo"]; ok {
		var m map[string]json.RawMessage
		json.Unmarshal(info, &m)
		for k := range m {
			if !fdlKnown["dynamicLinkInfo"][k] {
				warn = append(warn, fdlWarning{"UNRECOGNIZED_PARAM", "Ignored dynamicLinkInfo." + k + "."})
			}
		}
	}
	// the same parameters a long link carries, from either form
	var host string
	q := url.Values{}
	if b.LongDynamicLink != "" {
		u, err := url.Parse(b.LongDynamicLink)
		if err != nil || u.Host == "" {
			fdlError(w, 400, "longDynamicLink isn't a web address. It looks like https://go.yourapp.com/?link=…")
			return
		}
		host, q = strings.ToLower(u.Hostname()), u.Query()
	}
	if d := b.DynamicLinkInfo; d != nil {
		if d.DomainURIPrefix != "" {
			if u, err := url.Parse(d.DomainURIPrefix); err == nil {
				host = strings.ToLower(first(u.Hostname(), d.DomainURIPrefix))
			}
		} else if d.DynamicLinkDomain != "" {
			host = strings.ToLower(d.DynamicLinkDomain)
		}
		set := func(k, v string) {
			if v != "" {
				q.Set(k, v)
			}
		}
		set("link", d.Link)
		set("apn", d.AndroidInfo.AndroidPackageName)
		set("afl", d.AndroidInfo.AndroidFallbackLink)
		set("amv", d.AndroidInfo.AndroidMinPackageVersionCode)
		set("ibi", d.IOSInfo.IOSBundleID)
		set("ifl", d.IOSInfo.IOSFallbackLink)
		set("ius", d.IOSInfo.IOSCustomScheme)
		set("ipfl", d.IOSInfo.IOSIpadFallbackLink)
		set("ipbi", d.IOSInfo.IOSIpadBundleID)
		set("isi", d.IOSInfo.IOSAppStoreID)
		set("imv", d.IOSInfo.IOSMinimumVersion)
		if d.NavigationInfo.EnableForcedRedirect {
			q.Set("efr", "1")
		}
		ga := d.AnalyticsInfo.GooglePlayAnalytics
		set("utm_source", ga.UTMSource)
		set("utm_medium", ga.UTMMedium)
		set("utm_campaign", ga.UTMCampaign)
		set("utm_term", ga.UTMTerm)
		set("utm_content", ga.UTMContent)
		ia := d.AnalyticsInfo.ItunesConnectAnalytics
		set("at", ia.At)
		set("ct", ia.Ct)
		set("mt", ia.Mt)
		set("pt", ia.Pt)
		set("st", d.SocialMetaTagInfo.SocialTitle)
		set("sd", d.SocialMetaTagInfo.SocialDescription)
		set("si", d.SocialMetaTagInfo.SocialImageLink)
		set("ofl", d.DesktopInfo.DesktopFallbackLink)
	}
	if q.Get("link") == "" {
		fdlError(w, 400, "Send dynamicLinkInfo.link: the page the link opens, like https://yourapp.com/product/42.")
		return
	}
	p := pid(r)
	// the domain: one of the project's, or, for an old page.link prefix, the app's own
	ctx := r.Context()
	var app *App
	apn, ibi := q.Get("apn"), first(q.Get("ibi"), q.Get("ipbi"))
	for _, x := range a.S.appsNow().all() {
		if x.ProjectID == p && ((apn != "" && x.AndroidPackage == apn) || (ibi != "" && x.IOSBundleID == ibi)) {
			app = x
			break
		}
	}
	if apn != "" && (app == nil || app.AndroidPackage != apn) {
		warn = append(warn, fdlWarning{"NOT_IN_PROJECT_ANDROID_PACKAGE_NAME", apn + " isn't an app in this project. Add it under Links › App links."})
	}
	if ibi != "" && (app == nil || app.IOSBundleID != ibi) {
		warn = append(warn, fdlWarning{"NOT_IN_PROJECT_IOS_BUNDLE_ID", ibi + " isn't an app in this project. Add it under Links › App links."})
	}
	dom := host
	if googleHost(host) || host == "" {
		if app != nil {
			dom = app.Domain
		} else {
			dom = ""
		}
		if host != "" {
			warn = append(warn, fdlWarning{"LINK_DOMAIN_MOVED", host + " is Google's. The link is on " + first(dom, a.S.instanceHost()) + " instead."})
		}
	} else if !a.domainOK(ctx, p, dom) {
		fdlError(w, 400, "domainUriPrefix https://"+host+" isn't a live link domain in this project. Add it under Links › Domains, or use one that is.")
		return
	}
	if app != nil && dom != app.Domain {
		warn = append(warn, fdlWarning{"APP_ON_OTHER_DOMAIN", app.Name + " lives on " + app.Domain + ", so this link on " + dom + " opens the web page."})
		app = nil
	}
	la, utm := linkAppFrom(q, "fdl_shim")
	if app != nil {
		la.AppID = app.ID
	} else {
		la = nil
	}
	in := input{Destination: ptr(q.Get("link")), Domain: &dom, UTM: utm, App: la, source: "fdl_shim"}
	if b.Name != "" {
		in.Title = ptr(clip(b.Name, 200))
	}
	switch strings.ToUpper(b.Suffix.Option) {
	case "SHORT":
		// the shortest name that is still hard to guess: Clearlook's own default
	case "CUSTOM":
		if b.Suffix.CustomSuffix == "" {
			fdlError(w, 400, "suffix.option CUSTOM needs suffix.customSuffix.")
			return
		}
		in.Slug = ptr(b.Suffix.CustomSuffix)
	default: // OPTION_UNSPECIFIED and UNGUESSABLE: 17 characters, as Firebase made them
		for i := 0; i < 5; i++ {
			if c := randomSlug(17); a.slugFree(ctx, dom, c) {
				in.Slug = &c
				break
			}
		}
	}
	l, status, pr := a.makeLink(r, p, in)
	if l == nil {
		fdlError(w, status, fmt.Sprint(pr["message"]))
		return
	}
	short := a.short(l)
	out := map[string]any{"shortLink": short, "previewLink": short + "?d=1"}
	if len(warn) > 0 {
		sort.Slice(warn, func(i, j int) bool { return warn[i].Message < warn[j].Message })
		out["warning"] = warn
	}
	if strings.HasSuffix(r.URL.Path, ":create") {
		out = map[string]any{"managedShortLink": map[string]any{"link": short, "linkName": b.Name, "creationTime": l.CreatedAt}, "previewLink": short + "?d=1", "warning": warn}
	}
	send(w, 200, out)
}

func ptr(s string) *string { return &s }

// fdlStats: GET /v1/{dynamicLink}/linkStats?durationDays=7, in Google's shape
func (a *API) fdlStats(w http.ResponseWriter, r *http.Request) {
	link := r.PathValue("link")
	if strings.HasPrefix(link, "https:/") && !strings.HasPrefix(link, "https://") {
		link = "https://" + strings.TrimPrefix(link, "https:/")
	}
	u, err := url.Parse(link)
	if err != nil || u.Host == "" {
		fdlError(w, 400, "Put the short link, URL-encoded, in the path: /v1/https%3A%2F%2Fgo.yourapp.com%2Fabc/linkStats.")
		return
	}
	dom, slug := strings.ToLower(u.Hostname()), normalise(u.Path)
	if dom == a.S.instanceHost() && strings.HasPrefix(slug, "l/") {
		dom, slug = "", strings.TrimPrefix(slug, "l/")
	}
	l, err := scanLink(a.db().QueryRowContext(r.Context(), `SELECT `+linkCols+` FROM links WHERE project_id = ? AND domain = ? AND slug = ? AND deleted_at IS NULL`, pid(r), dom, slug))
	if err != nil {
		fdlError(w, 404, link+" isn't a link in this project.")
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("durationDays"))
	if days <= 0 || days > 365 {
		days = 7
	}
	_, by := a.platformCounts(r, pid(r), l, now().AddDate(0, 0, -days))
	stats := []map[string]string{}
	keys := make([]string, 0, len(by))
	for k := range by {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		c := by[k]
		plat := map[string]string{"android": "ANDROID", "ios": "IOS"}[k]
		if plat == "" {
			plat = "DESKTOP"
		}
		for _, e := range []struct {
			name string
			n    int64
		}{{"CLICK", c.Clicks}, {"REDIRECT", c.StoreRedirects}, {"APP_INSTALL", c.Installs}, {"APP_FIRST_OPEN", c.FirstOpens}, {"APP_RE_OPEN", c.Reopens}} {
			if e.n > 0 {
				stats = append(stats, map[string]string{"platform": plat, "event": e.name, "count": strconv.FormatInt(e.n, 10)})
			}
		}
	}
	send(w, 200, map[string]any{"linkEventStats": stats})
}

// plural: "1 link waits", "3 links wait"
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}
