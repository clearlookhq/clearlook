package diagnosis

import (
	"context"
	"net/url"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/calm"
)

/* ─────────────────────────────────────────────────────────
 * THE WATCHERS (DX-11): is the site still findable?
 *
 *   every 6 hours: the homepage, robots.txt, and the AI search
 *   crawlers' way in. An alert needs all of these:
 *
 *   was fine      the first look only writes down how things are, so a
 *                 site that always blocked something is never told off
 *   held twice    a change is looked at again after half an hour, and
 *                 only told when it is still there
 *   not too much  once a day for one cause, twice a day for a site
 *   not on purpose "intended" silences it; training crawlers never count
 *
 *   A look that fails says nothing: the site being down is Uptime's
 *   alert, not a second one from here.
 * ───────────────────────────────────────────────────────── */

const (
	watchEvery = 6 * time.Hour
	lookAgain  = 30 * time.Minute
)

type watch struct {
	value, pending string
	changed        time.Time
	alerted        time.Time
	intended       bool
}

// looks is what the watchers see now: key → "ok" or what is wrong. A key that is missing wasn't seen.
func (s *Service) looks(ctx context.Context, pid int64, site string) map[string]string {
	out := map[string]string{}
	if !strings.Contains(site, "://") {
		site = "https://" + site
	}
	u, err := url.Parse(site)
	if err != nil || u.Host == "" {
		return out
	}
	home := s.Fetch.Get(ctx, u.Scheme+"://"+u.Host+"/")
	if !home.OK() || !home.HTML() {
		return out
	}
	origin := u.Scheme + "://" + u.Host
	if e, err := url.Parse(home.URL); err == nil && e.Host != "" {
		origin = e.Scheme + "://" + e.Host
	}
	p := s.read("/", home).Page
	out["noindex"] = "ok"
	if p.NoIndex != "" {
		out["noindex"] = p.NoIndex
	}
	if img := p.OG["og:image"]; strings.HasPrefix(img, "http") {
		if i := s.image(ctx, img); i.OK {
			out["preview"] = "ok"
		} else {
			out["preview"] = "broken"
		}
	} else if p.Words >= R.EmptyToBots.Words {
		out["preview"] = "none"
	}
	f := s.Fetch.Get(ctx, origin+"/robots.txt")
	if f.Problem != "" || f.Status == 429 || f.Status == 403 || f.Header.Get("Cf-Mitigated") != "" || f.Status >= 500 {
		return out
	}
	robots := ParseRobots(f.Status, string(f.Body))
	out["robots"] = "ok"
	if d := robots.Check("Googlebot", "/"); !d.Allowed {
		out["robots"] = clip(d.Text, 100)
	}
	seen := s.seen(ctx, pid, s.now())
	for _, a := range R.Agents {
		if a.Purpose != "search" {
			continue
		}
		x := AccessFor(a, robots, s.Fetch.As(ctx, origin+"/", a.UA), home, seen, s.now())
		out["ai:"+a.Name] = "ok"
		if x.Hidden() {
			out["ai:"+a.Name] = x.Status
		}
	}
	return out
}

func (s *Service) watchAll(ctx context.Context) {
	type state struct {
		last    time.Time
		pending bool
	}
	st := map[int64]state{}
	if rows, err := s.DB.QueryContext(ctx, `SELECT c.project_id, c.at, EXISTS (SELECT 1 FROM diagnosis_watch w WHERE w.project_id = c.project_id AND w.pending <> '') FROM diagnosis_cache c WHERE c.key = 'watched'`); err == nil {
		for rows.Next() {
			var id int64
			var at string
			var x state
			rows.Scan(&id, &at, &x.pending)
			x.last = parseAt(at)
			st[id] = x
		}
		rows.Close()
	}
	for _, j := range s.sites(ctx) {
		x := st[j.id]
		age := s.now().Sub(x.last)
		if ctx.Err() != nil || age < lookAgain || (age < watchEvery && !x.pending) {
			continue
		}
		if calm.On.Load() && !room() {
			return
		}
		calm.Yield(ctx, 5*time.Second)
		began := time.Now()
		s.Watch(ctx, j.id, j.site)
		calm.Pace(ctx, began)
	}
}

// Watch looks once and tells what changed and held
func (s *Service) Watch(ctx context.Context, pid int64, site string) {
	s.init()
	c, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	s.saw(ctx, pid, hostName(site), s.looks(c, pid, site))
	s.keep(ctx, pid, "watched", true)
}

func hostName(site string) string {
	if u, err := url.Parse(site); err == nil && u.Host != "" {
		return u.Host
	}
	return strings.TrimSuffix(site, "/")
}

// saw moves each thing watched from what it was to what it is
func (s *Service) saw(ctx context.Context, pid int64, host string, now map[string]string) {
	at := s.now()
	stamp := at.Format(time.RFC3339)
	was := map[string]watch{}
	sent := 0
	rows, err := s.DB.QueryContext(ctx, `SELECT key, value, pending, changed_at, coalesce(alerted_at, ''), intended FROM diagnosis_watch WHERE project_id = ?`, pid)
	if err != nil {
		return
	}
	for rows.Next() {
		var k, c, a string
		var w watch
		rows.Scan(&k, &w.value, &w.pending, &c, &a, &w.intended)
		w.changed, w.alerted = parseAt(c), parseAt(a)
		if at.Sub(w.alerted) < 24*time.Hour {
			sent++
		}
		was[k] = w
	}
	rows.Close()
	// one alert for all the assistants a single change shut out
	var shut []string
	for _, k := range watchOrder(now) {
		v := now[k]
		w, known := was[k]
		switch {
		case !known:
			s.DB.ExecContext(ctx, `INSERT INTO diagnosis_watch (project_id, key, value, changed_at) VALUES (?, ?, ?, ?)`, pid, k, v, stamp)
			continue
		case v == w.value:
			if w.pending != "" {
				s.DB.ExecContext(ctx, `UPDATE diagnosis_watch SET pending = '' WHERE project_id = ? AND key = ?`, pid, k)
			}
			continue
		case v != w.pending:
			s.DB.ExecContext(ctx, `UPDATE diagnosis_watch SET pending = ? WHERE project_id = ? AND key = ?`, v, pid, k)
			continue
		}
		// the second look in a row that says so
		s.DB.ExecContext(ctx, `UPDATE diagnosis_watch SET value = ?, pending = '', changed_at = ? WHERE project_id = ? AND key = ?`, v, stamp, pid, k)
		if k == "robots" || k == "noindex" {
			t, _ := alertWords(k, host, v)
			s.note(ctx, pid, Event{At: at, Kind: k, Path: "/", Text: t, Good: v == "ok"})
		}
		good := func(x string) bool { return x == "ok" || (k == "preview" && x == "none") }
		switch {
		case good(v) && !w.alerted.IsZero() && !good(w.value):
			t, _ := alertWords(k, host, v)
			s.tell(ctx, Alert{ProjectID: pid, Key: k, Title: t})
		case good(v) || !good(w.value) || w.intended || at.Sub(w.alerted) < 24*time.Hour:
		case sent >= 2: // told enough today: the weekly email says it
			t, _ := alertWords(k, host, v)
			if strings.HasPrefix(k, "ai:") {
				t = agentLabel(strings.TrimPrefix(k, "ai:")) + " can no longer read " + host
			}
			s.note(ctx, pid, Event{At: at, Kind: "held", Path: "/", Text: t})
		default:
			if strings.HasPrefix(k, "ai:") {
				shut = append(shut, k)
				continue
			}
			sent++
			t, sum := alertWords(k, host, v)
			s.DB.ExecContext(ctx, `UPDATE diagnosis_watch SET alerted_at = ? WHERE project_id = ? AND key = ?`, stamp, pid, k)
			s.tell(ctx, Alert{ProjectID: pid, Key: k, Firing: true, Title: t, Summary: sum})
		}
	}
	if len(shut) == 0 || sent >= 2 {
		return
	}
	var names []string
	for _, k := range shut {
		names = append(names, strings.TrimSuffix(agentLabel(strings.TrimPrefix(k, "ai:")), " search"))
		s.DB.ExecContext(ctx, `UPDATE diagnosis_watch SET alerted_at = ? WHERE project_id = ? AND key = ?`, stamp, pid, k)
	}
	why := "Your host started turning it away. Look at its bot settings; on Cloudflare this is AI Crawl Control."
	if now[shut[0]] == BlockedRobots {
		why = "A line in your robots.txt now keeps it out. If you use Cloudflare, look in AI Crawl Control."
	}
	if len(names) > 1 {
		why = strings.ReplaceAll(why, "keeps it out", "keeps them out")
		why = strings.ReplaceAll(why, "turning it away", "turning them away")
	}
	s.tell(ctx, Alert{ProjectID: pid, Key: shut[0], Firing: true, Title: list(names) + " can no longer read " + host, Summary: why + " If you meant this, mark it as intended in Diagnosis."})
}

func agentLabel(name string) string {
	for _, a := range R.Agents {
		if a.Name == name {
			return a.Label
		}
	}
	return name
}

func watchOrder(m map[string]string) []string {
	out := []string{}
	for _, k := range []string{"robots", "noindex", "preview"} {
		if _, ok := m[k]; ok {
			out = append(out, k)
		}
	}
	for _, a := range R.Agents {
		if _, ok := m["ai:"+a.Name]; ok {
			out = append(out, "ai:"+a.Name)
		}
	}
	return out
}

// alertWords: what to say when it broke (v is what is wrong) or when it is fine again (v ok)
func alertWords(k, host, v string) (title, summary string) {
	ok := v == "ok"
	switch k {
	case "robots":
		if ok {
			return "Google may read " + host + " again", ""
		}
		return "Google can no longer read " + host, "Your robots.txt now says " + quote(v) + ". If you meant this, mark it as intended in Diagnosis."
	case "noindex":
		if ok {
			return host + " may be listed on Google again", ""
		}
		return host + " now asks Google not to list it", "A noindex " + v + " appeared on your homepage. Google removes the page the next time it reads it."
	case "preview":
		if ok || v == "none" {
			return "The link picture for " + host + " works again", ""
		}
		return "Links to " + host + " lost their picture", "The picture shown on WhatsApp, X and LinkedIn no longer opens."
	}
	return agentLabel(strings.TrimPrefix(k, "ai:")) + " can read " + host + " again", ""
}

func (s *Service) tell(ctx context.Context, a Alert) {
	if s.Tell != nil {
		s.Tell(ctx, a)
	}
}
