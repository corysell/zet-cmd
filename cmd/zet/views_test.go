package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/corysell/zet-cmd/internal/journal"
	"github.com/corysell/zet-cmd/internal/model"
	"github.com/urfave/cli/v2"
)

func TestJournalViews(t *testing.T) {
	zr, cfg := startup(t)
	ctx := context.Background()
	note := createZet(t, zr, "Coffee")
	other := createZet(t, zr, "Kitchen")
	put(t, other.Path, other.Content+"[[coffee]] #morning")
	_, err := Save(zr, other.Path)
	check(t, err)
	s, err := journal.New(cfg)
	check(t, err)
	day := time.Date(2026, 4, 8, 7, 30, 0, 0, time.Local)
	check(t, visitJournal(zr, s, day, day, "[[coffee|morning cup]] #morning #MORNING #personal", nil, false))
	check(t, visitJournal(zr, s, day.AddDate(0, 0, -1), day, "yesterday", nil, false))
	for _, tc := range []struct {
		scope                   string
		links, visits, tagCount int
	}{
		{"", 1, 2, 1}, {"journal", 1, 2, 1}, {"all", 2, 4, 2},
	} {
		notes, err := scopedBacklinks(ctx, zr, note.Path, tc.scope)
		check(t, err)
		if len(notes) != tc.links {
			t.Fatalf("backlinks %s: %v", tc.scope, notes)
		}
		if tc.scope == "journal" && notes[0].Path != s.Path(day) {
			t.Fatal("unexpected journal source")
		}
		history, err := recent(ctx, zr, tc.scope, 50)
		check(t, err)
		if len(history) != tc.visits || history[0].VisitedAt.T.IsZero() {
			t.Fatalf("history %s: %v", tc.scope, history)
		}
		counts, err := tagCounts(ctx, zr, tc.scope)
		check(t, err)
		if counts[0].Name != "morning" || counts[0].Count != tc.tagCount {
			t.Fatalf("counts %s: %v", tc.scope, counts)
		}
		if tc.scope == "" && len(counts) != 1 {
			t.Fatal("journal tag leaked")
		}
	}
	// Historical prose must not be rewritten to hide a broken reference.
	original := get(t, s.Path(day))
	p, err := planRename(zr, note.Path, "Espresso")
	check(t, err)
	check(t, p.apply(zr))
	check(t, Sync(zr))
	if get(t, s.Path(day)) != original {
		t.Fatal("rename or sync modified journal")
	}
	issues, err := brokenIn(ctx, zr, "journal")
	check(t, err)
	if len(issues) != 1 || !strings.Contains(issues[0].Title, "[[coffee]] missing") {
		t.Fatal(issues)
	}
	issues, err = brokenIn(ctx, zr, "")
	check(t, err)
	if len(issues) != 0 {
		t.Fatal("journal leaked into default broken links")
	}
	// Even identical dates in a new root must not inherit visits from this root.
	cfg.JournalRoot = t.TempDir()
	put(t, filepath.Join(cfg.JournalRoot, filepath.Base(s.Path(day))), original)
	history, err := recent(ctx, zr, "journal", 50)
	check(t, err)
	if len(history) != 0 {
		t.Fatal("visits crossed journal roots")
	}
}

func TestOpenJournalByPath(t *testing.T) {
	zr, cfg := startup(t)
	cfg.JournalRoot = t.TempDir()
	path := filepath.Join(cfg.JournalRoot, "20260408-wednesday.md")
	original := "# A special day\r\nOriginal, no ID.\r\n"
	put(t, path, original)
	editor := func(file string) error {
		if file != path {
			t.Fatalf("unexpected path %s", file)
		}
		return nil
	}
	check(t, openEntry(zr, path, editor))
	if get(t, path) != original {
		t.Fatal("opening silently updated Markdown")
	}
	check(t, openEntry(zr, path, func(file string) error { put(t, file, original+"More text\r\n"); return nil }))
	if !strings.Contains(get(t, path), "journal-20260408") {
		t.Fatal("missing ID after deliberate edit")
	}
	history, err := recent(context.Background(), zr, "journal", 50)
	check(t, err)
	if len(history) != 1 || history[0].Path != path {
		t.Fatal(history)
	}
	history, err = History(zr)
	check(t, err)
	if len(history) > 0 {
		t.Fatal("journal in default history")
	}
	notes, err := zr.ListAll(context.Background())
	check(t, err)
	if len(notes) != 0 {
		t.Fatal("journal in note index")
	}
	for _, name := range []string{"unknown.md", "20260408-friday.md", "20260409-thursday.md"} {
		missing := filepath.Join(cfg.JournalRoot, name)
		if err := openEntry(zr, missing, editor); err == nil {
			t.Fatal("unexpected successful open")
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Fatal("open created a file")
		}
	}
	check(t, os.Remove(path))
	history, err = recent(context.Background(), zr, "journal", 1)
	check(t, err)
	if len(history) != 0 {
		t.Fatal("deleted entry in history")
	}
}

func TestJournalPicker(t *testing.T) {
	if _, err := exec.LookPath("fzf"); err != nil {
		t.Skip("requires fzf")
	}
	zr, cfg := startup(t)
	a := createZet(t, zr, "Regular note")
	check(t, os.MkdirAll(cfg.JournalRoot, 0700))
	path := filepath.Join(cfg.JournalRoot, "20260408-wednesday.md")
	put(t, path, model.WithID("# Wednesday, April 8, 2026\n\n## 08:30\n\ncranberry\tmilkshake #fruit", "journal-20260408"))
	for _, tc := range []struct{ scope, filter, want string }{
		{"journal", "2026-04-08", path}, {"j", "crnbrymlkshk", path}, {"all", "#fruit", path}, {"journal", "April", path},
		{"all", "Regular", a.Path}, {"fleet", "Regular", a.Path}, {"", "crnbrymlkshk", ""}, {"journal", "Regular", ""},
	} {
		t.Setenv("FZF_DEFAULT_OPTS", "--filter="+tc.filter)
		var opened string
		check(t, openEntry(zr, tc.scope, func(file string) error { opened = file; return nil }))
		if opened != tc.want {
			t.Errorf("%+v got %q", tc, opened)
		}
	}
}

func TestViewFlags(t *testing.T) {
	zr, _ := startup(t)
	for _, cmd := range []*cli.Command{tagsCommand(zr), historyCommand(zr), lastCommand(zr), linksCommand(zr), backlinksCommand(zr), brokenLinksCommand(zr)} {
		app := cli.App{Name: "zet", Commands: []*cli.Command{cmd}}
		if err := app.Run([]string{"zet", cmd.Name, "--journal", "--all"}); err == nil {
			t.Errorf("%s accepted conflicting scopes", cmd.Name)
		}
	}
}
