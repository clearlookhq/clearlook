package notify

// Add to Slack: instead of making an incoming webhook inside Slack and pasting its address (about
// a dozen clicks), the person clicks one button, picks a channel on Slack's own page, and the
// channel is added here. Slack's OAuth with the incoming-webhook scope hands back exactly the
// webhook address a pasted one would be, so sending stays the same.
//
//   GET /api/projects/{id}/slack/install   admin: off to Slack, with a sealed state
//   GET /api/slack/callback                back from Slack: swap the code, add the channel
//
// It needs a Slack app of this server's own (SLACK_CLIENT_ID and SLACK_CLIENT_SECRET); without
// one the button is not shown and pasting a webhook works as before.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// SlackApp is this server's Slack app; empty means "Add to Slack" is off.
type SlackApp struct {
	ClientID, Secret string
	// Exchange swaps a code at Slack; nil uses slack.com (tests replace it)
	Exchange func(ctx context.Context, form url.Values) (*http.Response, error)
}

func (h *Hub) slackOn() bool { return h.Slack.ClientID != "" && h.Slack.Secret != "" }

func (h *Hub) slackRedirect() string {
	return strings.TrimSuffix(h.BaseURL, "/") + "/api/slack/callback"
}

// MountSlack adds the callback, which needs someone signed in but no project in the path.
func (h *Hub) MountSlack(mux *http.ServeMux, person func(http.HandlerFunc) http.HandlerFunc) {
	mux.HandleFunc("GET /api/slack/callback", person(h.slackCallback))
}

// state: project, person and expiry, sealed so it can be neither read nor forged
func (h *Hub) slackState(pid, uid int64) string {
	return base64.RawURLEncoding.EncodeToString(h.Sealer.Seal(fmt.Sprintf("%d|%d|%d", pid, uid, time.Now().Add(15*time.Minute).Unix())))
}

func (h *Hub) readState(s string) (pid, uid int64, ok bool) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return 0, 0, false
	}
	plain, err := h.Sealer.Open(b)
	if err != nil {
		return 0, 0, false
	}
	parts := strings.Split(plain, "|")
	if len(parts) != 3 {
		return 0, 0, false
	}
	pid, _ = strconv.ParseInt(parts[0], 10, 64)
	uid, _ = strconv.ParseInt(parts[1], 10, 64)
	exp, _ := strconv.ParseInt(parts[2], 10, 64)
	return pid, uid, time.Now().Unix() < exp
}

func (h *Hub) slackInstall(w http.ResponseWriter, r *http.Request) {
	if !h.slackOn() {
		send(w, 404, problem("not_available", "Add to Slack is not set up on this server. Paste a webhook instead."))
		return
	}
	q := url.Values{"client_id": {h.Slack.ClientID}, "scope": {"incoming-webhook"}, "redirect_uri": {h.slackRedirect()}, "state": {h.slackState(pid(r), h.who(r))}}
	http.Redirect(w, r, "https://slack.com/oauth/v2/authorize?"+q.Encode(), http.StatusFound)
}

func (h *Hub) slackCallback(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	p, uid, ok := h.readState(q.Get("state"))
	back := func(result string) {
		to := "/"
		if p > 0 {
			to = fmt.Sprintf("/p/%d/alerts?slack=%s", p, result)
		}
		http.Redirect(w, r, to, http.StatusFound)
	}
	if !ok || uid != h.who(r) {
		back("expired")
		return
	}
	if q.Get("error") != "" || q.Get("code") == "" {
		back("cancelled")
		return
	}
	form := url.Values{"client_id": {h.Slack.ClientID}, "client_secret": {h.Slack.Secret}, "code": {q.Get("code")}, "redirect_uri": {h.slackRedirect()}}
	ex := h.Slack.Exchange
	if ex == nil {
		ex = func(ctx context.Context, form url.Values) (*http.Response, error) {
			req, _ := http.NewRequestWithContext(ctx, "POST", "https://slack.com/api/oauth.v2.access", strings.NewReader(form.Encode()))
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			return client.Do(req)
		}
	}
	res, err := ex(r.Context(), form)
	if err != nil {
		back("failed")
		return
	}
	defer res.Body.Close()
	var out struct {
		OK      bool                  `json:"ok"`
		Error   string                `json:"error"`
		Team    struct{ Name string } `json:"team"`
		Webhook struct {
			Channel string `json:"channel"`
			URL     string `json:"url"`
		} `json:"incoming_webhook"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 64<<10)).Decode(&out) != nil || !out.OK {
		back("failed")
		return
	}
	hook, err := url.Parse(out.Webhook.URL)
	if err != nil || hook.Scheme != "https" || hook.Hostname() != "hooks.slack.com" {
		back("failed")
		return
	}
	name := "Slack"
	if c := strings.TrimSpace(out.Webhook.Channel); c != "" {
		name = "Slack " + c
	}
	if out.Team.Name != "" {
		name += " (" + out.Team.Name + ")"
	}
	cfg, _ := json.Marshal(map[string]any{"via": "slack_app"})
	if _, err := h.db().ExecContext(r.Context(), `INSERT INTO notify_channels (id, project_id, kind, name, config_json, secret_enc, min_severity, created_at, updated_at) VALUES (?, ?, 'slack_webhook', ?, ?, ?, 'warning', ?, ?)`,
		newID("nch_"), p, name, string(cfg), h.Sealer.Seal(hook.String()), iso(now()), iso(now())); err != nil {
		back("failed")
		return
	}
	back("added")
}
