package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// zet runs the real command line in its own process.
func zet(t *testing.T, root string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "ZET_TEST_MAIN=1", "ZET_PATH="+root, "ZET_JOURNAL_PATH=", "ZET_JOURNAL_REMINDER=")
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return out.String(), err
}

func mustZet(t *testing.T, root string, args ...string) string {
	t.Helper()
	out, err := zet(t, root, args...)
	if err != nil {
		t.Fatalf("zet %v: %v\n%s", args, err, out)
	}
	return out
}

func gitEnv(t *testing.T) func(dir string, args ...string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip(err)
	}
	config := filepath.Join(t.TempDir(), "gitconfig")
	put(t, config, "[user]\nname = Test\nemail = test@example.invalid\n[init]\ndefaultBranch = main\n")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	return func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
}

// One unusable file must not block work on every other note, and must itself
// be removable.
func TestInvalidFileDoesNotBlock(t *testing.T) {
	zr, cfg := startup(t)
	target, other := createZet(t, zr, "Target"), createZet(t, zr, "Other")
	empty := filepath.Join(cfg.FleetRoot, "empty.md")
	untitled := filepath.Join(cfg.FleetRoot, "untitled.md")
	put(t, empty, "")
	put(t, untitled, "\nSee [[target]]\n")
	check(t, Sync(zr))
	p, err := planRename(zr, target.Path, "Renamed")
	check(t, err)
	check(t, p.apply(zr))
	if got := get(t, untitled); got != "\nSee [[renamed]]\n" {
		t.Fatalf("link in an invalid file not updated: %q", got)
	}
	_, err = moveNote(zr, target.Path, "permanent")
	check(t, err)
	_, err = Remove(zr, other.Path)
	check(t, err)
	_, err = Remove(zr, empty)
	check(t, err)
	if _, err := os.Stat(empty); !os.IsNotExist(err) {
		t.Fatal("invalid file cannot be removed")
	}
	if get(t, untitled) == "" {
		t.Fatal("invalid file changed")
	}
}

// An indexed note that becomes unusable keeps its row until it is repaired.
func TestInvalidFileKeepsRow(t *testing.T) {
	zr, _ := startup(t)
	z := createZet(t, zr, "Note")
	content := get(t, z.Path)
	put(t, z.Path, "")
	check(t, Sync(zr))
	if n := countRows(t, zr); n != 1 {
		t.Fatal(n)
	}
	put(t, z.Path, content)
	check(t, Sync(zr))
	history, err := History(zr)
	check(t, err)
	if len(history) != 1 || history[0].ID != z.ID {
		t.Fatal(history)
	}
}

func TestPathCase(t *testing.T) {
	zr, cfg := startup(t)
	a, b := createZet(t, zr, "One"), createZet(t, zr, "Two")
	put(t, a.Path, get(t, a.Path)+"\n[[two]]")
	upper := func(path string) string {
		return filepath.Join(cfg.Root, "FLEET", strings.ToUpper(filepath.Base(path)))
	}
	if _, err := os.Stat(upper(a.Path)); err != nil {
		t.Skip("case-sensitive filesystem")
	}
	z, err := Save(zr, upper(a.Path))
	check(t, err)
	if z.Path != a.Path || z.ID != a.ID {
		t.Fatal(z.Path, z.ID)
	}
	links, err := Links(zr, upper(a.Path))
	check(t, err)
	backlinks, err := Backlinks(zr, upper(b.Path))
	check(t, err)
	if len(links) != 1 || len(backlinks) != 1 {
		t.Fatal(links, backlinks)
	}
	check(t, openEntry(zr, upper(b.Path), func(string) error { return nil }))
}

func TestMergeStampsModified(t *testing.T) {
	zr, cfg := startup(t)
	src, dst := filepath.Join(cfg.FleetRoot, "b.md"), filepath.Join(cfg.FleetRoot, "a.md")
	put(t, dst, "# A\n\ncreated: 2024-01-01 10:00\nmodified: 2024-01-01 10:00\n")
	put(t, src, "# B\n\ncreated: 2023-01-01 10:00\nmodified: 2023-01-01 10:00\n")
	check(t, Sync(zr))
	_, err := mergeNotes(zr, src, dst, appendEdit)
	check(t, err)
	got := get(t, dst)
	if !strings.Contains(got, "created: 2024-01-01 10:00\nmodified: "+time.Now().Format("2006-01-02")) || !strings.Contains(got, "modified: 2023-01-01 10:00") {
		t.Fatal(got)
	}
}

func TestNoSideEffects(t *testing.T) {
	root := filepath.Join(t.TempDir(), "notes")
	for _, args := range [][]string{{"--version"}, {"--help"}, {"info"}, {"new", "--help"}, {"help", "journal"}} {
		mustZet(t, root, args...)
		if _, err := os.Stat(root); !os.IsNotExist(err) {
			t.Fatalf("%v created the notes folder", args)
		}
	}
}

func TestHelpAndAliases(t *testing.T) {
	root := t.TempDir()
	if out := mustZet(t, root, "help"); !strings.Contains(out, "backlog") || strings.Contains(out, mergeDriver) {
		t.Fatal(out)
	}
	if out := mustZet(t, root, "help", "rename"); !strings.Contains(out, "--dry-run") {
		t.Fatal(out)
	}
	mustZet(t, root, "quick", "A note")
	if out := mustZet(t, root, "h"); !strings.Contains(out, "HISTORY (1)") {
		t.Fatal(out)
	}
	mustZet(t, root, "todo", "notes")

	// Words after a capture command are text, never a subcommand.
	for _, word := range []string{"help", "h"} {
		mustZet(t, root, "quick", word, "wanted")
		mustZet(t, root, "j", word, "wanted")
		if out := mustZet(t, root, "search", "--all", word+" wanted"); !strings.Contains(out, "(2)") {
			t.Fatalf("%q was not captured: %s", word, out)
		}
	}
}

func TestSpecialCharactersInRoot(t *testing.T) {
	for _, name := range []string{"has#hash", "has%20percent", "has space"} {
		parent := t.TempDir()
		root := filepath.Join(parent, name)
		mustZet(t, root, "quick", "Findable")
		if out := mustZet(t, root, "search", "findable"); !strings.Contains(out, "Findable") {
			t.Errorf("%s: %s", name, out)
		}
		if _, err := os.Stat(filepath.Join(root, ".zet.db")); err != nil {
			t.Errorf("%s: database is elsewhere: %v", name, err)
		}
		if entries, err := os.ReadDir(parent); err != nil || len(entries) != 1 {
			t.Errorf("%s: files outside the notes folder: %v", name, entries)
		}
	}
}

func TestPlainOutput(t *testing.T) {
	root := t.TempDir()
	mustZet(t, root, "quick", "A note")
	if out := mustZet(t, root, "backlog"); strings.Contains(out, "\x1b") || !strings.Contains(out, "A note") {
		t.Fatalf("%q", out)
	}
	out, err := zet(t, root, "open", filepath.Join(root, "missing.md"))
	if err == nil || !strings.HasPrefix(out, "zet: ") {
		t.Fatalf("%v %q", err, out)
	}
}

// Two machines edit different paragraphs of one note. The modified: line
// differs too, and must not turn that into a conflict.
func TestPushMergesModifiedLine(t *testing.T) {
	git := gitEnv(t)
	base := t.TempDir()
	remote, a, b := filepath.Join(base, "remote"), filepath.Join(base, "it's a"), filepath.Join(base, "b")
	git(base, "init", "-q", "--bare", remote)
	git(base, "clone", "-q", remote, a)
	const gap = "\n1\n2\n3\n4\n5\n6\n"
	version := func(top, bottom, modified string) string {
		return "# Shared\n" + top + gap + bottom + gap + "created: 2024-01-01 10:00\nmodified: " + modified + "\n<!-- zet-id: x -->\n"
	}
	note := func(root string) string { return filepath.Join(root, "permanent", "shared.md") }
	check(t, os.MkdirAll(filepath.Join(a, "permanent"), 0700))
	put(t, filepath.Join(a, ".gitignore"), "/.zet.db*\n")
	put(t, note(a), version("top", "bottom", "2024-01-01 10:00"))
	git(a, "add", ".")
	git(a, "commit", "-qm", "base")
	git(a, "push", "-q", "-u", "origin", "HEAD")
	git(base, "clone", "-q", remote, b)

	put(t, note(a), version("top from a", "bottom", "2024-01-03 10:00"))
	mustZet(t, a, "push")
	put(t, note(b), version("top", "bottom from b", "2024-01-02 10:00"))
	mustZet(t, b, "push")
	if got, want := get(t, note(b)), version("top from a", "bottom from b", "2024-01-03 10:00"); got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}

	// The same paragraph is a real conflict: say so and change nothing.
	mustZet(t, a, "push")
	put(t, note(a), version("again a", "bottom from b", "2024-01-05 10:00"))
	mustZet(t, a, "push")
	mine := version("again b", "bottom from b", "2024-01-04 10:00")
	put(t, note(b), mine)
	out, err := zet(t, b, "push")
	if err == nil || !strings.Contains(out, "permanent/shared.md") || !strings.Contains(out, "Nothing was pushed") {
		t.Fatal(err, out)
	}
	if get(t, note(b)) != mine {
		t.Fatal("local note changed by a failed pull")
	}
	mustZet(t, b, "quick", "Captured after the conflict")
	if got := git(b, "status", "--porcelain", "--branch"); !strings.HasPrefix(got, "## main") || strings.Count(got, "\n") != 1 {
		t.Fatal(got)
	}
}
