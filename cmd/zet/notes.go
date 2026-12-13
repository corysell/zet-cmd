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

	"github.com/corysell/zet/internal/model"
	"github.com/corysell/zet/internal/repository"
	"github.com/corysell/zet/pkg/fs"
)

func create(zr repository.ZettelRepository, filename, title string) (*model.Zettel, error) {
	if strings.TrimSpace(title) == "" || strings.ContainsAny(title, "\r\n") {
		return nil, errors.New("expected a single non-empty title")
	}
	z := &model.Zettel{ID: rand.Text(), Path: filepath.Join(zr.Config().FleetRoot, filename+".md"), Type: "fleet"}
	if err := z.Parse(model.WithID("# "+title+"\n\n\n\ntags:\n\n", z.ID)); err != nil {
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

// Read the current Markdown from disk. Prefer embedded identity and fall back to the index for legacy files.
func readNote(zr repository.ZettelRepository, path string) (*model.Zettel, error) {
	path, err := filepath.Abs(path)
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
	if err = zr.Index(ctx, []*model.Zettel{z}, false, z.ID); err != nil {
		return nil, err
	}
	return z, zr.Get(ctx, z)
}

func collection(zr repository.ZettelRepository) ([]*model.Zettel, error) {
	cfg := zr.Config()
	existing, err := zr.ListAll(context.Background())
	if err != nil {
		return nil, err
	}
	byPath := map[string]string{}
	for _, z := range existing {
		byPath[z.Path] = z.ID
	}
	var notes []*model.Zettel
	used := map[string]bool{}
	for _, root := range []string{cfg.FleetRoot, cfg.PermanentRoot} {
		paths, err := fs.List(root)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			z := &model.Zettel{Path: path}
			if err = z.Read(cfg); err != nil {
				return nil, err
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
	return notes, nil
}

func Sync(zr repository.ZettelRepository) error {
	notes, err := collection(zr)
	if err != nil {
		return err
	}
	return zr.Index(context.Background(), notes, true, "")
}
