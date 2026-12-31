package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/clearlookhq/clearlook/internal/auth"
	"github.com/clearlookhq/clearlook/internal/store/tiny"
)

/* Share cards against a whole running server with three months of sample visits and payments:
 * every number a card shows is the number the dashboard's own question gives (PRD gate: 100 cases),
 * and the rules about who may make one, money, taking one back and wrong codes. */

type cardsEnv struct {
	t                  *testing.T
	base               string
	db                 *sql.DB
	project            int64
	owner              *http.Client // signed in
	viewer             *http.Client
	agent              *http.Client // a key
	memberApp, readApp *http.Client
	none               *http.Client
}

func (e *cardsEnv) call(c *http.Client, method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	status, b, _ := e.raw(c, method, path, body)
	var out map[string]any
	json.Unmarshal(b, &out)
	return status, out
}

func (e *cardsEnv) raw(c *http.Client, method, path string, body any) (int, []byte, http.Header) {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.base+path, rd)
	req.Header.Set("Content-Type", "application/json")
	res, err := c.Do(req)
	if err != nil {
		e.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, b, res.Header
}

func startCards(t *testing.T) *cardsEnv {
	t.Helper()
	ctx := context.Background()
	dir, port := t.TempDir(), freePort(t)
	e := &cardsEnv{t: t, base: "http://127.0.0.1:" + port, none: &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	t.Setenv("PLATFORM_RATE_LIMITS", "off")
	t.Setenv("PLATFORM_SAMPLE", "on")
	t.Setenv("PLATFORM_CARDS_HOSTED", "on")
	meta, _, err := tiny.OpenMeta(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	e.db = meta.DB()
	t.Cleanup(func() { meta.Close() })
	role := func(name string) (id int64) {
		e.db.QueryRow(`SELECT id FROM roles WHERE name = ? AND organisation_id IS NULL`, name).Scan(&id)
		return
	}
	r, _ := e.db.Exec(`INSERT INTO organisations (name, slug) VALUES ('Tandem', 'tandem')`)
	org, _ := r.LastInsertId()
	user := func(email, as string) int64 {
		r, _ := e.db.Exec(`INSERT INTO users (email, password_hash, email_verified_at) VALUES (?, ?, ?)`, email, auth.HashPassword("a long enough password"), time.Now().UTC().Format(time.RFC3339))
		id, _ := r.LastInsertId()
		if _, err := e.db.Exec(`INSERT INTO memberships (user_id, organisation_id, role_id) VALUES (?, ?, ?)`, id, org, role(as)); err != nil {
			t.Fatal(err)
		}
		return id
	}
	uid := user("ada@example.com", "owner")
	vic := user("vic@example.com", "member")
	key := "pat_cardstestkey0000000000000000000"
	e.db.Exec(`INSERT INTO api_keys (organisation_id, kind, name, prefix, key_hash, scopes, created_by) VALUES (?, 'personal', 'test', ?, ?, '["*"]', ?)`, org, key[:12], auth.Sha(key), uid)
	e.agent = &http.Client{Timeout: 60 * time.Second, Transport: bearer{key, http.DefaultTransport}}
	// a member's app that may change things, and an owner's that may only read
	for k, v := range map[string]struct {
		by     int64
		scopes string
		to     **http.Client
	}{"pat_memberskey00000000000000000000": {vic, `["*"]`, &e.memberApp}, "pat_readonlykey0000000000000000000": {uid, `["analytics:read"]`, &e.readApp}} {
		e.db.Exec(`INSERT INTO api_keys (organisation_id, kind, name, prefix, key_hash, scopes, created_by) VALUES (?, 'personal', 'test', ?, ?, ?, ?)`, org, k[:12], auth.Sha(k), v.scopes, v.by)
		*v.to = &http.Client{Timeout: 60 * time.Second, Transport: bearer{k, http.DefaultTransport}}
	}

	go serve([]string{"--dev", "--data-dir", dir, "--addr", "127.0.0.1:" + port, "--base-url", e.base})
	for i := 0; ; i++ {
		if res, err := http.Get(e.base + "/healthz"); err == nil && res.StatusCode == 200 {
			break
		}
		if i > 100 {
			t.Fatal("the server did not start")
		}
		time.Sleep(200 * time.Millisecond)
	}
	login := func(email string) *http.Client {
		jar, _ := cookiejar.New(nil)
		c := &http.Client{Jar: jar, Timeout: 60 * time.Second}
		if s, out := e.call(c, "POST", "/api/auth/login", map[string]string{"email": email, "password": "a long enough password"}); s != 200 {
			t.Fatalf("sign in %s: %d %v", email, s, out)
		}
		return c
	}
	e.owner, e.viewer = login("ada@example.com"), login("vic@example.com")
	if s, out := e.call(e.owner, "POST", fmt.Sprintf("/api/orgs/%d/demo", org), map[string]any{}); s >= 300 {
		t.Fatalf("sample: %d %v", s, out)
	}
	for i := 0; ; i++ {
		_, out := e.call(e.owner, "GET", fmt.Sprintf("/api/orgs/%d/demo", org), nil)
		if out["status"] == "ready" {
			break
		}
		if i > 300 {
			t.Fatal("the sample did not fill")
		}
		time.Sleep(time.Second)
	}
	e.db.QueryRow(`SELECT id FROM projects WHERE name = 'Demo'`).Scan(&e.project)

	// sales in two currencies, with refunds, and taps on WhatsApp from real-looking visits
	now := time.Now()
	for d := 0; d < 100; d++ { // 100 days: last month and the whole month before it, on any day of the month
		for i := 0; i < 1+d%3; i++ {
			at := now.AddDate(0, 0, -d).Add(-time.Duration(i*40+5) * time.Minute)
			cur, amt, refunded, st := "NGN", int64(1_500_000+d*31_000), int64(0), "paid"
			if d%9 == 4 {
				cur, amt = "USD", 4_900
			}
			if d%7 == 3 && i == 0 {
				refunded, st = amt/2, "partially_refunded"
			}
			if _, err := e.db.Exec(`INSERT INTO payments (project_id, environment, provider, external_id, amount_minor, currency, refunded_minor, status, customer_hash, paid_at) VALUES (?, 'production', 'paystack', ?, ?, ?, ?, ?, ?, ?)`,
				e.project, fmt.Sprintf("x%d-%d", d, i), amt, cur, refunded, st, fmt.Sprintf("c%d", (d*3+i)%41), at.UTC().Format(time.RFC3339Nano)); err != nil {
				t.Fatal(err)
			}
		}
		e.db.Exec(`INSERT OR IGNORE INTO fx_rates (day, currency, per_usd, source) VALUES (?, 'NGN', ?, 'test')`, now.AddDate(0, 0, -d).UTC().Format("2006-01-02"), 1500+d)
	}
	write := "pk_live_cardstestkey000001"
	e.db.Exec(`INSERT INTO api_keys (project_id, organisation_id, kind, prefix, key_hash, created_by, name) VALUES (?, ?, 'write', ?, ?, ?, 'w')`, e.project, org, write[:12], auth.Sha(write), uid)
	for _, g := range []map[string]any{{"name": "Saw pricing", "kind": "path", "match": "/pricing"}, {"name": "/user/ada@example.com", "kind": "path", "match": "/signup"}} {
		if s, out := e.call(e.owner, "POST", fmt.Sprintf("/api/projects/%d/goals", e.project), g); s >= 300 {
			t.Fatalf("goal: %d %v", s, out)
		}
	}
	var evs []map[string]any
	for d := 0; d < 25; d++ {
		for i := 0; i < 5; i++ {
			at := now.AddDate(0, 0, -d).Add(-time.Duration(i*7+3) * time.Minute).UTC().Format(time.RFC3339Nano)
			id := uuid.NewString()
			evs = append(evs, map[string]any{"id": uuid.Must(uuid.NewV7()).String(), "event": "$contact", "timestamp": at, "device_id": id, "session_id": id, "properties": map[string]any{"channel": []string{"whatsapp", "phone"}[i%2], "$pathname": "/", "$current_url": "https://tandem.example/"}})
		}
	}
	req, _ := http.NewRequest("POST", e.base+"/v1/b", bytes.NewReader(func() []byte {
		b, _ := json.Marshal(map[string]any{"historical": true, "events": evs, "lib": map[string]string{"name": "web", "version": "0.4.0"}})
		return b
	}()))
	req.Header.Set("Authorization", "Bearer "+write)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36")
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode >= 300 {
		t.Fatalf("contact events: %v %v", err, res)
	}
	time.Sleep(3 * time.Second)
	return e
}

func (e *cardsEnv) cards() string { return fmt.Sprintf("/api/projects/%d/share-cards", e.project) }

// dash asks the question the dashboard's own pages ask and reads the number they show
func (e *cardsEnv) dash(metric string, from, to time.Time, tz string) float64 {
	const iso = "2006-01-02T15:04:05.000Z"
	rng := map[string]any{"from": from.UTC().Format(iso), "to": to.UTC().Format(iso), "timezone": tz}
	ask := func(spec map[string]any) [][]map[string]any {
		spec["range"] = rng
		_, b, _ := e.raw(e.owner, "POST", fmt.Sprintf("/api/projects/%d/query", e.project), spec)
		var out struct {
			Results [][]map[string]any `json:"results"`
		}
		if json.Unmarshal(b, &out) != nil || len(out.Results) == 0 {
			e.t.Fatalf("dashboard question %v: %s", spec, b)
		}
		return out.Results
	}
	n := func(v any) float64 { f, _ := v.(float64); return f }
	switch metric {
	case "visitors", "visits", "pageviews":
		return n(ask(map[string]any{"kind": "web_overview"})[0][0][metric])
	case "ai":
		return n(ask(map[string]any{"kind": "web_overview", "filters": []map[string]any{{"dimension": "channel", "op": "is", "value": "AI Assistants"}}})[0][0]["visitors"])
	case "contacts":
		return n(ask(map[string]any{"kind": "web_contacts"})[0][0]["contacts"])
	case "whatsapp":
		for _, r := range ask(map[string]any{"kind": "web_contacts"})[1] {
			if r["key"] == "whatsapp" {
				return n(r["contacts"])
			}
		}
		return 0
	case "countries":
		return float64(len(ask(map[string]any{"kind": "web_breakdown", "dimension": "country_code", "limit": 200})[0]))
	case "revenue", "customers", "payments":
		_, out := e.call(e.owner, "GET", fmt.Sprintf("/api/projects/%d/revenue/by?dimension=day&from=%s&to=%s&tz=%s", e.project, from.Format("2006-01-02"), to.AddDate(0, 0, -1).Format("2006-01-02"), tz), nil)
		return n(out[metric])
	}
	_, gs := e.call(e.owner, "GET", fmt.Sprintf("/api/projects/%d/goals", e.project), nil)
	for _, r := range ask(map[string]any{"kind": "web_goals", "goals": gs["goals"]})[0] {
		if "goal:"+r["id"].(string) == metric {
			return n(r["uniques"])
		}
	}
	return 0
}

func TestShareCards(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a whole server")
	}
	e := startCards(t)
	var tz string
	e.db.QueryRow(`SELECT timezone FROM projects WHERE id = ?`, e.project).Scan(&tz)
	loc, _ := time.LoadLocation(tz)
	day := func(n int) time.Time {
		l := time.Now().In(loc)
		return time.Date(l.Year(), l.Month(), l.Day()+n, 0, 0, 0, 0, loc)
	}
	l := time.Now().In(loc)
	month := time.Date(l.Year(), l.Month(), 1, 0, 0, 0, 0, loc)
	monday := day(-(int(l.Weekday()) + 6) % 7)

	_, ch := e.call(e.owner, "GET", e.cards()+"/choices", nil)
	var metrics []string
	for _, m := range ch["metrics"].([]any) {
		metrics = append(metrics, m.(map[string]any)["id"].(string))
	}
	t.Logf("numbers offered: %v", metrics)
	if len(metrics) < 10 {
		t.Errorf("expected at least 10 numbers to choose from")
	}

	t.Run("the dashboard's numbers", func(t *testing.T) {
		type c struct {
			kind, period string
			from, to     time.Time
			extra        map[string]any
		}
		cs := []c{
			{"single", "today", day(0), day(1), nil}, {"single", "7d", day(-6), day(1), nil}, {"single", "28d", day(-27), day(1), nil}, {"single", "30d", day(-29), day(1), nil},
			{"single", "this_month", month, day(1), nil}, {"single", "last_month", month.AddDate(0, -1, 0), month, nil},
			{"weekly", "7d", day(-6), day(1), nil}, {"weekly", "last_week", monday.AddDate(0, 0, -7), monday, nil},
			{"customer_proof", "7d", day(-6), day(1), nil},
		}
		for _, n := range []int{3, 11, 17} {
			cs = append(cs, c{"single", "custom", day(-n - 5), day(-n + 1), map[string]any{"from": day(-n - 5).Format("2006-01-02"), "to": day(-n).Format("2006-01-02")}})
		}
		checked, zero := 0, 0
		for _, x := range cs {
			for _, m := range metrics {
				if m == "uptime" { // its own kind of card only
					continue
				}
				body := map[string]any{"type": x.kind, "metric": m, "period": x.period, "numbers": "exact", "confirm_amount": true}
				for k, v := range x.extra {
					body[k] = v
				}
				want := e.dash(m, x.from, x.to, tz)
				s, out := e.call(e.owner, "POST", e.cards(), body)
				if s == 429 {
					t.Fatal("rate limited")
				}
				if want == 0 {
					if s != 422 {
						t.Errorf("%s %s %s: the dashboard says 0 and a card was made (%d)", x.kind, m, x.period, s)
					}
					zero++
					continue
				}
				if s != 201 {
					t.Errorf("%s %s %s: %d %v, the dashboard says %v", x.kind, m, x.period, s, out["message"], want)
					continue
				}
				var snap string
				e.db.QueryRow(`SELECT snapshot_json FROM share_cards WHERE code = ?`, out["code"]).Scan(&snap)
				var got struct {
					Value  float64
					Points []struct{ V float64 }
				}
				json.Unmarshal([]byte(snap), &got)
				if diff := got.Value - want; diff > 0.001 || diff < -0.001 {
					t.Errorf("%s %s %s: the card has %v, the dashboard %v", x.kind, m, x.period, got.Value, want)
				}
				if x.kind == "weekly" && len(got.Points) != 7 {
					t.Errorf("weekly %s: %d bars", m, len(got.Points))
				}
				checked++
			}
		}
		t.Logf("%d cards match the dashboard, %d with nothing to show were refused", checked, zero)
		if checked < 100 {
			t.Errorf("only %d cases checked, the gate is 100", checked)
		}
	})

	t.Run("who may", func(t *testing.T) {
		for _, p := range []string{"", "/choices"} {
			if s, _ := e.call(e.viewer, "GET", e.cards()+p, nil); s != 403 {
				t.Errorf("a member who isn't an owner got %d on %q", s, p)
			}
		}
		if s, _ := e.call(e.viewer, "POST", e.cards(), map[string]any{"type": "weekly"}); s != 403 {
			t.Errorf("a member made a card: %d", s)
		}
		if s, _ := e.call(e.none, "POST", e.cards(), map[string]any{"type": "weekly"}); s != 401 {
			t.Errorf("signed out: %d", s)
		}
		// an app has an editor's rights at most: what counts is who it acts for, and that it may change things
		rounds := strings.Replace(e.cards(), "share-cards", "share-milestones", 1)
		for _, c := range []struct {
			who        string
			app        *http.Client
			make, read int
		}{{"an owner's app", e.agent, 201, 200}, {"a member's app", e.memberApp, 403, 403}, {"an owner's read-only app", e.readApp, 403, 200}} {
			s, out := e.call(c.app, "POST", e.cards(), map[string]any{"type": "weekly"})
			if s != c.make {
				t.Errorf("%s making a card: %d %v", c.who, s, out)
			}
			if s, _ := e.call(c.app, "GET", rounds, nil); s != c.read {
				t.Errorf("%s reading round numbers: %d", c.who, s)
			}
			if s, _ := e.call(c.app, "PUT", e.cards()+"/switch", map[string]any{"on": false}); s != 403 {
				t.Errorf("%s reached the switch: %d", c.who, s)
			}
		}
	})

	t.Run("money asks first", func(t *testing.T) {
		rev := map[string]any{"type": "revenue", "period": "last_month"}
		s, out := e.call(e.owner, "POST", e.cards(), rev)
		if s != 201 || out["numbers"] != "hidden" {
			t.Errorf("a revenue card starts hidden: %d %v", s, out)
		}
		rev["numbers"] = "exact"
		if s, out = e.call(e.owner, "POST", e.cards(), rev); s != 409 || out["code"] != "confirm_amount" {
			t.Errorf("an amount needs a yes: %d %v", s, out)
		}
		rev["confirm_amount"] = true
		if s, _ = e.call(e.agent, "POST", e.cards(), rev); s != 403 {
			t.Errorf("a key put an amount on a card: %d", s)
		}
	})

	t.Run("the year, a launch, a first sale, uptime", func(t *testing.T) {
		s, out := e.call(e.owner, "POST", e.cards(), map[string]any{"type": "year", "size": "story", "numbers": "exact", "without": []string{"sources"}})
		if s != 201 {
			t.Fatalf("year: %d %v", s, out)
		}
		code := out["code"].(string)
		var snap string
		e.db.QueryRow(`SELECT snapshot_json FROM share_cards WHERE code = ?`, code).Scan(&snap)
		var got struct {
			Value  float64
			Slides []struct {
				Kind, Main, Day string
				V               float64
				Rows            []struct {
					Name string
					Pct  float64
				}
			}
		}
		json.Unmarshal([]byte(snap), &got)
		year := time.Date(l.Year(), 1, 1, 0, 0, 0, 0, loc)
		if want := e.dash("visitors", year, day(1), tz); got.Value != want {
			t.Errorf("the year has %v visitors, the dashboard %v", got.Value, want)
		}
		kinds := ""
		for _, x := range got.Slides {
			kinds += x.Kind + " "
			if x.Kind == "day" {
				d, _ := time.ParseInLocation("2006-01-02", x.Day, loc)
				if want := e.dash("visitors", d, d.AddDate(0, 0, 1), tz); x.V != want {
					t.Errorf("best day %s: %v, the dashboard %v", x.Day, x.V, want)
				}
			}
			for i, r := range x.Rows {
				if r.Pct > 100 || i > 0 && r.Pct > x.Rows[i-1].Pct {
					t.Errorf("%s: %v", x.Kind, x.Rows)
				}
			}
		}
		t.Logf("a year in %s", kinds)
		if !strings.Contains(kinds, "pages") || strings.Contains(kinds, "sources") {
			t.Errorf("pictures: %s", kinds)
		}
		pics := out["pictures"].([]any)
		for i := range pics {
			s, b, _ := e.raw(e.none, "GET", fmt.Sprintf("/v/%s.png?size=story&slide=%d", code, i+1), nil)
			if cfg, _, err := image.DecodeConfig(bytes.NewReader(b)); s != 200 || err != nil || cfg.Height != 1920 {
				t.Errorf("picture %d: %d %v", i+1, s, err)
			}
		}
		for _, as := range []string{"zip", "pdf"} {
			at := e.cards() + "/" + code + "/set?as=" + as
			if s, b, _ := e.raw(e.owner, "GET", at, nil); s != 200 || len(b) < 50<<10 {
				t.Errorf("%s: %d, %d bytes", as, s, len(b))
			}
			if s, _, _ := e.raw(e.viewer, "GET", at, nil); s != 403 {
				t.Errorf("a member downloaded the %s: %d", as, s)
			}
			if s, _, _ := e.raw(e.none, "GET", at, nil); s != 401 {
				t.Errorf("signed out, the %s: %d", as, s)
			}
		}
		launch := day(-9)
		if s, out = e.call(e.owner, "POST", e.cards(), map[string]any{"type": "launch", "from": launch.Format("2006-01-02"), "numbers": "exact"}); s != 201 || out["main"] != comma(e.dash("visitors", launch, launch.AddDate(0, 0, 1), tz)) {
			t.Errorf("launch: %d %v %v", s, out["main"], out["message"])
		}
		sale := map[string]any{"type": "first_sale"}
		if s, out = e.call(e.owner, "POST", e.cards(), sale); s != 201 || out["numbers"] != "hidden" || strings.Contains(fmt.Sprint(out["alt"], out["post"]), "₦") {
			t.Errorf("first sale: %d %v", s, out)
		}
		sale["numbers"] = "exact"
		if s, out = e.call(e.owner, "POST", e.cards(), sale); s != 409 || out["code"] != "confirm_amount" {
			t.Errorf("what a sale was worth needs a yes: %d %v", s, out["code"])
		}
		sale["confirm_amount"] = true
		if s, _ = e.call(e.agent, "POST", e.cards(), sale); s != 403 {
			t.Errorf("an app showed what a sale was worth: %d", s)
		}
	})

	t.Run("its page, and taking it back", func(t *testing.T) {
		s, out := e.call(e.owner, "POST", e.cards(), map[string]any{"type": "revenue", "period": "last_month", "show_site": false, "caption": "<b>Thank you</b>"})
		if s != 201 {
			t.Fatal(s, out)
		}
		code := out["code"].(string)
		s, b, h := e.raw(e.none, "GET", "/v/"+code, nil)
		page := string(b)
		if s != 200 || len(b) > 50<<10 || !strings.Contains(page, `property="og:image"`) || !strings.Contains(page, "size=wide") || !strings.Contains(h.Get("X-Robots-Tag"), "noindex") {
			t.Errorf("page: %d, %d bytes, robots %q", s, len(b), h.Get("X-Robots-Tag"))
		}
		if strings.Contains(page, "<script") {
			t.Error("the page has a script")
		}
		for _, private := range []string{"₦", "tandem", "Tandem"} {
			if strings.Contains(page, private) {
				t.Errorf("the page gives away %q, which the card hides", private)
			}
		}
		for _, want := range []string{"after refunds", "Sample data", "Time zone", "utm_source=share_card&amp;utm_content=" + code} {
			if !strings.Contains(page, want) {
				t.Errorf("the page does not say %q", want)
			}
		}
		for size, dim := range map[string][2]int{"portrait": {1080, 1350}, "story": {1080, 1920}, "square": {1080, 1080}, "wide": {1200, 630}} {
			s, b, h := e.raw(e.none, "GET", "/v/"+code+".png?size="+size, nil)
			cfg, err := png.DecodeConfig(bytes.NewReader(b))
			if s != 200 || err != nil || cfg.Width != dim[0] || cfg.Height != dim[1] || len(b) > 600<<10 || h.Get("Content-Type") != "image/png" {
				t.Errorf("%s picture: %d %v %dx%d %d bytes", size, s, err, cfg.Width, cfg.Height, len(b))
			}
		}
		if s, _, h := e.raw(e.none, "GET", "/v?code="+strings.ToLower(code), nil); s != 303 || !strings.HasSuffix(h.Get("Location"), "/v/"+code) {
			t.Errorf("a typed code: %d %s", s, h.Get("Location"))
		}
		var views int
		e.db.QueryRow(`SELECT views FROM share_cards WHERE code = ?`, code).Scan(&views)
		e.raw(&http.Client{Transport: agentUA{"WhatsApp/2.23.20.0"}}, "GET", "/v/"+code, nil)
		e.raw(&http.Client{Transport: agentUA{"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36"}}, "GET", "/v/"+code, nil)
		var after int
		e.db.QueryRow(`SELECT views FROM share_cards WHERE code = ?`, code).Scan(&after)
		if after != views+1 {
			t.Errorf("a person's open counts once, a preview robot's never: %d to %d", views, after)
		}
		if s, _ := e.call(e.owner, "PATCH", e.cards()+"/"+code, map[string]any{"caption": "new"}); s != 400 {
			t.Errorf("a card was edited: %d", s)
		}
		if s, _ := e.call(e.owner, "DELETE", e.cards()+"/"+code, nil); s != 200 {
			t.Errorf("remove: %d", s)
		}
		s, gone, _ := e.raw(e.none, "GET", "/v/"+code, nil)
		s2, never, _ := e.raw(e.none, "GET", "/v/ABCDEFGHJ", nil)
		if s != 404 || s2 != 404 || !bytes.Equal(gone, never) {
			t.Errorf("a removed card and a wrong code must look the same: %d %d", s, s2)
		}
		if s, _, _ := e.raw(e.none, "GET", "/v/"+code+".png", nil); s != 410 {
			t.Errorf("a removed card's picture: %d", s)
		}
	})

	t.Run("every look, and a photo", func(t *testing.T) {
		for _, look := range []string{"number", "chart", "scene", "poster", "photo"} {
			s, out := e.call(e.owner, "POST", e.cards(), map[string]any{"type": "single", "period": "30d", "look": look, "color": "#0a7d5a"})
			if s != 201 || out["look"] != look {
				t.Errorf("%s: %d %v", look, s, out)
			}
		}
		for _, bad := range []map[string]any{{"look": "fancy"}, {"color": "javascript:1"}, {"look": "photo", "photo": "pho_nothere"}} {
			bad["type"] = "weekly"
			if s, _ := e.call(e.owner, "POST", e.cards(), bad); s != 400 {
				t.Errorf("%v was taken: %d", bad, s)
			}
		}
		photos := fmt.Sprintf("/api/projects/%d/share-photos", e.project)
		send := func(c *http.Client, b []byte) (int, map[string]any) {
			res, err := c.Post(e.base+photos, "image/jpeg", bytes.NewReader(b))
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			var out map[string]any
			json.NewDecoder(res.Body).Decode(&out)
			return res.StatusCode, out
		}
		var pic bytes.Buffer
		m := image.NewRGBA(image.Rect(0, 0, 900, 1200))
		for i := range m.Pix {
			m.Pix[i] = byte(i*7 | 128)
		}
		png.Encode(&pic, m)
		if s, _ := send(e.viewer, pic.Bytes()); s != 403 {
			t.Errorf("a member added a photo: %d", s)
		}
		if s, _ := send(e.owner, []byte("<svg onload=alert(1)>")); s != 400 {
			t.Errorf("not a photo, and taken: %d", s)
		}
		s, ph := send(e.owner, pic.Bytes())
		if s != 201 {
			t.Fatal(s, ph)
		}
		if s, _, h := e.raw(e.owner, "GET", ph["url"].(string), nil); s != 200 || h.Get("Content-Type") != "image/jpeg" {
			t.Errorf("its own photo: %d %s", s, h.Get("Content-Type"))
		}
		if s, _, _ := e.raw(e.none, "GET", ph["url"].(string), nil); s != 401 {
			t.Errorf("anyone can open the photo: %d", s)
		}
		s, out := e.call(e.owner, "POST", e.cards(), map[string]any{"type": "weekly", "look": "photo", "photo": ph["id"]})
		if s != 201 {
			t.Fatal(s, out)
		}
		code := out["code"].(string)
		s, b, h := e.raw(e.none, "GET", "/v/"+code+".png?size=story", nil)
		if s != 200 || h.Get("Content-Type") != "image/jpeg" || len(b) > 600<<10 || !strings.HasSuffix(out["file"].(string), ".jpg") {
			t.Errorf("the photo card: %d %s %d bytes, %v", s, h.Get("Content-Type"), len(b), out["file"])
		}
		e.call(e.owner, "DELETE", e.cards()+"/"+code, nil)
		var left int
		e.db.QueryRow(`SELECT count(*) FROM share_photos WHERE id = ?`, ph["id"]).Scan(&left)
		if left != 0 {
			t.Error("the card is gone and its photo is kept")
		}
	})

	t.Run("the link off", func(t *testing.T) {
		_, out := e.call(e.owner, "POST", e.cards(), map[string]any{"type": "weekly", "link": false})
		if out["url"] != nil {
			t.Error("it has an address")
		}
		if s, _, _ := e.raw(e.none, "GET", "/v/"+out["code"].(string), nil); s != 404 {
			t.Errorf("its page answers: %d", s)
		}
		if s, b, _ := e.raw(e.owner, "GET", out["image"].(string)+"?size=story", nil); s != 200 || len(b) < 1000 {
			t.Errorf("the owner's own picture: %d", s)
		}
	})

	t.Run("words that can't go out", func(t *testing.T) {
		for _, c := range []string{"write to ada@example.com", "call 0803 123 4567", "4242 4242 4242 4242", strings.Repeat("a", 61)} {
			if s, out := e.call(e.owner, "POST", e.cards(), map[string]any{"type": "weekly", "caption": c}); s != 400 || out["field"] != "caption" {
				t.Errorf("%q: %d %v", c, s, out)
			}
		}
	})

	t.Run("turned off", func(t *testing.T) {
		_, out := e.call(e.owner, "POST", e.cards(), map[string]any{"type": "weekly"})
		if s, _ := e.call(e.owner, "PUT", e.cards()+"/switch", map[string]any{"on": false}); s != 200 {
			t.Fatal(s)
		}
		if s, o := e.call(e.owner, "POST", e.cards(), map[string]any{"type": "weekly"}); s != 403 || o["code"] != "share_cards_off" {
			t.Errorf("made one while off: %d %v", s, o)
		}
		if s, _, _ := e.raw(e.none, "GET", "/v/"+out["code"].(string), nil); s != 200 {
			t.Errorf("one already out stopped working: %d", s)
		}
		_, me := e.call(e.owner, "GET", "/api/auth/me", nil)
		for _, p := range me["projects"].([]any) {
			if m := p.(map[string]any); int64(m["id"].(float64)) == e.project && m["cards"] != false {
				t.Error("the app still shows share buttons")
			}
		}
		e.call(e.owner, "PUT", e.cards()+"/switch", map[string]any{"on": true})
	})

	t.Run("guessing codes", func(t *testing.T) {
		last := 0
		for i := 0; i < 80 && last != 429; i++ {
			last, _, _ = e.raw(e.none, "GET", "/v/ZZZZZZZZ"+string("ABCDEFGH"[i%8]), nil)
		}
		if last != 429 {
			t.Errorf("80 wrong codes in a minute were all answered: %d", last)
		}
	})
}

type agentUA struct{ ua string }

func (a agentUA) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("User-Agent", a.ua)
	return http.DefaultTransport.RoundTrip(r)
}

// comma writes a whole number as the cards do
func comma(v float64) string {
	s := fmt.Sprint(int64(v))
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
