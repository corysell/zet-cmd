package model

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/corysell/zet/internal/config"
	"github.com/corysell/zet/pkg/fs"
	"github.com/gosimple/slug"
)

// Zettel represents a single note with its metadata, content, and wikilinks.
type Zettel struct {
	ID        string `db:"id" json:"id"`
	Slug      string `db:"slug" json:"slug"`
	Title     string `db:"title" json:"title"`
	Path      string `db:"path" json:"path"`
	Type      string `db:"type" json:"type"`
	CreatedAt Time   `db:"created_at" json:"createdAt"`
	VisitedAt Time   `db:"visited_at" json:"-"`
	UpdatedAt Time   `db:"updated_at" json:"updatedAt"`

	HasID   bool      `db:"-" json:"-"`
	Tags    []string  `db:"-" json:"tags"`
	Content string    `db:"content" json:"-"`
	Lines   []string  `json:"-"`
	Links   []*Zettel `json:"-"`
}

// IsValid checks if the zettel exists on disk and lives under a known root.
func (z *Zettel) IsValid(cfg *config.Config) bool {
	info, err := os.Lstat(z.Path)
	if err != nil || !info.Mode().IsRegular() || !strings.EqualFold(filepath.Ext(z.Path), ".md") {
		return false
	}
	return directChild(z.Path, cfg.FleetRoot) || directChild(z.Path, cfg.PermanentRoot)
}

// Read reads a zettel from disk and populates all metadata fields.
func (z *Zettel) Read(cfg *config.Config) error {
	if !z.IsValid(cfg) {
		return fmt.Errorf("zettel is not valid: %s", z.Path)
	}

	data, err := os.ReadFile(z.Path)
	if err != nil {
		return err
	}
	z.Type = z.readType(cfg)
	z.ID = z.readID()
	return z.Parse(string(data))
}

// Parse keeps the original bytes for lossless edits, including CRLF and trailing newlines.
func (z *Zettel) Parse(content string) error {
	z.Content = content
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	z.Lines = lines
	z.Title = strings.TrimSpace(strings.TrimPrefix(lines[0], "# "))
	if z.Title == "" {
		return fmt.Errorf("missing title in %s", z.Path)
	}
	z.Slug = slug.Make(z.Title)

	if err := z.parseID(); err != nil {
		return err
	}
	z.ParseReferences()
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
	if directChild(z.Path, cfg.FleetRoot) {
		return "fleet"
	}
	if directChild(z.Path, cfg.PermanentRoot) {
		return "permanent"
	}
	return ""
}

// Only accept the same top-level files that sync enumerates.
func directChild(path, root string) bool {
	parent, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return false
	}
	dir, err := os.Stat(root)
	return err == nil && os.SameFile(parent, dir)
}
