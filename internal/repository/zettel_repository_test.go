package repository

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/test/sqltest"
)

var ctx = context.Background()

func newRepo(t *testing.T) (ZettelRepository, *config.Config) {
	t.Helper()
	cfg := config.NewWithPath(t.TempDir())
	return NewZettelRepository(sqltest.CreateDatabase(t, cfg), cfg), cfg
}

func note(t *testing.T, cfg *config.Config, id, content string) *model.Zettel {
	t.Helper()
	z := &model.Zettel{ID: id, Type: "fleet", Path: filepath.Join(cfg.FleetRoot, id+".md")}
	if err := z.Parse(content); err != nil {
		t.Fatal(err)
	}
	return z
}

func index(t *testing.T, zr ZettelRepository, full bool, notes ...*model.Zettel) {
	t.Helper()
	if err := zr.Index(ctx, notes, full, ""); err != nil {
		t.Fatal(err)
	}
}

func ids(notes []*model.Zettel) map[string]bool {
	m := map[string]bool{}
	for _, z := range notes {
		m[z.ID] = true
	}
	return m
}

func TestGetAndLinks(t *testing.T) {
	zr, cfg := newRepo(t)
	index(t, zr, true,
		note(t, cfg, "1", "# One\n[[two]] [[three]] [[missing]]"),
		note(t, cfg, "2", "# Two\n[[three]]"),
		note(t, cfg, "3", "# Three"))

	for _, key := range []*model.Zettel{{ID: "1"}, {Path: filepath.Join(cfg.FleetRoot, "1.md")}, {Slug: "one"}} {
		if err := zr.Get(ctx, key); err != nil || key.Title != "One" || key.Type != "fleet" || len(key.Links) != 2 {
			t.Fatal(key, err)
		}
	}
	back, err := zr.Backlinks(ctx, &model.Zettel{ID: "3"})
	if got := ids(back); err != nil || len(got) != 2 || !got["1"] || !got["2"] {
		t.Fatal(got, err)
	}
	if err := zr.Get(ctx, &model.Zettel{ID: "4"}); !errors.Is(err, ErrZettelNotFound) {
		t.Fatal(err)
	}
	if err := zr.Get(ctx, &model.Zettel{}); !errors.Is(err, ErrNoZettel) {
		t.Fatal(err)
	}

	// Dropping a note from a full index removes the links to it as well.
	index(t, zr, true, note(t, cfg, "1", "# One\n[[two]] [[three]]"), note(t, cfg, "2", "# Two\n[[three]]"))
	one := &model.Zettel{ID: "1"}
	if err := zr.Get(ctx, one); err != nil || len(one.Links) != 1 || one.Links[0].ID != "2" {
		t.Fatal(one.Links, err)
	}
}

func TestDuplicateTitles(t *testing.T) {
	zr, cfg := newRepo(t)
	index(t, zr, true, note(t, cfg, "1", "# Same"), note(t, cfg, "2", "# Same"))
	if err := zr.Get(ctx, &model.Zettel{Slug: "same"}); !errors.Is(err, ErrAmbiguousSlug) {
		t.Fatal(err)
	}
	all, err := zr.ListAll(ctx)
	if err != nil || len(all) != 2 || all[0].Slug == all[1].Slug {
		t.Fatal(all, err)
	}
}

func TestLists(t *testing.T) {
	zr, cfg := newRepo(t)
	perm := note(t, cfg, "1", "# Permanent #todo")
	perm.Type = "permanent"
	index(t, zr, true, perm, note(t, cfg, "2", "# Fleet"))
	fleet, err := zr.ListFleet(ctx)
	if got := ids(fleet); err != nil || len(got) != 1 || !got["2"] {
		t.Fatal(got, err)
	}
	todo, err := zr.ListTodo(ctx)
	if got := ids(todo); err != nil || len(got) != 1 || !got["1"] {
		t.Fatal(got, err)
	}
	all, err := zr.ListAll(ctx)
	if err != nil || len(all) != 2 {
		t.Fatal(all, err)
	}
}

// Paths, IDs and metadata lines are not something the user wrote about.
func TestSearchIgnoresPathsAndMetadata(t *testing.T) {
	zr, cfg := newRepo(t)
	index(t, zr, true, note(t, cfg, "abc", "# Apples\n\nRouting\n\ncreated: 2026-01-01 10:00\nmodified: 2026-01-01 10:00\ntags: #fruit\n\n<!-- zet-id: abc -->\n"))
	for query, want := range map[string]int{
		"fleet": 0, "md": 0, "abc": 0, "created": 0, "modified": 0, "tags": 0, "zet": 0, "2026": 0,
		"apple": 1, "route": 1, "fruit": 1,
	} {
		if got, err := zr.Filter(ctx, query, "", ""); err != nil || len(got) != want {
			t.Errorf("%s: got %d, want %d (%v)", query, len(got), want, err)
		}
	}
}

func TestUpdatedAt(t *testing.T) {
	zr, cfg := newRepo(t)
	const old = "# Old\n\nmodified: 2024-02-02 10:00\n"
	stamp := time.Date(2024, 2, 2, 10, 0, 0, 0, time.Local)
	now := time.Now().Truncate(time.Millisecond)
	updated := func() time.Time {
		z := &model.Zettel{ID: "1"}
		if err := zr.Get(ctx, z); err != nil {
			t.Fatal(err)
		}
		return z.UpdatedAt.T
	}
	save := func(content string, file time.Time) {
		z := note(t, cfg, "1", content)
		z.UpdatedAt.T = file
		index(t, zr, true, z)
	}
	// A fresh clone gives every file the current time.
	save(old, now)
	if !updated().Equal(stamp) {
		t.Fatal("rebuilt index lost the modified date", updated())
	}
	save(old, now.Add(time.Hour))
	if !updated().Equal(stamp) {
		t.Fatal("unchanged note moved", updated())
	}
	save(old+"edit", now)
	if !updated().Equal(now) {
		t.Fatal("edit not dated", updated())
	}
}
