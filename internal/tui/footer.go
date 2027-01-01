package tui

import (
	"charm.land/bubbles/v2/help"
	"charm.land/bubbles/v2/key"
)

// binding supplies shared key names and concise descriptions for a screen action.
func binding(keys, label, description string) key.Binding {
	return key.NewBinding(key.WithKeys(keys), key.WithHelp(label, description))
}

// renderFooter renders only the currently relevant actions, in one bounded row.
func renderFooter(width int, bindings []key.Binding) string {
	h := help.New()
	h.SetWidth(max(1, width))
	h.ShortSeparator = "   "
	h.Styles.ShortKey = mint
	h.Styles.ShortDesc = muted
	h.Styles.ShortSeparator = muted
	return h.ShortHelpView(bindings)
}

// screenKeys describes the active input context rather than global shortcuts.
func (m *model) screenKeys() []key.Binding {
	enter := binding("enter", "Enter", "Open")
	back := binding("esc", "Esc", "Back")
	quit := binding("ctrl+c", "Ctrl+C", "Quit")
	if m.confirmation != "" {
		return []key.Binding{binding("enter", "Enter", "Confirm"), binding("esc", "Esc", "Return")}
	}
	if m.width < 60 || m.height < 18 {
		if m.form != nil || m.inputMode != "" {
			return []key.Binding{binding("ctrl+c", "Ctrl+C", "Cancel")}
		}
		if m.section == "Processes" && taskActive(m.currentTask().State) {
			return []key.Binding{binding("ctrl+c", "Ctrl+C", "Stop")}
		}
		return []key.Binding{quit}
	}

	if m.help {
		return []key.Binding{back, binding("down", "Up/Down", "Scroll")}
	}
	if m.actionMenu != "" {
		return []key.Binding{enter, back, binding("down", "Up/Down", "Choose")}
	}
	if m.inputMode != "" {
		return []key.Binding{binding("enter", "Enter", "Apply"), back, binding("ctrl+u", "Ctrl+U", "Clear")}
	}
	if m.form != nil {
		if m.form.Review {
			return []key.Binding{binding("enter", "Enter", "Execute"), binding("esc", "Esc", "Edit"), binding("pgdown", "PgUp/Down", "Scroll"), binding("v", "v", "Command")}
		}
		keys := []key.Binding{binding("enter", "Enter", "Continue"), back, binding("ctrl+c", "Ctrl+C", "Cancel")}
		if m.form.Focus == len(m.form.Operation.Fields) || len(m.form.Operation.Fields[m.form.Focus].Choices) > 0 {
			keys = append(keys, binding("down", "Up/Down", "Choose"))
		}
		return keys
	}
	if m.palette {
		return []key.Binding{enter, back, binding("down", "Up/Down", "Choose")}
	}
	if m.section == "Processes" {
		scroll := binding("pgdown", "PgUp/Down", "Scroll")
		if m.taskID == 0 {
			if m.selectedTask().ID == 0 {
				return []key.Binding{back, quit}
			}
			return []key.Binding{enter, back, quit, binding("down", "Up/Down", "Choose")}
		}
		t := m.currentTask()
		if createdProject(t) {
			return []key.Binding{binding("enter", "Enter", "Open project"), back, scroll}
		}
		if taskActive(t.State) {
			return []key.Binding{binding("ctrl+c", "Ctrl+C", "Stop"), back, scroll}
		}
		keys := []key.Binding{back, scroll, quit}
		if len(t.Args) > 0 && t.Args[0] != "new" && (invocationProject(t.Args) == "" || invocationProject(t.Args) == m.project) {
			keys = append(keys, binding("r", "r", "Restart"))
		}
		return keys
	}

	if m.section == "Inspect" {
		return []key.Binding{enter, back, binding("a", "a", "Actions")}
	}
	return []key.Binding{enter, back, quit, binding("down", "Up/Down", "Choose")}
}

// selectionInfo returns explanatory copy only for the current selectable content.
func (m *model) selectionInfo() string {
	if m.width < 60 || m.height < 18 {
		return ""
	}
	if m.confirmation != "" || m.help || m.inputMode != "" || m.palette {
		return ""
	}
	if m.actionMenu != "" {
		items := m.inspectActionItems()
		if len(items) > 0 {
			return items[max(0, m.selection)%len(items)].(menuItem).info
		}
		return ""
	}
	if m.form != nil {
		if m.form.Review {
			return ""
		}
		return m.form.stepInfo()
	}
	if m.section == "Processes" || m.section == "Inspect" {
		return ""
	}
	items := m.menuItems()
	if len(items) == 0 {
		return ""
	}
	item := items[max(0, m.selection)%len(items)].(menuItem)
	return item.info
}
