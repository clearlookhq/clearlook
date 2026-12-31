package links

// Bio pages (link-in-bio): one per project, served at /@{handle} on this server and on the
// project's live link domains as small server-rendered HTML (no app bundle, no cookies, no script,
// no third-party request).
//
//	view      the server records the $pageview itself, pathname /@handle, with the referrer (or the
//	          in-app browser's app when Instagram or TikTok send none)
//	tap       every button is a short link (slug "@handle/<id>", tag "bio"): the tap is a $link_click
//	          like any other, and a contact button also records $contact with its channel and the
//	          page's path. Numbers, addresses and messages stay in the config, never in events.

import (
	"context"
	"encoding/json"
	"html/template"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/clearlookhq/clearlook/internal/capture"
	"github.com/clearlookhq/clearlook/internal/store"
	"github.com/clearlookhq/clearlook/internal/trusted"
	"github.com/clearlookhq/clearlook/internal/ua"
	"github.com/google/uuid"
)

type BioButton struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"` // link | whatsapp | phone | sms | email | telegram | instagram
	Label    string `json:"label"`
	URL      string `json:"url,omitempty"`
	Number   string `json:"number,omitempty"`
	Message  string `json:"message,omitempty"`
	Email    string `json:"email,omitempty"`
	Username string `json:"username,omitempty"`
	LinkID   string `json:"link_id,omitempty"`
}

type BioPage struct {
	ProjectID   int64       `json:"project_id"`
	Handle      string      `json:"handle"`
	Domain      string      `json:"domain"`
	DisplayName string      `json:"display_name"`
	Bio         string      `json:"bio"`
	Buttons     []BioButton `json:"buttons"`
	CreatedAt   string      `json:"created_at"`
	UpdatedAt   string      `json:"updated_at"`
}

// the channel each contact kind records ($contact's channel, as the script names them)
var contactKinds = map[string]string{"whatsapp": "whatsapp", "phone": "phone", "sms": "sms", "email": "email", "telegram": "telegram", "instagram": "instagram"}

var defaultLabels = map[string]string{"whatsapp": "Chat on WhatsApp", "phone": "Call", "sms": "Send a text", "email": "Email", "telegram": "Message on Telegram", "instagram": "Message on Instagram"}

var (
	handleRe   = regexp.MustCompile(`^[a-z0-9_]{3,30}$`)
	buttonIDRe = regexp.MustCompile(`^[a-z0-9]{2,12}$`)
	tgRe       = regexp.MustCompile(`^[a-zA-Z0-9_]{5,32}$`)
	igRe       = regexp.MustCompile(`^[a-zA-Z0-9._]{1,30}$`)
	emailRe    = regexp.MustCompile(`^[^@\s<>"]+@[^@\s<>"]+\.[^@\s<>"]+$`)
	// names that read as the product, not a person
	reservedHandles = map[string]bool{"admin": true, "api": true, "app": true, "login": true, "logout": true, "settings": true, "support": true, "help": true, "clearlook": true, "www": true, "root": true, "status": true, "security": true, "abuse": true}
)

// CheckHandle lower-cases a handle and says why it cannot be used, or nil.
func CheckHandle(raw string) (string, error) {
	h := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "@"))
	if !handleRe.MatchString(h) {
		return "", &destErr{"Use 3 to 30 letters, numbers or _."}
	}
	if reservedHandles[h] {
		return "", &destErr{"That handle is reserved. Pick another."}
	}
	return h, nil
}

// digits keeps the digits of a phone number; 7 to 15 of them, as E.164 allows
func digits(raw string) (string, bool) {
	var b strings.Builder
	for _, r := range raw {
		if unicode.IsDigit(r) && r < 128 {
			b.WriteRune(r)
		} else if !strings.ContainsRune(" +-().", r) {
			return "", false
		}
	}
	d := b.String()
	return d, len(d) >= 7 && len(d) <= 15
}

// destination is where a button sends people, and the $contact channel it records ("" for a link).
func (s *Service) buttonDestination(b *BioButton) (string, string, error) {
	switch b.Kind {
	case "link":
		d, err := s.checkDestination(b.URL)
		if err != nil {
			return "", "", err
		}
		b.URL = d
		return d, "", nil
	case "whatsapp", "phone", "sms":
		d, ok := digits(b.Number)
		if !ok {
			return "", "", &destErr{"Type the full number with its country code, like +234 801 234 5678."}
		}
		b.Number = "+" + d
		switch b.Kind {
		case "whatsapp":
			u := "https://wa.me/" + d
			if m := strings.TrimSpace(b.Message); m != "" {
				if len(m) > 500 {
					return "", "", &destErr{"Keep the message under 500 characters."}
				}
				b.Message = m
				u += "?text=" + url.QueryEscape(m)
			} else {
				b.Message = ""
			}
			return u, "whatsapp", nil
		case "phone":
			b.Message = ""
			return "tel:+" + d, "phone", nil
		default:
			b.Message = ""
			return "sms:+" + d, "sms", nil
		}
	case "email":
		e := strings.TrimSpace(b.Email)
		if !emailRe.MatchString(e) || len(e) > 254 {
			return "", "", &destErr{"That is not an email address."}
		}
		b.Email = e
		return "mailto:" + e, "email", nil
	case "telegram":
		u := strings.TrimPrefix(strings.TrimSpace(b.Username), "@")
		if !tgRe.MatchString(u) {
			return "", "", &destErr{"Type the Telegram username, 5 to 32 letters, numbers or _."}
		}
		b.Username = u
		return "https://t.me/" + u, "telegram", nil
	case "instagram":
		u := strings.TrimPrefix(strings.TrimSpace(b.Username), "@")
		if !igRe.MatchString(u) {
			return "", "", &destErr{"Type the Instagram username, up to 30 letters, numbers, . or _."}
		}
		b.Username = u
		return "https://ig.me/m/" + u, "instagram", nil
	}
	return "", "", &destErr{"Pick what the button does."}
}

// contactChannel is the $contact channel of a bio contact button's link, or "".
func contactChannel(l *Link) string {
	for _, t := range l.Tags {
		if strings.HasPrefix(t, "contact:") {
			return strings.TrimPrefix(t, "contact:")
		}
	}
	return ""
}

// bioPath is the page a bio button's link lives on, "/@handle"
func bioPath(l *Link) string {
	if !strings.HasPrefix(l.Slug, "@") {
		return ""
	}
	return "/" + strings.SplitN(l.Slug, "/", 2)[0]
}

func scanBio(sc interface{ Scan(...any) error }) (*BioPage, error) {
	var b BioPage
	var buttons string
	if err := sc.Scan(&b.ProjectID, &b.Handle, &b.Domain, &b.DisplayName, &b.Bio, &buttons, &b.CreatedAt, &b.UpdatedAt); err != nil {
		return nil, err
	}
	json.Unmarshal([]byte(buttons), &b.Buttons)
	if b.Buttons == nil {
		b.Buttons = []BioButton{}
	}
	return &b, nil
}

const bioCols = `project_id, handle, domain, display_name, bio, buttons, created_at, updated_at`

func (s *Service) bioByHandle(ctx context.Context, handle string) *BioPage {
	b, err := scanBio(s.db().QueryRowContext(ctx, `SELECT `+bioCols+` FROM bio_pages WHERE handle = ?
		AND NOT EXISTS (SELECT 1 FROM projects pr JOIN organisations o ON o.id = pr.organisation_id WHERE pr.id = bio_pages.project_id AND o.suspended_at IS NOT NULL)`, handle))
	if err != nil {
		return nil
	}
	return b
}

func (s *Service) bioByProject(ctx context.Context, pid int64) *BioPage {
	b, err := scanBio(s.db().QueryRowContext(ctx, `SELECT `+bioCols+` FROM bio_pages WHERE project_id = ?`, pid))
	if err != nil {
		return nil
	}
	return b
}

// BioURL is the page's public address: its own domain when it has one, else this server
func (s *Service) BioURL(b *BioPage) string {
	if b.Domain != "" {
		return "https://" + b.Domain + "/@" + b.Handle
	}
	return strings.TrimSuffix(s.BaseURL, "/") + "/@" + b.Handle
}

/* ── the public page ──────────────────────────────────── */

func (s *Service) bio(w http.ResponseWriter, r *http.Request, host string, linkDomain bool) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}
	parts := strings.SplitN(strings.Trim(strings.TrimPrefix(r.URL.Path, "/@"), "/"), "/", 2)
	handle := strings.ToLower(parts[0])
	b := (*BioPage)(nil)
	if handleRe.MatchString(handle) {
		b = s.bioByHandle(r.Context(), handle)
	}
	if b != nil && linkDomain {
		s.mu.RLock()
		owner := s.domains[host]
		s.mu.RUnlock()
		if owner != b.ProjectID {
			b = nil // another project's domain never shows this page
		}
	}
	if b == nil {
		notFound(w)
		return
	}
	if len(parts) == 2 && parts[1] != "" {
		// a tap: the button's short link, recorded like any other click
		l := s.lookup(r.Context(), "", "@"+handle+"/"+strings.ToLower(parts[1]))
		if l == nil || l.ProjectID != b.ProjectID || l.Status == "paused" {
			notFound(w)
			return
		}
		s.follow(w, r, l)
		return
	}
	if r.Method == http.MethodGet {
		s.record(b.ProjectID, s.viewEvent(r, b, host))
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", "private, no-store") // every view reaches the server, so it is counted
	h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	bioTpl.Execute(w, bioView(b))
}

type bioButtonView struct {
	Href, Label, Kind string
}

func bioView(b *BioPage) map[string]any {
	name := first(strings.TrimSpace(b.DisplayName), "@"+b.Handle)
	var btns []bioButtonView
	for _, x := range b.Buttons {
		if x.ID == "" {
			continue
		}
		btns = append(btns, bioButtonView{Href: "/@" + b.Handle + "/" + x.ID, Label: first(x.Label, defaultLabels[x.Kind], "Open"), Kind: x.Kind})
	}
	return map[string]any{"Name": name, "Handle": b.Handle, "Bio": b.Bio, "Initials": initials(name), "Buttons": btns}
}

func initials(name string) string {
	var out []rune
	for _, w := range strings.Fields(strings.TrimPrefix(name, "@")) {
		for _, r := range w {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				out = append(out, unicode.ToUpper(r))
				break
			}
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "?"
	}
	return string(out)
}

var bioTpl = template.Must(template.New("bio").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1,viewport-fit=cover">
<title>{{.Name}}</title><meta name="description" content="{{if .Bio}}{{.Bio}}{{else}}{{.Name}}{{end}}"><meta name="color-scheme" content="light dark">
<meta property="og:title" content="{{.Name}}"><meta property="og:description" content="{{.Bio}}">
<style>
:root{--bg:#f6f6f5;--card:#fff;--ink:#141414;--ink2:#5c5c5c;--rim:rgba(0,0,0,.09);--press:#f0f0ef;--av:#e9e9e7}
@media (prefers-color-scheme:dark){:root{--bg:#111;--card:#1c1c1c;--ink:#f2f2f2;--ink2:#a3a3a3;--rim:rgba(255,255,255,.09);--press:#242424;--av:#2a2a2a}}
*{box-sizing:border-box}html{-webkit-text-size-adjust:100%}
body{margin:0;min-height:100dvh;background:var(--bg);color:var(--ink);font:16px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Roboto,sans-serif;-webkit-font-smoothing:antialiased}
main{width:min(480px,100%);margin:0 auto;padding:56px 16px calc(40px + env(safe-area-inset-bottom));display:flex;flex-direction:column;align-items:center;text-align:center}
.av{width:88px;height:88px;border-radius:50%;background:var(--av);display:grid;place-items:center;font-size:30px;font-weight:600;letter-spacing:.01em;color:var(--ink2);box-shadow:0 0 0 1px var(--rim)}
h1{margin:16px 0 0;font-size:21px;line-height:1.3;font-weight:650;letter-spacing:-.01em;text-wrap:balance}
.h{margin:2px 0 0;color:var(--ink2);font-size:14px}
.bio{margin:10px 0 0;color:var(--ink2);font-size:15px;max-width:36ch;text-wrap:pretty;white-space:pre-line}
ul{list-style:none;margin:28px 0 0;padding:0;width:100%;display:flex;flex-direction:column;gap:10px}
a{display:flex;align-items:center;justify-content:center;min-height:54px;padding:12px 18px;border-radius:14px;background:var(--card);color:var(--ink);text-decoration:none;font-weight:550;box-shadow:0 0 0 1px var(--rim),0 1px 2px rgba(0,0,0,.05);transition:transform .12s ease,background .12s ease;-webkit-tap-highlight-color:transparent}
a:active{transform:scale(.98);background:var(--press)}
@media (hover:hover){a:hover{background:var(--press)}}
a:focus-visible{outline:2px solid #2563eb;outline-offset:2px}
.e{margin-top:28px;color:var(--ink2);font-size:14px}
@media (prefers-reduced-motion:reduce){a{transition:none}}
</style></head><body><main>
<div class="av" aria-hidden="true">{{.Initials}}</div>
<h1>{{.Name}}</h1><p class="h">@{{.Handle}}</p>{{if .Bio}}<p class="bio">{{.Bio}}</p>{{end}}
{{if .Buttons}}<ul>{{range .Buttons}}<li><a href="{{.Href}}" rel="nofollow noopener">{{.Label}}</a></li>{{end}}</ul>{{else}}<p class="e">Nothing here yet.</p>{{end}}
</main></body></html>`))

/* ── the events ───────────────────────────────────────── */

// pageURL is the page's address as served, with only the utm_* tags of the request kept; a QR scan
// (?qr=1) without tags is credited to the code
func pageURL(r *http.Request, s *Service, host, path string) string {
	scheme := "https"
	if u, err := url.Parse(s.BaseURL); err == nil && strings.EqualFold(u.Hostname(), host) && u.Scheme != "" {
		scheme = u.Scheme
	}
	q := url.Values{}
	for k, v := range r.URL.Query() {
		if strings.HasPrefix(strings.ToLower(k), "utm_") && len(v) > 0 && len(v[0]) <= 200 {
			q.Set(strings.ToLower(k), v[0])
		}
	}
	if r.URL.Query().Get("qr") == "1" && q.Get("utm_source") == "" {
		q.Set("utm_source", "qr")
		q.Set("utm_medium", "offline")
	}
	u := scheme + "://" + host + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func (s *Service) visitor(r *http.Request, pid int64, page string) (device, session string) {
	at := trusted.Now(r.Context()).UTC()
	device, _ = s.Salts.VisitorHash(r.Context(), pid, page, clientIP(r), r.UserAgent(), at)
	// no cookie: the day's visitor hash is the session, so a tap is credited to the visit's source
	if len(device) >= 16 {
		session = "bio" + device[:16]
	}
	return
}

func (s *Service) viewEvent(r *http.Request, b *BioPage, host string) store.Event {
	path := "/@" + b.Handle
	page := pageURL(r, s, host, path)
	agent := ua.Parse(r.UserAgent())
	// only where the visitor came from (scheme and host), never the full address
	ref := ""
	if u, err := url.Parse(r.Referer()); err == nil && u.Hostname() != "" {
		ref = u.Scheme + "://" + u.Host + "/"
	}
	if ref == "" {
		if d := capture.InAppReferrer(r.UserAgent()); d != "" {
			ref = "https://" + d + "/"
		}
	}
	refDomain, ch, us, um, uc := capture.Source(page, ref, true)
	device, session := s.visitor(r, b.ProjectID, page)
	at := trusted.Now(r.Context()).UTC().UnixMilli()
	props := map[string]any{"$pathname": path, "$current_url": page, "$title": first(b.DisplayName, "@"+b.Handle), "$bio_handle": b.Handle}
	if ref != "" {
		props["$referrer"] = ref
	}
	return store.Event{
		ID: uuid.Must(uuid.NewV7()).String(), Event: "$pageview", Timestamp: at, ClientTimestamp: at, ReceivedAt: at, TsStatus: "ok",
		DeviceID: device, SessionID: session, TrackingMode: "consent_free", AccountIDs: map[string]string{}, Properties: props,
		CountryCode: countryOf(r), Browser: agent.Browser, BrowserVersion: agent.BrowserVersion, OS: agent.OS, OSVersion: agent.OSVersion, DeviceType: agent.DeviceType,
		IsBot: agent.IsBot || isPreview(r.UserAgent()), ReferrerDomain: refDomain, Channel: ch, UTMSource: us, UTMMedium: um, UTMCampaign: uc, Lib: "bio",
	}
}

// contactEvent: the $contact a contact link records (a bio button on its page's path, a WhatsApp code with its source); the click's own
// properties carry no number or address either ($destination_host is wa.me, t.me or empty)
func (s *Service) contactEvent(r *http.Request, l *Link, ch string, agent ua.Agent, click store.Event) store.Event {
	host := strings.ToLower(r.Host)
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	path := bioPath(l)
	page := pageURL(&http.Request{URL: &url.URL{}}, s, host, path)
	device, session := s.visitor(r, l.ProjectID, page)
	at := click.Timestamp
	return store.Event{
		ID: uuid.Must(uuid.NewV7()).String(), Event: "$contact", Timestamp: at, ClientTimestamp: at, ReceivedAt: at, TsStatus: "ok",
		DeviceID: device, SessionID: session, TrackingMode: "consent_free", AccountIDs: map[string]string{},
		Properties:  map[string]any{"channel": ch, "$pathname": path, "$current_url": page, "$link_id": l.ID, "$bio_handle": strings.TrimPrefix(path, "/@")},
		CountryCode: click.CountryCode, Browser: agent.Browser, BrowserVersion: agent.BrowserVersion, OS: agent.OS, OSVersion: agent.OSVersion, DeviceType: agent.DeviceType,
		UTMSource: l.UTM["source"], UTMMedium: l.UTM["medium"], UTMCampaign: l.UTM["campaign"], // a WhatsApp code's source; bio buttons carry none
		Lib: "bio",
	}
}
