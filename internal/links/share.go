package links

/* ─────────────────────────────────────────────────────────
 * WHATSAPP SHARE (Deep Links PRD DL-27)
 *
 * A message to send on WhatsApp with the link in it: https://wa.me/?text=… opens WhatsApp with the
 * message ready and the person picks the chat (or wa.me/<number> for one chat). The link inside
 * carries ?wa=1, like ?qr=1 on QR codes, so taps from WhatsApp count as their own ($link_via
 * "whatsapp") and the link still opens the app on the right screen. wa=1 never reaches the
 * destination: only utm_* and allowed keys pass through.
 *
 *   GET /api/projects/{id}/links/{lid}/share?text=…&to=…   viewer
 *   GET /api/v1/links/{lid}/share?text=…&to=…              viewer
 * ───────────────────────────────────────────────────────── */

import (
	"net/http"
	"net/url"
	"strings"
)

// viaOf: how a tap reached the link (a QR scan, a WhatsApp share or the link itself)
func viaOf(r *http.Request) string {
	q := r.URL.Query()
	switch {
	case q.Get("qr") == "1":
		return "qr"
	case q.Get("wa") == "1":
		return "whatsapp"
	}
	return "link"
}

// WhatsAppLink: the link to put in a WhatsApp message (marked so its taps are told apart)
func WhatsAppLink(short string) string {
	if strings.Contains(short, "?") {
		return short + "&wa=1"
	}
	return short + "?wa=1"
}

// WhatsAppURL: the wa.me address that opens WhatsApp with the message; to is a phone number in
// international form (digits only, no + or leading zeros) or empty to let the person pick a chat
func WhatsAppURL(to, text string) string {
	return "https://wa.me/" + to + "?text=" + strings.ReplaceAll(url.QueryEscape(text), "+", "%20")
}

// shareText: the message with the link on its own line (WhatsApp shows the preview card for it)
func shareText(text, link string) string {
	text = strings.TrimSpace(text)
	if text == "" {
		return link
	}
	if strings.Contains(text, "{link}") {
		return strings.Replace(text, "{link}", link, 1)
	}
	return text + "\n" + link
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return strings.TrimLeft(b.String(), "0")
}

func (a *API) share(w http.ResponseWriter, r *http.Request) {
	l := a.owned(w, r)
	if l == nil {
		return
	}
	q := r.URL.Query()
	text := q.Get("text")
	if len(text) > 2000 {
		send(w, 400, problem("text_too_long", "Keep the message under 2,000 characters; WhatsApp cuts longer ones from the link.", "text"))
		return
	}
	to := ""
	if raw := strings.TrimSpace(q.Get("to")); raw != "" {
		to = digitsOnly(raw)
		if len(to) < 8 || len(to) > 15 {
			send(w, 400, problem("invalid_number", "Give the number with its country code, like +234 803 123 4567, or leave to empty so the person picks the chat.", "to"))
			return
		}
	}
	if text == "" {
		text = l.Title
		if l.App != nil && l.App.Social.Title != "" {
			text = l.App.Social.Title
		}
	}
	link := WhatsAppLink(a.short(l))
	msg := shareText(text, link)
	send(w, 200, map[string]any{"link": link, "text": msg, "whatsapp_url": WhatsAppURL(to, msg), "to": to})
}
