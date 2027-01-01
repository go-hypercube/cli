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
	if m.inputMode != "" {
		return []key.Binding{binding("enter", "Enter", "Apply"), back, binding("ctrl+u", "Ctrl+U", "Clear")}
	}
	if m.form != nil {
		if m.form.Review {
			return []key.Binding{binding("enter", "Enter", "Execute"), binding("esc", "Esc", "Edit")}
		}
		return []key.Binding{binding("enter", "Enter", "Review"), back, binding("tab", "Tab", "Next field"), binding("right", "Left/Right", "Choose")}
	}
	if m.palette {
		return []key.Binding{enter, back, binding("down", "Up/Down", "Choose")}
	}
	if m.section == "Processes" {
		return []key.Binding{enter, back, binding("s", "s", "Stop"), binding("r", "r", "Restart")}
	}
	if m.section == "Inspect" {
		return []key.Binding{enter, back, binding("/", "/", "Search"), binding("r", "r", "Refresh")}
	}
	return []key.Binding{enter, back, quit, binding("down", "Up/Down", "Choose")}
}

// selectionInfo returns explanatory copy only for the current selectable content.
func (m *model) selectionInfo() string {
	if m.confirmation != "" || m.help || m.inputMode != "" || m.palette {
		return ""
	}
	if m.form != nil {
		if m.form.Review {
			return ""
		}
		f := m.form.Operation.Fields[m.form.Focus]
		if text := f.ChoiceDescriptions[f.Value]; text != "" {
			return text
		}
		return f.Description
	}
	if m.section == "Processes" || m.section == "Inspect" {
		return ""
	}
	ops := m.filteredOperations()
	if len(ops) == 0 {
		return ""
	}
	return ops[m.selection%len(ops)].Description
}
