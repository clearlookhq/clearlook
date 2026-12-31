package releases

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"
)

/* GitHub deploys (Databuddy PRD DD-6). Settings › Webhooks on the repo: Clearlook's address, content
 * type application/json, the secret Clearlook made, events "Pushes" and "Deployment statuses".
 *
 *   push to the default branch     a release, building (the commit, its message and author)
 *   deployment_status success      the same release, ready, with the deploy's address and time
 *   deployment_status failure      error
 *   ping                           the repo name, to show it's connected
 *
 * Every delivery is checked against X-Hub-Signature-256 (HMAC-SHA256 of the body). */

// GitHub is the webhook side; Seal and Open keep the signing secret
type GitHub struct {
	API
	BaseURL string
	Seal    func(string) []byte
	Open    func([]byte) (string, error)
}

func randToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// VerifyGitHub checks X-Hub-Signature-256: "sha256=" + hex HMAC-SHA256 of the body
func VerifyGitHub(secret string, body []byte, header string) bool {
	sig, ok := strings.CutPrefix(header, "sha256=")
	if !ok {
		return false
	}
	m := hmac.New(sha256.New, []byte(secret))
	m.Write(body)
	return hmac.Equal([]byte(sig), []byte(hex.EncodeToString(m.Sum(nil))))
}

func (g *GitHub) Mount(mux *http.ServeMux, guard Guard) {
	p := "/api/projects/{id}/github"
	mux.HandleFunc("GET "+p, guard("viewer", g.status))
	mux.HandleFunc("POST "+p, guard("admin", g.connect))
	mux.HandleFunc("DELETE "+p, guard("admin", g.disconnect))
	mux.HandleFunc("POST /v1/deploys/github/{token}", g.hook)
}

func (g *GitHub) url(tok string) string {
	return strings.TrimSuffix(g.BaseURL, "/") + "/v1/deploys/github/" + tok
}

func (g *GitHub) status(w http.ResponseWriter, r *http.Request) {
	var tok, repo string
	var last, lastErr *string
	err := g.DB.QueryRowContext(r.Context(), `SELECT token, repo, last_event_at, last_error FROM github_hooks WHERE project_id = ?`, pid(r)).Scan(&tok, &repo, &last, &lastErr)
	if err != nil {
		send(w, 200, map[string]any{"connected": false})
		return
	}
	send(w, 200, map[string]any{"connected": true, "webhook_url": g.url(tok), "repo": repo, "last_event_at": last, "last_error": lastErr})
}

// connect makes (or remakes) the address and secret; the secret is shown this once
func (g *GitHub) connect(w http.ResponseWriter, r *http.Request) {
	tok, secret := randToken(16), "clgh_"+randToken(24)
	if _, err := g.DB.ExecContext(r.Context(), `INSERT INTO github_hooks (project_id, token, secret_sealed, created_at) VALUES (?, ?, ?, ?)
		ON CONFLICT (project_id) DO UPDATE SET token = excluded.token, secret_sealed = excluded.secret_sealed, last_error = NULL`,
		pid(r), tok, g.Seal(secret), time.Now().UTC().Format(time.RFC3339)); err != nil {
		send(w, 500, problem("internal", "The webhook could not be saved."))
		return
	}
	slog.Info("audit", "action", "github_deploys_connected", "project_id", pid(r))
	send(w, 200, map[string]any{"webhook_url": g.url(tok), "secret": secret, "events": []string{"push", "deployment_status"}})
}

func (g *GitHub) disconnect(w http.ResponseWriter, r *http.Request) {
	g.DB.ExecContext(r.Context(), `DELETE FROM github_hooks WHERE project_id = ?`, pid(r))
	send(w, 200, map[string]any{"ok": true})
}

type ghEvent struct {
	Ref        string `json:"ref"`
	After      string `json:"after"`
	Deleted    bool   `json:"deleted"`
	HeadCommit *struct {
		ID      string `json:"id"`
		Message string `json:"message"`
		URL     string `json:"url"`
		Author  struct {
			Name string `json:"name"`
		} `json:"author"`
	} `json:"head_commit"`
	Repository struct {
		FullName      string `json:"full_name"`
		DefaultBranch string `json:"default_branch"`
	} `json:"repository"`
	Deployment *struct {
		ID          int64  `json:"id"`
		SHA         string `json:"sha"`
		Ref         string `json:"ref"`
		Environment string `json:"environment"`
		Creator     struct {
			Login string `json:"login"`
		} `json:"creator"`
	} `json:"deployment"`
	DeploymentStatus *struct {
		State          string `json:"state"`
		EnvironmentURL string `json:"environment_url"`
		TargetURL      string `json:"target_url"`
		UpdatedAt      string `json:"updated_at"`
	} `json:"deployment_status"`
}

func envOf(name string) string {
	l := strings.ToLower(name)
	switch {
	case strings.Contains(l, "prod") || l == "live" || l == "main" || l == "github-pages":
		return "production"
	case strings.Contains(l, "dev") || strings.Contains(l, "local"):
		return "development"
	}
	return "preview"
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

func (g *GitHub) hook(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	body, err := io.ReadAll(io.LimitReader(r.Body, 5<<20))
	if err != nil {
		send(w, 400, problem("invalid_body", "Unreadable."))
		return
	}
	var project int64
	var sealed []byte
	if g.DB.QueryRowContext(ctx, `SELECT project_id, secret_sealed FROM github_hooks WHERE token = ?`, r.PathValue("token")).Scan(&project, &sealed) != nil {
		send(w, 404, problem("not_found", "No GitHub connection for this address."))
		return
	}
	secret, err := g.Open(sealed)
	if err != nil || !VerifyGitHub(secret, body, r.Header.Get("X-Hub-Signature-256")) {
		g.DB.ExecContext(ctx, `UPDATE github_hooks SET last_error = ? WHERE project_id = ?`, "A delivery's signature didn't match the secret.", project)
		send(w, 401, problem("bad_signature", "The signature doesn't match."))
		return
	}
	var ev ghEvent
	if json.Unmarshal(body, &ev) != nil {
		send(w, 400, problem("invalid_body", "Not JSON: set the content type to application/json."))
		return
	}
	g.DB.ExecContext(ctx, `UPDATE github_hooks SET last_event_at = ?, last_error = NULL, repo = coalesce(nullif(?, ''), repo) WHERE project_id = ?`,
		time.Now().UTC().Format(time.RFC3339), ev.Repository.FullName, project)
	var in *Input
	switch r.Header.Get("X-GitHub-Event") {
	case "push":
		if ev.Deleted || ev.HeadCommit == nil || ev.Ref != "refs/heads/"+ev.Repository.DefaultBranch {
			break
		}
		in = &Input{CommitSHA: ev.HeadCommit.ID, CommitMessage: firstLine(ev.HeadCommit.Message), Branch: ev.Repository.DefaultBranch,
			Provider: "github", URL: ev.HeadCommit.URL, Author: ev.HeadCommit.Author.Name, Status: "building"}
	case "deployment_status":
		if ev.Deployment == nil || ev.DeploymentStatus == nil {
			break
		}
		st := map[string]string{"success": "ready", "failure": "error", "error": "error", "in_progress": "building", "queued": "building", "pending": "building", "inactive": ""}[ev.DeploymentStatus.State]
		if st == "" {
			break
		}
		u := ev.DeploymentStatus.EnvironmentURL
		if u == "" {
			u = ev.DeploymentStatus.TargetURL
		}
		in = &Input{CommitSHA: ev.Deployment.SHA, Branch: ev.Deployment.Ref, Environment: envOf(ev.Deployment.Environment), Provider: "github",
			ProviderID: itoa(ev.Deployment.ID), URL: u, Author: ev.Deployment.Creator.Login, Status: st}
		if st == "ready" {
			if t, err := time.Parse(time.RFC3339, ev.DeploymentStatus.UpdatedAt); err == nil {
				in.ReadyAt = t.UTC().Format(time.RFC3339)
			}
		}
	}
	if in == nil {
		send(w, 200, map[string]any{"ok": true, "recorded": false})
		return
	}
	// a push arriving after its deploy mustn't turn a ready release back to building
	if in.Status == "building" && len(in.CommitSHA) >= 7 {
		if _, ok := Get(ctx, g.DB, project, in.CommitSHA[:7]); ok {
			send(w, 200, map[string]any{"ok": true, "recorded": false})
			return
		}
	}
	if _, err := Record(ctx, g.DB, project, *in); err != nil {
		send(w, 200, map[string]any{"ok": true, "recorded": false, "reason": err.Error()})
		return
	}
	send(w, 200, map[string]any{"ok": true, "recorded": true})
}

func itoa(n int64) string {
	if n == 0 {
		return ""
	}
	b, _ := json.Marshal(n)
	return string(b)
}
