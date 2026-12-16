package todo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

const nested = "Work:\n\t[ ] parent @critical\n\t\t[ ] child\n\t\tA plain note line\n\tSub project:\n\t\t[x] done @done(2026-01-02 10:00)\n\nArchive:\n"

var roundTrip = []struct {
	name, in string
	want     string // the item text to toggle
}{
	{"nested projects and notes", nested, "child"},
	{"crlf", strings.ReplaceAll(nested, "\n", "\r\n"), "parent @critical"},
	{"todo+ glyphs", "Home:\n  ☐ buy milk @low\n  ✔ call mum @done(26-01-01 09:00)\n  ✘ old thing @cancelled(26-01-01)\n    note under it\n", "buy milk @low"},
	{"mixed markers", "A:\n\t[ ] one\n\t[X] two\n\t[-] three\n\t☐ four\n", "four"},
	{"no trailing newline", "A:\n\t[ ] one\n\t[ ] two", "two"},
	{"blank lines and odd spacing", "\n\nA:\n\n\t[ ]   spaced   text  \n\n\n\t[x]\n\nB:\n\t[ ] b\n\n\n", "spaced   text"},
	{"tasks before any header", "\t[ ] orphan\nA:\n\t[ ] a\n", "orphan"},
	{"bare markers", "A:\n\t[ ]\n\t[x] x\n", ""},
}

func parseString(t *testing.T, data string) (*File, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "todo.md")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	f, err := Parse(path)
	if err != nil {
		t.Fatal(err)
	}
	return f, path
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func find(t *testing.T, f *File, text string) *Item {
	t.Helper()
	for _, p := range f.Projects {
		for _, it := range p.Items {
			if it.Text == text {
				return it
			}
		}
	}
	t.Fatalf("no item %q", text)
	return nil
}

// diffLines returns the indexes of lines that differ; both inputs must have
// the same number of lines.
func diffLines(t *testing.T, a, b string) []int {
	t.Helper()
	al, bl := strings.SplitAfter(a, "\n"), strings.SplitAfter(b, "\n")
	if len(al) != len(bl) {
		t.Fatalf("line count changed: %q -> %q", a, b)
	}
	var out []int
	for i := range al {
		if al[i] != bl[i] {
			out = append(out, i)
		}
	}
	return out
}

func TestRoundTripUnchanged(t *testing.T) {
	for _, tc := range roundTrip {
		t.Run(tc.name, func(t *testing.T) {
			f, path := parseString(t, tc.in)
			if got := string(f.Bytes()); got != tc.in {
				t.Fatalf("render changed bytes:\n%q\n%q", tc.in, got)
			}
			if err := f.Write(path); err != nil {
				t.Fatal(err)
			}
			if got := read(t, path); got != tc.in {
				t.Fatalf("write changed bytes: %q", got)
			}
		})
	}
}

func TestRoundTripToggleOneLine(t *testing.T) {
	for _, tc := range roundTrip {
		t.Run(tc.name, func(t *testing.T) {
			f, path := parseString(t, tc.in)
			item := find(t, f, tc.want)
			// The same transitions the TUI makes on space / x.
			if item.State == Done {
				item.State, item.Meta = Pending, ""
			} else {
				item.State, item.Meta = Done, "@done(2026-12-16 12:00)"
			}
			if err := f.Write(path); err != nil {
				t.Fatal(err)
			}
			got := read(t, path)
			d := diffLines(t, tc.in, got)
			if len(d) != 1 {
				t.Fatalf("want exactly one changed line, got %v:\n%q", d, got)
			}
			changed := strings.SplitAfter(got, "\n")[d[0]]
			orig := strings.SplitAfter(tc.in, "\n")[d[0]]
			if lead := orig[:len(orig)-len(strings.TrimLeft(orig, " \t"))]; !strings.HasPrefix(changed, lead) {
				t.Fatalf("indent lost: %q -> %q", orig, changed)
			}
			if strings.HasSuffix(orig, "\r\n") != strings.HasSuffix(changed, "\r\n") {
				t.Fatalf("line ending changed: %q -> %q", orig, changed)
			}
			// Toggling back restores the original bytes exactly.
			f2, _ := parseString(t, got)
			it2 := find(t, f2, tc.want)
			if it2.State == item.origState {
				t.Fatalf("state not saved: %q", changed)
			}
			item.State, item.Meta = item.origState, item.origMeta
			if string(f.Bytes()) != tc.in {
				t.Fatalf("toggle back is not the original: %q", f.Bytes())
			}
		})
	}
}

func TestToggleKeepsMarkerStyle(t *testing.T) {
	f, _ := parseString(t, "A:\n  ☐ glyph\n\t[ ] box\n")
	find(t, f, "glyph").State = Done
	find(t, f, "box").State = Cancelled
	if got, want := string(f.Bytes()), "A:\n  ✔ glyph\n\t[-] box\n"; got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

func TestNestedStructureSurvivesToggle(t *testing.T) {
	// The exact case from the audit: this used to flatten every line.
	f, path := parseString(t, nested)
	f.Projects[0].Items[0].State = Done
	if err := f.Write(path); err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(nested, "\t[ ] parent", "\t[x] parent", 1)
	if got := read(t, path); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}

func TestWriteConflictKeepsBoth(t *testing.T) {
	f, path := parseString(t, nested)
	find(t, f, "child").State = Done
	tuiResult := string(f.Bytes())
	external := nested + "\t[ ] added in another editor\n"
	if err := os.WriteFile(path, []byte(external), 0600); err != nil {
		t.Fatal(err)
	}
	err := f.Write(path)
	if err == nil {
		t.Fatal("concurrent edit overwritten")
	}
	if got := read(t, path); got != external {
		t.Fatalf("original file touched: %q", got)
	}
	matches, _ := filepath.Glob(path + ".zet-conflict-*")
	if len(matches) != 1 {
		t.Fatalf("want one conflict file, got %v", matches)
	}
	if !strings.Contains(err.Error(), matches[0]) {
		t.Fatalf("error does not name the conflict file: %v", err)
	}
	if got := read(t, matches[0]); got != tuiResult {
		t.Fatalf("conflict file has %q, want %q", got, tuiResult)
	}
	// A second conflict in the same second must not clobber the first.
	if err := f.Write(path); err == nil {
		t.Fatal("second conflict not reported")
	}
	if matches, _ = filepath.Glob(path + ".zet-conflict-*"); len(matches) != 2 {
		t.Fatalf("want two conflict files, got %v", matches)
	}
}

func TestMutationsLeaveOtherLines(t *testing.T) {
	cases := []struct {
		name string
		in   string
		do   func(t *testing.T, f *File)
		want string
	}{
		{"delete item takes its children", nested, func(t *testing.T, f *File) { f.DeleteItem(find(t, f, "parent @critical")) },
			"Work:\n\tSub project:\n\t\t[x] done @done(2026-01-02 10:00)\n\nArchive:\n"},
		{"delete nested item only", nested, func(t *testing.T, f *File) { f.DeleteItem(find(t, f, "child")) },
			"Work:\n\t[ ] parent @critical\n\t\tA plain note line\n\tSub project:\n\t\t[x] done @done(2026-01-02 10:00)\n\nArchive:\n"},
		{"add after nested item", nested, func(t *testing.T, f *File) { f.AddItem(f.Projects[0], find(t, f, "child"), "new") },
			// The note is child's sibling, not nested under it, so it stays below.
			"Work:\n\t[ ] parent @critical\n\t\t[ ] child\n\t\t[ ] new\n\t\tA plain note line\n\tSub project:\n\t\t[x] done @done(2026-01-02 10:00)\n\nArchive:\n"},
		{"add at top of project", nested, func(t *testing.T, f *File) { f.AddItem(f.Projects[0], nil, "first") },
			"Work:\n\t[ ] first\n" + nested[len("Work:\n"):]},
		{"add keeps crlf and glyphs", "A:\r\n  ☐ a\r\n", func(t *testing.T, f *File) { f.AddItem(f.Projects[0], find(t, f, "a"), "b") },
			"A:\r\n  ☐ a\r\n  ☐ b\r\n"},
		{"add at end without newline", "A:\n\t[ ] a", func(t *testing.T, f *File) { f.AddItem(f.Projects[0], find(t, f, "a"), "b") },
			"A:\n\t[ ] a\n\t[ ] b"},
		{"add project before archive", nested, func(t *testing.T, f *File) { f.AddProject("New") },
			strings.Replace(nested, "Archive:", "New:\n\nArchive:", 1)},
		{"add project at end", "A:\n\t[ ] a", func(t *testing.T, f *File) { f.AddProject("B") },
			"A:\n\t[ ] a\n\nB:"},
		{"move up swaps whole blocks", "A:\n\t[ ] one\n\t\tnote one\n\n\t[ ] two\n\t\t[ ] two child\nB:\n", func(t *testing.T, f *File) {
			if !f.MoveUp(find(t, f, "two")) {
				t.Fatal("no move")
			}
		}, "A:\n\t[ ] two\n\t\t[ ] two child\n\n\t[ ] one\n\t\tnote one\nB:\n"},
		{"move down at end without newline", "A:\n\t[ ] one\n\t[ ] two", func(t *testing.T, f *File) {
			if !f.MoveDown(find(t, f, "one")) {
				t.Fatal("no move")
			}
		}, "A:\n\t[ ] two\n\t[ ] one"},
		{"move up stops at parent", nested, func(t *testing.T, f *File) {
			if f.MoveUp(find(t, f, "child")) {
				t.Fatal("moved out of parent")
			}
		}, nested},
		{"move to project reindents block", "A:\n  [ ] a\n    note\n  [ ] keep\n\nB:\n\t[ ] b\n\nC:\n", func(t *testing.T, f *File) {
			f.MoveToProject(find(t, f, "a"), f.Projects[1])
		}, "A:\n  [ ] keep\n\nB:\n\t[ ] b\n\t[ ] a\n\t  note\n\nC:\n"},
		{"archive done", "A:\n\t[x] d1\n\t\tdetail\n\t[ ] p\n\t\t[x] nested done\n\nArchive:\n\t[x] old\n", func(t *testing.T, f *File) { f.ArchiveDone() },
			"A:\n\t[ ] p\n\nArchive:\n\t[x] old\n\t[x] d1\n\t\tdetail\n\t[x] nested done\n"},
		{"archive creates project", "A:\n\t[x] d\n\t[ ] p\n", func(t *testing.T, f *File) { f.ArchiveDone() },
			"A:\n\t[ ] p\n\nArchive:\n\t[x] d\n"},
		{"rename project", nested, func(t *testing.T, f *File) { f.RenameProject(f.Projects[0], "Job") },
			"Job:" + nested[len("Work:"):]},
		{"rename headerless project", "\t[ ] orphan\nA:\n", func(t *testing.T, f *File) { f.RenameProject(f.Projects[0], "Inbox") },
			"Inbox:\n\t[ ] orphan\nA:\n"},
		{"delete project section", nested, func(t *testing.T, f *File) { f.DeleteProject(f.Projects[0]) }, "Archive:\n"},
		{"edit text keeps meta", nested, func(t *testing.T, f *File) { find(t, f, "done").Text = "finished" },
			strings.Replace(nested, "[x] done @done", "[x] finished @done", 1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f, path := parseString(t, tc.in)
			tc.do(t, f)
			if err := f.Write(path); err != nil {
				t.Fatal(err)
			}
			if got := read(t, path); got != tc.want {
				t.Fatalf("got  %q\nwant %q", got, tc.want)
			}
			// The written file must parse again to the same bytes.
			f2, _ := parseString(t, tc.want)
			if string(f2.Bytes()) != tc.want {
				t.Fatal("result does not round-trip")
			}
		})
	}
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case " ":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

// Drives the real TUI model through its key bindings and checks that only
// the lines those keys target change.
func TestTUIKeysKeepStructure(t *testing.T) {
	f, path := parseString(t, nested)
	m := newModel(f, path)
	press := func(keys ...string) {
		for _, k := range keys {
			m.Update(key(k))
		}
	}
	m.focus(find(t, f, "child"))
	press("x") // cancel child
	m.focus(find(t, f, "done"))
	press(" ") // un-done
	m.focus(find(t, f, "parent @critical"))
	press("n")
	for _, r := range "added" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	press("enter")
	if err := f.Write(path); err != nil {
		t.Fatal(err)
	}
	got := read(t, path)
	cancelled := find(t, f, "child").Meta
	want := "Work:\n\t[ ] parent @critical\n\t\t[-] child " + cancelled + "\n\t\tA plain note line\n\t[ ] added\n\tSub project:\n\t\t[ ] done\n\nArchive:\n"
	if got != want {
		t.Fatalf("got  %q\nwant %q", got, want)
	}

	// Delete the added item again via D, then archive with A.
	m.focus(find(t, f, "added"))
	press("D")
	m.focus(find(t, f, "parent @critical"))
	press(" ", "A")
	got = string(f.Bytes())
	if !strings.HasPrefix(got, "Work:\n\tSub project:\n\t\t[ ] done\n\nArchive:\n\t[x] parent @critical @done(") ||
		!strings.HasSuffix(got, "\n\t\t[-] child "+cancelled+"\n\t\tA plain note line\n") {
		t.Fatalf("archive result: %q", got)
	}
}
