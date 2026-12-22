package todo

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ── Palette (Tokyo Night) ────────────────────────────────────────────────────

var (
	clrCyan   = lipgloss.Color("#7DCFFF")
	clrFg     = lipgloss.Color("#C0CAF5")
	clrMuted  = lipgloss.Color("#565F89")
	clrDim    = lipgloss.Color("#414868")
	clrYellow = lipgloss.Color("#E0AF68")
	clrSel    = lipgloss.Color("#1F2335")
	clrBorder = lipgloss.Color("#3B4261")
	clrGreen  = lipgloss.Color("#9ECE6A")

	styleTitle      = lipgloss.NewStyle().Bold(true).Foreground(clrCyan)
	styleCount      = lipgloss.NewStyle().Foreground(clrMuted)
	styleBorder     = lipgloss.NewStyle().Foreground(clrBorder)
	styleProject    = lipgloss.NewStyle().Bold(true).Foreground(clrCyan)
	styleFoldIcon   = lipgloss.NewStyle().Foreground(clrMuted)
	stylePending    = lipgloss.NewStyle().Foreground(clrFg)
	styleDone       = lipgloss.NewStyle().Foreground(clrMuted)
	styleCancelled  = lipgloss.NewStyle().Foreground(clrDim)
	styleCursor     = lipgloss.NewStyle().Foreground(clrYellow).Bold(true)
	styleTag        = lipgloss.NewStyle().Foreground(clrYellow)
	styleSelected   = lipgloss.NewStyle().Background(clrSel)
	styleFooterKey  = lipgloss.NewStyle().Foreground(clrCyan)
	styleFooterSep  = lipgloss.NewStyle().Foreground(clrMuted)
	styleInput      = lipgloss.NewStyle().Foreground(clrGreen)
	stylePickActive = lipgloss.NewStyle().Bold(true).Foreground(clrYellow)
	stylePickInact  = lipgloss.NewStyle().Foreground(clrMuted)
)

// ── Row model ────────────────────────────────────────────────────────────────

type rowKind int

const (
	kindProject rowKind = iota
	kindItem
)

type row struct {
	kind    rowKind
	projIdx int
	itemIdx int
}

// ── Input modes ──────────────────────────────────────────────────────────────

type inputMode int

const (
	modeNormal inputMode = iota
	modeAddItem
	modeAddProject
	modeMove
	modeEdit          // edit item text or project name
	modeDeleteProject // confirm before a whole section goes
)

// ── Model ────────────────────────────────────────────────────────────────────

type model struct {
	file           *File
	path           string
	rows           []row
	cursor         int
	mode           inputMode
	input          textinput.Model
	moveProjCur    int
	collapsed      map[int]bool // projIdx → collapsed
	editingProject bool         // true when modeEdit targets a project name
	width          int
	height         int
	top            int // first visible line of the list
}

func newModel(file *File, path string) *model {
	ti := textinput.New()
	// No CharLimit: it would silently cut a longer item on edit.

	m := &model{
		file:      file,
		path:      path,
		input:     ti,
		collapsed: make(map[int]bool),
	}
	m.rebuild()

	for i, r := range m.rows {
		if r.kind == kindItem {
			m.cursor = i
			break
		}
	}
	return m
}

func (m *model) rebuild() {
	m.rows = nil
	for pi, proj := range m.file.Projects {
		m.rows = append(m.rows, row{kind: kindProject, projIdx: pi})
		if !m.collapsed[pi] {
			for ii := range proj.Items {
				m.rows = append(m.rows, row{kind: kindItem, projIdx: pi, itemIdx: ii})
			}
		}
	}
	// Clamp cursor
	if m.cursor >= len(m.rows) {
		m.cursor = len(m.rows) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
}

func (m *model) currentItem() (*Project, *Item, bool) {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return nil, nil, false
	}
	r := m.rows[m.cursor]
	if r.kind != kindItem {
		return nil, nil, false
	}
	proj := m.file.Projects[r.projIdx]
	return proj, proj.Items[r.itemIdx], true
}

// focus puts the cursor on item's row, since block moves can shift rows by
// more than one.
func (m *model) focus(item *Item) {
	for i, r := range m.rows {
		if r.kind == kindItem && m.file.Projects[r.projIdx].Items[r.itemIdx] == item {
			m.cursor = i
			return
		}
	}
}

func (m *model) currentProjIdx() int {
	if m.cursor >= 0 && m.cursor < len(m.rows) {
		return m.rows[m.cursor].projIdx
	}
	return 0
}

func (m *model) currentItemIdx() int {
	if m.cursor >= 0 && m.cursor < len(m.rows) {
		if r := m.rows[m.cursor]; r.kind == kindItem {
			return r.itemIdx
		}
	}
	return -1
}

// ── Init / Update ────────────────────────────────────────────────────────────

func (m *model) Init() tea.Cmd { return nil }

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		// Leave room for the label; longer text scrolls inside the input.
		m.input.Width = max(10, msg.Width-20)
	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC && m.mode != modeNormal {
			m.mode = modeNormal
			m.input.Blur()
			return m, nil
		}
		switch m.mode {
		case modeAddItem:
			return m.updateAddItem(msg)
		case modeAddProject:
			return m.updateAddProject(msg)
		case modeMove:
			return m.updateMove(msg)
		case modeEdit:
			return m.updateEdit(msg)
		case modeDeleteProject:
			return m.updateDeleteProject(msg)
		default:
			return m.updateNormal(msg)
		}
	}
	return m, nil
}

func (m *model) updateNormal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Always allow a clean quit, even if the parsed file currently renders no rows.
	if msg.String() == "q" || msg.String() == "ctrl+c" {
		return m, tea.Quit
	}

	// Guard against empty-state panics (m.rows[m.cursor]) for malformed/empty files.
	if len(m.rows) == 0 {
		switch msg.String() {
		case "n", "p":
			// With no projects/rows, entering add-project mode is the safest path.
			m.mode = modeAddProject
			m.input.Placeholder = "project name..."
			m.input.SetValue("")
			return m, m.input.Focus()
		}
		return m, nil
	}

	r := m.rows[m.cursor]

	switch msg.String() {

	// ── Navigation ────────────────────────────────────────────────────────
	case "up", "k":
		if m.cursor > 0 {
			m.cursor--
		}
	case "down", "j":
		if m.cursor < len(m.rows)-1 {
			m.cursor++
		}

	// ── Toggle done / cancelled ───────────────────────────────────────────
	case " ", "enter":
		if _, item, ok := m.currentItem(); ok {
			if item.State == Done {
				item.State = Pending
				item.Meta = ""
			} else {
				item.State = Done
				item.Meta = "@done(" + Timestamp() + ")"
			}
		}
	case "x":
		if _, item, ok := m.currentItem(); ok {
			if item.State == Cancelled {
				item.State = Pending
				item.Meta = ""
			} else {
				item.State = Cancelled
				item.Meta = "@cancelled(" + Timestamp() + ")"
			}
		}

	// ── Collapse / expand project ──────────────────────────────────────────
	case "tab":
		if r.kind == kindProject {
			m.collapsed[r.projIdx] = !m.collapsed[r.projIdx]
			m.rebuild()
		}

	// ── Reorder items within a project ────────────────────────────────────
	case "K", "shift+up": // move item up
		if r.kind == kindItem {
			item := m.file.Projects[r.projIdx].Items[r.itemIdx]
			if m.file.MoveUp(item) {
				m.rebuild()
				m.focus(item)
			}
		}
	case "J", "shift+down": // move item down
		if r.kind == kindItem {
			item := m.file.Projects[r.projIdx].Items[r.itemIdx]
			if m.file.MoveDown(item) {
				m.rebuild()
				m.focus(item)
			}
		}

	// ── Edit item text or project name ────────────────────────────────────
	case "e":
		m.editingProject = r.kind == kindProject
		if r.kind == kindProject {
			m.input.SetValue(m.file.Projects[r.projIdx].Name)
		} else {
			m.input.SetValue(m.file.Projects[r.projIdx].Items[r.itemIdx].Text)
		}
		m.input.CursorEnd()
		m.mode = modeEdit
		return m, m.input.Focus()

	// ── Add new item ───────────────────────────────────────────────────────
	case "n":
		m.mode = modeAddItem
		m.input.Placeholder = "item text..."
		m.input.SetValue("")
		return m, m.input.Focus()

	// ── Add new project ────────────────────────────────────────────────────
	case "p":
		m.mode = modeAddProject
		m.input.Placeholder = "project name..."
		m.input.SetValue("")
		return m, m.input.Focus()

	// ── Move item to another project ──────────────────────────────────────
	case "m":
		if r.kind == kindItem {
			m.mode = modeMove
			m.moveProjCur = r.projIdx
		}

	// ── Archive all done items ─────────────────────────────────────────────
	case "A":
		m.file.ArchiveDone()
		m.collapsed = make(map[int]bool) // project indexes may have shifted
		m.rebuild()

	// ── Delete item or project ────────────────────────────────────────────
	case "D", "shift+d":
		if r.kind == kindItem {
			m.file.DeleteItem(m.file.Projects[r.projIdx].Items[r.itemIdx])
			m.rebuild()
		} else if r.kind == kindProject && len(m.file.Projects) > 1 {
			m.mode = modeDeleteProject
		}
	}
	return m, nil
}

func (m *model) updateDeleteProject(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.mode = modeNormal
	if msg.String() == "y" || msg.String() == "Y" {
		m.file.DeleteProject(m.file.Projects[m.currentProjIdx()])
		m.collapsed = make(map[int]bool) // project indexes shifted
		m.rebuild()
	}
	return m, nil
}

func (m *model) updateEdit(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEnter:
		text := strings.TrimSpace(m.input.Value())
		if text != "" {
			r := m.rows[m.cursor]
			if m.editingProject {
				m.file.RenameProject(m.file.Projects[r.projIdx], text)
			} else {
				m.file.Projects[r.projIdx].Items[r.itemIdx].Text = text
			}
		}
		m.mode = modeNormal
		m.input.Blur()
		return m, nil
	case tea.KeyEsc:
		m.mode = modeNormal
		m.input.Blur()
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *model) updateAddItem(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEnter:
		text := strings.TrimSpace(m.input.Value())
		if text != "" {
			var after *Item
			proj := m.file.Projects[m.currentProjIdx()]
			if ii := m.currentItemIdx(); ii >= 0 {
				after = proj.Items[ii]
			}
			item := m.file.AddItem(proj, after, text)
			m.rebuild()
			m.focus(item)
		}
		m.mode = modeNormal
		m.input.Blur()
		m.rebuild()
		return m, nil
	case tea.KeyEsc:
		m.mode = modeNormal
		m.input.Blur()
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *model) updateAddProject(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEnter:
		name := strings.TrimSpace(m.input.Value())
		if name != "" {
			m.file.AddProject(name)
			m.collapsed = make(map[int]bool) // project indexes may have shifted
		}
		m.mode = modeNormal
		m.input.Blur()
		m.rebuild()
		return m, nil
	case tea.KeyEsc:
		m.mode = modeNormal
		m.input.Blur()
		return m, nil
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	return m, cmd
}

func (m *model) updateMove(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "left", "h":
		if m.moveProjCur > 0 {
			m.moveProjCur--
		}
	case "right", "l":
		if m.moveProjCur < len(m.file.Projects)-1 {
			m.moveProjCur++
		}
	case "enter":
		r := m.rows[m.cursor]
		if r.kind == kindItem {
			item := m.file.Projects[r.projIdx].Items[r.itemIdx]
			m.file.MoveToProject(item, m.file.Projects[m.moveProjCur])
			m.rebuild()
		}
		m.mode = modeNormal
	case "esc", "q":
		m.mode = modeNormal
	}
	return m, nil
}

// ── View ─────────────────────────────────────────────────────────────────────

func (m *model) View() string {
	if m.width == 0 {
		return ""
	}
	w := m.width
	rule := styleBorder.Render(strings.Repeat("─", w))

	pending, done := m.counts()
	header := []string{"", "  " + styleTitle.Render("TODO") + "  " +
		styleCount.Render(fmt.Sprintf("%d pending · %d done", pending, done)), rule}

	var list []string
	cursor := 0
	for i, r := range m.rows {
		// Blank line before each project for breathing room (skip very first),
		// and another after a group of items.
		if r.kind == kindProject && i > 0 {
			list = append(list, "")
			if m.rows[i-1].kind == kindItem {
				list = append(list, "")
			}
		}
		if i == m.cursor {
			cursor = len(list)
		}
		list = append(list, m.renderRow(r, i == m.cursor, w))
	}

	footer := []string{""}
	switch m.mode {
	case modeAddItem:
		footer = append(footer, "  "+styleInput.Render("new item     ")+m.input.View())
	case modeAddProject:
		footer = append(footer, "  "+styleInput.Render("new project  ")+m.input.View())
	case modeEdit:
		label := "edit item    "
		if m.editingProject {
			label = "rename       "
		}
		footer = append(footer, "  "+styleInput.Render(label)+m.input.View())
	case modeMove:
		footer = append(footer, m.moveBar())
	case modeDeleteProject:
		p := m.file.Projects[m.currentProjIdx()]
		footer = append(footer, "  "+styleCursor.Render(fmt.Sprintf("delete %q and its %d items?", p.Name, len(p.Items)))+
			styleFooterSep.Render("  y delete  any other key cancel"))
	default:
		footer = append(footer, rule, m.footer())
	}

	list = m.window(list, cursor, m.height-len(header)-len(footer))
	return strings.Join(slices.Concat(header, list, footer), "\n")
}

// window returns the size lines of list to show, scrolling only as far as
// needed to keep the cursor line visible.
func (m *model) window(list []string, cursor, size int) []string {
	size = max(size, 1)
	if cursor < m.top {
		m.top = cursor
	}
	if cursor >= m.top+size {
		m.top = cursor - size + 1
	}
	m.top = max(0, min(m.top, len(list)-size))
	return list[m.top:min(len(list), m.top+size)]
}

func (m *model) renderRow(r row, selected bool, w int) string {
	if r.kind == kindProject {
		proj := m.file.Projects[r.projIdx]

		foldIcon := styleFoldIcon.Render("▼ ")
		if m.collapsed[r.projIdx] {
			foldIcon = styleFoldIcon.Render("▶ ")
		}

		cur := "  "
		if selected {
			cur = styleCursor.Render("▶ ")
		}

		total, doneN := m.projCounts(r.projIdx)
		count := ""
		if total > 0 {
			count = styleCount.Render(fmt.Sprintf("  %d/%d", doneN, total))
		}

		return cur + foldIcon + styleProject.Render(proj.Name) + count
	}

	// Item row
	proj := m.file.Projects[r.projIdx]
	item := proj.Items[r.itemIdx]

	cur := "  "
	if selected {
		cur = styleCursor.Render("▶ ")
	}

	text, tags := splitTags(item.Text)

	var marker, renderedText, renderedTags string
	switch item.State {
	case Done:
		marker = styleDone.Render("[✓]")
		renderedText = styleDone.Render(text)
		renderedTags = styleDone.Render(tags)
	case Cancelled:
		marker = styleCancelled.Render("[-]")
		renderedText = styleCancelled.Render(text)
		renderedTags = styleCancelled.Render(tags)
	default:
		marker = stylePending.Render("[ ]")
		renderedText = stylePending.Render(text)
		renderedTags = styleTag.Render(tags)
	}

	// Nested tasks are shown indented so the hierarchy kept in the file is
	// visible here too.
	depth := strings.Repeat("  ", m.file.depth(item))
	line := cur + "  " + depth + marker + " " + renderedText
	if tags != "" {
		line += "  " + renderedTags
	}
	if selected {
		plain := "      " + depth + "[ ] " + text
		if tags != "" {
			plain += "  " + tags
		}
		pad := w - lipgloss.Width(plain)
		if pad > 0 {
			line += styleSelected.Render(strings.Repeat(" ", pad))
		}
	}
	return line
}

func (m *model) moveBar() string {
	var parts []string
	for i, proj := range m.file.Projects {
		if i == m.moveProjCur {
			parts = append(parts, stylePickActive.Render("[ "+proj.Name+" ]"))
		} else {
			parts = append(parts, stylePickInact.Render(proj.Name))
		}
	}
	return "  " + styleFooterKey.Render("move to") + "  " +
		strings.Join(parts, styleFooterSep.Render("  ·  ")) +
		"  " + styleFooterSep.Render("←→ pick  Enter confirm  Esc cancel")
}

func (m *model) footer() string {
	k := styleFooterKey.Render
	s := styleFooterSep.Render
	return "  " +
		k("↑↓") + s(" move  ") +
		k("⇧↑↓") + s(" reorder  ") +
		k("space") + s(" done  ") +
		k("x") + s(" cancel  ") +
		k("tab") + s(" fold  ") +
		k("n") + s(" new  ") +
		k("p") + s(" project  ") +
		k("e") + s(" edit  ") +
		k("m") + s(" move  ") +
		k("A") + s(" archive done  ") +
		k("D") + s(" delete  ") +
		k("q") + s(" quit")
}

func (m *model) counts() (pending, done int) {
	for _, proj := range m.file.Projects {
		if proj.Name == "Archive" {
			continue
		}
		for _, item := range proj.Items {
			switch item.State {
			case Done:
				done++
			case Pending:
				pending++
			}
		}
	}
	return
}

func (m *model) projCounts(pi int) (total, done int) {
	for _, item := range m.file.Projects[pi].Items {
		total++
		if item.State == Done {
			done++
		}
	}
	return
}

func splitTags(s string) (text, tags string) {
	words := strings.Fields(s)
	var textWords, tagWords []string
	for _, w := range words {
		if strings.HasPrefix(w, "@") {
			tagWords = append(tagWords, w)
		} else {
			textWords = append(textWords, w)
		}
	}
	return strings.Join(textWords, " "), strings.Join(tagWords, " ")
}

// Run launches the full-screen TUI for the given todo file.
func Run(file *File, path string) error {
	p := tea.NewProgram(newModel(file, path), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		return err
	}
	return file.Write(path)
}
