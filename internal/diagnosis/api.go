package diagnosis

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	s.init()
	p := "/api/projects/{id}/diagnosis"
	mux.HandleFunc("GET "+p, guard("viewer", s.get))
	mux.HandleFunc("GET "+p+"/shot", guard("viewer", s.shot))
	mux.HandleFunc("POST "+p+"/check", guard("editor", s.checkNow))
	mux.HandleFunc("POST "+p+"/site", guard("editor", s.setSite))
	mux.HandleFunc("POST "+p+"/issues/{issue}", guard("editor", s.act))
	mux.HandleFunc("POST "+p+"/issues/{issue}/verify", guard("viewer", s.verify))
	mux.HandleFunc("POST "+p+"/issues/{issue}/draft", guard("editor", s.draft))
	mux.HandleFunc("POST "+p+"/wrong", guard("editor", s.wrong))
	mux.HandleFunc("POST "+p+"/intended", guard("editor", s.intended))
	mux.HandleFunc("POST "+p+"/indexnow", guard("editor", s.indexnow))
}

func pidOf(r *http.Request) int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, code, msg string) {
	send(w, status, map[string]string{"code": code, "message": msg})
}

func readJSON(r *http.Request, v any) {
	if r.Body != nil {
		json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(v)
	}
}

type record struct {
	ID         string `json:"id"`
	Title      string `json:"title"`
	status     string
	hidden     string
	FirstSeen  string `json:"first_seen"`
	lastSeen   string
	markedAt   string
	markedBy   string
	FixedAt    string `json:"fixed_at"`
	reopenedAt string
	pages      []string
}

func (s *Service) records(ctx context.Context, pid int64) map[string]record {
	out := map[string]record{}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, status, hidden, first_seen, last_seen, coalesce(marked_at, ''), marked_by, coalesce(fixed_at, ''), coalesce(reopened_at, ''), pages FROM diagnosis_issues WHERE project_id = ?`, pid)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var x record
		var list string
		rows.Scan(&x.ID, &x.status, &x.hidden, &x.FirstSeen, &x.lastSeen, &x.markedAt, &x.markedBy, &x.FixedAt, &x.reopenedAt, &list)
		json.Unmarshal([]byte(list), &x.pages)
		x.Title = R.Check(x.ID).Title
		out[x.ID] = x
	}
	return out
}

// Change is something the watchers saw change for the worse, still so
type Change struct {
	Key      string `json:"key"`
	Title    string `json:"title"`
	At       string `json:"at"`
	Intended bool   `json:"intended"`
}

// Answer is what the page, the MCP tools and the emails read
type Answer struct {
	State   string    `json:"state"` // ok | checking | no_site | app | demo
	Site    string    `json:"site"`
	Report  *Report   `json:"report"`
	Running *progress `json:"running"`
	// FailedAt: the last try didn't finish, so the report is from before it
	FailedAt   string   `json:"failed_at,omitempty"`
	ChecksLeft int      `json:"checks_left"`
	Fixed      []record `json:"fixed"`
	Proofs     []Proof  `json:"proofs"` // what became of each fix
	Changes    []Change `json:"changes"`
	Sample     bool     `json:"sample"`
	Kind       string   `json:"kind"`           // what the owner says the site is; "" = we work it out
	Goal       string   `json:"goal,omitempty"` // its job in their own words
	Peers      []string `json:"peers"`          // sites they compare with
	Lab        bool     `json:"lab"`            // this server can ask Google for a phone test
	Drafts     []string `json:"drafts"`         // problems its model can write a draft for; none without a model
}

// Latest is the answer now: the last report, with what people did with it since
func (s *Service) Latest(ctx context.Context, pid int64) Answer {
	s.init()
	out := Answer{Fixed: []record{}, Proofs: []Proof{}, Changes: []Change{}, Peers: []string{}, Lab: s.PageSpeedKey != "", Drafts: s.draftable(ctx), ChecksLeft: s.left(ctx, pid)}
	site, skip := s.site(ctx, pid)
	out.Site = site
	s.mu.Lock()
	if p := s.running[pid]; p != nil {
		out.Running = &progress{Started: p.Started, Steps: append([]string{}, p.Steps...)}
	}
	s.mu.Unlock()
	var k *kept
	if skip == "demo" {
		k, skip = s.demo(ctx, pid, site), ""
		out.ChecksLeft, out.Sample = 0, true
		out.Peers = []string{}
		if k != nil && k.Compared != nil {
			for _, p := range k.Compared.Peers {
				out.Peers = append(out.Peers, p.Host)
			}
		}
	} else if skip != "" {
		out.State = skip
		return out
	} else {
		k = s.load(ctx, pid, site)
		var state, at string
		s.DB.QueryRowContext(ctx, `SELECT state, ran_at FROM diagnosis_runs WHERE project_id = ? ORDER BY ran_at DESC, id DESC LIMIT 1`, pid).Scan(&state, &at)
		if state == "failed" {
			out.FailedAt = at
		}
	}
	if k == nil {
		out.State = "checking"
		if out.Running == nil {
			s.Soon(pid)
			out.Running = &progress{Started: s.now(), Steps: []string{"Opening your homepage"}}
		}
		return out
	}
	out.State = "ok"
	if !out.Sample {
		if out.Kind, out.Peers = s.told(ctx, pid); out.Peers == nil {
			out.Peers = []string{}
		}
		out.Goal = s.wants(ctx, pid)
		k.Walk = s.strolled(ctx, pid, hostName(k.Site)).report() // read after the report, and since
	}
	rec := s.records(ctx, pid)
	aside := map[string]string{}
	for id, x := range rec {
		if strings.HasPrefix(id, "fall_") { // "this isn't why" about one fall says nothing about the next
			if parseAt(x.lastSeen).After(s.now().AddDate(0, 0, -60)) {
				aside[id] = x.hidden
			}
		} else if x.hidden != "" {
			aside[id] = x.hidden
		} else if x.status == "fixed" {
			aside[id] = "fixed"
			if parseAt(x.FixedAt).After(s.now().AddDate(0, 0, -30)) {
				out.Fixed = append(out.Fixed, x)
			}
		}
	}
	r := &k.Report
	v := k.pick(aside)
	r.Verdict, r.Stages = v.Verdict, v.Stages
	with := func(in []Issue) []Issue {
		o := []Issue{}
		for _, i := range in {
			x := rec[i.ID]
			if x.status == "fixed" {
				continue
			}
			i.Hidden, i.FirstSeen, i.MarkedAt, i.MarkedBy, i.ReopenedAt = x.hidden, x.FirstSeen, x.markedAt, x.markedBy, x.reopenedAt
			o = append(o, i)
		}
		return o
	}
	r.Issues, r.Possible = with(r.Issues), with(r.Possible)
	out.Report = r
	if out.Sample {
		out.Proofs = demoProofs(s.now())
	} else {
		out.Proofs = s.proofs(ctx, pid, r.Google == "ok" || r.Google == "stale", r.Connected)
	}
	if rows, err := s.DB.QueryContext(ctx, `SELECT key, value, changed_at, intended FROM diagnosis_watch WHERE project_id = ? AND value <> 'ok' AND NOT (key = 'preview' AND value = 'none') AND alerted_at IS NOT NULL ORDER BY changed_at DESC`, pid); err == nil {
		for rows.Next() {
			var c Change
			var v string
			rows.Scan(&c.Key, &v, &c.At, &c.Intended)
			if c.Title, _ = alertWords(c.Key, hostName(site), v); strings.HasPrefix(c.Key, "ai:") {
				c.Title = agentLabel(strings.TrimPrefix(c.Key, "ai:")) + " can no longer read your site"
			}
			out.Changes = append(out.Changes, c)
		}
		rows.Close()
	}
	return out
}

// load is the last finished report, if it is about the site the project has now
func (s *Service) load(ctx context.Context, pid int64, site string) *kept {
	var b string
	if s.DB.QueryRowContext(ctx, `SELECT report FROM diagnosis_runs WHERE project_id = ? AND report <> '{}' ORDER BY ran_at DESC, id DESC LIMIT 1`, pid).Scan(&b) != nil {
		return nil
	}
	k := &kept{}
	if json.Unmarshal([]byte(b), k) != nil || len(k.Views) == 0 || !strings.EqualFold(hostName(k.Asked), hostName(site)) {
		return nil
	}
	return k
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	send(w, 200, s.Latest(r.Context(), pidOf(r)))
}

func (s *Service) shot(w http.ResponseWriter, r *http.Request) {
	var d string
	if _, ok := s.cached(r.Context(), pidOf(r), "shot:"+r.URL.Query().Get("path"), &d); !ok {
		http.NotFound(w, r)
		return
	}
	kind, b := picture(d)
	if kind == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=600")
	w.Write(b)
}

/* ── "Check again", at most 6 a day a site ── */

type asks struct {
	Day string
	N   int
}

func (s *Service) perDay() int {
	if s.PerDay == 0 {
		return 6
	}
	return s.PerDay
}

func (s *Service) left(ctx context.Context, pid int64) int {
	var a asks
	s.cached(ctx, pid, "asks", &a)
	if a.Day != s.now().Format("2006-01-02") {
		return s.perDay()
	}
	return max(0, s.perDay()-a.N)
}

// take uses one of today's checks; false when there are none left
func (s *Service) take(ctx context.Context, pid int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	var a asks
	s.cached(ctx, pid, "asks", &a)
	if day := s.now().Format("2006-01-02"); a.Day != day {
		a = asks{Day: day}
	}
	if a.N >= s.perDay() {
		return false
	}
	a.N++
	s.keep(ctx, pid, "asks", a)
	return true
}

const usedUp = "That was today's last check for this site. The next one runs by itself tonight."

// ready says why a site can't be checked, if it can't
func (s *Service) ready(w http.ResponseWriter, r *http.Request) bool {
	switch _, skip := s.site(r.Context(), pidOf(r)); skip {
	case "":
		return true
	case "demo":
		fail(w, 403, "demo", "This is sample data, so there is no site to check.")
	case "app":
		fail(w, 400, "app", "Diagnosis is for websites. App health covers your app.")
	default:
		fail(w, 400, "no_site", "Add your site's address first, under Connect your site.")
	}
	return false
}

func (s *Service) checkNow(w http.ResponseWriter, r *http.Request) {
	pid := pidOf(r)
	if !s.ready(w, r) {
		return
	}
	s.mu.Lock()
	busy := s.running[pid] != nil
	s.mu.Unlock()
	if !busy {
		if !s.take(r.Context(), pid) {
			fail(w, 429, "used_up", usedUp)
			return
		}
		s.Soon(pid)
	}
	send(w, 202, map[string]any{"running": true, "checks_left": s.left(r.Context(), pid)})
}

func (s *Service) act(w http.ResponseWriter, r *http.Request) {
	ctx, pid, id := r.Context(), pidOf(r), r.PathValue("issue")
	var in struct {
		Action string `json:"action"`
		By     string `json:"by"`
		Note   string `json:"note"`
	}
	readJSON(r, &in)
	if R.Check(id).ID == "" {
		fail(w, 404, "not_found", "There is no such problem on this site.")
		return
	}
	if !s.ready(w, r) {
		return
	}
	at := s.now().Format(time.RFC3339)
	set := func(q string, args ...any) bool {
		res, err := s.DB.ExecContext(ctx, q, args...)
		if err != nil {
			fail(w, 500, "internal", "That could not be saved. Try again.")
			return false
		}
		if n, _ := res.RowsAffected(); n == 0 {
			fail(w, 404, "not_found", "There is no such problem on this site.")
			return false
		}
		return true
	}
	switch in.Action {
	case "fixed":
		by := "person"
		if in.By == "agent" {
			by = "agent"
		}
		if !set(`UPDATE diagnosis_issues SET marked_at = ?, marked_by = ?, hidden = '' WHERE project_id = ? AND id = ?`, at, by, pid, id) {
			return
		}
		send(w, 200, map[string]any{"ok": true})
		return
	case "helped": // it did something: we count it, and nothing else changes
		note(ctx, s.DB, s.now(), id, "helped", "")
	case "ignored", "cant_change", "wrong", "intentional":
		if in.Action == "intentional" { // the way they want it, which is another thing than living with it
			note(ctx, s.DB, s.now(), id, "intentional", "")
			in.Action = "ignored"
		}
		if !set(`UPDATE diagnosis_issues SET hidden = ? WHERE project_id = ? AND id = ?`, in.Action, pid, id) {
			return
		}
		if in.Action == "wrong" {
			s.feedback(ctx, r, pid, id, in.Note)
		}
	case "show":
		if !set(`UPDATE diagnosis_issues SET hidden = '' WHERE project_id = ? AND id = ?`, pid, id) {
			return
		}
	default:
		fail(w, 400, "invalid_action", "Choose fixed, ignored, intentional, cant_change, wrong, helped or show.")
		return
	}
	send(w, 200, map[string]any{"ok": true})
}

func (s *Service) feedback(ctx context.Context, r *http.Request, pid int64, cause, note string) {
	var uid any
	if s.UserID != nil {
		if u := s.UserID(r); u != 0 {
			uid = u
		}
	}
	s.DB.ExecContext(ctx, `INSERT INTO diagnosis_feedback (project_id, cause, note, user_id, created_at) VALUES (?, ?, ?, ?, ?)`, pid, cause, clip(strings.TrimSpace(note), 1000), uid, s.now().Format(time.RFC3339))
}

// wrong: "This isn't why". The cause stops being the verdict for this site.
func (s *Service) wrong(w http.ResponseWriter, r *http.Request) {
	var in struct{ Cause, State, Note string }
	readJSON(r, &in)
	if !s.ready(w, r) {
		return
	}
	pid := pidOf(r)
	if R.Check(in.Cause).ID != "" {
		s.DB.ExecContext(r.Context(), `UPDATE diagnosis_issues SET hidden = 'wrong' WHERE project_id = ? AND id = ?`, pid, in.Cause)
	} else if strings.HasPrefix(in.Cause, "fall_") && en.Verdicts["fell_"+strings.TrimPrefix(in.Cause, "fall_")].Title != "" {
		at := s.now().Format(time.RFC3339)
		s.DB.ExecContext(r.Context(), `INSERT INTO diagnosis_issues (project_id, id, hidden, first_seen, last_seen) VALUES (?, ?, 'wrong', ?, ?) ON CONFLICT (project_id, id) DO UPDATE SET hidden = 'wrong', last_seen = excluded.last_seen`, pid, in.Cause, at, at)
	} else {
		in.Cause = clip(in.State, 40)
	}
	s.feedback(r.Context(), r, pid, in.Cause, in.Note)
	send(w, 200, map[string]any{"ok": true})
}

func (s *Service) intended(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Key      string `json:"key"`
		Intended bool   `json:"intended"`
	}
	readJSON(r, &in)
	res, err := s.DB.ExecContext(r.Context(), `UPDATE diagnosis_watch SET intended = ? WHERE project_id = ? AND key = ?`, in.Intended, pidOf(r), in.Key)
	if err != nil {
		fail(w, 500, "internal", "That could not be saved. Try again.")
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		fail(w, 404, "not_found", "Nothing by that name is being watched.")
		return
	}
	send(w, 200, map[string]any{"ok": true})
}

/* ── verify: look at one problem again, now ── */

// seen on the pages themselves, so a second look at those pages settles it
var onPage = map[string]bool{"A1": true, "A2": true, "A3": true, "A4": true, "A6": true, "C1": true, "C2": true, "C3": true, "D1": true, "D2": true, "G4": true}

// measured in visits, so no look settles it today
var inVisits = map[string]bool{"A8": true, "B1": true, "C5": true, "G1": true, "G2": true}

// Verified is the answer to "is it gone?"
type Verified struct {
	ID       string `json:"id"`
	Status   string `json:"status"` // fixed | still_there | cant_tell
	Text     string `json:"text"`
	Evidence []Fact `json:"evidence"`
}

func (s *Service) verify(w http.ResponseWriter, r *http.Request) {
	pid, id := pidOf(r), r.PathValue("issue")
	if !s.ready(w, r) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 100*time.Second)
	defer cancel()
	v, err := s.Verify(ctx, pid, id)
	switch {
	case errors.Is(err, errUsedUp):
		fail(w, 429, "used_up", usedUp)
	case errors.Is(err, errNoIssue):
		fail(w, 404, "not_found", "There is no such problem on this site.")
	case errors.Is(err, errBusy):
		fail(w, 409, "busy", "This site is being checked now. Ask again in a minute.")
	case err != nil:
		fail(w, 502, "not_checked", "We couldn't look at your site just now. Try again in a minute.")
	default:
		send(w, 200, v)
	}
}

var errUsedUp, errNoIssue = errors.New("no checks left today"), errors.New("no such issue")

// Verify looks at one issue again and writes down what it saw
func (s *Service) Verify(ctx context.Context, pid int64, id string) (*Verified, error) {
	s.init()
	a := s.Latest(ctx, pid)
	rec, known := s.records(ctx, pid)[id]
	if !known || a.Report == nil {
		return nil, errNoIssue
	}
	var i *Issue
	for _, l := range [][]Issue{a.Report.Issues, a.Report.Possible} {
		for n := range l {
			if l[n].ID == id {
				i = &l[n]
			}
		}
	}
	if rec.status == "fixed" || i == nil {
		return &Verified{ID: id, Status: "fixed", Text: "Fixed. The last check no longer saw it.", Evidence: []Fact{}}, nil
	}
	if inVisits[id] {
		return &Verified{ID: id, Status: "cant_tell", Text: "This one is measured in real visits, so it shows in the daily check once enough people have come. " + i.Wait, Evidence: i.Evidence}, nil
	}
	if !s.take(ctx, pid) {
		return nil, errUsedUp
	}
	at := s.now().Format(time.RFC3339)
	if !onPage[id] {
		if err := s.Check(ctx, pid); err != nil {
			return nil, err
		}
		if s.records(ctx, pid)[id].status == "fixed" {
			return &Verified{ID: id, Status: "fixed", Text: "Fixed. We looked again and it is gone.", Evidence: []Fact{}}, nil
		}
		return &Verified{ID: id, Status: "still_there", Text: "We still see the problem.", Evidence: i.Evidence}, nil
	}
	pages := i.Pages
	if len(pages) > 10 {
		pages = pages[:10]
	}
	if len(pages) == 0 {
		pages = []string{"/"}
	}
	site, _ := s.site(ctx, pid)
	select {
	case s.lanes <- struct{}{}:
		defer func() { <-s.lanes }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	in, err := s.gather(ctx, pid, site, scope{pages: pages}, func(string) {})
	if err != nil {
		return nil, err
	}
	r := Diagnose(in)
	for _, l := range [][]Issue{r.Issues, r.Possible} {
		for _, x := range l {
			if x.ID == id {
				sawIssue(ctx, s.DB, pid, id, at, rec.pages)
				return &Verified{ID: id, Status: "still_there", Text: "We still see the problem. " + x.Text, Evidence: x.Evidence}, nil
			}
		}
	}
	status := ""
	for _, c := range r.Checks {
		if c.ID == id {
			status = c.Status
		}
	}
	// a page that can't be read proves nothing
	for _, l := range in.Pages {
		if id != "A3" && id != "A1" && (l.Browser == nil || !l.Browser.OK()) && !l.SkipsRobots {
			status = "unknown"
		}
	}
	if status != "pass" && status != "info" {
		return &Verified{ID: id, Status: "cant_tell", Text: "We couldn't read the page, so we can't say yet.", Evidence: []Fact{}}, nil
	}
	fixedNow(ctx, s.DB, pid, id, at, in.Gone)
	return &Verified{ID: id, Status: "fixed", Text: "Fixed. We looked again and it is gone. " + i.Wait, Evidence: []Fact{}}, nil
}

/* ── IndexNow (R4.4): tells Bing and Copilot about the site's pages, once its key file is in place ── */

func (s *Service) indexnow(w http.ResponseWriter, r *http.Request) {
	ctx, pid := r.Context(), pidOf(r)
	if !s.ready(w, r) {
		return
	}
	var key string
	if _, ok := s.cached(ctx, pid, "indexnow", &key); !ok || key == "" {
		b := make([]byte, 16)
		rand.Read(b)
		key = hex.EncodeToString(b)
		s.keep(ctx, pid, "indexnow", key)
	}
	a := s.Latest(ctx, pid)
	if a.Report == nil {
		fail(w, 409, "not_checked", "Wait for the first check to finish.")
		return
	}
	origin := a.Report.Site
	file := origin + "/" + key + ".txt"
	out := map[string]any{"key": key, "file": key + ".txt", "url": file, "sent": false}
	var in struct {
		Send bool `json:"send"`
	}
	readJSON(r, &in)
	if !in.Send {
		send(w, 200, out)
		return
	}
	if f := s.Fetch.Get(ctx, file); !f.OK() || strings.TrimSpace(string(f.Body)) != key {
		fail(w, 409, "no_file", "We couldn't find the key file yet. Upload it, open its address to check, then try again.")
		return
	}
	urls := []string{origin + "/"}
	for _, b := range a.Report.Bots {
		if b.Path != "/" && !b.Empty && (b.Page == nil || b.Page.NoIndex == "") {
			urls = append(urls, origin+escape(b.Path))
		}
	}
	body, _ := json.Marshal(map[string]any{"host": hostName(origin), "key": key, "keyLocation": file, "urlList": urls})
	req, err := http.NewRequestWithContext(ctx, "POST", "https://api.indexnow.org/indexnow", bytes.NewReader(body))
	if err != nil {
		fail(w, 500, "internal", "That didn't work. Try again.")
		return
	}
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	res, err := (&http.Client{Timeout: 15 * time.Second}).Do(req)
	if err != nil {
		fail(w, 502, "indexnow", "Bing didn't answer. Try again later.")
		return
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		fail(w, 502, "indexnow", "Bing didn't accept it. Check that the key file opens, then try again tomorrow.")
		return
	}
	out["sent"], out["pages"] = true, len(urls)
	send(w, 200, out)
}
