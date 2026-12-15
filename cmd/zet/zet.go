package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/internal/todo"
	"github.com/corysell/zet-cmd/pkg/fs"
)

// Search performs a full-text search across all notes.
func Search(zr repository.ZettelRepository, query string) ([]*model.Zettel, error) {
	return zr.Search(context.Background(), query)
}

// History returns the 50 most recently opened notes.
func History(zr repository.ZettelRepository) ([]*model.Zettel, error) {
	return zr.History(context.Background())
}

// Backlog returns all fleet (unprocessed) notes.
func Backlog(zr repository.ZettelRepository) ([]*model.Zettel, error) {
	return zr.ListFleet(context.Background())
}

// Todo returns all notes containing the #todo tag.
func Todo(zr repository.ZettelRepository) ([]*model.Zettel, error) {
	return zr.ListTodo(context.Background())
}

const todoTemplate = "Todo:\n\t[ ] \n\nArchive:\n"

// TodoOpen launches the interactive TUI for $ZET_PATH/todo.md, creating
// it from a minimal template if it does not yet exist. Commits to git on exit.
func TodoOpen(cfg *config.Config) error {
	if !fs.Exists(cfg.TodoFile) {
		if err := fs.WriteNew(cfg.TodoFile, []byte(todoTemplate)); err != nil {
			return err
		}
	}
	f, err := todo.Parse(cfg.TodoFile)
	if err != nil {
		return err
	}
	if err := todo.Run(f, cfg.TodoFile); err != nil {
		return err
	}
	return fs.GitCommit(cfg.Root, "zet: todo", cfg.TodoFile)
}

// Links returns all notes that the given note links to via [[wikilinks]].
func Links(zr repository.ZettelRepository, path string) ([]*model.Zettel, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if filepath.Dir(path) == zr.Config().JournalRoot {
		return journalLinks(zr, path)
	}
	zet := &model.Zettel{Path: path}
	if err := zr.Get(context.Background(), zet); err != nil {
		return nil, err
	}
	return zet.Links, nil
}

// Backlinks returns all notes that link to the given note.
func Backlinks(zr repository.ZettelRepository, path string) ([]*model.Zettel, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	zet := &model.Zettel{Path: path}
	return zr.Backlinks(context.Background(), zet)
}

// BrokenLinks checks ordinary notes only.
func BrokenLinks(zr repository.ZettelRepository) ([]*model.Zettel, error) {
	return brokenIn(context.Background(), zr, "")
}

// brokenIn compares live references with the indexed note slugs. Only the
// unresolved targets are returned for each file. No source file is changed.
func brokenIn(ctx context.Context, zr repository.ZettelRepository, scope string) ([]*model.Zettel, error) {
	notes, err := zr.ListAll(ctx)
	if err != nil {
		return nil, err
	}
	targets := map[string]int{}
	for _, z := range notes {
		targets[z.LinkSlug]++
	}
	var sources []*model.Zettel
	if scope != "journal" {
		for _, z := range notes {
			if err := z.Read(zr.Config()); err != nil {
				return nil, err
			}
			sources = append(sources, z)
		}
	}
	if scope != "" {
		entries, err := searchScope(ctx, zr, "", "", "journal")
		if err != nil {
			return nil, err
		}
		sources = append(sources, entries...)
	}
	var broken []*model.Zettel
	for _, z := range sources {
		var issues []string
		for _, link := range z.Links {
			switch targets[link.Slug] {
			case 0:
				issues = append(issues, "[["+link.Slug+"]] missing")
			case 1:
				continue
			default:
				issues = append(issues, "[["+link.Slug+"]] ambiguous")
			}
		}
		if len(issues) > 0 {
			result := *z
			result.Title += "  " + strings.Join(issues, ", ")
			broken = append(broken, &result)
		}
	}
	return broken, nil
}

// Last returns the most recently opened note.
func Last(zr repository.ZettelRepository) (*model.Zettel, error) {
	zet := &model.Zettel{}
	if err := zr.LastOpened(context.Background(), zet); err != nil {
		return nil, err
	}
	return zet, nil
}

// InsertHistory records a note as recently opened.
func InsertHistory(zr repository.ZettelRepository, zet *model.Zettel) error {
	return zr.InsertHistory(context.Background(), zet)
}

// previewCmd returns the best available command to display a file in fzf's
// preview pane. Prefers bat (syntax highlighting), falls back to cat on
// Unix/macOS or type on Windows.
func previewCmd(placeholder string) string {
	if _, err := exec.LookPath("bat"); err == nil {
		return "bat --color=always " + placeholder
	}
	if runtime.GOOS == "windows" {
		return "type " + placeholder
	}
	return "cat " + placeholder
}

// pickFiltered also serves the note-only pickers for lifecycle commands.
func pickFiltered(zr repository.ZettelRepository, prompt, scope string) (*model.Zettel, error) {
	entries, err := searchScope(context.Background(), zr, "", "", scope)
	if err != nil {
		return nil, err
	}
	return pickFrom(entries, prompt)
}

func pickFrom(zettels []*model.Zettel, prompt string) (*model.Zettel, error) {
	if len(zettels) == 0 {
		return nil, nil
	}

	if _, err := exec.LookPath("fzf"); err != nil {
		return nil, errors.New("fzf not found: install it to use the picker")
	}
	var sb strings.Builder
	for _, z := range zettels {
		sb.WriteString(pickerRow(z))
	}

	if prompt == "" {
		prompt = "> "
	}

	cmd := exec.Command("fzf",
		"--delimiter=\t",
		"--nth=1,2",
		"--prompt="+prompt,
		"--header=tip: prefix with ' for exact match  (e.g. '#networking)",
		"--preview="+previewCmd("{3}"),
		"--preview-window=right:50%:wrap",
	)
	cmd.Stdin = strings.NewReader(sb.String())
	cmd.Stderr = os.Stderr

	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) && (exit.ExitCode() == 130 || exit.ExitCode() == 1) {
			return nil, nil
		}
		return nil, fmt.Errorf("fzf: %w", err)
	}

	line, _, _ := strings.Cut(string(out), "\n")
	parts := strings.SplitN(strings.TrimSuffix(line, "\r"), "\t", 3)
	if len(parts) != 3 {
		return nil, errors.New("could not parse fzf selection")
	}

	for _, z := range zettels {
		if z.Path == parts[2] {
			return z, nil
		}
	}
	return nil, errors.New("unrecognized fzf selection")
}

// Pick uses fzf to select from all notes. The prompt is shown at the input line.
func Pick(zr repository.ZettelRepository, prompt string) (*model.Zettel, error) {
	return pickFiltered(zr, prompt, "")
}

// GitPush commits managed Markdown files, pulls, refreshes the index and pushes.
func GitPush(zr repository.ZettelRepository) error {
	dir := zr.Config().Root
	if err := fs.CheckPush(dir); err != nil {
		return err
	}
	if err := fs.GitCommit(dir, "zet: sync"); err != nil {
		return err
	}

	pull := exec.Command("git", "-C", dir, "pull", "--rebase", "-q")
	pull.Stdout = os.Stdout
	pull.Stderr = os.Stderr
	if err := pull.Run(); err != nil {
		return fmt.Errorf("git pull failed: %w", err)
	}

	if err := Sync(zr); err != nil {
		return fmt.Errorf("pulled but index refresh failed: %w", err)
	}
	push := exec.Command("git", "-C", dir, "push", "-q")
	push.Stdout = os.Stdout
	push.Stderr = os.Stderr
	if err := push.Run(); err != nil {
		return fmt.Errorf("git push failed: %w", err)
	}

	return nil
}
