package main

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/journal"
	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/pkg/fs"
	"github.com/corysell/zet-cmd/pkg/ui"
)

func editNote(zr repository.ZettelRepository, path, message string, editor func(string) error) error {
	if !(&model.Zettel{Path: path}).IsValid(zr.Config()) {
		return fmt.Errorf("invalid note path %s, run zet sync", path)
	}
	if err := editor(path); err != nil {
		return err
	}
	z, err := Save(zr, path)
	if err != nil {
		return fmt.Errorf("index %s: %w", path, err)
	}
	return fs.GitCommit(zr.Config().Root, message, z.Path)
}

// open, pick, search without arguments and journal --pick share selection and
// dispatch. Never pass a journal file to the ordinary save/index path.
func openEntry(zr repository.ZettelRepository, arg string, editor func(string) error) error {
	switch arg {
	case "j":
		arg = "journal"
	case "perm":
		arg = "permanent"
	}
	switch arg {
	case "", "fleet", "permanent", "journal", "all":
		prompt := "Open> "
		if arg != "" {
			prompt = "Open " + arg + "> "
		}
		selected, err := pickFiltered(zr, prompt, arg)
		if err != nil || selected == nil {
			return err
		}
		arg = selected.Path
	}
	path, err := notePath(zr, arg)
	if err != nil {
		return err
	}
	if filepath.Dir(path) == zr.Config().JournalRoot {
		s, err := journal.New(zr.Config())
		if err != nil {
			return err
		}
		day, ok := journal.Day(filepath.Base(path))
		if !ok {
			return fmt.Errorf("invalid journal path: %s", path)
		}
		return visitJournal(zr, s, day, time.Now(), "", editor, true)
	}
	return editNote(zr, path, "zet: edit "+path, editor)
}

func visitJournal(zr repository.ZettelRepository, s journal.Store, day, now time.Time, text string, editor func(string) error, existingOnly bool) error {
	path := s.Path(day)
	written := false
	err := s.WithLock(func() (err error) {
		if existingOnly {
			if _, err := s.Read(path); err != nil {
				return err
			}
		}
		written, err = s.Visit(day, now, text, editor)
		return err
	})
	if err != nil {
		return err
	}
	if !written {
		ui.PrintInfo("nothing written, no entry created")
		return nil
	}
	if err := zr.RecordJournalVisit(context.Background(), journal.FileKey(path)); err != nil {
		ui.PrintError(fmt.Sprintf("journal saved, could not record visit: %v", err))
	}
	return nil
}

// Put the useful text before the long filesystem path. fzf searches the
// first two fields and uses the third only for preview and selection.
func pickerRow(z *model.Zettel) string {
	title := z.Title
	content := z.Content
	if z.Type == "journal" {
		day, _ := journal.Day(filepath.Base(z.Path))
		title = day.Format("2006-01-02  Monday")
		first, body, _ := strings.Cut(model.WithoutID(content), "\n")
		if strings.TrimSpace(first) == "# "+day.Format("Monday, January 2, 2006") {
			content = body
		} else {
			content = first + " " + body
		}
		content += " " + day.Format("January 20060102")
	}
	return fmt.Sprintf("%s [%s]\t%s\t%s\n", strings.Join(strings.Fields(title), " "), z.Type, strings.Join(strings.Fields(content), " "), z.Path)
}
