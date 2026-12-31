package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func copyTree(t *testing.T, from, to string) {
	t.Helper()
	filepath.WalkDir(from, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, p)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		b, _ := os.ReadFile(p)
		return os.WriteFile(filepath.Join(to, rel), b, 0o644)
	})
}

// DL-40: links migrate rewrites on a new branch and commits, leaves the starting branch alone, and
// refuses a folder with uncommitted changes
func TestLinksMigrate(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	dir := t.TempDir()
	copyTree(t, filepath.Join("..", "linkmigrate", "testdata", "firebase_flutter"), dir)
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	run("init", "-q", "-b", "main")
	run("add", "-A")
	run("commit", "-qm", "init")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@t")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@t")

	args := []string{"--dir", dir, "--domain", "go.shop.example", "--key", "pk_live_test", "--yes", "--skip-checks"}
	if err := linksMigrate(append([]string{"--dry-run"}, args...), "test"); err != nil {
		t.Fatal(err)
	}
	if b := run("branch", "--show-current"); b != "main" {
		t.Fatalf("a dry run made a branch: %s", b)
	}
	if err := linksMigrate(args, "test"); err != nil {
		t.Fatal(err)
	}
	if b := run("branch", "--show-current"); b != "clearlook/migrate-links" {
		t.Errorf("branch: %s", b)
	}
	if msg := run("log", "-1", "--format=%s"); msg != "Move deep links from Firebase Dynamic Links to Clearlook" {
		t.Errorf("commit: %s", msg)
	}
	if st := run("status", "--porcelain"); st != "" {
		t.Errorf("left uncommitted: %s", st)
	}
	if main := run("show", "main:lib/share.dart"); !strings.Contains(main, "page.link") {
		t.Error("the starting branch changed")
	}
	b, _ := os.ReadFile(filepath.Join(dir, "lib", "share.dart"))
	if !strings.Contains(string(b), "package:clearlook/firebase.dart") || !strings.Contains(string(b), "https://go.shop.example") {
		t.Errorf("share.dart: %s", b)
	}

	// uncommitted changes: refused, so a pull request holds only the migration
	run("checkout", "-q", "main")
	os.WriteFile(filepath.Join(dir, "lib", "extra.dart"), []byte("// wip\n"), 0o644)
	if err := linksMigrate(args, "test"); err == nil || !strings.Contains(err.Error(), "Commit or stash") {
		t.Errorf("dirty tree: %v", err)
	}
	os.Remove(filepath.Join(dir, "lib", "extra.dart"))
	// a second run takes the next branch name
	if err := linksMigrate(args, "test"); err != nil {
		t.Fatal(err)
	}
	if b := run("branch", "--show-current"); b != "clearlook/migrate-links-2" {
		t.Errorf("second branch: %s", b)
	}
}
