package model

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/internal/config"
	"github.com/corysell/zet-cmd/pkg/fs"
	"github.com/gosimple/slug"
)

// MetaTimeLayout is the human-readable timestamp format used by the
// created:/modified: metadata lines in note files.
const MetaTimeLayout = "2006-01-02 15:04"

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
	z.LinkSlug = z.Slug
	// The created: metadata line is the durable source of the creation date —
	// permanent notes lose the timestamp from their filename, so without this
	// a rebuilt index would reset created_at.
	_, _, _, z.CreatedAt.T = metadata(lines)

	if err := z.parseID(); err != nil {
		return err
	}
	z.ParseReferences()
	return nil
}

// Only recognize timestamp fields outside fenced examples. In particular,
// never replace prose beginning with "modified: " when saving a note.
func metadata(lines []string) (int, int, int, time.Time) {
	created, modified, tags := -1, -1, -1
	var date time.Time
	var block string
	for i, line := range lines {
		if block != "" {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, block) && strings.Trim(trimmed, block[:1]) == "" {
				block = ""
			}
			continue
		}
		if m := fence.FindStringSubmatch(line); m != nil {
			block = m[1]
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		switch key {
		case "created", "modified":
			t, err := time.ParseInLocation(MetaTimeLayout, strings.TrimSpace(value), time.Local)
			if err != nil {
				continue
			}
			if key == "created" && created < 0 {
				created, date = i, t
			}
			if key == "modified" && modified < 0 {
				modified = i
			}
		case "tags":
			if tags < 0 {
				tags = i
			}
		}
	}
	return created, modified, tags, date
}

// StampMetadata returns content with its modified: line set to modified,
// ensuring a created: line exists (using created when missing). The metadata
// block lives directly above tags:; when no tags: line exists either, it is
// appended at the end. Only the first occurrence of each line is treated as
// metadata.
func StampMetadata(content string, created, modified time.Time) string {
	newline := "\n"
	if strings.Contains(content, "\r\n") {
		newline = "\r\n"
	}
	lines := strings.Split(content, newline)
	createdIdx, modifiedIdx, tagsIdx, _ := metadata(lines)
	createdLine := "created: " + created.Format(MetaTimeLayout)
	modifiedLine := "modified: " + modified.Format(MetaTimeLayout)

	switch {
	case modifiedIdx != -1 && createdIdx != -1:
		lines[modifiedIdx] = modifiedLine
	case modifiedIdx != -1:
		lines[modifiedIdx] = modifiedLine
		lines = slices.Insert(lines, modifiedIdx, createdLine)
	case createdIdx != -1:
		lines = slices.Insert(lines, createdIdx+1, modifiedLine)
	case tagsIdx != -1:
		lines = slices.Insert(lines, tagsIdx, createdLine, modifiedLine)
	default:
		lines = append(lines, "", createdLine, modifiedLine)
	}
	return strings.Join(lines, newline)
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
