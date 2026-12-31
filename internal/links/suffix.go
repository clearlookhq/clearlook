package links

import (
	"fmt"
	"html/template"
	"net/http"
)

// suffixHome: the bare free app domain (clearlook.link on the hosted server). Each app's free name
// sits under it, so it is on the Public Suffix List, which asks that the domain says who runs it and
// how to report abuse without signing in, and has a security.txt (Deep Links PRD DL-46).
func (s *Service) suffixHome(w http.ResponseWriter, r *http.Request) {
	d := s.AppDomain
	switch r.URL.Path {
	case "/.well-known/security.txt", "/security.txt":
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		fmt.Fprintf(w, "Contact: mailto:security@%s\nContact: https://%s/_pl/report\nExpires: %s\nPreferred-Languages: en\nPolicy: https://clearlook.dev/security\nCanonical: https://%s/.well-known/security.txt\n",
			d, d, now().AddDate(0, 0, 300).UTC().Format("2006-01-02T15:04:05Z"), d)
	case "/_pl/report":
		s.report(w, r, d)
	case "/":
		h := template.HTMLEscapeString(d)
		render(w, 200, d, template.HTML(`<h1>`+h+`</h1><p>Apps on Clearlook's hosted service can take a free name here, like shop.`+h+`, for links that open the app. Each name belongs to a different team.</p>
<p>Found a link here that is harmful? Report it and we look at it.</p><p><a class="btn" href="/_pl/report">Report a link</a></p>
<p class="foot">Or email <a href="mailto:abuse@`+h+`">abuse@`+h+`</a>. Security issues: <a href="mailto:security@`+h+`">security@`+h+`</a>. Run by <a href="https://clearlook.dev">Clearlook</a>.</p>`))
	default:
		http.Redirect(w, r, "/", http.StatusFound)
	}
}
