package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

/* ─────────────────────────────────────────────────────────
 * platform scan (Databuddy PRD SC-1 to SC-5): a tracking plan from the code
 *
 *   scan            reads the app on this machine (nothing is uploaded, no network):
 *                   the framework, its routes, the tracking calls already there
 *                   (Clearlook, PostHog, GA, Plausible, Mixpanel, Segment, Amplitude),
 *                   the flows worth a goal (sign up, pricing, checkout, thank you) and
 *                   payment SDKs; prints the plan and, with --write, keeps it in
 *                   clearlook.plan.json (your edits to that file are kept)
 *   scan --check    for CI: exits 1, naming each event, when a call the plan says is
 *                   tracked is no longer in the code
 *   scan --apply    signs in, compares the plan's goals and funnels with the project's
 *                   and creates what is missing after one yes; a second run adds nothing
 * ───────────────────────────────────────────────────────── */

const PlanFile = "clearlook.plan.json"

type PlanEvent struct {
	Name   string   `json:"name"`
	Status string   `json:"status"` // tracked (a Clearlook call is in the code) | suggested | missing
	Where  []string `json:"where,omitempty"`
	Why    string   `json:"why,omitempty"`
}

type PlanGoal struct {
	Name  string `json:"name"`
	Kind  string `json:"kind"` // path | event
	Match string `json:"match"`
}

type PlanFunnel struct {
	Name  string   `json:"name"`
	Steps []string `json:"steps"` // goal names, in order
}

type Plan struct {
	Schema    string       `json:"$schema,omitempty"`
	Version   int          `json:"version"`
	Framework string       `json:"framework"`
	Events    []PlanEvent  `json:"events"`
	Goals     []PlanGoal   `json:"goals"`
	Funnels   []PlanFunnel `json:"funnels"`
	Other     []OtherTool  `json:"other_tools,omitempty"`
	Payments  []string     `json:"payments,omitempty"`
}

type OtherTool struct {
	Tool   string   `json:"tool"`
	Calls  int      `json:"calls"`
	Events []string `json:"events,omitempty"`
	Switch string   `json:"switch"`
}

/* ── what the scanner reads ── */

var (
	sourceExt = map[string]bool{".js": true, ".jsx": true, ".ts": true, ".tsx": true, ".mjs": true, ".cjs": true, ".vue": true, ".svelte": true, ".astro": true, ".html": true, ".mdx": true}
	skipDirs  = map[string]bool{"node_modules": true, ".git": true, "dist": true, "build": true, ".next": true, ".nuxt": true, ".svelte-kit": true, ".output": true, "out": true, "coverage": true, "vendor": true, ".vercel": true, ".turbo": true}

	// a string argument, single, double or back quoted
	str = `\s*['"` + "`" + `]([^'"` + "`" + `\n]{1,80})['"` + "`]"
	// calls that name an event, per tool
	callRes = []struct {
		tool string
		re   *regexp.Regexp
	}{
		{"clearlook", regexp.MustCompile(`clearlook\??\.capture\(` + str)},
		{"posthog", regexp.MustCompile(`posthog\??\.capture\(` + str)},
		{"google-analytics", regexp.MustCompile(`gtag\(\s*['"]event['"]\s*,` + str)},
		{"plausible", regexp.MustCompile(`plausible\(` + str)},
		{"mixpanel", regexp.MustCompile(`mixpanel\??\.track\(` + str)},
		{"segment", regexp.MustCompile(`analytics\??\.track\(` + str)},
		{"amplitude", regexp.MustCompile(`amplitude\??\.(?:track|logEvent)\(` + str)},
	}
	switchPage = map[string]string{"posthog": "posthog", "google-analytics": "google-analytics", "plausible": "plausible"}
	paySDKs    = map[string]*regexp.Regexp{
		"Stripe":        regexp.MustCompile(`['"](@stripe/stripe-js|stripe)['"]|js\.stripe\.com`),
		"Paystack":      regexp.MustCompile(`['"](@paystack/inline-js|react-paystack|paystack)['"]|js\.paystack\.co`),
		"Paddle":        regexp.MustCompile(`['"]@paddle/paddle-js['"]|cdn\.paddle\.com`),
		"Lemon Squeezy": regexp.MustCompile(`lemonsqueezy|lmsqueezy`),
		"Polar":         regexp.MustCompile(`['"]@polar-sh/`),
		"Flutterwave":   regexp.MustCompile(`flutterwave`),
	}
	// routes worth a goal, by what their path says
	flows = []struct {
		re   *regexp.Regexp
		goal string
	}{
		// a product page, the shop's own word first: /shop/*, /products/*, …
		{regexp.MustCompile(`^/shop/\*$`), "Viewed a product"},
		{regexp.MustCompile(`^/products?/\*$`), "Viewed a product"},
		{regexp.MustCompile(`^/(store|item|items|course|courses|services)/\*$`), "Viewed a product"},
		{regexp.MustCompile(`(^|/)(cart|bag|basket)$`), "Opened cart"},
		{regexp.MustCompile(`(^|/)(sign-?up|register|join|get-started|start)$`), "Reached sign up"},
		{regexp.MustCompile(`(^|/)pricing$`), "Saw pricing"},
		{regexp.MustCompile(`(^|/)(checkout|pay|payment|billing/checkout)$`), "Started checkout"},
		{regexp.MustCompile(`(^|/)(thank-?you|thanks|success|welcome|confirmed?|order-complete)$`), "Finished"},
		{regexp.MustCompile(`^/(checkout|payment|pay)/(callback|return|complete)$`), "Finished"},
		{regexp.MustCompile(`(^|/)onboarding$`), "Started onboarding"},
	}
	// event names that mean a step people care about
	keyEvent = regexp.MustCompile(`(?i)sign.?up|signed.?up|register|purchase|paid|checkout|subscri|trial|order|upgrade|invite`)
)

type found struct {
	tool, event, file string
	line              int
}

// Scan reads dir and returns what it found (no files written, nothing sent anywhere).
func ScanDir(dir string) (Plan, []found, error) {
	kind, _ := detect(dir)
	p := Plan{Schema: "https://clearlook.dev/plan.schema.json", Version: 1, Framework: label(kind), Events: []PlanEvent{}, Goals: []PlanGoal{}, Funnels: []PlanFunnel{}}
	var calls []found
	pays := map[string]bool{}
	routes := map[string]bool{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != dir && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !sourceExt[filepath.Ext(path)] {
			return nil
		}
		if info, err := d.Info(); err != nil || info.Size() > 512<<10 {
			return nil
		}
		r := rel(dir, path)
		if route, ok := routeOf(kind, filepath.ToSlash(r)); ok {
			routes[route] = true
		}
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 64<<10), 1<<20)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			for _, c := range callRes {
				for _, m := range c.re.FindAllStringSubmatch(line, -1) {
					calls = append(calls, found{c.tool, strings.TrimSpace(m[1]), filepath.ToSlash(r), n})
				}
			}
			for name, re := range paySDKs {
				if re.MatchString(line) {
					pays[name] = true
				}
			}
		}
		return nil
	})
	if err != nil {
		return p, nil, err
	}
	// a payment SDK named in package.json counts even before any file imports it
	if b, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		var pkg struct {
			Deps    map[string]string `json:"dependencies"`
			DevDeps map[string]string `json:"devDependencies"`
		}
		json.Unmarshal(b, &pkg)
		for name := range pkg.Deps {
			for sdk, re := range paySDKs {
				if re.MatchString(`'` + name + `'`) {
					pays[sdk] = true
				}
			}
		}
	}

	// events: Clearlook calls are tracked; key events another tool sends are suggested
	byName := map[string]*PlanEvent{}
	other := map[string]*OtherTool{}
	for _, c := range calls {
		at := fmt.Sprintf("%s:%d", c.file, c.line)
		if c.tool == "clearlook" {
			e := byName[c.event]
			if e == nil || e.Status != "tracked" {
				byName[c.event] = &PlanEvent{Name: c.event, Status: "tracked"}
				e = byName[c.event]
			}
			e.Where = appendOnce(e.Where, at)
			continue
		}
		o := other[c.tool]
		if o == nil {
			o = &OtherTool{Tool: c.tool, Switch: "https://clearlook.dev/switch/" + orEmpty(switchPage[c.tool], "")}
			if switchPage[c.tool] == "" {
				o.Switch = "https://docs.clearlook.dev/switching"
			}
			other[c.tool] = o
		}
		o.Calls++
		o.Events = appendOnce(o.Events, c.event)
		if byName[c.event] == nil {
			byName[c.event] = &PlanEvent{Name: c.event, Status: "suggested", Why: "sent to " + c.tool + " today"}
		}
		if byName[c.event].Status == "suggested" {
			byName[c.event].Where = appendOnce(byName[c.event].Where, at)
		}
	}
	for _, e := range byName {
		p.Events = append(p.Events, *e)
	}
	sort.Slice(p.Events, func(i, j int) bool { return p.Events[i].Name < p.Events[j].Name })
	for _, o := range other {
		sort.Strings(o.Events)
		p.Other = append(p.Other, *o)
	}
	sort.Slice(p.Other, func(i, j int) bool { return p.Other[i].Tool < p.Other[j].Tool })
	for name := range pays {
		p.Payments = append(p.Payments, name)
	}
	sort.Strings(p.Payments)

	// goals: the flow pages, then the key events already sent
	have := map[string]bool{}
	var rs []string
	for r := range routes {
		rs = append(rs, r)
	}
	sort.Strings(rs)
	for _, fl := range flows {
		for _, r := range rs {
			if fl.re.MatchString(r) && !have[fl.goal] {
				p.Goals = append(p.Goals, PlanGoal{Name: fl.goal, Kind: "path", Match: r})
				have[fl.goal] = true
			}
		}
	}
	for _, e := range p.Events {
		if keyEvent.MatchString(e.Name) && !have[e.Name] {
			p.Goals = append(p.Goals, PlanGoal{Name: e.Name, Kind: "event", Match: e.Name})
			have[e.Name] = true
		}
	}
	if len(p.Payments) > 0 {
		p.Goals = append(p.Goals, PlanGoal{Name: "Paid", Kind: "payment", Match: "$payment"})
		have["Paid"] = true
	}

	// funnels: the flows in the order people walk them
	var steps []string
	for _, g := range []string{"Viewed a product", "Opened cart", "Saw pricing", "Reached sign up", "Started onboarding", "Started checkout", "Finished", "Paid"} {
		if have[g] {
			steps = append(steps, g)
		}
	}
	if len(steps) >= 2 {
		p.Funnels = append(p.Funnels, PlanFunnel{Name: "From pricing to " + strings.ToLower(steps[len(steps)-1]), Steps: steps})
		if steps[0] != "Saw pricing" {
			p.Funnels[0].Name = steps[0] + " to " + strings.ToLower(steps[len(steps)-1])
		}
	}
	return p, calls, nil
}

// routeOf turns a page file into its URL path, per framework (false when the file is not a page)
func routeOf(kind, f string) (string, bool) {
	trim := func(s string, pre ...string) (string, bool) {
		for _, x := range pre {
			if strings.HasPrefix(s, x) {
				return strings.TrimPrefix(s, x), true
			}
		}
		return "", false
	}
	clean := func(r string) string {
		parts := []string{}
		for _, seg := range strings.Split(r, "/") {
			if seg == "" || seg == "index" || strings.HasPrefix(seg, "(") || strings.HasPrefix(seg, "_") {
				continue // route groups, index files, private folders
			}
			if strings.HasPrefix(seg, "[") {
				seg = "*" // a dynamic segment ([slug], [...rest]) matches any page under it
			}
			parts = append(parts, seg)
		}
		return "/" + strings.Join(parts, "/")
	}
	ext := filepath.Ext(f)
	base := strings.TrimSuffix(filepath.Base(f), ext)
	switch kind {
	case "nextjs-app":
		if r, ok := trim(f, "app/", "src/app/"); ok && base == "page" {
			return clean(filepath.ToSlash(filepath.Dir(r))), true
		}
	case "nextjs-pages", "nuxt", "astro":
		if r, ok := trim(f, "pages/", "src/pages/"); ok && !strings.HasPrefix(r, "api/") {
			return clean(strings.TrimSuffix(r, ext)), true
		}
	case "sveltekit":
		if r, ok := trim(f, "src/routes/"); ok && base == "+page" {
			return clean(filepath.ToSlash(filepath.Dir(r))), true
		}
	default:
		if ext == ".html" && !strings.Contains(f, "/") || strings.HasPrefix(f, "public/") && ext == ".html" {
			return clean(strings.TrimSuffix(strings.TrimPrefix(f, "public/"), ext)), true
		}
	}
	return "", false
}

func appendOnce(xs []string, x string) []string {
	for _, y := range xs {
		if y == x {
			return xs
		}
	}
	return append(xs, x)
}

func orEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Merge keeps what a person decided in the plan file: their goals and funnels stay, events they
// added by hand stay, and a tracked event no longer in the code becomes "missing".
func Merge(old, fresh Plan) Plan {
	out := fresh
	seen := map[string]bool{}
	for _, e := range fresh.Events {
		seen[e.Name] = true
	}
	for _, e := range old.Events {
		if seen[e.Name] {
			continue
		}
		if e.Status == "tracked" || e.Status == "missing" {
			e.Status, e.Where = "missing", nil
		}
		out.Events = append(out.Events, e)
	}
	sort.Slice(out.Events, func(i, j int) bool { return out.Events[i].Name < out.Events[j].Name })
	goals := map[string]bool{}
	out.Goals = append([]PlanGoal{}, old.Goals...)
	for _, g := range old.Goals {
		goals[g.Name] = true
	}
	for _, g := range fresh.Goals {
		if !goals[g.Name] {
			out.Goals = append(out.Goals, g)
		}
	}
	funnels := map[string]bool{}
	out.Funnels = append([]PlanFunnel{}, old.Funnels...)
	for _, f := range old.Funnels {
		funnels[f.Name] = true
	}
	for _, f := range fresh.Funnels {
		if !funnels[f.Name] {
			out.Funnels = append(out.Funnels, f)
		}
	}
	return out
}

func readPlan(path string) (Plan, bool) {
	var p Plan
	b, err := os.ReadFile(path)
	if err != nil {
		return p, false
	}
	return p, json.Unmarshal(b, &p) == nil
}

// Scan: platform scan [--dir .] [--write] [--check] [--apply] [--host h] [--project p] [--yes]
func Scan(args []string, version string) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	dir := fs.String("dir", ".", "the app's folder")
	write := fs.Bool("write", false, "save the plan to "+PlanFile)
	check := fs.Bool("check", false, "fail when tracking the plan lists has gone from the code (for CI)")
	apply := fs.Bool("apply", false, "create the plan's goals and funnels in the project")
	host := fs.String("host", "", "the server, for --apply")
	proj := fs.String("project", "", "the project, for --apply")
	yes := fs.Bool("yes", false, "apply without asking")
	if err := fs.Parse(args); err != nil {
		return err
	}
	fresh, _, err := ScanDir(*dir)
	if err != nil {
		return err
	}
	path := filepath.Join(*dir, PlanFile)
	old, hadPlan := readPlan(path)
	plan := fresh
	if hadPlan {
		plan = Merge(old, fresh)
	}

	if *check {
		if !hadPlan {
			return fmt.Errorf("no %s here; run: platform scan --write", PlanFile)
		}
		var gone []string
		for _, e := range plan.Events {
			if e.Status == "missing" {
				gone = append(gone, e.Name)
			}
		}
		if len(gone) > 0 {
			fmt.Fprintf(os.Stderr, "Tracking removed: %s is in %s but no longer sent anywhere in the code.\n", strings.Join(quoteAll(gone), ", "), PlanFile)
			fmt.Fprintln(os.Stderr, "Put the clearlook.capture call back, or remove the event from the plan if that is on purpose.")
			return errors.New("tracking check failed")
		}
		fmt.Printf("Tracking check passed: every tracked event in %s is still sent.\n", PlanFile)
		return nil
	}

	printPlan(plan)
	if *write {
		b, _ := json.MarshalIndent(plan, "", "  ")
		if err := os.WriteFile(path, append(b, '\n'), 0o644); err != nil {
			return err
		}
		fmt.Printf("\nSaved %s. Edit it freely; scans keep your goals, funnels and events.\n", rel(*dir, path))
	} else if !*apply {
		fmt.Printf("\nNothing written. Run with --write to save %s.\n", PlanFile)
	}
	if *apply {
		return applyPlan(*host, *proj, version, plan, *yes)
	}
	return nil
}

func quoteAll(xs []string) []string {
	out := make([]string, len(xs))
	for i, x := range xs {
		out[i] = `"` + x + `"`
	}
	return out
}

func printPlan(p Plan) {
	fmt.Printf("App: %s (read on this machine; nothing was sent)\n", p.Framework)
	if len(p.Events) > 0 {
		fmt.Println("\nEvents")
		for _, e := range p.Events {
			where := ""
			if len(e.Where) > 0 {
				where = "  " + e.Where[0]
			}
			note := map[string]string{"tracked": "tracked", "suggested": "suggested, " + e.Why, "missing": "MISSING from the code"}[e.Status]
			fmt.Printf("  %-28s %s%s\n", e.Name, note, where)
		}
	}
	if len(p.Goals) > 0 {
		fmt.Println("\nGoals")
		for _, g := range p.Goals {
			fmt.Printf("  %-28s %s %s\n", g.Name, g.Kind, g.Match)
		}
	}
	for _, f := range p.Funnels {
		fmt.Printf("\nFunnel: %s\n  %s\n", f.Name, strings.Join(f.Steps, " → "))
	}
	for _, o := range p.Other {
		fmt.Printf("\nAlso sending to %s: %d calls. Keep both for now, or move over: %s\n", o.Tool, o.Calls, o.Switch)
	}
	if len(p.Payments) > 0 {
		fmt.Printf("\nPayments: %s. Pass window.clearlook.checkout() to the checkout so revenue is credited to the visit.\n", strings.Join(p.Payments, ", "))
	}
}

/* ── apply: goals and funnels through the project's AI connection, the same tools an AI app uses ── */

func applyPlan(host, proj, version string, plan Plan, yes bool) error {
	ctx := context.Background()
	se, err := connect(ctx, host, version)
	if err != nil {
		return err
	}
	defer se.close()
	p, err := se.pickProject(ctx, proj)
	if err != nil {
		return err
	}
	var cur struct {
		Goals   []struct{ ID, Name, Kind, Match string } `json:"goals"`
		Funnels []struct {
			ID, Name string
		} `json:"funnels"`
	}
	if _, err := se.call(ctx, "list_goals", map[string]any{"project": p.Slug}, &cur); err != nil {
		return err
	}
	haveGoal, haveFunnel := map[string]bool{}, map[string]bool{}
	for _, g := range cur.Goals {
		haveGoal[strings.ToLower(g.Name)] = true
	}
	for _, f := range cur.Funnels {
		haveFunnel[strings.ToLower(f.Name)] = true
	}
	var newGoals []PlanGoal
	var newFunnels []PlanFunnel
	for _, g := range plan.Goals {
		if !haveGoal[strings.ToLower(g.Name)] {
			newGoals = append(newGoals, g)
		}
	}
	for _, f := range plan.Funnels {
		if !haveFunnel[strings.ToLower(f.Name)] {
			newFunnels = append(newFunnels, f)
		}
	}
	if len(newGoals) == 0 && len(newFunnels) == 0 {
		fmt.Printf("\n%s already has every goal and funnel in the plan. Nothing to do.\n", p.Name)
		return nil
	}
	fmt.Printf("\nTo add to %s:\n", p.Name)
	for _, g := range newGoals {
		fmt.Printf("  goal    %s (%s %s)\n", g.Name, g.Kind, g.Match)
	}
	for _, f := range newFunnels {
		fmt.Printf("  funnel  %s: %s\n", f.Name, strings.Join(f.Steps, " → "))
	}
	if !yes && !strings.HasPrefix(strings.ToLower(ask("Add them? [y/N] ")), "y") {
		fmt.Println("Nothing changed.")
		return nil
	}
	// each write: a preview, then the confirmed call (the server's own confirmation step)
	do := func(tool string, args map[string]any) error {
		if !se.has(tool) {
			return fmt.Errorf("this sign-in can read but not make changes; run platform login again and allow changes, or use a key with that permission")
		}
		var prev struct {
			Token string `json:"confirm_token"`
		}
		msg, err := se.call(ctx, tool, args, &prev)
		if err != nil {
			return err
		}
		if prev.Token == "" {
			return errors.New(strings.TrimSpace(msg)) // no preview to confirm: the server says why
		}
		args["confirm"], args["confirm_token"] = true, prev.Token
		_, err = se.call(ctx, tool, args, nil)
		return err
	}
	for _, g := range newGoals {
		if err := do("create_goal", map[string]any{"project": p.Slug, "name": g.Name, "kind": g.Kind, "match": g.Match}); err != nil {
			return fmt.Errorf("goal %s: %w", g.Name, err)
		}
		fmt.Printf("  added goal %s\n", g.Name)
	}
	for _, f := range newFunnels {
		if err := do("create_funnel", map[string]any{"project": p.Slug, "name": f.Name, "steps": f.Steps}); err != nil {
			return fmt.Errorf("funnel %s: %w", f.Name, err)
		}
		fmt.Printf("  added funnel %s\n", f.Name)
	}
	return nil
}
