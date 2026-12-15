package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/corysell/zet-cmd/internal/model"
)

func TestIdentityAndRedirects(t *testing.T) {
	zr, c := startup(t)
	ctx := context.Background()
	src := createZet(t, zr, "Some Source")
	dst := createZet(t, zr, "Target")
	ref := filepath.Join(c.FleetRoot, "legacy note.md")
	raw := "# Links\r\n[[Some Source|read this]] and [[some-source]]\r\n"
	put(t, ref, raw)
	check(t, Sync(zr))
	if get(t, ref) != raw {
		t.Fatal("ordinary sync modified legacy note")
	}
	check(t, assignIDs(zr))
	check(t, assignIDs(zr))
	original := get(t, ref)
	if strings.Count(original, "<!-- zet-id:") != 1 {
		t.Fatal(original)
	}
	p, err := moveNote(zr, src.Path, "permanent")
	check(t, err)
	p, err = planRename(zr, p.result.Path, "Updated")
	check(t, err)
	if len(p.paths()) != 3 || get(t, ref) != original {
		t.Fatal("preview modified disk or missed a path")
	}
	check(t, p.apply(zr))
	if !strings.Contains(get(t, ref), "[[updated|read this]] and [[updated]]\r\n") {
		t.Fatal(get(t, ref))
	}
	check(t, zr.Reset(ctx))
	check(t, Sync(zr))
	got, err := Links(zr, ref)
	check(t, err)
	if len(got) != 1 || got[0].ID != src.ID {
		t.Fatal("lost ID after rebuild")
	}
	p, err = planMerge(zr, p.result.Path, dst.Path, func(path string) error {
		put(t, path, get(t, path)+"\n#Merged")
		return nil
	})
	check(t, err)
	check(t, p.apply(zr))
	if strings.Count(get(t, dst.Path), "<!-- zet-id:") != 1 || !strings.Contains(get(t, ref), "[[target|read this]]") {
		t.Fatal(get(t, ref), get(t, dst.Path))
	}
	got, err = Backlinks(zr, dst.Path)
	check(t, err)
	if len(got) != 1 || got[0].Path != ref {
		t.Fatal(got)
	}
	moved := filepath.Join(c.FleetRoot, "moved.md")
	check(t, os.Rename(dst.Path, moved))
	check(t, Sync(zr))
	got, err = Links(zr, ref)
	check(t, err)
	if len(got) != 1 || got[0].ID != dst.ID || got[0].Path != moved {
		t.Fatal(got)
	}
	put(t, dst.Path, get(t, moved))
	if err = Sync(zr); err == nil {
		t.Fatal("duplicate embedded ID accepted")
	}
	got, err = Links(zr, ref)
	check(t, err)
	if len(got) != 1 || got[0].Path != moved {
		t.Fatal("failed sync modified index")
	}
}

func TestTagIndex(t *testing.T) {
	zr, _ := startup(t)
	ctx := context.Background()
	a := createZet(t, zr, "Network")
	b := createZet(t, zr, "Other")
	put(t, a.Path, get(t, a.Path)+"routing #Net #NET #todo")
	put(t, b.Path, get(t, b.Path)+"routing #net #todos")
	check(t, Sync(zr))
	p, err := moveNote(zr, a.Path, "permanent")
	check(t, err)
	tags, err := zr.Tags(ctx)
	check(t, err)
	if len(tags) != 3 || tags[0].Name != "net" || tags[0].Count != 2 {
		t.Fatal(tags)
	}
	got, err := zr.Filter(ctx, "route", "#NET", "permanent")
	check(t, err)
	if len(got) != 1 || got[0].ID != a.ID {
		t.Fatal(got)
	}
	got, err = Todo(zr)
	check(t, err)
	if len(got) != 1 || got[0].ID != a.ID {
		t.Fatal(got)
	}
	put(t, p.result.Path, model.WithID("# Network\nchanged", a.ID))
	_, err = Save(zr, p.result.Path)
	check(t, err)
	got, err = Todo(zr)
	check(t, err)
	if len(got) != 0 {
		t.Fatal("stale tag")
	}
}

func TestUnresolvedAndAmbiguousLinks(t *testing.T) {
	zr, c := startup(t)
	ref := filepath.Join(c.FleetRoot, "ref.md")
	put(t, ref, "# Ref\n[[topic]]")
	_, err := Save(zr, ref)
	check(t, err)
	a := createZet(t, zr, "Topic")
	links, err := Links(zr, ref)
	check(t, err)
	if len(links) != 1 || links[0].ID != a.ID {
		t.Fatal("new target did not resolve")
	}
	b := createZet(t, zr, "Topic")
	links, err = Links(zr, ref)
	check(t, err)
	if len(links) != 0 {
		t.Fatal("ambiguous target resolved")
	}
	if _, err = planRename(zr, b.Path, "Other"); err == nil {
		t.Fatal("redirected ambiguous backlink")
	}
	put(t, b.Path, strings.Replace(get(t, b.Path), "# Topic", "# Other", 1))
	_, err = Save(zr, b.Path)
	check(t, err)
	links, err = Links(zr, ref)
	check(t, err)
	if len(links) != 1 || links[0].ID != a.ID {
		t.Fatal("link did not resolve after correction")
	}
}
