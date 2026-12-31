package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/clearlookhq/clearlook/internal/linksetup"
	"github.com/clearlookhq/clearlook/internal/routemap"
)

/* platform links guard (Deep Links PRD A5, DL-38): the release guard, one CI step on every app
 * build. It reads the screens the new build opens from the app's code, sends them, and fails
 * (exit 1) when the build drops a screen that live links still open, saying how many links and
 * taps last week, and the fix.
 *
 *   platform links guard                    # in the app's folder
 *   platform links guard --allow /old/:id   # this release drops /old/:id on purpose
 *   platform links guard --save             # passed: save the new screens (on the main branch)
 *   platform links move /product/:id /item/:id
 *
 *   CI      CLEARLOOK_API_KEY (any key with a :read scope; --save and move need a :write one),
 *           CLEARLOOK_PROJECT (the project id), CLEARLOOK_HOST (default app.clearlook.dev)
 *   else    the signed-in CLI (platform login)
 *   GitHub  ::error annotations and a table in the job summary */

type guardRemoved struct {
	Route    string `json:"route"`
	File     string `json:"file"`
	Links    int    `json:"links"`
	Taps     int64  `json:"taps_7d"`
	MoveTo   string `json:"move_to"`
	Allowed  bool   `json:"allowed"`
	Message  string `json:"message"`
	Examples []struct {
		ShortURL string `json:"short_url"`
		Path     string `json:"path"`
		Taps     int64  `json:"taps_7d"`
	} `json:"examples"`
}

type guardResult struct {
	OK       bool           `json:"ok"`
	App      string         `json:"app"`
	Message  string         `json:"message"`
	Removed  []guardRemoved `json:"removed"`
	Added    []string       `json:"added"`
	Checked  int            `json:"checked_links"`
	Screens  int            `json:"screens"`
	SavedMap bool           `json:"saved_map"`
	Already  struct {
		Links int   `json:"links"`
		Taps  int64 `json:"taps_7d"`
	} `json:"already"`
}

// guardAPI: the same three calls over a CI key (REST) or the signed-in CLI (MCP)
type guardAPI interface {
	check(ctx context.Context, m *routemap.Map, allow []string) (*guardResult, error)
	save(ctx context.Context, m *routemap.Map) (string, error)
	move(ctx context.Context, from, to string, dry bool) (int, string, error)
	close()
}

/* ── over a CI key ── */

type restGuard struct {
	host, key, project, app string
}

func (g *restGuard) close() {}

func (g *restGuard) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := http.NewRequestWithContext(ctx, method, g.host+path, rd)
	req.Header.Set("Authorization", "Bearer "+g.key)
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("could not reach %s: %w", g.host, err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if res.StatusCode >= 300 {
		var p struct{ Message string }
		json.Unmarshal(b, &p)
		switch res.StatusCode {
		case 401:
			return fmt.Errorf("%s did not accept CLEARLOOK_API_KEY: make a key under Settings › API keys and put it in the CI's secrets", g.host)
		case 403:
			return fmt.Errorf("the key can't do that here: %s", orDefault(p.Message, "give it a :write scope to save or move"))
		}
		return fmt.Errorf("%s said %d: %s", g.host, res.StatusCode, orDefault(p.Message, strings.TrimSpace(string(b))))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func (g *restGuard) base() string {
	return "/api/projects/" + url.PathEscape(g.project) + "/link-apps/" + url.PathEscape(g.app) + "/routes"
}

// findApp: the app by id, or by the Android package or iOS bundle ID read from the code
func (g *restGuard) findApp(ctx context.Context, want string, p linksetup.Project) error {
	var res struct {
		Apps []struct {
			ID, Name       string
			AndroidPackage string `json:"android_package"`
			IOSBundleID    string `json:"ios_bundle_id"`
		} `json:"apps"`
	}
	if err := g.do(ctx, "GET", "/api/projects/"+url.PathEscape(g.project)+"/link-apps", nil, &res); err != nil {
		return err
	}
	var names []string
	for _, a := range res.Apps {
		names = append(names, a.Name)
		if want != "" && (a.ID == want || strings.EqualFold(a.Name, want) || a.AndroidPackage == want || a.IOSBundleID == want) ||
			want == "" && (p.AndroidPackage != "" && a.AndroidPackage == p.AndroidPackage || p.IOSBundleID != "" && a.IOSBundleID == p.IOSBundleID) {
			g.app = a.ID
			return nil
		}
	}
	if want == "" && len(res.Apps) == 1 {
		g.app = res.Apps[0].ID
		return nil
	}
	if len(res.Apps) == 0 {
		return fmt.Errorf("project %s has no apps yet: run platform links init in the app's folder first", g.project)
	}
	return fmt.Errorf("no app in project %s matches %s; its apps are %s. Pass --app with one of them", g.project, orDefault(want, orDefault(p.AndroidPackage, p.IOSBundleID)), strings.Join(names, ", "))
}

func routesBody(m *routemap.Map) []map[string]any {
	var out []map[string]any
	for _, r := range m.Routes {
		out = append(out, map[string]any{"path": r.Path, "prefix": r.Prefix, "file": r.File})
	}
	return out
}

func (g *restGuard) check(ctx context.Context, m *routemap.Map, allow []string) (*guardResult, error) {
	var res guardResult
	return &res, g.do(ctx, "POST", g.base()+"/check", map[string]any{"source": m.Source, "routes": routesBody(m), "allow": allow}, &res)
}

func (g *restGuard) save(ctx context.Context, m *routemap.Map) (string, error) {
	var res struct {
		Paths []string `json:"paths"`
	}
	if err := g.do(ctx, "PUT", g.base(), map[string]any{"source": m.Source, "routes": routesBody(m)}, &res); err != nil {
		return "", err
	}
	return fmt.Sprintf("Saved %d screens. New links are now checked against them.", len(res.Paths)), nil
}

func (g *restGuard) move(ctx context.Context, from, to string, dry bool) (int, string, error) {
	var res struct {
		Moved   int    `json:"moved"`
		Message string `json:"message"`
	}
	err := g.do(ctx, "POST", g.base()+"/move", map[string]any{"from": from, "to": to, "dry_run": dry}, &res)
	return res.Moved, res.Message, err
}

/* ── over the signed-in CLI ── */

type mcpGuard struct {
	se      *session
	project string
	app     string
}

func (g *mcpGuard) close() { g.se.close() }

func (g *mcpGuard) args(extra map[string]any) map[string]any {
	a := map[string]any{"project": g.project, "app": g.app}
	for k, v := range extra {
		a[k] = v
	}
	return a
}

func (g *mcpGuard) check(ctx context.Context, m *routemap.Map, allow []string) (*guardResult, error) {
	var res guardResult
	_, err := g.se.call(ctx, "check_release_screens", g.args(map[string]any{"source": m.Source, "paths": m.Paths(), "allow": allow}), &res)
	return &res, err
}

// confirmed runs a write tool: its plan, then the confirmed call
func (g *mcpGuard) confirmed(ctx context.Context, tool string, args map[string]any) (string, error) {
	var prev struct {
		Token string `json:"confirm_token"`
	}
	msg, err := g.se.call(ctx, tool, args, &prev)
	if err != nil {
		return "", err
	}
	if prev.Token == "" {
		return "", errors.New(strings.TrimSpace(msg))
	}
	args["confirm"], args["confirm_token"] = true, prev.Token
	return g.se.call(ctx, tool, args, nil)
}

func (g *mcpGuard) save(ctx context.Context, m *routemap.Map) (string, error) {
	return g.confirmed(ctx, "save_route_map", g.args(map[string]any{"source": m.Source, "paths": m.Paths()}))
}

func (g *mcpGuard) move(ctx context.Context, from, to string, dry bool) (int, string, error) {
	args := g.args(map[string]any{"from": from, "to": to})
	if dry {
		var plan struct {
			Preview string `json:"preview"`
		}
		msg, err := g.se.call(ctx, "move_links_to_screen", args, &plan)
		if plan.Preview != "" {
			msg = plan.Preview + ". Nothing changed yet."
		}
		return 0, msg, err
	}
	said, err := g.confirmed(ctx, "move_links_to_screen", args)
	return 0, said, err
}

// openGuard: CLEARLOOK_API_KEY means CI (REST); otherwise the signed-in CLI
func openGuard(ctx context.Context, host, proj, app string, p linksetup.Project, version string) (guardAPI, error) {
	if key := firstEnv("CLEARLOOK_API_KEY"); key != "" {
		h := strings.TrimSuffix(orDefault(host, firstEnv("CLEARLOOK_HOST")), "/")
		if h == "" {
			h = "app.clearlook.dev"
		}
		if !strings.HasPrefix(h, "http://") && !strings.HasPrefix(h, "https://") {
			h = "https://" + h
		}
		proj = orDefault(proj, firstEnv("CLEARLOOK_PROJECT"))
		if proj == "" {
			return nil, errors.New("set CLEARLOOK_PROJECT (or --project) to the project id, from Settings › Project")
		}
		g := &restGuard{host: h, key: key, project: proj}
		if err := g.findApp(ctx, orDefault(app, firstEnv("CLEARLOOK_APP")), p); err != nil {
			return nil, err
		}
		return g, nil
	}
	if os.Getenv("CI") == "true" && os.Getenv("PLATFORM_CLI_TOKEN") == "" {
		return nil, errors.New("set CLEARLOOK_API_KEY in the CI's secrets: a key with a :read scope from Settings › API keys (a :write scope too for --save), and CLEARLOOK_PROJECT to the project id")
	}
	se, err := connect(ctx, host, version)
	if err != nil {
		return nil, err
	}
	pr, err := se.pickProject(ctx, proj)
	if err != nil {
		se.close()
		return nil, err
	}
	if !se.has("check_release_screens") {
		se.close()
		return nil, errors.New("this server has no release guard yet; update it to the latest version")
	}
	return &mcpGuard{se: se, project: pr.Slug, app: orDefault(app, orDefault(p.AndroidPackage, p.IOSBundleID))}, nil
}

func linksGuard(args []string, version string) error {
	fs := flag.NewFlagSet("links guard", flag.ContinueOnError)
	host := fs.String("host", "", "the server (default app.clearlook.dev, or CLEARLOOK_HOST)")
	proj := fs.String("project", "", "the project (CLEARLOOK_PROJECT in CI)")
	app := fs.String("app", "", "the app's name, id, Android package or iOS bundle ID (default: read from the code)")
	dir := fs.String("dir", ".", "the app's folder")
	allow := fs.String("allow", "", "screens this release drops on purpose, comma between, like /old/:id")
	save := fs.Bool("save", false, "when the check passes, save the new screens (run on the main branch)")
	asJSON := fs.Bool("json", false, "print the answer as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := linksetup.Detect(*dir)
	if err != nil {
		return err
	}
	m, err := routemap.Extract(p.Dir, p.Framework)
	if err != nil {
		return fmt.Errorf("release guard: %w", err)
	}
	var allowed []string
	for _, a := range strings.Split(*allow, ",") {
		if a = strings.TrimSpace(a); a != "" {
			allowed = append(allowed, a)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	g, err := openGuard(ctx, *host, *proj, *app, p, version)
	if err != nil {
		return err
	}
	defer g.close()
	res, err := g.check(ctx, &m, allowed)
	if err != nil {
		return err
	}
	if *asJSON {
		b, _ := json.MarshalIndent(res, "", "  ")
		fmt.Println(string(b))
	} else {
		fmt.Print(guardReport(res, &m))
	}
	githubReport(res)
	if !res.OK {
		return errFailed
	}
	if *save {
		said, err := g.save(ctx, &m)
		if err != nil {
			return err
		}
		fmt.Println(said)
	}
	return nil
}

// guardReport: what a person reads in the CI log
func guardReport(r *guardResult, m *routemap.Map) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Release guard: %s, %d screens (from %s), %d live links checked\n\n", r.App, len(m.Paths()), m.Source, r.Checked)
	for _, g := range r.Removed {
		mark := "✗"
		if g.Allowed {
			mark = "~"
		}
		where := ""
		if g.File != "" {
			where = "   was at " + g.File
		}
		fmt.Fprintf(&b, "%s %s: %s, %s last week%s\n", mark, g.Route, nOf(int64(g.Links), "live link"), nOf(g.Taps, "tap"), where)
		fmt.Fprintf(&b, "  %s\n", g.Message)
		for i, x := range g.Examples {
			if i == 3 {
				break
			}
			fmt.Fprintf(&b, "    %s opens %s (%s)\n", x.ShortURL, x.Path, nOf(x.Taps, "tap"))
		}
		b.WriteString("\n")
	}
	if len(r.Added) > 0 {
		fmt.Fprintf(&b, "New screens: %s\n", strings.Join(r.Added, ", "))
	}
	if r.Already.Links > 0 {
		fmt.Fprintf(&b, "%s already opened no screen before this release (%s last week). They don't fail the check.\n", nOf(int64(r.Already.Links), "live link"), nOf(r.Already.Taps, "tap"))
	}
	if !r.SavedMap {
		b.WriteString("No screens saved yet, so each link's own path was checked. Run with --save on the main branch to keep this build's screens.\n")
	}
	failing := 0
	for _, g := range r.Removed {
		if !g.Allowed {
			failing++
		}
	}
	if failing == 0 && len(r.Removed) > 0 {
		fmt.Fprintf(&b, "Passed. The only screens this build drops are the ones you allowed.\n")
	} else if failing == 0 {
		fmt.Fprintf(&b, "Passed. Every live link opens a screen in this build.\n")
	} else {
		fmt.Fprintf(&b, "Failed: this build drops %s that live links open. Keep %s, move the links (platform links move), or pass --allow with the screens you mean to drop.\n", nOf(int64(failing), "screen"), map[bool]string{true: "it", false: "them"}[failing == 1])
	}
	return b.String()
}

// nOf: "1 tap", "2,100 taps"
func nOf(n int64, one string) string {
	s := withCommas(n)
	if n == 1 {
		return s + " " + one
	}
	return s + " " + one + "s"
}

func withCommas(n int64) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

// githubReport: an ::error per dropped screen and a table in the job summary, on GitHub Actions
func githubReport(r *guardResult) {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		return
	}
	for _, g := range r.Removed {
		if !g.Allowed {
			fmt.Printf("::error title=Release guard::%s\n", strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(g.Message))
		}
	}
	f := os.Getenv("GITHUB_STEP_SUMMARY")
	if f == "" {
		return
	}
	var b strings.Builder
	if r.OK {
		fmt.Fprintf(&b, "### ✓ Release guard passed\n\n%s checked %d live links against this build's screens.\n", r.App, r.Checked)
	} else {
		fmt.Fprintf(&b, "### ✗ Release guard failed\n\nThis build drops screens that live links of %s still open.\n", r.App)
	}
	if len(r.Removed) > 0 {
		b.WriteString("\n| Screen | Live links | Taps last week | Fix |\n|---|---:|---:|---|\n")
		for _, g := range r.Removed {
			fix := "Keep the screen, or move the links: `platform links move " + g.Route + " <new screen>`"
			if g.MoveTo != "" {
				fix = "Keep the screen, or `platform links move " + g.Route + " " + g.MoveTo + "`"
			}
			if g.Allowed {
				fix = "Allowed"
			}
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", g.Route, withCommas(int64(g.Links)), withCommas(g.Taps), fix)
		}
	}
	if w, err := os.OpenFile(f, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o644); err == nil {
		w.WriteString(b.String() + "\n")
		w.Close()
	}
}

func linksMove(args []string, version string) error {
	fs := flag.NewFlagSet("links move", flag.ContinueOnError)
	host := fs.String("host", "", "the server")
	proj := fs.String("project", "", "the project")
	app := fs.String("app", "", "the app's name, id, Android package or iOS bundle ID")
	dir := fs.String("dir", ".", "the app's folder, to read which app")
	yes := fs.Bool("yes", false, "move without asking")
	dry := fs.Bool("dry-run", false, "say what would move, and change nothing")
	// flags may come after the two screens
	var pos []string
	rest := args
	for len(rest) > 0 {
		if err := fs.Parse(rest); err != nil {
			return err
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		rest = fs.Args()[1:]
	}
	if len(pos) != 2 {
		return errors.New("say which screen the links open now and which to open instead: platform links move /product/:id /item/:id")
	}
	p, _ := linksetup.Detect(*dir)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	g, err := openGuard(ctx, *host, *proj, *app, p, version)
	if err != nil {
		return err
	}
	defer g.close()
	_, msg, err := g.move(ctx, pos[0], pos[1], true)
	if err != nil {
		return err
	}
	fmt.Println(msg)
	if *dry || strings.HasPrefix(msg, "No live link") {
		return nil
	}
	if !agree("Move them? [Y/n] ", *yes) {
		fmt.Println("Nothing moved.")
		return nil
	}
	_, said, err := g.move(ctx, pos[0], pos[1], false)
	if err != nil {
		return err
	}
	fmt.Println(said)
	return nil
}
