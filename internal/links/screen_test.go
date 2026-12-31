package links

import (
	"context"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

// DL-41: known phishing is blocked; uncertain sites wait for a person with their links held
func TestScreening(t *testing.T) {
	e := v1Setup(t)
	ctx := context.Background()
	pages := map[string]string{
		"shop.example":            `<title>Shop</title><p>Shoes and bags.</p>`,
		"paypal-secure-login.com": `<title>PayPal</title><form><input type="password" name="p"></form>`,
		"maybe.example":           `<title>Win</title><p>Claim your prize.</p>`,
		"quiet.example":           `<title>Quiet</title>`,
	}
	var mu sync.Mutex
	calls := map[string]int{}
	var alerts []string
	failQuiet := true
	e.s.Screen = &Screening{
		Client: &http.Client{Transport: rt(func(r *http.Request) *http.Response {
			body, ok := pages[r.URL.Hostname()]
			code := 200
			if !ok {
				code = 404
			}
			return &http.Response{StatusCode: code, Status: http.StatusText(code), Header: http.Header{"Content-Type": {"text/html"}},
				Body: io.NopCloser(strings.NewReader(body)), Request: r}
		})},
		Classify: func(_ context.Context, system, user string) (string, error) {
			site := regexp.MustCompile(`Site: (\S+)`).FindStringSubmatch(user)[1]
			mu.Lock()
			calls[site]++
			mu.Unlock()
			switch site {
			case "shop.example":
				return `Sure: {"verdict":"safe","reason":"An ordinary shop."}`, nil
			case "quiet.example":
				if failQuiet {
					return "", errors.New("busy")
				}
			}
			return `{"verdict":"unsure","reason":"A prize page."}`, nil
		},
		Alert: func(_ context.Context, site, sample, why string) {
			mu.Lock()
			alerts = append(alerts, site+": "+why)
			mu.Unlock()
		},
	}
	h := e.s.Redirect(http.NotFoundHandler())
	make1 := func(dest, slug string) (int, string) {
		w, out := e.do("POST", "/api/v1/links", `{"destination":"`+dest+`","slug":"`+slug+`"}`)
		id, _ := out["id"].(string)
		if id == "" {
			id, _ = out["link_id"].(string)
		}
		if w.Code == 201 && id == "" {
			e.s.db().QueryRow(`SELECT id FROM links WHERE slug = ?`, slug).Scan(&id)
		}
		return w.Code, id
	}
	status := func(id string) string {
		var s, r string
		e.s.db().QueryRow(`SELECT status, coalesce(flag_reason,'') FROM links WHERE id = ?`, id).Scan(&s, &r)
		return strings.Trim(s+"/"+r, "/")
	}
	siteState := func(st string) string {
		var s string
		e.s.db().QueryRow(`SELECT state FROM destination_screens WHERE site = ?`, st).Scan(&s)
		return s
	}
	waitState := func(st, want string) {
		t.Helper()
		for i := 0; i < 200 && siteState(st) != want; i++ {
			time.Sleep(10 * time.Millisecond)
		}
		if got := siteState(st); got != want {
			t.Fatalf("%s: %q, want %q", st, got, want)
		}
	}

	// a new clean site: held until checked, then open; the next link to it is not checked again
	code, shop := make1("https://shop.example/a", "shop")
	if code != 201 {
		t.Fatalf("create: %d", code)
	}
	waitState("shop.example", "clean")
	if s := status(shop); s != "active" {
		t.Fatalf("released: %s", s)
	}
	e.s.forget("", "shop")
	if w := tap(h, "https://app.example/l/shop", android); w.Code != 302 {
		t.Errorf("clean link opens: %d", w.Code)
	}
	_, shop2 := make1("https://www.shop.example/b", "shop2")
	if s := status(shop2); s != "active" || calls["shop.example"] != 1 {
		t.Errorf("a cleared site is checked once: %s, %d calls", s, calls["shop.example"])
	}

	// a look-alike name asking for a password: a person decides, the link stays held
	_, pp := make1("https://paypal-secure-login.com/x", "pp")
	waitState("paypal-secure-login.com", "review")
	if s := status(pp); s != "flagged/in_review" {
		t.Fatalf("held: %s", s)
	}
	if w := tap(h, "https://app.example/l/pp", android); w.Code != 302 || !strings.Contains(w.Header().Get("Location"), "/_pl/warning/") {
		t.Errorf("held link goes to the warning address: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := tap(h, "https://app.example/_pl/warning/"+pp, android); w.Code != 503 || !strings.Contains(w.Body.String(), "being checked") {
		t.Errorf("held page: %d", w.Code)
	}
	if w, _ := e.do("PATCH", "/api/v1/links/"+pp, `{"status":"active"}`); status(pp) != "flagged/in_review" {
		t.Errorf("the owner can't open a held link: %d %s", w.Code, status(pp))
	}
	// the model unsure: a person decides too
	_, maybe := make1("https://maybe.example/win", "maybe")
	waitState("maybe.example", "review")
	mu.Lock()
	if len(alerts) != 2 || !strings.Contains(strings.Join(alerts, "\n"), "looks like paypal") {
		t.Errorf("admins hear once per site: %q", alerts)
	}
	mu.Unlock()

	q, err := e.s.ScreenQueue(ctx, "review")
	if err != nil || len(q) != 2 || q[0].Held != 1 || len(q[0].Teams) != 1 {
		t.Fatalf("queue: %v %+v", err, q)
	}

	// block: the link stops, new links to the site are refused
	if n, err := e.s.DecideSite(ctx, "paypal-secure-login.com", "block", 1); err != nil || n != 1 {
		t.Fatalf("block: %d %v", n, err)
	}
	if s := status(pp); s != "flagged/blocked" {
		t.Errorf("blocked: %s", s)
	}
	if code, _ := make1("https://login.paypal-secure-login.com/y", "pp2"); code != 400 {
		t.Errorf("known phishing refused: %d", code)
	}
	w, out := e.do("POST", "/api/v1/links", `{"destination":"https://paypal-secure-login.com/z"}`)
	if !strings.Contains(w.Body.String(), "blocked on this server") {
		t.Errorf("the refusal says why: %d %v", w.Code, out)
	}
	// allow: the held link opens
	if n, err := e.s.DecideSite(ctx, "maybe.example", "allow", 1); err != nil || n != 1 || status(maybe) != "active" {
		t.Fatalf("allow: %d %v %s", n, err, status(maybe))
	}
	// unblocking brings blocked links back
	if n, _ := e.s.DecideSite(ctx, "paypal-secure-login.com", "allow", 1); n != 1 || status(pp) != "active" {
		t.Errorf("unblock: %d %s", n, status(pp))
	}
	if _, err := e.s.DecideSite(ctx, "never.example", "allow", 1); err == nil {
		t.Errorf("allowing an unknown site is an error")
	}

	// the model fails: retried, then a person decides
	_, quiet := make1("https://quiet.example/", "quiet")
	for i := 0; i < 200 && calls["quiet.example"] < 1; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	e.s.screenSite(ctx, "quiet.example")
	e.s.screenSite(ctx, "quiet.example")
	if siteState("quiet.example") != "review" || status(quiet) != "flagged/in_review" {
		t.Errorf("after 3 failed tries: %s %s", siteState("quiet.example"), status(quiet))
	}

	// reputation: a listed home page blocks the site; one listed page on a big host does not
	old := blocklist
	blocklist = regexp.MustCompile(`^https://(evil\.example/|sites\.big\.example/view/bad)`)
	defer func() { blocklist = old }()
	_, evil := make1("https://evil.example/p", "evil")
	if s := status(evil); s != "flagged/phishing" || siteState("evil.example") != "blocked" {
		t.Errorf("listed site: %s %s", s, siteState("evil.example"))
	}
	if code, _ := make1("https://evil.example/other", "evil2"); code != 400 {
		t.Errorf("listed site refused: %d", code)
	}
	_, bad := make1("https://sites.big.example/view/bad", "bad")
	if s := status(bad); s != "flagged/phishing" || siteState("big.example") != "review" {
		t.Errorf("one bad page: %s %s", s, siteState("big.example"))
	}
}

// with no model set up, a site with no warning signs clears on its own
func TestScreeningNoModel(t *testing.T) {
	e := v1Setup(t)
	e.s.Screen = &Screening{
		Client: &http.Client{Transport: rt(func(r *http.Request) *http.Response {
			return &http.Response{StatusCode: 404, Status: "404", Body: io.NopCloser(strings.NewReader("")), Request: r}
		})},
		Classify: func(context.Context, string, string) (string, error) { return "", ErrNoModel },
	}
	e.do("POST", "/api/v1/links", `{"destination":"https://shoes.example/a","slug":"a"}`)
	e.do("POST", "/api/v1/links", `{"destination":"https://paypal-login.example/a","slug":"b"}`)
	state := func(st string) (s string) {
		e.s.db().QueryRow(`SELECT state FROM destination_screens WHERE site = ?`, st).Scan(&s)
		return
	}
	for i := 0; i < 200 && (state("shoes.example") == "checking" || state("paypal-login.example") == "checking"); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if state("shoes.example") != "clean" || state("paypal-login.example") != "review" {
		t.Errorf("%s %s", state("shoes.example"), state("paypal-login.example"))
	}
}

// with screening off, nothing waits
func TestScreeningOff(t *testing.T) {
	e := v1Setup(t)
	w, _ := e.do("POST", "/api/v1/links", `{"destination":"https://paypal-secure-login.com/x","slug":"x"}`)
	var s string
	e.s.db().QueryRow(`SELECT status FROM links WHERE slug = 'x'`).Scan(&s)
	if w.Code != 201 || s != "active" {
		t.Errorf("%d %s", w.Code, s)
	}
}

func TestBrandIn(t *testing.T) {
	for host, want := range map[string]string{
		"paypal-secure-login.com": "paypal", "www.paypal.com": "", "applebees.com": "", "app1eid-verify.net": "appleid",
		"secure-chase.co": "chase", "chase.com": "", "my-shop.example": "", "dhl-tracking.top": "dhl",
		"loginpaypal.xyz": "paypal",
	} {
		if got := brandIn(host, site(host)); got != want {
			t.Errorf("%s: %q, want %q", host, got, want)
		}
	}
}
