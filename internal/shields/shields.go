// Package shields leaves out traffic a project does not want counted (PRD 9.3 Screen G, 9.9
// layer 5, WA-14): its own office, a country, a staging path, a preview hostname.
//
//	rules     one list per rule: IPs and CIDR ranges (up to 10,000 lines, pasted or a file),
//	          country codes, page paths, hostnames; paths and hostnames take * as a wildcard.
//	          "team" needs no list: it leaves out the addresses the project's own team signed in
//	          from in the last 30 days, so their own visits never count as growth
//	arrival   capture asks Match before storing; a match is not stored and does not count
//	          toward the monthly limit, only toward the rule's daily tally
//	tally     kept in memory and added to shield_hits every 30 seconds, kept 90 days
//	cache     each project's rules are read at most every 15 seconds; a change here clears it
package shields

import (
	"context"
	"database/sql"
	"encoding/json"
	"github.com/clearlookhq/clearlook/internal/clientip"
	"log/slog"
	"net/http"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

const maxItems = 10000

var kinds = map[string]bool{"ip": true, "country": true, "path": true, "host": true, "team": true}

type Service struct {
	DB  *sql.DB
	Now func() time.Time
	// UserID says who is making a change
	UserID func(*http.Request) int64

	mu    sync.Mutex
	cache map[int64]*cached
	hits  map[int64]int64 // rule id → hits not yet written
}

type cached struct {
	at   time.Time
	sets []*set
}

type set struct {
	id       int64
	kind     string
	prefixes []netip.Prefix
	exact    map[string]bool
	globs    []*regexp.Regexp
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

// Hit is what arrives: who sent it and where it landed
type Hit struct{ IP, Country, Path, Host string }

// Match returns the first rule that leaves this hit out, or 0. It never fails closed: if the
// rules cannot be read the hit is counted as usual.
func (s *Service) Match(ctx context.Context, project int64, h Hit) int64 {
	if s == nil || s.DB == nil {
		return 0
	}
	sets := s.rules(ctx, project)
	if len(sets) == 0 {
		return 0
	}
	addr, _ := netip.ParseAddr(strings.TrimSpace(h.IP))
	addr = addr.Unmap()
	country := strings.ToUpper(h.Country)
	host := strings.ToLower(strings.TrimPrefix(h.Host, "www."))
	for _, st := range sets {
		hit := false
		switch st.kind {
		case "ip", "team":
			if addr.IsValid() {
				for _, p := range st.prefixes {
					if p.Contains(addr) {
						hit = true
						break
					}
				}
			}
		case "country":
			hit = country != "" && st.exact[country]
		case "path":
			hit = h.Path != "" && (st.exact[h.Path] || anyGlob(st.globs, h.Path))
		case "host":
			hit = host != "" && (st.exact[host] || anyGlob(st.globs, host))
		}
		if hit {
			s.mu.Lock()
			if s.hits == nil {
				s.hits = map[int64]int64{}
			}
			s.hits[st.id]++
			s.mu.Unlock()
			return st.id
		}
	}
	return 0
}

func anyGlob(gs []*regexp.Regexp, v string) bool {
	for _, g := range gs {
		if g.MatchString(v) {
			return true
		}
	}
	return false
}

func (s *Service) rules(ctx context.Context, project int64) []*set {
	s.mu.Lock()
	c := s.cache[project]
	s.mu.Unlock()
	if c != nil && s.now().Sub(c.at) < 15*time.Second {
		return c.sets
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, kind, items FROM shields WHERE project_id = ? ORDER BY id`, project)
	if err != nil {
		slog.Warn("shields: read", "err", err)
		if c != nil {
			return c.sets
		}
		return nil
	}
	var sets []*set
	for rows.Next() {
		var id int64
		var kind, items string
		if rows.Scan(&id, &kind, &items) == nil {
			st, _ := compile(kind, items)
			st.id = id
			if kind == "team" {
				st.prefixes = s.teamAddrs(ctx, project)
			}
			sets = append(sets, st)
		}
	}
	rows.Close()
	s.mu.Lock()
	if s.cache == nil {
		s.cache = map[int64]*cached{}
	}
	s.cache[project] = &cached{at: s.now(), sets: sets}
	s.mu.Unlock()
	return sets
}

// teamAddrs: where the project's team signed in from lately (their sessions in the last 30 days)
func (s *Service) teamAddrs(ctx context.Context, project int64) []netip.Prefix {
	rows, err := s.DB.QueryContext(ctx, `SELECT DISTINCT se.ip FROM sessions se
		JOIN memberships m ON m.user_id = se.user_id
		JOIN projects p ON p.organisation_id = m.organisation_id
		WHERE p.id = ? AND se.ip IS NOT NULL AND se.ip <> '' AND se.last_seen_at > ?`, project, s.now().Add(-30*24*time.Hour).Format(time.RFC3339Nano))
	if err != nil {
		slog.Warn("shields: team addresses", "err", err)
		return nil
	}
	defer rows.Close()
	var out []netip.Prefix
	for rows.Next() {
		var ip string
		if rows.Scan(&ip) == nil {
			if p, ok := prefix(ip); ok {
				out = append(out, p)
			}
		}
	}
	return out
}

// compile turns a rule's lines into a matcher; bad lines are reported, never half-applied
func compile(kind, items string) (*set, []string) {
	st := &set{kind: kind, exact: map[string]bool{}}
	var bad []string
	for _, line := range lines(items) {
		switch kind {
		case "ip":
			p, ok := prefix(line)
			if !ok {
				bad = append(bad, line)
				continue
			}
			st.prefixes = append(st.prefixes, p)
		case "country":
			c := strings.ToUpper(line)
			if len(c) != 2 || strings.Trim(c, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "" {
				bad = append(bad, line)
				continue
			}
			st.exact[c] = true
		case "path", "host":
			v := line
			if kind == "host" {
				v = strings.ToLower(strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(v, "https://"), "http://"), "www."))
				v = strings.TrimSuffix(v, "/")
			} else if !strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "*") {
				v = "/" + v
			}
			if strings.Contains(v, "*") {
				st.globs = append(st.globs, regexp.MustCompile("^"+strings.ReplaceAll(regexp.QuoteMeta(v), `\*`, ".*")+"$"))
			} else {
				st.exact[v] = true
			}
		}
	}
	return st, bad
}

func prefix(s string) (netip.Prefix, bool) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return netip.Prefix{}, false
		}
		return p.Masked(), true
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, false
	}
	a = a.Unmap()
	return netip.PrefixFrom(a, a.BitLen()), true
}

// lines: one item per line or comma; # starts a comment; blanks and repeats dropped
func lines(s string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range strings.FieldsFunc(s, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' }) {
		if i := strings.IndexByte(l, '#'); i >= 0 {
			l = l[:i]
		}
		l = strings.TrimSpace(l)
		if l == "" || seen[l] {
			continue
		}
		seen[l] = true
		out = append(out, l)
	}
	return out
}

// Run writes the tallies every 30 seconds and drops days older than 90
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			s.Flush(context.Background())
			return
		case <-t.C:
			s.Flush(ctx)
		}
	}
}

func (s *Service) Flush(ctx context.Context) {
	s.mu.Lock()
	h := s.hits
	s.hits = nil
	s.mu.Unlock()
	day := s.now().Format("2006-01-02")
	for id, n := range h {
		if _, err := s.DB.ExecContext(ctx, `INSERT INTO shield_hits (shield_id, day, hits) VALUES (?, ?, ?)
			ON CONFLICT (shield_id, day) DO UPDATE SET hits = hits + excluded.hits`, id, day, n); err != nil {
			slog.Warn("shields: tally", "err", err)
		}
	}
	s.DB.ExecContext(ctx, `DELETE FROM shield_hits WHERE day < ?`, s.now().AddDate(0, 0, -90).Format("2006-01-02"))
}

func (s *Service) forget(project int64) {
	s.mu.Lock()
	delete(s.cache, project)
	s.mu.Unlock()
}

/* ── HTTP ────────────────────────────────────────────── */

func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/shields"
	mux.HandleFunc("GET "+p, guard("viewer", s.list))
	mux.HandleFunc("POST "+p, guard("admin", s.create))
	mux.HandleFunc("PUT "+p+"/{sid}", guard("admin", s.update))
	mux.HandleFunc("DELETE "+p+"/{sid}", guard("admin", s.remove))
}

type Rule struct {
	ID      int64  `json:"id"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
	Items   string `json:"items"`
	Count   int    `json:"count"`
	Hits30d int64  `json:"hits_30d"`
	Created string `json:"created_at"`
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	s.Flush(r.Context())
	since := s.now().AddDate(0, 0, -30).Format("2006-01-02")
	rows, err := s.DB.QueryContext(r.Context(), `SELECT s.id, s.kind, s.name, s.items, s.created_at,
		coalesce((SELECT sum(hits) FROM shield_hits h WHERE h.shield_id = s.id AND h.day >= ?), 0)
		FROM shields s WHERE s.project_id = ? ORDER BY s.id`, since, pid(r))
	if err != nil {
		problem(w, 500, "internal", "The rules could not be read. Try again.")
		return
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		var x Rule
		if rows.Scan(&x.ID, &x.Kind, &x.Name, &x.Items, &x.Created, &x.Hits30d) == nil {
			x.Count = len(lines(x.Items))
			out = append(out, x)
		}
	}
	send(w, 200, map[string]any{"rules": out, "your_ip": ClientIP(r)})
}

type input struct {
	Kind  string `json:"kind"`
	Name  string `json:"name"`
	Items string `json:"items"`
}

func (s *Service) read(w http.ResponseWriter, r *http.Request) (input, bool) {
	var in input
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(&in); err != nil {
		problem(w, 400, "invalid", "The form could not be read. Lists can be up to 2 MB.")
		return in, false
	}
	if !kinds[in.Kind] {
		problem(w, 400, "invalid_kind", "Pick IP addresses, countries, pages or hostnames.")
		return in, false
	}
	items := lines(in.Items)
	if in.Kind == "team" {
		return in, true // nothing to list: the team's own sign-in addresses
	}
	if len(items) == 0 {
		problem(w, 400, "empty", "Add at least one line.")
		return in, false
	}
	if len(items) > maxItems {
		problem(w, 400, "too_many", "A rule holds up to 10,000 lines. Split the list into two rules.")
		return in, false
	}
	if _, bad := compile(in.Kind, in.Items); len(bad) > 0 {
		what := map[string]string{"ip": "an IP address or range like 203.0.113.0/24", "country": "a two-letter country code like GB"}[in.Kind]
		msg := "Line \"" + bad[0] + "\" isn't " + what + "."
		if len(bad) > 1 {
			msg = strconv.Itoa(len(bad)) + " lines aren't valid, starting with \"" + bad[0] + "\". Each line needs " + what + "."
		}
		problem(w, 400, "bad_line", msg)
		return in, false
	}
	in.Items = strings.Join(items, "\n")
	in.Name = strings.TrimSpace(in.Name)
	if len(in.Name) > 80 {
		in.Name = in.Name[:80]
	}
	return in, true
}

func (s *Service) create(w http.ResponseWriter, r *http.Request) {
	in, ok := s.read(w, r)
	if !ok {
		return
	}
	var n int
	s.DB.QueryRowContext(r.Context(), `SELECT count(*) FROM shields WHERE project_id = ?`, pid(r)).Scan(&n)
	if n >= 50 {
		problem(w, 400, "too_many_rules", "A project has up to 50 rules. Add lines to one you have.")
		return
	}
	var by any
	if s.UserID != nil {
		by = s.UserID(r)
	}
	res, err := s.DB.ExecContext(r.Context(), `INSERT INTO shields (project_id, kind, name, items, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		pid(r), in.Kind, in.Name, in.Items, by, s.now().Format(time.RFC3339))
	if err != nil {
		problem(w, 500, "internal", "The rule could not be saved. Try again.")
		return
	}
	id, _ := res.LastInsertId()
	s.forget(pid(r))
	send(w, 201, map[string]any{"id": id})
}

func (s *Service) update(w http.ResponseWriter, r *http.Request) {
	in, ok := s.read(w, r)
	if !ok {
		return
	}
	res, err := s.DB.ExecContext(r.Context(), `UPDATE shields SET kind = ?, name = ?, items = ? WHERE id = ? AND project_id = ?`, in.Kind, in.Name, in.Items, sid(r), pid(r))
	if n, _ := res.RowsAffected(); err != nil || n == 0 {
		problem(w, 404, "not_found", "That rule is gone.")
		return
	}
	s.forget(pid(r))
	send(w, 200, map[string]any{"ok": true})
}

func (s *Service) remove(w http.ResponseWriter, r *http.Request) {
	res, err := s.DB.ExecContext(r.Context(), `DELETE FROM shields WHERE id = ? AND project_id = ?`, sid(r), pid(r))
	if n, _ := res.RowsAffected(); err != nil || n == 0 {
		problem(w, 404, "not_found", "That rule is gone.")
		return
	}
	s.DB.ExecContext(r.Context(), `DELETE FROM shield_hits WHERE shield_id = ?`, sid(r))
	s.forget(pid(r))
	send(w, 200, map[string]any{"ok": true})
}

// ClientIP is the address the request came from; forwarding headers count only from a trusted proxy
func ClientIP(r *http.Request) string { return clientip.Of(r) }

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }
func sid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("sid"), 10, 64); return v }

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(w http.ResponseWriter, status int, code, msg string) {
	send(w, status, map[string]string{"code": code, "message": msg})
}
