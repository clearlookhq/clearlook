package security

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"
)

// Service keeps each project's checks: one a day in the background, and on demand.
type Service struct {
	DB      *sql.DB
	Events  *sql.DB // the event store, for the script inventory (31.6.7)
	UserID  func(*http.Request) int64
	Checker *Checker
	// Changed is told when a check finds a serious problem the last one did not (nil = nobody)
	Changed func(ctx context.Context, projectID int64, r Report, fresh []Finding)
	// Notice is told when a domain covering the project's site verifies or lapses (nil = nobody)
	Notice  func(ctx context.Context, projectID int64, key, severity, title, summary string)
	mu      sync.Mutex
	running map[int64]time.Time
	last    map[string]time.Time
	pause   time.Duration // between domain re-checks; tests set it to 1ns
}

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

func (s *Service) Mount(mux *http.ServeMux, guard Guard) {
	mux.HandleFunc("GET /api/projects/{id}/security", guard("viewer", s.latest))
	mux.HandleFunc("POST /api/projects/{id}/security/check", guard("editor", s.checkNow))
	mux.HandleFunc("GET /api/projects/{id}/security/verification", guard("viewer", s.verification))
	mux.HandleFunc("POST /api/projects/{id}/security/verification/check", guard("editor", s.verifyNow))
	s.mountInventory(mux, guard)
}

func readJSON(r *http.Request, v any) {
	if r.Body != nil {
		json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(v)
	}
}

func pid(r *http.Request) int64 { n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return n }

func (s *Service) siteOf(ctx context.Context, projectID int64) string {
	var site string
	s.DB.QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.site_url'), '') FROM projects WHERE id = ?`, projectID).Scan(&site)
	return site
}

func (s *Service) latest(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	out := map[string]any{"site": s.siteOf(ctx, pid(r))}
	rows, err := s.DB.QueryContext(ctx, `SELECT grade, score, ran_at, report FROM security_checks WHERE project_id = ? ORDER BY ran_at DESC LIMIT 2`, pid(r))
	if err == nil {
		i := 0
		for rows.Next() {
			var g, at, rep string
			var sc int
			rows.Scan(&g, &sc, &at, &rep)
			if i == 0 {
				out["report"] = json.RawMessage(rep)
			} else {
				out["previous"] = map[string]any{"grade": g, "score": sc, "at": at}
			}
			i++
		}
		rows.Close()
	}
	send(w, 200, out)
}

func (s *Service) checkNow(w http.ResponseWriter, r *http.Request) {
	p := pid(r)
	site := s.siteOf(r.Context(), p)
	if site == "" {
		send(w, 400, map[string]string{"code": "no_site", "message": "Add your site's address first, under Connect your site."})
		return
	}
	s.mu.Lock()
	if s.running == nil {
		s.running = map[int64]time.Time{}
	}
	if t, ok := s.running[p]; ok && time.Since(t) < time.Minute {
		s.mu.Unlock()
		send(w, 429, map[string]string{"code": "too_soon", "message": "A check ran less than a minute ago. Try again shortly."})
		return
	}
	s.running[p] = time.Now()
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second) // the file list takes about 20 s
	defer cancel()
	rep := s.run(ctx, p, site, true)
	send(w, 200, map[string]any{"report": rep})
}

// filesEvery: the exposed-file list is requested weekly per verified host (PRD 31.6.3)
const filesEvery = 7 * 24 * time.Hour

// Run1 is the scheduled check of one project's site; it keeps the result.
func (s *Service) Run1(ctx context.Context, projectID int64, site string) Report {
	return s.run(ctx, projectID, site, false)
}

// run checks a site now. The exposed-file list runs when asked (onDemand) or when a week has
// passed; otherwise the last run's file findings carry over, so a daily check does not drop them.
func (s *Service) run(ctx context.Context, projectID int64, site string, onDemand bool) Report {
	var prev string
	s.DB.QueryRowContext(ctx, `SELECT report FROM security_checks WHERE project_id = ? ORDER BY ran_at DESC LIMIT 1`, projectID).Scan(&prev)
	var old Report
	if prev != "" {
		json.Unmarshal([]byte(prev), &old)
	}
	_, _, verified := s.Covering(ctx, s.orgOf(ctx, projectID), hostOf(site))
	o := Options{Verified: verified, DKIM: s.selectors(ctx, projectID)}
	o.Files = verified && (onDemand || time.Since(old.FilesAt) > filesEvery)
	rep := s.Checker.Check(ctx, site, o)
	if rep.Error != "" {
		return rep
	}
	if verified && !o.Files && old.Verified && hostOf(old.URL) == hostOf(site) {
		for _, f := range old.Findings {
			if f.Area == "files" {
				rep.Findings = append(rep.Findings, f)
			}
		}
		rep.FilesAt = old.FilesAt
		rep.Score, rep.Grade = grade(rep.Findings)
		sort.SliceStable(rep.Findings, func(i, j int) bool { return rank[rep.Findings[i].Severity] < rank[rep.Findings[j].Severity] })
	}
	b, _ := json.Marshal(rep)
	s.DB.ExecContext(ctx, `INSERT INTO security_checks (project_id, url, ran_at, score, grade, report) VALUES (?, ?, ?, ?, ?, ?)`,
		projectID, site, rep.At.Format(time.RFC3339Nano), rep.Score, rep.Grade, string(b))
	// keep 30 runs per project
	s.DB.ExecContext(ctx, `DELETE FROM security_checks WHERE project_id = ? AND id NOT IN (SELECT id FROM security_checks WHERE project_id = ? ORDER BY ran_at DESC LIMIT 30)`, projectID, projectID)
	if prev != "" && s.Changed != nil {
		had := map[string]bool{}
		for _, f := range old.Findings {
			had[f.ID] = true
		}
		var fresh []Finding
		for _, f := range rep.Findings {
			if f.Severity == "high" && !had[f.ID] {
				fresh = append(fresh, f)
			}
		}
		if len(fresh) > 0 {
			s.Changed(ctx, projectID, rep, fresh)
		}
	}
	return rep
}

// Run checks every project with a site once a day, one at a time.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(pendingEvery)
	defer t.Stop()
	for {
		s.verifyDue(ctx)
		s.due(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Service) due(ctx context.Context) {
	day := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339Nano)
	rows, err := s.DB.QueryContext(ctx, `SELECT p.id, json_extract(p.settings, '$.site_url') FROM projects p
		WHERE coalesce(json_extract(p.settings, '$.site_url'), '') <> ''
		  AND NOT EXISTS (SELECT 1 FROM security_checks c WHERE c.project_id = p.id AND c.ran_at > ?)`, day)
	if err != nil {
		return
	}
	type job struct {
		id   int64
		site string
	}
	var jobs []job
	for rows.Next() {
		var j job
		rows.Scan(&j.id, &j.site)
		jobs = append(jobs, j)
	}
	rows.Close()
	for _, j := range jobs {
		c, cancel := context.WithTimeout(ctx, 90*time.Second)
		rep := s.Run1(c, j.id, j.site)
		cancel()
		if rep.Error != "" {
			slog.Info("security check", "project_id", j.id, "error", rep.Error)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// selectors: DKIM selectors the project named (settings.dkim_selectors)
func (s *Service) selectors(ctx context.Context, projectID int64) []string {
	var raw string
	s.DB.QueryRowContext(ctx, `SELECT coalesce(json_extract(settings, '$.dkim_selectors'), '[]') FROM projects WHERE id = ?`, projectID).Scan(&raw)
	var out []string
	json.Unmarshal([]byte(raw), &out)
	return out
}
