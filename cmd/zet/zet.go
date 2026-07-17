package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gosimple/slug"
	"github.com/corysell/zet/internal/config"
	"github.com/corysell/zet/internal/model"
	"github.com/corysell/zet/internal/repository"
	"github.com/corysell/zet/internal/todo"
	"github.com/corysell/zet/pkg/fs"
)

// Daily returns today's daily note, creating it if it doesn't exist.
// The note lives in fleet/ as YYYYMMDD.md with the date as its title.
func Daily(zr repository.ZettelRepository) (*model.Zettel, bool, error) {
	cfg := zr.Config()
	now := time.Now()
	day := strings.ToLower(now.Format("Monday"))
	id := now.Format("20060102") + "-" + day + "-daily"
	path := filepath.Join(cfg.FleetRoot, id+".md")
	title := now.Format("2006-01-02 Monday") + " Daily"

	if fs.Exists(path) {
		return &model.Zettel{Path: path}, false, nil
	}

	zet := &model.Zettel{
		ID:    id,
		Title: title,
		Path:  path,
	}
	if err := zr.Save(context.Background(), zet); err != nil {
		return nil, false, err
	}
	if err := fs.Write(zet.Path, zet.Content); err != nil {
		return nil, false, err
	}
	return zet, true, nil
}

// New creates a fleet note with the given title and writes it to disk.
func New(zr repository.ZettelRepository, title string) (*model.Zettel, error) {
	zet := &model.Zettel{Title: title}
	if err := zr.Save(context.Background(), zet); err != nil {
		return nil, err
	}
	if err := fs.Write(zet.Path, zet.Content); err != nil {
		return nil, err
	}
	return zet, nil
}

// Quick creates a fleet note without opening an editor — pure capture.
func Quick(zr repository.ZettelRepository, title string) (*model.Zettel, error) {
	zet := &model.Zettel{Title: title}
	if err := zr.Save(context.Background(), zet); err != nil {
		return nil, err
	}
	if err := fs.Write(zet.Path, zet.Content); err != nil {
		return nil, err
	}
	return zet, nil
}

// Merge opens a temporary file containing the destination note with the source
// note's content appended below a separator. If the user saves the file
// (:wq — even with no further edits), the destination is overwritten and the
// source is deleted. If the user quits without saving (:q!), both files are
// left untouched. Returns true if the merge was committed, false if cancelled.
func Merge(zr repository.ZettelRepository, sourcePath, destPath string) (bool, error) {
	source := &model.Zettel{Path: sourcePath}
	if err := zr.Get(context.Background(), source); err != nil {
		return false, fmt.Errorf("reading source: %w", err)
	}
	dest := &model.Zettel{Path: destPath}
	if err := zr.Get(context.Background(), dest); err != nil {
		return false, fmt.Errorf("reading destination: %w", err)
	}

	merged := dest.Content +
		"\n\n---\n\n<!-- merged from: " + filepath.Base(sourcePath) + " -->\n\n" +
		source.Content

	tmp, err := os.CreateTemp("", "zet-merge-*.md")
	if err != nil {
		return false, err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)

	if _, err := tmp.WriteString(merged); err != nil {
		tmp.Close()
		return false, err
	}
	tmp.Close()

	beforeContent, err := os.ReadFile(tmpPath)
	if err != nil {
		return false, err
	}
	beforeStat, err := os.Stat(tmpPath)
	if err != nil {
		return false, err
	}

	if err := fs.Editor(tmpPath); err != nil {
		return false, err
	}

	afterContent, err := os.ReadFile(tmpPath)
	if err != nil {
		return false, err
	}
	afterStat, err := os.Stat(tmpPath)
	if err != nil {
		return false, err
	}
	// :wq rewrites the file even without edits (fresh mtime); :q! leaves it
	// untouched. Content comparison covers filesystems with coarse timestamps.
	if afterStat.ModTime().Equal(beforeStat.ModTime()) && bytes.Equal(beforeContent, afterContent) {
		return false, nil // user quit without saving
	}

	if err := os.WriteFile(destPath, afterContent, fs.DefaultPerms); err != nil {
		return false, err
	}
	return true, nil
}

// Search performs a full-text search across all notes.
func Search(zr repository.ZettelRepository, query string) ([]*model.Zettel, error) {
	return zr.Search(context.Background(), query)
}

// Remove deletes a note from the database and from disk.
func Remove(zr repository.ZettelRepository, path string) (*model.Zettel, error) {
	zet := &model.Zettel{Path: path}
	if err := zr.Get(context.Background(), zet); err != nil {
		return nil, err
	}
	if err := zr.Remove(context.Background(), zet); err != nil {
		return nil, err
	}
	if fs.Exists(zet.Path) {
		if err := fs.Remove(zet.Path); err != nil {
			return nil, err
		}
	}
	return zet, nil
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
		if err := fs.Write(cfg.TodoFile, todoTemplate); err != nil {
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
	fs.GitCommit(cfg.Root, "zet: todo")
	return nil
}

// Links returns all notes that the given note links to via [[wikilinks]].
func Links(zr repository.ZettelRepository, path string) ([]*model.Zettel, error) {
	zet := &model.Zettel{Path: path}
	if err := zr.Get(context.Background(), zet); err != nil {
		return nil, err
	}
	return zet.Links, nil
}

// Backlinks returns all notes that link to the given note.
func Backlinks(zr repository.ZettelRepository, path string) ([]*model.Zettel, error) {
	zet := &model.Zettel{Path: path}
	return zr.Backlinks(context.Background(), zet)
}

// BrokenLinks finds notes containing [[wikilinks]] whose targets don't exist.
func BrokenLinks(zr repository.ZettelRepository) ([]*model.Zettel, error) {
	zettels, err := zr.ListAll(context.Background())
	if err != nil {
		return nil, err
	}
	var broken []*model.Zettel
	for _, zet := range zettels {
		if err := zet.Read(zr.Config()); err != nil {
			return nil, err
		}
		for _, link := range zet.Links {
			if err := zr.Get(context.Background(), link); err != nil {
				if err == repository.ErrZettelNotFound || err == repository.ErrNoZettel {
					broken = append(broken, zet)
				} else {
					return nil, err
				}
			}
		}
	}
	return broken, nil
}

// Permanent promotes a fleet note to permanent, moving it to the permanent
// directory and renaming it from its timestamp ID to a slug-based filename.
func Permanent(zr repository.ZettelRepository, path string) (*model.Zettel, error) {
	zet := &model.Zettel{Path: path}
	if err := zr.Get(context.Background(), zet); err != nil {
		return nil, err
	}
	oldPath := zet.Path
	if conflict, err := zettelBySlug(zr, zet.Slug); err != nil {
		return nil, err
	} else if conflict != nil && conflict.ID != zet.ID {
		return nil, fmt.Errorf("slug %q already exists at %s", zet.Slug, conflict.Path)
	}
	zet.Type = "permanent"
	zet.Path = filepath.Join(zr.Config().PermanentRoot, zet.Slug+".md")
	if fs.Exists(zet.Path) && zet.Path != oldPath {
		return nil, fmt.Errorf("a permanent note already exists at %s", zet.Path)
	}
	if err := zr.Save(context.Background(), zet); err != nil {
		return nil, err
	}
	if err := fs.Move(oldPath, zet.Path); err != nil {
		return nil, err
	}
	return zet, nil
}

// Fleet moves a permanent note back to the fleet directory.
func Fleet(zr repository.ZettelRepository, path string) (*model.Zettel, error) {
	zet := &model.Zettel{Path: path}
	if err := zr.Get(context.Background(), zet); err != nil {
		return nil, err
	}
	oldPath := zet.Path
	zet.Type = "fleet"
	zet.Path = filepath.Join(zr.Config().FleetRoot, zet.Slug+".md")
	if err := zr.Save(context.Background(), zet); err != nil {
		return nil, err
	}
	if err := fs.Move(oldPath, zet.Path); err != nil {
		return nil, err
	}
	return zet, nil
}

// Rename updates a note's title, re-derives its slug, and — for permanent
// notes where the filename encodes the slug — renames the file on disk.
// Wikilinks in other notes that reference the old slug are intentionally left
// alone; run 'zet brokenlinks' to find and resolve them manually.
func Rename(zr repository.ZettelRepository, path, newTitle string) (*model.Zettel, error) {
	zet := &model.Zettel{Path: path}
	if err := zr.Get(context.Background(), zet); err != nil {
		return nil, err
	}
	old := *zet

	newSlug := slug.Make(newTitle)
	oldPath := zet.Path
	if conflict, err := zettelBySlug(zr, newSlug); err != nil {
		return nil, err
	} else if conflict != nil && conflict.ID != zet.ID {
		return nil, fmt.Errorf("slug %q already exists at %s", newSlug, conflict.Path)
	}

	// Replace the title line, preserve the rest of the content.
	lines := strings.SplitN(zet.Content, "\n", 2)
	newContent := "# " + newTitle
	if len(lines) > 1 {
		newContent += "\n" + lines[1]
	}
	createdT := zet.CreatedAt.T
	if createdT.IsZero() {
		createdT = time.Now()
	}
	newContent = model.StampMetadata(newContent, createdT.Local(), time.Now())

	// For permanent notes the filename IS the slug — rename it.
	newPath := oldPath
	if zet.Type == "permanent" {
		newPath = filepath.Join(zr.Config().PermanentRoot, newSlug+".md")
		if fs.Exists(newPath) && newPath != oldPath {
			return nil, fmt.Errorf("a note already exists at %s", newPath)
		}
	}

	if newPath != oldPath {
		if err := fs.Move(oldPath, newPath); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(newPath, []byte(newContent), fs.DefaultPerms); err != nil {
		if newPath != oldPath {
			_ = fs.Move(newPath, oldPath)
		}
		return nil, err
	}

	zet.Title = newTitle
	zet.Slug = newSlug
	zet.Path = newPath
	zet.Content = newContent
	if err := zr.Save(context.Background(), zet); err != nil {
		if newPath != oldPath {
			_ = fs.Move(newPath, oldPath)
		}
		_ = os.WriteFile(old.Path, []byte(old.Content), fs.DefaultPerms)
		_ = zr.Save(context.Background(), &old)
		return nil, err
	}

	return zet, nil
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

// Save reads a note from disk, indexes it in the database, records it in
// history, and resolves any [[wikilinks]] it contains. When the content
// changed since the last index, the note's modified: metadata line is stamped
// (and a created: line backfilled if missing) before writing back to disk.
func Save(zr repository.ZettelRepository, path string) (*model.Zettel, error) {
	zet := &model.Zettel{Path: path}
	if err := zet.Read(zr.Config()); err != nil {
		return nil, err
	}
	// If the DB already has a record for this path, reuse its ID. This prevents
	// creating a duplicate when a file was renamed to a slug-based name (e.g.
	// after permanent/fleet promotion) — readID() would otherwise derive the
	// slug as the ID instead of the original timestamp.
	changed := true
	created := zet.CreatedAt.T // from the created: line, when present
	if existing := (&model.Zettel{Path: path}); zr.Get(context.Background(), existing) == nil {
		zet.ID = existing.ID
		changed = zet.Content != existing.Content
		if created.IsZero() {
			created = existing.CreatedAt.T
		}
	}
	if created.IsZero() {
		created = createdFromID(zet.ID)
	}
	if created.IsZero() {
		created = time.Now()
	}
	if changed {
		zet.Content = model.StampMetadata(zet.Content, created.Local(), time.Now())
		zet.Lines = strings.Split(zet.Content, "\n")
		if err := fs.Write(zet.Path, zet.Content); err != nil {
			return nil, err
		}
		if zet.CreatedAt.T.IsZero() {
			zet.CreatedAt = model.Time{T: created}
		}
	}
	if err := zr.Save(context.Background(), zet); err != nil {
		return nil, err
	}
	for _, link := range zet.Links {
		if err := zr.Get(context.Background(), link); err != nil {
			if err == repository.ErrZettelNotFound || err == repository.ErrNoZettel {
				continue
			}
			return nil, err
		}
	}
	var resolvedLinks []*model.Zettel
	for _, link := range zet.Links {
		if link.ID != "" {
			resolvedLinks = append(resolvedLinks, link)
		}
	}
	if err := zr.ReplaceLinks(context.Background(), zet, resolvedLinks); err != nil {
		return nil, err
	}
	if err := zr.InsertHistory(context.Background(), zet); err != nil {
		return nil, err
	}
	return zet, nil
}

// Sync rebuilds the entire index from disk: walks fleet/ and permanent/,
// re-indexes all notes, resolves wikilinks, and removes stale DB entries.
func Sync(zr repository.ZettelRepository) error {
	cfg := zr.Config()

	fleet, err := fs.List(cfg.FleetRoot)
	if err != nil {
		return err
	}
	perm, err := fs.List(cfg.PermanentRoot)
	if err != nil {
		return err
	}
	paths := append(fleet, perm...)

	var zettels []*model.Zettel
	for _, path := range paths {
		zet := &model.Zettel{Path: path}
		if err := zet.Read(cfg); err != nil {
			return err
		}
		// Preserve the canonical DB ID for slug-named files (same reasoning as Save).
		if existing := (&model.Zettel{Path: path}); zr.Get(context.Background(), existing) == nil {
			zet.ID = existing.ID
		}
		zettels = append(zettels, zet)
	}

	if err := zr.SaveBulk(context.Background(), zettels...); err != nil {
		return err
	}

	for _, zet := range zettels {
		for _, link := range zet.Links {
			if err := zr.Get(context.Background(), link); err != nil {
				if err == repository.ErrZettelNotFound || err == repository.ErrNoZettel {
					// log.Printf is fine here — broken links are warnings, not fatal
					continue
				}
				return err
			}
		}
	}

	var links []*model.Link
	for _, zet := range zettels {
		for _, link := range zet.Links {
			if link.ID != "" {
				links = append(links, &model.Link{From: zet.ID, To: link.ID})
			}
		}
	}
	if err := zr.RebuildLinks(context.Background(), links...); err != nil {
		return err
	}

	dbZettels, err := zr.ListAll(context.Background())
	if err != nil {
		return err
	}

	// Build a set of canonical IDs from the freshly-synced records so we can
	// detect stale duplicates: DB records that share a path with a synced record
	// but have a different (old) ID — e.g. a timestamp ID left over after the
	// file was renamed to a slug-based name.
	canonicalID := make(map[string]string, len(zettels)) // path → authoritative ID
	for _, z := range zettels {
		canonicalID[z.Path] = z.ID
	}

	var toRemove []*model.Zettel
	for _, z := range dbZettels {
		if !fs.Exists(z.Path) {
			toRemove = append(toRemove, z)
		} else if id, ok := canonicalID[z.Path]; ok && z.ID != id {
			// Same path, different ID — stale duplicate; the canonical record
			// was already upserted by SaveBulk above.
			toRemove = append(toRemove, z)
		}
	}
	if len(toRemove) > 0 {
		if err := zr.RemoveBulk(context.Background(), toRemove...); err != nil {
			return err
		}
	}
	return nil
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

// pickFiltered is the shared fzf implementation. typeFilter narrows the list
// to "fleet" or "permanent"; any other value shows all notes.
func pickFiltered(zr repository.ZettelRepository, prompt, typeFilter string) (*model.Zettel, error) {
	if _, err := exec.LookPath("fzf"); err != nil {
		return nil, errors.New("fzf not found: install it to use pick (scoop install fzf)")
	}

	var (
		zettels []*model.Zettel
		err     error
	)
	switch typeFilter {
	case "fleet":
		zettels, err = zr.ListFleet(context.Background())
	case "permanent":
		zettels, err = zr.ListPermanent(context.Background())
	default:
		zettels, err = zr.ListAll(context.Background())
	}
	if err != nil {
		return nil, err
	}
	if len(zettels) == 0 {
		return nil, nil
	}

	// fzf input format (tab-separated):
	//   field 1: "title [type]"  — always visible on the left, searched by fzf
	//   field 2: path            — used by the preview command, visible but truncated
	//   field 3: content (single line) — searched by fzf via --nth=1,3
	//
	// We intentionally avoid --with-nth because it causes --nth to operate on the
	// *transformed* (display) fields rather than the original ones, which would
	// make field 3 unreachable for search.
	var sb strings.Builder
	for _, z := range zettels {
		oneLine := strings.ReplaceAll(z.Content, "\n", " ")
		fmt.Fprintf(&sb, "%s [%s]\t%s\t%s\n", z.Title, z.Type, z.Path, oneLine)
	}

	if prompt == "" {
		prompt = "> "
	}

	cmd := exec.Command("fzf",
		"--delimiter=\t",
		"--nth=1,3",      // search title+type (field 1) and content (field 3)
		"--prompt="+prompt,
		"--header=tip: prefix with ' for exact match  (e.g. '#networking)",
		"--preview="+previewCmd("{2}"),
		"--preview-window=right:50%:wrap",
	)
	cmd.Stdin = strings.NewReader(sb.String())
	cmd.Stderr = os.Stderr

	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			switch ee.ExitCode() {
			case 130, 1: // 130 = cancelled with Esc/Ctrl-C, 1 = no match — not errors
				return nil, nil
			}
		}
		return nil, fmt.Errorf("fzf: %w", err)
	}

	parts := strings.SplitN(strings.TrimSpace(string(out)), "\t", 3)
	if len(parts) < 2 {
		return nil, errors.New("could not parse fzf selection")
	}

	zet := &model.Zettel{Path: parts[1]}
	return zet, nil
}

// Pick uses fzf to select from all notes. The prompt is shown at the input line.
func Pick(zr repository.ZettelRepository, prompt string) (*model.Zettel, error) {
	return pickFiltered(zr, prompt, "")
}

// GitPush commits any uncommitted changes then pulls and pushes.
// Silently does nothing if dir is not a git repo or git is not installed.
func GitPush(dir string) error {
	fs.GitCommit(dir, "zet: sync")

	pull := exec.Command("git", "-C", dir, "pull", "--rebase", "-q")
	pull.Stdout = os.Stdout
	pull.Stderr = os.Stderr
	if err := pull.Run(); err != nil {
		return fmt.Errorf("git pull failed: %w", err)
	}

	push := exec.Command("git", "-C", dir, "push", "-q")
	push.Stdout = os.Stdout
	push.Stderr = os.Stderr
	if err := push.Run(); err != nil {
		return fmt.Errorf("git push failed: %w", err)
	}

	return nil
}

// createdFromID recovers a creation time from timestamp-based note IDs:
// 20060102150405, 20060102150405-N, or 20060102-monday-daily. IDs are
// generated in UTC (see isosec). Returns the zero time when the ID has no
// timestamp (e.g. slug-based IDs from a rebuilt index).
func createdFromID(id string) time.Time {
	if len(id) >= 14 {
		if t, err := time.ParseInLocation("20060102150405", id[:14], time.UTC); err == nil {
			return t
		}
	}
	if len(id) >= 8 {
		if t, err := time.ParseInLocation("20060102", id[:8], time.UTC); err == nil {
			return t
		}
	}
	return time.Time{}
}

// absPath normalizes a user-supplied path to absolute form so it matches the
// absolute paths stored in the database — `zet permanent fleet/note.md` run
// from inside $ZET_PATH would otherwise fail the exact-string DB lookup.
func absPath(path string) string {
	if path == "" {
		return path
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return path
	}
	return abs
}

func zettelBySlug(zr repository.ZettelRepository, slug string) (*model.Zettel, error) {
	z := &model.Zettel{Slug: slug}
	err := zr.Get(context.Background(), z)
	if err == nil {
		return z, nil
	}
	if err == repository.ErrZettelNotFound {
		return nil, nil
	}
	return nil, err
}
