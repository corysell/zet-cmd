package todo

import (
	"fmt"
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
	modeEdit // edit item text or project name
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
}

func newModel(file *File, path string) *model {
	ti := textinput.New()
	ti.CharLimit = 200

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
	case tea.KeyMsg:
		switch m.mode {
		case modeAddItem:
			return m.updateAddItem(msg)
		case modeAddProject:
			return m.updateAddProject(msg)
		case modeMove:
			return m.updateMove(msg)
		case modeEdit:
			return m.updateEdit(msg)
		default:
			return m.updateNormal(msg)
		}
	}
	return m, nil
}

func (m *model) updateNormal(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Always allow a clean quit, even if the parsed file currently renders no rows.
	if msg.String() == "q" || msg.String() == "ctrl+c" {
		m.file.Write(m.path)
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

	// ── Quit ──────────────────────────────────────────────────────────────
	case "q", "ctrl+c":
		m.file.Write(m.path)
		return m, tea.Quit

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
			proj := m.file.Projects[r.projIdx]
			idx := r.itemIdx
			if idx > 0 {
				proj.Items[idx], proj.Items[idx-1] = proj.Items[idx-1], proj.Items[idx]
				m.rebuild()
				m.cursor--
			}
		}
	case "J", "shift+down": // move item down
		if r.kind == kindItem {
			proj := m.file.Projects[r.projIdx]
			idx := r.itemIdx
			if idx < len(proj.Items)-1 {
				proj.Items[idx], proj.Items[idx+1] = proj.Items[idx+1], proj.Items[idx]
				m.rebuild()
				m.cursor++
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
		var archive *Project
		for _, p := range m.file.Projects {
			if p.Name == "Archive" {
				archive = p
				break
			}
		}
		if archive == nil {
			archive = &Project{Name: "Archive"}
			m.file.Projects = append(m.file.Projects, archive)
		}
		for _, proj := range m.file.Projects {
			if proj == archive {
				continue
			}
			var keep []*Item
			for _, item := range proj.Items {
				if item.State == Done {
					archive.Items = append(archive.Items, item)
				} else {
					keep = append(keep, item)
				}
			}
			proj.Items = keep
		}
		m.rebuild()

	// ── Delete item or project ────────────────────────────────────────────
	case "D", "shift+d":
		if r.kind == kindItem {
			proj := m.file.Projects[r.projIdx]
			proj.Items = append(proj.Items[:r.itemIdx], proj.Items[r.itemIdx+1:]...)
			m.rebuild()
		} else if r.kind == kindProject && len(m.file.Projects) > 1 {
			pi := r.projIdx
			m.file.Projects = append(m.file.Projects[:pi], m.file.Projects[pi+1:]...)
			delete(m.collapsed, pi)
			m.rebuild()
		}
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
				m.file.Projects[r.projIdx].Name = text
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
			item := &Item{Text: text, State: Pending}
			pi := m.currentProjIdx()
			ii := m.currentItemIdx()
			proj := m.file.Projects[pi]
			insertAt := ii + 1
			if ii < 0 {
				insertAt = 0
			}
			newItems := make([]*Item, len(proj.Items)+1)
			copy(newItems, proj.Items[:insertAt])
			newItems[insertAt] = item
			copy(newItems[insertAt+1:], proj.Items[insertAt:])
			proj.Items = newItems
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
			proj := &Project{Name: name}
			archiveIdx := -1
			for i, p := range m.file.Projects {
				if p.Name == "Archive" {
					archiveIdx = i
					break
				}
			}
			if archiveIdx >= 0 {
				tail := append([]*Project{proj}, m.file.Projects[archiveIdx:]...)
				m.file.Projects = append(m.file.Projects[:archiveIdx], tail...)
			} else {
				m.file.Projects = append(m.file.Projects, proj)
			}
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
			src := m.file.Projects[r.projIdx]
			dst := m.file.Projects[m.moveProjCur]
			item := src.Items[r.itemIdx]
			src.Items = append(src.Items[:r.itemIdx], src.Items[r.itemIdx+1:]...)
			dst.Items = append(dst.Items, item)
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

	var out strings.Builder

	out.WriteString("\n")
	pending, done := m.counts()
	out.WriteString("  " + styleTitle.Render("TODO") + "  " +
		styleCount.Render(fmt.Sprintf("%d pending · %d done", pending, done)) + "\n")
	out.WriteString(rule + "\n")

	prevWasProject := false
	for i, r := range m.rows {
		// Blank line before each project for breathing room (skip very first)
		if r.kind == kindProject && i > 0 {
			out.WriteString("\n")
		}
		// Extra blank line after a group of items before the next project
		if r.kind == kindProject && i > 0 && !prevWasProject {
			out.WriteString("\n")
		}
		out.WriteString(m.renderRow(r, i == m.cursor, w) + "\n")
		prevWasProject = r.kind == kindProject
	}

	out.WriteString("\n")

	switch m.mode {
	case modeAddItem:
		out.WriteString("  " + styleInput.Render("new item     ") + m.input.View() + "\n")
	case modeAddProject:
		out.WriteString("  " + styleInput.Render("new project  ") + m.input.View() + "\n")
	case modeEdit:
		label := "edit item    "
		if m.editingProject {
			label = "rename       "
		}
		out.WriteString("  " + styleInput.Render(label) + m.input.View() + "\n")
	case modeMove:
		out.WriteString(m.moveBar() + "\n")
	default:
		out.WriteString(rule + "\n")
		out.WriteString(m.footer())
	}

	return out.String()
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

	line := cur + "  " + marker + " " + renderedText
	if tags != "" {
		line += "  " + renderedTags
	}
	if selected {
		plain := "      " + "[ ] " + text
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
		k("q") + s(" quit\n")
}

func (m *model) counts() (pending, done int) {
	for _, proj := range m.file.Projects {
		if proj.Name == "Archive" {
			continue
		}
		for _, item := range proj.Items {
			if item.State == Done {
				done++
			} else {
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
	_, err := p.Run()
	return err
}
