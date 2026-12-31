package diagnosis

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * BESIDE SITES LIKE YOURS
 *   The owner names up to four sites. We read each one's homepage once a
 *   week, and their own, and lay the same plain facts side by side.
 *
 *   No marks and no ranks. A gap is only named when at least two of them,
 *   and at least half, have something this homepage doesn't. A site that
 *   asks us not to read it isn't read, and the page says so.
 * ───────────────────────────────────────────────────────── */

const peersMost = 4

// Peer is one homepage, in yes and no
type Peer struct {
	Host    string          `json:"host"`
	State   string          `json:"state"` // ok | refused (its robots.txt says no) | unread
	Opening string          `json:"opening,omitempty"`
	Has     map[string]bool `json:"has"`
	At      string          `json:"at"`
	// Elsewhere is what its other pages have and its homepage doesn't; only known for the site we read whole
	Elsewhere []string `json:"elsewhere,omitempty"`
}

// Compared is this homepage beside the others
type Compared struct {
	You   Peer     `json:"you"`
	Peers []Peer   `json:"peers"`
	Rows  []string `json:"rows"` // what is compared for this kind of site
	Gaps  []Gap    `json:"gaps"`
}

type Gap struct {
	ID string `json:"id"`
	N  int    `json:"n"`
	Of int    `json:"of"`
}

var compares = map[string][]string{
	"portfolio": {"what", "next", "contact", "vouch"},
	"studio":    {"what", "next", "contact", "vouch"},
	"software":  {"what", "next", "price", "vouch"},
	"app":       {"what", "app", "vouch"},
	"store":     {"price", "returns", "vouch", "follow"},
	"local":     {"address", "hours", "phone", "price"},
	"blog":      {"what", "follow", "contact"},
	"nonprofit": {"what", "give", "vouch", "contact"},
	"event":     {"what", "next", "price", "address"},
	"prelaunch": {"what", "follow", "contact"},
	"linkhub":   {"what", "contact"},
	"personal":  {"what", "contact"},
	"":          {"what", "next", "contact"},
}

// told is what the owner said: what the site is, and which sites to lay beside it
func (s *Service) told(ctx context.Context, pid int64) (kind string, hosts []string) {
	var list string
	s.DB.QueryRowContext(ctx, `SELECT kind, peers FROM diagnosis_sites WHERE project_id = ?`, pid).Scan(&kind, &list)
	json.Unmarshal([]byte(list), &hosts)
	return kind, hosts
}

// wants is the site's job in the owner's own words
func (s *Service) wants(ctx context.Context, pid int64) (goal string) {
	s.DB.QueryRowContext(ctx, `SELECT goal FROM diagnosis_sites WHERE project_id = ?`, pid).Scan(&goal)
	return goal
}

// faced is what a homepage has, judged the same way for everyone
func faced(host string, l *Looked, at time.Time) Peer {
	p := Peer{Host: bare(host), State: "unread", Has: map[string]bool{}, At: at.UTC().Format(time.RFC3339)}
	if l == nil || l.Page == nil || l.Page.Shape == nil || !l.Browser.OK() || walled(l) || l.Page.Words < 20 {
		return p
	}
	p.State = "ok"
	for id := range map[string]bool{"contact": true, "price": true, "returns": true, "address": true, "hours": true, "phone": true, "follow": true, "give": true, "vouch": true, "app": true} {
		p.Has[id] = false
	}
	for _, id := range signals(l.Page) {
		p.Has[id] = true
	}
	d := &diag{in: &Input{Pages: []Looked{*l}}}
	v := d.view()
	if v.home == nil {
		return p
	}
	var first []FirstWord
	p.Opening, first = v.first("")
	for _, f := range first { // "unsure" is left out: the cell stays empty
		if f.Answer == "yes" || f.Answer == "no" {
			p.Has[f.ID] = f.Answer == "yes"
		}
	}
	if !v.en { // our word lists are English: only what a machine reads is left
		for _, id := range []string{"price", "returns", "hours", "follow", "give", "vouch"} {
			if !p.Has[id] {
				delete(p.Has, id)
			}
		}
	}
	return p
}

// peers reads the homepages the owner named; each at most once a week
func (s *Service) peers(ctx context.Context, pid int64, hosts []string, now time.Time) []Peer {
	out := make([]Peer, len(hosts))
	var wg sync.WaitGroup
	for i, h := range hosts {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if at, ok := s.cached(ctx, pid, "peer:"+h, &out[i]); ok && now.Sub(at) < 7*24*time.Hour && out[i].State != "unread" {
				return
			}
			out[i] = s.peer(ctx, h, now)
			if ctx.Err() == nil {
				s.keep(ctx, pid, "peer:"+h, out[i])
			}
		}()
	}
	wg.Wait()
	return out
}

func (s *Service) peer(ctx context.Context, host string, now time.Time) Peer {
	ctx, stop := context.WithTimeout(ctx, 40*time.Second)
	defer stop()
	none := Peer{Host: host, State: "unread", Has: map[string]bool{}, At: now.UTC().Format(time.RFC3339)}
	base := "https://" + host
	if s.peerAt != nil {
		base = s.peerAt(host)
	}
	if f := s.out().Get(ctx, base+"/robots.txt"); f.OK() && !f.HTML() {
		if r := ParseRobots(f.Status, string(f.Body)); r.Refuses("Clearlook-Check") || !r.Check("Clearlook-Check", "/").Allowed {
			none.State = "refused"
			return none
		}
	}
	f := s.out().Get(ctx, base+"/")
	if f.Problem != "" {
		f = s.out().Get(ctx, base+"/")
	}
	l := s.read("/", f)
	return faced(host, &l, now)
}

func (d *diag) compare() *Compared {
	if len(d.in.Peers) == 0 {
		return nil
	}
	kind := ""
	if g := d.r.Goal; g != nil && g.Sure {
		kind = g.Kind
	}
	c := &Compared{You: faced(d.in.Host, d.look["/"], d.in.Now), Peers: d.in.Peers, Rows: compares[kind], Gaps: []Gap{}}
	if c.You.State != "ok" {
		return c
	}
	mineToo := d.view() // it may be on another of the owner's pages: then nothing is missing
	for _, id := range c.Rows {
		yes, of := 0, 0
		for _, p := range c.Peers {
			if has, known := p.Has[id]; p.State == "ok" && known {
				if of++; has {
					yes++
				}
			}
		}
		if mine, known := c.You.Has[id]; known && !mine && !mineToo.has(id) && yes >= 2 && yes*2 >= of {
			c.Gaps = append(c.Gaps, Gap{id, yes, of})
		}
	}
	return c
}
