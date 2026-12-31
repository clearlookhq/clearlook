package diagnosis

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

/* ─────────────────────────────────────────────────────────
 * HOW THE PUBLIC CHECK IS USED, as daily totals
 *   counted   here, on the server, when a check is asked for and when
 *             it ends, so an ad blocker can't hide one. What people do
 *             on the page (opened, shared, pressed install) is told by
 *             the page
 *   kept      a number a day for each country, source and so on. Never
 *             the address, the browser or which site it was about, and
 *             no two totals can be joined: "from Nigeria, 4" doesn't
 *             say what was checked
 *   shown     in admin, Website checks
 * ───────────────────────────────────────────────────────── */

type tick struct{ what, key string }

// mostKeys a day for one total: a flood of made-up sources ends in "other"
const mostKeys = 300

func (p *Public) count(ticks ...tick) {
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	day := p.now().UTC().Format("2006-01-02")
	tx, err := p.DB.BeginTx(ctx, nil)
	if err != nil {
		slog.Warn("public check: not counted", "err", err)
		return
	}
	defer tx.Rollback()
	for _, t := range ticks {
		switch t.what {
		case "opened_source", "asked_source", "prompt", "kind", "asked_ai": // the page names these
			var n, known int
			tx.QueryRowContext(ctx, `SELECT count(*), coalesce(sum(key = ?), 0) FROM public_check_counts WHERE day = ? AND what = ?`, t.key, day, t.what).Scan(&n, &known)
			if known == 0 && n >= mostKeys {
				t.key = "other"
			}
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO public_check_counts (day, what, key, n) VALUES (?, ?, ?, 1) ON CONFLICT (day, what, key) DO UPDATE SET n = n + 1`, day, t.what, t.key); err != nil {
			slog.Warn("public check: not counted", "err", err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		slog.Warn("public check: not counted", "err", err)
	}
}

// robots that run a page's script would count as people
var robotRe = regexp.MustCompile(`(?i)bot|crawl|spider|headless|lighthouse|preview|slurp|curl|python|monitor`)

func robot(r *http.Request) bool {
	ua := r.UserAgent()
	return ua == "" || robotRe.MatchString(ua)
}

// from is what we count about where a request came from
func (p *Public) from(r *http.Request, what, source string) []tick {
	cc := ""
	if p.Country != nil {
		cc = p.Country(r)
	}
	if len(cc) != 2 || cc == "XX" || cc == "T1" {
		cc = "unknown"
	}
	device, ua := "computer", r.UserAgent()
	switch {
	case strings.Contains(ua, "iPad") || strings.Contains(ua, "Android") && !strings.Contains(ua, "Mobile"):
		device = "tablet"
	case strings.Contains(ua, "Mobi"):
		device = "phone"
	}
	return []tick{{what, ""}, {what + "_country", cc}, {what + "_source", sourceOf(source)}, {what + "_device", device}}
}

var sourceRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,59}$`)

// sourceOf is the site someone came from, or the name a link was given: its domain, never a page
func sourceOf(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if u, err := url.Parse(s); err == nil && u.Host != "" {
		s = u.Hostname()
	}
	if s == "" || !sourceRe.MatchString(s) {
		return "direct"
	}
	if d, err := publicsuffix.EffectiveTLDPlusOne(s); err == nil && strings.Contains(s, ".") {
		return d
	}
	return s
}

// acts are what the page may tell us, with the keys it may say
var acts = map[string][]string{
	"read":      {"own", "link"},
	"shared":    {"link", "whatsapp", "x", "linkedin", "pdf"},
	"prompt":    nil,
	"install":   {"answer", "end"},
	"compared":  {""},
	"lookup":    {""},
	"kind":      nil,
	"asked_ai":  nil,
	"technical": {""},
}

var actRe = regexp.MustCompile(`^[a-z0-9_-]{0,24}$`)

// did: the page says what someone did on it. Nothing here names a site
func (p *Public) did(w http.ResponseWriter, r *http.Request) {
	var b struct{ What, Key string }
	readJSON(r, &b)
	w.WriteHeader(204)
	if !p.On || robot(r) {
		return
	}
	now, key := p.now(), "did|"+network(r)
	p.mu.Lock()
	p.forget(now)
	full := since(p.hits[key], now.Add(-time.Hour)) >= 120
	if !full {
		p.hits[key] = append(p.hits[key], now)
	}
	p.mu.Unlock()
	if full {
		return
	}
	if b.What == "opened" {
		p.count(p.from(r, "opened", b.Key)...)
		return
	}
	may, ok := acts[b.What]
	b.Key = strings.ToLower(b.Key)
	if !ok || !actRe.MatchString(b.Key) {
		return
	}
	for _, k := range may {
		if k == b.Key {
			may = nil
		}
	}
	if may == nil {
		p.count(tick{b.What, b.Key})
	}
}

// tallyReport is what we count when a check finishes. from: page, or app when someone signed in asked
func (p *Public) tallyReport(rep *Report, first bool, from string) {
	ticks := []tick{{"finished", from}, {"state", rep.Verdict.State}}
	if first {
		ticks = append(ticks, tick{"new", ""})
	}
	if rep.Saw != nil { // to the nearest 5 seconds
		ticks = append(ticks, tick{"took", strconv.Itoa((rep.Saw.Seconds + 2) / 5 * 5)})
	}
	if rep.PlatformIs != "" {
		ticks = append(ticks, tick{"platform", rep.PlatformIs})
	}
	if g := rep.Goal; g != nil {
		kind := g.Kind
		if !g.Sure {
			kind = "unsure"
		}
		ticks = append(ticks, tick{"site_kind", kind})
	}
	seen := map[string]bool{}
	for _, i := range rep.Issues {
		if !seen[i.ID] {
			seen[i.ID] = true
			ticks = append(ticks, tick{"finding", i.ID})
		}
	}
	p.count(ticks...)
}

/* ── read back ── */

type Tallied struct {
	Key  string `json:"key"`
	Name string `json:"name,omitempty"`
	N    int    `json:"n"`
	Prev int    `json:"prev"`
}

type checkedDay struct {
	Day      string `json:"day"`
	Opened   int    `json:"opened"`
	Asked    int    `json:"asked"`
	Finished int    `json:"finished"`
	New      int    `json:"new"`
}

type checkedSite struct {
	Host    string `json:"host"`
	State   string `json:"state"`
	Kind    string `json:"kind,omitempty"`
	Runs    int    `json:"runs"`
	FirstAt string `json:"first_at"`
	RanAt   string `json:"ran_at"`
	Hidden  bool   `json:"hidden,omitempty"`
	Added   bool   `json:"added,omitempty"`     // became a Clearlook site within 14 days
	Script  bool   `json:"installed,omitempty"` // and our script is on it
}

// Uses is everything admin's Website checks page shows
type Uses struct {
	On       bool                 `json:"on"`
	Days     int                  `json:"days"`
	Since    string               `json:"since"`     // the first day counted
	PlacesAt string               `json:"places_at"` // the first day with a country
	AllRuns  int                  `json:"all_runs"`
	AllSites int                  `json:"all_sites"`
	Now      map[string]int       `json:"now"`
	Prev     map[string]int       `json:"prev"`
	ByDay    []checkedDay         `json:"by_day"`
	Lists    map[string][]Tallied `json:"lists"`
	Median   *int                 `json:"median_seconds"`
	Added    int                  `json:"added"`
	Script   int                  `json:"installed"`
	Running  int                  `json:"running"`
	Sites    []checkedSite        `json:"sites"`
}

// Uses reads the last n days against the n before
func (p *Public) Uses(ctx context.Context, n int) (*Uses, error) {
	p.init()
	now := p.now().UTC()
	day := func(back int) string { return now.AddDate(0, 0, -back).Format("2006-01-02") }
	from, before := day(n-1), day(2*n-1)
	u := &Uses{On: p.On, Days: n, Now: map[string]int{}, Prev: map[string]int{}, Lists: map[string][]Tallied{}, Sites: []checkedSite{}}
	p.DB.QueryRowContext(ctx, `SELECT coalesce(min(day), ''), coalesce(min(CASE WHEN what = 'asked' THEN day END), ''), coalesce(sum(CASE WHEN what = 'finished' THEN n END), 0), coalesce(sum(CASE WHEN what = 'new' THEN n END), 0) FROM public_check_counts`).Scan(&u.Since, &u.PlacesAt, &u.AllRuns, &u.AllSites)
	at := map[string]int{}
	for i := n - 1; i >= 0; i-- {
		at[day(i)] = len(u.ByDay)
		u.ByDay = append(u.ByDay, checkedDay{Day: day(i)})
	}
	lists := map[string]map[string]*Tallied{}
	rows, err := p.DB.QueryContext(ctx, `SELECT day, what, key, n FROM public_check_counts WHERE day >= ?`, before)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d, what, key string
		var c int
		if err := rows.Scan(&d, &what, &key, &c); err != nil {
			rows.Close()
			return nil, err
		}
		if lists[what] == nil {
			lists[what] = map[string]*Tallied{}
		}
		x := lists[what][key]
		if x == nil {
			x = &Tallied{Key: key}
			lists[what][key] = x
		}
		if d < from {
			u.Prev[what] += c
			x.Prev += c
			continue
		}
		u.Now[what] += c
		x.N += c
		i, ok := at[d]
		if !ok {
			continue
		}
		switch s := &u.ByDay[i]; what {
		case "opened":
			s.Opened += c
		case "asked":
			s.Asked += c
		case "finished":
			s.Finished += c
		case "new":
			s.New += c
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	u.Median = medianOf(lists["took"])
	for what, m := range lists {
		if what == "took" || len(m) == 1 && m[""] != nil {
			continue
		}
		l := []Tallied{}
		for _, x := range m {
			if x.N == 0 {
				continue
			}
			switch what {
			case "finding":
				x.Name = R.Check(x.Key).Title
			case "site_kind":
				x.Name = kindName(x.Key)
			}
			l = append(l, *x)
		}
		sort.Slice(l, func(i, j int) bool {
			if l[i].N != l[j].N {
				return l[i].N > l[j].N
			}
			return l[i].Key < l[j].Key
		})
		u.Lists[what] = l
	}
	joined := p.joined(ctx)
	for _, j := range joined {
		if j.created.Format("2006-01-02") >= from {
			u.Added++
			if j.script {
				u.Script++
			}
		}
	}
	sites, err := p.DB.QueryContext(ctx, `SELECT host, state, runs, first_at, ran_at, hidden <> '', CASE WHEN json_extract(report, '$.goal.sure') THEN coalesce(json_extract(report, '$.goal.kind'), '') ELSE '' END
		FROM public_checks WHERE runs > 0 ORDER BY ran_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer sites.Close()
	for sites.Next() {
		var s checkedSite
		if err := sites.Scan(&s.Host, &s.State, &s.Runs, &s.FirstAt, &s.RanAt, &s.Hidden, &s.Kind); err != nil {
			return nil, err
		}
		s.Kind = kindName(s.Kind)
		if j, ok := joined[s.Host]; ok {
			s.Added, s.Script = true, j.script
		}
		u.Sites = append(u.Sites, s)
	}
	p.mu.Lock()
	u.Running = len(p.running)
	p.mu.Unlock()
	return u, sites.Err()
}

// kindName: "an online store" → "Online store"
func kindName(id string) string {
	if id == "unsure" {
		return "Couldn't tell"
	}
	s := en.Kinds[id].Name
	for _, a := range []string{"a ", "an "} {
		s = strings.TrimPrefix(s, a)
	}
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func medianOf(m map[string]*Tallied) *int {
	var secs []int
	for k, x := range m {
		s, err := strconv.Atoi(k)
		for i := 0; err == nil && i < x.N; i++ {
			secs = append(secs, s)
		}
	}
	if len(secs) == 0 {
		return nil
	}
	sort.Ints(secs)
	return &secs[len(secs)/2]
}

type joinedSite struct {
	created time.Time
	script  bool
}

// joined: sites added to Clearlook within 14 days of their first check, and whether our script is on them now
func (p *Public) joined(ctx context.Context) map[string]joinedSite {
	out, first := map[string]joinedSite{}, map[string]time.Time{}
	hosts, err := p.DB.QueryContext(ctx, `SELECT host, first_at FROM public_checks WHERE runs > 0`)
	if err != nil {
		return out
	}
	for hosts.Next() {
		var h, at string
		if hosts.Scan(&h, &at) == nil {
			first[h] = parseAt(at)
		}
	}
	hosts.Close()
	rows, err := p.DB.QueryContext(ctx, `SELECT json_extract(p.settings, '$.site_url'), p.created_at,
			coalesce((SELECT json_extract(report, '$.script') FROM diagnosis_runs d WHERE d.project_id = p.id AND d.report <> '{}' ORDER BY d.ran_at DESC LIMIT 1), '')
		FROM projects p WHERE coalesce(json_extract(p.settings, '$.site_url'), '') <> '' AND json_extract(p.settings, '$.demo') IS NULL`)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var site, made, script string
		if rows.Scan(&site, &made, &script) != nil {
			continue
		}
		h, why := PublicHost(site)
		at, ok := first[h]
		created := parseAt(made)
		if why != "" || !ok || created.Before(at) || created.Sub(at) > 14*24*time.Hour {
			continue
		}
		out[h] = joinedSite{created.UTC(), script == "here" || out[h].script}
	}
	return out
}

// UsesAPI: GET ?days=30. The caller has checked who is asking
func (p *Public) UsesAPI(w http.ResponseWriter, r *http.Request) {
	n, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if n < 1 || n > 365 {
		n = 30
	}
	u, err := p.Uses(r.Context(), n)
	if err != nil {
		slog.Error("public check: uses", "err", err)
		fail(w, 500, "internal", "Could not load this.")
		return
	}
	send(w, 200, u)
}
