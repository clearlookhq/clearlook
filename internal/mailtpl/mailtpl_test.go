package mailtpl

import (
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var samples = map[string]Email{
	"alert": {Preheader: "acme.com is not answering.", Label: "Critical alert", Title: "acme.com is down", Body: []string{"acme.com stopped answering at 14:02 UTC. Confirmed from 2 checks in a row."}, Art: "radar",
		Button: &Button{"Acknowledge", "https://app.clearlook.dev/a"}, Second: &Button{"Open the alert", "https://app.clearlook.dev/b"}, Footnote: "You get this because this address is an alert channel for the project."},
	"code": {Preheader: "It works for 15 minutes.", Label: "Sign in", Title: "Your code", Body: []string{"Type it on the page to finish signing up. It works for 15 minutes."}, Code: "4821", Art: "key",
		Footnote: "If you didn't ask for this, ignore this email. Nobody can sign in without the code."},
	"quota": {Preheader: "We keep collecting for 7 more days.", Label: "Your limits", Title: "Your team reached this month's limit",
		Body:   []string{"We keep collecting for 7 more days, until 30 November. After that, new events are turned away until the month ends. Nothing stored is deleted."},
		Button: &Button{"See your usage", "https://app.clearlook.dev"}, Art: "hourglass",
		Rows: []Row{{"Events this month", "100,412"}, {"Monthly limit", "100,000"}, {"Collecting until", "30 November"}}},
	"developer": {Preheader: "About two minutes of work.", Label: "From Ada Okafor", Title: "Add analytics to acme.com",
		Body:  []string{"Ada asked you to add Clearlook to acme.com. Put this in the <head> of every page:"},
		Pre:   `<script defer src="https://app.clearlook.dev/s/0.1.0/w.js" data-key="pk_live_xxxxxxxx"></script>`,
		After: []string{"It is 2 KB, sets no cookies and needs no consent banner."}, Button: &Button{"Check it worked", "https://app.clearlook.dev/install/abc"}, Art: "satellite"},
}

func TestRender(t *testing.T) {
	for name, e := range samples {
		html, text := Render("https://app.clearlook.dev", e)
		if !strings.Contains(html, template.HTMLEscapeString(e.Title)) || !strings.Contains(text, e.Title) {
			t.Fatalf("%s: title missing", name)
		}
		if strings.Contains(html, "<script defer") {
			t.Fatalf("%s: code block not escaped", name)
		}
		if dir := os.Getenv("MAILTPL_OUT"); dir != "" {
			h, _ := Render(os.Getenv("MAILTPL_BASE"), e)
			os.WriteFile(filepath.Join(dir, name+".html"), []byte(h), 0o644)
		}
	}
	if _, text := Render("https://x.test", samples["code"]); !strings.Contains(text, "Your code: 4821") {
		t.Fatal(text)
	}
}
