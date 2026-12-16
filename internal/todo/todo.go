package todo

import (
	"bytes"
	"errors"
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
// The TUI edits Text, State and Meta directly; Write only rewrites the
// parts of the item's own line that actually differ from what was parsed.
type Item struct {
	Text  string
	State State
	Meta  string // e.g. @done(2026-04-08 10:00), preserved on save

	line *line
	proj *Project

	// What was parsed, so an untouched item renders byte-for-byte as read.
	indent    string // leading whitespace, reused when the line is rewritten
	marker    string // "[ ]", "[x]", "☐", ...
	body      string // raw text between marker and meta, spacing included
	meta      string // raw trailing @done(...)/@cancelled(...) incl. whitespace
	origState State
	origText  string
	origMeta  string
	glyph     bool // Todo+ ☐/✔/✘ markers rather than [ ]/[x]/[-]
}

// Project groups todo items under a named heading. Items lists every task
// line in the project's section, nested ones included, in file order.
type Project struct {
	Name  string
	Items []*Item

	line     *line // nil for tasks that appear before any header
	origName string
}

// File represents a parsed todo.md file as a list of projects.
//
// The file is kept as its raw lines so that anything the TUI does not model
// (sub-projects, nested tasks, note lines, blank lines, CRLF, a missing final
// newline) survives a save untouched. Projects and Items are a view over
// those lines and are recomputed after every structural edit.
type File struct {
	Projects []*Project

	lines    []*line
	original []byte
	eol      string   // line ending used for lines the TUI adds
	implicit *Project // holds tasks that appear before the first header
}

type line struct {
	text string // without the line ending
	eol  string // "\n", "\r\n", or "" for a final line without newline
	item *Item
	proj *Project
}

var reMeta = regexp.MustCompile(`\s*@(?:done|cancelled)\([^)]*\)\s*$`)

// Parse reads a todo.md file into a File. Supports both the [ ]/[x]/[-]
// format and the Todo+ ☐/✔/✘ format so old files still load correctly.
func Parse(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	f := &File{original: data, eol: "\n"}
	if bytes.Contains(data, []byte("\r\n")) {
		f.eol = "\r\n"
	}
	rest := string(data)
	for rest != "" {
		l := &line{}
		if i := strings.IndexByte(rest, '\n'); i >= 0 {
			l.text, l.eol, rest = rest[:i], "\n", rest[i+1:]
			if strings.HasSuffix(l.text, "\r") {
				l.text, l.eol = l.text[:len(l.text)-1], "\r\n"
			}
		} else {
			l.text, rest = rest, ""
		}
		trimmed := strings.TrimSpace(l.text)
		switch {
		case trimmed == "":
		case !indented(l.text) && strings.HasSuffix(trimmed, ":"):
			name := strings.TrimSuffix(trimmed, ":")
			l.proj = &Project{Name: name, origName: name, line: l}
		case indented(l.text):
			// Only checkbox lines become items. Sub-project headers and note
			// lines stay as plain text the TUI never rewrites.
			l.item = parseTask(l.text)
		default:
			return nil, fmt.Errorf("unsupported line in %s, refusing to overwrite: %q", path, l.text)
		}
		if l.item != nil {
			l.item.line = l
		}
		f.lines = append(f.lines, l)
	}
	f.reindex()
	return f, nil
}

func indented(s string) bool {
	return strings.HasPrefix(s, " ") || strings.HasPrefix(s, "\t")
}

// width measures indentation so nesting can be compared; a tab counts as
// four columns, which is only ambiguous for files that mix tabs and spaces.
func width(s string) int {
	n := 0
	for _, r := range s {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

var markers = []struct {
	text  string
	state State
	glyph bool
}{
	{"[ ]", Pending, false}, {"[x]", Done, false}, {"[X]", Done, false}, {"[-]", Cancelled, false},
	{"☐", Pending, true}, {"✔", Done, true}, {"✘", Cancelled, true},
}

// parseTask returns nil when s is not a checkbox line.
func parseTask(s string) *Item {
	rest := strings.TrimLeft(s, " \t")
	for _, m := range markers {
		if rest != m.text && !strings.HasPrefix(rest, m.text+" ") && !strings.HasPrefix(rest, m.text+"\t") {
			continue
		}
		item := &Item{
			State:  m.state,
			indent: s[:len(s)-len(rest)],
			marker: m.text,
			glyph:  m.glyph,
		}
		tail := rest[len(m.text):]
		item.meta = reMeta.FindString(tail)
		item.body = tail[:len(tail)-len(item.meta)]
		item.Text = strings.TrimSpace(item.body)
		item.Meta = strings.TrimSpace(item.meta)
		item.origState, item.origText, item.origMeta = item.State, item.Text, item.Meta
		return item
	}
	return nil
}

func markerFor(state State, glyph bool) string {
	switch {
	case state == Done && glyph:
		return "✔"
	case state == Done:
		return "[x]"
	case state == Cancelled && glyph:
		return "✘"
	case state == Cancelled:
		return "[-]"
	case glyph:
		return "☐"
	default:
		return "[ ]"
	}
}

// render rebuilds the item's line, reusing every parsed byte whose value the
// user did not change, so toggling only touches the marker and meta.
func (item *Item) render() string {
	marker := item.marker
	if item.State != item.origState {
		marker = markerFor(item.State, item.glyph)
	}
	body := item.body
	if item.Text != item.origText {
		body = " " + item.Text
	}
	meta := item.meta
	if item.Meta != item.origMeta {
		meta = ""
		if item.Meta != "" {
			meta = " " + item.Meta
		}
	}
	return item.indent + marker + body + meta
}

func (l *line) render() string {
	switch {
	case l.item != nil:
		return l.item.render()
	case l.proj != nil && l.proj.Name != l.proj.origName:
		return l.proj.Name + ":"
	}
	return l.text
}

// Bytes returns the file content as it would be written.
func (f *File) Bytes() []byte {
	var b bytes.Buffer
	for _, l := range f.lines {
		b.WriteString(l.render())
		b.WriteString(l.eol)
	}
	return b.Bytes()
}

// Write saves the file if the TUI changed anything. If todo.md changed on
// disk since it was parsed, the TUI's version goes to a sibling
// todo.md.zet-conflict-<timestamp> file instead, so neither side is lost.
func (f *File) Write(path string) error {
	out := f.Bytes()
	if bytes.Equal(out, f.original) {
		return nil
	}
	err := fs.Apply([]fs.Change{{Path: path, Before: f.original, After: out}}, func() error { return nil })
	if err == nil {
		f.original = out
		return nil
	}
	conflict, saveErr := saveConflict(path, out)
	if saveErr != nil {
		return errors.Join(err, fmt.Errorf("could not save todo edits elsewhere: %w", saveErr))
	}
	return fmt.Errorf("%s was not updated (%w); your todo edits were saved to %s, merge them by hand", path, err, conflict)
}

func saveConflict(path string, data []byte) (string, error) {
	base := path + ".zet-conflict-" + time.Now().Format("20060102-150405")
	name := base
	for i := 1; ; i++ {
		err := fs.WriteNew(name, data)
		if err == nil {
			return name, nil
		}
		if !errors.Is(err, os.ErrExist) || i > 100 {
			return "", err
		}
		name = fmt.Sprintf("%s-%d", base, i)
	}
}

// reindex rebuilds Projects and Items from the lines, keeping pointers stable.
func (f *File) reindex() {
	f.Projects = nil
	var current *Project
	for _, l := range f.lines {
		switch {
		case l.proj != nil:
			current = l.proj
			current.Items = nil
			f.Projects = append(f.Projects, current)
		case l.item != nil:
			if current == nil {
				if f.implicit == nil {
					f.implicit = &Project{}
				}
				current = f.implicit
				current.Items = nil
				f.Projects = append(f.Projects, current)
			}
			l.item.proj = current
			current.Items = append(current.Items, l.item)
		}
	}
}

func (f *File) index(l *line) int {
	for i, x := range f.lines {
		if x == l {
			return i
		}
	}
	return -1
}

// block returns the line range owned by the item at line i: the item plus
// the following lines nested deeper than it (child tasks, notes). Blank
// lines inside are kept, trailing blank lines are left to the parent.
func (f *File) block(i int) (start, end int) {
	w := width(f.lines[i].text)
	end = i + 1
	for j := i + 1; j < len(f.lines); j++ {
		t := f.lines[j].text
		if strings.TrimSpace(t) == "" {
			continue
		}
		if width(t) <= w {
			break
		}
		end = j + 1
	}
	return i, end
}

// section returns the line range of project p: its header up to the next
// top-level header.
func (f *File) section(p *Project) (start, end int) {
	start = 0
	if p.line != nil {
		start = f.index(p.line)
	} else if len(p.Items) > 0 {
		start = f.index(p.Items[0].line)
	}
	end = len(f.lines)
	for j := start + 1; j < len(f.lines); j++ {
		if f.lines[j].proj != nil {
			end = j
			break
		}
	}
	return start, end
}

// cut removes lines [s,e) and returns them. A final line without a newline
// stays without one, so the file's "no trailing newline" shape survives.
func (f *File) cut(s, e int) []*line {
	out := append([]*line(nil), f.lines[s:e]...)
	f.lines = append(f.lines[:s], f.lines[e:]...)
	if last := out[len(out)-1]; last.eol == "" {
		last.eol = f.eol
		if len(f.lines) > 0 && e == len(f.lines)+len(out) {
			f.lines[len(f.lines)-1].eol = ""
		}
	}
	return out
}

// insert puts ls before index at; inserting at the end of a file that has no
// final newline moves the missing newline to the new last line.
func (f *File) insert(at int, ls []*line) {
	for _, l := range ls {
		if l.eol == "" {
			l.eol = f.eol
		}
	}
	if at == len(f.lines) && at > 0 && f.lines[at-1].eol == "" {
		f.lines[at-1].eol = f.eol
		ls[len(ls)-1].eol = ""
	}
	f.lines = append(f.lines[:at], append(ls, f.lines[at:]...)...)
}

// itemIndent picks the indent for tasks added to p: its shallowest existing
// task, else the shallowest task anywhere, else a tab.
func (f *File) itemIndent(p *Project) string {
	best := ""
	pick := func(items []*Item) {
		for _, it := range items {
			if best == "" || width(it.indent) < width(best) {
				best = it.indent
			}
		}
	}
	if p != nil {
		pick(p.Items)
	}
	if best == "" {
		for _, q := range f.Projects {
			pick(q.Items)
		}
	}
	if best == "" {
		best = "\t"
	}
	return best
}

// AddItem inserts a new pending task into p after the block of `after`
// (with the same indent), or right below the header when after is nil.
func (f *File) AddItem(p *Project, after *Item, text string) *Item {
	item := &Item{Text: text, origText: text, body: " " + text, marker: "[ ]"}
	at := 0
	if after != nil {
		_, at = f.block(f.index(after.line))
		item.indent, item.glyph = after.indent, after.glyph
	} else {
		if p.line != nil {
			at = f.index(p.line) + 1
		} else if len(p.Items) > 0 {
			at = f.index(p.Items[0].line)
		}
		item.indent = f.itemIndent(p)
		if len(p.Items) > 0 {
			item.glyph = p.Items[0].glyph
		}
	}
	item.marker = markerFor(Pending, item.glyph)
	l := &line{text: item.render(), item: item}
	item.line = l
	f.insert(at, []*line{l})
	f.reindex()
	return item
}

// AddProject adds an empty project before the Archive project (or at the
// end), separated by a blank line like the template.
func (f *File) AddProject(name string) *Project {
	p := &Project{Name: name, origName: name}
	header := &line{text: name + ":", proj: p}
	p.line = header
	if archive := f.project("Archive"); archive != nil && archive.line != nil {
		f.insert(f.index(archive.line), []*line{header, {}})
	} else {
		ls := []*line{header}
		if n := len(f.lines); n > 0 && strings.TrimSpace(f.lines[n-1].text) != "" {
			ls = []*line{{}, header}
		}
		f.insert(len(f.lines), ls)
	}
	f.reindex()
	return p
}

// RenameProject renames p. Tasks above the first header get a header line
// of their own so the new name is actually saved.
func (f *File) RenameProject(p *Project, name string) {
	p.Name = name
	if p.line == nil && len(p.Items) > 0 {
		p.origName = name
		p.line = &line{text: name + ":", proj: p}
		f.insert(f.index(p.Items[0].line), []*line{p.line})
		f.implicit = nil
		f.reindex()
	}
}

// depth counts the task lines item is nested under, for display only.
func (f *File) depth(item *Item) int {
	d, w := 0, width(item.indent)
	for i := f.index(item.line) - 1; i >= 0 && w > 0; i-- {
		l := f.lines[i]
		if l.proj != nil {
			break
		}
		if l.item != nil && width(l.item.indent) < w {
			d++
			w = width(l.item.indent)
		}
	}
	return d
}

func (f *File) project(name string) *Project {
	for _, p := range f.Projects {
		if p.Name == name {
			return p
		}
	}
	return nil
}

// DeleteItem removes the item together with its nested lines.
func (f *File) DeleteItem(item *Item) {
	if i := f.index(item.line); i >= 0 {
		f.cut(f.block(i))
		f.reindex()
	}
}

// DeleteProject removes the project's whole section.
func (f *File) DeleteProject(p *Project) {
	if p.line == nil && len(p.Items) == 0 {
		return
	}
	f.cut(f.section(p))
	if p == f.implicit {
		f.implicit = nil
	}
	f.reindex()
}

// MoveUp swaps the item's block with the previous sibling's block (same
// indent, same parent). It reports false when there is no such sibling.
func (f *File) MoveUp(item *Item) bool {
	i := f.index(item.line)
	if i < 0 {
		return false
	}
	w := width(item.indent)
	for k := i - 1; k >= 0; k-- {
		l := f.lines[k]
		if strings.TrimSpace(l.text) == "" || width(l.text) > w {
			continue
		}
		if l.item == nil || width(l.text) != w {
			return false
		}
		ps, pe := f.block(k)
		_, e := f.block(i)
		var moved []*line
		moved = append(moved, f.lines[i:e]...)
		moved = append(moved, f.lines[pe:i]...)
		moved = append(moved, f.lines[ps:pe]...)
		f.swapEOL(e, moved)
		copy(f.lines[ps:e], moved)
		f.reindex()
		return true
	}
	return false
}

// swapEOL keeps a missing final newline at the end of the file when lines
// ending at index e get reordered.
func (f *File) swapEOL(e int, moved []*line) {
	if e != len(f.lines) {
		return
	}
	for _, l := range moved {
		if l.eol == "" {
			l.eol = f.eol
			moved[len(moved)-1].eol = ""
			return
		}
	}
}

// MoveDown swaps the item's block with the next sibling's block.
func (f *File) MoveDown(item *Item) bool {
	i := f.index(item.line)
	if i < 0 {
		return false
	}
	_, e := f.block(i)
	for k := e; k < len(f.lines); k++ {
		l := f.lines[k]
		if strings.TrimSpace(l.text) == "" {
			continue
		}
		if l.item == nil || width(l.text) != width(item.indent) {
			return false
		}
		return f.MoveUp(l.item)
	}
	return false
}

// MoveToProject moves the item's block to the end of project dst,
// re-indenting it to dst's task level.
func (f *File) MoveToProject(item *Item, dst *Project) {
	if item.proj == dst {
		return
	}
	i := f.index(item.line)
	if i < 0 {
		return
	}
	from, to := item.indent, f.itemIndent(dst)
	ls := f.cut(f.block(i))
	f.reindex()
	reindent := true
	for _, l := range ls {
		if strings.TrimSpace(l.text) != "" && !strings.HasPrefix(l.text, from) {
			reindent = false
		}
	}
	if reindent && from != to {
		for _, l := range ls {
			if strings.TrimSpace(l.text) != "" {
				l.text = to + l.text[len(from):]
			}
			if l.item != nil {
				l.item.indent = to + l.item.indent[len(from):]
			}
		}
	}
	// Append after the section's last non-blank line so blank separators
	// stay between this project and the next.
	s, e := f.section(dst)
	at := e
	for at > s+1 && strings.TrimSpace(f.lines[at-1].text) == "" {
		at--
	}
	if dst.line == nil && len(dst.Items) == 0 {
		at = 0
	}
	f.insert(at, ls)
	f.reindex()
}

// ArchiveDone moves every done task outside Archive into Archive, creating
// that project if needed. Nested lines travel with their task.
func (f *File) ArchiveDone() {
	archive := f.project("Archive")
	if archive == nil {
		archive = f.AddProject("Archive")
	}
	var done []*Item
	for _, p := range f.Projects {
		if p == archive {
			continue
		}
		for _, it := range p.Items {
			if it.State == Done {
				done = append(done, it)
			}
		}
	}
	for _, it := range done {
		// A done child already travelled with its done parent.
		if it.proj != archive {
			f.MoveToProject(it, archive)
		}
	}
}

// Timestamp returns the current time as "YYYY-MM-DD HH:MM" for @done/@cancelled tags.
func Timestamp() string {
	return time.Now().Format("2006-01-02 15:04")
}
