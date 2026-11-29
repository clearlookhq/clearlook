package shares

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/query"
	"github.com/clearlookhq/clearlook/internal/store"
)

/* Badges and a live widget (Databuddy PRD DD-8), from a public link only (a password link never
 * shows here): a growth loop for READMEs and landing pages.
 *
 *   /badge/{token}.svg?show=live|visitors   an image: "12 here now" or "visitors 30d | 1.2k";
 *                                          READMEs can't run scripts, so an SVG, cached a minute
 *   /widget/{token}                         a small pill for any page, in an iframe, refreshed
 *                                          every 30 seconds ("12 people here now")
 *   /api/share/{token}/live                 the numbers, JSON
 *
 * Only two aggregates leave: people in the last 5 minutes and visitors in the last 30 days. */

type counts struct {
	Live     int `json:"live"`
	Visitors int `json:"visitors_30d"`
}

var (
	countMu    sync.Mutex
	countCache = map[int64]struct {
		at time.Time
		c  counts
	}{}
)

func (a *API) counts(ctx context.Context, project int64) (counts, error) {
	countMu.Lock()
	if c, ok := countCache[project]; ok && time.Since(c.at) < time.Minute {
		countMu.Unlock()
		return c.c, nil
	}
	countMu.Unlock()
	ask := func(raw string) ([]store.Row, error) {
		spec, err := query.Parse([]byte(raw))
		if err != nil {
			return nil, err
		}
		spec.RolledUntil, spec.RolledTZ = query.Rolled(a.DB, project, "production")
		plans, err := query.Compile(spec, store.Scope{ProjectID: project, Environment: "production"})
		if err != nil {
			return nil, err
		}
		res, err := a.Events.Query(ctx, plans, store.Limits{Timeout: 10 * time.Second, MaxRows: 2000})
		if err != nil || len(res) == 0 {
			return nil, err
		}
		return res[0], nil
	}
	var c counts
	live, err := ask(`{"kind":"web_live"}`)
	if err != nil {
		slog.Warn("shares: live count", "project_id", project, "err", err)
		return c, err
	}
	if len(live) > 0 {
		c.Live = toInt(live[0]["visitors"])
	}
	now := time.Now().UTC()
	ov, err := ask(fmt.Sprintf(`{"kind":"web_overview","range":{"from":%q,"to":%q,"timezone":"UTC"}}`, now.AddDate(0, 0, -30).Format(time.RFC3339), now.Format(time.RFC3339)))
	if err == nil && len(ov) > 0 {
		c.Visitors = toInt(ov[0]["visitors"])
	}
	countMu.Lock()
	countCache[project] = struct {
		at time.Time
		c  counts
	}{time.Now(), c}
	countMu.Unlock()
	return c, nil
}

func toInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case int64:
		return int(x)
	case uint64:
		return int(x)
	case float64:
		return int(x)
	case json.Number:
		n, _ := x.Int64()
		return int(n)
	}
	var n int
	fmt.Sscan(fmt.Sprint(v), &n)
	return n
}

// Short writes 1234 as 1.2k and 1234567 as 1.2M
func Short(n int) string {
	switch {
	case n >= 1_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "M"
	case n >= 10_000:
		return fmt.Sprintf("%dk", n/1000)
	case n >= 1000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e3), ".0") + "k"
	}
	return fmt.Sprint(n)
}

// public is the link when it has no password; anything else is a plain 404 (no hint it exists)
func (a *API) public(w http.ResponseWriter, r *http.Request, tok string) *link {
	l, err := a.find(r.Context(), tok)
	if err != nil || l.pwHash != "" {
		http.Error(w, "not found", 404)
		return nil
	}
	return l
}

func (a *API) mountBadges(mux *http.ServeMux) {
	mux.HandleFunc("GET /badge/{file}", a.badge)
	mux.HandleFunc("GET /widget/{token}", a.widget)
	mux.HandleFunc("GET /api/share/{token}/live", func(w http.ResponseWriter, r *http.Request) {
		l := a.public(w, r, r.PathValue("token"))
		if l == nil {
			return
		}
		c, err := a.counts(r.Context(), l.projectID)
		if err != nil {
			send(w, 503, problem("unavailable", "Try again in a minute."))
			return
		}
		w.Header().Set("Access-Control-Allow-Origin", "*")
		send(w, 200, c)
	})
}

// textWidth approximates Verdana 11px, as shields-style badges do
func textWidth(s string) int {
	w := 0.0
	for _, c := range s {
		switch {
		case strings.ContainsRune("il.,:;|!'", c):
			w += 3.5
		case c == ' ':
			w += 3.9
		case c >= 'A' && c <= 'Z', c == 'm', c == 'w', c == 'M', c == 'W':
			w += 8.4
		default:
			w += 6.8
		}
	}
	return int(w + 0.5)
}

func (a *API) badge(w http.ResponseWriter, r *http.Request) {
	tok, ok := strings.CutSuffix(r.PathValue("file"), ".svg")
	if !ok {
		http.Error(w, "not found", 404)
		return
	}
	l := a.public(w, r, tok)
	if l == nil {
		return
	}
	c, err := a.counts(r.Context(), l.projectID)
	label, value, colour := "here now", Short(c.Live), "#2563eb"
	if r.URL.Query().Get("show") == "visitors" {
		label, value, colour = "visitors 30d", Short(c.Visitors), "#18181b"
	}
	if err != nil {
		value = "?"
	}
	lw, vw := textWidth(label)+20, textWidth(value)+20
	if r.URL.Query().Get("show") != "visitors" {
		lw += 10 // room for the live dot
	}
	total := lw + vw
	dot := ""
	tx := lw / 2
	if r.URL.Query().Get("show") != "visitors" {
		dot = `<circle cx="11" cy="10" r="3.5" fill="#22c55e"/>`
		tx = (lw + 10) / 2
	}
	w.Header().Set("Content-Type", "image/svg+xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=60, s-maxage=60")
	w.Header().Set("X-Robots-Tag", "noindex")
	fmt.Fprintf(w, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="20" role="img" aria-label="%s: %s"><title>%s: %s</title>
<clipPath id="r"><rect width="%d" height="20" rx="4"/></clipPath>
<g clip-path="url(#r)"><rect width="%d" height="20" fill="#3f3f46"/><rect x="%d" width="%d" height="20" fill="%s"/></g>%s
<g fill="#fff" text-anchor="middle" font-family="Verdana,Geneva,DejaVu Sans,sans-serif" font-size="11"><text x="%d" y="14">%s</text><text x="%d" y="14">%s</text></g></svg>`,
		total, html.EscapeString(label), value, html.EscapeString(label), value, total, lw, lw, vw, colour, dot, tx, html.EscapeString(label), lw+vw/2, value)
}

func (a *API) widget(w http.ResponseWriter, r *http.Request) {
	tok := r.PathValue("token")
	l := a.public(w, r, tok)
	if l == nil {
		return
	}
	dark := r.URL.Query().Get("theme") == "dark"
	bg, fg, ring := "#ffffff", "#18181b", "rgba(0,0,0,0.08)"
	if dark {
		bg, fg, ring = "#18181b", "#fafafa", "rgba(255,255,255,0.12)"
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors *")
	w.Header().Del("X-Frame-Options")
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><meta name="robots" content="noindex"><title>Live visitors</title>
<style>html,body{margin:0;background:transparent}body{padding:2px 3px;font:500 13px/1 system-ui,-apple-system,Segoe UI,sans-serif}
a{display:inline-flex;align-items:center;gap:8px;height:30px;padding:0 12px;border-radius:999px;background:%s;color:%s;box-shadow:0 0 0 1px %s,0 1px 2px rgba(0,0,0,.06);text-decoration:none;font-variant-numeric:tabular-nums;white-space:nowrap}
i{width:7px;height:7px;border-radius:50%%;background:#22c55e;box-shadow:0 0 0 3px rgba(34,197,94,.18)}
@media (prefers-reduced-motion:no-preference){i{animation:p 2s ease-in-out infinite}}@keyframes p{50%%{box-shadow:0 0 0 5px rgba(34,197,94,.05)}}</style>
<a href="%s/share/%s" target="_blank" rel="noopener"><i></i><span id="n">…</span></a>
<script>var n=document.getElementById('n');function t(){fetch('/api/share/%s/live').then(function(r){return r.json()}).then(function(c){var v=c.live||0;n.textContent=v+(v===1?' person':' people')+' here now'}).catch(function(){})}t();setInterval(t,30000)</script>`,
		bg, fg, ring, strings.TrimSuffix(a.BaseURL, "/"), html.EscapeString(tok), html.EscapeString(tok))
}
