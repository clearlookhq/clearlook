package links

/* ─────────────────────────────────────────────────────────
 * LINK HEALTH (Deep Links PRD DL-26)
 *
 * Once a day Clearlook fetches what a tap depends on and says so before customers notice:
 *
 *   per app    apple-app-site-association and assetlinks.json (fetched the way phones do, with the
 *              certificate checked), the Google Play page and the App Store page
 *   per link   the destination and each fallback page
 *
 * A failure is checked again a couple of minutes later, so a blip is not an alert. What still
 * fails goes to the notify hub, which sends it to the project's Places (email, Slack, phones…):
 * one alert per app, one for all the project's broken links. Both close on their own when a later
 * check passes. Each link that newly fails also fires the link.health_failed webhook.
 * Every failed check names the fix (P7).
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/notify"
	"github.com/clearlookhq/clearlook/internal/safehttp"
)

type Health struct {
	S *Service
	// Emit hands alerts to the notify hub (which owns Places, repeats and quiet hours); nil = no alerts
	Emit func(context.Context, notify.Signal)
	// Client fetches store pages and destinations, following redirects; nil = the guarded client
	Client *http.Client
	// Confirm is how long to wait before checking a failure again (default 2 minutes)
	Confirm time.Duration
	// Every is the time between runs (default a day); First is the wait after start (default 10 minutes)
	Every, First time.Duration
	// PerProject caps the links checked per project per run (default 2,000, newest first)
	PerProject int
}

const (
	healthOK   = "ok"
	healthFail = "fail"
	healthWait = "wait" // we couldn't tell this time; never an alert
)

func (h *Health) client() *http.Client {
	if h.Client != nil {
		return h.Client
	}
	return safehttp.Client(safehttp.Options{Timeout: 10 * time.Second, MaxRedirects: 5, PublicOnly: true})
}

// Run checks every project once a day until ctx ends.
func (h *Health) Run(ctx context.Context) {
	first, every := h.First, h.Every
	if first == 0 {
		first = 10 * time.Minute
	}
	if every == 0 {
		every = 24 * time.Hour
	}
	t := time.NewTimer(first)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		h.RunOnce(ctx)
		t.Reset(every)
	}
}

// RunOnce checks every project that has an app or a live link.
func (h *Health) RunOnce(ctx context.Context) {
	rows, err := h.S.db().QueryContext(ctx, `SELECT project_id FROM link_apps WHERE deleted_at IS NULL
		UNION SELECT DISTINCT project_id FROM links WHERE deleted_at IS NULL AND status = 'active'`)
	if err != nil {
		slog.Error("links: health check could not list projects", "err", err)
		return
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		if ctx.Err() != nil {
			return
		}
		h.Project(ctx, id, true)
	}
}

// subject is one thing with its own answer: an app or a link.
type subject struct {
	key    string // app:<id> | link:<id>
	app    *App
	link   *Link
	checks []checkResult
}

func (x *subject) state() string {
	st := healthOK
	for _, c := range x.checks {
		if c.State == healthFail {
			return healthFail
		}
		if c.State == healthWait {
			st = healthWait
		}
	}
	return st
}

// Project checks one project's apps and links, keeps the answers and alerts on what is broken.
// confirm waits and checks failures again first (the daily run); a person's "Check now" doesn't.
func (h *Health) Project(ctx context.Context, project int64, confirm bool) []*subject {
	var subs []*subject
	for _, x := range h.S.appsNow().all() {
		if x.ProjectID == project {
			subs = append(subs, &subject{key: "app:" + x.ID, app: x})
		}
	}
	per := h.PerProject
	if per <= 0 {
		per = 2000
	}
	rows, err := h.S.db().QueryContext(ctx, `SELECT `+linkCols+` FROM links WHERE project_id = ? AND deleted_at IS NULL AND status = 'active'
		AND tags NOT LIKE ? ORDER BY created_at DESC LIMIT ?`, project, `%"`+liveTag+`"%`, per)
	if err == nil {
		for rows.Next() {
			if l, err := scanLink(rows); err == nil {
				subs = append(subs, &subject{key: "link:" + l.ID, link: l})
			}
		}
		rows.Close()
	}
	h.check(ctx, subs, confirm)
	h.keep(ctx, project, subs, true)
	return subs
}

// Link checks one link now, with its app.
func (h *Health) Link(ctx context.Context, l *Link) []*subject {
	subs := []*subject{{key: "link:" + l.ID, link: l}}
	if l.App != nil {
		if x := h.S.appsNow().get(l.App.AppID); x != nil {
			subs = append(subs, &subject{key: "app:" + x.ID, app: x})
		}
	}
	h.check(ctx, subs, false)
	h.keep(ctx, l.ProjectID, subs, false)
	return subs
}

// App checks one app now.
func (h *Health) App(ctx context.Context, x *App) *subject {
	sub := &subject{key: "app:" + x.ID, app: x}
	h.check(ctx, []*subject{sub}, false)
	h.keep(ctx, x.ProjectID, []*subject{sub}, false)
	return sub
}

func (h *Health) check(ctx context.Context, subs []*subject, confirm bool) {
	pages := map[string]checkResult{} // each address once per run
	for _, x := range subs {
		h.checkOne(ctx, x, pages)
	}
	if !confirm {
		return
	}
	var again []*subject
	for _, x := range subs {
		if x.state() == healthFail {
			again = append(again, x)
		}
	}
	if len(again) == 0 {
		return
	}
	wait := h.Confirm
	if wait == 0 {
		wait = 2 * time.Minute
	}
	select {
	case <-ctx.Done():
		return
	case <-time.After(wait):
	}
	pages = map[string]checkResult{}
	for _, x := range again {
		h.checkOne(ctx, x, pages)
	}
}

func (h *Health) checkOne(ctx context.Context, x *subject, pages map[string]checkResult) {
	x.checks = nil
	if x.app != nil {
		x.checks = h.appChecks(ctx, x.app)
		return
	}
	l := x.link
	page := func(id, title, u string) {
		if u == "" {
			return
		}
		c, ok := pages[u]
		if !ok {
			c = h.page(ctx, u)
			pages[u] = c
		}
		c.ID, c.Title = id, title
		x.checks = append(x.checks, c)
	}
	page("destination", "The destination opens", l.Destination)
	// DL-42: a screen removed from the app since the link was made
	if a := l.App; a != nil && a.Source != "fdl_shim" {
		if app := h.S.appsNow().get(a.AppID); app != nil {
			if err := h.S.checkRoute(ctx, app, l.Destination); err != nil {
				x.checks = append(x.checks, checkResult{ID: "route", Title: "The app still has the screen", State: healthFail, Cause: "route_missing", Detail: err.Error()})
			}
		}
	}
	if a := l.App; a != nil {
		page("android_fallback", "The Android fallback page opens", a.Android.Fallback)
		page("ios_fallback", "The iPhone fallback page opens", a.IOS.Fallback)
		page("ipad_fallback", "The iPad page opens", a.IPadFallback)
		page("desktop_fallback", "The computer page opens", a.DesktopFallback)
	}
}

func (h *Health) appChecks(ctx context.Context, x *App) []checkResult {
	var out []checkResult
	if x.android() {
		out = append(out, h.S.file(ctx, x, "/.well-known/assetlinks.json", "android_file", "Android can read assetlinks.json", assetHas(x)))
	}
	if x.ios() {
		out = append(out, h.S.file(ctx, x, "/.well-known/apple-app-site-association", "apple_file", "iOS can read apple-app-site-association", appleHas(x)))
	}
	for i := range out {
		// an address inside a private network (a self-hosted test server) can't be checked from here
		if out[i].State == healthFail && strings.HasPrefix(out[i].Detail, "We couldn't reach") && h.private(ctx, x.Domain) {
			out[i].State, out[i].Detail = healthWait, x.Domain+" is inside a private network, so the daily check can't reach it."
		}
	}
	if x.AndroidPackage != "" {
		out = append(out, h.playStore(ctx, x))
	}
	if x.IOSAppStoreID != "" {
		out = append(out, h.appStore(ctx, x))
	}
	return out
}

// storeCountries: many apps are listed only in some countries, so a store page missing in one
// country proves nothing. An app is "not found" only when every one of these stores says so.
var storeCountries = []string{"us", "gb", "de", "in", "br", "jp", "ng", "au"}

func (h *Health) appStore(ctx context.Context, x *App) checkResult {
	var us []string
	for _, cc := range storeCountries {
		us = append(us, "https://apps.apple.com/"+cc+"/app/id"+x.IOSAppStoreID)
	}
	return h.store(ctx, "app_store", "The App Store page is up", us,
		"The App Store has no app with ID "+x.IOSAppStoreID+" in any of 8 countries' stores, two checks in a row. iPhone users without the app land on an error page. If the app was removed, or the ID is wrong, fix the App Store ID under Links › App links.")
}

func (h *Health) playStore(ctx context.Context, x *App) checkResult {
	var us []string
	for _, cc := range storeCountries {
		us = append(us, playURL(x.AndroidPackage, "")+"&gl="+strings.ToUpper(cc))
	}
	return h.store(ctx, "play_store", "The Google Play page is up", us,
		"Google Play has no app "+x.AndroidPackage+" in any of 8 countries, two checks in a row. Android users without the app land on an error page. If the app was removed or renamed, fix the package under Links › App links, or give the links an Android fallback page.")
}

func (h *Health) private(ctx context.Context, host string) bool {
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil || len(ips) == 0 {
		return strings.HasSuffix(host, ".localhost") || host == "localhost"
	}
	for _, ip := range ips {
		if !(ip.IP.IsLoopback() || ip.IP.IsPrivate() || ip.IP.IsLinkLocalUnicast()) {
			return false
		}
	}
	return true
}

func (h *Health) get(ctx context.Context, u string) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("User-Agent", "Clearlook-LinkHealth/1.0 (+https://clearlook.dev)")
	req.Header.Set("Accept", "text/html,*/*;q=0.8")
	res, err := h.client().Do(req)
	if err != nil {
		return 0, err
	}
	io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	res.Body.Close()
	return res.StatusCode, nil
}

// store: a store page that answers 404 or 410 means the app is gone from the store
// store: up when any country's store page answers; missing only when every one says not found
func (h *Health) store(ctx context.Context, id, title string, us []string, gone string) checkResult {
	c := checkResult{ID: id, Title: title}
	codes := make([]int, len(us))
	var wg sync.WaitGroup
	for i, u := range us {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if code, err := h.get(ctx, u); err == nil {
				codes[i] = code
			}
		}()
	}
	wg.Wait()
	missing := 0
	for _, code := range codes {
		switch {
		case code > 0 && code < 400:
			c.State = healthOK
			return c
		case code == 404 || code == 410:
			missing++
		}
	}
	if missing == len(us) {
		c.State, c.Detail, c.Cause, c.Title = healthFail, gone, "store_removed", failTitle[id]
		return c
	}
	c.State, c.Detail = healthWait, "The store didn't answer this time. We'll look again tomorrow."
	return c
}

// storeOnce: a store page reported missing for the first time is only noted. It counts as
// gone, with alerts and a fix, when the check before it found it missing too.
func (h *Health) storeOnce(ctx context.Context, project int64, subs []*subject) {
	for _, x := range subs {
		if x.app == nil {
			continue
		}
		var prev string
		h.S.db().QueryRowContext(ctx, `SELECT COALESCE(checks_json, '') FROM link_health_checks WHERE project_id = ? AND subject = ?`, project, x.key).Scan(&prev)
		var before []checkResult
		json.Unmarshal([]byte(prev), &before)
		seen := map[string]bool{}
		for _, b := range before {
			if b.Cause == "store_removed" || b.Cause == "store_once" {
				seen[b.ID] = true
			}
		}
		for i, c := range x.checks {
			if c.Cause == "store_removed" && !seen[c.ID] {
				x.checks[i].State, x.checks[i].Cause = healthWait, "store_once"
				x.checks[i].Detail = "Not found in any of 8 countries' stores this time. We'll check again tomorrow before calling it gone."
			}
		}
	}
}

// page: a destination or fallback a person lands on
func (h *Health) page(ctx context.Context, u string) checkResult {
	p, err := url.Parse(u)
	if err != nil || (p.Scheme != "http" && p.Scheme != "https") {
		return checkResult{State: healthOK} // an app scheme or an intent: phones handle it
	}
	code, err := h.get(ctx, u)
	var dns *net.DNSError
	switch {
	case err != nil && errors.As(err, &dns) && dns.IsNotFound:
		return checkResult{State: healthFail, Cause: "dns_gone", Detail: p.Host + " doesn't exist any more (its name doesn't resolve), so a tap ends on an error. Point the link at a live page, or renew the domain."}
	case err != nil && errors.Is(err, safehttp.ErrBlocked):
		return checkResult{State: healthWait, Detail: p.Host + " is inside a private network, so the daily check can't reach it."}
	case err != nil && tlsTrouble(err):
		return checkResult{State: healthFail, Cause: certCause(err), Detail: certTrouble(p.Host, err)}
	case err != nil:
		return checkResult{State: healthWait, Detail: u + " didn't answer this time. We'll look again tomorrow."}
	case code == 404 || code == 410:
		return checkResult{State: healthFail, Cause: "page_missing", Detail: fmt.Sprintf("%s answers %d, page not found. Change where the link goes, or put the page back.", u, code)}
	case code >= 500 && code != 503:
		return checkResult{State: healthFail, Cause: "site_failing", Detail: fmt.Sprintf("%s answers %d: the site is failing. Fix the site, or point the link somewhere else until it's back.", u, code)}
	case code == 503 || code == 429:
		return checkResult{State: healthWait, Detail: fmt.Sprintf("%s was busy (%d) this time. We'll look again tomorrow.", u, code)}
	}
	// 2xx and 3xx, and 401/403 (a sign-in page or a site that turns robots away) still reach a person
	return checkResult{State: healthOK}
}

/* ── keeping answers and alerting ── */

func worst(cs []checkResult, ids ...string) any {
	st := ""
	for _, c := range cs {
		for _, id := range ids {
			if c.ID != id {
				continue
			}
			switch {
			case c.State == healthFail:
				st = healthFail
			case c.State == healthWait && st != healthFail:
				st = healthWait
			case st == "":
				st = healthOK
			}
		}
	}
	if st == "" {
		return nil
	}
	return st
}

// keep saves each answer, alerts on what newly fails or still fails, and closes what is fixed.
// whole says subs are the project's whole set, so links not seen any more are forgotten.
func (h *Health) keep(ctx context.Context, project int64, subs []*subject, whole bool) {
	db := h.S.db()
	at := iso(now())
	h.storeOnce(ctx, project, subs)
	h.heal(ctx, project, subs) // DL-42: the cause and a fix for each failure, before anyone is told
	for _, x := range subs {
		st := x.state()
		var was, since string
		db.QueryRowContext(ctx, `SELECT state, COALESCE(failing_since, '') FROM link_health_checks WHERE project_id = ? AND subject = ?`, project, x.key).Scan(&was, &since)
		if st == healthWait && was != "" {
			// couldn't tell: keep the last real answer, only note we looked (and a first "missing" store page)
			once := false
			for _, c := range x.checks {
				once = once || c.Cause == "store_once"
			}
			if once {
				b, _ := json.Marshal(x.checks)
				db.ExecContext(ctx, `UPDATE link_health_checks SET checked_at = ?, checks_json = ? WHERE project_id = ? AND subject = ?`, at, string(b), project, x.key)
			} else {
				db.ExecContext(ctx, `UPDATE link_health_checks SET checked_at = ? WHERE project_id = ? AND subject = ?`, at, project, x.key)
			}
			continue
		}
		if st == healthFail && since == "" {
			since = at
		}
		if st != healthFail {
			since = ""
		}
		b, _ := json.Marshal(x.checks)
		db.ExecContext(ctx, `INSERT INTO link_health_checks (project_id, subject, checked_at, state, destination_status, store_status, aasa_status, assetlinks_status, checks_json, failing_since)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, NULLIF(?, ''))
			ON CONFLICT (project_id, subject) DO UPDATE SET checked_at = excluded.checked_at, state = excluded.state, destination_status = excluded.destination_status,
			store_status = excluded.store_status, aasa_status = excluded.aasa_status, assetlinks_status = excluded.assetlinks_status, checks_json = excluded.checks_json,
			failing_since = excluded.failing_since`,
			project, x.key, at, st, worst(x.checks, "destination", "android_fallback", "ios_fallback", "ipad_fallback", "desktop_fallback"),
			worst(x.checks, "play_store", "app_store"), worst(x.checks, "apple_file"), worst(x.checks, "android_file"), string(b), since)
		if st == healthFail && was != healthFail {
			h.webhook(ctx, project, x)
		}
		if x.app != nil {
			h.appAlert(ctx, x)
		}
	}
	if whole {
		keys := []any{project}
		marks := []string{}
		for _, x := range subs {
			if x.link != nil {
				keys = append(keys, x.key)
				marks = append(marks, "?")
			}
		}
		q := `DELETE FROM link_health_checks WHERE project_id = ? AND subject LIKE 'link:%'`
		if len(marks) > 0 {
			q += ` AND subject NOT IN (` + strings.Join(marks, ",") + `)`
		}
		db.ExecContext(ctx, q, keys...)
	}
	h.linksAlert(ctx, project)
}

func failed(cs []checkResult) map[string]string {
	m := map[string]string{}
	for _, c := range cs {
		if c.State == healthFail {
			m[c.ID] = c.Detail
		}
	}
	return m
}

// webhook: link.health_failed for the link, or for each live link of a broken app
func (h *Health) webhook(ctx context.Context, project int64, x *subject) {
	checks := failed(x.checks)
	if x.link != nil {
		h.S.HealthFailed(ctx, project, x.link, checks)
		return
	}
	rows, err := h.S.db().QueryContext(ctx, `SELECT `+linkCols+` FROM links WHERE project_id = ? AND deleted_at IS NULL AND status = 'active'
		AND json_extract(app, '$.app_id') = ? ORDER BY created_at DESC LIMIT 500`, project, x.app.ID)
	if err != nil {
		return
	}
	var ls []*Link
	for rows.Next() {
		if l, err := scanLink(rows); err == nil {
			ls = append(ls, l)
		}
	}
	rows.Close()
	for _, l := range ls {
		h.S.HealthFailed(ctx, project, l, checks)
	}
}

func (h *Health) emit(ctx context.Context, s notify.Signal) {
	if h.Emit != nil {
		h.Emit(ctx, s)
	}
}

// appAlert: one alert per app, critical (every link of the app is affected)
func (h *Health) appAlert(ctx context.Context, x *subject) {
	key := "links.health.app:" + x.app.ID
	f := failed(x.checks)
	if len(f) == 0 {
		if x.state() == healthOK {
			h.emit(ctx, notify.Signal{ProjectID: x.app.ProjectID, Source: "links", SourceRef: x.app.ID, DedupKey: key, Firing: false, Summary: "Every check passes again."})
		}
		return
	}
	var lines []string
	var titles []string
	for _, c := range x.checks {
		if c.State == healthFail {
			lines = append(lines, c.Detail)
			titles = append(titles, healthNames[c.ID])
		}
	}
	h.emit(ctx, notify.Signal{ProjectID: x.app.ProjectID, Source: "links", SourceRef: x.app.ID, DedupKey: key, Severity: "critical", Firing: true,
		Title:   x.app.Name + " links: " + joinAnd(titles) + map[bool]string{true: " is broken", false: " are broken"}[len(titles) == 1],
		Summary: strings.Join(lines, " ") + " A fix waits under Links › App links › Fixes.",
		Link:    fmt.Sprintf("/p/%d/links?tab=apps&view=fixes", x.app.ProjectID)})
}

var healthNames = map[string]string{
	"android_file": "assetlinks.json", "apple_file": "apple-app-site-association", "play_store": "the Google Play page", "app_store": "the App Store page",
	"destination": "destination", "route": "screen", "android_fallback": "Android fallback", "ios_fallback": "iPhone fallback", "ipad_fallback": "iPad page", "desktop_fallback": "computer page",
}

func joinAnd(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

// linksAlert: one alert for all of a project's broken links, built from the kept answers
func (h *Health) linksAlert(ctx context.Context, project int64) {
	key := fmt.Sprintf("links.health.links:%d", project)
	rows, err := h.S.db().QueryContext(ctx, `SELECT h.checks_json, l.domain, l.slug FROM link_health_checks h JOIN links l ON l.id = substr(h.subject, 6)
		WHERE h.project_id = ? AND h.subject LIKE 'link:%' AND h.state = 'fail' AND l.deleted_at IS NULL AND l.status = 'active' ORDER BY h.failing_since, l.slug`, project)
	if err != nil {
		return
	}
	type bad struct{ name, why string }
	var all []bad
	for rows.Next() {
		var cj, domain, slug string
		if rows.Scan(&cj, &domain, &slug) != nil {
			continue
		}
		var cs []checkResult
		json.Unmarshal([]byte(cj), &cs)
		why := ""
		for _, c := range cs {
			if c.State == healthFail {
				why = c.Detail
				break
			}
		}
		name := slug
		if domain != "" {
			name = domain + "/" + slug
		}
		all = append(all, bad{name, why})
	}
	rows.Close()
	if len(all) == 0 {
		h.emit(ctx, notify.Signal{ProjectID: project, Source: "links", DedupKey: key, Firing: false, Summary: "Every link reaches its page again."})
		return
	}
	var b strings.Builder
	for i, x := range all {
		if i == 5 {
			fmt.Fprintf(&b, "And %d more.", len(all)-5)
			break
		}
		fmt.Fprintf(&b, "%s: %s ", x.name, x.why)
	}
	title := all[0].name + " leads to a broken page"
	if len(all) > 1 {
		title = fmt.Sprintf("%d links lead to broken pages", len(all))
	}
	h.emit(ctx, notify.Signal{ProjectID: project, Source: "links", DedupKey: key, Severity: "warning", Firing: true,
		Title: title, Summary: strings.TrimSpace(b.String()) + " A fix waits under Links › App links › Fixes.", Link: fmt.Sprintf("/p/%d/links?tab=apps&view=fixes", project)})
}

/* ── reading the answers (GET …/links/{lid}/health, …/link-apps/{aid}/health) ── */

type healthOut struct {
	State        string        `json:"state"` // ok | fail | wait | unchecked
	CheckedAt    string        `json:"checked_at,omitempty"`
	FailingSince string        `json:"failing_since,omitempty"`
	Checks       []checkResult `json:"checks"`
}

func (h *Health) read(ctx context.Context, project int64, key string) healthOut {
	o := healthOut{State: "unchecked", Checks: []checkResult{}}
	var cj string
	var since *string
	if h.S.db().QueryRowContext(ctx, `SELECT state, checked_at, checks_json, failing_since FROM link_health_checks WHERE project_id = ? AND subject = ?`,
		project, key).Scan(&o.State, &o.CheckedAt, &cj, &since) != nil {
		return o
	}
	json.Unmarshal([]byte(cj), &o.Checks)
	if since != nil {
		o.FailingSince = *since
	}
	return o
}

func (h *Health) linkOut(ctx context.Context, l *Link) map[string]any {
	link := h.read(ctx, l.ProjectID, "link:"+l.ID)
	out := map[string]any{"link_id": l.ID, "state": link.State, "checked_at": link.CheckedAt, "failing_since": link.FailingSince, "checks": link.Checks}
	if l.App != nil {
		if x := h.S.appsNow().get(l.App.AppID); x != nil {
			app := h.read(ctx, l.ProjectID, "app:"+x.ID)
			out["app"] = map[string]any{"id": x.ID, "name": x.Name, "state": app.State, "checked_at": app.CheckedAt, "failing_since": app.FailingSince, "checks": app.Checks}
			if app.State == healthFail || (app.State == healthWait && link.State == healthOK) {
				out["state"] = app.State
			}
		}
	}
	return out
}

func (a *API) health() *Health {
	if a.Health != nil {
		return a.Health
	}
	return &Health{S: a.S}
}

func (a *API) linkHealth(w http.ResponseWriter, r *http.Request) {
	if l := a.owned(w, r); l != nil {
		send(w, 200, a.health().linkOut(r.Context(), l))
	}
}

func (a *API) checkLinkHealth(w http.ResponseWriter, r *http.Request) {
	l := a.owned(w, r)
	if l == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	a.health().Link(ctx, l)
	send(w, 200, a.health().linkOut(r.Context(), l))
}

func (a *API) appHealth(w http.ResponseWriter, r *http.Request) {
	if x := a.ownedApp(w, r); x != nil {
		send(w, 200, a.health().read(r.Context(), x.ProjectID, "app:"+x.ID))
	}
}

func (a *API) checkAppHealth(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	a.health().App(ctx, x)
	send(w, 200, a.health().read(r.Context(), x.ProjectID, "app:"+x.ID))
}
