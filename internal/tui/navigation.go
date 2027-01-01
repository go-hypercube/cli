package tui

import (
	"strings"

	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// menuItem describes a destination and the information shown while it is highlighted.
type menuItem struct {
	// label names the action.
	label string
	// target is a section or operation name.
	target string
	// info explains the action before it is opened.
	info string
}

// Title supplies the standard Bubbles list row.
func (i menuItem) Title() string { return i.label }

// Description leaves explanations to the shared information region.
func (i menuItem) Description() string { return "" }

// FilterValue supplies the searchable action label.
func (i menuItem) FilterValue() string { return i.label }

// menuItems returns only reachable actions for the selected project context.
func (m *model) menuItems() []list.Item {
	if m.actionMenu == "inspect" {
		return m.inspectActionItems()
	}
	var entries []menuItem
	switch m.section {
	case "Overview":
		if m.project == "" {
			entries = []menuItem{{"Create project", "Create project", "Create a new project through guided configuration."}, {"Open project", "Open project", "Choose a directory. Only its project manifest is read."}, {"Help", "Help", "Read the keyboard reference and execution guarantees."}}
		} else {
			entries = []menuItem{{"Run", "Run", "Start a server or queue worker after reviewing its settings."}, {"Routes", "Routes", "Discover application routes. Execution can invoke application Boot hooks."}, {"Database", "Database", "Review migrations and seeders. Changes require explicit execution."}, {"Commands", "Commands", "Run registered commands and schedules."}, {"Generate", "Generate", "Generate application components."}, {"Outbox", "Outbox", "Inspect or manage queued outbox records."}, {"Tasks", "Processes", "View output and manage processes owned by this session."}, {"Inspect", "Inspect", "Read authorized application diagnostics."}, {"Change project", "Create / Open", "Open or create another project."}, {"Help", "Help", "Read the keyboard reference."}}
		}
	case "Create / Open":
		entries = []menuItem{{"Open project", "Open project", "Choose a directory. Only its project manifest is read."}, {"Create project", "Create project", "Generate a new project without overwriting an existing directory."}}
	default:
		if m.project != "" {
			for _, op := range m.filteredOperations() {
				entries = append(entries, menuItem{op.Name, "op:" + op.Name, op.Description})
			}
		}
	}
	var items []list.Item
	for _, entry := range entries {
		if strings.Contains(strings.ToLower(entry.label), strings.ToLower(m.search)) {
			items = append(items, entry)
		}
	}
	return items
}

// menuList constructs a standard single-row list at the current scroll position.
func (m *model) menuList() list.Model {
	d := list.NewDefaultDelegate()
	d.ShowDescription = false
	d.Styles.NormalTitle = lipgloss.NewStyle().PaddingLeft(2)
	d.Styles.SelectedTitle = mint.Border(lipgloss.NormalBorder(), false, false, false, true).BorderForeground(lipgloss.Color("6")).PaddingLeft(1)
	d.Styles.DimmedTitle = muted.PaddingLeft(2)
	d.SetSpacing(0)
	items := m.menuItems()
	l := list.New(items, d, max(1, m.width-4), m.bodyHeight())
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetShowPagination(false)
	l.SetShowHelp(false)
	l.KeyMap.Quit.SetEnabled(false)
	l.KeyMap.ForceQuit.SetEnabled(false)
	l.SetFilteringEnabled(false)
	if len(items) > 0 {
		l.Select(max(0, m.selection) % len(items))
	}
	return l
}

// menuView renders only the current menu, without a workspace navigation frame.
func (m *model) menuView() string { l := m.menuList(); return l.View() }

// updateMenu delegates selection to Bubbles and opens only an explicitly accepted item.
func (m *model) updateMenu(msg tea.Msg) tea.Cmd {
	l := m.menuList()
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "esc":
			return m.navigate("Overview")
		case "left", "right", "tab":
			return nil
		case "enter":
			item, ok := l.SelectedItem().(menuItem)
			if !ok {
				return nil
			}
			m.notice = ""
			if name, ok := strings.CutPrefix(item.target, "op:"); ok {
				return m.openOperation(name)
			}
			switch item.target {
			case "Help":
				m.help = true
				return nil
			case "Open project":
				return m.beginInput("project", m.project)
			case "Overview", "Run", "Routes", "Database", "Commands", "Generate", "Outbox", "Processes", "Inspect", "Create / Open":
				return m.navigate(item.target)
			default:
				return m.openOperation(item.target)
			}
		}
	}
	var cmd tea.Cmd
	l, cmd = l.Update(msg)
	m.selection = l.Index()
	return cmd
}

// beginInput starts an isolated standard text editor.
func (m *model) beginInput(mode, value string) tea.Cmd {
	m.pathChoices = nil
	m.pathIndex = 0
	m.inputMode, m.input = mode, value
	m.inputEditorMode = ""
	return m.ensureInputEditor()
}

// ensureInputEditor lazily initializes legacy entrypoints without losing cursor position.
func (m *model) ensureInputEditor() tea.Cmd {
	if m.inputEditorMode == m.inputMode {
		return nil
	}
	m.inputEditor = textinput.New()
	m.inputEditor.CharLimit = 64 << 10
	m.inputEditor.Prompt = "> "
	styles := m.inputEditor.Styles()
	styles.Focused.Prompt = mint
	styles.Blurred.Prompt = muted
	styles.Blurred.Text = lipgloss.NewStyle()
	m.inputEditor.SetStyles(styles)
	m.inputEditor.SetWidth(max(1, m.width-8))
	m.inputEditor.SetValue(m.input)
	if m.inputMode == "inspect-session" {
		m.inputEditor.EchoMode = textinput.EchoPassword
	}
	m.inputEditorMode = m.inputMode
	return m.inputEditor.Focus()
}

// updateInput routes standard text editing and keeps canonical validation input bounded.
func (m *model) updateInput(msg tea.Msg) tea.Cmd {
	m.ensureInputEditor()
	m.pathChoices = nil
	m.pathIndex = 0
	var cmd tea.Cmd
	m.inputEditor, cmd = m.inputEditor.Update(msg)
	m.input = bounded(m.inputEditor.Value())
	return cmd
}

// closePalette restores the menu's independent query and selection.
func (m *model) closePalette() {
	m.palette = false
	m.search = m.paletteOriginSearch
	m.selection = m.paletteOriginSelection
}
