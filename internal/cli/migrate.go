package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/clearlookhq/clearlook/internal/linkmigrate"
	"github.com/clearlookhq/clearlook/internal/linksetup"
)

/* platform links migrate (Deep Links PRD A10, DL-40): run in the app's folder. It brings the links
 * over (Firebase's export, Branch's or OneLink's, with --links), rewrites the app's code from
 * Firebase Dynamic Links or Branch to Clearlook, runs the app's checks and opens a pull request on
 * a new branch. It never pushes to the branch you are on and never merges; when a check fails the
 * pull request is a draft that names the failing step, and the command stops there. */

type step struct {
	Name string
	Cmd  string
	OK   bool
	Tail string
}

func linksMigrate(args []string, version string) error {
	fs := flag.NewFlagSet("links migrate", flag.ContinueOnError)
	host := fs.String("host", "", "the server")
	proj := fs.String("project", "", "the project's slug, name or id")
	dir := fs.String("dir", ".", "the app's folder")
	domain := fs.String("domain", "", "the app's link domain; empty asks the server")
	key := fs.String("key", "", "the project's public key, for Clearlook.init; empty asks the server")
	linksFile := fs.String("links", "", "an export to import first: Google's Firebase CSV, or Branch's or OneLink's links")
	web := fs.String("web", "", "Branch or OneLink: the page for links that name none")
	branch := fs.String("branch", "clearlook/migrate-links", "the branch for the pull request")
	yes := fs.Bool("yes", false, "go ahead without asking")
	dry := fs.Bool("dry-run", false, "say what would change, and change nothing")
	noPR := fs.Bool("no-pr", false, "change the files and run the checks, but don't commit or open a pull request")
	skipChecks := fs.Bool("skip-checks", false, "don't install or run the app's checks")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := linksetup.Detect(*dir)
	if err != nil {
		return err
	}
	fmt.Printf("App:      %s (%s)\n", p.Name, linksetup.Names[p.Framework])

	ctx := context.Background()
	var se *session
	var pr project
	needServer := *linksFile != "" || *domain == "" || *key == ""
	if needServer {
		if se, err = connect(ctx, *host, version); err != nil {
			if *linksFile != "" {
				return err
			}
			fmt.Printf("Server:   not reached (%v); page.link and Clearlook.init are left by hand\n", err)
		} else {
			defer se.close()
			if pr, err = se.pickProject(ctx, *proj); err != nil {
				return err
			}
			se.remember(pr)
		}
	}
	if se != nil && (*domain == "" || *key == "") {
		var st struct {
			App struct {
				Domain string `json:"domain"`
			} `json:"app"`
			Key string `json:"key"`
		}
		if _, err := se.call(ctx, "get_deep_link_setup", map[string]any{"project": pr.Slug, "app": orStr(p.AndroidPackage, p.IOSBundleID), "framework": p.Framework}, &st); err != nil {
			fmt.Printf("Domain:   none yet: %v\n          Run platform links init first, or pass --domain and --key.\n", err)
		} else {
			*domain, *key = orStr(*domain, st.App.Domain), orStr(*key, st.Key)
		}
	}
	if *domain != "" {
		fmt.Printf("Domain:   %s\n", *domain)
	}

	// 1. the links, so old short links keep working
	if *linksFile != "" {
		if err := migrateLinks(ctx, se, pr, *linksFile, *web, orStr(p.AndroidPackage, p.IOSBundleID), *yes, *dry); err != nil {
			return err
		}
	}

	// 2. the code
	files, err := linkmigrate.Read(*dir)
	if err != nil {
		return err
	}
	res := linkmigrate.Plan(files, linkmigrate.Options{Framework: p.Framework, Domain: *domain, Key: *key})
	fmt.Println()
	fmt.Println(res.Summary())
	if len(res.Changes) == 0 || *dry {
		if *dry && len(res.Changes) > 0 {
			fmt.Println("\nDry run: nothing changed.")
		}
		return nil
	}

	inGit := git(*dir, "rev-parse", "--is-inside-work-tree") == nil
	pr2 := !*noPR && inGit
	if !*noPR && !inGit {
		fmt.Println("\nNot a git repository, so there's no pull request: the files are changed in place.")
	}
	if pr2 {
		out, _ := gitOut(*dir, "status", "--porcelain")
		if strings.TrimSpace(out) != "" {
			return errors.New("the folder has changes that aren't committed. Commit or stash them first, so the pull request holds only the migration (or pass --no-pr)")
		}
	}
	if !agree("\nChange these files"+map[bool]string{true: " on a new branch", false: ""}[pr2]+"? [Y/n] ", *yes) {
		fmt.Println("Nothing changed. Run it again in a terminal to answer, or add --yes.")
		return nil
	}
	start := ""
	if pr2 {
		start, _ = gitOut(*dir, "rev-parse", "--abbrev-ref", "HEAD")
		start = strings.TrimSpace(start)
		name := *branch
		for i := 2; git(*dir, "rev-parse", "--verify", "--quiet", name) == nil; i++ {
			name = fmt.Sprintf("%s-%d", *branch, i)
		}
		*branch = name
		if err := git(*dir, "checkout", "-b", name); err != nil {
			return fmt.Errorf("couldn't make the branch %s: %v", name, err)
		}
	}
	if err := linkmigrate.Write(*dir, res.Changes); err != nil {
		return err
	}
	fmt.Println("Changed.")

	// 3. the app's own checks
	var steps []step
	if !*skipChecks {
		steps = checks(*dir, p)
	}
	failed := ""
	for _, s := range steps {
		if !s.OK && failed == "" {
			failed = s.Name
		}
	}

	if !pr2 {
		if failed != "" {
			fmt.Printf("\n%s failed. Fix it, then build the app onto a phone and run: platform links test\n", failed)
			return errFailed
		}
		fmt.Println("\nThen build the app onto a phone or emulator and run: platform links test")
		return nil
	}

	// 4. the pull request
	git(*dir, "add", "-A")
	var from []string
	for _, f := range res.From {
		from = append(from, linkmigrate.Names[f])
	}
	title := "Move deep links from " + strings.Join(from, " and ") + " to Clearlook"
	if len(from) == 0 { // only Firebase Auth settings changed
		title = "Move Firebase Auth email links off Dynamic Links"
	}
	if err := git(*dir, "commit", "-q", "-m", title+"\n\nMade by platform links migrate (Clearlook Deep Links, DL-40)."); err != nil {
		return fmt.Errorf("couldn't commit: %v", err)
	}
	body := prBody(res, steps, *domain, *linksFile != "")
	bodyFile := filepath.Join(os.TempDir(), "clearlook-migrate-pr.md")
	os.WriteFile(bodyFile, []byte(body), 0o600)
	draft := failed != "" || !res.Done()
	remote, _ := gitOut(*dir, "remote")
	_, ghErr := exec.LookPath("gh")
	switch {
	case strings.TrimSpace(remote) == "":
		fmt.Printf("\nCommitted on %s. The folder has no remote, so push it yourself and open a pull request with the text in %s.\n", *branch, bodyFile)
	case ghErr != nil:
		fmt.Printf("\nCommitted on %s. Push it (git push -u origin %s) and open a pull request into %s with the text in %s.\n", *branch, *branch, start, bodyFile)
	default:
		if err := git(*dir, "push", "-q", "-u", "origin", *branch); err != nil {
			fmt.Printf("\nCommitted on %s, but the push failed (%v). Push it yourself, then open a pull request with the text in %s.\n", *branch, err, bodyFile)
			break
		}
		a := []string{"pr", "create", "--base", start, "--head", *branch, "--title", title, "--body-file", bodyFile}
		if draft {
			a = append(a, "--draft")
		}
		cmd := exec.Command("gh", a...)
		cmd.Dir = *dir
		out, err := cmd.CombinedOutput()
		if err != nil {
			fmt.Printf("\nPushed %s, but the pull request wasn't opened: %s\nOpen it with the text in %s.\n", *branch, strings.TrimSpace(string(out)), bodyFile)
			break
		}
		fmt.Printf("\nPull request%s: %s\n", map[bool]string{true: " (draft)", false: ""}[draft], strings.TrimSpace(string(out)))
	}
	if failed != "" {
		for _, s := range steps {
			if s.Name == failed {
				fmt.Printf("\n%s failed (%s):\n%s\nStopped here: fix it on %s. Nothing was merged.\n", s.Name, s.Cmd, indent(s.Tail), *branch)
			}
		}
		return errFailed
	}
	fmt.Println("\nReview and merge it yourself; nothing is merged for you. Then build the app onto a phone and run: platform links test")
	return nil
}

// migrateLinks imports the export through import_links: the preview, a yes, then the import
func migrateLinks(ctx context.Context, se *session, pr project, file, web, app string, yes, dry bool) error {
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if !se.has("import_links") {
		return errors.New("this sign-in can read but not make changes; run platform login again and allow changes")
	}
	a := map[string]any{"project": pr.Slug, "file": string(b), "web": web, "app": app}
	var prev struct {
		Preview string `json:"preview"`
		Token   string `json:"confirm_token"`
	}
	msg, err := se.call(ctx, "import_links", a, &prev)
	if err != nil {
		return err
	}
	if prev.Token == "" {
		return errors.New(strings.TrimSpace(msg))
	}
	fmt.Printf("\nLinks:    %s\n", strings.ReplaceAll(prev.Preview, "\n", "\n          "))
	if dry {
		return nil
	}
	if !agree("Import them? [Y/n] ", yes) {
		fmt.Println("Links not imported.")
		return nil
	}
	a["confirm"], a["confirm_token"] = true, prev.Token
	said, err := se.call(ctx, "import_links", a, nil)
	if err != nil {
		return err
	}
	fmt.Println("          " + strings.ReplaceAll(strings.TrimSpace(said), "\n", "\n          "))
	return nil
}

// checks: install, then the app's own checks, each with its last lines
func checks(dir string, p linksetup.Project) []step {
	var plan [][3]string // name, program, args
	switch p.Framework {
	case linksetup.Flutter:
		plan = append(plan, [3]string{"Install", "flutter", "pub get"}, [3]string{"Analyze", "flutter", "analyze --no-fatal-infos --no-fatal-warnings"})
		if _, err := os.Stat(filepath.Join(dir, "test")); err == nil {
			plan = append(plan, [3]string{"Tests", "flutter", "test"})
		}
	case linksetup.ReactNative, linksetup.Expo:
		inst := map[string]string{"yarn": "yarn install", "pnpm": "pnpm install", "bun": "bun install"}[p.Installer]
		if inst == "" {
			inst = "npm install"
		}
		prog, rest, _ := strings.Cut(inst, " ")
		plan = append(plan, [3]string{"Install", prog, rest})
		if _, err := os.Stat(filepath.Join(dir, "tsconfig.json")); err == nil {
			plan = append(plan, [3]string{"Types", "npx", "tsc --noEmit"})
		}
		var pkg struct {
			Scripts map[string]string `json:"scripts"`
		}
		b, _ := os.ReadFile(filepath.Join(dir, "package.json"))
		json.Unmarshal(b, &pkg)
		if t := pkg.Scripts["test"]; t != "" && !strings.Contains(t, "no test specified") {
			plan = append(plan, [3]string{"Tests", map[bool]string{true: p.Installer, false: "npm"}[p.Installer != "" && p.Installer != "npm"], "test"})
		}
	}
	var out []step
	for _, c := range plan {
		cmdline := c[1] + " " + c[2]
		if _, err := exec.LookPath(c[1]); err != nil {
			out = append(out, step{Name: c[0], Cmd: cmdline, OK: false, Tail: c[1] + " isn't installed on this computer."})
			fmt.Printf("%-9s %s: %s isn't installed\n", c[0]+":", cmdline, c[1])
			break
		}
		fmt.Printf("%-9s %s …", c[0]+":", cmdline)
		cmd := exec.Command(c[1], strings.Fields(c[2])...)
		cmd.Dir = dir
		b, err := cmd.CombinedOutput()
		s := step{Name: c[0], Cmd: cmdline, OK: err == nil, Tail: tail(string(b), 30)}
		out = append(out, s)
		if err != nil {
			fmt.Println(" failed")
			break // the first failing step is the one to fix
		}
		fmt.Println(" passed")
	}
	return out
}

func tail(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// prBody: what changed, what's left by hand as a checklist, the checks, and why old links keep working
func prBody(r linkmigrate.Result, steps []step, domain string, imported bool) string {
	var b strings.Builder
	var from []string
	for _, f := range r.From {
		from = append(from, linkmigrate.Names[f])
	}
	if len(from) > 0 {
		fmt.Fprintf(&b, "Moves the app's deep links from %s to Clearlook.\n\n", strings.Join(from, " and "))
	} else {
		b.WriteString("Moves the app's Firebase Auth email links off Dynamic Links, to a Firebase Hosting domain.\n\n")
	}
	b.WriteString("## Changed\n\n")
	for _, c := range r.Changes {
		fmt.Fprintf(&b, "- `%s`: %s\n", c.Path, strings.Join(c.What, "; "))
	}
	if len(r.ByHand) > 0 {
		b.WriteString("\n## Left to change by hand\n\nThese have no one-to-one Clearlook call, so their files are as they were and the old SDK stays until they're done.\n\n")
		for _, u := range r.ByHand {
			if u.File != "" {
				fmt.Fprintf(&b, "- [ ] `%s:%d` `%s`  \n  %s\n", u.File, u.Line, strings.ReplaceAll(u.Code, "`", "'"), u.Fix)
			} else {
				fmt.Fprintf(&b, "- [ ] %s\n", u.Fix)
			}
		}
	}
	if len(r.Auth) > 0 {
		b.WriteString("\n## Firebase Auth email links\n\nThese stay with Firebase Auth, on your Firebase Hosting domain: Clearlook never handles /__/auth/. App builds already in people's hands lose email sign-in, password reset and email verification on 11 January 2027, so ship this before then.\n\n")
		for _, u := range r.Auth {
			mark := "- [ ] "
			switch {
			case u.Auto:
				mark = "- [x] (rewritten) "
			case u.Check:
				mark = "- [ ] (check) "
			}
			fmt.Fprintf(&b, "%s`%s:%d` `%s`  \n  %s\n", mark, u.File, u.Line, strings.ReplaceAll(u.Code, "`", "'"), u.Fix)
		}
	}
	if len(steps) > 0 {
		b.WriteString("\n## Checks\n\n")
		for _, s := range steps {
			mark := "passed"
			if !s.OK {
				mark = "**failed**"
			}
			fmt.Fprintf(&b, "- %s (`%s`): %s\n", s.Name, s.Cmd, mark)
			if !s.OK {
				fmt.Fprintf(&b, "\n```\n%s\n```\n", s.Tail)
			}
		}
	}
	b.WriteString("\n## Old links\n\n")
	if imported {
		b.WriteString("The links were imported with the same short names. ")
	} else {
		b.WriteString("Import the links first (`platform links migrate --links <export>`, or Links › App links › Import) so they keep their short names. ")
	}
	if domain != "" {
		fmt.Fprintf(&b, "Links on page.link, app.link or onelink.me now live on %s; links on your own domain keep their address once it points to Clearlook.", domain)
	}
	b.WriteString(" App builds already in people's hands still call the old SDK until they update.\n")
	var also []string
	for _, n := range r.Notes {
		if !strings.HasPrefix(n, "Old app builds") { // said under Old links
			also = append(also, n)
		}
	}
	if len(also) > 0 {
		b.WriteString("\n## Also\n\n")
		for _, n := range also {
			fmt.Fprintf(&b, "- %s\n", n)
		}
	}
	b.WriteString("\nThen build the app onto a phone and run `platform links test`.\n\n_Made by `platform links migrate`. It never merges._\n")
	return b.String()
}

func git(dir string, args ...string) error {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil && len(out) > 0 {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return err
}

func gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	b, err := cmd.Output()
	return string(b), err
}
