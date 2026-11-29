package notify

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

func TestAddToSlack(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer meta.Close()
	meta.DB().Exec(`INSERT INTO organisations (id, name, slug) VALUES (1, 'Acme', 'acme')`)
	meta.DB().Exec(`INSERT INTO projects (id, organisation_id, name) VALUES (5, 1, 'Site')`)
	sealer, err := OpenSealer(dir)
	if err != nil {
		t.Fatal(err)
	}
	var sent url.Values
	answer := `{"ok":true,"team":{"name":"Acme HQ"},"incoming_webhook":{"channel":"#alerts","url":"https://hooks.slack.com/services/T1/B2/xyz"}}`
	h := &Hub{Meta: meta, Sealer: sealer, BaseURL: "https://stats.example.test", Slack: SlackApp{ClientID: "cid", Secret: "sec",
		Exchange: func(_ context.Context, f url.Values) (*http.Response, error) {
			sent = f
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(answer))}, nil
		}}}
	uid := int64(7)
	h.who = func(*http.Request) int64 { return uid }

	// install: off to Slack with the right app, scope and our callback
	r := httptest.NewRequest("GET", "/api/projects/5/slack/install", nil)
	r.SetPathValue("id", "5")
	w := httptest.NewRecorder()
	h.slackInstall(w, r)
	to, _ := url.Parse(w.Header().Get("Location"))
	if w.Code != 302 || to.Host != "slack.com" || to.Query().Get("scope") != "incoming-webhook" || to.Query().Get("redirect_uri") != "https://stats.example.test/api/slack/callback" {
		t.Fatalf("install %d %s", w.Code, to)
	}
	state := to.Query().Get("state")
	call := func(q string) string {
		w := httptest.NewRecorder()
		h.slackCallback(w, httptest.NewRequest("GET", "/api/slack/callback?"+q, nil))
		return w.Header().Get("Location")
	}
	// a forged state, or someone else's, adds nothing
	if l := call("code=c&state=bogus"); l != "/" {
		t.Fatalf("forged state went to %s", l)
	}
	uid = 8
	if l := call("code=c&state=" + state); !strings.Contains(l, "slack=expired") {
		t.Fatalf("other person: %s", l)
	}
	uid = 7
	if l := call("error=access_denied&state=" + state); !strings.Contains(l, "slack=cancelled") {
		t.Fatalf("cancel: %s", l)
	}
	if l := call("code=abc&state=" + state); l != "/p/5/alerts?slack=added" {
		t.Fatalf("added: %s", l)
	}
	if sent.Get("code") != "abc" || sent.Get("client_secret") != "sec" {
		t.Fatalf("exchange sent %v", sent)
	}
	var name string
	var secret []byte
	meta.DB().QueryRow(`SELECT name, secret_enc FROM notify_channels WHERE project_id = 5 AND kind = 'slack_webhook'`).Scan(&name, &secret)
	hook, _ := sealer.Open(secret)
	if name != "Slack #alerts (Acme HQ)" || hook != "https://hooks.slack.com/services/T1/B2/xyz" {
		t.Fatalf("channel %q %q", name, hook)
	}
	// a webhook that is not Slack's is refused
	answer = `{"ok":true,"incoming_webhook":{"channel":"#x","url":"https://evil.example/hook"}}`
	if l := call("code=abc&state=" + state); !strings.Contains(l, "slack=failed") {
		t.Fatalf("evil hook: %s", l)
	}
}

// PI-5: an open alert's Slack message carries Acknowledge, Investigate, Watch replay, Mute this
// and Ask Claude, each a link; a resolved one carries no buttons
func TestSlackButtons(t *testing.T) {
	m := Message{Event: "alert.triggered", ProjectID: 3, AlertID: "alt_1", Source: "errors", Title: "TypeError in checkout", Link: "https://x/p/3/alerts/alt_1", AckURL: "https://x/a/ack"}
	m.MuteURL = "https://x/a/mute"
	m.InvestigateURL, m.ReplayURL, m.AskURL = followUps("https://x", m, `{"source":"/p/3/errors/iss_9"}`)
	var got []string
	for _, b := range slackButtons(m) {
		got = append(got, b.(map[string]any)["text"].(map[string]any)["text"].(string))
	}
	if strings.Join(got, ",") != "Acknowledge,Investigate,Watch replay,Mute this,Ask Claude" {
		t.Fatalf("buttons %v", got)
	}
	if m.InvestigateURL != "https://x/p/3/errors/iss_9" || m.ReplayURL != "https://x/p/3/replays?show=errors&days=1" || !strings.HasPrefix(m.AskURL, "https://claude.ai/new?q=") {
		t.Fatalf("links %+v", m)
	}
	up := Message{Event: "alert.triggered", Source: "uptime", Link: "https://x/p/3/alerts/a"}
	up.InvestigateURL, up.ReplayURL, up.AskURL = followUps("https://x", up, `{}`)
	if up.ReplayURL != "" || up.InvestigateURL != up.Link {
		t.Fatalf("uptime %+v", up)
	}
}
