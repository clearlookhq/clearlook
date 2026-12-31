package links

/* ─────────────────────────────────────────────────────────
 * TESTED SUGGESTIONS (Deep Links PRD A9, DL-44)
 *
 *   what's tested  how one place's taps reach the app on Android: the landing
 *                  page first, or straight to the app or its store. Instagram,
 *                  TikTok and the rest get the landing page today (DL-25);
 *                  Chrome and other browsers go straight.
 *   suggest        once a day, installs per person for each source and path
 *                  over 28 days. When the other path does clearly better for
 *                  other sources (half again, and at least a point), a test is
 *                  suggested with those numbers. A person can ask for one too.
 *   run            a person starts it. Half of that source's people get the
 *                  other path, picked from the day's visitor id the tap already
 *                  has (P1: nothing new about the phone is used).
 *   measure        an install counts for the tap it came from: Google Play hands
 *                  the app the tap's click id (DL-8). That's why tests run on
 *                  Android only: the App Store passes nothing when a tap goes
 *                  straight there, so an iPhone test could only guess.
 *   stop rules     looked at every 15 minutes with a sequential test (safe to
 *                  look often: internal/experiments/stats):
 *                    no verdict before 7 days and 100 people on each path
 *                    split off (SRM below 0.001): stop, no verdict
 *                    sure (chance under 5%): the better path wins
 *                    28 days or 5,000 people on each path: no difference
 *   then           the result goes to the project's Places. The winner changes
 *                  nothing until a person applies it, and Undo puts it back.
 * ───────────────────────────────────────────────────────── */

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/experiments/stats"
	"github.com/clearlookhq/clearlook/internal/notify"
)

const (
	testMinDays     = 7
	testMinPeople   = 100
	testMaxDays     = 28
	testMaxPeople   = 5000
	suggestPeople   = 100 // people on a path before its rate means anything
	suggestLookBack = 28 * 24 * time.Hour
)

var pathWords = map[string]string{"landing": "the landing page first", "store": "straight to the app or store"}

// pathDid: what people on a path did, in words
var pathDid = map[string]string{"landing": "saw the landing page first", "store": "went straight to the app or store"}

// LinkTest is one tested suggestion.
type LinkTest struct {
	ID         string      `json:"id"`
	AppID      string      `json:"app_id"`
	AppName    string      `json:"app_name"`
	Platform   string      `json:"platform"`
	Source     string      `json:"source"`
	SourceName string      `json:"source_name"`
	Control    string      `json:"control"`
	Variant    string      `json:"variant"`
	State      string      `json:"state"`
	Reason     string      `json:"reason"`
	Winner     string      `json:"winner,omitempty"`
	Result     *TestResult `json:"result,omitempty"`
	Title      string      `json:"title"`
	CreatedAt  string      `json:"created_at"`
	StartedAt  string      `json:"started_at,omitempty"`
	EndedAt    string      `json:"ended_at,omitempty"`
	DecidedAt  string      `json:"decided_at,omitempty"`
}

// TestResult: each path's numbers, and the comparison of the tried path with today's
type TestResult struct {
	Control TestArm    `json:"control"`
	Variant TestArm    `json:"variant"`
	Lift    float64    `json:"lift"`   // the tried path's installs per person, relative to today's
	Range   [2]float64 `json:"range"`  // 95% range of the lift
	Chance  float64    `json:"chance"` // the chance of a difference this big if there were none
	SRM     float64    `json:"srm"`    // the chance of a split this uneven if it worked
	Days    float64    `json:"days"`
	Note    string     `json:"note"`
}

type TestArm struct {
	Path     string  `json:"path"`
	People   int64   `json:"people"`
	Installs int64   `json:"installs"`
	Rate     float64 `json:"rate"`
}

func (t *LinkTest) title() string {
	return fmt.Sprintf("%s for %s on Android", map[string]string{"landing": "The landing page first", "store": "Straight to the app or store"}[t.Variant], t.SourceName)
}

/* ── routing: which way a tap goes while a test runs, or after a winner is applied ── */

type routeKey struct{ app, plat, src string }

type routeEntry struct {
	test       string // a running test's id
	path       string // an applied winner's path
	ctrl, vari string
}

type tapRoutes struct {
	mu sync.RWMutex
	m  map[routeKey]routeEntry
}

func (s *Service) loadRoutes(ctx context.Context) {
	m := map[routeKey]routeEntry{}
	rows, err := s.db().QueryContext(ctx, `SELECT id, app_id, platform, source, state, control, variant, coalesce(winner, '') FROM link_tests WHERE state IN ('running', 'applied')`)
	if err == nil {
		for rows.Next() {
			var id, app, plat, src, state, ctrl, vari, win string
			if rows.Scan(&id, &app, &plat, &src, &state, &ctrl, &vari, &win) != nil {
				continue
			}
			e := routeEntry{ctrl: ctrl, vari: vari}
			if state == "running" {
				e.test = id
			} else {
				e.path = win
			}
			m[routeKey{app, plat, src}] = e
		}
		rows.Close()
	}
	s.taps.mu.Lock()
	s.taps.m = m
	s.taps.mu.Unlock()
}

// tapRoute: how this tap goes, if a test or an applied winner says; path "" leaves it as it was
type tapRoute struct{ path, test, arm string }

func (s *Service) routeFor(r *http.Request, l *Link, app, plat, src string) tapRoute {
	s.taps.mu.RLock()
	e, ok := s.taps.m[routeKey{app, plat, src}]
	s.taps.mu.RUnlock()
	if !ok {
		return tapRoute{}
	}
	if e.test == "" {
		return tapRoute{path: e.path}
	}
	// the day's visitor id the tap already gets, so the store button after a landing page lands in
	// the same half (P1: nothing more about the phone)
	device := clientIP(r) + "|" + r.UserAgent()
	if s.Salts != nil {
		if d, err := s.Salts.VisitorHash(r.Context(), l.ProjectID, l.Destination, clientIP(r), r.UserAgent(), now()); err == nil {
			device = d
		}
	}
	h := fnv.New32a()
	h.Write([]byte(e.test + "|" + device))
	if h.Sum32()%2 == 0 {
		return tapRoute{path: e.ctrl, test: e.test, arm: "control"}
	}
	return tapRoute{path: e.vari, test: e.test, arm: "variant"}
}

// sourceOf: the place a tap came from, as tests name it
func sourceOf(rule *inAppRule, browser string) (string, string) {
	if rule != nil {
		return rule.ID, rule.Name
	}
	return browserSource(browser)
}

/* ── measuring ── */

// installedClicks: the click ids that became installs, for a project since a time
func (s *Service) installedClicks(ctx context.Context, project int64, since time.Time) map[string]bool {
	m := map[string]bool{}
	rows, err := s.db().QueryContext(ctx, `SELECT click_id FROM link_installs WHERE project_id = ? AND first_at >= ?`, project, iso(since))
	if err != nil {
		return m
	}
	defer rows.Close()
	for rows.Next() {
		var c string
		if rows.Scan(&c) == nil {
			m[c] = true
		}
	}
	return m
}

// measure: each path's people and installs in a running test
func (w *Watch) measure(ctx context.Context, project int64, t *LinkTest) *TestResult {
	started := parseISO(t.StartedAt)
	installed := w.A.S.installedClicks(ctx, project, started)
	type person struct {
		arm string
		in  bool
	}
	people := map[string]*person{}
	for _, row := range w.A.qc(ctx, `SELECT device_id, json_extract_string(properties, '$."$link_arm"') AS arm, coalesce(json_extract_string(properties, '$."$click_id"'), '') AS click
		FROM events WHERE project_id = ? AND timestamp >= ? AND NOT is_bot AND event IN ('$link_click', '$link_store')
		AND json_extract_string(properties, '$."$link_test"') = ? LIMIT 50000`, uint64(project), started, t.ID) {
		d := fmt.Sprint(row["device_id"])
		p := people[d]
		if p == nil {
			p = &person{arm: fmt.Sprint(row["arm"])}
			people[d] = p
		}
		if installed[fmt.Sprint(row["click"])] {
			p.in = true
		}
	}
	res := &TestResult{Control: TestArm{Path: t.Control}, Variant: TestArm{Path: t.Variant}, Days: now().Sub(started).Hours() / 24}
	for _, p := range people {
		a := &res.Control
		if p.arm == "variant" {
			a = &res.Variant
		}
		a.People++
		if p.in {
			a.Installs++
		}
	}
	for _, a := range []*TestArm{&res.Control, &res.Variant} {
		if a.People > 0 {
			a.Rate = float64(a.Installs) / float64(a.People)
		}
	}
	res.SRM = 1
	if res.Control.People+res.Variant.People > 0 {
		res.SRM = stats.SRM([]float64{float64(res.Control.People), float64(res.Variant.People)}, []float64{0.5, 0.5})
	}
	c := compareArms(res.Control, res.Variant)
	res.Lift, res.Range, res.Chance = c.Lift, c.Range, c.Chance
	return res
}

// compareArms: the tried path against today's, sequential so it is safe to look every day
func compareArms(control, variant TestArm) TestResult {
	c := stats.Compare(stats.Proportion{Count: float64(control.People), Sum: float64(control.Installs)},
		stats.Proportion{Count: float64(variant.People), Sum: float64(variant.Installs)}, stats.Default())
	if c.Error != "" {
		return TestResult{Chance: 1}
	}
	return TestResult{Lift: c.Expected, Range: c.CI, Chance: c.PValue}
}

// verdict applies the stop rules: the new state and the winner, or "" to keep running
func testVerdict(r *TestResult) (string, string) {
	if r.Control.People+r.Variant.People >= 200 && r.SRM < 0.001 {
		r.Note = "The two halves got very different numbers of people, so something in the split is wrong. No verdict."
		return "split_off", ""
	}
	early := r.Days < testMinDays || r.Control.People < testMinPeople || r.Variant.People < testMinPeople
	if !early && r.Chance < 0.05 && !math.IsNaN(r.Lift) {
		if r.Lift > 0 {
			return "won", r.Variant.Path
		}
		return "won", r.Control.Path
	}
	if r.Days >= testMaxDays || (r.Control.People >= testMaxPeople && r.Variant.People >= testMaxPeople) {
		if r.Control.People < testMinPeople || r.Variant.People < testMinPeople {
			r.Note = "Not enough taps came from this place in 4 weeks to tell the two apart."
		} else {
			r.Note = "Both ways did about as well. Keeping things as they are costs nothing."
		}
		return "no_difference", ""
	}
	if early {
		r.Note = fmt.Sprintf("No verdict before %d days and %d people on each path.", testMinDays, testMinPeople)
	} else {
		r.Note = "Not sure yet. It stops at a clear winner, or after 4 weeks."
	}
	return "", ""
}

func pc(f float64) string {
	if f < 0.1 && f > 0 {
		// half up, as the app rounds (6.25 is 6.3)
		return strings.TrimSuffix(fmt.Sprintf("%.1f", math.Round(f*1000)/10), ".0") + "%"
	}
	return fmt.Sprintf("%d%%", int(math.Round(f*100)))
}

func signed(f float64) string {
	if f >= 0 {
		return "+" + pc(f)
	}
	return "-" + pc(-f)
}

// summary: the result in a sentence
func (t *LinkTest) summary() string {
	r := t.Result
	if r == nil {
		return ""
	}
	nums := fmt.Sprintf("%s of people who %s installed the app (%s people), against %s who %s (%s people)",
		pc(r.Variant.Rate), pathDid[r.Variant.Path], thousands(r.Variant.People), pc(r.Control.Rate), pathDid[r.Control.Path], thousands(r.Control.People))
	switch t.State {
	case "won":
		if t.Winner == t.Variant {
			return fmt.Sprintf("%s wins for %s: %s; %s (95%% range %s to %s). Apply it to send all of %s's taps that way.",
				capital(pathWords[t.Variant]), t.SourceName, nums, signed(r.Lift), signed(r.Range[0]), signed(r.Range[1]), t.SourceName)
		}
		return fmt.Sprintf("Today's way wins for %s: %s. Nothing to change.", t.SourceName, nums)
	case "no_difference":
		return fmt.Sprintf("No difference for %s: %s. %s", t.SourceName, nums, r.Note)
	case "split_off":
		return r.Note
	case "applied", "undone", "dismissed", "stopped":
		if t.EndedAt == "" {
			return fmt.Sprintf("When it stopped: %s.", nums)
		}
		return fmt.Sprintf("The test found %s.", nums)
	}
	return fmt.Sprintf("So far %s. %s", nums, r.Note)
}

func capital(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

/* ── the daily look: suggest, and judge running tests ── */

// tests runs from the watcher: running tests are judged every look, suggestions once a day.
func (w *Watch) tests(ctx context.Context, project int64) {
	for _, t := range w.A.S.loadTests(ctx, project, "running") {
		r := w.measure(ctx, project, t)
		state, win := testVerdict(r)
		res, _ := json.Marshal(r)
		if state == "" {
			w.A.S.db().ExecContext(ctx, `UPDATE link_tests SET result_json = ?, updated_at = ? WHERE id = ?`, string(res), iso(now()), t.ID)
			continue
		}
		w.A.S.db().ExecContext(ctx, `UPDATE link_tests SET state = ?, winner = nullif(?, ''), result_json = ?, ended_at = ?, updated_at = ? WHERE id = ? AND state = 'running'`,
			state, win, string(res), iso(now()), iso(now()), t.ID)
		w.A.S.loadRoutes(ctx)
		t.State, t.Winner, t.Result = state, win, r
		if w.Emit != nil {
			w.Emit(ctx, notify.Signal{ProjectID: project, Source: "links", DedupKey: "links.test:" + t.ID, Digest: true,
				Title: "Test finished: " + t.title(), Summary: t.summary(), Link: fmt.Sprintf("/p/%d/links?tab=apps&view=tests", project)})
		}
	}
	w.mu.Lock()
	if w.suggested == nil {
		w.suggested = map[int64]time.Time{}
	}
	due := w.now().Sub(w.suggested[project]) >= 24*time.Hour
	if due {
		w.suggested[project] = w.now()
	}
	w.mu.Unlock()
	if due {
		w.Suggest(ctx, project)
	}
}

// sourceStat: one source's people and installs on one path over the look-back
type sourceStat struct {
	app, src, name, path string
	people, installs     int64
}

func (st sourceStat) rate() float64 {
	if st.people == 0 {
		return 0
	}
	return float64(st.installs) / float64(st.people)
}

// sourceStats: Android people and installs per app, source and path, outside any test
func (w *Watch) sourceStats(ctx context.Context, project int64) []sourceStat {
	since := now().Add(-suggestLookBack)
	installed := w.A.S.installedClicks(ctx, project, since)
	type person struct {
		app, src, name, path string
		in                   bool
	}
	people := map[string]*person{}
	for _, row := range w.A.qc(ctx, `SELECT device_id, event, coalesce(json_extract_string(properties, '$."$link_app"'), '') AS app,
		coalesce(json_extract_string(properties, '$."$link_in_app"'), '') AS in_app, coalesce(browser, '') AS browser,
		coalesce(json_extract_string(properties, '$."$link_to"'), '') AS to_, coalesce(json_extract_string(properties, '$."$click_id"'), '') AS click
		FROM events WHERE project_id = ? AND timestamp >= ? AND NOT is_bot AND event IN ('$link_click', '$link_store')
		AND json_extract_string(properties, '$."$link_platform"') = 'android' AND coalesce(json_extract_string(properties, '$."$link_test"'), '') = ''
		AND coalesce(json_extract_string(properties, '$."$link_replay"'), '') != 'true' AND coalesce(json_extract_string(properties, '$."$doctor_replay"'), '') != 'true'
		ORDER BY timestamp LIMIT 200000`, uint64(project), since) {
		d := fmt.Sprint(row["device_id"])
		p := people[d]
		if p == nil {
			p = &person{}
			people[d] = p
		}
		if row["event"] == "$link_click" && p.path == "" {
			to := fmt.Sprint(row["to_"])
			if to != "landing" && to != "app_or_store" {
				continue
			}
			p.app, p.path = fmt.Sprint(row["app"]), map[string]string{"landing": "landing", "app_or_store": "store"}[to]
			var rule *inAppRule
			if id := fmt.Sprint(row["in_app"]); id != "" {
				for i := range inAppRules {
					if inAppRules[i].ID == id {
						rule = &inAppRules[i]
					}
				}
				if id == gmailRule.ID {
					rule = &gmailRule
				}
			}
			p.src, p.name = sourceOf(rule, fmt.Sprint(row["browser"]))
		}
		if installed[fmt.Sprint(row["click"])] {
			p.in = true
		}
	}
	by := map[[3]string]*sourceStat{}
	for _, p := range people {
		if p.path == "" || p.app == "" {
			continue
		}
		k := [3]string{p.app, p.src, p.path}
		st := by[k]
		if st == nil {
			st = &sourceStat{app: p.app, src: p.src, name: p.name, path: p.path}
			by[k] = st
		}
		st.people++
		if p.in {
			st.installs++
		}
	}
	out := make([]sourceStat, 0, len(by))
	for _, st := range by {
		out = append(out, *st)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].people > out[j].people })
	return out
}

// Suggest proposes a test wherever another path clearly does better for other sources.
func (w *Watch) Suggest(ctx context.Context, project int64) int {
	all := w.sourceStats(ctx, project)
	made := 0
	for _, st := range all {
		if st.people < suggestPeople {
			continue
		}
		other := map[string]string{"landing": "store", "store": "landing"}[st.path]
		// the other path, pooled over the other sources of the same app that took it
		var people, installs int64
		var names []string
		for _, o := range all {
			if o.app == st.app && o.path == other && o.src != st.src && o.people >= suggestPeople {
				people += o.people
				installs += o.installs
				names = append(names, o.name)
			}
		}
		if people == 0 {
			continue
		}
		theirs := float64(installs) / float64(people)
		if theirs < st.rate()*1.5 || theirs-st.rate() < 0.01 {
			continue
		}
		reason := fmt.Sprintf("Over 4 weeks, %s people from %s on Android %s and %s installed the app. %s people from %s %s and %s installed it. Test %s for %s: half of %s's taps go that way for up to 4 weeks.",
			thousands(st.people), st.name, pathDid[st.path], pc(st.rate()), thousands(people), joinNames(names), pathDid[other], pc(theirs), pathWords[other], st.name, st.name)
		if _, err := w.A.S.newTest(ctx, project, st.app, st.src, st.name, st.path, other, reason); err == nil {
			made++
		}
	}
	return made
}

func joinNames(xs []string) string {
	sort.Strings(xs)
	if len(xs) > 3 {
		xs = append(xs[:3], "others")
	}
	if len(xs) <= 1 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

/* ── storage ── */

var errTestTaken = errors.New("taken")

func (s *Service) newTest(ctx context.Context, project int64, app, src, name, control, variant, reason string) (string, error) {
	b := make([]byte, 10)
	rand.Read(b)
	id := "abt_" + strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b))
	t := iso(now())
	_, err := s.db().ExecContext(ctx, `INSERT INTO link_tests (id, project_id, app_id, platform, source, source_name, control, variant, state, reason, created_at, updated_at)
		VALUES (?, ?, ?, 'android', ?, ?, ?, ?, 'suggested', ?, ?, ?)`, id, project, app, src, name, control, variant, reason, t, t)
	if err != nil {
		return "", errTestTaken
	}
	return id, nil
}

const testCols = `id, app_id, platform, source, source_name, control, variant, state, reason, coalesce(winner, ''), coalesce(result_json, ''), created_at,
	coalesce(started_at, ''), coalesce(ended_at, ''), coalesce(decided_at, '')`

func scanTest(row interface{ Scan(...any) error }) (*LinkTest, error) {
	t := &LinkTest{}
	var res string
	if err := row.Scan(&t.ID, &t.AppID, &t.Platform, &t.Source, &t.SourceName, &t.Control, &t.Variant, &t.State, &t.Reason, &t.Winner, &res, &t.CreatedAt, &t.StartedAt, &t.EndedAt, &t.DecidedAt); err != nil {
		return nil, err
	}
	if res != "" {
		t.Result = &TestResult{}
		json.Unmarshal([]byte(res), t.Result)
	}
	t.Title = t.title()
	return t, nil
}

func (s *Service) loadTests(ctx context.Context, project int64, states ...string) []*LinkTest {
	q := `SELECT ` + testCols + ` FROM link_tests WHERE project_id = ?`
	args := []any{project}
	if len(states) > 0 {
		q += ` AND state IN (?` + strings.Repeat(", ?", len(states)-1) + `)`
		for _, x := range states {
			args = append(args, x)
		}
	}
	rows, err := s.db().QueryContext(ctx, q+` ORDER BY updated_at DESC LIMIT 200`, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []*LinkTest
	for rows.Next() {
		if t, err := scanTest(rows); err == nil {
			if a := s.appsNow().get(t.AppID); a != nil {
				t.AppName = a.Name
			}
			out = append(out, t)
		}
	}
	return out
}

// ActTest: start, stop, apply, undo or dismiss, by a person
func (s *Service) ActTest(ctx context.Context, project int64, id, action string, by any) (string, error) {
	t, err := scanTest(s.db().QueryRowContext(ctx, `SELECT `+testCols+` FROM link_tests WHERE id = ? AND project_id = ?`, id, project))
	if err != nil {
		return "", &refError{404, "not_found", "No test " + id + " in this project. List them under Links › App links › Tests.", "id"}
	}
	from := map[string][]string{"start": {"suggested"}, "stop": {"running"}, "apply": {"won"}, "undo": {"applied"}, "dismiss": {"suggested", "won", "no_difference", "split_off", "stopped"}}[action]
	if from == nil {
		return "", &refError{400, "invalid_action", "action must be start, stop, apply, undo or dismiss.", "action"}
	}
	ok := false
	for _, f := range from {
		ok = ok || f == t.State
	}
	if !ok {
		return "", &refError{409, "wrong_state", fmt.Sprintf("This test is %s, so it can't %s. %s", strings.ReplaceAll(t.State, "_", " "), action, map[string]string{
			"start": "Only a suggested test starts.", "stop": "Only a running test stops.", "apply": "Only a test with a winner applies.", "undo": "Only an applied winner undoes.", "dismiss": "A running test stops first."}[action]), "action"}
	}
	if action == "apply" && t.Winner != t.Variant {
		return "", &refError{409, "nothing_to_apply", "Today's way won, so there is nothing to change. Dismiss the test.", "action"}
	}
	t0 := iso(now())
	next := map[string]string{"start": "running", "stop": "stopped", "apply": "applied", "undo": "undone", "dismiss": "dismissed"}[action]
	q := `UPDATE link_tests SET state = ?, updated_at = ?, decided_at = ?, decided_by = ?`
	args := []any{next, t0, t0, by}
	switch action {
	case "start":
		q += `, started_at = ?`
		args = append(args, t0)
	case "stop":
		q += `, ended_at = ?`
		args = append(args, t0)
	}
	res, err := s.db().ExecContext(ctx, q+` WHERE id = ? AND state = ?`, append(args, id, t.State)...)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return "", &refError{409, "already_live", "Another test or applied change already covers " + t.SourceName + " for this app. Finish or undo it first.", "id"}
		}
		return "", err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return "", &refError{409, "changed", "This test changed since you loaded it. Look again.", "id"}
	}
	s.loadRoutes(ctx)
	return map[string]string{
		"start":   fmt.Sprintf("Started: half of %s's taps on Android now go %s. It stops by itself at a clear winner, or after 4 weeks.", t.SourceName, pathWords[t.Variant]),
		"stop":    "Stopped: every tap goes the way it did before.",
		"apply":   fmt.Sprintf("Applied: all of %s's taps on Android now go %s. Undo puts it back.", t.SourceName, pathWords[t.Winner]),
		"undo":    fmt.Sprintf("Undone: %s's taps go %s again.", t.SourceName, pathWords[t.Control]),
		"dismiss": "Dismissed.",
	}[action], nil
}

/* ── HTTP ──
 * GET  /api/projects/{id}/link-tests            tests, and the sources a test can be asked for
 * POST /api/projects/{id}/link-tests            {app_id, source}: ask for a test (suggested)
 * POST /api/projects/{id}/link-tests/{tid}      {action}: start | stop | apply | undo | dismiss
 */

func (a *API) mountTests(mux *http.ServeMux, guard Guard) {
	mux.HandleFunc("GET /api/projects/{id}/link-tests", guard("viewer", a.listTests))
	mux.HandleFunc("POST /api/projects/{id}/link-tests", guard("editor", a.askTest))
	mux.HandleFunc("POST /api/projects/{id}/link-tests/{tid}", guard("editor", a.actTest))
}

type testSource struct {
	AppID  string  `json:"app_id"`
	Source string  `json:"source"`
	Name   string  `json:"name"`
	Path   string  `json:"path"`
	People int64   `json:"people"`
	Rate   float64 `json:"rate"`
}

func (a *API) listTests(w http.ResponseWriter, r *http.Request) {
	tests := a.S.loadTests(r.Context(), pid(r))
	if tests == nil {
		tests = []*LinkTest{}
	}
	sources := []testSource{}
	if a.Events != nil {
		for _, st := range a.watch().sourceStats(r.Context(), pid(r)) {
			sources = append(sources, testSource{AppID: st.app, Source: st.src, Name: st.name, Path: st.path, People: st.people, Rate: st.rate()})
		}
	}
	for _, t := range tests {
		if t.Result != nil && t.State == "running" {
			testVerdict(t.Result) // its note, in words
		}
	}
	out := make([]map[string]any, 0, len(tests))
	for _, t := range tests {
		b, _ := json.Marshal(t)
		var m map[string]any
		json.Unmarshal(b, &m)
		m["summary"] = t.summary()
		out = append(out, m)
	}
	send(w, 200, map[string]any{"tests": out, "sources": sources,
		"note": "Tests run on Android, where Google Play tells the app which tap an install came from. On iPhone the App Store passes nothing when a tap goes straight there."})
}

func (a *API) askTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AppID  string `json:"app_id"`
		Source string `json:"source"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	app := a.S.appsNow().get(in.AppID)
	if app == nil || app.ProjectID != pid(r) {
		send(w, 400, problem("invalid_app", "Send app_id: one of this project's apps, from GET /api/projects/{id}/link-apps.", "app_id"))
		return
	}
	if app.AndroidPackage == "" {
		send(w, 400, problem("no_android", "This app has no Android package, and tests run on Android. Add it under Links › App links › Edit.", "app_id"))
		return
	}
	name, control := "", ""
	for i := range inAppRules {
		if inAppRules[i].ID == in.Source {
			name, control = inAppRules[i].Name, map[bool]string{true: "landing", false: "store"}[inAppRules[i].landing]
		}
	}
	if in.Source == gmailRule.ID {
		name, control = gmailRule.Name, "store"
	}
	if name == "" {
		for _, b := range []string{"Chrome", "Samsung Internet", "Firefox", "Edge", "Opera", "Google app"} {
			if id, n := browserSource(b); id == in.Source {
				name, control = n, "store"
			}
		}
	}
	if name == "" {
		send(w, 400, problem("invalid_source", "Send source: an app's browser (instagram, tiktok, facebook, threads, line, gmail…) or a browser (chrome, samsung_internet, firefox, edge, opera, google).", "source"))
		return
	}
	variant := map[string]string{"landing": "store", "store": "landing"}[control]
	id, err := a.S.newTest(r.Context(), pid(r), app.ID, in.Source, name, control, variant, fmt.Sprintf("Asked for by a person: does %s do better for %s than %s?", pathWords[variant], name, pathWords[control]))
	if err != nil {
		send(w, 409, problem("already_live", "A test or applied change already covers "+name+" for this app. Finish, undo or dismiss it first.", "source"))
		return
	}
	t, _ := scanTest(a.db().QueryRowContext(r.Context(), `SELECT `+testCols+` FROM link_tests WHERE id = ?`, id))
	send(w, 201, t)
}

func (a *API) actTest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Action string `json:"action"`
	}
	json.NewDecoder(r.Body).Decode(&in)
	msg, err := a.S.ActTest(r.Context(), pid(r), r.PathValue("tid"), in.Action, a.who(r))
	var re *refError
	if errors.As(err, &re) {
		send(w, re.code, problem(re.key, re.msg, re.field))
		return
	}
	if err != nil {
		send(w, 500, problem("not_saved", "The test was not changed. Try again."))
		return
	}
	send(w, 200, map[string]any{"message": msg})
}
