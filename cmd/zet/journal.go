package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/journal"
	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/pkg/fs"
	"github.com/corysell/zet-cmd/pkg/ui"
	"github.com/urfave/cli/v2"
)

func journalCommand(zr repository.ZettelRepository) *cli.Command {
	return &cli.Command{
		Name:        "journal",
		Aliases:     []string{"j", "daily", "d"},
		Usage:       "Open today's journal or append a timestamped thought",
		ArgsUsage:   "[thought...]",
		Description: "Use zet j to open today, or zet j \"a thought\" for a quick entry. Place flags before the text.",
		Flags: []cli.Flag{
			&cli.BoolFlag{Name: "yesterday", Usage: "use yesterday's local date"},
			&cli.StringFlag{Name: "date", Usage: "use YYYY-MM-DD"},
			&cli.BoolFlag{Name: "list", Usage: "list entries newest first"},
			&cli.BoolFlag{Name: "pick", Usage: "choose a journal with fzf"},
			&cli.BoolFlag{Name: "random", Usage: "open a random journal"},
			&cli.BoolFlag{Name: "on-this-day", Usage: "list this date in earlier years"},
			&cli.BoolFlag{Name: "migrate", Usage: "move fleet daily notes into the journal"},
			&cli.BoolFlag{Name: "dry-run", Usage: "preview --migrate without changing notes"},
		},
		Action: func(c *cli.Context) error {
			return runJournal(c, zr, time.Now(), fs.Editor)
		},
	}
}

func runJournal(c *cli.Context, zr repository.ZettelRepository, now time.Time, editor func(string) error) error {
	var mode string
	for _, flag := range []string{"date", "yesterday", "list", "pick", "random", "on-this-day", "migrate"} {
		if (flag == "date" && c.IsSet(flag)) || (flag != "date" && c.Bool(flag)) {
			if mode != "" {
				return fmt.Errorf("choose only one of --%s and --%s", mode, flag)
			}
			mode = flag
		}
	}
	if c.Bool("dry-run") && mode != "migrate" {
		return errors.New("--dry-run requires --migrate")
	}
	text := strings.Join(c.Args().Slice(), " ")
	if c.NArg() > 0 {
		if strings.TrimSpace(text) == "" {
			return errors.New("empty journal entry")
		}
		if mode != "" && mode != "date" && mode != "yesterday" {
			return fmt.Errorf("--%s does not accept journal text", mode)
		}
	}
	if mode == "pick" {
		return openEntry(zr, "journal", editor)
	}
	s, err := journal.New(zr.Config())
	if err != nil {
		return err
	}
	day := now
	switch mode {
	case "migrate":
		if c.Bool("dry-run") {
			return migrateJournal(zr, s, true)
		}
		return s.WithLock(func() error { return migrateJournal(zr, s, false) })
	case "date":
		day, err = time.ParseInLocation(time.DateOnly, c.String("date"), now.Location())
		if err != nil {
			return fmt.Errorf("expected a valid date in YYYY-MM-DD format: %w", err)
		}
	case "yesterday":
		day = now.AddDate(0, 0, -1)
	case "list", "random", "on-this-day":
		entries, err := s.Entries()
		if err != nil {
			return err
		}
		if mode == "on-this-day" {
			var matches []*model.Zettel
			for _, entry := range entries {
				date, _ := journal.Day(filepath.Base(entry.Path))
				if date.Year() < now.Year() && date.Month() == now.Month() && date.Day() == now.Day() {
					matches = append(matches, entry)
				}
			}
			entries = matches
		}
		if len(entries) == 0 || mode == "list" || mode == "on-this-day" {
			ui.PrintZettels("JOURNAL", entries)
			return nil
		}
		entry := entries[rand.IntN(len(entries))]
		day, _ = journal.Day(filepath.Base(entry.Path))
	}
	if err := visitJournal(zr, s, day, now, text, editor, mode == "random"); err != nil {
		return err
	}
	if text != "" {
		ui.PrintSuccess("appended to " + s.Path(day))
	}
	return nil
}

func migrateJournal(zr repository.ZettelRepository, s journal.Store, preview bool) error {
	changes, err := s.Migration()
	if err != nil {
		return err
	}
	if len(changes) == 0 {
		ui.PrintInfo("No fleet daily notes to migrate")
		return nil
	}
	var src, dst []string
	for i := 0; i < len(changes); i += 2 {
		src = append(src, changes[i+1].Path)
		dst = append(dst, changes[i].Path)
		fmt.Printf("%s → %s\n", changes[i+1].Path, changes[i].Path)
	}
	if preview {
		fmt.Printf("Would migrate %d daily notes\n", len(src))
		return nil
	}
	if err := fs.Apply(changes, func() error { return Sync(zr) }); err != nil {
		return err
	}
	const message = "zet: migrate daily notes to journal"
	if s.GitRoot == zr.Config().Root {
		src = append(src, dst...)
	} else if err := fs.GitCommit(s.GitRoot, message, dst...); err != nil {
		return err
	}
	if err := fs.GitCommit(zr.Config().Root, message, src...); err != nil {
		return err
	}
	ui.PrintSuccess(fmt.Sprintf("migrated %d daily notes", len(dst)))
	return nil
}

func searchScope(ctx context.Context, zr repository.ZettelRepository, query, tag, scope string) ([]*model.Zettel, error) {
	if scope != "journal" && scope != "all" {
		return zr.Filter(ctx, query, tag, scope)
	}
	s, err := journal.New(zr.Config())
	if err != nil {
		return nil, err
	}
	entries, err := s.Search(ctx, query, tag)
	if err != nil || scope == "journal" {
		return entries, err
	}
	notes, err := zr.Filter(ctx, query, tag, "")
	if err != nil {
		return nil, err
	}
	return append(notes, entries...), nil
}

func journalReminder(cfg *config.Config, db *sql.DB, now time.Time) {
	enabled, _ := strconv.ParseBool(os.Getenv("ZET_JOURNAL_REMINDER"))
	if !enabled {
		return
	}
	s, err := journal.New(cfg)
	if err != nil || s.Written(now) {
		return
	}
	res, err := db.Exec(`insert into journal_reminder(id,day) values(1,?)
 on conflict(id) do update set day=excluded.day where day<>excluded.day`, now.Format(time.DateOnly))
	if err != nil {
		return
	}
	if n, _ := res.RowsAffected(); n == 1 {
		fmt.Fprintln(os.Stderr, `A moment to write?  zet j "a thought"`)
	}
}

// Resolve outgoing links only when a journal path is supplied explicitly.
// Ordinary backlinks never reveal a journal entry.
func journalLinks(zr repository.ZettelRepository, path string) ([]*model.Zettel, error) {
	s, err := journal.New(zr.Config())
	if err != nil {
		return nil, err
	}
	z, err := s.Read(path)
	if err != nil {
		return nil, err
	}
	var links []*model.Zettel
	for _, ref := range z.Links {
		if err := zr.Get(context.Background(), ref); errors.Is(err, repository.ErrZettelNotFound) {
			continue
		} else if err != nil {
			return nil, err
		}
		links = append(links, ref)
	}
	return links, nil
}
