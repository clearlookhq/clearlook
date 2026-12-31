package diagnosis

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * SITES YOU LOOK AFTER (DC-24)
 *   Someone who builds sites for others names up to a hundred of them,
 *   here or with an API key, and gets one line for each and a link to
 *   send. The report behind the link carries their name, not ours.
 *
 *   It is the public check, so the same things hold: only what anyone
 *   can see from outside, an owner who asked to be left alone is left
 *   alone, and the words of the pages are dropped after 30 days. Nobody
 *   proves to be a person here, so a project has a day's allowance.
 * ───────────────────────────────────────────────────────── */

const (
	clientsMost = 100
	clientsCall = 25 // in one request
	clientsDay  = 50 // checks a project may ask for in a day
)

type clientSite struct {
	Host  string `json:"host"`
	Token string `json:"token"`
	State string `json:"state"` // none | checking | ok | refused
	Title string `json:"title,omitempty"`
	Good  bool   `json:"good,omitempty"` // nothing worth more than a small thing
	Fixes int    `json:"fixes"`
	RanAt string `json:"ran_at,omitempty"`
	Why   string `json:"why,omitempty"`
}

func (p *Public) clients(w http.ResponseWriter, r *http.Request) {
	ctx, pid := r.Context(), pidOf(r)
	if !p.On {
		send(w, 200, map[string]any{"on": false})
		return
	}
	var by string
	p.DB.QueryRowContext(ctx, `SELECT agency FROM diagnosis_sites WHERE project_id = ?`, pid).Scan(&by)
	list := []clientSite{}
	rows, err := p.DB.QueryContext(ctx, `SELECT host, token FROM client_sites WHERE project_id = ? ORDER BY added_at DESC, host LIMIT ?`, pid, clientsMost)
	if err != nil {
		fail(w, 500, "internal", "Something went wrong. Try again.")
		return
	}
	for rows.Next() {
		var c clientSite
		rows.Scan(&c.Host, &c.Token)
		list = append(list, c)
	}
	rows.Close()
	for i := range list {
		c := &list[i]
		v := p.view(ctx, c.Host)
		c.State = v.State
		if v.Refused != nil {
			c.Why = v.Refused.Message
		}
		if v.Report != nil {
			c.Title, c.RanAt = v.Says, v.Report.RanAt
			for _, x := range append(v.Report.Goal.flaws(), v.Report.Issues...) {
				if (x.Severity > 1 || x.Blocking) && x.Confidence != "low" {
					c.Fixes++
				}
			}
			c.Good = c.Fixes == 0 && v.Report.Verdict.Cause == "" && v.Report.Verdict.State != "unreachable" && v.Report.Verdict.State != "blocked_check"
		}
	}
	send(w, 200, map[string]any{"on": true, "by": by, "sites": list, "left": max(0, clientsDay-p.askedToday(r, pid)), "most": clientsMost, "at_once": clientsCall})
}

func (p *Public) askedToday(r *http.Request, pid int64) (n int) {
	p.DB.QueryRowContext(r.Context(), `SELECT count(*) FROM client_asks WHERE project_id = ? AND at > ?`, pid, p.now().Add(-24*time.Hour).UTC().Format(time.RFC3339)).Scan(&n)
	return n
}

// addClients adds sites and checks each, or checks one that is already there again
func (p *Public) addClients(w http.ResponseWriter, r *http.Request) {
	ctx, pid := r.Context(), pidOf(r)
	if !p.On {
		no(w, refuse("off"))
		return
	}
	var b struct {
		Sites []string `json:"sites"`
		By    *string  `json:"by"` // the name the reports come from
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&b) != nil {
		fail(w, 400, "invalid_json", "Send sites as a list of addresses.")
		return
	}
	if len(b.Sites) > clientsCall {
		fail(w, 400, "too_many", fmt.Sprintf("Add up to %d sites at a time.", clientsCall))
		return
	}
	var hosts []string
	for _, x := range b.Sites {
		if strings.TrimSpace(x) == "" {
			continue
		}
		h, why := PublicHost(x)
		if why != "" {
			fail(w, 400, "invalid_site", "“"+clip(x, 60)+"” isn't a public website. Try something like example.com.")
			return
		}
		if !contains(hosts, h) {
			hosts = append(hosts, h)
		}
	}
	if b.By != nil {
		if _, err := p.DB.ExecContext(ctx, `INSERT INTO diagnosis_sites (project_id, agency) VALUES (?, ?) ON CONFLICT (project_id) DO UPDATE SET agency = excluded.agency`, pid, clip(strings.Join(strings.Fields(*b.By), " "), 60)); err != nil {
			fail(w, 500, "internal", "Something went wrong. Try again.")
			return
		}
	}
	now := p.now().UTC()
	type answer struct {
		Host  string `json:"host"`
		State string `json:"state"` // started | kept | refused
		Why   string `json:"why,omitempty"`
	}
	out := []answer{}
	for _, h := range hosts {
		var n, had int
		p.DB.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN host = ? THEN 1 END) FROM client_sites WHERE project_id = ?`, h, pid).Scan(&n, &had)
		if had == 0 {
			if n >= clientsMost {
				out = append(out, answer{h, "refused", fmt.Sprintf("You look after %d sites already. Remove one first.", clientsMost)})
				continue
			}
			t := make([]byte, 16)
			rand.Read(t)
			if _, err := p.DB.ExecContext(ctx, `INSERT INTO client_sites (project_id, host, token, added_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`, pid, h, base64.RawURLEncoding.EncodeToString(t), now.Format(time.RFC3339)); err != nil {
				out = append(out, answer{h, "refused", "Something went wrong. Try again."})
				continue
			}
		}
		if row := p.row(ctx, h); had == 0 && row.found && row.fresh(p.now()) {
			out = append(out, answer{Host: h, State: "kept"})
			continue
		}
		if p.askedToday(r, pid) >= clientsDay {
			out = append(out, answer{h, "refused", fmt.Sprintf("That is the day's %d checks. Ask for this one tomorrow.", clientsDay)})
			continue
		}
		if x := p.beginFor(ctx, h, fmt.Sprint("project ", pid)); x != nil {
			out = append(out, answer{h, "refused", x.Message})
			continue
		}
		p.DB.ExecContext(ctx, `INSERT INTO client_asks (project_id, at) VALUES (?, ?)`, pid, now.Format(time.RFC3339))
		out = append(out, answer{Host: h, State: "started"})
	}
	p.DB.ExecContext(ctx, `DELETE FROM client_asks WHERE at < ?`, now.Add(-48*time.Hour).Format(time.RFC3339))
	send(w, 200, map[string]any{"sites": out, "left": max(0, clientsDay-p.askedToday(r, pid))})
}

func (p *Public) dropClient(w http.ResponseWriter, r *http.Request) {
	if _, err := p.DB.ExecContext(r.Context(), `DELETE FROM client_sites WHERE project_id = ? AND host = ?`, pidOf(r), r.PathValue("host")); err != nil {
		fail(w, 500, "internal", "Something went wrong. Try again.")
		return
	}
	send(w, 200, map[string]bool{"ok": true})
}

// clientHost is the site behind a link, and who it comes from
func (p *Public) clientHost(r *http.Request) (host, by string) {
	p.DB.QueryRowContext(r.Context(), `SELECT c.host, coalesce(d.agency, '') FROM client_sites c LEFT JOIN diagnosis_sites d ON d.project_id = c.project_id JOIN projects j ON j.id = c.project_id WHERE c.token = ?`, r.PathValue("token")).Scan(&host, &by)
	return
}

func (p *Public) client(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", "noindex")
	w.Header().Set("Cache-Control", "no-store")
	host, by := p.clientHost(r)
	if host == "" || !p.On {
		fail(w, 404, "not_found", "This link doesn't work any more. Ask the person who sent it for a new one.")
		return
	}
	send(w, 200, map[string]any{"by": by, "view": p.view(r.Context(), host)})
}

func (p *Public) clientShot(w http.ResponseWriter, r *http.Request) {
	host, _ := p.clientHost(r)
	if host == "" || !p.On {
		http.NotFound(w, r)
		return
	}
	r.SetPathValue("host", host)
	p.shot(w, r)
}
