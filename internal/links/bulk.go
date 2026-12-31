package links

/* ─────────────────────────────────────────────────────────
 * BULK LINKS (Deep Links PRD DL-23)
 *   POST /api/v1/links/bulk                 with a project key
 *   POST /api/projects/{id}/links/bulk      from the dashboard
 *     JSON   {"links": [<the same fields as POST /api/v1/links>…]} or a bare list
 *     CSV    a header row, then a link a row (text/csv, or a file in a form):
 *            deep_link (or destination, url), slug, domain, title, campaign, tags
 *            (split by |), app_id, utm_source, utm_medium, utm_campaign, utm_term,
 *            utm_content, android_fallback, ios_fallback, ipad_fallback,
 *            desktop_fallback, android_min_version, ios_min_version
 *   up to 10,000 links a call. Every row is checked first, with the same rules as
 *   one link; a row that fails names its row (as a spreadsheet numbers it, the header
 *   being row 1; in JSON, its place in the list), field and fix. Nothing is
 *   made unless every row passes, or ?skip_invalid=1 makes the rows that pass.
 *   ?dry_run=1 checks without making anything. ?format=csv answers as CSV.
 *   limits   the hourly cap still holds (S7): a project with its own domain or app
 *            may make 10,000 an hour in bulk, others 100; the team's link quota
 *            counts plain links, as for one link. All are saved in one transaction.
 *   safety   each destination is checked against Google Web Risk in batches of 50
 *            after saving; a flagged one is paused, as for one link (S2)
 * ───────────────────────────────────────────────────────── */

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/quota"
)

const maxBulk = 10000

func bulkPerHour() int {
	if n, err := strconv.Atoi(os.Getenv("PLATFORM_LINK_BULK_PER_HOUR")); err == nil && n > 0 {
		return n
	}
	return maxBulk
}

type bulkRow struct {
	row int // 1-based: the CSV's line after the header, or the list's position
	in  input
	err map[string]any
}

type bulkProblem struct {
	Row     int    `json:"row"`
	Field   string `json:"field,omitempty"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// csvColumns: the CSV headers bulk reads (spaces, case and _ don't matter)
var csvColumns = map[string]bool{
	"deeplink": true, "destination": true, "url": true, "link": true, "slug": true, "domain": true, "title": true, "campaign": true, "tags": true,
	"appid": true, "utmsource": true, "utmmedium": true, "utmcampaign": true, "utmterm": true, "utmcontent": true,
	"androidfallback": true, "iosfallback": true, "ipadfallback": true, "desktopfallback": true, "androidminversion": true, "iosminversion": true,
}

// bulkRows reads the body: JSON (a list, or {"links": […]}) or CSV
func (a *API) bulkRows(ctx context.Context, r *http.Request, project int64) ([]bulkRow, map[string]any) {
	files, err := importFiles(r)
	if err != nil || len(files) != 1 || len(bytes.TrimSpace(files[0])) == 0 {
		return nil, problem("invalid_body", "Send the links as JSON, {\"links\": [{\"deep_link\": \"https://yourapp.com/p/1\"}, …]}, or as one CSV file with a header row (deep_link, slug, title, …).")
	}
	body := bytes.TrimPrefix(bytes.TrimSpace(files[0]), []byte("\xef\xbb\xbf"))
	var rows []bulkRow
	if body[0] == '[' || body[0] == '{' {
		var list []json.RawMessage
		if body[0] == '{' {
			var w struct {
				Links []json.RawMessage `json:"links"`
			}
			if json.Unmarshal(body, &w) != nil || w.Links == nil {
				return nil, problem("invalid_body", "Send {\"links\": [ … ]}: a list of links, each with the fields of POST /api/v1/links.", "links")
			}
			list = w.Links
		} else if json.Unmarshal(body, &list) != nil {
			return nil, problem("invalid_body", "The list isn't valid JSON. Each item is a link with the fields of POST /api/v1/links.")
		}
		if p := tooMany(len(list)); p != nil {
			return nil, p
		}
		for i, raw := range list {
			var b v1Input
			dec := json.NewDecoder(bytes.NewReader(raw))
			dec.DisallowUnknownFields()
			row := bulkRow{row: i + 1}
			if err := dec.Decode(&b); err != nil {
				msg := "This item isn't a link. Send an object like {\"deep_link\": \"https://yourapp.com/p/1\"}."
				if f := unknownField(err); f != "" {
					msg = f + " is not a link field. See the API reference for the fields."
				}
				row.err = problem("invalid_link", msg)
			} else {
				row.in, row.err = a.v1ToInput(ctx, project, b)
			}
			rows = append(rows, row)
		}
		return rows, nil
	}
	// CSV: the first row names the columns
	recs, p := readBulkCSV(body)
	if p != nil {
		return nil, p
	}
	if p := tooMany(len(recs)); p != nil {
		return nil, p
	}
	for _, rec := range recs {
		line, _ := strconv.Atoi(rec["#"]) // the row as the spreadsheet numbers it
		row := bulkRow{row: line}
		get := func(k string) string { return strings.TrimSpace(rec[k]) }
		opt := func(k string) *string {
			if v := get(k); v != "" {
				return &v
			}
			return nil
		}
		b := v1Input{DeepLink: opt("deeplink"), Destination: first2(opt("destination"), opt("url"), opt("link")), Domain: opt("domain"), Slug: opt("slug"),
			Title: opt("title"), Campaign: opt("campaign"), AppID: opt("appid"), IPadFallback: opt("ipadfallback"), DesktopFallback: opt("desktopfallback")}
		if t := get("tags"); t != "" {
			var tags []string
			for _, x := range strings.FieldsFunc(t, func(r rune) bool { return r == '|' || r == ';' }) {
				if x = strings.TrimSpace(x); x != "" {
					tags = append(tags, x)
				}
			}
			b.Tags = &tags
		}
		for _, k := range []string{"source", "medium", "campaign", "term", "content"} {
			if v := get("utm" + k); v != "" {
				if b.UTM == nil {
					b.UTM = map[string]string{}
				}
				b.UTM[k] = v
			}
		}
		if f, m := get("androidfallback"), get("androidminversion"); f != "" || m != "" {
			b.Android = &v1Platform{Fallback: f, MinVersion: m}
		}
		if f, m := get("iosfallback"), get("iosminversion"); f != "" || m != "" {
			b.IOS = &v1Platform{Fallback: f, MinVersion: m}
		}
		row.in, row.err = a.v1ToInput(ctx, project, b)
		rows = append(rows, row)
	}
	return rows, nil
}

func first2(ps ...*string) *string {
	for _, p := range ps {
		if p != nil {
			return p
		}
	}
	return nil
}

func tooMany(n int) map[string]any {
	if n == 0 {
		return problem("invalid_body", "There are no links in it. Add at least one row.")
	}
	if n > maxBulk {
		return problem("too_many", fmt.Sprintf("That's %d links; one call takes up to %d. Split it into %d calls.", n, maxBulk, (n+maxBulk-1)/maxBulk))
	}
	return nil
}

// readBulkCSV: the header (checked against the columns bulk knows) and the rows, blank rows left out
func readBulkCSV(b []byte) ([]map[string]string, map[string]any) {
	c := csv.NewReader(bytes.NewReader(b))
	c.FieldsPerRecord = -1
	c.LazyQuotes = true
	recs, err := c.ReadAll()
	if err != nil || len(recs) == 0 {
		return nil, problem("invalid_body", "This isn't JSON or a CSV file. Send a CSV with a header row (deep_link, slug, title, …), or JSON.")
	}
	head := make([]string, len(recs[0]))
	hasDest := false
	for i, h := range recs[0] {
		k := colKey(h)
		if k == "" {
			continue
		}
		if !csvColumns[k] {
			return nil, problem("invalid_body", fmt.Sprintf("Column %q isn't one bulk reads. Use: deep_link, slug, domain, title, campaign, tags, app_id, utm_source, utm_medium, utm_campaign, utm_term, utm_content, android_fallback, ios_fallback, ipad_fallback, desktop_fallback, android_min_version, ios_min_version.", strings.TrimSpace(h)), "columns")
		}
		head[i] = k
		hasDest = hasDest || k == "deeplink" || k == "destination" || k == "url" || k == "link"
	}
	if !hasDest {
		return nil, problem("invalid_body", "The first row must name the columns, with deep_link (or destination) for where each link goes.", "columns")
	}
	var rows []map[string]string
	for n, rec := range recs[1:] {
		row, blank := map[string]string{"#": strconv.Itoa(n + 2)}, true // the header is row 1
		for i, v := range rec {
			if i < len(head) && head[i] != "" {
				row[head[i]] = unsafeCell(strings.TrimSpace(v))
				blank = blank && strings.TrimSpace(v) == ""
			}
		}
		if !blank {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// roomForBulk: the hourly cap (S7) for n more links at once
func (a *API) roomForBulk(ctx context.Context, p int64, n int) (bool, string) {
	var own int
	a.db().QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM link_domains WHERE project_id = ? AND state = 'live' AND verify_token != 'managed')
		+ (SELECT COUNT(*) FROM link_apps WHERE project_id = ? AND deleted_at IS NULL)`, p, p).Scan(&own)
	limit := perHour()
	if own > 0 {
		limit = max(limit, bulkPerHour())
	} else if limit > 100 {
		limit = 100
	}
	var made int
	a.db().QueryRowContext(ctx, `SELECT COUNT(*) FROM links WHERE project_id = ? AND created_at > ? AND slug NOT LIKE '~%'`, p, iso(now().Add(-time.Hour))).Scan(&made)
	if made+n <= limit {
		return true, ""
	}
	left := max(0, limit-made)
	msg := fmt.Sprintf("This project may make %d links an hour and made %d in the last hour, so %d more fit now, not %d. Send %d now and the rest in an hour.", limit, made, left, n, left)
	if own == 0 {
		msg += fmt.Sprintf(" Adding your own domain or app raises the limit to %d an hour.", max(perHour(), bulkPerHour()))
	}
	return false, msg
}

// roomInQuota: the team's link quota (hosted server) for n more plain links
func (a *API) roomInQuota(ctx context.Context, p int64, n int) (bool, string) {
	if !quota.Enabled || n == 0 {
		return true, ""
	}
	var org int64
	if a.db().QueryRowContext(ctx, `SELECT organisation_id FROM projects WHERE id = ?`, p).Scan(&org) != nil {
		return true, ""
	}
	limit := quota.For(ctx, a.db(), org).Links
	var have int
	a.db().QueryRowContext(ctx, `SELECT count(*) FROM links l JOIN projects p ON p.id = l.project_id WHERE p.organisation_id = ?`, org).Scan(&have)
	if have+n <= limit {
		return true, ""
	}
	return false, fmt.Sprintf("The free server allows %d short links per team; this team has %d, so %d more fit, not %d. Links that open an app don't count: add app_id to them, or self-host for unlimited.", limit, have, max(0, limit-have), n)
}

type bulkMade struct {
	Row      int    `json:"row"`
	ID       string `json:"id,omitempty"`
	ShortURL string `json:"short_url"`
	Slug     string `json:"slug"`
	Domain   string `json:"domain"`
	Dest     string `json:"deep_link"`
}

func (a *API) bulkCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p := pid(r)
	q := r.URL.Query()
	dry, skip := q.Get("dry_run") == "1" || q.Get("dry_run") == "true", q.Get("skip_invalid") == "1" || q.Get("skip_invalid") == "true"
	rows, bad := a.bulkRows(ctx, r, p)
	if bad != nil {
		code := 400
		if bad["code"] == "too_many" {
			code = 413
		}
		send(w, code, bad)
		return
	}
	// every row is checked first, names in the same upload counted as taken
	taken := map[string]bool{}
	var ok []*prepared
	var okRows []int
	problems := []bulkProblem{}
	for _, row := range rows {
		prob := row.err
		var pl *prepared
		if prob == nil {
			pl, prob = a.prepareLink(ctx, p, row.in, taken)
		}
		if prob != nil {
			f, _ := prob["field"].(string)
			problems = append(problems, bulkProblem{Row: row.row, Field: f, Code: fmt.Sprint(prob["code"]), Message: fmt.Sprint(prob["message"])})
			continue
		}
		ok, okRows = append(ok, pl), append(okRows, row.row)
	}
	out := map[string]any{"total": len(rows), "valid": len(ok), "invalid": len(problems), "dry_run": dry, "problems": problems}
	if len(problems) > 0 && !skip {
		out["created"] = 0
		out["message"] = fmt.Sprintf("%d of %d rows have a problem, so nothing was made. Fix them and send again, or add ?skip_invalid=1 to make the %d that pass.", len(problems), len(rows), len(ok))
		send(w, 422, out)
		return
	}
	plain := 0
	for _, pl := range ok {
		if pl.app == nil {
			plain++
		}
	}
	if okRoom, msg := a.roomForBulk(ctx, p, len(ok)); !okRoom {
		send(w, 429, problem("rate_limited", msg))
		return
	}
	if okRoom, msg := a.roomInQuota(ctx, p, plain); !okRoom {
		send(w, 403, problem("quota_reached", msg))
		return
	}
	made := make([]bulkMade, 0, len(ok))
	for i, pl := range ok {
		made = append(made, bulkMade{Row: okRows[i], ShortURL: a.short(&Link{Domain: pl.domain, Slug: pl.slug}), Slug: pl.slug, Domain: first(pl.domain, a.S.instanceHost()), Dest: pl.dest})
	}
	if !dry && len(ok) > 0 {
		tx, err := a.db().BeginTx(ctx, nil)
		if err != nil {
			send(w, 503, problem("unavailable", "Couldn't save the links right now. Nothing was made; send the same file again."))
			return
		}
		uid := a.who(r)
		for i, pl := range ok {
			if err := a.insertLink(ctx, tx, p, pl, uid); err != nil {
				tx.Rollback()
				send(w, 409, problem("invalid_link", fmt.Sprintf("Row %d's name %s was just taken by another link. Nothing was made; send the file again.", okRows[i], pl.slug), "slug"))
				return
			}
			made[i].ID = pl.id
		}
		if err := tx.Commit(); err != nil {
			send(w, 503, problem("unavailable", "Couldn't save the links right now. Nothing was made; send the same file again."))
			return
		}
		for _, pl := range ok {
			a.S.forget(pl.domain, pl.slug) // a cached "not found" must not linger
		}
		go a.S.scanBatch(context.Background(), ok)
	}
	if dry {
		out["created"] = 0
		out["message"] = fmt.Sprintf("All %d checked rows pass. Send it again without dry_run to make them.", len(ok))
		if len(problems) > 0 {
			out["message"] = fmt.Sprintf("%d rows pass and %d have a problem.", len(ok), len(problems))
		}
	} else {
		out["created"] = len(ok)
	}
	out["links"] = made
	if q.Get("format") == "csv" {
		bulkCSV(w, made, problems, dry)
		return
	}
	status := 201
	if dry {
		status = 200
	}
	send(w, status, out)
}

// bulkCSV answers with a sheet: each row's short link next to its line, problems in their own column
func bulkCSV(w http.ResponseWriter, made []bulkMade, problems []bulkProblem, dry bool) {
	type line struct {
		row                                 int
		id, short, slug, domain, dest, prob string
	}
	var all []line
	for _, m := range made {
		all = append(all, line{row: m.Row, id: m.ID, short: m.ShortURL, slug: m.Slug, domain: m.Domain, dest: m.Dest})
	}
	for _, p := range problems {
		msg := p.Message
		if p.Field != "" {
			msg = p.Field + ": " + msg
		}
		all = append(all, line{row: p.Row, prob: msg})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].row < all[j].row })
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="links.csv"`)
	if dry {
		w.WriteHeader(200)
	} else {
		w.WriteHeader(201)
	}
	c := csv.NewWriter(w)
	c.Write([]string{"row", "id", "short_url", "slug", "domain", "deep_link", "problem"})
	for _, l := range all {
		c.Write([]string{strconv.Itoa(l.row), l.id, safeCell(l.short), safeCell(l.slug), l.domain, safeCell(l.dest), safeCell(l.prob)})
	}
	c.Flush()
}

// scanBatch checks new links' destinations 50 at a time (S2), as scanOne does for one
func (s *Service) scanBatch(ctx context.Context, links []*prepared) {
	byURL := map[string][]string{}
	for _, pl := range links {
		for _, u := range append([]string{pl.dest}, pl.pages()...) {
			byURL[u] = append(byURL[u], pl.id)
		}
	}
	// DL-41: each new site is checked once; links on sites not yet cleared wait
	defer func() {
		for u, ids := range byURL {
			for _, id := range ids {
				s.screenLink(ctx, id, u)
			}
		}
	}()
	if s.RiskKey == "" && !blocklistAny(byURL) {
		return
	}
	urls := make([]string, 0, len(byURL))
	for u := range byURL {
		urls = append(urls, u)
	}
	sort.Strings(urls)
	for len(urls) > 0 {
		n := min(50, len(urls))
		chunk := urls[:n]
		urls = urls[n:]
		for u, v := range s.scan(ctx, chunk) {
			for _, id := range byURL[u] {
				switch {
				case v.threat != "":
					s.markThreat(ctx, id, v.threat)
					s.blockByReputation(ctx, u, v.threat)
				case v.err != nil:
					s.db().ExecContext(ctx, `UPDATE links SET status = 'scan_pending' WHERE id = ? AND status = 'active'`, id)
				default:
					s.db().ExecContext(ctx, `UPDATE links SET scanned_at = ?, status = CASE WHEN status = 'scan_pending' THEN 'active' ELSE status END WHERE id = ?`, iso(now()), id)
				}
			}
		}
	}
}

func blocklistAny(m map[string][]string) bool {
	for u := range m {
		if blocklist.MatchString(u) {
			return true
		}
	}
	return false
}
