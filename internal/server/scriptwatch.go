package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/scripts"
)

// LatestGrace is how long after a start latest/w.js may still be an older shipped release: a CDN in
// front keeps the last one cached for hours (Cloudflare held it 4 h), and that file is genuine.
const LatestGrace = 6 * time.Hour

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
	// every w.js ever shipped: during LatestGrace, latest may still be one of these (a cached copy)
	shipped := map[string]bool{}
	for _, list := range m {
		if sum := list["w.js"]; sum != "" {
			shipped[sum] = true
		}
	}
	started := time.Now()
	client := &http.Client{Timeout: 15 * time.Second}
	PurgeLatest(ctx, client, publicBase)
	check := func() {
		var problems []string
		// fetch returns the file's hash, or ok false when it could not be read in full (a slow or cut
		// download is uptime's business, never a changed script)
		fetch := func(key string) (code int, got string, off bool, ok bool) {
			req, _ := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(publicBase, "/")+"/s/"+key, nil)
			req.Header.Set("Cache-Control", "no-cache")
			res, err := client.Do(req)
			if err != nil {
				return 0, "", false, false
			}
			defer res.Body.Close()
			b, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
			if err != nil || (res.ContentLength >= 0 && int64(len(b)) != res.ContentLength) {
				return res.StatusCode, "", false, false
			}
			return res.StatusCode, scripts.SRI(b), strings.HasPrefix(string(b), "/* Clearlook is paused"), true
		}
		wrong := func(key, sum string) bool {
			code, got, off, ok := fetch(key)
			if !ok {
				return false
			}
			if key == "latest/w.js" && got != sum && shipped[got] && time.Since(started) < LatestGrace {
				return false // an older genuine release, still cached in front: it updates on its own
			}
			return code == 404 || (code == 200 && !off && got != sum)
		}
		for key, sum := range want {
			// a file counts as wrong only when a second fetch a moment later agrees
			if wrong(key, sum) {
				time.Sleep(2 * time.Second)
				if wrong(key, sum) {
					problems = append(problems, key)
				}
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

// PurgeLatest asks Cloudflare to drop its cached /s/latest/w.js, so a new release reaches every site
// at once instead of after the edge cache runs out. Needs CLOUDFLARE_ZONE_ID and CLOUDFLARE_PURGE_TOKEN
// (a token with only Zone › Cache Purge); without them nothing is sent.
func PurgeLatest(ctx context.Context, client *http.Client, publicBase string) {
	zone, token := strings.TrimSpace(os.Getenv("CLOUDFLARE_ZONE_ID")), strings.TrimSpace(os.Getenv("CLOUDFLARE_PURGE_TOKEN"))
	if zone == "" || token == "" || publicBase == "" {
		return
	}
	body, _ := json.Marshal(map[string][]string{"files": {strings.TrimSuffix(publicBase, "/") + "/s/latest/w.js"}})
	req, _ := http.NewRequestWithContext(ctx, "POST", fmt.Sprintf("https://api.cloudflare.com/client/v4/zones/%s/purge_cache", zone), bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		slog.Warn("script: cloudflare purge", "err", err)
		return
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		slog.Warn("script: cloudflare purge", "status", res.StatusCode)
		return
	}
	slog.Info("script: cloudflare purged latest/w.js")
}
