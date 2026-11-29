package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tag = `<script defer src="https://s.example/s/0.1.0/w.js" data-key="pk_live_abc"></script>`

func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for p, c := range files {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, p), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDetectAndEdit(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		kind  string
		want  string // what the file must contain after the edit; "" means no edit, a hint instead
	}{
		{"next app with head", map[string]string{"package.json": `{"dependencies":{"next":"16"}}`, "app/layout.tsx": "export default function L({children}) {\n  return (\n    <html>\n      <head>\n        <title>x</title>\n      </head>\n      <body>{children}</body>\n    </html>\n  )\n}\n"},
			"nextjs-app", "      <head>\n        <script defer src=\"https://s.example/s/0.1.0/w.js\" data-key=\"pk_live_abc\" />\n        <title>x</title>"},
		{"next app without head", map[string]string{"package.json": `{"dependencies":{"next":"16"}}`, "src/app/layout.tsx": "    <html lang=\"en\">\n      <body className=\"x\">{children}</body>\n    </html>\n"},
			"nextjs-app", "      <head>\n        <script defer src=\"https://s.example/s/0.1.0/w.js\" data-key=\"pk_live_abc\" />\n      </head>\n      <body className=\"x\">"},
		{"next pages self-closed Head", map[string]string{"package.json": `{"dependencies":{"next":"14"}}`, "pages/_document.tsx": "    <Html>\n      <Head />\n      <body>\n"},
			"nextjs-pages", "      <Head>\n        <script defer src=\"https://s.example/s/0.1.0/w.js\" data-key=\"pk_live_abc\" />\n      </Head>\n      <body>"},
		{"vite index.html", map[string]string{"package.json": `{"devDependencies":{"vite":"7"}}`, "index.html": "<html>\n  <head>\n    <title>x</title>\n  </head>\n</html>\n"},
			"vite", "    <title>x</title>\n    " + tag + "\n  </head>"},
		{"plain html one line", map[string]string{"index.html": "<html><head><title>x</title></head><body></body></html>"},
			"html", "<title>x</title>" + tag + "</head>"},
		{"already there", map[string]string{"index.html": "<head>" + tag + "</head>"}, "html", "already"},
		{"two heads is not guessed", map[string]string{"index.html": "<head></head><template><head></head></template>"}, "html", ""},
		{"nuxt gets a hint", map[string]string{"package.json": `{"dependencies":{"nuxt":"4"}}`}, "nuxt", ""},
		{"wordpress", map[string]string{"wp-config.php": "<?php"}, "wordpress", ""},
		{"empty folder", map[string]string{}, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			write(t, dir, c.files)
			kind, file := detect(dir)
			if kind != c.kind {
				t.Fatalf("kind %q, want %q", kind, c.kind)
			}
			e := planEdit(kind, dir, file, tag)
			switch c.want {
			case "already":
				if !e.already {
					t.Fatalf("not seen as already installed: %+v", e)
				}
			case "":
				if e.file != "" || e.hint == "" {
					t.Fatalf("edited a file it should only hint at: %+v", e)
				}
			default:
				if !strings.Contains(e.after, c.want) {
					t.Fatalf("after edit:\n%s\nwant to contain:\n%s", e.after, c.want)
				}
				if strings.Count(e.after, "w.js") != 1 {
					t.Fatal("script added more than once")
				}
			}
		})
	}
}

func TestNormHost(t *testing.T) {
	for in, want := range map[string]string{"stats.example.com": "https://stats.example.com", "https://a.b/": "https://a.b", "localhost:8100": "http://localhost:8100"} {
		if got, err := normHost(in); err != nil || got != want {
			t.Errorf("%s: %s %v", in, got, err)
		}
	}
	if _, err := normHost("http://stats.example.com"); err == nil {
		t.Error("plain http to a public host allowed")
	}
}
