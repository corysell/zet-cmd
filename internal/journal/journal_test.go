package journal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/corysell/zet-cmd/internal/config"
)

func newStore(t *testing.T) Store {
	t.Helper()
	s, err := New(config.NewWithPath(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestLocalDaysAndAppends(t *testing.T) {
	s := newStore(t)
	now := time.Date(2026, 12, 13, 23, 58, 0, 0, time.FixedZone("CST", -6*3600))
	if s.Written(now) {
		t.Fatal("unexpected entry")
	}
	if err := s.WithLock(func() error {
		if err := s.WithLock(func() error { return nil }); err == nil {
			t.Fatal("lock was ignored")
		}
		if _, err := s.Visit(now, now, "first #private", nil); err != nil {
			return err
		}
		_, err := s.Visit(now, now.Add(time.Minute), "second [[coffee|mug]]", nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(s.Root, "20261213-sunday.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	want := "# Sunday, December 13, 2026\n\n## 23:58\n\nfirst #private\n\n## 23:59\n\nsecond [[coffee|mug]]\n\n<!-- zet-id: journal-20261213 -->\n"
	if string(data) != want {
		t.Fatalf("%q", data)
	}
	if !s.Written(now) {
		t.Fatal("missing entry")
	}
	tomorrow := now.Add(2 * time.Minute)
	visit := func(editor func(string) error) bool {
		t.Helper()
		var written bool
		if err := s.WithLock(func() (err error) {
			written, err = s.Visit(tomorrow, tomorrow, "", editor)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return written
	}
	// Opening a new day and writing nothing must not leave an empty entry.
	if visit(func(name string) error {
		if name != s.Path(tomorrow) {
			t.Fatal(name)
		}
		return nil
	}) {
		t.Fatal("empty day reported as written")
	}
	if _, err := os.Stat(s.Path(tomorrow)); !os.IsNotExist(err) {
		t.Fatal("empty day kept on disk")
	}
	if !visit(func(name string) error {
		data, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		return os.WriteFile(name, append(data, "words\n"...), 0600)
	}) || !s.Written(tomorrow) {
		t.Fatal("entry lost")
	}
	entries, err := s.Entries()
	if err != nil || len(entries) != 2 || entries[0].ID != "journal-20261214" || len(entries[1].Links) != 1 {
		t.Fatal(entries, err)
	}
}

func TestSearch(t *testing.T) {
	s := newStore(t)
	d := time.Date(2024, 2, 29, 12, 45, 0, 0, time.UTC)
	if err := s.WithLock(func() error {
		if _, err := s.Visit(d, d, "Routing #Home", nil); err != nil {
			return err
		}
		_, err := s.Visit(d.AddDate(0, 0, 1), d, "book-club #books", nil)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		q, tag string
		n      int
	}{
		{"route", "#home", 1}, {"route", "books", 0}, {"book-club", "", 1}, {"", "BOOKS", 1}, {"", "", 2}, {"absent", "", 0},
	} {
		entries, err := s.Search(context.Background(), tc.q, tc.tag)
		if err != nil || len(entries) != tc.n {
			t.Errorf("%+v got %d err %v", tc, len(entries), err)
		}
	}
}

func TestStoreBoundary(t *testing.T) {
	cfg := config.NewWithPath(t.TempDir())
	cfg.JournalRoot = cfg.FleetRoot
	if _, err := New(cfg); err == nil {
		t.Fatal("accepted fleet as journal")
	}
	cfg.JournalRoot = t.TempDir()
	s, err := New(cfg)
	if err != nil || s.GitRoot != cfg.JournalRoot {
		t.Fatal(s, err)
	}
	d := time.Now()
	if err := os.WriteFile(s.Path(d), []byte("# A\n<!-- zet-id: wrong -->"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Visit(d, d, "do not write", nil); err == nil {
		t.Fatal("accepted conflicting ID")
	}
	before := "# My journal\r\nold words\r\n"
	if err := os.WriteFile(s.Path(d), []byte(before), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Visit(d, d, "more", nil); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(s.Path(d))
	if err != nil || !strings.HasPrefix(string(data), before+"\r\n## ") || !strings.Contains(string(data), ID(d)) {
		t.Fatal(string(data), err)
	}
	failed := errors.New("editor failed")
	if err := s.WithLock(func() error {
		_, err := s.Visit(d, d, "", func(string) error { return failed })
		return err
	}); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if err := s.WithLock(func() error { return nil }); err != nil {
		t.Fatal(err)
	}
}
