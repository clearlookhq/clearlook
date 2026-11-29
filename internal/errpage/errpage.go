// Package errpage: every page the server writes for something that went wrong (not found, no
// access, a broken request, the server not ready) shows a Kit dot illustration with a short title
// and one line of help, never a plain line of text (the user's rule, 2026-11-21).
//
// The art is a still frame of the Kit pieces the app animates (notfound, lock, error500, satellite,
// search), rendered by the app's own stipple code at 2x, as PNG in our blue for light and for dark, and swapped by the browser.
package errpage

import (
	"embed"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"html/template"
	"net/http"
	"strings"
)

//go:embed art/*.png
var art embed.FS

type Art string

const (
	NotFound Art = "notfound"
	Lock     Art = "lock"
	Broken   Art = "error500"
	Offline  Art = "satellite"
	Search   Art = "search"
)

type Button struct{ Label, Href string }

type Page struct {
	Art    Art
	Title  string
	Body   string
	Button *Button
	Extra  template.HTML // a form, for pages that ask for something (a password)
}

// img is the piece as an inline image at half its pixel size (it is drawn at 2x for sharp screens).
func img(a Art, mode string) template.HTML {
	b, err := art.ReadFile("art/" + string(a) + "-" + mode + ".png")
	if err != nil || len(b) < 24 {
		return ""
	}
	w, h := binary.BigEndian.Uint32(b[16:20])/2, binary.BigEndian.Uint32(b[20:24])/2
	return template.HTML(fmt.Sprintf(`<img alt="" width="%d" height="%d" src="data:image/png;base64,%s">`, w, h, base64.StdEncoding.EncodeToString(b)))
}

var tpl = template.Must(template.New("err").Parse(`<!doctype html><html lang="en"><head><meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1"><meta name="robots" content="noindex"><title>{{.Title}}</title>
<style>
:root{--bg:#fff;--fg:#18181b;--fg3:#71717a;--line:#e4e4e7;--accent:#2563eb}
@media (prefers-color-scheme:dark){:root{--bg:#0e0f11;--fg:#f4f4f5;--fg3:#a1a1aa;--line:#27272a;--accent:#5b8cf0}}
*{box-sizing:border-box}
body{margin:0;min-height:100dvh;display:grid;place-items:center;background:var(--bg);color:var(--fg);font:15px/1.5 -apple-system,BlinkMacSystemFont,"Segoe UI",Inter,sans-serif;-webkit-font-smoothing:antialiased}
main{width:min(400px,calc(100% - 32px));display:flex;flex-direction:column;align-items:center;text-align:center;padding:24px 0}
.art{height:160px;display:grid;place-items:center;margin-bottom:24px}
.art img{max-width:min(240px,100%);max-height:160px;width:auto;height:auto}
.dark{display:none}
@media (prefers-color-scheme:dark){.light{display:none}.dark{display:grid}}
h1{font-size:18px;line-height:24px;font-weight:550;letter-spacing:-.01em;margin:0;text-wrap:balance}
p{color:var(--fg3);margin:6px 0 0;text-wrap:pretty}
.act{margin-top:20px;display:flex;gap:8px;justify-content:center;flex-wrap:wrap}
a.btn,button{display:inline-flex;align-items:center;height:36px;padding:0 14px;border-radius:8px;border:0;background:var(--accent);color:#fff;font:inherit;font-weight:500;text-decoration:none;cursor:pointer}
form{margin-top:20px;display:flex;gap:8px;width:100%}
input{flex:1;min-width:0;font:inherit;padding:8px 12px;border:0;border-radius:8px;background:transparent;color:var(--fg);box-shadow:inset 0 0 0 1px var(--line)}
.err{color:#dc2626;margin-top:10px}
</style></head><body><main>
<div class="art light" aria-hidden="true">{{.Light}}</div><div class="art dark" aria-hidden="true">{{.Dark}}</div>
<h1>{{.Title}}</h1>{{if .Body}}<p>{{.Body}}</p>{{end}}
{{if .Button}}<div class="act"><a class="btn" href="{{.Button.Href}}">{{.Button.Label}}</a></div>{{end}}
{{.Extra}}
</main></body></html>`))

// Write sends the page with a status code.
func Write(w http.ResponseWriter, status int, p Page) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
	w.WriteHeader(status)
	if p.Art == "" {
		p.Art = Broken
	}
	tpl.Execute(w, map[string]any{"Title": p.Title, "Body": p.Body, "Button": p.Button, "Extra": p.Extra, "Light": img(p.Art, "light"), "Dark": img(p.Art, "dark")})
}

// ForStatus picks the art and words for a bare status code.
func ForStatus(w http.ResponseWriter, status int) {
	switch {
	case status == 404:
		Write(w, status, Page{Art: NotFound, Title: "Nothing here", Body: "This page does not exist, or it moved.", Button: &Button{"Go home", "/"}})
	case status == 401 || status == 403:
		Write(w, status, Page{Art: Lock, Title: "You cannot open this", Body: "It needs a password or an account with access.", Button: &Button{"Go home", "/"}})
	case status == 503 || status == 502:
		Write(w, status, Page{Art: Offline, Title: "Not ready yet", Body: "The server is starting or busy. Try again in a moment."})
	default:
		Write(w, status, Page{Art: Broken, Title: "Something went wrong", Body: "We could not finish that. Try again in a moment.", Button: &Button{"Go home", "/"}})
	}
}

// Recover turns a panic in a page handler into the error page (an API answer stays JSON).
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				if strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/v1/") {
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(500)
					w.Write([]byte(`{"code":"internal","message":"Something went wrong on the server. Try again in a moment."}`))
					return
				}
				ForStatus(w, 500)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
