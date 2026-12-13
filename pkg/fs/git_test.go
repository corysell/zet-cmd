package fs

import (
	"os/exec"
	"path/filepath"
	"testing"
)

func TestScopedCommit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := git(dir, args...)
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	run("init", "-q")
	run("config", "user.email", "test@example.invalid")
	run("config", "user.name", "Test")
	run("config", "commit.gpgsign", "false")
	for _, name := range []string{"note with spaces.md", "unrelated", ".zet.db", ".zet.db-wal"} {
		if err := Write(filepath.Join(dir, name), "content"); err != nil {
			t.Fatal(err)
		}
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
	if err := Write(filepath.Join(dir, "note with spaces.md"), "edited"); err != nil {
		t.Fatal(err)
	}
	if err := GitCommit(dir, "fail", filepath.Join(dir, "note with spaces.md")); err == nil {
		t.Fatal("hidden commit error")
	}
}
