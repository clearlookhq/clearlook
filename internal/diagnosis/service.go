package diagnosis

import (
	"bufio"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/clearlookhq/clearlook/internal/calm"
	"github.com/clearlookhq/clearlook/internal/gsc"
)

/* ─────────────────────────────────────────────────────────
 * THE SERVICE: when things run, and what is kept
 *
 *   daily     every website once, spread over 00:00 to 06:00 UTC
 *             (and as soon as there is room, if that was missed)
 *   watchers  homepage and robots.txt every 6 hours (watch.go)
 *   on ask    a new website at once; "Check again" up to 6 times a
 *             day a site
 *
 *   Low priority: at most a few sites at once, 2 requests at once in
 *   all, people's own requests first, and nothing while the machine
 *   is short of memory or busy. Sample projects and apps are skipped.
 * ───────────────────────────────────────────────────────── */

// Search is what Diagnosis needs of Search Console (internal/gsc)
type Search interface {
	Connection(ctx context.Context, project int64) gsc.Connection
	Read(ctx context.Context, project int64, host string, from, to time.Time) (gsc.Numbers, error)
	Days(ctx context.Context, project int64, host string, from, to time.Time) ([]gsc.DayRow, error)
	Split(ctx context.Context, project int64, host, dim string, from, to time.Time) ([]gsc.Row, error)
	Inspect(ctx context.Context, project int64, page string) (gsc.Inspection, error)
	Sitemaps(ctx context.Context, project int64) (int, time.Time, error)
}

type userFn = func(*http.Request) int64

// Alert is something that just changed for the worse, or went back to how it was
type Alert struct {
	ProjectID            int64
	Key                  string // noindex | robots | preview | ai:OAI-SearchBot
	Firing               bool
	Title, Summary, Link string
}

type Service struct {
	DB     *sql.DB
	Events *sql.DB // nil without the event store
	Fetch  *Fetcher
	Search Search
	Ranges *Ranges
	// Stuck is where most people got stuck in the last 28 days (the query engine's answer)
	Stuck func(ctx context.Context, project int64, now time.Time) []Stuck
	// Tell passes an alert to the project's channels
	Tell func(ctx context.Context, a Alert)
	// UserID is who is asking
	UserID userFn

	// Out reads other people's sites: links, comparisons, public sources. It must be PublicOnly; nil = Fetch
	Out *Fetcher
	// Walk is how many more pages are read after each check, slowly; 0 = none
	Walk int
	// AskWeb asks four open sources about the domain (mentions.go)
	AskWeb bool
	// Ask is the instance's own model, for a second reading of the homepage (reading.go); nil = off
	Ask func(ctx context.Context, system, user string) (string, error)
	// Write is the instance's own model writing a draft, only when someone presses for one (draft.go)
	Write      func(ctx context.Context, system, user string) (string, error)
	WriteReady func(ctx context.Context) bool
	// Jev answers closed questions about the homepage (jev.go). Where it is set, Ask is only its stand in
	Jev *Jev

	PageSpeedKey, PageSpeedURL string
	Registered                 func(ctx context.Context, host string) time.Time // tests
	// RankKey is the instance's own Open PageRank key; without one it isn't asked
	RankKey string
	// Mail looks up a domain's email records; nil = DNS
	Mail   func(ctx context.Context, domain string) *Mail
	Now    func() time.Time // tests
	Retry  time.Duration    // between two looks at a homepage that failed; 0 = 5 seconds
	PerDay int              // "Check again" a day; 0 = 6

	mu      sync.Mutex
	running map[int64]*progress
	walking map[int64]bool
	webAt   map[string]string        // tests
	peerAt  func(host string) string // tests
	lanes   chan struct{}
	once    sync.Once
	reading chan struct{} // one page is taken apart at a time
}

type progress struct {
	Started time.Time `json:"started_at"`
	Steps   []string  `json:"steps"` // the last one is being done now
	done    chan struct{}
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) retry() time.Duration {
	if s.Retry == 0 {
		return 5 * time.Second
	}
	return s.Retry
}

func (s *Service) init() {
	s.once.Do(func() {
		s.running = map[int64]*progress{}
		s.lanes = make(chan struct{}, 4)
		s.reading = make(chan struct{}, 1)
		if s.Fetch == nil {
			s.Fetch = &Fetcher{}
		}
	})
}

// site: a project's address, and why it isn't checked when it isn't
func (s *Service) site(ctx context.Context, pid int64) (site, skip string) {
	var demo bool
	s.DB.QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.site_url'), ''), json_extract(settings, '$.demo') IS NOT NULL FROM projects WHERE id = ?`, pid).Scan(&site, &demo)
	switch {
	case demo:
		return site, "demo"
	case site == "":
		var apps int
		s.DB.QueryRowContext(ctx, `SELECT count(*) FROM mobile_apps WHERE project_id = ?`, pid).Scan(&apps)
		if apps > 0 {
			return "", "app"
		}
		return "", "no_site"
	}
	return site, ""
}

// View is the verdict and stages with some causes set aside
type View struct {
	Verdict Verdict `json:"verdict"`
	Stages  []Stage `json:"stages"`
}

// kept is a report as stored: with what it would say if its first cause were hidden, then the next
type kept struct {
	Report
	Views []View `json:"views"`
	Asked string `json:"asked"` // the project's address at the time
}

// Conclude diagnoses, then again with each verdict's cause set aside, so hiding one answers at once
func Conclude(in *Input) *kept {
	x := *in
	x.Hidden, x.Silenced = map[string]string{}, map[string]bool{}
	k := &kept{Report: *Diagnose(&x)}
	r := &k.Report
	for n := 0; n < 12; n++ {
		k.Views = append(k.Views, View{r.Verdict, r.Stages})
		c := r.Verdict.Cause
		if c == "" || r.Verdict.State == "unreachable" {
			break
		}
		x.Hidden[c], x.Silenced[c] = "hidden", true
		r = Diagnose(&x)
	}
	return k
}

// pick is the first view whose cause nobody hid
func (k *kept) pick(hidden map[string]string) View {
	for _, v := range k.Views {
		if v.Verdict.Cause == "" || hidden[v.Verdict.Cause] == "" || v.Verdict.State == "unreachable" {
			return v
		}
	}
	return k.Views[len(k.Views)-1]
}

var errBusy = errors.New("already being checked")

// Check looks at a site now and keeps the answer
func (s *Service) Check(ctx context.Context, pid int64) error {
	s.init()
	site, skip := s.site(ctx, pid)
	if skip != "" {
		return errors.New(skip)
	}
	s.mu.Lock()
	if s.running[pid] != nil {
		s.mu.Unlock()
		return errBusy
	}
	p := &progress{Started: s.now(), done: make(chan struct{})}
	s.running[pid] = p
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.running, pid)
		s.mu.Unlock()
		close(p.done)
	}()
	select {
	case s.lanes <- struct{}{}:
		defer func() { <-s.lanes }()
	case <-ctx.Done():
		return ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	in, err := s.gather(ctx, pid, site, scope{}, func(step string) {
		s.mu.Lock()
		p.Steps = append(p.Steps, step)
		s.mu.Unlock()
	})
	if err != nil {
		slog.Info("diagnosis", "project_id", pid, "err", err)
		return err
	}
	// removed while we were looking: its figures go too
	if in.Google.ok() && !s.Search.Connection(ctx, pid).Connected {
		in.Google = &GoogleData{State: "none"}
	}
	k := Conclude(in)
	k.Asked = site
	if err := s.store(ctx, pid, k, in); err != nil {
		return err
	}
	s.prove(ctx, pid, in)
	s.stroller(pid, in)
	return nil
}

func (s *Service) lastGood(ctx context.Context, pid int64) time.Time {
	var at string
	s.DB.QueryRowContext(ctx, `SELECT ran_at FROM diagnosis_runs WHERE project_id = ? AND state NOT IN ('unreachable', 'blocked_check') ORDER BY ran_at DESC LIMIT 1`, pid).Scan(&at)
	return parseAt(at)
}

// store keeps the run, its checks, and what became of each issue
func (s *Service) store(ctx context.Context, pid int64, k *kept, in *Input) error {
	b, err := json.Marshal(k)
	if err != nil {
		return err
	}
	at := in.Now.UTC().Format(time.RFC3339)
	// judged as another kind of site than last time: what is no longer looked for wasn't fixed
	rejudged := true
	if was := s.load(ctx, pid, k.Asked); was != nil && was.Goal.judged() == k.Goal.judged() {
		rejudged = false
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO diagnosis_runs (project_id, ran_at, rules_version, state, cause, report, stages) VALUES (?, ?, ?, ?, ?, ?, ?)`, pid, at, R.Version, k.Verdict.State, k.Verdict.Cause, string(b), stageWords(k.Stages)); err != nil {
		return err
	}
	// the last two runs whole (the latest, and the last good one); older ones keep only their verdict
	tx.ExecContext(ctx, `UPDATE diagnosis_runs SET report = '{}' WHERE project_id = ? AND id NOT IN (SELECT id FROM diagnosis_runs WHERE project_id = ? ORDER BY ran_at DESC, id DESC LIMIT 2)`, pid, pid)
	tx.ExecContext(ctx, `DELETE FROM diagnosis_runs WHERE project_id = ? AND ran_at < ?`, pid, in.Now.AddDate(0, -13, 0).UTC().Format(time.RFC3339))
	tx.ExecContext(ctx, `DELETE FROM diagnosis_checks WHERE project_id = ?`, pid)
	status := map[string]string{}
	for _, c := range k.Checks {
		status[c.ID] = c.Status
		tx.ExecContext(ctx, `INSERT OR REPLACE INTO diagnosis_checks (project_id, check_id, path, status, source, value, rules_version, checked_at) VALUES (?, ?, '', ?, ?, ?, ?, ?)`, pid, c.ID, c.Status, c.Source, c.Value, R.Version, at)
	}
	seen := map[string]bool{}
	var back []Issue
	known := 0
	tx.QueryRowContext(ctx, `SELECT count(*) FROM diagnosis_runs WHERE project_id = ? AND ran_at < ? AND state <> 'failed'`, pid, at).Scan(&known)
	looked := map[string]bool{}
	for _, l := range in.Pages {
		looked[l.Path] = l.SkipsRobots || (l.Browser != nil && l.Browser.Problem == "")
	}
	for _, i := range append(append([]Issue{}, k.Issues...), k.Possible...) {
		if seen[i.ID] {
			continue
		}
		seen[i.ID] = true
		was, err := sawIssue(ctx, tx, pid, i.ID, at, i.Pages)
		if err != nil {
			return err
		}
		if was == "fixed" {
			back = append(back, i)
		}
		// something that keeps Google out appeared on a site we already knew
		if i.Blocking && (was == "fixed" || was == "" && known > 0) {
			tx.ExecContext(ctx, `INSERT INTO diagnosis_events (project_id, at, kind, path, text) VALUES (?, ?, 'blocked', ?, ?)`, pid, at, first(i.Pages), clip(strings.TrimSuffix(i.Title, "."), 300))
		}
	}
	// gone only when the check looked and passed: "couldn't look" leaves an issue open
	rows, err := tx.QueryContext(ctx, `SELECT id, pages FROM diagnosis_issues WHERE project_id = ? AND status = 'open'`, pid)
	if err != nil {
		return err
	}
	var gone []string
	for rows.Next() {
		var id, list string
		rows.Scan(&id, &list)
		var pages []string
		json.Unmarshal([]byte(list), &pages)
		read := true // a page we didn't get to see proves nothing about itself
		for n, p := range pages {
			read = read && (n > 2 || !onPage[id] && !strings.HasPrefix(id, "W") || looked[p] || in.Gone[p] != "")
		}
		if !seen[id] && read && (status[id] == "pass" || status[id] == "info") {
			gone = append(gone, id)
		}
	}
	rows.Close()
	for _, id := range gone {
		if rejudged && strings.HasPrefix(id, "W") {
			tx.ExecContext(ctx, `DELETE FROM diagnosis_issues WHERE project_id = ? AND id = ?`, pid, id)
			continue
		}
		if err := fixedNow(ctx, tx, pid, id, at, in.Gone); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.cameBack(ctx, pid, in.Host, back)
	return nil
}

func first(x []string) string {
	if len(x) == 0 {
		return ""
	}
	return x[0]
}

func stageWords(in []Stage) string {
	m := map[string]string{}
	for _, x := range in {
		m[x.ID] = x.Status
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// cameBack tells about fixes that didn't last: once, together. What is measured in visits can cross its
// line and back on its own, so only what is seen on the pages counts
func (s *Service) cameBack(ctx context.Context, pid int64, host string, back []Issue) {
	var names []string
	key := ""
	for _, i := range back {
		if onPage[i.ID] && i.Hidden == "" && i.Confidence != "low" {
			names = append(names, i.Title)
			if key == "" {
				key = i.ID
			}
			s.note(ctx, pid, Event{At: s.now(), Kind: "back", Path: first(i.Pages), Text: "Came back: " + i.Title})
		}
	}
	if len(names) == 0 {
		return
	}
	title := "Back after it was fixed: " + names[0]
	if len(names) > 1 {
		title = fmt.Sprintf("%d fixes on %s came undone", len(names), strings.TrimPrefix(host, "www."))
	}
	s.tell(ctx, Alert{ProjectID: pid, Key: "back:" + key, Firing: true, Title: title, Summary: strings.Join(names, ". ") + ". The last check saw it again, so a later change to the site may have undone the fix."})
}

type execer interface {
	ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error)
}

// sawIssue: new, still there, or back after it was fixed. It says what the issue was before: "", open or fixed
func sawIssue(ctx context.Context, db querier, pid int64, id, at string, pages []string) (was string, err error) {
	if err := db.QueryRowContext(ctx, `SELECT status FROM diagnosis_issues WHERE project_id = ? AND id = ?`, pid, id).Scan(&was); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if pages == nil {
		pages = []string{}
	}
	list, _ := json.Marshal(pages[:min(len(pages), 200)])
	_, err = db.ExecContext(ctx, `INSERT INTO diagnosis_issues (project_id, id, first_seen, last_seen, pages) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (project_id, id) DO UPDATE SET last_seen = excluded.last_seen, pages = excluded.pages,
			reopened_at = CASE WHEN status = 'fixed' THEN excluded.last_seen ELSE reopened_at END,
			marked_at = CASE WHEN status = 'fixed' THEN NULL ELSE marked_at END,
			status = 'open'`, pid, id, at, at, string(list))
	if err == nil && was == "fixed" {
		_, err = db.ExecContext(ctx, `UPDATE diagnosis_proofs SET state = 'back', closed_at = ? WHERE project_id = ? AND issue = ? AND state <> 'back'`, at, pid, id)
	}
	return was, err
}

/* ── the schedule ── */

// room says whether the machine has room for background work (Linux; elsewhere always)
func room() bool {
	if f, err := os.Open("/proc/meminfo"); err == nil {
		defer f.Close()
		sc := bufio.NewScanner(f)
		for sc.Scan() {
			if k, v, ok := strings.Cut(sc.Text(), ":"); ok && k == "MemAvailable" {
				if kb, _ := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), " kB")); kb > 0 && kb < 200*1024 {
					return false
				}
			}
		}
	}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			if l, _ := strconv.ParseFloat(f[0], 64); l > 0.7*float64(runtime.NumCPU()) {
				return false
			}
		}
	}
	return true
}

type job struct {
	id   int64
	site string
}

func (s *Service) sites(ctx context.Context) []job {
	rows, err := s.DB.QueryContext(ctx, `SELECT id, json_extract(settings, '$.site_url') FROM projects WHERE coalesce(json_extract(settings, '$.site_url'), '') <> '' AND json_extract(settings, '$.demo') IS NULL ORDER BY id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []job
	for rows.Next() {
		var j job
		rows.Scan(&j.id, &j.site)
		out = append(out, j)
	}
	return out
}

// due says whether a site's daily run is due: at its own minute between 00:00 and 06:00 UTC, or any
// time after when the last run is over a day old
func due(now, last time.Time, pid int64) bool {
	mine := now.Truncate(24 * time.Hour).Add(time.Duration(pid*37%360) * time.Minute)
	return (!now.Before(mine) && last.Before(mine) && now.Sub(last) > 12*time.Hour) || now.Sub(last) > 30*time.Hour
}

// Run checks sites on schedule until ctx ends
func (s *Service) Run(ctx context.Context) {
	s.init()
	t := time.NewTicker(3 * time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		s.daily(ctx)
		s.watchAll(ctx)
	}
}

func (s *Service) daily(ctx context.Context) {
	last := map[int64]time.Time{}
	if rows, err := s.DB.QueryContext(ctx, `SELECT project_id, max(ran_at) FROM diagnosis_runs GROUP BY project_id`); err == nil {
		for rows.Next() {
			var id int64
			var at string
			rows.Scan(&id, &at)
			last[id] = parseAt(at)
		}
		rows.Close()
	}
	var wg sync.WaitGroup
	lanes := make(chan struct{}, 3) // one lane stays free for people pressing Check again
	for _, j := range s.sites(ctx) {
		if ctx.Err() != nil || !due(s.now(), last[j.id], j.id) {
			continue
		}
		if calm.On.Load() && !room() {
			break // the next tick tries again
		}
		calm.Yield(ctx, 5*time.Second)
		lanes <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-lanes; wg.Done() }()
			if err := s.Check(ctx, j.id); err != nil && !errors.Is(err, errBusy) {
				// nothing was kept: leave a mark, so a site that can't be checked isn't tried every 3 minutes
				slog.Info("diagnosis not finished", "project_id", j.id, "err", err)
				s.DB.ExecContext(ctx, `INSERT INTO diagnosis_runs (project_id, ran_at, rules_version, state, report) VALUES (?, ?, ?, 'failed', '{}')`, j.id, s.now().Format(time.RFC3339), R.Version)
			}
		}()
	}
	wg.Wait()
}

// Soon checks a site in the background (a new website, or Search Console just connected)
func (s *Service) Soon(pid int64) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		defer cancel()
		s.Check(ctx, pid)
	}()
}

// ForgetGoogle removes everything that came from Search Console, when its connection is removed
func (s *Service) ForgetGoogle(ctx context.Context, pid int64) {
	s.DB.ExecContext(ctx, `DELETE FROM diagnosis_cache WHERE project_id = ? AND key LIKE 'gsc:%'`, pid)
	s.DB.ExecContext(ctx, `DELETE FROM diagnosis_runs WHERE project_id = ?`, pid)
	s.DB.ExecContext(ctx, `DELETE FROM diagnosis_checks WHERE project_id = ? AND source = 'search_console'`, pid)
	s.Soon(pid)
}
