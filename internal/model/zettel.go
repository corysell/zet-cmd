package model

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/gosimple/slug"
)

// Zettel represents a single note with its metadata, content, and wikilinks.
type Zettel struct {
	ID        string `db:"id" json:"id"`
	Slug      string `db:"slug" json:"slug"`
	LinkSlug  string `db:"link_slug" json:"-"`
	Title     string `db:"title" json:"title"`
	Path      string `db:"path" json:"path"`
	Type      string `db:"type" json:"type"`
	CreatedAt Time   `db:"created_at" json:"createdAt"`
	VisitedAt Time   `db:"visited_at" json:"-"`
	UpdatedAt Time   `db:"updated_at" json:"updatedAt"`

	HasID   bool      `db:"-" json:"-"`
	Tags    []string  `db:"-" json:"tags"`
	Content string    `db:"content" json:"-"`
	Body    string    `db:"body" json:"-"` // what full-text search sees
	Links   []*Zettel `json:"-"`

	// ModifiedAt comes from the modified: line. UpdatedAt is the file's own
	// time after Read, and the indexed time after a query.
	ModifiedAt time.Time `db:"-" json:"-"`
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
	if info, err := os.Stat(z.Path); err == nil {
		z.UpdatedAt.T = info.ModTime()
	}
	z.Type = z.readType(cfg)
	z.ID = z.readID()
	return z.Parse(string(data))
}

// Parse keeps the original bytes for lossless edits, including CRLF and trailing newlines.
func (z *Zettel) Parse(content string) error {
	z.Content = content
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	z.Title = strings.TrimSpace(strings.TrimPrefix(lines[0], "# "))
	if z.Title == "" {
		return z.invalid("missing title")
	}
	z.Slug = slug.Make(z.Title)
	z.LinkSlug = z.Slug
	// The created: metadata line is the durable source of the creation date —
	// permanent notes lose the timestamp from their filename, so without this
	// a rebuilt index would reset created_at.
	m := metadata(lines)
	z.CreatedAt.T, z.ModifiedAt = m.createdAt, m.modifiedAt

	if err := z.parseID(); err != nil {
		return err
	}
	z.ParseReferences()
	return nil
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
