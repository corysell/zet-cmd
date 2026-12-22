package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/journal"
	"github.com/corysell/zet-cmd/internal/test/sqltest"
	"github.com/urfave/cli/v2"
)

func TestJournalCLI(t *testing.T) {
	zr, cfg := startup(t)
	now := time.Date(2026, 1, 1, 10, 5, 0, 0, time.Local)
	var edits []string
	editor := func(path string) error { edits = append(edits, filepath.Base(path)); return nil }
	run := func(args ...string) error {
		cmd := journalCommand(zr)
		cmd.Action = func(c *cli.Context) error { return runJournal(c, zr, now, editor) }
		app := cli.App{Name: "zet", Commands: []*cli.Command{cmd}}
		return app.Run(append([]string{"zet"}, args...))
	}
	check(t, run("j", "yesterday", "was", "good"))
	check(t, run("journal", "--yesterday", "last evening"))
	check(t, run("d", "--date", "2025-01-01", "last year"))
	check(t, run("daily", "--date", "2024-02-29"))
	check(t, run("j"))
	if strings.Join(edits, ",") != "20240229-thursday.md,20260101-thursday.md" {
		t.Fatal(edits)
	}
	if !strings.Contains(get(t, filepath.Join(cfg.JournalRoot, "20260101-thursday.md")), "yesterday was good") {
		t.Fatal("positional text was parsed as flags")
	}
	check(t, run("j", "--list"))
	check(t, run("j", "--on-this-day"))
	check(t, run("j", "--random"))
	if len(edits) != 3 {
		t.Fatal(edits)
	}
	for _, args := range [][]string{{"--date", "2025-02-29"}, {"--date", "2026-01-01", "--yesterday"}, {"--random", "some text"}, {"--list", "--pick"}, {"--dry-run"}, {" "}} {
		if err := run(append([]string{"j"}, args...)...); err == nil {
			t.Fatalf("accepted %v", args)
		}
	}
}

func TestJournalIsolation(t *testing.T) {
	zr, cfg := startup(t)
	ctx := context.Background()
	a := createZet(t, zr, "Coffee")
	s, err := journal.New(cfg)
	check(t, err)
	now := time.Now()
	check(t, s.WithLock(func() error {
		_, err := s.Visit(now, now, "privateword [[coffee|morning]] #secret #todo", nil)
		return err
	}))
	check(t, Sync(zr))
	for scope, want := range map[string]int{"": 0, "fleet": 0, "permanent": 0, "journal": 1, "all": 1} {
		found, err := searchScope(ctx, zr, "privateword", "secret", scope)
		check(t, err)
		if len(found) != want {
			t.Fatalf("%s leaked or lost an entry", scope)
		}
	}
	all, err := searchScope(ctx, zr, "", "", "all")
	check(t, err)
	if len(all) != 2 {
		t.Fatal(all)
	}
	tags, err := zr.Tags(ctx)
	check(t, err)
	todo, err := Todo(zr)
	check(t, err)
	backlinks, err := Backlinks(zr, a.Path)
	check(t, err)
	if len(tags)+len(todo)+len(backlinks) != 0 {
		t.Fatal("journal leaked into notes")
	}
	history, err := History(zr)
	check(t, err)
	fleet, err := Backlog(zr)
	check(t, err)
	listed, err := zr.ListAll(ctx)
	check(t, err)
	if len(history) != 1 || history[0].ID != a.ID || len(fleet) != 1 || len(listed) != 1 {
		t.Fatal("journal appeared in navigation")
	}
	links, err := Links(zr, s.Path(now))
	check(t, err)
	if len(links) != 1 || links[0].ID != a.ID {
		t.Fatal(links)
	}
	if _, err := Save(zr, s.Path(now)); err == nil {
		t.Fatal("accepted journal in main index")
	}
}

func TestJournalMigration(t *testing.T) {
	zr, cfg := startup(t)
	s, err := journal.New(cfg)
	check(t, err)
	old := filepath.Join(cfg.FleetRoot, "20261213-sunday-daily.md")
	other := filepath.Join(cfg.FleetRoot, "20261212-sunday-daily.md")
	put(t, old, "# 2026-12-13 Sunday Daily\r\nprivateword [[coffee]] #private\r\n<!-- zet-id: old -->\r\n")
	put(t, other, "# Not a valid daily name")
	_, err = Save(zr, old)
	check(t, err)
	now := time.Date(2026, 12, 13, 0, 0, 0, 0, time.Local)
	check(t, migrateJournal(zr, s, true))
	if _, err = os.Stat(s.Path(now)); !os.IsNotExist(err) {
		t.Fatal("preview wrote a file")
	}
	check(t, os.MkdirAll(s.Root, 0700))
	if _, err = s.Visit(now, now, "duplicate", nil); err == nil {
		t.Fatal("created duplicate")
	}
	put(t, s.Path(now), "# Conflict")
	if err = migrateJournal(zr, s, false); err == nil || get(t, s.Path(now)) != "# Conflict" {
		t.Fatal("overwrote existing entry")
	}
	check(t, os.Remove(s.Path(now)))
	check(t, migrateJournal(zr, s, false))
	check(t, migrateJournal(zr, s, false))
	if _, err = os.Stat(old); !os.IsNotExist(err) {
		t.Fatal("source not moved")
	}
	data := get(t, s.Path(now))
	if !strings.Contains(data, "privateword [[coffee]] #private\r\n") || !strings.Contains(data, "journal-20261213") || strings.Count(data, "zet-id:") != 1 {
		t.Fatal(data)
	}
	if get(t, other) != "# Not a valid daily name" {
		t.Fatal(other)
	}
	notes, err := zr.Filter(context.Background(), "privateword", "", "")
	check(t, err)
	history, err := History(zr)
	check(t, err)
	if len(notes)+len(history) != 0 {
		t.Fatal("old journal still visible")
	}
}

func TestReminder(t *testing.T) {
	cfg := config.NewWithPath(t.TempDir())
	db := sqltest.CreateDatabase(t, cfg).DB.DB
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.Local)
	day := func() string {
		var v string
		check(t, db.QueryRow("select coalesce(max(day),'') from journal_reminder").Scan(&v))
		return v
	}
	t.Setenv("ZET_JOURNAL_REMINDER", "false")
	journalReminder(cfg, db, now)
	if day() != "" {
		t.Fatal("reminder enabled by default")
	}
	t.Setenv("ZET_JOURNAL_REMINDER", "true")
	journalReminder(cfg, db, now)
	journalReminder(cfg, db, now)
	if day() != "2026-01-02" {
		t.Fatal(day())
	}
	s, err := journal.New(cfg)
	check(t, err)
	tomorrow := now.AddDate(0, 0, 1)
	check(t, s.WithLock(func() error { _, err := s.Visit(tomorrow, tomorrow, "already written", nil); return err }))
	journalReminder(cfg, db, tomorrow)
	if day() != "2026-01-02" {
		t.Fatal("prompted after writing")
	}
}
