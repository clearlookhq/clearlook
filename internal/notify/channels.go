package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/clearlookhq/clearlook/internal/safehttp"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/mailtpl"
)

/* ── what a channel sends ──────────────────────────────── */

// Message is one notification, in words, before a channel formats it.
type Message struct {
	Event     string // alert.triggered | alert.resolved | alert.reminder | digest | test
	AlertID   string
	ProjectID int64
	Severity  string
	Status    string
	Source    string
	Title     string
	Summary   string
	DedupKey  string
	Count     int
	FirstAt   time.Time
	Link      string // the alert in the app
	AckURL    string // one-tap acknowledge, signed
	// Databuddy PRD PI-5 and AK-3: where to look, recordings from that time, mute for a day
	// (signed, one tap), and the alert handed to the person's own Claude
	InvestigateURL, ReplayURL, MuteURL, AskURL string
}

// Payload is the JSON body generic webhooks receive (PRD 28.10).
func (m Message) Payload() map[string]any {
	return map[string]any{
		"type": m.Event, "id": m.AlertID, "project_id": m.ProjectID, "severity": m.Severity, "status": m.Status,
		"source": m.Source, "title": m.Title, "summary": m.Summary, "dedup_key": m.DedupKey, "count": m.Count,
		"first_at": m.FirstAt.UTC().Format(time.RFC3339), "links": map[string]string{"alert": m.Link, "acknowledge": m.AckURL, "investigate": m.InvestigateURL, "replays": m.ReplayURL, "mute": m.MuteURL},
	}
}

func (m Message) headline() string {
	switch m.Event {
	case "alert.resolved":
		return "Fixed: " + m.Title
	case "alert.reminder":
		return "Still happening: " + m.Title
	case "test":
		return "Test alert from Clearlook"
	}
	return m.Title
}

var sevColour = map[string]int{"critical": 0xD93025, "warning": 0xE0A100, "info": 0x2563EB}

/* ── delivery ──────────────────────────────────────────── */

// Channel is a shared integration with its secret already opened.
type Channel struct {
	ID     string
	Kind   string
	Name   string
	Config map[string]any
	Secret string
}

// SMTP is the instance's outgoing mail server.
type SMTP struct {
	URL  string // smtp://user:pass@host:587 (STARTTLS) or smtps://user:pass@host:465 (TLS)
	From string
	// PerDay: how many this provider takes in a UTC day before mail goes to Next (0 = no cap)
	PerDay int
	// Next: the overflow provider (main PRD 34.4.4: Resend's free 100 a day, then Brevo's 300). It
	// also takes over when this one refuses or fails, so a quota or an outage never stops sign-in codes.
	Next *SMTP
}

// sentToday counts each provider's mail in the current UTC day (memory only: a restart may let a
// provider take a few more than its cap, which its own refusal then sends on to the next)
var (
	sentMu    sync.Mutex
	sentDay   string
	sentCount = map[string]int{}
)

func used(url string) int {
	sentMu.Lock()
	defer sentMu.Unlock()
	if d := time.Now().UTC().Format("2006-01-02"); d != sentDay {
		sentDay, sentCount = d, map[string]int{}
	}
	return sentCount[url]
}

func count(url string) {
	sentMu.Lock()
	sentCount[url]++
	sentMu.Unlock()
}

// Reply is what the provider said, for the delivery log; Permanent stops retries (e.g. 404, 410).
type Reply struct {
	Status    int
	Body      string
	Permanent bool
}

// every channel URL goes through the address guard, web ports only
var client = safehttp.Client(safehttp.Options{Timeout: 15 * time.Second, WebPorts: true})

// Send delivers one message through one channel.
func Send(ctx context.Context, ch Channel, m Message, mail SMTP) (Reply, error) {
	switch ch.Kind {
	case "slack_webhook":
		emoji := map[string]string{"critical": ":red_circle:", "warning": ":large_yellow_circle:", "info": ":large_blue_circle:"}[m.Severity]
		if m.Event == "alert.resolved" {
			emoji = ":white_check_mark:"
		}
		blocks := []any{
			map[string]any{"type": "section", "text": map[string]any{"type": "mrkdwn", "text": fmt.Sprintf("%s *%s*\n%s", emoji, esc(m.headline()), esc(m.Summary))}},
		}
		if m.Event != "alert.resolved" {
			blocks = append(blocks, map[string]any{"type": "actions", "elements": slackButtons(m)})
		}
		return postJSON(ctx, ch.Secret, map[string]any{"text": m.headline(), "blocks": blocks}, nil)

	case "discord":
		colour := sevColour[m.Severity]
		if m.Event == "alert.resolved" {
			colour = 0x1E8E3E
		}
		desc := m.Summary
		if m.AckURL != "" && m.Event != "alert.resolved" {
			desc += fmt.Sprintf("\n\n[Acknowledge](%s) · [Open](%s)", m.AckURL, m.Link)
		}
		return postJSON(ctx, ch.Secret, map[string]any{"embeds": []any{map[string]any{"title": m.headline(), "description": desc, "color": colour, "url": m.Link}}}, nil)

	case "teams":
		// Workflows webhooks render Adaptive Cards; only OpenUrl actions work there (28.4)
		actions := []any{map[string]any{"type": "Action.OpenUrl", "title": "Open", "url": m.Link}}
		if m.AckURL != "" && m.Event != "alert.resolved" {
			actions = append([]any{map[string]any{"type": "Action.OpenUrl", "title": "Acknowledge", "url": m.AckURL}}, actions...)
		}
		card := map[string]any{"type": "AdaptiveCard", "$schema": "http://adaptivecards.io/schemas/adaptive-card.json", "version": "1.4",
			"body": []any{
				map[string]any{"type": "TextBlock", "text": m.headline(), "weight": "Bolder", "size": "Medium", "wrap": true},
				map[string]any{"type": "TextBlock", "text": m.Summary, "wrap": true},
			}, "actions": actions}
		return postJSON(ctx, ch.Secret, map[string]any{"type": "message", "attachments": []any{map[string]any{"contentType": "application/vnd.microsoft.card.adaptive", "content": card}}}, nil)

	case "google_chat":
		buttons := []any{map[string]any{"text": "Open", "onClick": map[string]any{"openLink": map[string]any{"url": m.Link}}}}
		if m.AckURL != "" && m.Event != "alert.resolved" {
			buttons = append([]any{map[string]any{"text": "Acknowledge", "onClick": map[string]any{"openLink": map[string]any{"url": m.AckURL}}}}, buttons...)
		}
		return postJSON(ctx, ch.Secret, map[string]any{"text": m.headline(), "cardsV2": []any{map[string]any{"cardId": m.AlertID, "card": map[string]any{
			"header": map[string]any{"title": m.headline()},
			"sections": []any{map[string]any{"widgets": []any{
				map[string]any{"textParagraph": map[string]any{"text": m.Summary}},
				map[string]any{"buttonList": map[string]any{"buttons": buttons}},
			}}},
		}}}}, nil)

	case "telegram_bot":
		chat := fmt.Sprint(ch.Config["chat_id"])
		body := map[string]any{"chat_id": chat, "text": m.headline() + "\n\n" + m.Summary, "disable_web_page_preview": true}
		if m.AckURL != "" && m.Event != "alert.resolved" {
			body["reply_markup"] = map[string]any{"inline_keyboard": [][]any{{map[string]any{"text": "Acknowledge", "url": m.AckURL}, map[string]any{"text": "Open", "url": m.Link}}}}
		}
		return postJSON(ctx, "https://api.telegram.org/bot"+ch.Secret+"/sendMessage", body, nil)

	case "ntfy":
		// the topic URL holds 128 random bits: anyone who knows a public topic can read it (28.4)
		req, _ := http.NewRequestWithContext(ctx, "POST", ch.Secret, strings.NewReader(m.Summary))
		req.Header.Set("X-Title", m.headline())
		req.Header.Set("X-Priority", map[string]string{"critical": "5", "warning": "4", "info": "3"}[m.Severity])
		req.Header.Set("X-Click", m.Link)
		if m.AckURL != "" && m.Event != "alert.resolved" {
			req.Header.Set("X-Actions", "view, Acknowledge, "+m.AckURL)
		}
		if tok, _ := ch.Config["token"].(string); tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		return do(req)

	case "pagerduty":
		// Events API v2: one incident per alert (dedup_key), resolved when the alert resolves
		action := "trigger"
		if m.Event == "alert.resolved" {
			action = "resolve"
		}
		body := map[string]any{"routing_key": ch.Secret, "event_action": action, "dedup_key": "clearlook-" + m.AlertID}
		if action == "trigger" {
			body["payload"] = map[string]any{"summary": clipText(m.headline(), 1000), "source": orText(m.Source, "clearlook"),
				"severity":       map[string]string{"critical": "critical", "warning": "warning", "info": "info"}[orText(m.Severity, "warning")],
				"custom_details": map[string]any{"summary": m.Summary, "count": m.Count}}
			body["links"] = []any{map[string]any{"href": m.Link, "text": "Open in Clearlook"}}
		}
		return postJSON(ctx, pagerdutyURL, body, nil)

	case "webhook":
		return webhook(ctx, ch, m)

	case "email":
		return sendMail(ctx, mail, toList(ch.Config["to"]), m)
	}
	return Reply{Permanent: true}, fmt.Errorf("unknown channel kind %q", ch.Kind)
}

func esc(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func postJSON(ctx context.Context, url string, body any, headers map[string]string) (Reply, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
	if err != nil {
		return Reply{Permanent: true}, errors.New("the address is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return do(req)
}

func do(req *http.Request) (Reply, error) {
	req.Header.Set("User-Agent", "platform-notify/0.1")
	resp, err := client.Do(req)
	if err != nil {
		return Reply{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
	r := Reply{Status: resp.StatusCode, Body: string(raw)}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return r, nil
	}
	// a deleted webhook never comes back; anything else may be temporary
	r.Permanent = resp.StatusCode == 404 || resp.StatusCode == 410 || resp.StatusCode == 401 || resp.StatusCode == 403
	return r, fmt.Errorf("%d %s", resp.StatusCode, strings.TrimSpace(string(raw)))
}

/* ── Standard Webhooks (webhook-id, webhook-timestamp, webhook-signature v1) ── */

func webhook(ctx context.Context, ch Channel, m Message) (Reply, error) {
	secret, _ := ch.Config["signing_secret"].(string)
	body, _ := json.Marshal(m.Payload())
	id := "msg_" + randHex(10)
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + ts + "." + string(body)))
	headers := map[string]string{"webhook-id": id, "webhook-timestamp": ts, "webhook-signature": "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil))}
	if h, ok := ch.Config["headers"].(map[string]any); ok {
		for k, v := range h {
			headers[k] = fmt.Sprint(v)
		}
	}
	req, err := http.NewRequestWithContext(ctx, "POST", ch.Secret, bytes.NewReader(body))
	if err != nil {
		return Reply{Permanent: true}, errors.New("the address is not valid")
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return do(req)
}

// NewSigningSecret makes a Standard Webhooks secret: whsec_ plus 24 random bytes in base64.
func NewSigningSecret() string {
	b := make([]byte, 24)
	rand.Read(b)
	return "whsec_" + base64.StdEncoding.EncodeToString(b)
}

func randHex(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return fmt.Sprintf("%x", b)
}

/* ── email over the instance's SMTP server ── */

var emailRe = regexp.MustCompile(`^[^\s@,;<>]+@[^\s@,;<>]+\.[^\s@,;<>]+$`)

func toList(v any) []string {
	var out []string
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			if s := strings.TrimSpace(fmt.Sprint(e)); emailRe.MatchString(s) {
				out = append(out, s)
			}
		}
	case string:
		for _, s := range strings.FieldsFunc(x, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' }) {
			if emailRe.MatchString(s) {
				out = append(out, s)
			}
		}
	}
	return out
}

func sendMail(ctx context.Context, cfg SMTP, to []string, m Message) (Reply, error) {
	label := map[string]string{"critical": "Critical alert", "warning": "Alert", "info": "Notice"}[m.Severity]
	art := "radar"
	button := "Open the alert"
	switch m.Event {
	case "digest":
		label, art, button = "Summary", "activity", "Open in Clearlook"
	case "alert.resolved":
		label, art = "Fixed", "activity"
	case "test":
		label = "Test alert"
	}
	if label == "" {
		label = "Alert"
	}
	e := mailtpl.Email{Preheader: m.Summary, Label: label, Title: m.headline(), Body: []string{m.Summary}, Art: art,
		Button: &mailtpl.Button{Label: button, URL: m.Link}, Footnote: "You get this because this address is an alert channel for the project."}
	if m.AckURL != "" && m.Event != "alert.resolved" {
		e.Button, e.Second = &mailtpl.Button{Label: "Acknowledge", URL: m.AckURL}, &mailtpl.Button{Label: "Open the alert", URL: m.Link}
	}
	html, text := mailtpl.Render(mailtpl.BaseOf(m.Link), e)
	headers := map[string]string{}
	if m.AlertID != "" {
		// one thread per alert (28.4)
		headers["In-Reply-To"] = "<" + m.AlertID + "@platform>"
		headers["References"] = "<" + m.AlertID + "@platform>"
	}
	return SendMail(ctx, cfg, to, m.headline(), text, html, headers)
}

// SendMail sends one email through the instance's SMTP server. The reply carries the server's own
// words on failure, so a "send test" button can show them (28.4).
func SendMail(ctx context.Context, cfg SMTP, to []string, subject, text, html string, headers map[string]string) (Reply, error) {
	if cfg.URL == "" {
		return Reply{Permanent: true}, errors.New("email is not set up on this server: start it with --smtp-url")
	}
	if len(to) == 0 {
		return Reply{Permanent: true}, errors.New("no email address to send to")
	}
	var lastRep Reply
	var lastErr error
	nth := 0
	for p := &cfg; p != nil; p, nth = p.Next, nth+1 {
		if p.URL == "" || (p.PerDay > 0 && used(p.URL) >= p.PerDay && p.Next != nil) {
			continue // this one's allowance is spent today: the next provider takes it
		}
		one := *p
		if one.From == "" {
			one.From = cfg.From
		}
		rep, err := sendOne(ctx, one, to, subject, text, html, headers)
		if err == nil {
			count(p.URL)
			mailOutcome(map[bool]string{true: "sent_main", false: "sent_fallback"}[nth == 0])
			return rep, nil
		}
		mailOutcome(map[bool]string{true: "failed_main", false: "failed_fallback"}[nth == 0])
		lastRep, lastErr = rep, err
		if p.Next != nil {
			slog.Warn("email: provider failed, trying the next", "err", err)
		}
	}
	if lastErr == nil {
		lastErr = errors.New("every email provider has used its allowance for today")
	}
	mailOutcome("undelivered")
	return lastRep, lastErr
}

// mail outcomes since the last read (admin spec AD-7, email health): sent by the main provider or the
// fallback, a provider that failed, and messages no provider could send
var mailCounts = struct {
	sync.Mutex
	n map[string]int64
}{n: map[string]int64{}}

func mailOutcome(k string) {
	mailCounts.Lock()
	mailCounts.n[k]++
	mailCounts.Unlock()
}

// TakeMailCounts returns the outcomes since the last call, and starts again.
func TakeMailCounts() map[string]int64 {
	mailCounts.Lock()
	out := mailCounts.n
	mailCounts.n = map[string]int64{}
	mailCounts.Unlock()
	return out
}

// sendOne delivers through one provider
func sendOne(ctx context.Context, cfg SMTP, to []string, subject, text, html string, headers map[string]string) (Reply, error) {
	if cfg.URL == "" {
		return Reply{Permanent: true}, errors.New("email is not set up on this server: start it with --smtp-url")
	}
	if len(to) == 0 {
		return Reply{Permanent: true}, errors.New("no email address to send to")
	}
	u, err := url.Parse(cfg.URL)
	if err != nil {
		return Reply{Permanent: true}, errors.New("the SMTP address is not valid")
	}
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		port = map[string]string{"smtps": "465"}[u.Scheme]
		if port == "" {
			port = "587"
		}
	}
	from := cfg.From
	if from == "" {
		from = "alerts@" + host
	}
	var body strings.Builder
	boundary := "b" + randHex(8)
	fmt.Fprintf(&body, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nMessage-ID: <%s@platform>\r\n", from, strings.Join(to, ", "), mimeWord(subject), randHex(12))
	for k, v := range headers {
		fmt.Fprintf(&body, "%s: %s\r\n", k, v)
	}
	fmt.Fprintf(&body, "Content-Type: multipart/alternative; boundary=%s\r\n\r\n", boundary)
	fmt.Fprintf(&body, "--%s\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n", boundary, text)
	fmt.Fprintf(&body, "--%s\r\nContent-Type: text/html; charset=utf-8\r\n\r\n%s\r\n--%s--\r\n", boundary, html, boundary)

	addr := net.JoinHostPort(host, port)
	var auth smtp.Auth
	if u.User != nil {
		pw, _ := u.User.Password()
		auth = smtp.PlainAuth("", u.User.Username(), pw, host)
	}
	done := make(chan error, 1)
	go func() {
		var c *smtp.Client
		var err error
		if u.Scheme == "smtps" {
			conn, e := tls.DialWithDialer(&net.Dialer{Timeout: 15 * time.Second}, "tcp", addr, &tls.Config{ServerName: host})
			if e != nil {
				done <- e
				return
			}
			c, err = smtp.NewClient(conn, host)
		} else {
			c, err = smtp.Dial(addr)
			if err == nil {
				if ok, _ := c.Extension("STARTTLS"); ok {
					err = c.StartTLS(&tls.Config{ServerName: host})
				}
			}
		}
		if err != nil {
			done <- err
			return
		}
		defer c.Close()
		if auth != nil {
			if err := c.Auth(auth); err != nil {
				done <- err
				return
			}
		}
		if err := c.Mail(addrOnly(from)); err != nil {
			done <- err
			return
		}
		for _, t := range to {
			if err := c.Rcpt(t); err != nil {
				done <- err
				return
			}
		}
		w, err := c.Data()
		if err != nil {
			done <- err
			return
		}
		w.Write([]byte(body.String()))
		if err := w.Close(); err != nil {
			done <- err
			return
		}
		done <- c.Quit()
	}()
	select {
	case err := <-done:
		if err != nil {
			return Reply{Body: err.Error()}, fmt.Errorf("the mail server said: %v", err)
		}
		return Reply{Status: 250, Body: "accepted"}, nil
	case <-ctx.Done():
		return Reply{}, ctx.Err()
	}
}

func addrOnly(s string) string {
	if i := strings.Index(s, "<"); i >= 0 {
		return strings.TrimSuffix(s[i+1:], ">")
	}
	return s
}

func mimeWord(s string) string {
	for _, r := range s {
		if r > 127 {
			return "=?utf-8?b?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
		}
	}
	return s
}

// pagerdutyURL is PagerDuty's Events API v2 address (tests point it at a fake)
var pagerdutyURL = "https://events.pagerduty.com/v2/enqueue"

func clipText(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}

func orText(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// slackButtons: Acknowledge first (the one that stops reminders), then where to look, the
// recordings from that time, mute for a day and Ask Claude; a button with no link is left out
func slackButtons(m Message) []any {
	btn := func(text, u, style string) map[string]any {
		b := map[string]any{"type": "button", "text": map[string]any{"type": "plain_text", "text": text}, "url": u}
		if style != "" {
			b["style"] = style
		}
		return b
	}
	var out []any
	if m.AckURL != "" {
		out = append(out, btn("Acknowledge", m.AckURL, "primary"))
	}
	if m.InvestigateURL != "" {
		out = append(out, btn("Investigate", m.InvestigateURL, ""))
	} else if m.Link != "" {
		out = append(out, btn("Open", m.Link, ""))
	}
	if m.ReplayURL != "" {
		out = append(out, btn("Watch replay", m.ReplayURL, ""))
	}
	if m.MuteURL != "" {
		out = append(out, btn("Mute this", m.MuteURL, ""))
	}
	if m.AskURL != "" {
		out = append(out, btn("Ask Claude", m.AskURL, ""))
	}
	return out
}
