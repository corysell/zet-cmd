package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/pkg/fs"
)

type editPlan struct {
	result  *model.Zettel
	changes []fs.Change
	draft   string // merge only: file holding the user's edited text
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
		notes, skipped, err := collection(zr)
		if err != nil {
			return err
		}
		warnSkipped(skipped)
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
	// The draft lives in the notes root, not the shared temp dir, so a
	// failed merge leaves the user's text somewhere durable and private
	// (0600). Its dot name keeps it out of sync, which only reads fleet/
	// and permanent/, and out of the automatic Git commits.
	tmp, err := os.CreateTemp(zr.Config().Root, ".zet-merge-"+time.Now().Format("20060102-150405")+"-*.md")
	if err != nil {
		return nil, err
	}
	draft := tmp.Name()
	_, err = tmp.WriteString(merged)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		os.Remove(draft)
		return nil, err
	}
	before, err := os.Stat(draft)
	if err != nil {
		os.Remove(draft)
		return nil, err
	}
	// From here on the draft may hold the user's work: every error path
	// keeps it and says where it is. It is only removed when there is
	// nothing to lose (unchanged or emptied) or after a successful apply.
	if err = editor(draft); err != nil {
		return nil, keptDraft(draft, err)
	}
	data, err := os.ReadFile(draft)
	if err != nil {
		return nil, keptDraft(draft, err)
	}
	after, err := os.Stat(draft)
	if err != nil {
		return nil, keptDraft(draft, err)
	}
	if bytes.Equal(data, []byte(merged)) && before.ModTime() == after.ModTime() && os.SameFile(before, after) {
		os.Remove(draft)
		return nil, nil
	}
	if strings.TrimSpace(model.WithoutID(string(data))) == "" {
		os.Remove(draft)
		return nil, errors.New("empty merge")
	}
	p, err := planUpdate(dst, dst.Path, stampNote(dst, string(data)))
	if err != nil {
		return nil, keptDraft(draft, err)
	}
	if err := p.redirect(zr, src, dst); err != nil {
		return nil, keptDraft(draft, err)
	}
	p.changes = append(p.changes, fs.Change{Path: src.Path, Before: []byte(src.Content)})
	p.draft = draft
	return p, nil
}

// keptDraft wraps a merge failure with the location of the user's text.
func keptDraft(draft string, err error) error {
	return fmt.Errorf("%w (your merged text was kept at %s)", err, draft)
}

// mergeNotes runs the whole merge: edit, plan, apply. The draft file is
// deleted only once the merge has been written and indexed.
func mergeNotes(zr repository.ZettelRepository, sourcePath, destPath string, editor func(string) error) (*editPlan, error) {
	p, err := planMerge(zr, sourcePath, destPath, editor)
	if err != nil || p == nil {
		return p, err
	}
	if err := p.apply(zr); err != nil {
		return nil, keptDraft(p.draft, err)
	}
	// The merge is already written, so a leftover draft is only clutter;
	// warn rather than fail and skip the Git commit.
	if err := os.Remove(p.draft); err != nil && !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "merged, but could not remove draft %s: %v\n", p.draft, err)
	}
	return p, nil
}

func Remove(zr repository.ZettelRepository, path string) (*model.Zettel, error) {
	z, err := readNote(zr, path)
	var invalid *model.InvalidNoteError
	if errors.As(err, &invalid) {
		// Not a usable note, but the user still needs a way to delete it.
		if path, err = notePath(zr, path); err != nil {
			return nil, err
		}
		data, readErr := os.ReadFile(path)
		if readErr != nil {
			return nil, readErr
		}
		z = &model.Zettel{Path: path, Title: filepath.Base(path), Content: string(data)}
	} else if err != nil {
		return nil, err
	}
	p := editPlan{changes: []fs.Change{{Path: z.Path, Before: []byte(z.Content)}}}
	return z, p.apply(zr)
}
