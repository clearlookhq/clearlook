package diagnosis

import (
	"strings"
	"testing"
)

// look reads a made-up site from outside
func lookAt(pages ...Looked) *Report {
	in := site()
	in.Outside, in.Visits, in.Google, in.Sitemap = true, nil, nil, nil
	in.Pages = pages
	return Diagnose(in)
}

func ids(is []Issue) string {
	var s []string
	for _, i := range is {
		id := i.ID
		if id == "W41" { // every made-up site is a small one
			continue
		}
		if i.Variant != "" {
			id += "_" + i.Variant
		}
		s = append(s, id)
	}
	return strings.Join(s, " ")
}

// films is twelve finished pieces whose only words are a loading label, the way timothymaarv.me sends them
var films = `<h1>tm</h1><p>Product Design & Front-end. I design and build interfaces for teams that care about detail, and I have done it for ten years.</p>
<div role=tablist><button role=tab aria-selected=true>Selected work</button><button role=tab aria-selected=false>Projects</button></div>
<ul>` + strings.Repeat(`<li><button><figure aria-busy="true"><video aria-label="Kit AI" src="/kit.mp4"></video><span>constructing 01</span></figure></button></li>`, 12) + `</ul>
<a href="https://x.com/tm">x.com</a><span class="__cf_email__" data-cfemail="ab12">[email protected]</span>`

func TestLoadingIsNotUnfinished(t *testing.T) {
	r := lookAt(page("/", doc("tm, product designer", "", films)))
	if r.Goal == nil || r.Goal.Kind != "portfolio" || !r.Goal.Sure {
		t.Fatalf("%+v", r.Goal)
	}
	f := r.Goal.flaws()
	if ids(f) != "W1" { // the work has no words; it is not a placeholder, there is an email, nothing is unfinished
		t.Fatal(ids(f))
	}
	if !strings.Contains(f[0].Text, "12 pieces under “Selected work”") || !strings.Contains(f[0].Text, "“Projects” tab") || r.Verdict.Cause != "W1" {
		t.Fatal(f[0].Text, r.Verdict.Title)
	}
	if !strings.Contains(f[0].PromptAgent, "Don't invent") {
		t.Fatal(f[0].PromptAgent)
	}
}

func TestPlaceholders(t *testing.T) {
	r := lookAt(page("/", doc("Ada, designer", "", `<h1>I'm Ada, a product designer</h1><p>`+strings.Repeat("I make things people like to use every day. ", 5)+`</p><h2>Work</h2><ul><li><img src=/a.png>Bank app, I led the design</li><li><div>Coming soon</div><img src="https://placehold.co/600"></li><li><div>Coming soon</div><img src="https://placehold.co/600"></li></ul><a href="mailto:ada@x.com">Email me</a>`)))
	if f := r.Goal.Of("portfolio"); ids(f) != "W1_waiting" || !strings.HasPrefix(f[0].Title, "2 of your 3") {
		t.Fatal(ids(f))
	}
}

func TestKinds(t *testing.T) {
	body := func(s string) string {
		return s + "<p>" + strings.Repeat("The words on this page are for you and the people you work with. ", 6) + "</p>"
	}
	for _, c := range []struct{ name, kind, title, body string }{
		{"software", "software", "Ledger: accounting software", `<nav><a href=/pricing>Pricing</a><a href=/login>Log in</a><a href=/signup>Get started</a></nav><h1>Accounting software for small teams</h1>`},
		{"a restaurant that also sells mugs", "local", "Dishoom", `<nav><a href=/shop>Shop</a><a href=/cart>Cart</a><a href=/book>Book a table</a></nav><h1>A café from Bombay</h1><p>Opening hours: Mon to Fri 8am - 11pm</p><a href="https://maps.google.com/?q=x">Get directions</a>`},
		{"charity", "nonprofit", "Wells", `<a href=/donate>Donate</a><h1>We are a charity that brings clean water to villages</h1>`},
		{"app", "app", "Fly", `<h1>The only app that tells you about your flight</h1><a href="https://apps.apple.com/app/id1">Get the app</a>`},
		{"nothing to go on", "", "Hello", `<h1>Hello there</h1>`},
	} {
		g := lookAt(page("/", doc(c.title, "", body(c.body)))).Goal
		if g == nil {
			t.Errorf("%s: not judged", c.name)
			continue
		}
		if g.Kind != c.kind || (c.kind != "" && !g.Sure) {
			t.Errorf("%s: %s %v %v", c.name, g.Kind, g.Sure, g.Because)
		}
	}
	// a studio that its site builder marked up as a local business isn't one
	g := lookAt(page("/", doc("Ueno", `<script type="application/ld+json">{"@type":"LocalBusiness","address":"","openingHours":""}</script>`, body("<h1>We’re a strategic design studio</h1>")))).Goal
	if g.Kind == "local" {
		t.Error("an empty LocalBusiness made it a local business")
	}
}

func TestDeadLinks(t *testing.T) {
	words := "<h1>I'm Ada, a designer</h1><p>" + strings.Repeat("I make things people like to use every day. ", 5) + "</p>"
	menu := `<a href="#">Menu</a><a href="#">Filter</a><a href="#">Posts (22)</a>`
	if g := lookAt(page("/", doc("Ada", "", words+menu))).Goal; strings.Contains(ids(g.Of("")), "W14") {
		t.Error("links that code listens to were called dead")
	}
	if g := lookAt(page("/", doc("Ada", "", words+`<a href="#" target="_blank">Uzel</a><a href="#" target="_blank">AXK</a>`))).Goal; !strings.Contains(ids(g.Of("")), "W14") {
		t.Error("two dead links missed")
	}
}

func TestOldYear(t *testing.T) {
	words := "<h1>I'm Ada, a designer</h1><p>" + strings.Repeat("I make things people like to use every day. ", 5) + "</p><footer>"
	for foot, want := range map[string]bool{"© 2018 Ada": true, "© 2018-present Ada": false, "© 2018 – 2026 Ada": false, "© 2026 Ada": false} {
		if g := lookAt(page("/", doc("Ada", "", words+foot+"</footer>"))).Goal; strings.Contains(ids(g.Of("")), "W15") != want {
			t.Errorf("%s: %s", foot, ids(g.Of("")))
		}
	}
}

func TestEmptyPageIsNotJudged(t *testing.T) {
	if r := lookAt(page("/", spa)); r.Goal != nil || r.Verdict.Cause != "A6" {
		t.Fatal(r.Goal, r.Verdict.Cause)
	}
}
