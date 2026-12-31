package admin

// Setup by prompt (PRD 41.4.1). Every install serves its own setup skill at /SKILL.md, framework
// skills at /skills/<name>/SKILL.md and an index at /llms.txt, all with this install's address
// filled in. The screen's "Set up with AI" prompt adds ?code=XXXX-XX: for 30 minutes that code
// puts the project's write key, script, DSN and a no-login check link into the page, so the agent
// lands in the right project without signing in. Everything the code reveals is public by
// design (write keys and DSNs only send data in); the check link only says whether data arrives.

import (
	"context"
	"crypto/rand"
	"embed"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/clientip"
	"github.com/clearlookhq/clearlook/internal/scripts"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/auth"
)

//go:embed skills/*.md
var skillFiles embed.FS

// framework skills in the order /SKILL.md and /llms.txt list them
var skillNames = []struct{ Name, Says string }{
	{"nextjs", "Next.js, App Router or Pages Router"},
	{"react-vite", "React, Vue or Svelte built with Vite"},
	{"static-site", "Plain HTML, Astro, Hugo, Eleventy, Jekyll"},
	{"wordpress", "WordPress, with the plugin or without"},
	{"node-server", "Events and errors from a Node.js server"},
	{"python-server", "Events and errors from Django, Flask or FastAPI"},
	{"errors-sourcemaps", "Error tracking with any Sentry SDK, and source map upload"},
	{"uptime-and-status", "Monitors, cron heartbeats and status pages"},
	{"short-links", "Short links with click counts"},
	{"deep-links", "Links that open a mobile app at the right screen (Firebase Dynamic Links swap)"},
	{"query-and-briefs", "Asking questions from an AI app over MCP"},
	{"tracking-plan", "Keeping tracking in sync with the code: clearlook.plan.json and platform scan"},
}

const (
	setupCodeTTL   = 30 * time.Minute
	codeAlphabet   = "23456789ABCDEFGHJKMNPQRSTUVWXYZ" // no 0/O, 1/I/L
	badCodesPerIP  = 20
	badCodesWindow = 10 * time.Minute
)

func (a *API) aiOn(ctx context.Context) bool { return a.AIEnabled == nil || a.AIEnabled(ctx) }

func (a *API) base() string { return strings.TrimSuffix(a.BaseURL, "/") }

func (a *API) skillText(name string) (string, bool) {
	b, err := skillFiles.ReadFile("skills/" + name + ".md")
	if err != nil {
		return "", false
	}
	return strings.ReplaceAll(string(b), "{{BASE}}", a.base()), true
}

func markdown(w http.ResponseWriter, body string, private bool) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if private {
		w.Header().Set("Cache-Control", "no-store")
	} else {
		w.Header().Set("Cache-Control", "public, max-age=300")
	}
	w.Write([]byte(body))
}

// skillMD: GET /SKILL.md, with the project block when ?code= is a live setup code
func (a *API) skillMD(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !a.aiOn(ctx) {
		http.NotFound(w, r)
		return
	}
	body, _ := a.skillText("SKILL")
	var list strings.Builder
	for _, s := range skillNames {
		fmt.Fprintf(&list, "- [%s](%s/skills/%s/SKILL.md): %s\n", s.Name, a.base(), s.Name, s.Says)
	}
	body = strings.Replace(body, "{{SKILLS}}", strings.TrimRight(list.String(), "\n"), 1)
	block, private := "", false
	if code := r.URL.Query().Get("code"); code != "" {
		private = true
		block = a.codeBlock(ctx, code, clientIP(r))
	}
	markdown(w, strings.Replace(body, "{{PROJECT}}", block, 1), private)
}

// setupMD: GET /setup.md, the steps a coding agent follows (go-to-market PRD 2, S-1); ?code= fills
// in the project the same way /SKILL.md does
func (a *API) setupMD(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !a.aiOn(ctx) {
		http.NotFound(w, r)
		return
	}
	body, _ := a.skillText("setup")
	var list strings.Builder
	for _, s := range skillNames[:6] {
		fmt.Fprintf(&list, "- [%s](%s/skills/%s/SKILL.md): %s\n", s.Name, a.base(), s.Name, s.Says)
	}
	body = strings.Replace(body, "{{SKILLS}}", strings.TrimRight(list.String(), "\n"), 1)
	block, private := "", false
	if code := r.URL.Query().Get("code"); code != "" {
		private = true
		block = a.codeBlock(ctx, code, clientIP(r))
	}
	markdown(w, strings.Replace(body, "{{PROJECT}}", block, 1), private)
}

// frameworkSkill: GET /skills/{name}/SKILL.md
func (a *API) frameworkSkill(w http.ResponseWriter, r *http.Request) {
	if !a.aiOn(r.Context()) {
		http.NotFound(w, r)
		return
	}
	name := r.PathValue("name")
	for _, s := range skillNames {
		if s.Name == name {
			body, _ := a.skillText(name)
			markdown(w, body, false)
			return
		}
	}
	http.NotFound(w, r)
}

// llmsTxt: GET /llms.txt, the index of the markdown pages
func (a *API) llmsTxt(w http.ResponseWriter, r *http.Request) {
	if !a.aiOn(r.Context()) {
		http.NotFound(w, r)
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Clearlook\n\n> Privacy-first web and product analytics, error tracking, uptime, status pages and short links, served by this install at %s.\n\n", a.base())
	fmt.Fprintf(&b, "## Setup\n\n- [Setup skill](%s/SKILL.md): adding Clearlook to an app and confirming data arrives\n\n## Framework skills\n\n", a.base())
	for _, s := range skillNames {
		fmt.Fprintf(&b, "- [%s](%s/skills/%s/SKILL.md): %s\n", s.Name, a.base(), s.Name, s.Says)
	}
	fmt.Fprintf(&b, "\n## AI apps\n\n- MCP server: %s/mcp (OAuth sign-in when an app connects)\n", a.base())
	if a.Shared {
		b.WriteString("\n## Pricing and limits\n\n- [Pricing](https://clearlook.dev/pricing): free; 100,000 events a month per team; what happens at each limit; 30 days of detail and 13 months of daily totals; free to self-host\n- [pricing.json](https://clearlook.dev/pricing.json): the same, machine-readable\n")
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.Write([]byte(b.String()))
}

// makeSetupCode: POST /api/projects/{id}/setup-code → {code, expires_at, prompt}
func (a *API) makeSetupCode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	pid := intPath(r, "id")
	who := a.who(r)
	if _, err := a.snippetKeyFor(ctx, pid, who.UserID); err != nil {
		send(w, 500, bad("internal", "The key could not be read."))
		return
	}
	if a.DSNKey != nil {
		a.DSNKey(ctx, pid) // so the page the code opens carries the error DSN too
	}
	code := newSetupCode()
	exp := time.Now().Add(setupCodeTTL)
	a.db().ExecContext(ctx, `DELETE FROM setup_codes WHERE expires_at < ?`, now())
	if _, err := a.db().ExecContext(ctx, `INSERT INTO setup_codes (code_hash, project_id, created_by, created_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
		auth.Sha(normCode(code)), pid, who.UserID, now(), ts(exp)); err != nil {
		send(w, 500, bad("internal", "The code could not be made. Try again."))
		return
	}
	audit("setup_code", "project_id", pid, "user_id", who.UserID)
	send(w, 200, map[string]any{"code": code, "expires_at": ts(exp), "prompt": SetupPrompt(a.base(), code)})
}

// SetupPrompt is the one line people paste into their AI tool
func SetupPrompt(base, code string) string {
	p := "Set up Clearlook in this app by following " + base + "/setup.md"
	if code != "" {
		p += "?code=" + url.QueryEscape(code)
	}
	return p
}

// snippetKeyFor returns the project's live snippet key, making one when there is none
func (a *API) snippetKeyFor(ctx context.Context, pid, uid int64) (string, error) {
	var key string
	a.db().QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.snippet_key'), '') FROM projects WHERE id = ?`, pid).Scan(&key)
	if key != "" {
		var live int
		a.db().QueryRowContext(ctx, `SELECT count(*) FROM api_keys WHERE project_id = ? AND kind = 'write' AND revoked_at IS NULL AND key_hash = ?`, pid, auth.Sha(key)).Scan(&live)
		if live > 0 {
			return key, nil
		}
	}
	return a.snippetKey(ctx, pid, uid)
}

func newSetupCode() string {
	b := make([]byte, 6)
	rand.Read(b)
	out := make([]byte, 0, 7)
	for i, c := range b {
		if i == 4 {
			out = append(out, '-')
		}
		out = append(out, codeAlphabet[int(c)%len(codeAlphabet)])
	}
	return string(out)
}

func normCode(c string) string {
	return strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(c)))
}

// failed code lookups per IP, so codes cannot be guessed by walking the space
var badCodes = struct {
	sync.Mutex
	m map[string][]time.Time
}{m: map[string][]time.Time{}}

func codeBlocked(ip string, fail bool) bool {
	badCodes.Lock()
	defer badCodes.Unlock()
	cut := time.Now().Add(-badCodesWindow)
	keep := badCodes.m[ip][:0]
	for _, t := range badCodes.m[ip] {
		if t.After(cut) {
			keep = append(keep, t)
		}
	}
	if fail {
		keep = append(keep, time.Now())
	}
	if len(keep) == 0 {
		delete(badCodes.m, ip)
	} else {
		badCodes.m[ip] = keep
	}
	return len(keep) >= badCodesPerIP
}

// clientIP is the address the request came from; forwarding headers count only from a trusted proxy
func clientIP(r *http.Request) string { return clientip.Of(r) }

// codeBlock is the "This project" section for a live code, or a line saying the code did not work
func (a *API) codeBlock(ctx context.Context, code, ip string) string {
	const stale = "## This project\n\nThe code in this link has expired or is not valid. Codes last 30 minutes; a new one comes from Connect your site › Set up with AI at %s. The steps below still apply.\n\n"
	if codeBlocked(ip, false) {
		return fmt.Sprintf(stale, a.base())
	}
	var pid int64
	var name, site string
	err := a.db().QueryRowContext(ctx, `SELECT p.id, p.name, coalesce(json_extract(p.settings, '$.site_url'), '') FROM setup_codes c JOIN projects p ON p.id = c.project_id WHERE c.code_hash = ? AND c.expires_at > ?`,
		auth.Sha(normCode(code)), now()).Scan(&pid, &name, &site)
	if err != nil {
		codeBlocked(ip, true)
		return fmt.Sprintf(stale, a.base())
	}
	key, err := a.snippetKeyFor(ctx, pid, 0)
	if err != nil {
		return fmt.Sprintf(stale, a.base())
	}
	var b strings.Builder
	fmt.Fprintf(&b, "## This project\n\nThis link belongs to the project **%s**", name)
	if site != "" {
		fmt.Fprintf(&b, " (%s)", site)
	}
	b.WriteString(". Its values, all public by design:\n\n")
	fmt.Fprintf(&b, "- Write key: `%s`\n", key)
	fmt.Fprintf(&b, "- Script for the `<head>` of every page: `%s`\n", scripts.Tag(a.base(), key, a.flagAttrs(ctx, pid)...))
	var dsnKey string
	a.db().QueryRowContext(ctx, `SELECT public_key FROM dsn_keys WHERE project_id = ? AND revoked_at IS NULL ORDER BY created_at LIMIT 1`, pid).Scan(&dsnKey)
	if u, err := url.Parse(a.base()); err == nil && dsnKey != "" {
		fmt.Fprintf(&b, "- Error DSN for any Sentry SDK: `%s://%s@%s/%d`\n", u.Scheme, dsnKey, u.Host, pid)
	}
	fmt.Fprintf(&b, "- Check, no sign-in: `GET %s/api/install/%s` answers `{\"receiving\": true}` once the first event has arrived. The person who sent this link is watching the same check on their screen.\n\n", a.base(), a.installToken(ctx, pid))
	return b.String()
}

// SnippetKeyFor is snippetKeyFor for other packages (the Cloudflare collector hands it on)
func (a *API) SnippetKeyFor(ctx context.Context, pid, uid int64) (string, error) {
	return a.snippetKeyFor(ctx, pid, uid)
}
