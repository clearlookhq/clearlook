package links

import (
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

/* ─────────────────────────────────────────────────────────
 * THE INSTALL A LINK LED TO (Deep Links PRD DL-8)
 *   POST /api/mobile/v1/links/resolve-install
 *     {"referrer": "lnk_….<click>", "click_ts": <Play's click time>}
 *   with the app's key. The server checks the link is the key's
 *   project's, the click is one it counted (when it can read events),
 *   and the click is under 90 days old; then answers the link like
 *   GET /api/mobile/v1/link, plus "first": false when the same click
 *   was already used (replay: still opened, counted once)
 * ───────────────────────────────────────────────────────── */

var clickRe = regexp.MustCompile(`^[a-z0-9]{8,40}$`)

const referrerLife = 90 * 24 * time.Hour

func (a *API) resolveInstall(w http.ResponseWriter, r *http.Request) {
	p, ok := a.keyProject(w, r)
	if !ok {
		return
	}
	var in struct {
		Referrer string `json:"referrer"`
		ClickTS  int64  `json:"click_ts"`
	}
	json.NewDecoder(io.LimitReader(r.Body, 4<<10)).Decode(&in)
	tok := in.Referrer
	if i := strings.Index(tok, "cl_link="); i >= 0 {
		tok = tok[i+len("cl_link="):]
		tok, _, _ = strings.Cut(tok, "&")
	}
	id, click, _ := strings.Cut(tok, ".")
	if !strings.HasPrefix(id, "lnk_") || !clickRe.MatchString(click) {
		send(w, 400, problem("invalid_referrer", "Send referrer: the cl_link value from Google Play's install referrer (lnk_….<click>).", "referrer"))
		return
	}
	l, err := scanLink(a.db().QueryRowContext(r.Context(), `SELECT `+linkCols+` FROM links WHERE id = ? AND deleted_at IS NULL`, id))
	if err != nil || l.ProjectID != p || l.Status == "paused" {
		send(w, 404, problem("not_found", "That link is not one of this app's links."))
		return
	}
	// DL-9: an iPhone only brings a link this way when its app opted in (the copy on the iPhone page)
	if strings.Contains(r.Header.Get("X-Clearlook-Sdk"), "ios/") {
		var app *App
		if l.App != nil {
			app = a.S.appsNow().get(l.App.AppID)
		}
		if app == nil || !app.IOSDeferral {
			send(w, 403, problem("ios_deferral_off", "iPhone installs from a link are off for this app. Turn them on in Links › App links › Edit."))
			return
		}
	}
	// Play keeps a referrer 90 days; an older click is not this install's
	if in.ClickTS > 0 && time.Since(time.Unix(in.ClickTS, 0)) > referrerLife {
		send(w, 410, problem("expired", "That click is over 90 days old."))
		return
	}
	// the click must be one this server counted, when the events can be read
	if a.Events != nil {
		rows := a.q(r, `SELECT 1 AS one FROM events WHERE project_id = ? AND event IN ('$link_click', '$link_store') AND timestamp >= ?
			AND json_extract_string(properties, '$."$click_id"') = ? LIMIT 1`, uint64(p), now().Add(-referrerLife), click)
		if len(rows) == 0 {
			// the click may still be in the 2 s buffer: only a click older than a minute must be there
			if in.ClickTS > 0 && time.Since(time.Unix(in.ClickTS, 0)) > time.Minute {
				send(w, 404, problem("unknown_click", "This server has no record of that click."))
				return
			}
		}
	}
	t := iso(now())
	a.db().ExecContext(r.Context(), `INSERT INTO link_installs (click_id, link_id, project_id, first_at, last_at) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(click_id) DO UPDATE SET uses = uses + 1, last_at = excluded.last_at`, click, l.ID, p, t, t)
	var uses int
	a.db().QueryRowContext(r.Context(), `SELECT uses FROM link_installs WHERE click_id = ?`, click).Scan(&uses)
	out := a.linkAnswer(r, l)
	out["click_id"] = click
	out["deferred"] = true
	out["first"] = uses <= 1
	if uses <= 1 {
		a.S.installed(p, l, click, r.Header.Get("X-Clearlook-Sdk"), t)
	}
	send(w, 200, out)
}
