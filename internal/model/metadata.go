package model

import (
	"slices"
	"strings"
	"time"
)

// MetaTimeLayout is the human-readable timestamp format used by the
// created:/modified: metadata lines in note files.
const MetaTimeLayout = "2006-01-02 15:04"

// meta locates the metadata lines. An index is -1 when the line is missing.
type meta struct {
	created, modified, tags int
	createdAt, modifiedAt   time.Time
}

// Only recognize timestamp fields outside fenced examples. In particular,
// never replace prose beginning with "modified: " when saving a note. Only the
// first occurrence of each line is metadata.
func metadata(lines []string) meta {
	m := meta{created: -1, modified: -1, tags: -1}
	code := closedCode(lines)
	for i, line := range lines {
		key, value, ok := strings.Cut(line, ":")
		if !ok || code[i] {
			continue
		}
		switch key {
		case "created", "modified":
			t, err := time.ParseInLocation(MetaTimeLayout, strings.TrimSpace(value), time.Local)
			if err != nil {
				continue
			}
			if key == "created" && m.created < 0 {
				m.created, m.createdAt = i, t
			}
			if key == "modified" && m.modified < 0 {
				m.modified, m.modifiedAt = i, t
			}
		case "tags":
			if m.tags < 0 {
				m.tags = i
			}
		}
	}
	return m
}

// StampMetadata returns content with its modified: line set to modified,
// ensuring a created: line exists (using created when missing). The metadata
// block lives directly above tags:; when no tags: line exists either, it is
// appended at the end.
func StampMetadata(content string, created, modified time.Time) string {
	// Split on \n alone so files with mixed line endings are understood too.
	cr := ""
	if strings.Contains(content, "\r\n") {
		cr = "\r"
	}
	lines := strings.Split(content, "\n")
	m := metadata(lines)
	createdLine := "created: " + created.Format(MetaTimeLayout) + cr
	modifiedLine := "modified: " + modified.Format(MetaTimeLayout) + cr

	switch {
	case m.modified >= 0:
		if !strings.HasSuffix(lines[m.modified], "\r") {
			modifiedLine = strings.TrimSuffix(modifiedLine, "\r")
		}
		lines[m.modified] = modifiedLine
		if m.created < 0 {
			lines = slices.Insert(lines, m.modified, createdLine)
		}
	case m.created >= 0:
		lines = slices.Insert(lines, m.created+1, modifiedLine)
	case m.tags >= 0:
		lines = slices.Insert(lines, m.tags, createdLine, modifiedLine)
	default:
		if last := len(lines) - 1; lines[last] == "" {
			lines = lines[:last]
		} else {
			lines[last] = strings.TrimSuffix(lines[last], "\r") + cr
		}
		// End with a newline, so text appended later starts its own line.
		lines = append(lines, cr, createdLine, modifiedLine, "")
	}
	return strings.Join(lines, "\n")
}

// AlignModified gives every version of a note the latest modified: time found
// in any of them. Each save rewrites that line, so without this, two machines
// editing different paragraphs of one note always conflict in Git.
func AlignModified(versions ...string) []string {
	var latest time.Time
	for _, v := range versions {
		if t := metadata(strings.Split(v, "\n")).modifiedAt; t.After(latest) {
			latest = t
		}
	}
	out := slices.Clone(versions)
	for i, v := range out {
		lines := strings.Split(v, "\n")
		m := metadata(lines)
		if m.modified < 0 {
			continue
		}
		cr := ""
		if strings.HasSuffix(lines[m.modified], "\r") {
			cr = "\r"
		}
		lines[m.modified] = "modified: " + latest.Format(MetaTimeLayout) + cr
		out[i] = strings.Join(lines, "\n")
	}
	return out
}

// SearchText is the content as full-text search should see it: without the
// ID comment and timestamps, whose words would match every note.
func SearchText(content string) string {
	lines := strings.Split(WithoutID(content), "\n")
	m := metadata(lines)
	if m.created >= 0 {
		lines[m.created] = ""
	}
	if m.modified >= 0 {
		lines[m.modified] = ""
	}
	if m.tags >= 0 {
		lines[m.tags] = strings.TrimPrefix(lines[m.tags], "tags:")
	}
	return strings.Join(lines, "\n")
}
