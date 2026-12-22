package todo

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func openTUI(t *testing.T, data string, height int) (*model, func(keys ...string)) {
	t.Helper()
	f, path := parseString(t, data)
	m := newModel(f, path)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: height})
	return m, func(keys ...string) {
		for _, k := range keys {
			m.Update(key(k))
		}
	}
}

func TestEditKeepsLongItem(t *testing.T) {
	long := strings.Repeat("a", 250)
	m, press := openTUI(t, "Todo:\n\t[ ] "+long+"\n", 24)
	press("e", "enter")
	if got := m.file.Projects[0].Items[0].Text; got != long {
		t.Fatalf("item cut to %d characters", len(got))
	}
}

func TestCancelledIsNotPending(t *testing.T) {
	m, _ := openTUI(t, "Todo:\n\t[-] dropped\n\t[ ] real\n\t[x] finished\nArchive:\n\t[x] old\n", 24)
	if pending, done := m.counts(); pending != 1 || done != 1 {
		t.Fatal(pending, done)
	}
}

func TestDeleteProjectAsksFirst(t *testing.T) {
	const data = "Todo:\n\t[ ] a\nArchive:\n"
	m, press := openTUI(t, data, 24)
	m.cursor = 0
	press("D")
	if !strings.Contains(m.View(), `delete "Todo" and its 1 items?`) {
		t.Fatal(m.View())
	}
	press("n")
	if got := string(m.file.Bytes()); got != data {
		t.Fatalf("deleted without confirmation: %q", got)
	}
	press("D", "y")
	if got := string(m.file.Bytes()); got != "Archive:\n" {
		t.Fatalf("%q", got)
	}
}

func TestCtrlCOnlyCancelsInput(t *testing.T) {
	m, press := openTUI(t, "Todo:\n\t[ ] a\n", 24)
	press("e")
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC}); m.mode != modeNormal || cmd != nil {
		t.Fatal("still editing")
	}
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC}); cmd == nil {
		t.Fatal("ctrl+c did not quit")
	}
}

// The terminal shows only the last lines of a view that is too tall, so the
// view itself has to fit and contain the cursor.
func TestCursorStaysVisible(t *testing.T) {
	var data strings.Builder
	for p := range 3 {
		fmt.Fprintf(&data, "Project %d:\n", p)
		for i := range 20 {
			fmt.Fprintf(&data, "\t[ ] task-%d-%d.\n", p, i)
		}
	}
	for _, height := range []int{5, 12, 24, 200} {
		m, press := openTUI(t, data.String(), height)
		visit := func() {
			t.Helper()
			view := m.View()
			if n := strings.Count(view, "\n") + 1; n > max(height, 8) {
				t.Fatalf("view has %d lines in a terminal of %d", n, height)
			}
			if _, item, ok := m.currentItem(); ok && !strings.Contains(view, item.Text) {
				t.Fatalf("height %d: %s is off screen", height, item.Text)
			}
		}
		for range m.rows {
			press("j")
			visit()
		}
		for range m.rows {
			press("k")
			visit()
		}
	}
}
