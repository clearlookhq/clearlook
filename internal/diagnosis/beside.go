package diagnosis

import (
	"net/http"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * ONE COMPETITOR, ON THE FREE CHECK
 *   Someone who has a report names one site. We read its homepage and
 *   its robots.txt, at most once a week whoever asks, and lay the same
 *   yes and no side by side. What the checked site has on another page
 *   is said too, so nothing is called missing that we saw.
 *
 *   A site that asks not to be read, was hidden by its owner or is on
 *   Google's list of unsafe sites isn't read.
 * ───────────────────────────────────────────────────────── */

const besideHour = 10 // sites one person may lay beside others in an hour

// Beside is two homepages, for every kind of site: the page knows which kind it shows
type Beside struct {
	You  Peer                `json:"you"`
	Them Peer                `json:"them"`
	Rows map[string][]string `json:"rows"`
}

// faceOf is the checked site as the comparison shows it, with what its other pages have
func faceOf(in *Input) *Peer {
	if len(in.Pages) == 0 {
		return nil
	}
	d := &diag{in: in}
	p := faced(in.Host, &in.Pages[0], in.Now)
	if p.State != "ok" {
		return &p
	}
	v := d.view()
	for _, id := range []string{"contact", "price", "returns", "address", "hours", "phone", "follow", "give", "vouch", "app"} {
		if has, known := p.Has[id]; known && !has && v.has(id) {
			p.Elsewhere = append(p.Elsewhere, id)
		}
	}
	return &p
}

func (p *Public) beside(w http.ResponseWriter, r *http.Request) {
	host, ok := p.hostIn(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var b struct{ URL string }
	readJSON(r, &b)
	v := p.view(ctx, host)
	if v.Report == nil || v.Report.Quiet {
		fail(w, 409, "no_report", "Check this site first, then compare it.")
		return
	}
	them, why := PublicHost(b.URL)
	if why != "" {
		no(w, refuse(why))
		return
	}
	if them == host || them == v.LedTo {
		fail(w, 400, "same_site", "That is the site in this report. Name another one.")
		return
	}
	if p.hidden(ctx, them) {
		no(w, refuse("private"))
		return
	}
	you := v.Report.Face
	if you == nil { // checked before we compared
		fail(w, 409, "no_report", "This report is from before we could compare. Press Check again first.")
		return
	}
	var other Peer
	at, kept := p.Check.cached(ctx, 0, "peer:"+them, &other)
	if !kept || p.now().Sub(at) > 7*24*time.Hour || other.State == "unread" && p.now().Sub(at) > 10*time.Minute {
		now, key := p.now(), "beside|"+network(r)
		p.mu.Lock()
		p.forget(now)
		full := !p.Loose && (since(p.hits[key], now.Add(-time.Hour)) >= besideHour || since(p.hits["besides"], now.Add(-time.Hour)) >= 300)
		if !full {
			p.hits[key] = append(p.hits[key], now)
			p.hits["besides"] = append(p.hits["besides"], now)
		}
		p.mu.Unlock()
		if full {
			no(w, refuse("too_many"))
			return
		}
		if p.unsafe(ctx, them) {
			no(w, refuse("flagged"))
			return
		}
		other = p.Check.peer(ctx, them, now)
		if ctx.Err() != nil {
			return
		}
		p.Check.keep(ctx, 0, "peer:"+them, other)
	}
	send(w, 200, Beside{You: *you, Them: other, Rows: compares})
}
