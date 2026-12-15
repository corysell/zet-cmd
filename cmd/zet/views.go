package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/corysell/zet-cmd/internal/journal"
	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/pkg/fs"
	"github.com/corysell/zet-cmd/pkg/ui"
	"github.com/urfave/cli/v2"
)

func scopeFlags() []cli.Flag {
	return []cli.Flag{
		&cli.BoolFlag{Name: "journal", Usage: "show only journal entries"},
		&cli.BoolFlag{Name: "all", Usage: "include journal entries with ordinary notes"},
	}
}

func viewScope(c *cli.Context) (string, error) {
	if c.Bool("journal") && c.Bool("all") {
		return "", errors.New("choose --journal or --all")
	}
	if c.Bool("journal") {
		return "journal", nil
	}
	if c.Bool("all") {
		return "all", nil
	}
	return "", nil
}

func tagCounts(ctx context.Context, zr repository.ZettelRepository, scope string) ([]repository.TagCount, error) {
	if scope == "" {
		return zr.Tags(ctx)
	}
	entries, err := searchScope(ctx, zr, "", "", "journal")
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	if scope == "all" {
		tags, err := zr.Tags(ctx)
		if err != nil {
			return nil, err
		}
		for _, t := range tags {
			counts[t.Name] = t.Count
		}
	}
	for _, z := range entries {
		for _, tag := range z.Tags {
			counts[tag]++
		}
	}
	result := make([]repository.TagCount, 0, len(counts))
	for name, n := range counts {
		result = append(result, repository.TagCount{Name: name, Count: n})
	}
	slices.SortFunc(result, func(a, b repository.TagCount) int {
		if a.Count != b.Count {
			return b.Count - a.Count
		}
		return strings.Compare(a.Name, b.Name)
	})
	return result, nil
}

func tagsCommand(zr repository.ZettelRepository) *cli.Command {
	return &cli.Command{
		Name:      "tags",
		Usage:     "List tag counts or show notes with a tag",
		ArgsUsage: "[tag]",
		Flags:     scopeFlags(),
		Action: func(c *cli.Context) error {
			scope, err := viewScope(c)
			if err != nil {
				return err
			}
			if c.NArg() > 0 {
				tag := strings.TrimPrefix(c.Args().First(), "#")
				if tag == "" {
					return errors.New("expected a tag name")
				}
				notes, err := searchScope(c.Context, zr, "", tag, scope)
				if err != nil {
					return err
				}
				ui.PrintZettels("#"+tag, notes)
				return nil
			}
			tags, err := tagCounts(c.Context, zr, scope)
			if err != nil {
				return err
			}
			for _, tag := range tags {
				fmt.Printf("#%s\t%d\n", tag.Name, tag.Count)
			}
			return nil
		},
	}
}

func recent(ctx context.Context, zr repository.ZettelRepository, scope string, limit int) ([]*model.Zettel, error) {
	if scope == "" {
		notes, err := History(zr)
		return notes[:min(limit, len(notes))], err
	}
	s, err := journal.New(zr.Config())
	if err != nil {
		return nil, err
	}
	paths, err := s.Paths()
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]string, len(paths))
	for _, path := range paths {
		byKey[journal.FileKey(path)] = path
	}
	visits, err := zr.RecentVisits(ctx, scope == "all")
	if err != nil {
		return nil, err
	}
	var notes []*model.Zettel
	for _, v := range visits {
		var z *model.Zettel
		if v.Journal {
			path, ok := byKey[v.ID]
			if !ok {
				continue
			}
			z, err = s.Read(path)
		} else {
			z = &model.Zettel{ID: v.ID}
			err = zr.Get(ctx, z)
		}
		if err != nil {
			return nil, err
		}
		z.VisitedAt = v.VisitedAt
		notes = append(notes, z)
		if len(notes) == limit {
			break
		}
	}
	return notes, nil
}

func historyCommand(zr repository.ZettelRepository) *cli.Command {
	return &cli.Command{
		Name:    "history",
		Aliases: []string{"h"},
		Usage:   "List the 50 most recently opened notes",
		Flags:   scopeFlags(),
		Action: func(c *cli.Context) error {
			scope, err := viewScope(c)
			if err != nil {
				return err
			}
			notes, err := recent(c.Context, zr, scope, 50)
			if err != nil {
				return err
			}
			ui.PrintZettels("HISTORY", notes)
			return nil
		},
	}
}

func lastCommand(zr repository.ZettelRepository) *cli.Command {
	return &cli.Command{
		Name:    "last",
		Aliases: []string{"l"},
		Usage:   "Open the most recently visited note",
		Flags:   scopeFlags(),
		Action: func(c *cli.Context) error {
			scope, err := viewScope(c)
			if err != nil {
				return err
			}
			notes, err := recent(c.Context, zr, scope, 1)
			if err != nil {
				return err
			}
			if len(notes) == 0 {
				ui.PrintInfo("No visits yet")
				return nil
			}
			ui.PrintInfo(fmt.Sprintf("%s  %s", notes[0].Title, notes[0].Path))
			return openEntry(zr, notes[0].Path, fs.Editor)
		},
	}
}

func linksCommand(zr repository.ZettelRepository) *cli.Command {
	return &cli.Command{
		Name:      "links",
		Aliases:   []string{"ln"},
		Usage:     "Show outgoing wikilinks from a note or journal entry",
		ArgsUsage: "[path]",
		Flags:     scopeFlags(),
		Action: func(c *cli.Context) error {
			scope, err := viewScope(c)
			if err != nil {
				return err
			}
			path := c.Args().First()
			if path == "" {
				z, err := pickFiltered(zr, "Links from> ", scope)
				if err != nil || z == nil {
					return err
				}
				path = z.Path
			}
			path, err = filepath.Abs(path)
			if err != nil {
				return err
			}
			if scope == "journal" && filepath.Dir(path) != zr.Config().JournalRoot {
				return errors.New("expected a journal path")
			}
			notes, err := Links(zr, path)
			if err != nil {
				return err
			}
			ui.PrintZettels("LINKS", notes)
			return nil
		},
	}
}

// The scope selects the sources of backlinks. The target is always an
// ordinary note. A duplicate slug cannot be attributed to either note.
func scopedBacklinks(ctx context.Context, zr repository.ZettelRepository, path, scope string) ([]*model.Zettel, error) {
	if scope == "" {
		return Backlinks(zr, path)
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	target := &model.Zettel{Path: path}
	if err = zr.Get(ctx, target); err != nil {
		return nil, err
	}
	if err = zr.Get(ctx, &model.Zettel{Slug: target.LinkSlug}); err != nil {
		return nil, err
	}
	var notes []*model.Zettel
	if scope == "all" {
		notes, err = Backlinks(zr, path)
		if err != nil {
			return nil, err
		}
	}
	entries, err := searchScope(ctx, zr, "", "", "journal")
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		for _, link := range entry.Links {
			if link.Slug == target.LinkSlug {
				notes = append(notes, entry)
				break
			}
		}
	}
	return notes, nil
}

func backlinksCommand(zr repository.ZettelRepository) *cli.Command {
	return &cli.Command{
		Name:      "backlinks",
		Aliases:   []string{"blk"},
		Usage:     "Show notes or journal entries linking to a note",
		ArgsUsage: "[note path]",
		Flags:     scopeFlags(),
		Action: func(c *cli.Context) error {
			scope, err := viewScope(c)
			if err != nil {
				return err
			}
			path := c.Args().First()
			if path == "" {
				z, err := Pick(zr, "Backlinks to> ")
				if err != nil || z == nil {
					return err
				}
				path = z.Path
			}
			notes, err := scopedBacklinks(c.Context, zr, path, scope)
			if err != nil {
				return err
			}
			ui.PrintZettels("BACKLINKS", notes)
			return nil
		},
	}
}

func brokenLinksCommand(zr repository.ZettelRepository) *cli.Command {
	return &cli.Command{
		Name:  "brokenlinks",
		Usage: "Find missing or ambiguous wikilink targets",
		Flags: scopeFlags(),
		Action: func(c *cli.Context) error {
			scope, err := viewScope(c)
			if err != nil {
				return err
			}
			notes, err := brokenIn(c.Context, zr, scope)
			if err != nil {
				return err
			}
			ui.PrintZettels("BROKEN LINKS", notes)
			return nil
		},
	}
}
