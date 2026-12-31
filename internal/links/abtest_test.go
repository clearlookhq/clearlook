package links

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/clearlookhq/clearlook/internal/notify"
	"github.com/clearlookhq/clearlook/internal/store"
)

// DL-44: a suggestion from the data, run as a test with stop rules, reported, applied, undone
func TestTestedSuggestions(t *testing.T) {
	e := v1Setup(t, "go.shop.example")
	ctx := context.Background()
	app := e.app()
	_, out := e.do("POST", "/api/v1/links", `{"app_id":"`+app+`","deep_link":"https://shop.example/product/42","slug":"sale"}`)
	link, _ := out["id"].(string)
	var rows []store.Event
	n := 0
	// one person's tap on Android from a source, on a path, maybe installing (by its click id)
	person := func(at time.Time, inApp, browser, to string, installed bool, test, arm string) {
		n++
		click := fmt.Sprintf("c%07d", n)
		p := map[string]any{"$link_id": link, "$link_app": app, "$link_platform": "android", "$link_to": to, "$click_id": click, "$visitor_class": "human"}
		if inApp != "" {
			p["$link_in_app"] = inApp
		}
		if test != "" {
			p["$link_test"], p["$link_arm"] = test, arm
		}
		ms := at.UnixMilli()
		rows = append(rows, store.Event{ID: fmt.Sprintf("0193a0b0-0000-7000-8000-%012d", n), Event: "$link_click", Timestamp: ms, ReceivedAt: ms,
			DeviceID: fmt.Sprint("dev", n), OS: "Android", Browser: browser, Properties: p, AccountIDs: map[string]string{}})
		if installed {
			if _, err := e.s.db().Exec(`INSERT INTO link_installs (click_id, link_id, project_id, first_at, last_at) VALUES (?, ?, 1, ?, ?)`, click, link, iso(at.Add(time.Hour)), iso(at.Add(time.Hour))); err != nil {
				t.Fatal(err)
			}
		}
	}
	flush := func() {
		if _, err := e.ev.Append(ctx, fmt.Sprint("b", n), store.Scope{ProjectID: 1, Environment: "production"}, rows); err != nil {
			t.Fatal(err)
		}
		rows = nil
	}
	day := time.Now().Add(-10 * 24 * time.Hour)
	// Chrome goes straight to the store: 2% install. Instagram and Facebook see the landing page: 5%
	for i := 0; i < 300; i++ {
		person(day, "", "Chrome Mobile", "app_or_store", i%50 == 0, "", "")
		person(day, "instagram", "Instagram", "landing", i%20 == 0, "", "")
	}
	for i := 0; i < 200; i++ {
		person(day, "facebook", "Facebook", "landing", i%20 == 0, "", "")
	}
	flush()

	var got []notify.Signal
	w := &Watch{A: &API{S: e.s, Events: e.ev}, Emit: func(_ context.Context, s notify.Signal) { got = append(got, s) }}
	if made := w.Suggest(ctx, 1); made != 1 {
		t.Fatalf("one suggestion (Chrome), made %d", made)
	}
	if again := w.Suggest(ctx, 1); again != 0 {
		t.Fatalf("not twice: %d", again)
	}
	_, list := e.do("GET", "/api/projects/1/link-tests", ``, "X-Role", "viewer")
	tests := list["tests"].([]any)
	if len(tests) != 1 {
		t.Fatalf("tests: %v", list)
	}
	sug := tests[0].(map[string]any)
	id := sug["id"].(string)
	if sug["source"] != "chrome" || sug["control"] != "store" || sug["variant"] != "landing" || sug["state"] != "suggested" ||
		!strings.Contains(sug["reason"].(string), "300 people from Chrome on Android went straight to the app or store and 2% installed the app. 500 people from Facebook and Instagram saw the landing page first and 5% installed it") {
		t.Fatalf("suggestion: %v", sug)
	}
	if len(list["sources"].([]any)) != 3 {
		t.Errorf("sources: %v", list["sources"])
	}

	// a viewer can't start it; an editor can; it can't start twice
	if wr, _ := e.do("POST", "/api/projects/1/link-tests/"+id, `{"action":"start"}`, "X-Role", "viewer"); wr.Code != 403 {
		t.Fatalf("viewer: %d", wr.Code)
	}
	if wr, m := e.do("POST", "/api/projects/1/link-tests/"+id, `{"action":"start"}`); wr.Code != 200 || !strings.Contains(fmt.Sprint(m["message"]), "half of Chrome's taps") {
		t.Fatalf("start: %d %v", wr.Code, m)
	}
	if wr, m := e.do("POST", "/api/projects/1/link-tests/"+id, `{"action":"start"}`); wr.Code != 409 || m["code"] != "wrong_state" {
		t.Fatalf("start twice: %d %v", wr.Code, m)
	}
	if e.s.taps.m[routeKey{app, "android", "chrome"}].test != id {
		t.Fatal("the route is live")
	}

	// stop rule: no verdict in the first days, whatever the numbers say
	start := time.Now().Add(-2 * 24 * time.Hour)
	e.s.db().Exec(`UPDATE link_tests SET started_at = ? WHERE id = ?`, iso(start), id)
	for i := 0; i < 1600; i++ {
		person(start.Add(time.Hour), "", "Chrome Mobile", "app_or_store", i%50 == 0, id, "control")
		person(start.Add(time.Hour), "", "Chrome Mobile", "landing", i%16 == 0, id, "variant")
	}
	flush()
	w.tests(ctx, 1)
	var state string
	e.s.db().QueryRow(`SELECT state FROM link_tests WHERE id = ?`, id).Scan(&state)
	if state != "running" || len(got) != 0 {
		t.Fatalf("too early: %s %v", state, got)
	}
	// eight days in: the landing page wins, and the Places hear it
	e.s.db().Exec(`UPDATE link_tests SET started_at = ? WHERE id = ?`, iso(time.Now().Add(-8*24*time.Hour)), id)
	w.tests(ctx, 1)
	_, list = e.do("GET", "/api/projects/1/link-tests", ``, "X-Role", "viewer")
	won := list["tests"].([]any)[0].(map[string]any)
	res := won["result"].(map[string]any)
	if won["state"] != "won" || won["winner"] != "landing" || res["control"].(map[string]any)["people"] != 1600.0 || res["variant"].(map[string]any)["installs"] != 100.0 {
		t.Fatalf("won: %v", won)
	}
	if len(got) != 1 || !got[0].Digest || !strings.HasPrefix(got[0].Summary, "The landing page first wins for Chrome: 6.3% of people who saw the landing page first installed the app (1,600 people), against 2% who went straight") {
		t.Fatalf("told: %+v", got)
	}
	if _, ok := e.s.taps.m[routeKey{app, "android", "chrome"}]; ok {
		t.Fatal("a finished test sends nobody anywhere until it is applied")
	}
	// apply, then undo
	if wr, m := e.do("POST", "/api/projects/1/link-tests/"+id, `{"action":"apply"}`); wr.Code != 200 || !strings.Contains(fmt.Sprint(m["message"]), "all of Chrome's taps on Android now go the landing page first") {
		t.Fatalf("apply: %d %v", wr.Code, m)
	}
	if e.s.taps.m[routeKey{app, "android", "chrome"}].path != "landing" {
		t.Fatal("applied")
	}
	if wr, _ := e.do("POST", "/api/projects/1/link-tests/"+id, `{"action":"undo"}`); wr.Code != 200 || len(e.s.taps.m) != 0 {
		t.Fatalf("undo: %d", wr.Code)
	}

	// asked for by a person; unknown sources and apps are named
	if wr, m := e.do("POST", "/api/projects/1/link-tests", `{"app_id":"`+app+`","source":"myspace"}`); wr.Code != 400 || m["field"] != "source" {
		t.Fatalf("bad source: %d %v", wr.Code, m)
	}
	if wr, m := e.do("POST", "/api/projects/1/link-tests", `{"app_id":"app_nope","source":"tiktok"}`); wr.Code != 400 || m["field"] != "app_id" {
		t.Fatalf("bad app: %d %v", wr.Code, m)
	}
	wr, m := e.do("POST", "/api/projects/1/link-tests", `{"app_id":"`+app+`","source":"tiktok"}`)
	if wr.Code != 201 || m["control"] != "landing" || m["variant"] != "store" {
		t.Fatalf("ask: %d %v", wr.Code, m)
	}
	if wr, _ := e.do("POST", "/api/projects/1/link-tests", `{"app_id":"`+app+`","source":"tiktok"}`); wr.Code != 409 {
		t.Fatalf("ask twice: %d", wr.Code)
	}
	if wr, _ := e.do("POST", "/api/projects/1/link-tests/"+m["id"].(string), `{"action":"dismiss"}`); wr.Code != 200 {
		t.Fatalf("dismiss: %d", wr.Code)
	}
}

func TestTestVerdict(t *testing.T) {
	arm := func(path string, people, installs int64) TestArm {
		return TestArm{Path: path, People: people, Installs: installs, Rate: float64(installs) / float64(max(people, 1))}
	}
	for _, c := range []struct {
		name       string
		r          TestResult
		state, win string
	}{
		{"early", TestResult{Control: arm("store", 400, 4), Variant: arm("landing", 400, 40), Days: 3, SRM: 1}, "", ""},
		{"few people", TestResult{Control: arm("store", 60, 1), Variant: arm("landing", 60, 20), Days: 10, SRM: 1}, "", ""},
		{"split off", TestResult{Control: arm("store", 900, 9), Variant: arm("landing", 300, 9), Days: 10, SRM: 1e-9}, "split_off", ""},
		{"today's way wins", TestResult{Control: arm("store", 2000, 120), Variant: arm("landing", 2000, 40), Days: 10, SRM: 1}, "won", "store"},
		{"no difference", TestResult{Control: arm("store", 1500, 30), Variant: arm("landing", 1500, 31), Days: 28, SRM: 1}, "no_difference", ""},
	} {
		r := c.r
		if r.Chance == 0 {
			res := compareArms(r.Control, r.Variant)
			r.Lift, r.Range, r.Chance = res.Lift, res.Range, res.Chance
		}
		if s, w := testVerdict(&r); s != c.state || w != c.win || (s != "won" && r.Note == "") {
			t.Errorf("%s: %q %q (%s)", c.name, s, w, r.Note)
		}
	}
}

// a tap on Android goes the way a running test or an applied winner says, and carries its half
func TestTestRouting(t *testing.T) {
	e := appSetup(t)
	app := e.makeApp()
	e.makeAppLink(app, "")
	e.s.db().Exec(`INSERT INTO link_tests (id, project_id, app_id, source, source_name, control, variant, state, reason, created_at, started_at, updated_at)
		VALUES ('abt_1', 1, ?, 'chrome', 'Chrome', 'store', 'landing', 'running', 'r', '2026-12-01', '2026-12-01', '2026-12-01')`, app)
	e.s.loadRoutes(context.Background())
	pages, straight := 0, 0
	for i := 0; i < 40; i++ {
		w := e.visit("go.shop.example", "/shoes", "User-Agent", fmt.Sprintf("Mozilla/5.0 (Linux; Android 14; Pixel %d) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Mobile Safari/537.36", i))
		switch {
		case w.Code == 200:
			pages++
		case w.Code == 302 && strings.HasPrefix(w.Header().Get("Location"), "intent://"):
			straight++
		default:
			t.Fatalf("tap %d: %d %s", i, w.Code, w.Header().Get("Location"))
		}
	}
	if pages < 8 || straight < 8 {
		t.Fatalf("both halves: %d pages, %d straight", pages, straight)
	}
	evs := e.drain()
	arms := map[string]int{}
	for _, ev := range evs {
		if ev.Properties["$link_test"] != "abt_1" {
			t.Fatalf("untagged: %v", ev.Properties)
		}
		want := map[string]string{"landing": "variant", "app_or_store": "control"}[fmt.Sprint(ev.Properties["$link_to"])]
		if ev.Properties["$link_arm"] != want {
			t.Fatalf("arm and path disagree: %v", ev.Properties)
		}
		arms[want]++
	}
	// the same phone the same day stays in its half (its store button after the page too)
	ua := "Mozilla/5.0 (Linux; Android 14; Pixel 3) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0 Mobile Safari/537.36"
	a1 := e.visit("go.shop.example", "/shoes", "User-Agent", ua).Code
	for i := 0; i < 5; i++ {
		if e.visit("go.shop.example", "/shoes", "User-Agent", ua).Code != a1 {
			t.Fatal("a phone changed halves")
		}
	}
	e.drain()
	// Instagram has no test: the landing page as always; with an applied "store" winner, straight to Play
	insta := "Mozilla/5.0 (Linux; Android 14; Pixel 8; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/130.0 Mobile Safari/537.36 Instagram 300.0.0.0"
	if w := e.visit("go.shop.example", "/shoes", "User-Agent", insta); w.Code != 200 {
		t.Fatalf("instagram: %d", w.Code)
	}
	e.s.db().Exec(`INSERT INTO link_tests (id, project_id, app_id, source, source_name, control, variant, state, reason, winner, created_at, updated_at)
		VALUES ('abt_2', 1, ?, 'instagram', 'Instagram', 'landing', 'store', 'applied', 'r', 'store', '2026-12-01', '2026-12-01')`, app)
	e.s.loadRoutes(context.Background())
	w := e.visit("go.shop.example", "/shoes", "User-Agent", insta)
	if w.Code != 302 || !strings.HasPrefix(w.Header().Get("Location"), "https://play.google.com/store/apps/details?id=com.shop.app") {
		t.Fatalf("applied store from Instagram: %d %s", w.Code, w.Header().Get("Location"))
	}
	if evs := e.drain(); len(evs) != 2 || evs[1].Properties["$link_test"] != nil {
		t.Fatalf("an applied winner is not a test: %v", evs)
	}
	// iPhone is never tested
	if w := e.visit("go.shop.example", "/shoes"); w.Code != 200 {
		t.Fatalf("iphone: %d", w.Code)
	}
}
