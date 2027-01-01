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
	if m.width < 60 || m.height < 18 {
		return []key.Binding{quit}
	}
	if m.confirmation != "" {
		return []key.Binding{binding("enter", "Enter", "Confirm"), binding("esc", "Esc", "Return")}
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
		return []key.Binding{binding("enter", "Enter", "Continue"), back, binding("ctrl+c", "Ctrl+C", "Cancel"), binding("down", "Up/Down", "Choose")}
	}
	if m.palette {
		return []key.Binding{enter, back, binding("down", "Up/Down", "Choose")}
	}
	if m.section == "Processes" {
		if createdProject(m.currentTask()) {
			return []key.Binding{binding("enter", "Enter", "Open project"), back}
		}
		if m.taskID != 0 && taskActive(m.currentTask().State) {
			return []key.Binding{binding("ctrl+c", "Ctrl+C", "Stop"), back, binding("pgdown", "PgUp/Down", "Scroll")}
		}
		return []key.Binding{enter, back, binding("s", "s", "Stop"), binding("r", "r", "Restart")}
	}
	if m.section == "Inspect" {
		return []key.Binding{enter, back, binding("a", "a", "Actions")}
	}
	return []key.Binding{enter, back, quit, binding("down", "Up/Down", "Choose")}
}

// selectionInfo returns explanatory copy only for the current selectable content.
func (m *model) selectionInfo() string {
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
