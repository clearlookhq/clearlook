package diagnosis

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"
)

// the words we promised never to use, in any of our copy (PRD, "Banned phrases")
var banned = regexp.MustCompile(`(?i)improve your cta|more engaging|optimi[sz]e your content|enhance (the )?user experience|consider adding|could be more prominent|\bleverag(e|ing)\b|best practices? suggest|boost your seo|emotional connection|call.to.action|\bCTA\b|user journey|—|–`)

func TestNoEmptyAdvice(t *testing.T) {
	for id, c := range en.Issues {
		all := []string{c.Title, c.Text, c.Why, c.Do, c.Keep, c.Check, c.Expect, c.Wait}
		for _, s := range c.Steps {
			all = append(all, s...)
		}
		for _, s := range all {
			if m := banned.FindString(s); m != "" {
				t.Errorf("%s says %q in %q", id, m, s)
			}
		}
		if id[0] == 'W' && (c.Why == "" || len(c.Steps["default"]) == 0 || c.Do == "" || c.Expect == "") {
			t.Errorf("%s has no why, steps, prompt or end", id)
		}
	}
	for id, v := range en.Verdicts {
		if m := banned.FindString(v.Title + " " + v.Text); m != "" {
			t.Errorf("%s says %q", id, m)
		}
	}
	for _, c := range R.Checks { // every check has words
		if _, ok := en.Issues[c.ID]; !ok && c.Tier == "W" {
			t.Errorf("%s has no words", c.ID)
		}
	}
	hole := regexp.MustCompile(`\{(\w+)\}`)
	_ = hole
}

const ada = `<h1>I'm Ada, a product designer</h1><p>I design calm software for hospitals and the people who work in them, and I have done it for ten years now.</p>`

// a page for each finding that should raise it, beside one that should not
func TestCatalogue(t *testing.T) {
	long := "<p>" + strings.Repeat("I make things people like to use every single day of the week. ", 8) + "</p>"
	mail := `<a href="mailto:ada@x.com">Email me</a>`
	work := `<h2>Work</h2><ul><li><img src=/a.png alt="">Bank app, I led the design</li><li><img src=/b.png alt="">Clinic app, I led the design</li><li><img src=/c.png alt="">Bus app, I led the design</li></ul>`
	good := ada + long + work + mail
	fields := func(n int) string { return strings.Repeat(`<input type=text name=a>`, n) }
	for name, c := range map[string]struct{ id, yes, no string }{
		"long form":         {"W20", `<form>` + fields(9) + `<textarea name=m></textarea><button>Send</button></form>`, `<form>` + fields(2) + `<textarea name=m></textarea><button>Send</button></form>`},
		"form, no button":   {"W20_button", `<form>` + fields(2) + `<textarea name=m></textarea></form>`, `<form>` + fields(2) + `<textarea name=m></textarea><input type=submit></form>`},
		"typo":              {"W24", `<h2>Conatct me</h2>`, `<h2>Contact me</h2><p>I wrote conatct in a sentence, which we leave alone</p>`},
		"stand-ins":         {"W39", `<h3>Project 1</h3><h3>Project 2</h3><h3>Project 3</h3>`, `<h3>Project Apollo</h3><h3>Project Hermes</h3><h3>Project 2</h3>`},
		"coming soon":       {"W40", strings.Repeat(`<div>Próximamente</div>`, 3), `<div>Coming soon</div>`},
		"no description":    {"W45", strings.Repeat(`<img src=/q.png>`, 6), strings.Repeat(`<img src=/q.png alt="">`, 6)},
		"no heading":        {"W43", "", ""},
		"stock headline":    {"W33", "", ""},
		"row of job titles": {"W34", "", ""},
	} {
		yes, no := good+c.yes, good+c.no
		switch name {
		case "no heading":
			yes = strings.ReplaceAll(good, "h1>", "h2>")
		case "stock headline":
			yes = strings.Replace(good, "I'm Ada, a product designer", "Welcome to my website", 1)
		case "row of job titles":
			yes = strings.Replace(good, "I'm Ada, a product designer", "Designer | Developer | Photographer | Writer", 1)
		}
		has := func(body string) bool {
			r := lookAt(page("/", doc("Ada, product designer", "", body)))
			return r.Goal != nil && strings.Contains(" "+ids(r.Goal.Of("portfolio"))+" ", " "+c.id+" ")
		}
		if !has(yes) || has(no) {
			t.Errorf("%s: raised %v, and on the good page %v", name, has(yes), has(no))
		}
	}
}

func TestSeenFromOutside(t *testing.T) {
	in := site()
	in.Outside, in.Visits, in.Google, in.Sitemap = true, nil, nil, nil
	in.Pages = []Looked{page("/", doc("Ada, product designer", "", ada+"<p>"+strings.Repeat("I make things people like to use every day. ", 20)+`</p><a href="mailto:ada@x.com">Email me</a>`))}
	b := in.Pages[0].Browser
	b.CertFrom, b.CertTo = in.Now.AddDate(0, 0, -85), in.Now.AddDate(0, 0, 5)
	in.Ends = in.Now.AddDate(0, 0, 12)
	in.Mail = &Mail{Takes: true, SPF: true}
	in.Files = []File{{URL: in.Origin + "/a.png", On: "/", Kind: "picture", Missing: true}, {URL: in.Origin + "/b.mp4", On: "/", Kind: "film", Bytes: 40 << 20}}
	in.Web = &Web{GitHub: "ada", Asked: []string{"github"}}
	r := Diagnose(in)
	if r.Goal == nil {
		t.Fatal(r.Verdict, in.Pages[0].Page.Words)
	}
	got := " " + ids(r.Goal.Of("portfolio")) + " "
	for _, id := range []string{"W21", "W50", "W51", "W53", "W54"} {
		if !strings.Contains(got, " "+id+" ") {
			t.Errorf("no %s in %s", id, got)
		}
	}
	if strings.Contains(got, "W52") || !strings.Contains(ids(r.Goal.Of("studio")), "W52") {
		t.Error("email records are for businesses")
	}
	b.CertFrom = in.Now.AddDate(0, 0, -1) // a certificate that lives a week is meant to end soon
	if strings.Contains(ids(Diagnose(in).Goal.Of("")), "W50") {
		t.Error("a short certificate isn't a late one")
	}
}

func TestWalls(t *testing.T) {
	for want, body := range map[string]string{
		"parked":    `<title>acme.com</title><p>This domain is for sale. Buy this domain today.</p>`,
		"listing":   `<title>Index of /</title><pre>a.txt</pre>`,
		"server":    `<title>Welcome to nginx!</title><p>If you see this page, the web server works.</p>`,
		"password":  `<title>Shop</title><p>Opening soon. Enter using password</p>`,
		"suspended": `<title>Account Suspended</title><p>Contact your host.</p>`,
	} {
		r := lookAt(page("/", body))
		if r.Verdict.State != "unreachable" || r.Goal != nil || len(r.Issues) != 0 || r.Verdict.Title != en.Verdicts["unreachable_"+want].Title && !strings.Contains(en.Verdicts["unreachable_"+want].Title, "{") {
			t.Errorf("%s: %s %q", want, r.Verdict.State, r.Verdict.Title)
		}
	}
	long := doc("Domain names explained", "", "<h1>How names are sold</h1><p>"+strings.Repeat("A page that says this domain is for sale is called a parked page, and here is how it works. ", 20)+"</p>")
	if r := lookAt(page("/", long)); r.Verdict.State == "unreachable" {
		t.Error("an article about parked names is a site")
	}
	if r := lookAt(page("/", doc("Lucky Online Casino", "", "<h1>Play now</h1><p>"+strings.Repeat("Spin and win at our casino tonight with friends. ", 12)+"</p>"))); !r.Quiet || r.Goal != nil {
		t.Error("a casino gets the technical checks only")
	}
}

func TestOrder(t *testing.T) {
	small := &Issue{sev: 1, rank: 3, fatal: true}
	big := &Issue{sev: 2, rank: 0.4}
	fatal := &Issue{sev: 2, rank: 0.3, fatal: true}
	if !before(big, small) || !before(fatal, big) || before(small, big) {
		t.Fatal("a small thing never goes ahead, and what the site can't do without goes first")
	}
}

func TestQuotesAreReal(t *testing.T) {
	d := &diag{in: &Input{Pages: []Looked{page("/", doc("x", "", "<h1>It’s  “here”</h1>"))}}, r: &Report{Issues: []Issue{{ID: "W13", Quotes: []string{`It's "here"`, "never said"}}}}}
	d.verified()
	if q := d.r.Issues[0].Quotes; len(q) != 1 || q[0] != `It's "here"` {
		t.Fatal(q)
	}
}

func TestMasked(t *testing.T) {
	if got := masked("Write to john.doe@example.com or call +234 803 123 4567 today, 2019"); strings.Contains(got, "john") || strings.Contains(got, "4567") || !strings.Contains(got, "example.com") || !strings.Contains(got, "2019") {
		t.Fatal(got)
	}
	for _, s := range []string{"1 + 1 = 2", "Up 20% since 2020", "a@b"} {
		if masked(s) != s {
			t.Error(masked(s))
		}
	}
}

func TestGoalInOwnWords(t *testing.T) {
	for goal, want := range map[string]string{"Get people to book a table": "local", "more signups": "software", "sell candles": "store", "find clients": "studio", "read my newsletter": "blog", "world peace": "", "join the waitlist": "prelaunch", "already": ""} {
		if got := kindFor(goal); got != want {
			t.Errorf("%s: %s, not %s", goal, got, want)
		}
	}
}

func TestClaimAndSaid(t *testing.T) {
	s, _, _ := newService(t)
	body := ""
	txt := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte(body))
	}))
	defer srv.Close()
	p := &Public{DB: s.DB, Check: s, On: true}
	p.origin = func(string) string { return srv.URL }
	p.ended = func(string) (string, string) { return "acme.com", "" }
	p.txt = func(context.Context, string) ([]string, error) { return txt, nil }
	p.init()
	s.Fetch.Gap = time.Millisecond
	ctx := context.Background()
	if got := p.proven(ctx, "acme.com", "k1"); got != "" {
		t.Fatal(got)
	}
	body = `<html><head><title>x</title></head><body><meta name="clearlook-site" content="k1"></body></html>`
	if got := p.proven(ctx, "acme.com", "k1"); got != "" {
		t.Fatal("a comment further down is not the owner")
	}
	body = `<html><head><meta name="clearlook-site" content="k1"></head></html>`
	if got := p.proven(ctx, "acme.com", "k1"); got != "tag" {
		t.Fatal(got)
	}
	txt = []string{"v=spf1", "clearlook-site=k2"}
	if got := p.proven(ctx, "acme.com", "k2"); got != "dns" {
		t.Fatal(got)
	}
	mux := http.NewServeMux()
	p.Mount(mux, func(_ string, h http.HandlerFunc) http.HandlerFunc { return h }, nil)
	say := func(b string) int {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("POST", "/api/check/acme.com/said", strings.NewReader(b)))
		return w.Code
	}
	if say(`{"finding":"W1","said":"wrong"}`) != 404 {
		t.Error("nothing to say about a report that isn't there")
	}
	rep, _ := json.Marshal(Report{})
	s.DB.Exec(`INSERT INTO public_checks (host, final_host, first_at, ran_at, state, runs, report) VALUES ('acme.com', 'acme.com', ?, ?, 'healthy', 1, ?)`, s.now().Format(time.RFC3339), s.now().Format(time.RFC3339), string(rep))
	if a, b, c := say(`{"finding":"W1","said":"wrong"}`), say(`{"finding":"W1","said":"helped"}`), say(`{"finding":"nope","said":"wrong"}`); a != 200 || b != 200 || c != 400 {
		t.Error(a, b, c)
	}
	var n, hosts int
	s.DB.QueryRow(`SELECT count(*), count(CASE WHEN host <> '' THEN 1 END) FROM diagnosis_said`).Scan(&n, &hosts)
	if n != 2 || hosts != 1 {
		t.Error("the site is kept with “wrong” only", n, hosts)
	}
}
