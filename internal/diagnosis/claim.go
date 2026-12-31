package diagnosis

import (
	"context"
	"database/sql"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/publicsuffix"
)

/* ─────────────────────────────────────────────────────────
 * WHOSE SITE, AND WHAT PEOPLE SAY
 *   claim   a project proves a site is its own without the script: a
 *           line in DNS, a tag on the homepage or a small file, each
 *           carrying the project's key. The key is no secret; only
 *           the owner can put it there
 *   said    "this is wrong", "this is intentional", "this helped":
 *           counted by finding and day, never by who
 * ───────────────────────────────────────────────────────── */

const proofTag = "clearlook-site"

// proof is the address a project says is its own, and the key that would prove it
func (p *Public) proof(ctx context.Context, pid int64) (host, key string) {
	var site string
	p.DB.QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.site_url'), ''), coalesce(json_extract(settings, '$.snippet_key'), '') FROM projects WHERE id = ? AND json_extract(settings, '$.demo') IS NULL`, pid).Scan(&site, &key)
	if host, why := PublicHost(site); why == "" {
		return host, key
	}
	return "", ""
}

// claimed is the site a project proved is its own, while it still is the project's site
func (p *Public) claimed(ctx context.Context, pid int64) (string, bool) {
	var host string
	p.DB.QueryRowContext(ctx, `SELECT claimed FROM diagnosis_sites WHERE project_id = ?`, pid).Scan(&host)
	site, _ := p.proof(ctx, pid)
	return site, host != "" && host == site
}

func (p *Public) claim(w http.ResponseWriter, r *http.Request) {
	ctx, pid := r.Context(), pidOf(r)
	if !p.On {
		no(w, refuse("off"))
		return
	}
	host, key := p.proof(ctx, pid)
	if host == "" || key == "" {
		fail(w, 400, "no_site", "Add your site's address first, under Connect your site.")
		return
	}
	now, turn := p.now(), "claim|"+network(r)
	p.mu.Lock()
	p.forget(now)
	full := !p.Loose && since(p.hits[turn], now.Add(-time.Hour)) >= 20
	if !full {
		p.hits[turn] = append(p.hits[turn], now)
	}
	p.mu.Unlock()
	if full {
		no(w, refuse("too_many"))
		return
	}
	how := p.proven(ctx, host, key)
	if how == "" {
		fail(w, 409, "not_yet", "We looked for it just now and didn't find it. A change to DNS can take up to an hour to show.")
		return
	}
	at := now.Format(time.RFC3339)
	if _, err := p.DB.ExecContext(ctx, `INSERT INTO diagnosis_sites (project_id, claimed, claimed_at, updated_at) VALUES (?, ?, ?, ?) ON CONFLICT (project_id) DO UPDATE SET claimed = excluded.claimed, claimed_at = excluded.claimed_at`, pid, host, at, at); err != nil {
		fail(w, 500, "internal", "That didn't save. Try again.")
		return
	}
	slog.Info("audit", "action", "site_claimed", "project_id", pid, "host", host, "how", how)
	p.mine(w, r)
}

// proven looks in the three places; which one it was, or ""
func (p *Public) proven(ctx context.Context, host, key string) string {
	ctx, stop := context.WithTimeout(ctx, 20*time.Second)
	defer stop()
	want := proofTag + "=" + key
	ask := p.txt
	if ask == nil {
		ask = func(ctx context.Context, name string) ([]string, error) {
			return net.DefaultResolver.LookupTXT(ctx, name)
		}
	}
	names := []string{host}
	if d, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil && d != host {
		// the domain's own record speaks for its subdomains. Never for name.vercel.app: there the
		// "domain" is the name itself
		names = append(names, d)
	}
	for _, n := range names {
		if all, err := ask(ctx, n+"."); err == nil {
			for _, t := range all {
				if strings.TrimSpace(t) == want {
					return "dns"
				}
			}
		}
	}
	from := p.origin(host)
	// a file or a tag must be on this very site: a redirect elsewhere proves nothing here
	here := func(f *Fetched) bool {
		h, why := p.ended(hostName(f.URL))
		return f.OK() && why == "" && h == host
	}
	if f := p.Check.Fetch.Get(ctx, from+"/"+proofTag+".txt"); here(f) && !f.HTML() && strings.TrimSpace(string(f.Body)) == key {
		return "file"
	}
	if f := p.Check.Fetch.Get(ctx, from+"/"); here(f) && f.HTML() && tagged(string(f.Body), key) {
		return "tag"
	}
	return ""
}

// tagged: the head of the page carries <meta name="clearlook-site" content="key">. Only the head: a
// comment someone left further down is not the owner speaking
func tagged(body, key string) bool {
	z := html.NewTokenizer(strings.NewReader(body))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return false
		case html.StartTagToken, html.SelfClosingTagToken:
			t := z.Token()
			if t.Data == "body" {
				return false
			}
			if t.Data != "meta" {
				continue
			}
			a := map[string]string{}
			for _, x := range t.Attr {
				a[x.Key] = x.Val
			}
			if strings.EqualFold(a["name"], proofTag) && a["content"] == key {
				return true
			}
		case html.EndTagToken:
			if z.Token().Data == "head" {
				return false
			}
		}
	}
}

/* ── what people say about a finding ── */

var sayings = []string{"wrong", "intentional", "helped"}

func (p *Public) said(w http.ResponseWriter, r *http.Request) {
	host, ok := p.hostIn(w, r)
	if !ok {
		return
	}
	var b struct{ Finding, Said string }
	readJSON(r, &b)
	if !contains(sayings, b.Said) || (b.Finding != "report" && R.Check(b.Finding).ID == "") {
		fail(w, 400, "invalid", "That isn't something we can note.")
		return
	}
	now, turn := p.now(), "said|"+network(r)
	p.mu.Lock()
	p.forget(now)
	full := !p.Loose && since(p.hits[turn], now.Add(-time.Hour)) >= 30
	if !full {
		p.hits[turn] = append(p.hits[turn], now)
	}
	p.mu.Unlock()
	if full {
		no(w, refuse("too_many"))
		return
	}
	if v := p.view(r.Context(), host); v.State != "ok" { // only about a report that is there
		fail(w, 404, "not_found", "There is no report for this site.")
		return
	}
	note(r.Context(), p.DB, now, b.Finding, b.Said, host)
	send(w, 200, map[string]any{"ok": true})
}

// note counts one more. The site is only kept with "wrong", so that we can go and look
func note(ctx context.Context, db *sql.DB, at time.Time, finding, said, host string) {
	if said != "wrong" {
		host = ""
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO diagnosis_said (day, finding, said, host, n) VALUES (?, ?, ?, ?, 1) ON CONFLICT DO UPDATE SET n = n + 1`, at.Format("2006-01-02"), finding, said, host); err != nil {
		slog.Error("diagnosis: what someone said", "err", err)
	}
}
