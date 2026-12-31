package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/clearlookhq/clearlook/internal/linksetup"
	"github.com/clearlookhq/clearlook/internal/routemap"
)

/* platform links init (Deep Links PRD A1, DL-35): run in the app's folder. It reads the app's IDs
 * from its own files, adds the app to Clearlook (setup_deep_links, after a yes), changes the
 * manifest, entitlements and app.json, adds the SDK and prints the start-up code with the key.
 * platform links test then checks it the way phones do. */

// Links: platform links init | test
func Links(args []string, version string) error {
	if len(args) == 0 {
		return errors.New("say what to do: platform links init (set an app up), platform links routes (save its screens), platform links guard (check a release in CI), platform links move (point links at a renamed screen), platform links migrate (move from Firebase, Branch or OneLink) or platform links test (check it)")
	}
	switch args[0] {
	case "init":
		return linksInit(args[1:], version)
	case "test":
		return linksTest(args[1:], version)
	case "routes":
		return linksRoutes(args[1:], version)
	case "guard":
		return linksGuard(args[1:], version)
	case "move":
		return linksMove(args[1:], version)
	case "migrate":
		return linksMigrate(args[1:], version)
	}
	return fmt.Errorf("platform links has init, migrate, routes, guard, move and test, not %q", args[0])
}

var sha256Re = regexp.MustCompile(`SHA-?256:\s*([0-9A-Fa-f:]{95})`)

// debugFingerprint: the debug key's SHA-256, from the keystore every Android Studio install has
func debugFingerprint() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	ks := filepath.Join(home, ".android", "debug.keystore")
	if _, err := os.Stat(ks); err != nil {
		return ""
	}
	if _, err := exec.LookPath("keytool"); err != nil {
		return ""
	}
	out, err := exec.Command("keytool", "-list", "-v", "-keystore", ks, "-alias", "androiddebugkey", "-storepass", "android", "-keypass", "android").Output()
	if err != nil {
		return ""
	}
	if m := sha256Re.FindStringSubmatch(string(out)); m != nil {
		return strings.ToUpper(m[1])
	}
	return ""
}

func linksInit(args []string, version string) error {
	fs := flag.NewFlagSet("links init", flag.ContinueOnError)
	host := fs.String("host", "", "the server, like app.clearlook.dev")
	proj := fs.String("project", "", "the project's slug, name or id")
	dir := fs.String("dir", ".", "the app's folder")
	domain := fs.String("domain", "", "a domain live on the project; empty uses a free <name>.clearlook.link")
	name := fs.String("name", "", "the app's name; empty uses the one in its files")
	sha := fs.String("sha256", "", "Android signing fingerprints, comma between; empty reads the debug key")
	team := fs.String("team-id", "", "the Apple Team ID, when the Xcode project has none")
	storeID := fs.String("app-store-id", "", "the App Store ID, once the app is listed")
	yes := fs.Bool("yes", false, "change files and run the install without asking")
	dry := fs.Bool("dry-run", false, "say what would change, and change nothing")
	skipInstall := fs.Bool("skip-install", false, "don't run the SDK install; just print it")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := linksetup.Detect(*dir)
	if err != nil {
		return err
	}
	if *name != "" {
		p.Name = *name
	}
	if *team != "" {
		p.IOSTeamID = strings.ToUpper(*team)
	}
	fmt.Printf("App:      %s (%s)\n", p.Name, linksetup.Names[p.Framework])
	if p.AndroidPackage != "" {
		fmt.Printf("Android:  %s\n", p.AndroidPackage)
	}
	if p.IOSBundleID != "" {
		fmt.Printf("iOS:      %s, Team %s\n", p.IOSBundleID, orStr(p.IOSTeamID, "not set"))
	}
	if p.IOSBundleID != "" && p.IOSTeamID == "" {
		return errors.New("the Xcode project has no Team ID yet. Pick a team under Signing & Capabilities in Xcode, or pass --team-id (10 letters and numbers, in your Apple developer account under Membership)")
	}
	var fps []string
	for _, f := range strings.Split(*sha, ",") {
		if f = strings.TrimSpace(f); f != "" {
			fps = append(fps, f)
		}
	}
	if p.AndroidPackage != "" && len(fps) == 0 {
		if fp := debugFingerprint(); fp != "" {
			fps = []string{fp}
			fmt.Printf("Signing:  the debug key, %s… (add the release key later)\n", fp[:14])
		} else {
			return errors.New("Android needs the app's SHA-256 signing fingerprint. Pass --sha256: run ./gradlew signingReport in the android folder, or for an app on Google Play, copy the App signing key from Play Console (Test and release, App integrity)")
		}
	}

	ctx := context.Background()
	se, err := connect(ctx, *host, version)
	if err != nil {
		return err
	}
	defer se.close()
	pr, err := se.pickProject(ctx, *proj)
	if err != nil {
		return err
	}
	se.remember(pr)
	if !se.has("setup_deep_links") {
		return errors.New("this sign-in can read but not make changes; run platform login again and allow changes")
	}
	args2 := map[string]any{"project": pr.Slug, "framework": p.Framework, "name": p.Name, "android_package": p.AndroidPackage, "android_sha256": fps,
		"ios_bundle_id": p.IOSBundleID, "ios_team_id": p.IOSTeamID, "ios_app_store_id": *storeID, "domain": *domain}
	var prev struct {
		Preview string `json:"preview"`
		Token   string `json:"confirm_token"`
	}
	msg, err := se.call(ctx, "setup_deep_links", args2, &prev)
	if err != nil {
		return err
	}
	if prev.Token == "" {
		return errors.New(strings.TrimSpace(msg))
	}
	fmt.Printf("\n%s.\n", prev.Preview)
	if *dry {
		fmt.Println("Dry run: nothing added.")
	} else {
		if !agree("Go ahead? [Y/n] ", *yes) {
			fmt.Println("Nothing changed. Run it again in a terminal to answer, or add --yes.")
			return nil
		}
		args2["confirm"], args2["confirm_token"] = true, prev.Token
		if _, err := se.call(ctx, "setup_deep_links", args2, nil); err != nil {
			return err
		}
	}

	var st struct {
		App struct {
			Name   string `json:"name"`
			Domain string `json:"domain"`
		} `json:"app"`
		Key   string           `json:"key"`
		Steps []linksetup.Step `json:"steps"`
	}
	if _, err := se.call(ctx, "get_deep_link_setup", map[string]any{"project": pr.Slug, "app": orStr(p.AndroidPackage, p.IOSBundleID), "framework": p.Framework}, &st); err != nil {
		if *dry {
			return nil // nothing added, so nothing to show the steps for
		}
		return err
	}
	d := st.App.Domain
	fmt.Printf("Domain:   %s (Clearlook serves its apple-app-site-association and assetlinks.json)\n\n", d)

	changes, err := linksetup.Apply(p, d, true)
	if err != nil {
		fmt.Println(err)
	}
	if len(changes) == 0 && err == nil {
		fmt.Println("The app's files already have everything.")
	}
	for _, c := range changes {
		fmt.Printf("  %s: %s\n", c.File, c.What)
	}
	if len(changes) > 0 && !*dry {
		if agree("Change these files? [Y/n] ", *yes) {
			if _, err := linksetup.Apply(p, d, false); err != nil {
				return err
			}
			fmt.Println("Changed.")
		} else {
			fmt.Println("Left as they are. The steps below say what to add.")
		}
	}
	if c := linksetup.InstallCommand(p); c != "" && !*dry {
		fmt.Printf("\nAdd the SDK: %s\n", c)
		if !*skipInstall && agree("Run it now? [Y/n] ", *yes) {
			cmd := shell(c)
			cmd.Dir, cmd.Stdout, cmd.Stderr = *dir, os.Stdout, os.Stderr
			if err := cmd.Run(); err != nil {
				fmt.Printf("That didn't finish (%v). Run it yourself in %s.\n", err, *dir)
			}
		}
	}
	for _, s := range st.Steps {
		if s.Code != "" && s.File == "" {
			fmt.Printf("\n%s:\n\n%s\n", s.Title, indent(s.Code))
			if s.Note != "" {
				fmt.Println("\n" + s.Note)
			}
		}
	}
	if !*dry {
		fmt.Println()
		saveRoutes(ctx, se, pr, p, *yes, false)
	}
	fmt.Printf("\nThen build the app onto a phone or emulator and run: platform links test\n")
	return nil
}

// saveRoutes reads the app's screens from its code and saves them (after a yes), so links to
// screens it doesn't have are stopped
func saveRoutes(ctx context.Context, se *session, pr project, p linksetup.Project, yes, dry bool) error {
	m, err := routemap.Extract(p.Dir, p.Framework)
	if err != nil {
		fmt.Println("Screens: " + err.Error())
		return err
	}
	ps := m.Paths()
	fmt.Printf("Screens (%s): %d\n", m.Source, len(ps))
	for _, r := range m.Routes {
		line := "  " + r.Path
		if r.Prefix {
			line += " and anything under it"
		}
		if r.File != "" {
			line += "   " + r.File
		}
		fmt.Println(line)
	}
	if dry {
		return nil
	}
	if !agree("Check new links against these screens? [Y/n] ", yes) {
		fmt.Println("Not saved. Links to any path stay allowed.")
		return nil
	}
	args := map[string]any{"project": pr.Slug, "app": orStr(p.AndroidPackage, p.IOSBundleID), "source": m.Source, "paths": ps}
	var prev struct {
		Token string `json:"confirm_token"`
	}
	msg, err := se.call(ctx, "save_route_map", args, &prev)
	if err != nil {
		return err
	}
	if prev.Token == "" {
		return errors.New(strings.TrimSpace(msg))
	}
	args["confirm"], args["confirm_token"] = true, prev.Token
	said, err := se.call(ctx, "save_route_map", args, nil)
	if err != nil {
		return err
	}
	fmt.Println(said)
	return nil
}

func linksRoutes(args []string, version string) error {
	fs := flag.NewFlagSet("links routes", flag.ContinueOnError)
	host := fs.String("host", "", "the server")
	proj := fs.String("project", "", "the project's slug, name or id")
	dir := fs.String("dir", ".", "the app's folder")
	yes := fs.Bool("yes", false, "save without asking")
	dry := fs.Bool("dry-run", false, "list the screens, and save nothing")
	if err := fs.Parse(args); err != nil {
		return err
	}
	p, err := linksetup.Detect(*dir)
	if err != nil {
		return err
	}
	if *dry {
		return saveRoutes(context.Background(), nil, project{}, p, false, true)
	}
	ctx := context.Background()
	se, err := connect(ctx, *host, version)
	if err != nil {
		return err
	}
	defer se.close()
	pr, err := se.pickProject(ctx, *proj)
	if err != nil {
		return err
	}
	if !se.has("save_route_map") {
		return errors.New("this sign-in can read but not make changes; run platform login again and allow changes")
	}
	return saveRoutes(ctx, se, pr, p, *yes, false)
}

// agree: --yes, or a yes typed at a terminal; no answer (no terminal, end of input) is a no
func agree(q string, yes bool) bool {
	if yes {
		return true
	}
	if !interactive() {
		return false
	}
	fmt.Print(q)
	line, err := stdin.ReadString('\n')
	if err != nil && line == "" {
		fmt.Println()
		return false
	}
	a := strings.ToLower(strings.TrimSpace(line))
	return a == "" || strings.HasPrefix(a, "y")
}

func indent(s string) string {
	var b strings.Builder
	sc := bufio.NewScanner(strings.NewReader(s))
	for sc.Scan() {
		b.WriteString("  " + sc.Text() + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

func linksTest(args []string, version string) error {
	fs := flag.NewFlagSet("links test", flag.ContinueOnError)
	host := fs.String("host", "", "the server")
	proj := fs.String("project", "", "the project's slug, name or id")
	app := fs.String("app", "", "the app's name, Android package or iOS bundle ID; empty when there is one")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	se, err := connect(ctx, *host, version)
	if err != nil {
		return err
	}
	defer se.close()
	pr, err := se.pickProject(ctx, *proj)
	if err != nil {
		return err
	}
	var res struct {
		Failures int `json:"failures"`
	}
	msg, err := se.call(ctx, "test_link_setup", map[string]any{"project": pr.Slug, "app": *app}, &res)
	if err != nil {
		return err
	}
	fmt.Println(msg)
	if res.Failures > 0 {
		return errFailed
	}
	return nil
}
