// Package journal stores one Markdown document per local calendar date.
// Journal files never enter the ordinary note repository.
package journal

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/pkg/fs"
)

type Store struct {
	Root, GitRoot, Fleet string
}

func New(cfg *config.Config) (Store, error) {
	s := Store{Root: cfg.JournalRoot, GitRoot: cfg.JournalRoot, Fleet: cfg.FleetRoot}
	// A configured journal gets its own Git boundary. Only the default folder
	// participates in the notes repository, unless it has a repository itself.
	if s.Root == filepath.Join(cfg.Root, "journal") && !fs.Exists(filepath.Join(s.Root, ".git")) {
		s.GitRoot = cfg.Root
	}
	info, err := os.Stat(s.Root)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if !info.IsDir() {
		return s, fmt.Errorf("journal path is not a directory: %s", s.Root)
	}
	for _, root := range []string{cfg.Root, cfg.FleetRoot, cfg.PermanentRoot} {
		other, err := os.Stat(root)
		if err != nil {
			return s, err
		}
		if os.SameFile(info, other) {
			return s, fmt.Errorf("choose a separate journal folder outside the note lists: %s", s.Root)
		}
	}
	return s, nil
}

func filename(day time.Time) string       { return strings.ToLower(day.Format("20060102-Monday")) + ".md" }
func ID(day time.Time) string             { return "journal-" + day.Format("20060102") }
func (s Store) Path(day time.Time) string { return filepath.Join(s.Root, filename(day)) }
func (s Store) legacy(day time.Time) string {
	return filepath.Join(s.Fleet, strings.TrimSuffix(filename(day), ".md")+"-daily.md")
}

// Day recognizes a canonical journal filename and validates the weekday.
func Day(name string) (time.Time, bool) {
	if len(name) < 9 {
		return time.Time{}, false
	}
	d, err := time.Parse("20060102", name[:8])
	return d, err == nil && filename(d) == name
}

// Serialize editor sessions, appends and migrations so that another zet
// process cannot replace a newer entry with an older copy. The system releases
// the lock if zet is killed, for example by closing its terminal.
func (s Store) WithLock(fn func() error) error {
	if err := os.MkdirAll(s.Root, 0700); err != nil {
		return err
	}
	path := filepath.Join(s.Root, ".zet-journal.lock")
	unlock, err := fs.Lock(path)
	if errors.Is(err, fs.ErrLocked) {
		return errors.New("journal busy: it is open in another zet session, close that editor first")
	}
	if err != nil {
		return err
	}
	defer unlock()
	return fn()
}

func read(path string, day time.Time) (*model.Zettel, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected regular journal file: %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	z := &model.Zettel{Path: path, ID: ID(day), Type: "journal"}
	z.UpdatedAt.T = info.ModTime()
	if err := z.Parse(string(data)); err != nil {
		return nil, err
	}
	if z.ID != ID(day) {
		return nil, fmt.Errorf("expected ID %s in %s", ID(day), path)
	}
	return z, nil
}

func (s Store) Read(path string) (*model.Zettel, error) {
	day, ok := Day(filepath.Base(path))
	if !ok || path != s.Path(day) {
		return nil, fmt.Errorf("invalid journal path: %s", path)
	}
	return read(path, day)
}

func FileKey(path string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(path)))
}

// Paths lists known dates without reading unrelated entries for history.
func (s Store) Paths() ([]string, error) {
	paths, err := fs.List(s.Root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	slices.Reverse(paths)
	return slices.DeleteFunc(paths, func(path string) bool { _, ok := Day(filepath.Base(path)); return !ok }), nil
}

func (s Store) Entries() (entries []*model.Zettel, err error) {
	paths, err := s.Paths()
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		z, err := s.Read(path)
		if err != nil {
			return nil, err
		}
		entries = append(entries, z)
	}
	return entries, nil
}

// Visit opens the real file in a blocking editor, or records an entry without
// invoking an editor. Caller holds the journal lock through the Git commit.
// It reports false when the editor left a new day empty: no file is kept.
func (s Store) Visit(day, now time.Time, text string, editor func(string) error) (bool, error) {
	path := s.Path(day)
	if fs.Exists(s.legacy(day)) {
		return false, fmt.Errorf("a fleet daily note exists for %s, preview migration with zet j --migrate --dry-run", day.Format(time.DateOnly))
	}
	z, err := read(path, day)
	var before []byte
	content := "# " + day.Format("Monday, January 2, 2006") + "\n\n"
	if err == nil {
		content = z.Content
		before = []byte(content)
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if text != "" {
		if strings.TrimSpace(text) == "" {
			return false, errors.New("empty journal entry")
		}
		newline := "\n"
		if strings.Contains(content, "\r\n") {
			newline = "\r\n"
		}
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", newline)
		content = strings.TrimRight(model.WithoutID(content), "\r\n") + newline + newline + "## " + now.Format("15:04") + newline + newline + text + newline + newline
	}
	if before == nil || text != "" {
		content = model.WithID(content, ID(day))
		if err := (&model.Zettel{Path: path}).Parse(content); err != nil {
			return false, err
		}
		if err := write(path, before, content); err != nil {
			return false, err
		}
	}
	if text == "" {
		editErr := editor(path)
		if before == nil {
			if data, err := os.ReadFile(path); err == nil && string(data) == content {
				return false, errors.Join(editErr, os.Remove(path))
			}
		}
		if editErr != nil {
			return false, editErr
		}
		saved, err := read(path, day)
		if err != nil {
			return false, err
		}
		// Browsing an existing entry, including a legacy file without an ID,
		// must leave its contents and Git state alone.
		if before != nil && saved.Content == string(before) {
			return true, nil
		}
		if !saved.HasID {
			if err := write(path, []byte(saved.Content), model.WithID(saved.Content, ID(day))); err != nil {
				return false, err
			}
		}
	}
	return true, fs.GitCommit(s.GitRoot, "zet: journal "+day.Format(time.DateOnly), path)
}

func write(path string, before []byte, content string) error {
	return fs.Apply([]fs.Change{{Path: path, Before: before, After: []byte(content)}}, func() error { return nil })
}

// Written reports whether today has text beyond the generated header and ID.
func (s Store) Written(day time.Time) bool {
	if fs.Exists(s.legacy(day)) {
		return true
	}
	data, err := os.ReadFile(s.Path(day))
	if err != nil {
		return !errors.Is(err, os.ErrNotExist)
	}
	_, body, _ := bytes.Cut(data, []byte("\n"))
	return strings.TrimSpace(model.WithoutID(string(body))) != ""
}
