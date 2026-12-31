package links

// "Test my setup" (Master Plan MP-5): fetches what the phones fetch and names the exact fix.
//
//	1 the domain answers over HTTPS with a valid certificate
//	2 assetlinks.json and apple-app-site-association come back as JSON, with no redirect (a CDN
//	  or "always use www" rule in front of the domain is the usual cause), and list this app
//	3 Google's and Apple's own copies (Digital Asset Links API, Apple's CDN) list it too; Apple
//	  refreshes its copy on its own schedule, so a miss there is "wait", not "wrong"
//	4 the fingerprints real installs report (the SDK sends the signing certificate's SHA-256 with
//	  $install) are all listed: the common miss is the Play App Signing key, which differs from
//	  the upload key on the developer's machine
//	5 the iOS app has an App Store ID, or people without the app get the web page

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/safehttp"
)

type checkResult struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	State  string `json:"state"` // ok | fail | wait | tip
	Detail string `json:"detail,omitempty"`
	// Cause names what failed, for the fixes (DL-42): cert_expired, cert_name, cert, dns_gone,
	// page_missing, site_failing, unreachable, file_redirect, file_status, file_type, file_mismatch,
	// store_removed, route_missing
	Cause string `json:"cause,omitempty"`
}

// certCause tells an expired certificate from one for another name
func certCause(err error) string {
	var he x509.HostnameError
	if errors.As(err, &he) {
		return "cert_name"
	}
	var ci x509.CertificateInvalidError
	if errors.As(err, &ci) && ci.Reason == x509.Expired {
		return "cert_expired"
	}
	return "cert"
}

// these point at the real services; tests swap them
var (
	appleCDN    = "https://app-site-association.cdn-apple.com/a/v1/"
	googleLinks = "https://digitalassetlinks.googleapis.com/v1/statements:list"
)

func (s *Service) checkClient() *http.Client {
	if s.CheckClient != nil {
		return s.CheckClient
	}
	return safehttp.Client(safehttp.Options{Timeout: 8 * time.Second, MaxRedirects: -1, PublicOnly: true})
}

type fetched struct {
	status   int
	ctype    string
	location string
	body     []byte
	err      error
}

func (s *Service) fetch(ctx context.Context, u string) fetched {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("User-Agent", "Clearlook-SetupCheck/1.0 (+https://clearlook.dev)")
	res, err := s.checkClient().Do(req)
	if err != nil {
		return fetched{err: err}
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 256<<10))
	ct, _, _ := mime.ParseMediaType(res.Header.Get("Content-Type"))
	return fetched{status: res.StatusCode, ctype: ct, location: res.Header.Get("Location"), body: b}
}

// certTrouble says what is wrong with a domain's certificate, in words that name the fix
func certTrouble(host string, err error) string {
	// crypto/tls hands these back as values inside a *tls.CertificateVerificationError
	var he x509.HostnameError
	if errors.As(err, &he) && he.Certificate != nil {
		names := he.Certificate.DNSNames
		if len(names) == 0 && he.Certificate.Subject.CommonName != "" {
			names = []string{he.Certificate.Subject.CommonName}
		}
		if len(names) > 3 {
			names = append(names[:3], "…")
		}
		return "The certificate on " + host + " is for " + strings.Join(names, ", ") + ", not " + host + ". Phones refuse it. Point " + host + " straight at this server (it gets its own certificate), or add " + host + " to the certificate where it is made."
	}
	var ci x509.CertificateInvalidError
	if errors.As(err, &ci) && ci.Reason == x509.Expired {
		return "The certificate on " + host + " has expired. Phones refuse it. Renew it, or point " + host + " straight at this server, which renews its own."
	}
	var ua x509.UnknownAuthorityError
	if errors.As(err, &ua) {
		return "The certificate on " + host + " isn't from a trusted authority (often a self-signed one). Phones refuse it. Use a certificate from a public authority such as Let's Encrypt, or point " + host + " straight at this server."
	}
	return "HTTPS isn't working on " + host + " yet. If you just added the domain, its certificate can take a few minutes. Phones only trust these files over HTTPS."
}

func tlsTrouble(err error) bool {
	var ce *tls.CertificateVerificationError
	return errors.As(err, &ce) || strings.Contains(err.Error(), "certificate") || strings.Contains(err.Error(), "tls:")
}

// file checks one of the two files; ok says whether its JSON lists the app (judged by has)
func (s *Service) file(ctx context.Context, x *App, path, id, title string, has func([]byte) (bool, string)) checkResult {
	u := "https://" + x.Domain + path
	f := s.fetch(ctx, u)
	r := checkResult{ID: id, Title: title}
	switch {
	case f.err != nil && tlsTrouble(f.err):
		r.State, r.Detail, r.Cause = "fail", certTrouble(x.Domain, f.err), certCause(f.err)
	case f.err != nil:
		r.State, r.Detail, r.Cause = "fail", "We couldn't reach "+u+". Check the domain's DNS record under Domains.", "unreachable"
	case f.status >= 300 && f.status < 400:
		r.Cause = "file_redirect"
		r.State, r.Detail = "fail", fmt.Sprintf("%s answers with a redirect to %s. Phones refuse redirects here. Turn off any redirect rule for this domain (often a CDN or a \"www\" rule).", u, f.location)
	case f.status != 200:
		r.Cause = "file_status"
		r.State, r.Detail = "fail", fmt.Sprintf("%s answered %d. Make sure the domain points straight at this server.", u, f.status)
	case f.ctype != "application/json":
		r.Cause = "file_type"
		r.State, r.Detail = "fail", u+" comes back as "+firstNonEmpty(f.ctype, "no type")+", not JSON. Something in front of the domain is changing it."
	default:
		ok, why := has(f.body)
		if ok {
			r.State = "ok"
		} else {
			r.State, r.Detail, r.Cause = "fail", why, "file_mismatch"
		}
	}
	if r.State == "fail" && failTitle[id] != "" {
		r.Title = failTitle[id] // a red mark never sits next to a title that says it works
	}
	return r
}

var failTitle = map[string]string{
	"android_file": "Android can't read assetlinks.json",
	"apple_file":   "iOS can't read apple-app-site-association",
	"play_store":   "The Google Play page is gone",
	"app_store":    "The App Store page is gone",
}

func firstNonEmpty(xs ...string) string { return first(xs...) }

func assetHas(x *App) func([]byte) (bool, string) {
	return func(b []byte) (bool, string) {
		var st []struct {
			Target struct {
				Package string   `json:"package_name"`
				SHA     []string `json:"sha256_cert_fingerprints"`
			} `json:"target"`
		}
		if json.Unmarshal(b, &st) != nil {
			return false, "assetlinks.json isn't valid JSON."
		}
		for _, s := range st {
			if s.Target.Package == x.AndroidPackage {
				for _, want := range x.AndroidSHA256 {
					if !contains(s.Target.SHA, want) {
						return false, "assetlinks.json lists " + x.AndroidPackage + " but not the fingerprint " + short(want) + "."
					}
				}
				return true, ""
			}
		}
		return false, "assetlinks.json doesn't list " + x.AndroidPackage + "."
	}
}

func appleHas(x *App) func([]byte) (bool, string) {
	want := x.IOSTeamID + "." + x.IOSBundleID
	return func(b []byte) (bool, string) {
		var f struct {
			Applinks struct {
				Details []struct {
					AppIDs []string `json:"appIDs"`
					AppID  string   `json:"appID"`
				} `json:"details"`
			} `json:"applinks"`
		}
		if json.Unmarshal(b, &f) != nil {
			return false, "apple-app-site-association isn't valid JSON."
		}
		var listed []string
		for _, d := range f.Applinks.Details {
			if d.AppID == want || contains(d.AppIDs, want) {
				return true, ""
			}
			if d.AppID != "" {
				listed = append(listed, d.AppID)
			}
			listed = append(listed, d.AppIDs...)
		}
		if len(listed) > 0 {
			return false, "apple-app-site-association lists " + strings.Join(listed, ", ") + " but your app is " + want + ". If the domain points at another server, point it at this one; else fix the Team ID or bundle ID under Links › App links."
		}
		return false, "apple-app-site-association doesn't list " + want + ". Check the Team ID and bundle ID."
	}
}

func short(fp string) string {
	if len(fp) > 14 {
		return fp[:14] + "…"
	}
	return fp
}

func (a *API) testApp(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	a.db().ExecContext(ctx, `UPDATE link_apps SET tested_at = ? WHERE id = ?`, iso(now()), x.ID)
	send(w, 200, map[string]any{"checks": a.S.setupChecks(ctx, x, a.seenFingerprints(r, x)), "checked_at": iso(now()), "commands": deviceCommands(x)})
}

// seenFingerprints: signing certificates that real installs of this package reported, last 30 days
func (a *API) seenFingerprints(r *http.Request, x *App) []string {
	if a.Events == nil || x.AndroidPackage == "" {
		return nil
	}
	rows := a.q(r, `SELECT DISTINCT json_extract_string(properties, '$."$app_signing_sha256"') AS fp FROM events
		WHERE project_id = ? AND event = '$install' AND timestamp >= ? AND json_extract_string(properties, '$."$app_package"') = ? LIMIT 10`,
		uint64(x.ProjectID), now().AddDate(0, 0, -30), x.AndroidPackage)
	var out []string
	for _, row := range rows {
		if fp, ok := Fingerprint(fmt.Sprint(row["fp"])); ok {
			out = append(out, fp)
		}
	}
	return out
}

func (s *Service) setupChecks(ctx context.Context, x *App, seen []string) []checkResult {
	var out []checkResult
	if x.android() {
		f := s.file(ctx, x, "/.well-known/assetlinks.json", "android_file", "Android can read assetlinks.json", assetHas(x))
		out = append(out, f)
		if f.State == "ok" {
			out = append(out, s.googleCopy(ctx, x))
		} else {
			out = append(out, checkResult{ID: "android_google", Title: "Google sees the same file", State: "wait", Detail: "Checked once Android can read assetlinks.json. Fix that first."})
		}
		out = append(out, fingerprintsCheck(x, seen))
	}
	if x.ios() {
		f := s.file(ctx, x, "/.well-known/apple-app-site-association", "apple_file", "iOS can read apple-app-site-association", appleHas(x))
		out = append(out, f)
		if f.State == "ok" {
			out = append(out, s.appleCopy(ctx, x))
		} else {
			out = append(out, checkResult{ID: "apple_cdn", Title: "Apple has a copy", State: "wait", Detail: "Checked once iPhones can read apple-app-site-association. Fix that first."})
		}
		if x.IOSAppStoreID == "" {
			out = append(out, checkResult{ID: "app_store_id", Title: "People without the app reach the App Store", State: "tip", Detail: "Add the App Store ID. Without it, iPhone users who don't have the app go to the web page instead."})
		} else {
			// the daily check's answer for the store page, so the two never disagree
			c := s.lastCheck(ctx, x, "app_store")
			if c.State == "" {
				c = (&Health{S: s, Client: s.checkClient()}).appStore(ctx, x)
				if c.State == healthFail { // one look is not enough to call it gone
					c.State, c.Cause, c.Detail = healthWait, "store_once", "Not found in any of 8 countries' stores. The daily check looks again before calling it gone."
				}
			}
			c.ID, c.Title = "app_store_id", "People without the app reach the App Store"
			out = append(out, c)
		}
	}
	return out
}

// lastCheck: one check from the app's last daily run; empty when it hasn't run yet
func (s *Service) lastCheck(ctx context.Context, x *App, id string) checkResult {
	var js string
	s.db().QueryRowContext(ctx, `SELECT COALESCE(checks_json, '') FROM link_health_checks WHERE project_id = ? AND subject = ?`, x.ProjectID, "app:"+x.ID).Scan(&js)
	var cs []checkResult
	json.Unmarshal([]byte(js), &cs)
	for _, c := range cs {
		if c.ID == id {
			return c
		}
	}
	return checkResult{}
}

func (s *Service) googleCopy(ctx context.Context, x *App) checkResult {
	r := checkResult{ID: "android_google", Title: "Google sees the same file"}
	q := url.Values{"source.web.site": {"https://" + x.Domain}, "relation": {"delegate_permission/common.handle_all_urls"}}
	f := s.fetch(ctx, googleLinks+"?"+q.Encode())
	if f.err != nil || f.status != 200 {
		r.State, r.Detail = "wait", "Google's checker didn't answer. Try again in a minute."
		return r
	}
	var res struct {
		Statements []struct {
			Target struct {
				AndroidApp struct {
					PackageName string `json:"packageName"`
					Certificate struct {
						Fingerprint string `json:"sha256Fingerprint"`
					} `json:"certificate"`
				} `json:"androidApp"`
			} `json:"target"`
		} `json:"statements"`
	}
	json.Unmarshal(f.body, &res)
	got := map[string]bool{}
	for _, st := range res.Statements {
		if st.Target.AndroidApp.PackageName == x.AndroidPackage {
			got[strings.ToUpper(st.Target.AndroidApp.Certificate.Fingerprint)] = true
		}
	}
	for _, want := range x.AndroidSHA256 {
		if !got[want] {
			r.State, r.Detail = "wait", "Google hasn't picked up "+short(want)+" yet. Its copy refreshes within a few minutes; check again soon."
			return r
		}
	}
	r.State = "ok"
	return r
}

func (s *Service) appleCopy(ctx context.Context, x *App) checkResult {
	r := checkResult{ID: "apple_cdn", Title: "Apple has a copy"}
	f := s.fetch(ctx, appleCDN+x.Domain)
	want := x.IOSTeamID + "." + x.IOSBundleID
	switch {
	case f.err == nil && f.status == 200:
		if ok, _ := appleHas(x)(f.body); ok {
			r.State = "ok"
			return r
		}
		r.State, r.Detail = "wait", "Apple's copy doesn't list "+want+" yet. Apple refreshes it on its own, usually within a day. Until then, links may open in Safari. While testing, add applinks:"+x.Domain+"?mode=developer to the app's Associated Domains and turn on Associated Domains Development in the phone's Developer settings."
	default:
		r.State, r.Detail = "wait", "Apple hasn't fetched the file yet. It does so on its own, usually within a day. Until then, links may open in Safari. While testing, add applinks:"+x.Domain+"?mode=developer to the app's Associated Domains."
	}
	return r
}

func fingerprintsCheck(x *App, seen []string) checkResult {
	r := checkResult{ID: "android_signing", Title: "Every signing key is listed"}
	for _, fp := range seen {
		if !contains(x.AndroidSHA256, fp) {
			r.State = "fail"
			r.Detail = "Installs of " + x.AndroidPackage + " are signed with " + fp + ", which isn't listed, so those phones open links in the browser. Add it. If the app comes from Google Play, it's the App signing key in Play Console under Test and release, App integrity."
			return r
		}
	}
	if len(seen) > 0 {
		r.State = "ok"
		return r
	}
	r.State = "tip"
	r.Detail = "No installs with the Clearlook SDK yet, so we can't compare. If the app comes from Google Play, add the App signing key from Play Console (Test and release, App integrity) as well as your upload key."
	return r
}

// deviceCommands: what to run on a test phone to make it check again and say what it found
func deviceCommands(x *App) []map[string]string {
	var out []map[string]string
	if x.AndroidPackage != "" {
		out = append(out,
			map[string]string{"platform": "android", "what": "Ask the phone to check the domain again", "run": "adb shell pm verify-app-links --re-verify " + x.AndroidPackage},
			map[string]string{"platform": "android", "what": "See what the phone decided (verified means links open the app)", "run": "adb shell pm get-app-links " + x.AndroidPackage})
	}
	if x.IOSBundleID != "" {
		out = append(out,
			map[string]string{"platform": "ios", "what": "In Xcode, the app's Associated Domains while testing", "run": "applinks:" + x.Domain + "?mode=developer"},
			map[string]string{"platform": "ios", "what": "On the iPhone", "run": "Settings › Developer › Universal Links › Diagnostics, then type https://" + x.Domain + "/"})
	}
	return out
}

/* ── the live test: a link to tap on real phones; the SDK says when the app opened it ── */

const liveTag = "setup-test"

func (a *API) liveTestLink(r *http.Request, x *App) *Link {
	l, err := scanLink(a.db().QueryRowContext(r.Context(), `SELECT `+linkCols+` FROM links WHERE project_id = ? AND deleted_at IS NULL
		AND json_extract(app, '$.app_id') = ? AND tags LIKE ? ORDER BY created_at DESC LIMIT 1`, x.ProjectID, x.ID, `%"`+liveTag+`"%`))
	if err != nil {
		return nil
	}
	return l
}

// startLiveTest makes (or reuses, within a day) a test link for the app and hands back its QR code
func (a *API) startLiveTest(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	var b struct {
		DeepLink string `json:"deep_link"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 8<<10)).Decode(&b)
	dest := strings.TrimSpace(b.DeepLink)
	if dest == "" {
		// the newest real link of this app shows a screen the app knows
		a.db().QueryRowContext(r.Context(), `SELECT destination FROM links WHERE project_id = ? AND deleted_at IS NULL AND json_extract(app, '$.app_id') = ?
			AND tags NOT LIKE ? ORDER BY created_at DESC LIMIT 1`, x.ProjectID, x.ID, `%"`+liveTag+`"%`).Scan(&dest)
	}
	if dest == "" {
		send(w, 400, problem("invalid_link", "Send deep_link: a page your app opens, like https://yourapp.com/product/42.", "deep_link"))
		return
	}
	if l := a.liveTestLink(r, x); l != nil && l.Destination == dest && l.CreatedAt > iso(now().Add(-24*time.Hour)) {
		send(w, 200, a.liveOut(r, x, l))
		return
	}
	title, tags := "Test my setup", []string{liveTag}
	l, status, p := a.makeLink(r, x.ProjectID, input{Destination: &dest, Title: &title, Tags: &tags, App: &LinkApp{AppID: x.ID}, source: "test"})
	if l == nil {
		send(w, status, p)
		return
	}
	send(w, 201, a.liveOut(r, x, l))
}

func (a *API) liveTest(w http.ResponseWriter, r *http.Request) {
	x := a.ownedApp(w, r)
	if x == nil {
		return
	}
	l := a.liveTestLink(r, x)
	if l == nil {
		send(w, 404, problem("not_found", "No test link yet. Start the live test first."))
		return
	}
	send(w, 200, a.liveOut(r, x, l))
}

// liveOut: the test link, its QR code and, per platform, whether the app has opened it yet
func (a *API) liveOut(r *http.Request, x *App, l *Link) map[string]any {
	plats := []string{}
	if x.android() {
		plats = append(plats, "android")
	}
	if x.ios() {
		plats = append(plats, "ios")
	}
	opened, tapped := map[string]bool{}, map[string]bool{}
	if a.Events != nil {
		for _, row := range a.q(r, `SELECT event, `+platformExpr+` AS platform FROM events WHERE project_id = ? AND timestamp >= ? AND `+linkIDExpr+` = ?
			AND event IN ('$link_click', '$deep_link', '$install') AND NOT is_bot GROUP BY 1, 2`, uint64(x.ProjectID), parseISO(l.CreatedAt).Add(-time.Minute), l.ID) {
			p := fmt.Sprint(row["platform"])
			if row["event"] == "$link_click" {
				tapped[p] = true
			} else {
				opened[p] = true
			}
		}
	}
	status := map[string]any{}
	var yes, no []string
	names := map[string]string{"android": "Android", "ios": "iPhone"}
	for _, p := range plats {
		st := map[string]any{"opened_in_app": opened[p], "tapped": tapped[p]}
		switch {
		case opened[p]:
			yes = append(yes, names[p])
		case tapped[p]:
			st["fix"] = "The link was tapped on " + names[p] + " but went to the web or the store, not the app. Fix the failed checks above, then tap it again from another app (Notes, Messages), not by typing it in the browser."
			no = append(no, names[p])
		default:
			no = append(no, names[p])
		}
		status[p] = st
	}
	summary := "Scan the code or send the link to a phone with the app, then tap it."
	switch {
	case len(yes) > 0 && len(no) > 0:
		summary = "The test link opened in the app on " + strings.Join(yes, " and ") + ", not yet on " + strings.Join(no, " and ") + "."
	case len(yes) > 0:
		summary = "The test link opened in the app on " + strings.Join(yes, " and ") + ". All set."
	}
	short := a.short(l)
	return map[string]any{"link_id": l.ID, "short_url": short, "deep_link": l.Destination, "debug_url": short + "?d=1",
		"qr_url": fmt.Sprintf("/api/projects/%d/links/%s/qr", x.ProjectID, l.ID), "platforms": status, "summary": summary,
		// DL-25: each app and browser it was tapped from, and how often the app opened
		"matrix": a.liveMatrix(r, x, l)}
}

func parseISO(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return now().Add(-24 * time.Hour)
	}
	return t
}
