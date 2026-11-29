package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

/* Release: record a deploy from any CI in one line (go-to-market PRD 4, R-5).
 *
 *   platform release                       # everything from the CI's own variables
 *   platform release --version 1.4.2 --environment preview
 *
 *   needs   CLEARLOOK_API_KEY (a key with releases:write), CLEARLOOK_PROJECT (the project id) and
 *           CLEARLOOK_HOST (default app.clearlook.dev), or the matching flags
 *   reads   the commit from GitHub Actions, Vercel, Netlify, Render, Railway or GitLab variables
 *   never   prints the key */

func firstEnv(names ...string) string {
	for _, n := range names {
		if v := strings.TrimSpace(os.Getenv(n)); v != "" {
			return v
		}
	}
	return ""
}

func Release(args []string) error {
	fs := flag.NewFlagSet("release", flag.ContinueOnError)
	host := fs.String("host", firstEnv("CLEARLOOK_HOST"), "the server (default app.clearlook.dev)")
	project := fs.String("project", firstEnv("CLEARLOOK_PROJECT"), "the project id (Settings › Project)")
	version := fs.String("version", "", "the release: a tag or version; default the short commit SHA")
	env := fs.String("environment", firstEnv("CLEARLOOK_ENVIRONMENT"), "production, preview or development (default production)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	key := firstEnv("CLEARLOOK_API_KEY")
	if key == "" {
		return fmt.Errorf("set CLEARLOOK_API_KEY to a key with releases:write (Settings › API keys); it is read from the environment so it never lands in a log")
	}
	if *project == "" {
		return fmt.Errorf("set CLEARLOOK_PROJECT (or --project) to the project id")
	}
	h := strings.TrimSuffix(*host, "/")
	if h == "" {
		h = "app.clearlook.dev"
	}
	if !strings.HasPrefix(h, "http://") && !strings.HasPrefix(h, "https://") {
		h = "https://" + h
	}
	sha := firstEnv("GITHUB_SHA", "VERCEL_GIT_COMMIT_SHA", "COMMIT_REF", "RENDER_GIT_COMMIT", "RAILWAY_GIT_COMMIT_SHA", "CI_COMMIT_SHA")
	provider, url := "cli", ""
	switch {
	case os.Getenv("GITHUB_ACTIONS") == "true":
		provider = "github"
		if s, r, id := os.Getenv("GITHUB_SERVER_URL"), os.Getenv("GITHUB_REPOSITORY"), os.Getenv("GITHUB_RUN_ID"); s != "" && r != "" && id != "" {
			url = s + "/" + r + "/actions/runs/" + id
		}
	case os.Getenv("VERCEL") == "1":
		provider = "vercel"
		if u := os.Getenv("VERCEL_URL"); u != "" {
			url = "https://" + u
		}
	case os.Getenv("NETLIFY") == "true":
		provider = "netlify"
		url = os.Getenv("DEPLOY_URL")
	}
	e := *env
	if e == "" {
		e = firstEnv("VERCEL_ENV")
		if e == "" || e == "production" {
			e = "production"
		}
	}
	body := map[string]any{
		"version": *version, "commit_sha": sha, "environment": e, "provider": provider, "url": url,
		"commit_message": firstEnv("VERCEL_GIT_COMMIT_MESSAGE", "CI_COMMIT_MESSAGE"),
		"branch":         firstEnv("GITHUB_REF_NAME", "VERCEL_GIT_COMMIT_REF", "BRANCH", "RENDER_GIT_BRANCH", "RAILWAY_GIT_BRANCH", "CI_COMMIT_REF_NAME"),
		"author":         firstEnv("GITHUB_ACTOR", "VERCEL_GIT_COMMIT_AUTHOR_NAME", "RAILWAY_GIT_AUTHOR"),
	}
	if *version == "" && len(sha) < 7 {
		return fmt.Errorf("no version: pass --version, or run in a CI that sets the commit SHA")
	}
	b, _ := json.Marshal(body)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "POST", h+"/api/projects/"+*project+"/releases", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+key)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach %s: %w", h, err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(io.LimitReader(res.Body, 64<<10))
	if res.StatusCode >= 300 {
		var p struct{ Message string }
		json.Unmarshal(out, &p)
		return fmt.Errorf("%s said %d: %s", h, res.StatusCode, orDefault(p.Message, string(out)))
	}
	var r struct{ Version, Environment string }
	json.Unmarshal(out, &r)
	fmt.Printf("Recorded release %s (%s) on project %s.\n", r.Version, r.Environment, *project)
	return nil
}

func orDefault(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
