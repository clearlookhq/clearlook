package diagnosis

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * EVERY PAGE, A FEW AT A TIME
 *   A check reads the 20 pages that matter most. After it, 30 more are
 *   read slowly (one a second), the ones not read for longest first, so
 *   a site of a few hundred pages is read whole within days.
 *
 *   Per page only a line is kept: how it answered, its title, and which
 *   of the signals it has. That is enough to say "your prices are on
 *   /fees" on a day that page isn't read, and to list the pages where
 *   something is wrong.
 * ───────────────────────────────────────────────────────── */

const walkMost = 500 // pages remembered a site

// step is what is kept of one page
type strolled struct {
	Day     string   `json:"d"`
	Status  int      `json:"s,omitempty"` // 0 = it didn't answer in time: nothing is said about it
	Title   string   `json:"t,omitempty"`
	Hidden  bool     `json:"h,omitempty"` // noindex
	Filler  string   `json:"f,omitempty"`
	Signals []string `json:"g,omitempty"`
}

type stroll struct {
	Host  string              `json:"host"`
	Known int                 `json:"known"`
	Pages map[string]strolled `json:"pages"`
}

// Walk is how much of the site has been read, and where something is wrong
type Walk struct {
	Read  int         `json:"read"`
	Known int         `json:"known"`
	Found []WalkFound `json:"found"`
}

type WalkFound struct {
	ID    string   `json:"id"` // broken | hidden | unfinished | untitled | twins
	Pages []string `json:"pages"`
	N     int      `json:"n"`
}

func (s *Service) strolled(ctx context.Context, pid int64, host string) stroll {
	var w stroll
	s.cached(ctx, pid, "walk", &w)
	if w.Host != host || w.Pages == nil {
		w = stroll{Host: host, Pages: map[string]strolled{}}
	}
	return w
}

func lineOf(l *Looked, day string) strolled {
	x := strolled{Day: day}
	f := l.Browser
	if f == nil || f.Problem != "" || f.Status == 429 || f.Status == 403 || f.Header.Get("Cf-Mitigated") != "" {
		return x
	}
	if x.Status = f.Status; l.Page == nil || !f.OK() || walled(l) {
		return x
	}
	p := l.Page
	x.Title, x.Hidden, x.Signals = clip(p.Title, 80), p.NoIndex != "", signals(p)
	if !writtenRe.MatchString(l.Path) {
		x.Filler = filler(p.Shape)
	}
	return x
}

// walk reads the next few pages and writes a line on each
func (s *Service) walk(ctx context.Context, pid int64, in *Input) {
	if s.Walk == 0 || in == nil || len(in.Pages) == 0 || !in.Pages[0].Browser.OK() {
		return
	}
	day := in.Now.Format("2006-01-02")
	w := s.strolled(ctx, pid, in.Host)
	all := map[string]bool{}
	for p := range in.Sitemap {
		all[p] = true
	}
	for i := range in.Pages {
		l := &in.Pages[i]
		if l.Page != nil && l.Browser.OK() {
			for _, p := range l.Page.Links {
				all[p] = true
			}
		}
		if !l.SkipsRobots {
			all[l.Path] = true
			w.Pages[l.Path] = lineOf(l, day)
		}
	}
	var todo []string
	for p := range all {
		if strings.HasPrefix(p, "/") && !strings.HasPrefix(p, "//") && len(p) <= 200 && !asideRe.MatchString(p) && !private.MatchString(p) && (in.Robots == nil || in.Robots.Check("Clearlook-Check", p).Allowed) {
			todo = append(todo, p)
		}
	}
	w.Known = len(todo)
	keep := map[string]bool{"/": true}
	for _, p := range todo {
		keep[p] = true
	}
	for p := range w.Pages { // off the site's own lists: gone, and no longer its problem
		if !keep[p] {
			delete(w.Pages, p)
		}
	}
	sort.Slice(todo, func(i, j int) bool {
		a, b := w.Pages[todo[i]].Day, w.Pages[todo[j]].Day
		if a != b {
			return a < b
		}
		x, y := strings.Count(todo[i], "/"), strings.Count(todo[j], "/")
		return x < y || x == y && todo[i] < todo[j]
	})
	var mu sync.Mutex
	var wg sync.WaitGroup
	lanes := make(chan struct{}, 2)
	n := 0
	for _, p := range todo {
		if n == s.Walk || w.Pages[p].Day == day {
			break
		}
		if _, known := w.Pages[p]; !known && len(w.Pages) >= walkMost {
			continue
		}
		if n++; ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			lanes <- struct{}{}
			defer func() { <-lanes }()
			l := s.read(p, s.Fetch.Get(ctx, in.Origin+escape(p)))
			mu.Lock()
			w.Pages[p] = lineOf(&l, day)
			mu.Unlock()
		}()
	}
	wg.Wait()
	s.keep(context.WithoutCancel(ctx), pid, "walk", w)
}

// stroller walks in its own time, after the answer is out. One walk a site at a time
func (s *Service) stroller(pid int64, in *Input) {
	if s.Walk == 0 {
		return
	}
	s.mu.Lock()
	if s.walking == nil {
		s.walking = map[int64]bool{}
	}
	busy := s.walking[pid]
	s.walking[pid] = true
	s.mu.Unlock()
	if busy {
		return
	}
	go func() {
		ctx, stop := context.WithTimeout(context.Background(), 4*time.Minute)
		defer stop()
		defer func() {
			s.mu.Lock()
			delete(s.walking, pid)
			s.mu.Unlock()
		}()
		s.walk(ctx, pid, in)
	}()
}

// elsewhere is where each signal was seen on the pages read on other days
func (w stroll) elsewhere() map[string]string {
	out := map[string]string{}
	var ps []string
	for p := range w.Pages {
		ps = append(ps, p)
	}
	sort.Strings(ps)
	for _, p := range ps {
		for _, g := range w.Pages[p].Signals {
			if out[g] == "" {
				out[g] = p
			}
		}
	}
	return out
}

func (w stroll) report() *Walk {
	if len(w.Pages) == 0 {
		return nil
	}
	r := &Walk{Known: max(w.Known, 1), Found: []WalkFound{}}
	var ps []string
	for p := range w.Pages {
		ps = append(ps, p)
	}
	sort.Strings(ps)
	found, titles := map[string][]string{}, map[string][]string{}
	for _, p := range ps {
		x := w.Pages[p]
		if x.Status == 0 {
			continue
		}
		r.Read++
		switch {
		case x.Status == 404 || x.Status == 410 || x.Status >= 500:
			found["broken"] = append(found["broken"], p)
			continue
		case x.Status != 200:
			continue
		case x.Hidden:
			found["hidden"] = append(found["hidden"], p)
		}
		if x.Filler != "" {
			found["unfinished"] = append(found["unfinished"], p)
		}
		if x.Title == "" {
			found["untitled"] = append(found["untitled"], p)
		} else if !x.Hidden {
			titles[x.Title] = append(titles[x.Title], p)
		}
	}
	for _, same := range titles {
		if len(same) > 1 {
			found["twins"] = append(found["twins"], same...)
		}
	}
	sort.Strings(found["twins"])
	r.Known = max(r.Known, r.Read)
	for _, id := range []string{"broken", "unfinished", "hidden", "untitled", "twins"} {
		if ps := found[id]; len(ps) > 0 {
			r.Found = append(r.Found, WalkFound{id, ps[:min(len(ps), 30)], len(ps)})
		}
	}
	return r
}
