package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type installConfig struct {
	Key     string            `json:"write_key"`
	Host    string            `json:"host"`
	Snippet string            `json:"snippet"`
	DSN     string            `json:"error_dsn"`
	SiteURL string            `json:"site_url"`
	HasData bool              `json:"has_data"`
	Env     map[string]string `json:"env"`
}

// Init: platform init [--host h] [--project p] [--dir .] [--yes]
// Sign in, pick the project, find the app's root layout, add the script once (after a yes),
// send a test event and wait for it.
func Init(args []string, version string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	host := fs.String("host", "", "the server, like stats.example.com")
	proj := fs.String("project", "", "the project's slug, name or id")
	dir := fs.String("dir", ".", "the app's folder")
	yes := fs.Bool("yes", false, "change files without asking")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	se, err := connect(ctx, *host, version)
	if err != nil {
		return err
	}
	defer se.close()
	p, err := se.pickProject(ctx, *proj)
	if err != nil {
		return err
	}
	se.remember(p)
	var cfg installConfig
	if _, err := se.call(ctx, "get_install_config", map[string]any{"project": p.Slug}, &cfg); err != nil {
		return err
	}
	if cfg.Key == "" {
		return fmt.Errorf("%s has no write key yet; an admin opens Connect your site once to make one", p.Name)
	}
	fmt.Printf("Project: %s\n", p.Name)

	kind, file := detect(*dir)
	fmt.Printf("App: %s\n", label(kind))
	plan := planEdit(kind, *dir, file, cfg.Snippet)
	switch {
	case plan.already:
		fmt.Printf("The script is already in %s. Nothing to add.\n", rel(*dir, plan.file))
	case plan.file != "":
		fmt.Printf("\nAdd this to %s:\n\n  %s\n\n", rel(*dir, plan.file), plan.line)
		if *yes || (interactive() && strings.ToLower(ask("Change the file? [Y/n] ")) != "n") {
			if err := os.WriteFile(plan.file, []byte(plan.after), 0o644); err != nil {
				return err
			}
			fmt.Printf("Added to %s.\n", rel(*dir, plan.file))
		} else {
			fmt.Println("Left as it is. Add the line yourself.")
		}
	default:
		fmt.Printf("\n%s\n\n  %s\n", plan.hint, cfg.Snippet)
	}
	if cfg.DSN != "" {
		fmt.Printf("\nFor errors, any Sentry SDK takes this DSN (public, like the key):\n  PLATFORM_DSN=%s\n", cfg.DSN)
	}
	fmt.Println()
	ok, err := verify(ctx, se, p, 30, false)
	if err != nil {
		return err
	}
	if ok {
		fmt.Println("\nDeploy, open your site once, then run platform verify to see visits arrive.")
	}
	return nil
}

func label(kind string) string {
	if kind == "" {
		return "not recognised"
	}
	return map[string]string{
		"nextjs-app": "Next.js (App Router)", "nextjs-pages": "Next.js (Pages Router)", "vite": "Vite", "sveltekit": "SvelteKit",
		"astro": "Astro", "nuxt": "Nuxt", "html": "HTML", "wordpress": "WordPress",
	}[kind]
}

func rel(dir, f string) string {
	if r, err := filepath.Rel(dir, f); err == nil {
		return r
	}
	return f
}

// detect names the app in dir and the file the script belongs in
func detect(dir string) (kind, file string) {
	exists := func(p string) bool { _, err := os.Stat(filepath.Join(dir, p)); return err == nil }
	first := func(paths ...string) string {
		for _, p := range paths {
			if exists(p) {
				return filepath.Join(dir, p)
			}
		}
		return ""
	}
	if exists("wp-config.php") || exists("wp-content") {
		return "wordpress", ""
	}
	var pkg struct {
		Deps    map[string]string `json:"dependencies"`
		DevDeps map[string]string `json:"devDependencies"`
	}
	if b, err := os.ReadFile(filepath.Join(dir, "package.json")); err == nil {
		json.Unmarshal(b, &pkg)
	}
	has := func(n string) bool { _, a := pkg.Deps[n]; _, b := pkg.DevDeps[n]; return a || b }
	switch {
	case has("next"):
		if f := first("app/layout.tsx", "app/layout.jsx", "app/layout.js", "src/app/layout.tsx", "src/app/layout.jsx", "src/app/layout.js"); f != "" {
			return "nextjs-app", f
		}
		return "nextjs-pages", first("pages/_document.tsx", "pages/_document.jsx", "pages/_document.js", "src/pages/_document.tsx", "src/pages/_document.jsx", "src/pages/_document.js")
	case has("nuxt"):
		return "nuxt", ""
	case has("@sveltejs/kit"):
		return "sveltekit", first("src/app.html")
	case has("astro"):
		matches, _ := filepath.Glob(filepath.Join(dir, "src/layouts/*.astro"))
		for _, m := range matches {
			if b, err := os.ReadFile(m); err == nil && strings.Contains(string(b), "</head>") {
				return "astro", m
			}
		}
		return "astro", ""
	case has("vite"):
		return "vite", first("index.html")
	}
	if f := first("index.html", "public/index.html"); f != "" {
		return "html", f
	}
	return "", ""
}

type edit struct {
	file, line, after, hint string
	already                 bool
}

// planEdit decides the one change, or says where the line goes when the file is not a shape it
// can change safely. It never adds the script twice.
func planEdit(kind, dir, file, snippet string) edit {
	jsx := strings.Replace(snippet, "></script>", " />", 1) // the same tag, self-closed for JSX
	hint := map[string]string{
		"nextjs-app":   "Put this inside <head> in app/layout.tsx:",
		"nextjs-pages": "Put this inside <Head> in pages/_document.tsx:",
		"nuxt":         "Add this to app.head.script in nuxt.config, or to your layout:",
		"astro":        "Put this inside <head> in the layout every page uses:",
		"wordpress":    "Install the Clearlook plugin (Plugins › Add New › Upload, from <server>/downloads/wordpress.zip) and paste your key, or put this in the theme's <head>:",
		"":             "Put this in the <head> of every page (the root layout, or index.html):",
	}[kind]
	if hint == "" {
		hint = "Put this in the <head> of every page:"
	}
	if file == "" {
		return edit{hint: hint}
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return edit{hint: hint}
	}
	src := string(b)
	if strings.Contains(src, "/s/") && strings.Contains(src, "/w.js") || strings.Contains(src, `data-key="pk_`) {
		return edit{file: file, already: true}
	}
	indentAfter := func(i int) string { // the indentation of the line holding position i, plus two
		start := strings.LastIndex(src[:i], "\n") + 1
		j := start
		for j < len(src) && (src[j] == ' ' || src[j] == '\t') {
			j++
		}
		return src[start:j] + "  "
	}
	insert := func(at int, text string) edit {
		return edit{file: file, line: strings.TrimSpace(text), after: src[:at] + text + src[at:]}
	}
	switch kind {
	case "nextjs-app":
		if i := strings.Index(src, "<head>"); i >= 0 && strings.Count(src, "<head>") == 1 {
			at := i + len("<head>")
			return insert(at, "\n"+indentAfter(i)+jsx)
		}
		if i := strings.Index(src, "<body"); i >= 0 && strings.Count(src, "<body") == 1 && !strings.Contains(src, "<head") {
			ind := indentAfter(i)[2:]
			return edit{file: file, line: jsx, after: src[:i] + "<head>\n" + ind + "  " + jsx + "\n" + ind + "</head>\n" + ind + src[i:]}
		}
	case "nextjs-pages":
		if strings.Count(src, "<Head />") == 1 && !strings.Contains(src, "<Head>") {
			i := strings.Index(src, "<Head />")
			ind := indentAfter(i)[2:]
			return edit{file: file, line: jsx, after: src[:i] + "<Head>\n" + ind + "  " + jsx + "\n" + ind + "</Head>" + src[i+len("<Head />"):]}
		}
		if i := strings.Index(src, "<Head>"); i >= 0 && strings.Count(src, "<Head>") == 1 {
			return insert(i+len("<Head>"), "\n"+indentAfter(i)+jsx)
		}
	default: // html, vite, sveltekit, astro: before </head>
		low := strings.ToLower(src)
		if i := strings.Index(low, "</head>"); i >= 0 && strings.Count(low, "</head>") == 1 {
			ls := strings.LastIndex(src[:i], "\n") + 1
			if pre := src[ls:i]; strings.TrimSpace(pre) == "" { // </head> on its own line: a new line above it
				return insert(ls, pre+"  "+snippet+"\n")
			}
			return insert(i, snippet)
		}
	}
	return edit{hint: hint}
}
