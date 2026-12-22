package main

import (
	"fmt"

	"github.com/corysell/zet-cmd/internal/model"
	"github.com/corysell/zet-cmd/internal/repository"
	"github.com/corysell/zet-cmd/pkg/fs"
)

// Use live files, including unindexed external edits. Never redirect references
// when two different notes could have been the intended target.
func (p *editPlan) redirect(zr repository.ZettelRepository, originals ...*model.Zettel) error {
	notes, invalid, err := collection(zr)
	if err != nil {
		return err
	}
	skip := map[string]bool{}
	redirects := map[string]string{}
	for _, old := range originals {
		skip[old.Path] = true
		if old.Slug != "" && old.Slug != p.result.Slug {
			redirects[old.Slug] = p.result.Slug
		}
	}
	ambiguous := map[string]string{}
	for _, z := range notes {
		if skip[z.Path] {
			continue
		}
		if z.Slug == p.result.Slug {
			return fmt.Errorf("slug %q already used by %s", z.Slug, z.Path)
		}
		if _, ok := redirects[z.Slug]; ok {
			ambiguous[z.Slug] = z.Path
		}
	}
	if len(redirects) == 0 {
		return nil
	}
	if p.result.Slug == "" {
		return fmt.Errorf("cannot redirect links to an empty slug")
	}
	// Files that are not valid notes may still link here.
	for _, z := range invalid {
		z.ParseReferences()
	}
	for _, z := range append(notes, invalid...) {
		if skip[z.Path] {
			continue
		}
		for _, link := range z.Links {
			if path, ok := ambiguous[link.Slug]; ok {
				return fmt.Errorf("cannot redirect ambiguous link [[%s]] in %s, also used by %s", link.Slug, z.Path, path)
			}
		}
		updated := model.RewriteLinks(z.Content, redirects)
		if updated != z.Content {
			p.changes = append(p.changes, fs.Change{Path: z.Path, Before: []byte(z.Content), After: []byte(updated)})
		}
	}
	for key := range ambiguous {
		delete(redirects, key)
	}
	updated := model.RewriteLinks(p.result.Content, redirects)
	if updated != p.result.Content {
		if err := p.result.Parse(updated); err != nil {
			return err
		}
		p.changes[0].After = []byte(updated)
	}
	return nil
}

func assignIDs(zr repository.ZettelRepository) error {
	notes, _, err := collection(zr)
	if err != nil {
		return err
	}
	p := editPlan{}
	for _, z := range notes {
		if !z.HasID {
			p.changes = append(p.changes, fs.Change{Path: z.Path, Before: []byte(z.Content), After: []byte(model.WithID(z.Content, z.ID))})
		}
	}
	if err = p.apply(zr); err != nil {
		return err
	}
	if len(p.changes) == 0 {
		return nil
	}
	return fs.GitCommit(zr.Config().Root, "zet: assign stable note IDs", p.paths()...)
}
