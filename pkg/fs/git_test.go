package fs

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// isolate keeps the developer's own Git settings out of the tests.
func isolate(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip(err)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", write(t, t.TempDir(), "gitconfig",
		"[user]\nname = Test\nemail = test@example.invalid\n[init]\ndefaultBranch = main\n"))
}

func runner(t *testing.T, dir string) func(args ...string) string {
	return func(args ...string) string {
		t.Helper()
		out, err := git(dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
}

func TestScopedCommit(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	run := runner(t, dir)
	run("init", "-q")
	for _, name := range []string{"note with spaces.md", "unrelated", ".zet.db", ".zet.db-wal"} {
		write(t, dir, name, "content")
	}
	run("add", "unrelated")
	if err := GitCommit(dir, "test", filepath.Join(dir, "note with spaces.md")); err != nil {
		t.Fatal(err)
	}
	if got := run("ls-tree", "-r", "--name-only", "HEAD"); got != "note with spaces.md\n" {
		t.Fatal(got)
	}
	if got := run("diff", "--cached", "--name-only"); got != "unrelated\n" {
		t.Fatal(got)
	}
	run("add", "-f", ".zet.db")
	if err := CheckPush(dir); err == nil {
		t.Fatal("push allowed for a tracked database")
	}
	run("config", "commit.gpgsign", "true")
	run("config", "gpg.program", filepath.Join(dir, "missing-signer"))
	write(t, dir, "note with spaces.md", "edited")
	if err := GitCommit(dir, "fail", filepath.Join(dir, "note with spaces.md")); err == nil {
		t.Fatal("hidden commit error")
	}
}

// A file staged and then deleted before its first commit must not stop the
// rest of the commit.
func TestCommitSkipsVanishedFile(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	run := runner(t, dir)
	run("init", "-q")
	gone, kept := write(t, dir, "gone.md", "x"), write(t, dir, "[kept] é.md", "x")
	run("add", "gone.md")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	if err := GitCommit(dir, "test", gone, kept); err != nil {
		t.Fatal(err)
	}
	if got := run("ls-tree", "-r", "-z", "--name-only", "HEAD"); got != "[kept] é.md\x00" {
		t.Fatalf("%q", got)
	}
}

// Windows rejects command lines over 32K characters.
func TestCommitManyFiles(t *testing.T) {
	isolate(t)
	dir := t.TempDir()
	run := runner(t, dir)
	run("init", "-q")
	const n = 1200
	var paths []string
	for i := range n {
		paths = append(paths, write(t, dir, fmt.Sprintf("fleet/2024010112%04d-a-longer-name.md", i), "x"))
	}
	if err := GitCommit(dir, "explicit", paths[:n-1]...); err != nil {
		t.Fatal(err)
	}
	if err := GitCommit(dir, "all"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(run("ls-tree", "-r", "--name-only", "HEAD"), "\n"); got != n {
		t.Fatalf("committed %d of %d files", got, n)
	}
	if got := run("rev-list", "--count", "HEAD"); got != "2\n" {
		t.Fatal(got)
	}
}

func TestPullConflictRestoresRepository(t *testing.T) {
	isolate(t)
	root := t.TempDir()
	remote, a, b := filepath.Join(root, "remote"), filepath.Join(root, "a"), filepath.Join(root, "b")
	runner(t, root)("init", "-q", "--bare", remote)
	runner(t, root)("clone", "-q", remote, a)
	runA := runner(t, a)
	note := write(t, a, "fleet/note.md", "base\n")
	if err := GitCommit(a, "base", note); err != nil {
		t.Fatal(err)
	}
	runA("push", "-q", "-u", "origin", "HEAD")
	runner(t, root)("clone", "-q", remote, b)
	runB := runner(t, b)

	write(t, a, "fleet/note.md", "from a\n")
	if err := GitCommit(a, "a", note); err != nil {
		t.Fatal(err)
	}
	runA("push", "-q")
	noteB := write(t, b, "fleet/note.md", "from b\n")
	if err := GitCommit(b, "b", noteB); err != nil {
		t.Fatal(err)
	}
	before := runB("rev-parse", "HEAD")

	err := GitPull(b)
	if err == nil || !strings.Contains(err.Error(), "fleet/note.md") {
		t.Fatal("conflict not explained:", err)
	}
	if got := runB("rev-parse", "HEAD"); got != before {
		t.Fatal("history changed")
	}
	if got := runB("symbolic-ref", "--short", "HEAD"); got != "main\n" {
		t.Fatal(got)
	}
	if got := runB("status", "--porcelain"); got != "" {
		t.Fatal(got)
	}

	// The user may start the same rebase by hand. Nothing may be committed to
	// it, or "git rebase --abort" would delete a note captured meanwhile.
	if _, err := git(b, "pull", "--rebase", "-q"); err == nil {
		t.Fatal("expected a conflict")
	}
	captured := write(t, b, "fleet/new.md", "captured\n")
	if err := GitCommit(b, "new", captured); err == nil || !strings.Contains(err.Error(), "rebase is in progress") {
		t.Fatal("committed during a rebase:", err)
	}
	if err := CheckPush(b); err == nil {
		t.Fatal("push allowed during a rebase")
	}
	runB("rebase", "--abort")
	if _, err := os.Stat(captured); err != nil {
		t.Fatal("captured note lost:", err)
	}
	if err := GitCommit(b, "new", captured); err != nil {
		t.Fatal(err)
	}
}
