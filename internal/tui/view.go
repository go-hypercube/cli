package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// View renders a responsive, terminal-font-independent workspace.
func (m *model) View() tea.View {
	title := "Hypercube / " + m.section
	body := m.body()
	if m.form != nil {
		title = "Hypercube / " + m.form.Operation.Name
	}
	if (m.width < 60 || m.height < 18) && m.confirmation == "" {
		body = "Resize terminal to at least 60 columns x 18 rows.\nTasks remain owned while this screen is visible."
	}
	if m.notice != "" {
		body += "\n\n" + safe(m.notice)
	}
	return renderScreen(m.width, m.height, screenContent{Title: title, Body: body, Info: m.selectionInfo(), Keys: m.screenKeys()})
}

// body chooses the highest-priority overlay or the active workspace screen.
func (m *model) body() string {
	if m.confirmation != "" {
		switch m.confirmation {
		case "quit":
			return fmt.Sprintf("Exit workspace?\n\n%d active tasks will be canceled and joined.", m.tasks.active())
		case "switch":
			return "Switch project?\n\nAll active project tasks must stop before switching.\nDestination: " + safe(m.pendingProject)
		default:
			return "Confirm destructive operation\n\nThis may change or delete persistent application data.\n\n" + formattedInvocation(m.pendingArgs)
		}
	}
	if m.help {
		text := "Keyboard reference\n\nEnter     Open a choice, continue a step, or execute review\nEscape    Back while retaining the current draft\nCtrl+C    Cancel a flow, quit a menu, or stop active output\nUp/Down   Choose an item; text fields own cursor editing\nTab       Complete directory paths in Open\nCtrl+U    Clear an editable Open or Inspect value\nCtrl+P    Search actions from menus\nv         Show exact arguments on review\nPgUp/Down Scroll review, task output, and Inspect details\ns / r     Stop / restart the selected task\na         Inspect actions: filters, paging and connection\n\nNavigation never starts application services.\nInspect remains read-only. Memory queues are process-local."

		lines := strings.Split(text, "\n")
		offset := min(m.helpOffset, max(0, len(lines)-5))
		return strings.Join(lines[offset:], "\n")
	}
	if m.actionMenu != "" {
		return m.menuView()
	}
	if m.inputMode != "" {
		label := map[string]string{"menu-filter": "Filter actions or tasks", "project": "Open project directory", "inspect-url": "Inspect dashboard URL (empty disables connection)", "inspect-headers": "Header environment variable name (JSON object)", "inspect-session": "Session headers (masked JSON object)", "inspect-search": "Inspect search (literal)", "inspect-category": "Inspect category (empty selects all)", "inspect-source": "Inspect source (empty selects all)", "inspect-status": "Inspect status (empty selects all)"}[m.inputMode]
		m.ensureInputEditor()
		return label + "\n\n" + m.inputEditor.View()
	}
	if m.palette {
		rows := m.paletteNames()
		return "Command palette\n\n> " + safe(m.search) + "_\n\n" + selectList(rows, m.selection, max(1, m.bodyHeight()-5))
	}
	if m.form != nil {
		return m.formView()
	}
	switch m.section {
	case "Processes":
		return m.tasksView()
	case "Inspect":
		return m.inspectView()
	default:
		return m.menuView()
	}
}

// selectList renders a bounded keyboard-selectable page.
func selectList(rows []string, selection, height int) string {
	if len(rows) == 0 {
		return muted.Render("No matching results")
	}
	selection %= len(rows)
	start := max(0, selection-height+1)
	end := min(len(rows), start+height)
	var b strings.Builder
	for i := start; i < end; i++ {
		line := "  " + safe(rows[i])
		if i == selection {
			line = mint.Render("> " + safe(rows[i]))
		}
		b.WriteString(line + "\n")
	}
	if len(rows) > height {
		fmt.Fprintf(&b, "  %d / %d\n", selection+1, len(rows))
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// formView displays explicit selections, validation errors, and the execution review.
func (m *model) formView() string {
	f := m.form
	if f.Review {
		lines := strings.Split(ansi.Wrap(f.reviewView(m.project), max(1, m.width-4), ""), "\n")
		offset := min(f.ReviewOffset, max(0, len(lines)-1))
		text := strings.Join(lines[offset:], "\n")
		if offset > 0 && f.Operation.Destructive {
			text = "This operation may change or delete persistent data.\n\n" + text
		}
		return text
	}
	return f.stepView()
}

// tasksView combines retained invocation states and a scrollable plain-text log.
func (m *model) tasksView() string {
	if m.taskID != 0 {
		t := m.currentTask()
		text := fmt.Sprintf("Task #%d / %s\n\n", t.ID, safe(t.State))
		if createdProject(t) {
			text += "Project created. Open it when you are ready.\n\n"
		}
		if len(t.Args) > 0 && t.Args[0] == "new" && (t.State == "failed" || t.State == "canceled") {
			text += "Generation did not complete. Existing files are preserved.\nReview output and repair dependencies before retrying.\n\n"
		}
		return text + m.viewport.View()
	}
	var names []string
	for _, t := range m.tasks.snapshot() {
		label := strings.Join(t.Args, " ")
		if strings.Contains(strings.ToLower(label), strings.ToLower(m.search)) {
			names = append(names, fmt.Sprintf("#%d %-10s %s", t.ID, t.State, safe(label)))
		}
	}
	return "Tasks\n\n" + selectList(names, m.selection, max(1, m.bodyHeight()-2))
}

// inspectView renders redacted tables, selected history, and bounded diagnostics.
func (m *model) inspectView() string {
	s := &m.inspect
	if s.client == nil {
		message := "No Inspect endpoint configured."
		if s.err != "" {
			message = safe(s.err)
		}
		return "INSPECT  read-only\n\n" + message + "\n\nEnable Inspect explicitly in the project before connecting."
	}
	state := "LIVE / 2s"
	if s.paused {
		state = "PAUSED"
	}
	if s.stale {
		state += " / STALE"
	}
	updated := "never"
	if !s.updated.IsZero() {
		updated = s.updated.Format("15:04:05")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "INSPECT  %s  last success %s\n", state, updated)
	if s.err != "" {
		fmt.Fprintf(&b, "%s (last good data retained)\n", safe(s.err))
	}
	fmt.Fprintf(&b, "category=%s  source=%s  status=%s  failures=%t\nsearch=%s\n", safe(s.query.Category), safe(s.query.Source), safe(s.query.Status), s.query.Failures, safe(s.query.Search))
	d := s.diagnostics
	fmt.Fprintf(&b, "Drops %d / bus %d  storage errors %d  redaction errors %d\nRetention %d entries / %d bytes  evicted %d / truncated %d\n", d.QueueDrops, d.Bus.Total.Dropped, d.StorageFailures, d.RedactionFailures, d.Retention.Entries, d.Retention.Bytes, d.Retention.Evicted, d.Retention.HistoryTruncated)
	if s.detail != nil && s.detailID != "" {
		b.WriteString(m.viewport.View())
	} else {
		names := make([]string, len(s.page.Entries))
		for i, e := range s.page.Entries {
			flag := ""
			if e.Failed {
				flag = " !"
			}
			names[i] = fmt.Sprintf("%-11s %-12s %s%s", e.Category, e.Status, e.Title, flag)
		}
		b.WriteString("\nCATEGORY    STATUS       TITLE\n" + selectList(names, m.selection, max(1, m.bodyHeight()-8)))
		b.WriteString("")
	}

	return b.String()
}

// fit clips rendered output to terminal cell bounds, preserving ANSI styles.
func fit(content string, width, height int) string {
	width = max(1, width)
	height = max(1, height)
	lines := strings.Split(content, "\n")
	if len(lines) > height {
		lines = lines[:height]
	}
	for i := range lines {
		lines[i] = ansi.Truncate(lines[i], width, "")
	}
	return strings.Join(lines, "\n")
}
