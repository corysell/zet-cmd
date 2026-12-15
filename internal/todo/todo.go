package todo

import (
	"bufio"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/corysell/zet-cmd/pkg/fs"
)

// State represents a todo item's completion status.
type State int

const (
	Pending State = iota
	Done
	Cancelled
)

// Item is a single todo entry with text, state, and optional metadata.
type Item struct {
	Text  string
	State State
	Meta  string // e.g. @done(2026-04-08 10:00), preserved on save
}

// Project groups todo items under a named heading.
type Project struct {
	Name  string
	Items []*Item
}

// File represents a parsed todo.md file as a list of projects.
type File struct {
	Projects []*Project
	original []byte
	initial  string
}

var reMeta = regexp.MustCompile(`\s*@(?:done|cancelled)\([^)]*\)\s*$`)

// Parse reads a todo.md file into a File. Supports both the [ ]/[x]/[-]
// format and the Todo+ ☐/✔/✘ format so old files still load correctly.
func Parse(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}

	f := &File{original: data}
	var current *Project

	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	for scanner.Scan() {
		line := scanner.Text()
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		// Project header: not indented, ends with colon
		indented := strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
		if !indented && strings.HasSuffix(trimmed, ":") {
			name := strings.TrimSuffix(trimmed, ":")
			current = &Project{Name: name}
			f.Projects = append(f.Projects, current)
			continue
		}

		// Item: indented line
		if indented {
			if current == nil {
				current = &Project{}
				f.Projects = append(f.Projects, current)
			}
			current.Items = append(current.Items, parseItem(trimmed))
			continue
		}
		return nil, fmt.Errorf("unsupported line in %s, refusing to overwrite: %q", path, line)
	}

	f.initial = f.render()
	return f, scanner.Err()
}

func parseItem(s string) *Item {
	item := &Item{}
	if s == "[ ]" || s == "[x]" || s == "[-]" {
		s += " "
	}
	switch {
	case strings.HasPrefix(s, "[ ] "):
		item.State = Pending
		s = s[4:]
	case strings.HasPrefix(s, "[x] "), strings.HasPrefix(s, "[X] "):
		item.State = Done
		s = s[4:]
	case strings.HasPrefix(s, "[-] "):
		item.State = Cancelled
		s = s[4:]
	// Legacy Todo+ glyphs
	case strings.HasPrefix(s, "☐ "):
		item.State = Pending
		s = s[len("☐ "):]
	case strings.HasPrefix(s, "✔ "):
		item.State = Done
		s = s[len("✔ "):]
	case strings.HasPrefix(s, "✘ "):
		item.State = Cancelled
		s = s[len("✘ "):]
	default:
		item.State = Pending
	}

	if m := reMeta.FindString(s); m != "" {
		item.Meta = strings.TrimSpace(m)
		s = reMeta.ReplaceAllString(s, "")
	}

	item.Text = strings.TrimSpace(s)
	return item
}

// Write serializes the file back to disk in [ ]/[x]/[-] format.
func (f *File) Write(path string) error {
	text := f.render()
	if text == f.initial {
		return nil
	}
	return fs.Apply([]fs.Change{{Path: path, Before: f.original, After: []byte(text)}}, func() error { return nil })
}

func (f *File) render() string {
	var sb strings.Builder
	for i, proj := range f.Projects {
		if i > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString(proj.Name + ":\n")
		for _, item := range proj.Items {
			sb.WriteString("\t" + item.format() + "\n")
		}
	}
	return sb.String()
}

func (item *Item) format() string {
	var marker string
	switch item.State {
	case Done:
		marker = "[x]"
	case Cancelled:
		marker = "[-]"
	default:
		marker = "[ ]"
	}
	s := marker + " " + item.Text
	if item.Meta != "" {
		s += " " + item.Meta
	}
	return s
}

// Timestamp returns the current time as "YYYY-MM-DD HH:MM" for @done/@cancelled tags.
func Timestamp() string {
	return time.Now().Format("2006-01-02 15:04")
}
