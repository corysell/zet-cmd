package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/corysell/zet-cmd/internal/model"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func put(t *testing.T, path, data string) {
	t.Helper()
	check(t, os.WriteFile(path, []byte(data), 0600))
}
func get(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	check(t, err)
	return string(b)
}

func TestReconcile(t *testing.T) {
	zr, c := startup(t)
	check(t, Sync(zr))
	a, b := filepath.Join(c.FleetRoot, "same.md"), filepath.Join(c.PermanentRoot, "same.md")
	put(t, a, "# Source\n[[target]]\nquokka")
	put(t, b, "# Target")
	check(t, os.Mkdir(filepath.Join(c.FleetRoot, "nested.md"), 0700))
	put(t, filepath.Join(c.FleetRoot, "ignored.txt"), "")
	check(t, Sync(zr))
	put(t, a, "# Source\n[[target]]\nblue-tiger")
	moved := filepath.Join(c.PermanentRoot, "moved.md")
	check(t, os.Rename(b, moved))
	check(t, Sync(zr))
	notes, err := zr.ListAll(context.Background())
	check(t, err)
	if len(notes) != 2 {
		t.Fatal(notes)
	}
	refs, err := Links(zr, a)
	check(t, err)
	if len(refs) != 1 || refs[0].Path != moved {
		t.Fatal(refs)
	}
	for query, n := range map[string]int{"blue-tiger": 1, "quokka": 0} {
		got, err := zr.Filter(context.Background(), query, "", "")
		check(t, err)
		if len(got) != n {
			t.Fatalf("%s: %v", query, got)
		}
	}
	check(t, os.Remove(a))
	check(t, os.Remove(moved))
	check(t, Sync(zr))
	notes, err = zr.ListAll(context.Background())
	check(t, err)
	if len(notes) != 0 {
		t.Fatal(notes)
	}
}

func TestEditGuards(t *testing.T) {
	zr, c := startup(t)
	z, err := Quick(zr, "Before")
	check(t, err)
	last, err := recent(context.Background(), zr, "", 1)
	check(t, err)
	if len(last) != 1 || last[0].ID != z.ID {
		t.Fatal(last)
	}
	put(t, z.Path, "# Before\r\nexternal edit\r\n")
	p, err := planRename(zr, z.Path, "After")
	check(t, err)
	check(t, p.apply(zr))
	if !strings.Contains(get(t, z.Path), "# After\r\nexternal edit\r\n") {
		t.Fatal("external edit lost")
	}
	p, err = moveNote(zr, z.Path, "permanent")
	check(t, err)
	other := filepath.Join(c.FleetRoot, "after.md")
	put(t, other, "# Unindexed")
	if _, err = moveNote(zr, p.result.Path, "fleet"); err == nil || get(t, other) != "# Unindexed" {
		t.Fatal("destination overwritten")
	}
	// Two files with one ID make indexing fail after the file is gone.
	put(t, filepath.Join(c.FleetRoot, "copy.md"), get(t, p.result.Path))
	if _, err = Remove(zr, other); err == nil || get(t, other) != "# Unindexed" {
		t.Fatal("missing rollback")
	}
}

func TestMergeProtection(t *testing.T) {
	zr, _ := startup(t)
	src, err := New(zr, "Source")
	check(t, err)
	dst, err := New(zr, "Destination")
	check(t, err)
	put(t, src.Path, "# Source\nnew source")
	put(t, dst.Path, "# Destination\nnew destination")
	editor := func(path string) error { return nil }
	p, err := planMerge(zr, src.Path, dst.Path, editor)
	check(t, err)
	if p != nil {
		t.Fatal("cancelled merge")
	}
	editor = func(path string) error { return os.WriteFile(path, nil, 0600) }
	if _, err = planMerge(zr, src.Path, dst.Path, editor); err == nil {
		t.Fatal("empty merge")
	}
	editor = func(path string) error { return os.WriteFile(path, []byte(get(t, path)+"\nnew paragraph"), 0600) }
	p, err = planMerge(zr, src.Path, dst.Path, editor)
	check(t, err)
	put(t, src.Path, "# Source\nconcurrent edit")
	if err = p.apply(zr); err == nil || get(t, dst.Path) != "# Destination\nnew destination" {
		t.Fatal("failed to detect concurrent edit")
	}
	p, err = planMerge(zr, src.Path, dst.Path, editor)
	check(t, err)
	check(t, p.apply(zr))
	if _, err = os.Stat(src.Path); !os.IsNotExist(err) {
		t.Fatal("source still exists")
	}
	for _, part := range []string{"new destination", "concurrent edit", "new paragraph"} {
		if !strings.Contains(get(t, dst.Path), part) {
			t.Fatal(part)
		}
	}
}

func TestMetadataSurvivesRebuild(t *testing.T) {
	zr, c := startup(t)
	ctx := context.Background()
	z := createZet(t, zr, "New note")
	if !strings.Contains(z.Content, "created: ") || !strings.Contains(z.Content, "modified: ") {
		t.Fatal(z.Content)
	}
	path := filepath.Join(c.FleetRoot, "20240102120000.md")
	raw := "# Older\r\n~~~\r\nmodified: example\r\n~~~\r\ncreated: 2024-01-02 06:00\r\nmodified: 2024-01-03 06:00\r\ntags:\r\n"
	put(t, path, raw)
	check(t, Sync(zr))
	_, err := Save(zr, path)
	check(t, err)
	if get(t, path) != raw {
		t.Fatal("unchanged note modified")
	}
	put(t, path, raw+"another line\r\n")
	_, err = Save(zr, path)
	check(t, err)
	p, err := planRename(zr, path, "Updated")
	check(t, err)
	check(t, p.apply(zr))
	p, err = moveNote(zr, path, "permanent")
	check(t, err)
	content := get(t, p.result.Path)
	if !strings.Contains(content, "modified: example\r\n") || strings.Contains(content, "modified: 2024-01-03") || !strings.Contains(content, "created: 2024-01-02 06:00\r\n") {
		t.Fatal(content)
	}
	wipe(t, zr)
	check(t, Sync(zr))
	got := &model.Zettel{Path: p.result.Path}
	check(t, zr.Get(ctx, got))
	if !got.CreatedAt.T.Equal(time.Date(2024, 1, 2, 6, 0, 0, 0, time.Local)) {
		t.Fatal(got.CreatedAt)
	}
}
