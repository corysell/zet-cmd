package model

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/gosimple/slug"
	"github.com/corysell/zet/internal/config"
	"github.com/corysell/zet/pkg/fs"
)

// Zettel represents a single note with its metadata, content, and wikilinks.
type Zettel struct {
	ID        string `db:"id" json:"id"`
	Slug      string `db:"slug" json:"slug"`
	Title     string `db:"title" json:"title"`
	Path      string `db:"path" json:"path"`
	Type      string `db:"type" json:"type"`
	CreatedAt Time   `db:"created_at" json:"createdAt"`
	UpdatedAt Time   `db:"updated_at" json:"updatedAt"`

	Content string    `db:"content" json:"-"`
	Lines   []string  `json:"-"`
	Links   []*Zettel `json:"-"`
}

// IsValid checks if the zettel exists on disk and lives under a known root.
func (z *Zettel) IsValid(cfg *config.Config) bool {
	if z.ID != "" {
		fleet, _ := fs.List(cfg.FleetRoot)
		perm, _ := fs.List(cfg.PermanentRoot)
		for _, path := range append(fleet, perm...) {
			if strings.Contains(path, z.ID) {
				return true
			}
		}
	}
	if z.Path == "" {
		return false
	}
	return fs.Exists(z.Path) &&
		(strings.HasPrefix(z.Path, cfg.FleetRoot) ||
			strings.HasPrefix(z.Path, cfg.PermanentRoot))
}

// Read reads a zettel from disk and populates all metadata fields.
func (z *Zettel) Read(cfg *config.Config) error {
	if !z.IsValid(cfg) {
		return fmt.Errorf("zettel is not valid: %s", z.Path)
	}

	lines, err := fs.ReadLines(z.Path)
	if err != nil {
		return err
	}

	z.ID = z.readID()
	z.Title = strings.TrimPrefix(lines[0], "# ")
	z.Slug = slug.Make(z.Title)
	z.Content = strings.Join(lines, "\n")
	z.Lines = lines
	z.Type = z.readType(cfg)

	var links []*Zettel
	seen := make(map[string]bool)
	for _, line := range lines {
		for _, result := range fs.MatchAllSubstrings("[[", "]]", line) {
			if seen[result] || result == z.Slug || result == "" {
				continue
			}
			s := result
			if !slug.IsSlug(s) {
				s = slug.Make(s)
			}
			links = append(links, &Zettel{Slug: s})
			seen[result] = true
		}
	}
	z.Links = links

	return nil
}

// Write persists the zettel's content to disk.
func (z *Zettel) Write() error { return fs.Write(z.Path, z.Content) }

// WriteLine appends a line to the zettel's content and writes to disk.
func (z *Zettel) WriteLine(line string) error {
	z.Content += "\n" + line
	return z.Write()
}

// IsEqual returns true if two zettels have the same ID, title, content, path, and type.
func (z *Zettel) IsEqual(z2 *Zettel) bool {
	return z.ID == z2.ID && z.Title == z2.Title &&
		z.Content == z2.Content && z.Path == z2.Path && z.Type == z2.Type
}

func (z *Zettel) readID() string {
	base := filepath.Base(z.Path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func (z *Zettel) readType(cfg *config.Config) string {
	if strings.HasPrefix(z.Path, cfg.FleetRoot) {
		return "fleet"
	}
	if strings.HasPrefix(z.Path, cfg.PermanentRoot) {
		return "permanent"
	}
	return ""
}
