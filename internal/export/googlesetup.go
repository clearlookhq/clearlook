package export

import (
	"context"
	"net/http"
	"strings"
	"time"
)

/* ── Google Drive on a server with no Google client yet (PRD 39.4, BY-29) ──
 * A self-hoster registers their own OAuth client. Rather than leave that to the docs, the server's
 * owner is walked through it where Drive would be offered (Your copy, and the last onboarding
 * step), pastes the client ID and secret, and Drive is offered to every team from then on.
 * PLATFORM_GOOGLE_CLIENT_ID and _SECRET still win when they are set. */

const googleSecretKind = "instance_google_client"

// google is the Drive client in use: the environment's, else the one the owner saved here
func (e *Engine) google() Google {
	g := e.Google
	if g.Ready() || e.Meta == nil {
		return g
	}
	e.mu.Lock()
	c := e.gsaved
	e.mu.Unlock()
	if c == nil || time.Since(c.at) > time.Minute {
		c = &savedGoogle{at: time.Now()}
		var sealed []byte
		if e.Meta.QueryRow(`SELECT client_id, secret FROM instance_oauth WHERE provider = 'google'`).Scan(&c.id, &sealed) == nil && e.Sealer != nil {
			c.secret, _ = openSecret(e.Sealer, 0, googleSecretKind, sealed)
		}
		e.mu.Lock()
		e.gsaved = c
		e.mu.Unlock()
	}
	g.ClientID, g.ClientSecret = c.id, c.secret
	return g
}

type savedGoogle struct {
	id, secret string
	at         time.Time
}

// googleSetup: GET what the owner needs to make the client; PUT {client_id, client_secret} saves it
func (a *API) googleSetup(w http.ResponseWriter, r *http.Request) {
	if a.Operator == nil || !a.Operator(r) {
		send(w, 403, bad("forbidden", "Only the person who runs this server can set this up."))
		return
	}
	g := a.E.google()
	if r.Method == http.MethodGet {
		tail := ""
		if g.ClientID != "" {
			tail = g.ClientID[max(0, len(g.ClientID)-30):]
		}
		send(w, 200, map[string]any{
			"ready": g.Ready(), "from_env": a.E.Google.Ready(), "client_id_tail": tail,
			"redirect_uri": g.RedirectURL, "origin": strings.TrimSuffix(a.BaseURL, "/"), "scope": driveScope,
		})
		return
	}
	if a.E.Google.Ready() {
		send(w, 409, bad("from_env", "This server's Google client comes from its settings file. Change it there."))
		return
	}
	var in struct {
		ID     string `json:"client_id"`
		Secret string `json:"client_secret"`
	}
	if err := readJSON(r, &in); err != nil {
		send(w, 400, bad("invalid", "The form could not be read."))
		return
	}
	in.ID, in.Secret = strings.TrimSpace(in.ID), strings.TrimSpace(in.Secret)
	if !strings.HasSuffix(in.ID, ".apps.googleusercontent.com") {
		send(w, 400, bad("bad_client_id", "That isn't a Google client ID. It ends in .apps.googleusercontent.com."))
		return
	}
	if len(in.Secret) < 20 || strings.ContainsAny(in.Secret, " \n") {
		send(w, 400, bad("bad_client_secret", "That doesn't look like the client secret. Copy it from the same page as the ID."))
		return
	}
	sealed, err := sealSecret(a.E.Sealer, 0, googleSecretKind, in.Secret)
	if err != nil {
		send(w, 500, bad("internal", "The secret could not be saved. Try again."))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	if _, err := a.E.Meta.ExecContext(ctx, `INSERT INTO instance_oauth (provider, client_id, secret, updated_by, updated_at) VALUES ('google', ?, ?, ?, ?)
		ON CONFLICT (provider) DO UPDATE SET client_id = excluded.client_id, secret = excluded.secret, updated_by = excluded.updated_by, updated_at = excluded.updated_at`,
		in.ID, sealed, a.UserID(r), ts(a.E.now())); err != nil {
		send(w, 500, bad("internal", "The client could not be saved. Try again."))
		return
	}
	a.E.mu.Lock()
	a.E.gsaved = nil
	a.E.mu.Unlock()
	send(w, 200, map[string]any{"ready": true})
}
