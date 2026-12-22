package main

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/pkg/fs"
	"github.com/corysell/zet-cmd/pkg/ui"
)

func create(zr repository.ZettelRepository, filename, title string) (*model.Zettel, error) {
	if strings.TrimSpace(title) == "" || strings.ContainsAny(title, "\r\n") {
		return nil, errors.New("expected a single non-empty title")
	}
	z := &model.Zettel{ID: rand.Text(), Path: filepath.Join(zr.Config().FleetRoot, filename+".md"), Type: "fleet"}
	now := time.Now()
	content := model.StampMetadata("# "+title+"\n\n\n\ntags:\n\n", now, now)
	if err := z.Parse(model.WithID(content, z.ID)); err != nil {
		return nil, err
	}
	ctx := context.Background()
	if err := zr.Get(ctx, &model.Zettel{Path: z.Path}); err == nil {
		return nil, os.ErrExist
	} else if !errors.Is(err, repository.ErrZettelNotFound) {
		return nil, err
	}
	if err := fs.WriteNew(z.Path, []byte(z.Content)); err != nil {
		return nil, err
	}
	if err := zr.Index(ctx, []*model.Zettel{z}, false, z.ID); err != nil {
		return nil, fmt.Errorf("saved %s, run zet sync to retry indexing: %w", z.Path, err)
	}
	return z, nil
}

func New(zr repository.ZettelRepository, title string) (*model.Zettel, error) {
	base := time.Now().UTC().Format("20060102150405")
	for i := 0; i < 1000; i++ {
		id := base
		if i > 0 {
			id = fmt.Sprintf("%s-%d", base, i)
		}
		z, err := create(zr, id, title)
		if !errors.Is(err, os.ErrExist) {
			return z, err
		}
	}
	return nil, repository.ErrIDCollision
}

func Quick(zr repository.ZettelRepository, title string) (*model.Zettel, error) {
	return New(zr, title)
}

// notePath makes path absolute and spells it as the index does, so that
// "FLEET/x.md" on Windows or a symlinked notes folder finds the same note.
func notePath(zr repository.ZettelRepository, path string) (string, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	cfg := zr.Config()
	for _, root := range []string{cfg.FleetRoot, cfg.PermanentRoot, cfg.JournalRoot} {
		if fs.SameDir(filepath.Dir(path), root) {
			return fs.Canonical(path, root), nil
		}
	}
	return path, nil
}

// Read the current Markdown from disk. Prefer embedded identity and fall back to the index for legacy files.
func readNote(zr repository.ZettelRepository, path string) (*model.Zettel, error) {
	path, err := notePath(zr, path)
	if err != nil {
		return nil, err
	}
	z := &model.Zettel{Path: path}
	if err = z.Read(zr.Config()); err != nil {
		return nil, err
	}
	existing := &model.Zettel{Path: path}
	if err = zr.Get(context.Background(), existing); err == nil {
		if z.HasID && z.ID != existing.ID {
			return nil, fmt.Errorf("changed ID in %s, run zet sync", z.Path)
		}
		z.ID = existing.ID
		if z.CreatedAt.T.IsZero() {
			z.CreatedAt = existing.CreatedAt
		}
	} else if !errors.Is(err, repository.ErrZettelNotFound) {
		return nil, err
	}
	return z, nil
}

func Save(zr repository.ZettelRepository, path string) (*model.Zettel, error) {
	z, err := readNote(zr, path)
	if err != nil {
		return nil, err
	}
	ctx := context.Background()
	existing := &model.Zettel{ID: z.ID}
	if err = zr.Get(ctx, existing); err == nil && existing.Path != z.Path {
		return nil, fmt.Errorf("ID also used by %s, run zet sync", existing.Path)
	} else if err != nil && !errors.Is(err, repository.ErrZettelNotFound) {
		return nil, err
	}
	var changes []fs.Change
	if err != nil || existing.Content != z.Content {
		before := z.Content
		if err = z.Parse(stampNote(z, before)); err != nil {
			return nil, err
		}
		z.UpdatedAt.T = time.Now()
		if before != z.Content {
			changes = append(changes, fs.Change{Path: z.Path, Before: []byte(before), After: []byte(z.Content)})
		}
	}
	if err = fs.Apply(changes, func() error { return zr.Index(ctx, []*model.Zettel{z}, false, z.ID) }); err != nil {
		return nil, err
	}
	return z, zr.Get(ctx, z)
}

// collection reads every note from disk. A file whose content is not a note,
// such as an empty one, is returned in skipped so that it cannot block work on
// all the others. Its Content is set, and the index keeps its previous row.
func collection(zr repository.ZettelRepository) (notes, skipped []*model.Zettel, err error) {
	cfg := zr.Config()
	existing, err := zr.ListAll(context.Background())
	if err != nil {
		return nil, nil, err
	}
	byPath := map[string]string{}
	for _, z := range existing {
		byPath[z.Path] = z.ID
	}
	used := map[string]bool{}
	for _, root := range []string{cfg.FleetRoot, cfg.PermanentRoot} {
		paths, err := fs.List(root)
		if err != nil {
			return nil, nil, err
		}
		for _, path := range paths {
			z := &model.Zettel{Path: path}
			err := z.Read(cfg)
			var invalid *model.InvalidNoteError
			if errors.As(err, &invalid) {
				skipped = append(skipped, z)
				if id := byPath[path]; id != "" {
					used[id] = true
				}
				continue
			}
			if err != nil {
				return nil, nil, err
			}
			if z.HasID {
				used[z.ID] = true
			} else if id := byPath[path]; id != "" {
				z.ID = id
				used[id] = true
			}
			notes = append(notes, z)
		}
	}
	for _, z := range notes {
		if z.HasID || byPath[z.Path] != "" {
			continue
		}
		if used[z.ID] {
			z.ID = z.Type + ":" + z.ID
		}
		used[z.ID] = true
	}
	return notes, skipped, nil
}

func warnSkipped(skipped []*model.Zettel) {
	for _, z := range skipped {
		// Parsing again is the simplest way to recover the reason.
		if err := z.Parse(z.Content); err != nil {
			ui.PrintWarning(fmt.Sprintf("skipped: %v", err))
		}
	}
}

func Sync(zr repository.ZettelRepository) error {
	notes, skipped, err := collection(zr)
	if err != nil {
		return err
	}
	warnSkipped(skipped)
	return zr.Index(context.Background(), notes, true, "")
}

func stampNote(z *model.Zettel, content string) string {
	created := z.CreatedAt.T
	if created.IsZero() {
		created = createdFromID(z.ID)
	}
	if created.IsZero() {
		created = createdFromID(strings.TrimSuffix(filepath.Base(z.Path), filepath.Ext(z.Path)))
	}
	now := time.Now()
	if created.IsZero() {
		created = now
	}
	return model.StampMetadata(content, created.Local(), now)
}

// createdFromID recovers a creation time from timestamp-based note IDs:
// 20060102150405, 20060102150405-N, or 20060102-monday-daily. IDs are
// generated in UTC (see New). Returns the zero time when the ID has no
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
