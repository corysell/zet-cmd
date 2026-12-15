package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/pkg/fs"
)

type editPlan struct {
	result  *model.Zettel
	changes []fs.Change
}

func (p *editPlan) paths() []string {
	paths := make([]string, 0, len(p.changes))
	for _, c := range p.changes {
		paths = append(paths, c.Path)
	}
	return paths
}

func (p *editPlan) apply(zr repository.ZettelRepository) error {
	return fs.Apply(p.changes, func() error {
		notes, err := collection(zr)
		if err != nil {
			return err
		}
		return zr.Index(context.Background(), notes, true, "")
	})
}

func planUpdate(old *model.Zettel, path, content string) (*editPlan, error) {
	result := &model.Zettel{ID: old.ID, Path: path, Type: old.Type}
	if err := result.Parse(content); err != nil {
		return nil, err
	}
	if result.HasID && result.ID != old.ID {
		return nil, errors.New("edit changed the note ID")
	}
	if !result.HasID {
		content = model.WithID(content, old.ID)
		if err := result.Parse(content); err != nil {
			return nil, err
		}
	}
	if path != old.Path && fs.Exists(path) {
		return nil, fmt.Errorf("destination exists: %s", path)
	}
	p := &editPlan{result: result}
	if old.Path == path {
		p.changes = []fs.Change{{Path: path, Before: []byte(old.Content), After: []byte(content)}}
	} else {
		p.changes = []fs.Change{{Path: path, After: []byte(content)}, {Path: old.Path, Before: []byte(old.Content)}}
	}
	return p, nil
}

func moveNote(zr repository.ZettelRepository, path, target string) (*editPlan, error) {
	z, err := readNote(zr, path)
	if err != nil {
		return nil, err
	}
	if z.Type == target || z.Slug == "" {
		return nil, fmt.Errorf("cannot move %q to %s", z.Title, target)
	}
	root := zr.Config().FleetRoot
	if target == "permanent" {
		root = zr.Config().PermanentRoot
	}
	p, err := planUpdate(z, filepath.Join(root, z.Slug+".md"), z.Content)
	if err != nil {
		return nil, err
	}
	if target == "permanent" {
		if err = p.redirect(zr, z); err != nil {
			return nil, err
		}
	}
	p.result.Type = target
	return p, p.apply(zr)
}

func planRename(zr repository.ZettelRepository, path, title string) (*editPlan, error) {
	z, err := readNote(zr, path)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(title) == "" || strings.ContainsAny(title, "\r\n") {
		return nil, errors.New("expected a single non-empty title")
	}
	content := "# " + title
	if end := strings.IndexByte(z.Content, '\n'); end >= 0 {
		if end > 0 && z.Content[end-1] == '\r' {
			end--
		}
		content += z.Content[end:]
	}
	next := &model.Zettel{}
	if err = next.Parse(content); err != nil {
		return nil, err
	}
	if next.Slug == "" {
		return nil, errors.New("new title has no usable slug")
	}
	dest := z.Path
	if z.Type == "permanent" {
		dest = filepath.Join(zr.Config().PermanentRoot, next.Slug+".md")
	}
	p, err := planUpdate(z, dest, stampNote(z, content))
	if err != nil {
		return nil, err
	}
	return p, p.redirect(zr, z)
}

func planMerge(zr repository.ZettelRepository, sourcePath, destPath string, editor func(string) error) (*editPlan, error) {
	src, err := readNote(zr, sourcePath)
	if err != nil {
		return nil, err
	}
	dst, err := readNote(zr, destPath)
	if err != nil {
		return nil, err
	}
	a, err := os.Stat(src.Path)
	if err != nil {
		return nil, err
	}
	b, err := os.Stat(dst.Path)
	if err != nil {
		return nil, err
	}
	if os.SameFile(a, b) {
		return nil, errors.New("cannot merge a note into itself")
	}
	merged := dst.Content + "\n\n---\n\n<!-- merged from: " + filepath.Base(src.Path) + " -->\n\n" + model.WithoutID(src.Content)
	tmp, err := os.CreateTemp("", "zet-merge-*.md")
	if err != nil {
		return nil, err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(merged)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return nil, err
	}
	before, err := os.Stat(tmp.Name())
	if err != nil {
		return nil, err
	}
	if err = editor(tmp.Name()); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(tmp.Name())
	if err != nil {
		return nil, err
	}
	after, err := os.Stat(tmp.Name())
	if err != nil {
		return nil, err
	}
	if bytes.Equal(data, []byte(merged)) && before.ModTime() == after.ModTime() && os.SameFile(before, after) {
		return nil, nil
	}
	if strings.TrimSpace(model.WithoutID(string(data))) == "" {
		return nil, errors.New("empty merge")
	}
	p, err := planUpdate(dst, dst.Path, string(data))
	if err != nil {
		return nil, err
	}
	if err := p.redirect(zr, src, dst); err != nil {
		return nil, err
	}
	p.changes = append(p.changes, fs.Change{Path: src.Path, Before: []byte(src.Content)})
	return p, nil
}

func Remove(zr repository.ZettelRepository, path string) (*model.Zettel, error) {
	z, err := readNote(zr, path)
	if err != nil {
		return nil, err
	}
	p := editPlan{changes: []fs.Change{{Path: z.Path, Before: []byte(z.Content)}}}
	return z, p.apply(zr)
}
