// Package releases: deploys as releases (go-to-market PRD 4). Without them an AI can only say
// "something changed around 2pm"; with them it says "deploy a1b2c3d broke it".
//
//	sources   the script (first time a release value is seen), the API and CLI (any CI),
//	          and later GitHub and Vercel webhooks
//	when      ready_at when the host says, otherwise first_seen: what investigations use
//	privacy   the author is a name only; an email in it is cut off
//	limits    200 releases a project a day
package releases

import (
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Guard func(need string, h http.HandlerFunc) http.HandlerFunc

type API struct {
	DB *sql.DB
}

type Release struct {
	Version       string `json:"version"`
	CommitSHA     string `json:"commit_sha,omitempty"`
	CommitMessage string `json:"commit_message,omitempty"`
	Branch        string `json:"branch,omitempty"`
	Environment   string `json:"environment"`
	Provider      string `json:"provider"`
	ProviderID    string `json:"provider_id,omitempty"`
	URL           string `json:"url,omitempty"`
	Author        string `json:"author,omitempty"`
	Status        string `json:"status"`
	At            string `json:"at"` // ready_at, else first_seen
	FirstSeen     string `json:"first_seen"`
}

const perDay = 200

func now() string { return time.Now().UTC().Format(time.RFC3339) }

var (
	seen   sync.Map // "pid|version" → true, so the script path touches the database once per release
	emailR = regexp.MustCompile(`\s*<?[^\s<>@]+@[^\s<>@]+>?`)
	verR   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._\-+/@:]{0,99}$`)
)

// ValidVersion: what a release name may look like (a SHA, a tag, 1.4.2, web@2026-11-25…).
func ValidVersion(v string) bool { return verR.MatchString(v) }

// FirstSeen records a release the first time the script (or an error SDK) names it.
func FirstSeen(ctx context.Context, db *sql.DB, pid int64, version, provider string) {
	version = strings.TrimSpace(version)
	if version == "" || !ValidVersion(version) {
		return
	}
	k := strconv.FormatInt(pid, 10) + "|" + version
	if _, ok := seen.Load(k); ok {
		return
	}
	if count(ctx, db, pid) >= perDay {
		return
	}
	db.ExecContext(ctx, `INSERT OR IGNORE INTO releases (project_id, version, first_seen, seq, provider)
		VALUES (?, ?, ?, (SELECT coalesce(max(seq), 0) + 1 FROM releases WHERE project_id = ?), ?)`, pid, version, now(), pid, provider)
	seen.Store(k, true)
}

func count(ctx context.Context, db *sql.DB, pid int64) int {
	var n int
	db.QueryRowContext(ctx, `SELECT count(*) FROM releases WHERE project_id = ? AND first_seen >= ?`, pid, time.Now().UTC().Add(-24*time.Hour).Format(time.RFC3339)).Scan(&n)
	return n
}

// List gives a project's releases whose moment falls in [from, to), newest first.
func List(ctx context.Context, db *sql.DB, pid int64, from, to, env string) ([]Release, error) {
	q := `SELECT version, coalesce(commit_sha,''), coalesce(commit_message,''), coalesce(branch,''), environment, provider, coalesce(provider_id,''),
		coalesce(url,''), coalesce(author,''), status, coalesce(ready_at, first_seen), first_seen
		FROM releases WHERE project_id = ? AND coalesce(ready_at, first_seen) >= ? AND coalesce(ready_at, first_seen) < ?`
	args := []any{pid, from, to}
	if env != "" && env != "all" {
		q += ` AND environment = ?`
		args = append(args, env)
	}
	rows, err := db.QueryContext(ctx, q+` ORDER BY coalesce(ready_at, first_seen) DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Release{}
	for rows.Next() {
		var x Release
		rows.Scan(&x.Version, &x.CommitSHA, &x.CommitMessage, &x.Branch, &x.Environment, &x.Provider, &x.ProviderID, &x.URL, &x.Author, &x.Status, &x.At, &x.FirstSeen)
		out = append(out, x)
	}
	return out, rows.Err()
}

// Get finds one release by version.
func Get(ctx context.Context, db *sql.DB, pid int64, version string) (Release, bool) {
	list, err := List(ctx, db, pid, "0000", "9999", "all")
	if err != nil {
		return Release{}, false
	}
	for _, x := range list {
		if x.Version == version || (x.CommitSHA != "" && strings.HasPrefix(x.CommitSHA, version) && len(version) >= 7) {
			return x, true
		}
	}
	return Release{}, false
}

/* ── HTTP ── */

func send(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func problem(code, msg string) map[string]any { return map[string]any{"code": code, "message": msg} }

func pid(r *http.Request) int64 { v, _ := strconv.ParseInt(r.PathValue("id"), 10, 64); return v }

func (a *API) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/releases"
	mux.HandleFunc("GET "+p, guard("viewer", a.list))
	mux.HandleFunc("POST "+p, guard("editor", a.create))
	mux.HandleFunc("GET "+p+"/{version...}", guard("viewer", a.get))
}

func (a *API) list(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := q.Get("from"), q.Get("to")
	if from == "" {
		from = "0000"
	}
	if to == "" {
		to = "9999"
	}
	list, err := List(r.Context(), a.DB, pid(r), from, to, q.Get("environment"))
	if err != nil {
		send(w, 500, problem("internal", "Releases could not be read."))
		return
	}
	send(w, 200, map[string]any{"releases": list})
}

func (a *API) get(w http.ResponseWriter, r *http.Request) {
	x, ok := Get(r.Context(), a.DB, pid(r), r.PathValue("version"))
	if !ok {
		send(w, 404, problem("not_found", "No release by that name."))
		return
	}
	send(w, 200, x)
}

var providers = map[string]bool{"api": true, "cli": true, "github": true, "vercel": true, "netlify": true, "script": true}
var statuses = map[string]bool{"building": true, "ready": true, "error": true, "canceled": true, "rolled_back": true}
var envs = map[string]bool{"production": true, "preview": true, "development": true}

func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i] // the first line of a commit message only
	}
	if len([]rune(s)) > n {
		s = string([]rune(s)[:n])
	}
	return s
}

// Input is a release as CI, the CLI or a host reports it.
type Input struct {
	Version       string `json:"version"`
	CommitSHA     string `json:"commit_sha"`
	CommitMessage string `json:"commit_message"`
	Branch        string `json:"branch"`
	Environment   string `json:"environment"`
	Provider      string `json:"provider"`
	ProviderID    string `json:"provider_id"`
	URL           string `json:"url"`
	Author        string `json:"author"`
	Status        string `json:"status"`
	ReadyAt       string `json:"ready_at"`
}

// Problem is a release that can't be recorded, with an API code and a plain message.
type Problem struct {
	Status        int
	Code, Message string
}

func (p *Problem) Error() string { return p.Message }

// Record records (or updates, by version) a release from CI, the CLI or a host.
func Record(ctx context.Context, db *sql.DB, p int64, in Input) (Release, error) {
	in.Version = strings.TrimSpace(in.Version)
	if in.Version == "" && len(in.CommitSHA) >= 7 {
		in.Version = in.CommitSHA[:7]
	}
	if !ValidVersion(in.Version) {
		return Release{}, &Problem{400, "invalid_version", "version is required: a commit SHA, a tag or a number like 1.4.2 (up to 100 characters)."}
	}
	in.Provider = strings.ToLower(orStr(in.Provider, "api"))
	in.Environment = strings.ToLower(orStr(in.Environment, "production"))
	in.Status = strings.ToLower(orStr(in.Status, "ready"))
	if !providers[in.Provider] || !envs[in.Environment] || !statuses[in.Status] {
		return Release{}, &Problem{400, "invalid_field", "provider, environment or status isn't one Clearlook knows."}
	}
	if in.URL != "" {
		if u, err := url.Parse(in.URL); err != nil || (u.Scheme != "https" && u.Scheme != "http") {
			return Release{}, &Problem{400, "invalid_url", "url must be an http(s) link to the deploy."}
		}
	}
	ready := ""
	if in.Status == "ready" {
		ready = now()
		if in.ReadyAt != "" {
			t, err := time.Parse(time.RFC3339, in.ReadyAt)
			if err != nil {
				return Release{}, &Problem{400, "invalid_ready_at", "ready_at is an RFC 3339 time, like 2026-11-25T14:05:00Z."}
			}
			ready = t.UTC().Format(time.RFC3339)
		}
	}
	var exists int
	db.QueryRowContext(ctx, `SELECT count(*) FROM releases WHERE project_id = ? AND version = ?`, p, in.Version).Scan(&exists)
	if exists == 0 && count(ctx, db, p) >= perDay {
		return Release{}, &Problem{429, "too_many_releases", "That's 200 releases today for this project, the limit."}
	}
	author := clip(emailR.ReplaceAllString(in.Author, ""), 80)
	nullable := func(s string) any {
		if s == "" {
			return nil
		}
		return s
	}
	_, err := db.ExecContext(ctx, `INSERT INTO releases (project_id, version, first_seen, seq, commit_sha, commit_message, branch, environment, provider, provider_id, url, author, status, ready_at)
		VALUES (?, ?, ?, (SELECT coalesce(max(seq), 0) + 1 FROM releases WHERE project_id = ?), ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project_id, version) DO UPDATE SET
		  commit_sha = coalesce(excluded.commit_sha, commit_sha), commit_message = coalesce(excluded.commit_message, commit_message),
		  branch = coalesce(excluded.branch, branch), environment = excluded.environment, provider = excluded.provider,
		  provider_id = coalesce(excluded.provider_id, provider_id), url = coalesce(excluded.url, url), author = coalesce(excluded.author, author),
		  status = excluded.status, ready_at = coalesce(ready_at, excluded.ready_at)`,
		p, in.Version, now(), p, nullable(clip(in.CommitSHA, 64)), nullable(clip(in.CommitMessage, 200)), nullable(clip(in.Branch, 120)), in.Environment, in.Provider,
		nullable(clip(in.ProviderID, 120)), nullable(in.URL), nullable(author), in.Status, nullable(ready))
	if err != nil {
		return Release{}, &Problem{409, "conflict", "That deploy is already recorded under another version."}
	}
	seen.Store(strconv.FormatInt(p, 10)+"|"+in.Version, true)
	x, _ := Get(ctx, db, p, in.Version)
	return x, nil
}

// create: POST /api/projects/{id}/releases
func (a *API) create(w http.ResponseWriter, r *http.Request) {
	var in Input
	if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&in); err != nil {
		send(w, 400, problem("invalid_body", "The release could not be read."))
		return
	}
	x, err := Record(r.Context(), a.DB, pid(r), in)
	if p, ok := err.(*Problem); ok {
		send(w, p.Status, problem(p.Code, p.Message))
		return
	}
	send(w, 201, x)
}

func orStr(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
