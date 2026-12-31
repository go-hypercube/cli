package tui

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// View renders a responsive, terminal-font-independent workspace.
func (m *model) View() tea.View {
	var content string
	if m.width < 60 || m.height < 18 {
		content = "Hypercube\n\nResize terminal to at least 60 columns x 18 rows.\nTasks remain owned while this screen is visible.\nCtrl+C to exit."
	} else {
		project := "No project selected"
		if m.project != "" {
			project = safe(m.project)
		}
		header := mint.Render(" +--+  HYPERCUBE") + "  " + muted.Render(project) + "\n" + mint.Render("+--+|") + "  " + m.section + "\n" + mint.Render("|  |+") + "  " + muted.Render("terminal workspace") + "\n" + mint.Render("+--+")
		body := m.body()
		if m.width >= 100 {
			var nav strings.Builder
			nav.WriteString(muted.Render("WORKSPACE") + "\n\n")
			for i, name := range sections {
				prefix := "  "
				if name == m.section {
					prefix = "> "
				}
				line := prefix + name
				if m.sidebarFocus && i == m.navigation {
					line = mint.Render(line)
				}
				nav.WriteString(line + "\n")
			}
			nav.WriteString("\n" + muted.Render("1 project / session") + "\n" + muted.Render(fmt.Sprintf("%d active tasks", m.tasks.active())))
			body = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(21).Render(nav.String()), body)
		} else {
			header += "\n" + muted.Render("< > screens  Tab navigation  Ctrl+P actions")
		}
		footer := muted.Render("Ctrl+P palette  / filter  ? help  Esc back  q quit")
		if m.notice != "" {
			footer = safe(m.notice) + "\n" + footer
		}
		bodyHeight := max(1, m.height-lipgloss.Height(header)-lipgloss.Height(footer)-2)
		body = fit(body, m.width, bodyHeight)
		content = header + "\n" + strings.Repeat("-", max(1, m.width-2)) + "\n" + body + "\n" + footer
	}
	content = fit(content, m.width, m.height)
	if _, disabled := os.LookupEnv("NO_COLOR"); disabled {
		content = ansi.Strip(content)
	} else {
		content = lipgloss.NewStyle().Background(lipgloss.Color("#101715")).Foreground(lipgloss.Color("#E6EEEA")).Width(max(1, m.width)).Height(max(1, m.height)).Render(content)
	}
	view := tea.NewView(content)
	view.AltScreen = true
	return view
}

// body chooses the highest-priority overlay or the active workspace screen.
func (m *model) body() string {
	if m.confirmation != "" {
		switch m.confirmation {
		case "quit":
			return fmt.Sprintf("Exit workspace?\n\n%d active tasks will be canceled and joined.\n\nEnter / y confirm    Esc / n return", m.tasks.active())
		case "switch":
			return "Switch project?\n\nAll active project tasks must stop before switching.\nDestination: " + safe(m.pendingProject) + "\n\nEnter / y stop tasks and switch    Esc / n return"
		default:
			return "Confirm destructive operation\n\n" + safe(strings.Join(m.pendingArgs, " ")) + "\n\nThis may change or delete persistent application data.\nEnter / y execute    Esc / n return"
		}
	}
	if m.help {
		text := "Keyboard reference\n\nCtrl+P    Search every command and workspace screen\n/         Filter actions/tasks or search Inspect\nArrows    Select; left/right changes explicit enum choices\nTab       Move focus; complete directory paths in Open\nEnter     Open, review, then execute\nEscape    Back, cancel overlay, or focus navigation\nCtrl+U    Clear an editable value\nPgUp/Down Scroll task logs and Inspect details\ns / c     Stop/cancel selected task    r restart/refresh\np         Pause Inspect live refresh\nt / u / v Inspect category / source / status filters\nf         Toggle Inspect failures-only filter\na / m     Related activity / message timeline\n[ / ]     First / next Inspect results page\no / n     Open / create project    q quit\n\nCommands receive explicit argv; no shell evaluation.\nInspect remains read-only. Memory queues are process-local."
		lines := strings.Split(text, "\n")
		offset := min(m.helpOffset, max(0, len(lines)-5))
		return strings.Join(lines[offset:], "\n") + "\n\nUp/Down scroll    Esc close"
	}
	if m.inputMode != "" {
		label := map[string]string{"project": "Open project directory (Tab completes directories)", "inspect-url": "Inspect dashboard URL (empty disables connection)", "inspect-headers": "Header environment variable name (JSON object)", "inspect-session": "Session headers (masked JSON object)", "inspect-search": "Inspect search (literal)", "inspect-category": "Inspect category (empty selects all)", "inspect-source": "Inspect source (empty selects all)", "inspect-status": "Inspect status (empty selects all)"}[m.inputMode]
		value := safe(m.input)
		if m.inputMode == "inspect-session" {
			value = strings.Repeat("*", min(40, len(m.input)))
		}
		return label + "\n\n> " + value + "_\n\nEnter apply    Esc cancel    Ctrl+U clear"
	}
	if m.palette {
		rows := m.paletteNames()
		return "Command palette\n\n> " + safe(m.search) + "_\n\n" + selectList(rows, m.selection, max(1, m.height-14)) + "\n\nEnter open    Esc close"
	}
	if m.form != nil {
		return m.formView()
	}
	switch m.section {
	case "Processes":
		return m.tasksView()
	case "Inspect":
		return m.inspectView()
	case "Create / Open":
		return "PROJECT\n\n" + safe(m.project) + "\n\nEnter / o  Open a generated project\nn          Create a project\n\nDirectory selection only reads the project manifest.\nActive tasks require stop confirmation before switching."
	case "Overview":
		title := "Ready"
		if m.project == "" {
			title = "Open or create a project"
		}
		return mint.Render(title) + "\n\nNo application starts when you navigate.\nChoose an operation, review arguments, then execute.\n\n" + m.operationList() + "\n\nMemory queues cannot communicate across processes."
	default:
		return strings.ToUpper(m.section) + "  " + safe(m.search) + "\n\n" + m.operationList() + "\n\nEnter opens typed arguments. Nothing runs until review."
	}
}

// operationList renders only the visible page around the selected action.
func (m *model) operationList() string {
	ops := m.filteredOperations()
	names := make([]string, len(ops))
	for i, op := range ops {
		names[i] = op.Name
	}
	return selectList(names, m.selection, max(1, m.height-15))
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
		warning := ""
		if f.Operation.Destructive {
			warning = "\nA destructive confirmation follows."
		}
		if f.Operation.Args[0] == "new" {
			warning = "\nGeneration writes a new directory and resolves dependencies.\nExternal services must be provisioned explicitly.\nInspect is opt-in; SQL storage needs explicit migrations."
		}
		return mint.Render("REVIEW  "+f.Operation.Name) + "\n\nProject: " + safe(m.project) + "\n\n" + safe(strings.Join(f.Args, " ")) + warning + "\n\nEnter execute    Esc edit"
	}
	var b strings.Builder
	b.WriteString(mint.Render(f.Operation.Name) + "\n\n")
	height := max(1, m.height-15)
	start := max(0, f.Focus-height+1)
	end := min(len(f.Operation.Fields), start+height)
	for i := start; i < end; i++ {
		field := f.Operation.Fields[i]
		value := safe(field.Value)
		if value == "" {
			if len(field.Choices) > 0 {
				value = "<choose: " + strings.Join(field.Choices, " | ") + ">"
			} else {
				value = "<empty>"
			}
		}
		line := fmt.Sprintf("  %-22s %s", field.Label, value)
		if i == f.Focus {
			line = mint.Render("> " + strings.TrimPrefix(line, "  "))
		}
		b.WriteString(line + "\n")
	}
	if len(f.Operation.Fields) > height {
		fmt.Fprintf(&b, "\nField %d / %d", f.Focus+1, len(f.Operation.Fields))
	}
	if f.Error != "" {
		b.WriteString("\n" + safe(f.Error))
	}
	b.WriteString("\n\nTab / arrows move    < > choose    Enter review    Esc cancel")
	return b.String()
}

// tasksView combines retained invocation states and a scrollable plain-text log.
func (m *model) tasksView() string {
	tasks := m.tasks.snapshot()
	var names []string
	for _, t := range tasks {
		label := strings.Join(t.Args, " ")
		if strings.Contains(strings.ToLower(label), strings.ToLower(m.search)) {
			names = append(names, fmt.Sprintf("#%d %-10s %s", t.ID, t.State, safe(label)))
		}
	}
	header := "TASKS  " + safe(m.search) + "\n" + selectList(names, m.selection, min(4, max(1, m.height-15)))
	if m.taskID == 0 {
		return header + "\n\nEnter opens output. s stop/cancel; r restarts a stopped task.\nCompleted invocations remain here until history is full."
	}
	return header + "\n\nOUTPUT #" + strconv.Itoa(m.taskID) + "  (PgUp/PgDown scroll)\n" + m.viewport.View() + "\n\ns / c stop/cancel    r restart    Enter view selected task"
}

// inspectView renders redacted tables, selected history, and bounded diagnostics.
func (m *model) inspectView() string {
	s := &m.inspect
	if s.client == nil {
		message := "No Inspect endpoint configured."
		if s.err != "" {
			message = safe(s.err)
		}
		return "INSPECT  read-only\n\n" + message + "\n\nEnter configures URL and header environment variable.\nCtrl+P: Inspect session headers supports masked session input.\nEnable Inspect explicitly in the project before connecting."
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
		b.WriteString(m.viewport.View() + "\n\na activity / m message timeline    Esc list    PgUp/PgDown scroll")
	} else {
		names := make([]string, len(s.page.Entries))
		for i, e := range s.page.Entries {
			flag := ""
			if e.Failed {
				flag = " !"
			}
			names[i] = fmt.Sprintf("%-11s %-12s %s%s", e.Category, e.Status, e.Title, flag)
		}
		b.WriteString("\nCATEGORY    STATUS       TITLE\n" + selectList(names, m.selection, max(1, m.height-22)))
		b.WriteString("\n\nEnter history    / search    t category    u source    v status\nf failures    p pause    r refresh    [ first / ] next page")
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
