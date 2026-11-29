package server

import (
	"context"
	"github.com/clearlookhq/clearlook/internal/scripts"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * THE TRACKING SCRIPT CAN'T BE SILENTLY CHANGED (security PRD 3.1, B10)
 *   record   each version's integrity.json, built with the files and
 *            checked against packages/sdk-web/published.json at build
 *   at start the files this binary serves must match their record;
 *            a mismatch is logged as an error and the files lose
 *            their immutable caching
 *   watch    every 5 minutes the public address (as visitors' browsers
 *            reach it, through any proxy or CDN in front) is fetched
 *            and hashed; a mismatch is logged, the operator alerted
 *            once per hour, and the state shown on /readyz
 * ───────────────────────────────────────────────────────── */

// ScriptState is what the watch last saw.
type ScriptState struct {
	mu      sync.Mutex
	OK      bool      `json:"ok"`
	Checked time.Time `json:"checked"`
	Problem string    `json:"problem,omitempty"`
	alerted time.Time
}

// WatchScript fetches every shipped version, and latest, from the public address every 5 minutes
// (as visitors' browsers get them, through any proxy or CDN in front) and compares each with the
// archive. alert is called with a plain-words message at most once an hour while something is wrong.
func (s *Server) WatchScript(ctx context.Context, publicBase string, alert func(string)) {
	st := &ScriptState{OK: true}
	s.Script = st
	m, err := scripts.Load()
	if err != nil || publicBase == "" {
		return
	}
	want := map[string]string{}
	for v, list := range m {
		for name, sum := range list {
			want[v+"/"+name] = sum
		}
	}
	want["latest/w.js"] = m[m.Latest()]["w.js"]
	client := &http.Client{Timeout: 15 * time.Second}
	check := func() {
		var problems []string
		for key, sum := range want {
			req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(publicBase, "/")+"/s/"+key, nil)
			req.Header.Set("Cache-Control", "no-cache")
			res, err := client.Do(req)
			if err != nil {
				continue // unreachable is uptime's business; only a wrong or missing file is a problem here
			}
			b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
			res.Body.Close()
			off := strings.HasPrefix(string(b), "/* Clearlook is paused")
			if res.StatusCode == 404 || (res.StatusCode == 200 && !off && scripts.SRI(b) != sum) {
				problems = append(problems, key)
			}
		}
		sort.Strings(problems)
		st.mu.Lock()
		st.Checked = time.Now().UTC()
		if len(problems) > 0 {
			st.OK, st.Problem = false, "the public tracking script is missing or differs from the released file: "+strings.Join(problems, ", ")
			slog.Error("script integrity", "problem", st.Problem)
			if time.Since(st.alerted) > time.Hour && alert != nil {
				st.alerted = time.Now()
				go alert(st.Problem)
			}
		} else {
			st.OK, st.Problem = true, ""
		}
		st.mu.Unlock()
	}
	time.Sleep(30 * time.Second) // let the server come up first
	check()
	t := time.NewTicker(5 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			check()
		}
	}
}
