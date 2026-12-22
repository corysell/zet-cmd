package main

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

const precious = "PRECIOUS MERGE EDIT"

func appendEdit(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, "\n"+precious+"\n"...), 0600)
}

var keptAt = regexp.MustCompile(`kept at (\S+)\)`)

// draftFrom asserts the error names an existing file holding the edit.
func draftFrom(t *testing.T, err error) string {
	t.Helper()
	if err == nil {
		t.Fatal("merge unexpectedly succeeded")
	}
	m := keptAt.FindStringSubmatch(err.Error())
	if m == nil {
		t.Fatalf("error does not say where the draft is: %v", err)
	}
	if !strings.Contains(get(t, m[1]), precious) {
		t.Fatalf("draft at %s lost the edit", m[1])
	}
	return m[1]
}

func drafts(t *testing.T, root string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(root, ".zet-merge-*.md"))
	check(t, err)
	return matches
}

func TestMergeKeepsDraftOnFailure(t *testing.T) {
	zr, cfg := startup(t)
	src, err := New(zr, "Source")
	check(t, err)
	dst, err := New(zr, "Destination")
	check(t, err)

	// A second note with the source's title makes the planning step fail, since
	// links to it would be ambiguous.
	bad := filepath.Join(cfg.FleetRoot, "imported.md")
	put(t, bad, "# Source")
	put(t, filepath.Join(cfg.FleetRoot, "linking.md"), "# Linking\n[[source]]")
	_, err = mergeNotes(zr, src.Path, dst.Path, appendEdit)
	draft := draftFrom(t, err)
	if filepath.Dir(draft) != cfg.Root {
		t.Fatalf("draft should live in the notes root, got %s", draft)
	}
	if info, err := os.Stat(draft); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("draft mode: %v %v", info, err)
	}
	check(t, os.Remove(bad))

	// The apply step fails when the source changes while the editor is open.
	editor := func(path string) error {
		put(t, src.Path, get(t, src.Path)+"\nconcurrent edit")
		return appendEdit(path)
	}
	before := get(t, dst.Path)
	_, err = mergeNotes(zr, src.Path, dst.Path, editor)
	draftFrom(t, err)
	if get(t, dst.Path) != before {
		t.Fatal("failed merge changed the destination")
	}

	// A failing editor still keeps whatever was saved.
	_, err = mergeNotes(zr, src.Path, dst.Path, func(path string) error {
		check(t, appendEdit(path))
		return os.ErrDeadlineExceeded
	})
	draftFrom(t, err)

	// Success removes only its own draft; earlier ones stay for the user.
	kept := len(drafts(t, cfg.Root))
	p, err := mergeNotes(zr, src.Path, dst.Path, appendEdit)
	check(t, err)
	if p == nil || !strings.Contains(get(t, dst.Path), precious) {
		t.Fatal("merge not applied")
	}
	if n := len(drafts(t, cfg.Root)); n != kept {
		t.Fatalf("successful merge left a draft: %d -> %d", kept, n)
	}
}

func TestMergeCancelRemovesDraft(t *testing.T) {
	zr, cfg := startup(t)
	src, err := New(zr, "Source")
	check(t, err)
	dst, err := New(zr, "Destination")
	check(t, err)
	p, err := mergeNotes(zr, src.Path, dst.Path, func(string) error { return nil })
	if err != nil || p != nil {
		t.Fatalf("cancel: %v %v", p, err)
	}
	if d := drafts(t, cfg.Root); len(d) != 0 {
		t.Fatalf("cancelled merge left %v", d)
	}
}
