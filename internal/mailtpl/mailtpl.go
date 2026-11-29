// Package mailtpl draws every email Clearlook sends, one design for all: a white card on a soft
// grey page; the mark, the name and the month on top; a small label; a big heading; a line or two;
// a dark pill button; a Kit illustration (dot art, as a PNG the app serves at /email/<art>.png);
// then details and a quiet footer. Tables and inline styles only, so Gmail, Outlook and Apple Mail
// all draw it the same; every email also has a plain-text twin.
package mailtpl

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
	"time"
)

// Email is what one message says. Only Title is required.
type Email struct {
	Preheader string // the grey line inbox lists show after the subject
	Label     string // small, above the heading: "Sign in", "Your limits"
	Title     string
	Body      []string // short paragraphs
	Code      string   // a sign-in code, drawn big
	Button    *Button
	Second    *Button // a quieter link beside the button
	Art       string  // a Kit illustration: envelope, key, invite, kpi, hourglass, lock, report, satellite, radar, activity, org, shredder
	Rows      []Row   // label and value pairs
	Pre       string  // a block of code to copy (a script tag)
	After     []string
	Footnote  string // why they got it
	Unsub     string // one-click unsubscribe link, shown in the footer
}

type Button struct{ Label, URL string }
type Row struct{ Label, Value string }

var arts = map[string]bool{"envelope": true, "key": true, "invite": true, "kpi": true, "hourglass": true, "lock": true, "report": true,
	"satellite": true, "radar": true, "activity": true, "org": true, "shredder": true}

// Render returns the HTML and the plain text. base is the app's address (images and links).
func Render(base string, e Email) (html, text string) {
	base = strings.TrimSuffix(base, "/")
	data := map[string]any{"E": e, "Base": base, "Month": time.Now().UTC().Format("January 2006"), "Art": arts[e.Art], "Code": spaced(e.Code)}
	var b bytes.Buffer
	if err := page.Execute(&b, data); err != nil {
		return "", plain(base, e)
	}
	return b.String(), plain(base, e)
}

func spaced(code string) []string {
	var out []string
	for _, r := range code {
		out = append(out, string(r))
	}
	return out
}

func plain(base string, e Email) string {
	var b strings.Builder
	b.WriteString(e.Title + "\n\n")
	for _, p := range e.Body {
		b.WriteString(p + "\n\n")
	}
	if e.Code != "" {
		fmt.Fprintf(&b, "Your code: %s\n\n", e.Code)
	}
	if e.Button != nil {
		fmt.Fprintf(&b, "%s: %s\n\n", e.Button.Label, e.Button.URL)
	}
	if e.Second != nil {
		fmt.Fprintf(&b, "%s: %s\n\n", e.Second.Label, e.Second.URL)
	}
	for _, r := range e.Rows {
		fmt.Fprintf(&b, "%s: %s\n", r.Label, r.Value)
	}
	if len(e.Rows) > 0 {
		b.WriteString("\n")
	}
	if e.Pre != "" {
		b.WriteString(e.Pre + "\n\n")
	}
	for _, p := range e.After {
		b.WriteString(p + "\n\n")
	}
	if e.Footnote != "" {
		b.WriteString(e.Footnote + "\n")
	}
	b.WriteString("Clearlook · " + base + "\n")
	if e.Unsub != "" {
		b.WriteString("Unsubscribe: " + e.Unsub + "\n")
	}
	return b.String()
}

// colours: our neutrals; the one strong colour is ink
const (
	ink   = "#151a24"
	body  = "#545b69"
	quiet = "#8a909c"
	line  = "#e7e9ed"
	page_ = "#eef0f3"
	soft  = "#f6f7f9"
	font  = `-apple-system, BlinkMacSystemFont, 'Inter', 'Segoe UI', Helvetica, Arial, sans-serif`
	mono  = `ui-monospace, 'SF Mono', Menlo, Consolas, monospace`
)

var page = template.Must(template.New("mail").Funcs(template.FuncMap{"css": func(s string) template.CSS { return template.CSS(s) }}).Parse(strings.NewReplacer(
	"{INK}", ink, "{BODY}", body, "{QUIET}", quiet, "{LINE}", line, "{PAGE}", page_, "{SOFT}", soft, "{FONT}", font, "{MONO}", mono,
).Replace(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light"><meta name="supported-color-schemes" content="light">
<title>{{.E.Title}}</title></head>
<body style="margin:0;padding:0;background:{PAGE};-webkit-font-smoothing:antialiased">
{{if .E.Preheader}}<div style="display:none;max-height:0;overflow:hidden;opacity:0;color:transparent">{{.E.Preheader}}&#8203;&#847;&#8203;&#847;&#8203;&#847;&#8203;&#847;</div>{{end}}
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:{PAGE}"><tr><td align="center" style="padding:40px 16px">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:560px;background:#ffffff;border-radius:16px;box-shadow:0 1px 2px rgba(21,26,36,0.06)">
<tr><td style="padding:32px 40px 0 40px">
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr>
    <td style="font-family:{FONT};font-size:17px;font-weight:600;color:{INK};letter-spacing:-0.01em"><img src="{{.Base}}/email/mark.png" width="24" height="24" alt="" style="vertical-align:-6px;border-radius:6px;margin-right:8px">Clearlook</td>
    <td align="right" style="font-family:{FONT};font-size:13px;color:{QUIET}">{{.Month}}</td>
  </tr></table>
  <div style="height:1px;background:{LINE};margin:24px 0 28px 0;line-height:1px;font-size:1px">&nbsp;</div>
</td></tr>
<tr><td style="padding:0 40px">
  {{if .E.Label}}<div style="font-family:{FONT};font-size:13px;color:{QUIET};margin:0 0 10px 0"><span style="display:inline-block;width:6px;height:6px;border-radius:3px;background:{INK};vertical-align:2px;margin-right:6px"></span>{{.E.Label}}</div>{{end}}
  <h1 style="font-family:{FONT};font-size:30px;line-height:36px;font-weight:600;letter-spacing:-0.02em;color:{INK};margin:0 0 14px 0">{{.E.Title}}</h1>
  {{range .E.Body}}<p style="font-family:{FONT};font-size:15px;line-height:24px;color:{BODY};margin:0 0 14px 0">{{.}}</p>{{end}}
  {{if .E.Code}}<table role="presentation" cellpadding="0" cellspacing="0" style="margin:10px 0 18px 0"><tr>{{range .Code}}<td style="font-family:{FONT};font-size:32px;font-weight:600;color:{INK};background:{SOFT};border-radius:12px;width:56px;height:64px;text-align:center;box-shadow:inset 0 0 0 1px {LINE}">{{.}}</td><td style="width:10px"></td>{{end}}</tr></table>{{end}}
  {{if .E.Pre}}<div style="font-family:{MONO};font-size:12px;line-height:19px;color:{INK};background:{SOFT};border-radius:10px;padding:14px 16px;margin:4px 0 16px 0;white-space:pre-wrap;word-break:break-all;box-shadow:inset 0 0 0 1px {LINE}">{{.E.Pre}}</div>{{end}}
  {{range .E.After}}<p style="font-family:{FONT};font-size:15px;line-height:24px;color:{BODY};margin:0 0 14px 0">{{.}}</p>{{end}}
  {{if .E.Button}}<table role="presentation" cellpadding="0" cellspacing="0" style="margin:8px 0 6px 0"><tr><td style="background:{INK};border-radius:999px"><a href="{{.E.Button.URL}}" style="display:inline-block;padding:12px 24px;font-family:{FONT};font-size:15px;font-weight:600;color:#ffffff;text-decoration:none;border-radius:999px">{{.E.Button.Label}}</a></td>{{if .E.Second}}<td style="padding-left:18px"><a href="{{.E.Second.URL}}" style="font-family:{FONT};font-size:15px;font-weight:600;color:{INK};text-decoration:underline">{{.E.Second.Label}}</a></td>{{end}}</tr></table>{{end}}
</td></tr>
{{if .Art}}<tr><td style="padding:24px 40px 4px 40px"><div style="background:{SOFT};border-radius:14px;text-align:center;line-height:0"><img src="{{.Base}}/email/{{.E.Art}}.png" width="480" alt="" style="width:100%;max-width:480px;height:auto;border:0"></div></td></tr>{{end}}
{{if .E.Rows}}<tr><td style="padding:20px 40px 0 40px"><table role="presentation" width="100%" cellpadding="0" cellspacing="0">{{range .E.Rows}}<tr>
  <td style="font-family:{FONT};font-size:14px;color:{QUIET};padding:10px 0;border-top:1px solid {LINE}">{{.Label}}</td>
  <td align="right" style="font-family:{FONT};font-size:14px;color:{INK};font-weight:600;padding:10px 0;border-top:1px solid {LINE}">{{.Value}}</td>
</tr>{{end}}</table></td></tr>{{end}}
<tr><td style="padding:24px 40px 32px 40px">{{if .E.Footnote}}<p style="font-family:{FONT};font-size:13px;line-height:20px;color:{QUIET};margin:0">{{.E.Footnote}}</p>{{end}}</td></tr>
</table>
<p style="font-family:{FONT};font-size:12px;line-height:18px;color:{QUIET};margin:20px 0 0 0">Clearlook · <a href="{{.Base}}" style="color:{QUIET}">{{.Base}}</a>{{if .E.Unsub}} · <a href="{{.E.Unsub}}" style="color:{QUIET}">Unsubscribe</a>{{end}}</p>
</td></tr></table>
</body></html>`)))

// BaseOf is the scheme and host of a full link (for senders that only hold one).
func BaseOf(link string) string {
	if i := strings.Index(link, "://"); i >= 0 {
		if j := strings.Index(link[i+3:], "/"); j >= 0 {
			return link[:i+3+j]
		}
	}
	return link
}
