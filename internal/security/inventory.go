package security

// Script inventory and change alerts (PRD 31.6.7). The browser module sends one $script_inventory
// event per distinct list of scripts, frames and destinations a page uses; this reads them from
// the event store, groups pages by the owner's patterns (a "payment page" switch marks checkout),
// fetches outside scripts to hash them at most once per URL every 6 hours, and keeps approvals.
//
//	new script origin, changed hash on an approved script, a script over http:, a new connect-src
//	destination: an alert. On a payment group it pages (the project's alert places); elsewhere it
//	waits on the Security page. The first 24 hours after turning it on only learn, so switching it
//	on does not raise an alert for every script the site already has.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	learnFor      = 24 * time.Hour
	refetchEvery  = 6 * time.Hour
	maxScriptSize = 5 << 20
	allPages      = "All pages"
)

type invItem struct {
	U string `json:"u"`
	H string `json:"h"`
	I int    `json:"i"`
}

type invEvent struct {
	Path    string    `json:"$pathname"`
	Scripts []invItem `json:"scripts"`
	Frames  []string  `json:"frames"`
	Connect []string  `json:"connect"`
}

type group struct {
	Name    string `json:"name"`
	Pattern string `json:"pattern"`
	Payment bool   `json:"payment"`
	re      *regexp.Regexp
}

// glob: "/checkout/*" matches /checkout/pay; "*" matches anything, including slashes
func glob(p string) *regexp.Regexp {
	parts := strings.Split(strings.TrimSpace(p), "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	return regexp.MustCompile("^" + strings.Join(parts, ".*") + "$")
}

func (s *Service) groups(ctx context.Context, project int64) []group {
	rows, err := s.DB.QueryContext(ctx, `SELECT name, pattern, payment FROM script_groups WHERE project_id = ? ORDER BY position, id`, project)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []group
	for rows.Next() {
		var g group
		rows.Scan(&g.Name, &g.Pattern, &g.Payment)
		g.re = glob(g.Pattern)
		out = append(out, g)
	}
	return out
}

func groupFor(gs []group, path string) group {
	for _, g := range gs {
		if g.re.MatchString(path) {
			return g
		}
	}
	return group{Name: allPages}
}

func originOf(u string) string {
	x, err := url.Parse(u)
	if err != nil || x.Host == "" {
		return ""
	}
	return x.Scheme + "://" + x.Host
}

func (s *Service) now() time.Time { return time.Now().UTC() }

// inventorySettings: on, and when it was turned on (the learning window)
func (s *Service) inventorySettings(ctx context.Context, project int64) (on bool, since time.Time) {
	var o sql.NullBool
	var at sql.NullString
	s.DB.QueryRowContext(ctx, `SELECT json_extract(settings, '$.script_inventory.on') = 1, json_extract(settings, '$.script_inventory.since') FROM projects WHERE id = ?`, project).Scan(&o, &at)
	since, _ = time.Parse(time.RFC3339Nano, at.String)
	return o.Bool, since
}

// RunInventory reads new inventory events every minute and re-hashes outside scripts.
func (s *Service) RunInventory(ctx context.Context) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		s.ProcessInventory(ctx)
		s.Refetch(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// ProcessInventory reads $script_inventory events received since the last pass.
func (s *Service) ProcessInventory(ctx context.Context) {
	if s.Events == nil {
		return
	}
	var wm string
	if s.DB.QueryRowContext(ctx, `SELECT watermark FROM script_inventory_state WHERE id = 1`).Scan(&wm) != nil {
		wm = stamp(s.now().Add(-time.Hour))
		s.DB.ExecContext(ctx, `INSERT INTO script_inventory_state (id, watermark) VALUES (1, ?) ON CONFLICT (id) DO NOTHING`, wm)
	}
	from, _ := time.Parse(time.RFC3339Nano, wm)
	rows, err := s.Events.QueryContext(ctx, `SELECT project_id, received_at, CAST(properties AS VARCHAR) FROM events
		WHERE event = '$script_inventory' AND received_at > ? ORDER BY received_at LIMIT 5000`, from.UTC())
	if err != nil {
		slog.Warn("script inventory read", "err", err)
		return
	}
	type ev struct {
		project int64
		at      time.Time
		props   string
	}
	var evs []ev
	for rows.Next() {
		var e ev
		var pid uint64
		rows.Scan(&pid, &e.at, &e.props)
		e.project = int64(pid)
		evs = append(evs, e)
	}
	rows.Close()
	groups := map[int64][]group{}
	for _, e := range evs {
		on, since := s.inventorySettings(ctx, e.project)
		if on {
			if _, ok := groups[e.project]; !ok {
				groups[e.project] = s.groups(ctx, e.project)
			}
			var p invEvent
			if json.Unmarshal([]byte(e.props), &p) == nil {
				s.recordInventory(ctx, e.project, groupFor(groups[e.project], p.Path), p, e.at, e.at.Before(since.Add(learnFor)))
			}
		}
		s.DB.ExecContext(ctx, `UPDATE script_inventory_state SET watermark = ? WHERE id = 1`, stamp(e.at))
	}
}

func (s *Service) recordInventory(ctx context.Context, project int64, g group, p invEvent, at time.Time, learning bool) {
	put := func(kind, u, origin, hash string, integrity bool) {
		if u == "" {
			return
		}
		var id int64
		var pages string
		err := s.DB.QueryRowContext(ctx, `SELECT id, pages FROM scripts WHERE project_id = ? AND group_name = ? AND kind = ? AND url = ?`, project, g.Name, kind, u).Scan(&id, &pages)
		if err == nil {
			var ps []string
			json.Unmarshal([]byte(pages), &ps)
			if len(ps) < 5 && !contains(ps, p.Path) {
				ps = append(ps, p.Path)
			}
			pb, _ := json.Marshal(ps)
			s.DB.ExecContext(ctx, `UPDATE scripts SET last_seen = ?, pages = ?, integrity = ? WHERE id = ?`, stamp(at), string(pb), integrity, id)
			return
		}
		// new here: is its origin new to this group?
		var seen int
		s.DB.QueryRowContext(ctx, `SELECT count(*) FROM scripts WHERE project_id = ? AND group_name = ? AND kind = ? AND origin = ?`, project, g.Name, kind, origin).Scan(&seen)
		pb, _ := json.Marshal([]string{p.Path})
		res, err := s.DB.ExecContext(ctx, `INSERT INTO scripts (project_id, group_name, kind, url, origin, integrity, sha256, first_seen, last_seen, pages) VALUES (?, ?, ?, ?, ?, ?, nullif(?, ''), ?, ?, ?)
			ON CONFLICT (project_id, group_name, kind, url) DO NOTHING`, project, g.Name, kind, u, origin, integrity, hash, stamp(at), stamp(at), string(pb))
		if err != nil {
			return
		}
		id, _ = res.LastInsertId()
		if strings.HasPrefix(u, "http://") && kind == "script" {
			s.alert(ctx, project, g, "http_script", id, u+" loads over plain http, so anyone on the network can change it.")
		}
		if learning || seen > 0 || origin == "" {
			return
		}
		switch kind {
		case "script":
			s.alert(ctx, project, g, "new_origin", id, "A script from a new place: "+origin+" ("+u+"), first seen on "+p.Path+".")
		case "frame":
			s.alert(ctx, project, g, "new_origin", id, "A frame from a new place: "+origin+", first seen on "+p.Path+".")
		case "connect":
			s.alert(ctx, project, g, "new_connect", id, "Pages now send data to a new place: "+origin+", first seen on "+p.Path+".")
		}
	}
	for _, it := range p.Scripts {
		switch {
		case it.U != "" && !extension(it.U):
			put("script", it.U, originOf(it.U), "", it.I == 1)
		case len(it.H) == 64:
			put("inline", "inline:"+it.H, "", it.H, false)
		}
	}
	for _, f := range p.Frames {
		if !extension(f) {
			put("frame", f, originOf(f), "", false)
		}
	}
	for _, c := range p.Connect {
		if !extension(c) {
			put("connect", originOf(c+"/"), originOf(c+"/"), "", false)
		}
	}
}

var extRe = regexp.MustCompile(`^(chrome|moz|safari-web|ms-browser)-extension:`)

func extension(u string) bool { return extRe.MatchString(u) }

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

var alertTitle = map[string]string{
	"new_origin":   "A script from a new place",
	"hash_changed": "An approved script changed",
	"http_script":  "A script loads over plain http",
	"new_connect":  "Pages send data to a new place",
}

func (s *Service) alert(ctx context.Context, project int64, g group, kind string, scriptID int64, detail string) {
	var open int
	s.DB.QueryRowContext(ctx, `SELECT count(*) FROM script_alerts WHERE project_id = ? AND script_id = ? AND kind = ? AND resolved_at IS NULL`, project, scriptID, kind).Scan(&open)
	if open > 0 {
		return
	}
	res, err := s.DB.ExecContext(ctx, `INSERT INTO script_alerts (project_id, group_name, payment, kind, script_id, detail, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		project, g.Name, g.Payment, kind, scriptID, detail, stamp(s.now()))
	if err != nil {
		return
	}
	id, _ := res.LastInsertId()
	slog.Info("script alert", "project_id", project, "group", g.Name, "kind", kind, "payment", g.Payment)
	// a payment page pages someone; other groups wait on the Security page (PRD 31.6.7)
	if g.Payment && s.Notice != nil {
		s.Notice(ctx, project, fmt.Sprintf("scripts:%d", id), "warning", alertTitle[kind]+" on "+g.Name, detail+" If you did not add it, check your site for injected code now.")
	}
}

// Refetch hashes outside scripts it has not looked at for 6 hours, from the server (CORS keeps
// browsers from hashing them), and alerts when an approved script's content changes.
func (s *Service) Refetch(ctx context.Context) {
	rows, err := s.DB.QueryContext(ctx, `SELECT s.id, s.project_id, s.group_name, s.url, s.origin, coalesce(s.sha256, ''), s.approved, coalesce(s.approved_hash, ''), coalesce(o.versioned, 0)
		FROM scripts s LEFT JOIN script_origins o ON o.project_id = s.project_id AND o.origin = s.origin
		WHERE s.kind = 'script' AND coalesce(s.fetched_at, '') < ? ORDER BY s.fetched_at LIMIT 50`, stamp(s.now().Add(-refetchEvery)))
	if err != nil {
		return
	}
	type sc struct {
		id, project                 int64
		group, url, origin, sha, ah string
		approved, versioned         bool
	}
	var list []sc
	for rows.Next() {
		var x sc
		rows.Scan(&x.id, &x.project, &x.group, &x.url, &x.origin, &x.sha, &x.approved, &x.ah, &x.versioned)
		list = append(list, x)
	}
	rows.Close()
	fetched := map[string]string{} // one fetch per URL a pass, however many groups share it
	for _, x := range list {
		sum, ok := fetched[x.url]
		if !ok {
			sum = s.hashURL(ctx, x.url)
			fetched[x.url] = sum
		}
		s.DB.ExecContext(ctx, `UPDATE scripts SET fetched_at = ?, sha256 = coalesce(nullif(?, ''), sha256) WHERE id = ?`, stamp(s.now()), sum, x.id)
		if sum == "" || !x.approved || x.versioned || x.ah == "" || sum == x.ah {
			continue
		}
		var payment bool
		s.DB.QueryRowContext(ctx, `SELECT payment FROM script_groups WHERE project_id = ? AND name = ?`, x.project, x.group).Scan(&payment)
		s.alert(ctx, x.project, group{Name: x.group, Payment: payment}, "hash_changed", x.id,
			fmt.Sprintf("%s changed since it was approved (sha256 %s, was %s).", x.url, sum[:12], x.ah[:min(12, len(x.ah))]))
	}
}

func (s *Service) hashURL(ctx context.Context, u string) string {
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(c, "GET", u, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", userAgent)
	res, err := s.Checker.client(true, s.Checker.TLS).Do(req)
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return ""
	}
	h := sha256.New()
	if _, err := io.Copy(h, io.LimitReader(res.Body, maxScriptSize)); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

/* ── the screens' API ── */

func (s *Service) mountInventory(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/security/scripts"
	mux.HandleFunc("GET "+p, guard("viewer", s.scriptsList))
	mux.HandleFunc("PATCH "+p, guard("editor", s.scriptsSwitch))
	mux.HandleFunc("PUT "+p+"/groups", guard("editor", s.scriptsGroups))
	mux.HandleFunc("POST "+p+"/{sid}/approve", guard("editor", s.scriptApprove))
	mux.HandleFunc("POST "+p+"/{sid}/unapprove", guard("editor", s.scriptUnapprove))
	mux.HandleFunc("POST "+p+"/origins", guard("editor", s.scriptOrigin))
	mux.HandleFunc("POST "+p+"/alerts/{aid}/resolve", guard("editor", s.scriptResolve))
	mux.HandleFunc("GET "+p+"/export.csv", guard("viewer", s.scriptsExport))
}

type scriptRow struct {
	ID            int64    `json:"id"`
	Group         string   `json:"group"`
	Kind          string   `json:"kind"`
	URL           string   `json:"url"`
	Origin        string   `json:"origin"`
	Integrity     bool     `json:"integrity"`
	SHA256        string   `json:"sha256,omitempty"`
	FirstSeen     string   `json:"first_seen"`
	LastSeen      string   `json:"last_seen"`
	Pages         []string `json:"pages"`
	Approved      bool     `json:"approved"`
	Justification string   `json:"justification,omitempty"`
	ApprovedBy    string   `json:"approved_by,omitempty"`
	ApprovedAt    string   `json:"approved_at,omitempty"`
	Versioned     bool     `json:"versioned"`
}

func (s *Service) scripts(ctx context.Context, project int64) []scriptRow {
	rows, err := s.DB.QueryContext(ctx, `SELECT s.id, s.group_name, s.kind, s.url, s.origin, s.integrity, coalesce(s.sha256, ''), s.first_seen, s.last_seen, s.pages, s.approved,
		coalesce(s.justification, ''), coalesce(u.name, u.email, ''), coalesce(s.approved_at, ''), coalesce(o.versioned, 0)
		FROM scripts s LEFT JOIN users u ON u.id = s.approved_by LEFT JOIN script_origins o ON o.project_id = s.project_id AND o.origin = s.origin
		WHERE s.project_id = ? ORDER BY s.group_name, CASE s.kind WHEN 'script' THEN 0 WHEN 'inline' THEN 1 WHEN 'frame' THEN 2 ELSE 3 END, s.url`, project)
	if err != nil {
		return nil
	}
	defer rows.Close()
	out := []scriptRow{}
	for rows.Next() {
		var x scriptRow
		var pages string
		rows.Scan(&x.ID, &x.Group, &x.Kind, &x.URL, &x.Origin, &x.Integrity, &x.SHA256, &x.FirstSeen, &x.LastSeen, &pages, &x.Approved, &x.Justification, &x.ApprovedBy, &x.ApprovedAt, &x.Versioned)
		json.Unmarshal([]byte(pages), &x.Pages)
		out = append(out, x)
	}
	return out
}

func (s *Service) scriptsList(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	on, since := s.inventorySettings(ctx, pid(r))
	gs := s.groups(ctx, pid(r))
	if gs == nil {
		gs = []group{}
	}
	out := map[string]any{"on": on, "groups": gs, "scripts": s.scripts(ctx, pid(r))}
	if on && !since.IsZero() {
		out["since"] = stamp(since)
		if until := since.Add(learnFor); s.now().Before(until) {
			out["learning_until"] = stamp(until)
		}
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, group_name, payment, kind, coalesce(script_id, 0), detail, created_at FROM script_alerts WHERE project_id = ? AND resolved_at IS NULL ORDER BY created_at DESC LIMIT 100`, pid(r))
	alerts := []map[string]any{}
	if err == nil {
		for rows.Next() {
			var id, sid int64
			var g, kind, detail, at string
			var pay bool
			rows.Scan(&id, &g, &pay, &kind, &sid, &detail, &at)
			alerts = append(alerts, map[string]any{"id": id, "group": g, "payment": pay, "kind": kind, "title": alertTitle[kind], "script_id": sid, "detail": detail, "at": at})
		}
		rows.Close()
	}
	out["alerts"] = alerts
	send(w, 200, out)
}

func (s *Service) scriptsSwitch(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	readJSON(r, &in)
	ctx := r.Context()
	if in.On {
		on, _ := s.inventorySettings(ctx, pid(r))
		if !on { // a fresh start learns for 24 hours
			s.DB.ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.script_inventory', json_object('on', json('true'), 'since', ?)) WHERE id = ?`, stamp(s.now()), pid(r))
		}
	} else {
		s.DB.ExecContext(ctx, `UPDATE projects SET settings = json_set(settings, '$.script_inventory.on', json('false')) WHERE id = ?`, pid(r))
	}
	slog.Info("audit", "action", "script_inventory.switched", "project_id", pid(r), "on", in.On)
	s.scriptsList(w, r)
}

func (s *Service) scriptsGroups(w http.ResponseWriter, r *http.Request) {
	var in []group
	if err := readJSONStrict(r, &in); err != nil || len(in) > 50 {
		send(w, 400, map[string]string{"code": "invalid", "message": "The groups could not be read."})
		return
	}
	ctx := r.Context()
	seen := map[string]bool{}
	for _, g := range in {
		g.Name, g.Pattern = strings.TrimSpace(g.Name), strings.TrimSpace(g.Pattern)
		if g.Name == "" || g.Name == allPages || seen[g.Name] || !strings.HasPrefix(g.Pattern, "/") || len(g.Pattern) > 200 {
			send(w, 400, map[string]string{"code": "invalid_group", "message": "Each group needs its own name and a path that starts with /, like /checkout/*."})
			return
		}
		seen[g.Name] = true
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		send(w, 500, map[string]string{"code": "internal", "message": "Try again."})
		return
	}
	defer tx.Rollback()
	tx.ExecContext(ctx, `DELETE FROM script_groups WHERE project_id = ?`, pid(r))
	for i, g := range in {
		tx.ExecContext(ctx, `INSERT INTO script_groups (project_id, name, pattern, payment, position) VALUES (?, ?, ?, ?, ?)`, pid(r), strings.TrimSpace(g.Name), strings.TrimSpace(g.Pattern), g.Payment, i)
	}
	tx.Commit()
	slog.Info("audit", "action", "script_groups.changed", "project_id", pid(r), "groups", len(in))
	s.scriptsList(w, r)
}

func sid(r *http.Request, name string) int64 {
	n, _ := strconv.ParseInt(r.PathValue(name), 10, 64)
	return n
}

func (s *Service) scriptApprove(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Justification string `json:"justification"`
	}
	readJSON(r, &in)
	j := strings.TrimSpace(in.Justification)
	if len([]rune(j)) < 10 {
		send(w, 400, map[string]string{"code": "justification_needed", "message": "Say why this script is needed, in at least 10 characters."})
		return
	}
	res, _ := s.DB.ExecContext(r.Context(), `UPDATE scripts SET approved = 1, justification = ?, approved_by = ?, approved_at = ?, approved_hash = sha256 WHERE id = ? AND project_id = ?`,
		j, s.userID(r), stamp(s.now()), sid(r, "sid"), pid(r))
	if n, _ := res.RowsAffected(); n == 0 {
		send(w, 404, map[string]string{"code": "not_found", "message": "That script is not in this project."})
		return
	}
	slog.Info("audit", "action", "script.approved", "project_id", pid(r), "script_id", sid(r, "sid"), "user_id", s.userID(r))
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) scriptUnapprove(w http.ResponseWriter, r *http.Request) {
	s.DB.ExecContext(r.Context(), `UPDATE scripts SET approved = 0, justification = NULL, approved_by = NULL, approved_at = NULL, approved_hash = NULL WHERE id = ? AND project_id = ?`, sid(r, "sid"), pid(r))
	slog.Info("audit", "action", "script.unapproved", "project_id", pid(r), "script_id", sid(r, "sid"), "user_id", s.userID(r))
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) scriptOrigin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Origin    string `json:"origin"`
		Versioned bool   `json:"versioned"`
	}
	readJSON(r, &in)
	o := originOf(strings.TrimSpace(in.Origin) + "/")
	if o == "" {
		send(w, 400, map[string]string{"code": "invalid", "message": "Give the script's origin, like https://cdn.example.com."})
		return
	}
	s.DB.ExecContext(r.Context(), `INSERT INTO script_origins (project_id, origin, versioned) VALUES (?, ?, ?) ON CONFLICT (project_id, origin) DO UPDATE SET versioned = excluded.versioned`, pid(r), o, in.Versioned)
	send(w, 200, map[string]bool{"ok": true})
}

func (s *Service) scriptResolve(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Resolution string `json:"resolution"`
	}
	readJSON(r, &in)
	res := strings.TrimSpace(in.Resolution)
	if res == "" {
		res = "Expected"
	}
	out, _ := s.DB.ExecContext(r.Context(), `UPDATE script_alerts SET resolved_at = ?, resolved_by = ?, resolution = ? WHERE id = ? AND project_id = ? AND resolved_at IS NULL`,
		stamp(s.now()), s.userID(r), res, sid(r, "aid"), pid(r))
	if n, _ := out.RowsAffected(); n == 0 {
		send(w, 404, map[string]string{"code": "not_found", "message": "That alert is not open in this project."})
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// scriptsExport: the evidence for an assessor (PCI DSS 6.4.3 and 11.6.1), every script on every
// group with its approval, and every change alert with how it was resolved
func (s *Service) scriptsExport(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="script-inventory-%d.csv"`, pid(r)))
	cw := csv.NewWriter(w)
	cw.Write([]string{"# This supports, and does not replace, a QSA's assessment."})
	cw.Write([]string{"record", "group", "payment page", "kind", "url or origin", "sri", "sha256", "first seen", "last seen", "approved", "justification", "approved by", "approved at"})
	pay := map[string]bool{}
	for _, g := range s.groups(ctx, pid(r)) {
		pay[g.Name] = g.Payment
	}
	for _, x := range s.scripts(ctx, pid(r)) {
		cw.Write([]string{"script", x.Group, yes(pay[x.Group]), x.Kind, x.URL, yes(x.Integrity), x.SHA256, x.FirstSeen, x.LastSeen, yes(x.Approved), x.Justification, x.ApprovedBy, x.ApprovedAt})
	}
	cw.Write([]string{})
	cw.Write([]string{"record", "group", "payment page", "alert", "detail", "raised", "resolved", "resolution", "resolved by"})
	rows, err := s.DB.QueryContext(ctx, `SELECT a.group_name, a.payment, a.kind, a.detail, a.created_at, coalesce(a.resolved_at, ''), coalesce(a.resolution, ''), coalesce(u.name, u.email, '')
		FROM script_alerts a LEFT JOIN users u ON u.id = a.resolved_by WHERE a.project_id = ? ORDER BY a.created_at`, pid(r))
	if err == nil {
		for rows.Next() {
			var g, kind, detail, at, res, resolution, by string
			var p bool
			rows.Scan(&g, &p, &kind, &detail, &at, &res, &resolution, &by)
			cw.Write([]string{"alert", g, yes(p), alertTitle[kind], detail, at, res, resolution, by})
		}
		rows.Close()
	}
	cw.Flush()
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}

func readJSONStrict(r *http.Request, v any) error {
	return json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(v)
}

func (s *Service) userID(r *http.Request) int64 {
	if s.UserID != nil {
		return s.UserID(r)
	}
	return 0
}
