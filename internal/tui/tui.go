// Package tui provides an opt-in terminal workspace around the existing CLI.
package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"charm.land/bubbles/v2/textinput"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/go-hypercube/cli/internal/tui/inspectclient"
)

// Options supplies terminal streams and the existing command executor.
type Options struct {
	// Input supplies terminal input. The workspace never closes this stream.
	Input io.Reader
	// Output receives terminal rendering only.
	Output io.Writer
	// Project selects the session's initial project directory.
	Project string
	// ProjectExplicit distinguishes an explicitly requested path from startup discovery.
	ProjectExplicit bool
	// NoMotion disables decorative motion; the workspace uses no animations.
	NoMotion bool
	// InspectURL is an optional mounted read-only dashboard URL.
	InspectURL string
	// InspectHeadersEnv names an environment variable holding a JSON header object.
	InspectHeadersEnv string
	// CreateArgs opens the creation wizard and prefills an incomplete new command.
	CreateArgs []string
	// Execute invokes explicit CLI argv and must return promptly on cancellation.
	Execute func(context.Context, []string, io.Writer) error
}

// Run owns the terminal, every command, and every Inspect request until shutdown.
func Run(ctx context.Context, options Options) error {
	if options.Execute == nil {
		return errors.New("terminal workspace requires a command executor")
	}
	session, cancel := context.WithCancel(ctx)
	tasks := newManager(session, options.Execute)
	workers := &sync.WaitGroup{}
	defer func() { cancel(); tasks.shutdown(); workers.Wait() }()
	m := newModel(session, options, tasks, workers)
	_, err := tea.NewProgram(m, tea.WithInput(options.Input), tea.WithOutput(options.Output), tea.WithContext(session)).Run()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("terminal workspace: %w", err)
	}
	return nil
}

// model retains all session navigation, forms, tasks, and read-only Inspect data.
type model struct {
	// pendingInspectURL is committed only with accepted header settings.
	pendingInspectURL string
	// paletteOriginSearch and paletteOriginSelection restore the menu after palette dismissal.
	paletteOriginSearch    string
	paletteOriginSelection int
	// actionMenu identifies a focused secondary action menu.
	actionMenu string
	// actionOrigin restores the preceding entry selection on Back.
	actionOrigin int
	// ctx and workers own asynchronous dashboard requests.
	ctx     context.Context
	workers *sync.WaitGroup
	// tasks owns all project command executions.
	tasks *manager
	// options retains initial connection configuration.
	options Options
	// project is the sole selected project, with no bootstrap performed on selection.
	project string
	// switching blocks new task admission while the previous project drains.
	switching bool
	// width and height track the last terminal resize.
	width, height int
	// section selects the current focused destination.
	section string
	// palette, search, and selection control searchable action navigation.
	palette   bool
	search    string
	selection int
	// form is nil outside command editing and review.
	form *form
	// confirmation names an explicit pending destructive, switch, or quit decision.
	confirmation string
	// pendingArgs retains a reviewed destructive command.
	pendingArgs []string
	// pendingProject retains a validated switch destination.
	pendingProject string
	// inputMode and input handle open-project and Inspect filter editing.
	// inputEditor owns cursor editing; inputEditorMode identifies its context.
	inputEditor     textinput.Model
	inputEditorMode string
	inputMode       string
	input           string
	// pathChoices and pathIndex support filesystem directory completion.
	pathChoices []string
	pathIndex   int
	// notice contains bounded user-facing diagnostics.
	notice string
	// taskID selects retained command output.
	taskID int
	// viewport provides bounded scrolling for logs and detail panes.
	viewport viewport.Model
	// help toggles the keyboard reference; helpOffset scrolls small screens.
	help       bool
	helpOffset int
	// inspect stores bounded dashboard snapshots and request state.
	inspect inspectState
}

// sections lists stable workspace destinations.
var sections = []string{"Overview", "Run", "Routes", "Database", "Commands", "Generate", "Outbox", "Processes", "Inspect", "Create / Open"}

// mint and muted provide restrained terminal branding.
var (
	mint  = lipgloss.NewStyle().Foreground(lipgloss.Color("6"))
	muted = lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
)

// newModel prepares a session without executing project commands.
func newModel(ctx context.Context, options Options, tasks *manager, workers *sync.WaitGroup) *model {
	m := &model{ctx: ctx, workers: workers, tasks: tasks, options: options, width: 80, height: 24, section: "Overview", project: options.Project, viewport: viewport.New()}
	if m.project == "" {
		m.project = "."
	}
	if project, err := projectPath(m.project); err == nil {
		m.project = project
	} else {
		if !errors.Is(err, ErrProjectNotFound) || options.ProjectExplicit {
			m.notice = err.Error()
			m.inputMode = "project"
			m.input = m.project
		}
		m.project = ""
	}
	m.inspect.configure(options.InspectURL, options.InspectHeadersEnv)
	if options.CreateArgs != nil {
		for _, op := range operations() {
			if op.Args[0] == "new" {
				m.form = prepareForm(op)
				prefillCreate(m.form, options.CreateArgs)
				m.section = "Overview"
				for _, index := range m.form.visibleFields() {
					v := m.form.Operation.Fields[index]
					if v.Required && v.Value == "" {
						m.form.Focus = index
						break
					}
				}
				break
			}
		}
	}
	m.resize()
	return m
}

// Init schedules the owned session heartbeat; it never boots a project.
func (m *model) Init() tea.Cmd {
	if m.form != nil {
		return tea.Batch(heartbeat(), m.form.initStep(m.width-4, m.bodyHeight()))
	}
	return heartbeat()
}

// heartbeatMsg updates task snapshots and coordinates live refresh timing.
type heartbeatMsg time.Time

// switchedMsg confirms that canceled tasks have all returned before switching.
type switchedMsg struct{ project string }

// heartbeat requests a periodic redraw without decorative animation.
func heartbeat() tea.Cmd {
	return tea.Tick(250*time.Millisecond, func(t time.Time) tea.Msg { return heartbeatMsg(t) })
}

// Update handles terminal events without running IO on the renderer goroutine.
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	defer m.resize()
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resize()
	case heartbeatMsg:
		if m.section == "Processes" {
			m.updateLogs()
		}
		var refresh tea.Cmd
		if m.shouldRefreshInspect() && time.Since(m.inspect.attempted) >= 2*time.Second {
			refresh = m.refreshInspect()
		}
		return m, tea.Batch(heartbeat(), refresh)
	case inspectMsg:
		if msg.generation != m.inspect.generation {
			return m, nil
		}
		m.inspect.inflight = false
		if msg.err != nil {
			m.inspect.err = msg.err.Error()
			m.inspect.stale = true
			var status *inspectclient.StatusError
			if errors.As(msg.err, &status) && (status.StatusCode == http.StatusUnauthorized || status.StatusCode == http.StatusForbidden) {
				m.inspect.paused = true
				m.inspect.err = "Authentication required; update Inspect headers to resume"
			}
		} else {
			m.inspect.page = msg.page
			m.inspect.diagnostics = msg.diagnostics
			m.inspect.detail = msg.detail
			m.inspect.related = msg.related
			m.inspect.err = ""
			m.inspect.stale = false
			m.inspect.updated = time.Now()
		}
		m.updateInspectDetail()
	case switchedMsg:
		m.switching = false
		m.selectProject(msg.project)
	case tea.PasteMsg:
		if m.form != nil && !m.form.Review {
			return m, m.form.updateStep(msg, m.project)
		}
		if m.inputMode != "" {
			msg.Content = bounded(safe(msg.Content))
			return m, m.updateInput(msg)
		}
		m.appendInput(safe(msg.Content))
	case tea.KeyPressMsg:
		return m, m.key(msg)
	}
	if m.form != nil && !m.form.Review {
		return m, m.form.updateStep(msg, m.project)
	}
	return m, nil
}

// key routes keyboard input through overlays before workspace navigation.
func (m *model) key(key tea.KeyPressMsg) tea.Cmd {
	k := key.String()
	if k == "ctrl+c" {
		if m.confirmation != "" {
			m.confirmation = ""
			return nil
		}
		if m.form != nil {
			m.form = nil
			return nil
		}
		if m.inputMode != "" {
			m.inputMode = ""
			m.input = ""
			m.inputEditor = textinput.New()
			m.inputEditorMode = ""
			m.pendingInspectURL = ""
			m.pathChoices = nil
			return nil
		}
		if m.section == "Processes" && m.taskID != 0 {
			t := m.currentTask()
			if taskActive(t.State) {
				m.tasks.stop(t.ID)
				return nil
			}
		}
		if m.tasks.active() == 0 {
			return tea.Quit
		}
		m.confirmation = "quit"
		return nil
	}

	if m.switching {
		return nil
	}
	if k == "ctrl+p" && m.form == nil && m.inputMode == "" && m.actionMenu == "" && !m.help && m.confirmation == "" && m.width >= 60 && m.height >= 18 {
		if m.palette {
			m.closePalette()
		} else {
			m.paletteOriginSearch = m.search
			m.paletteOriginSelection = m.selection
			m.palette = true
			m.search = ""
			m.selection = 0
		}
		return nil
	}
	if m.confirmation != "" {
		return m.confirmKey(k)
	}
	if m.width < 60 || m.height < 18 {
		if k == "q" && m.form == nil && m.inputMode == "" {
			if m.tasks.active() > 0 {
				m.confirmation = "quit"
				return nil
			}
			return tea.Quit
		}
		return nil
	}

	if m.help {
		switch k {
		case "down", "j", "pgdown":
			m.helpOffset = min(19, m.helpOffset+1)
		case "up", "k", "pgup":
			m.helpOffset = max(0, m.helpOffset-1)
		}
		if k == "esc" || k == "?" || k == "enter" {
			m.help = false
		}
		return nil
	}
	if m.confirmation != "" {
		return m.confirmKey(k)
	}
	if m.actionMenu != "" {
		return m.updateInspectActions(key)
	}
	if m.inputMode != "" {
		return m.inputKey(key)
	}
	if m.palette {
		return m.paletteKey(key)
	}
	if m.form != nil {
		return m.formKey(key)
	}

	if m.section != "Processes" && m.section != "Inspect" {
		switch k {
		case "enter", "esc", "up", "down", "j", "k", "left", "right", "tab":
			return m.updateMenu(key)
		}
	}

	switch k {
	case "?":
		m.help = true
		m.helpOffset = 0
	case "q":
		m.confirmation = "quit"
	case "esc":
		if m.section == "Processes" {
			if m.taskID != 0 {
				m.taskID = 0
				return nil
			}
			return m.navigate("Overview")
		}
		if m.section == "Inspect" && m.inspect.detailID == "" {
			return m.navigate("Overview")
		}
		if m.inspect.detailID != "" {
			m.inspect.invalidate()
		}
		m.search = ""
		m.inspect.detailID = ""
		m.viewport.GotoTop()
	case "/":
		if m.section == "Inspect" {
			m.inputMode = "inspect-search"
			m.input = m.inspect.query.Search
		} else {
			return m.beginInput("menu-filter", m.search)
		}
	case "up", "k":
		m.selection = max(0, m.selection-1)
	case "down", "j":
		m.selection++
	case "enter":
		return m.activate()
	case "o":
		m.inputMode = "project"
		m.input = m.project
		m.pathChoices = nil
	case "n":
		return m.openOperation("Create project")
	case "s", "c":
		if m.section == "Processes" {
			if t := m.selectedTask(); t.ID != 0 {
				m.tasks.stop(t.ID)
			}
			m.notice = "Cancellation requested; waiting for the command to stop"
		}
	case "r":
		switch m.section {
		case "Processes":
			t := m.selectedTask()
			if m.taskID != 0 {
				t = m.currentTask()
			}
			if t.ID != 0 {
				if len(t.Args) > 0 && t.Args[0] == "new" {
					m.notice = "Creation cannot be restarted over an existing directory; review output for recovery"
					return nil
				}
				if taskActive(t.State) {
					m.notice = "Stop the task before restarting it"
				} else {
					if project := invocationProject(t.Args); project != "" && project != m.project {
						m.notice = "This task belongs to a previous project; open that project before restarting"
					} else if destructiveArgs(t.Args) {
						m.pendingArgs = append([]string(nil), t.Args...)
						m.confirmation = "destructive"
					} else {
						_, _ = m.launch(t.Args)
					}
				}
			}
		case "Inspect":
			return m.refreshInspect()
		}
	case "p":
		if m.section == "Inspect" {
			m.inspect.paused = !m.inspect.paused
			if m.inspect.paused {
				m.inspect.invalidate()
			}
		}
	case "f":
		if m.section == "Inspect" {
			m.inspect.invalidate()
			m.inspect.query.Failures = !m.inspect.query.Failures
			m.inspect.query.Cursor = ""
			return m.refreshInspect()
		}
	case "t":
		if m.section == "Inspect" {
			m.inputMode = "inspect-category"
			m.input = m.inspect.query.Category
		}
	case "u":
		if m.section == "Inspect" {
			m.inputMode = "inspect-source"
			m.input = m.inspect.query.Source
		}
	case "v":
		if m.section == "Inspect" {
			m.inputMode = "inspect-status"
			m.input = m.inspect.query.Status
		}
	case "a":
		if m.section == "Inspect" {
			m.inspect.invalidate()
			m.actionOrigin = m.selection
			m.actionMenu = "inspect"
			m.selection = 0
			return nil
		}
	case "m":
		if m.section == "Inspect" && m.inspect.detailID != "" {
			m.inspect.invalidate()
			m.inspect.by = "message"
			return m.refreshInspect()
		}
	case "]":
		if m.section == "Inspect" && m.inspect.page.Next != "" {
			m.inspect.invalidate()
			m.inspect.query.Cursor = m.inspect.page.Next
			m.selection = 0
			return m.refreshInspect()
		}
	case "[":
		if m.section == "Inspect" {
			m.inspect.invalidate()
			m.inspect.query.Cursor = ""
			m.selection = 0
			return m.refreshInspect()
		}
	case "pgup", "pgdown", "home", "end":
		m.viewport, _ = m.viewport.Update(key)
	}
	return nil
}

// navigate changes screens while preserving all running processes and form state.
func (m *model) navigate(section string) tea.Cmd {
	if m.section == "Inspect" && section != "Inspect" {
		m.inspect.invalidate()
	}
	m.section = section
	m.search = ""
	m.selection = 0
	m.viewport.GotoTop()
	if section == "Processes" {
		m.taskID = 0
		m.updateLogs()
	}
	if section == "Inspect" {
		m.updateInspectDetail()
		return m.refreshInspect()
	}
	return nil
}

// activate opens the selected action, task, or read-only observation.
func (m *model) activate() tea.Cmd {
	switch m.section {
	case "Overview", "Routes", "Database", "Commands", "Generate", "Outbox":
		ops := m.filteredOperations()
		if len(ops) > 0 {
			return m.openOperation(ops[m.selection%len(ops)].Name)
		}
	case "Processes":
		if createdProject(m.currentTask()) {
			return m.openCreatedProject()
		}
		t := m.selectedTask()
		m.taskID = t.ID
		m.updateLogs()
	case "Create / Open":
		m.inputMode = "project"
		m.input = m.project
	case "Inspect":
		if m.inspect.client == nil {
			m.inputMode = "inspect-url"
			m.input = m.options.InspectURL
		} else if len(m.inspect.page.Entries) > 0 {
			e := m.inspect.page.Entries[m.selection%len(m.inspect.page.Entries)]
			m.inspect.invalidate()
			m.inspect.detailID = e.ID
			m.inspect.by = "activity"
			return m.refreshInspect()
		}
	}
	return nil
}

// openOperation selects a fresh editable typed operation form.
func (m *model) openOperation(name string) tea.Cmd {
	for _, op := range operations() {
		if op.Name == name {
			m.form = prepareForm(op)
			m.palette = false
			return m.form.initStep(m.width-4, m.bodyHeight())
		}
	}
	return nil
}

// filteredOperations applies a literal case-insensitive palette filter.
func (m *model) filteredOperations() []operation {
	var result []operation
	for _, op := range operations() {
		if !operationSection(op, m.section) {
			continue
		}
		if strings.Contains(strings.ToLower(op.Name), strings.ToLower(m.search)) {
			result = append(result, op)
		}
	}
	return result
}

// paletteKey edits the action query or opens its selected command form.
func (m *model) paletteKey(key tea.KeyPressMsg) tea.Cmd {
	switch key.String() {
	case "esc":
		m.closePalette()
	case "up":
		m.selection = max(0, m.selection-1)
	case "down":
		m.selection++
	case "enter":
		names := m.paletteNames()
		if len(names) > 0 {
			name := names[m.selection%len(names)]
			m.closePalette()
			switch name {
			case "Help":
				m.help = true
			case "Inspect session headers":
				m.inputMode = "inspect-session"
				m.input = ""
			case "Open project":
				m.inputMode = "project"
				m.input = m.project
			case "Inspect connection":
				m.inputMode = "inspect-url"
				m.input = m.options.InspectURL
			case "Processes", "Inspect", "Overview", "Run", "Routes", "Database", "Commands", "Generate", "Outbox", "Create / Open":
				return m.navigate(name)
			default:
				return m.openOperation(name)
			}
		}
	case "backspace":
		m.search = popRune(m.search)
		m.selection = 0
	default:
		if key.Text != "" {
			m.search = bounded(m.search + key.Text)
			m.selection = 0
		}
	}
	return nil
}

// paletteNames combines screen navigation and every supported operation.
func (m *model) paletteNames() []string {
	all := append([]string{"Open project", "Inspect connection", "Inspect session headers"}, sections...)
	for _, op := range operations() {
		all = append(all, op.Name)
	}
	if m.project == "" {
		all = []string{"Open project", "Create project", "Help", "Inspect", "Inspect connection", "Inspect session headers"}
	} else {
		all = append(all, "Help")
	}
	var result []string
	for _, name := range all {
		if strings.Contains(strings.ToLower(name), strings.ToLower(m.search)) {
			result = append(result, name)
		}
	}
	return result
}

// formKey edits one typed argument or advances through review and confirmation.
func (m *model) formKey(key tea.KeyPressMsg) tea.Cmd {
	f := m.form
	k := key.String()
	if f.Review {
		switch k {
		case "esc":
			f.CommandDetails = false
			f.ReviewOffset = 0
			f.Review = false
			return f.initStep(m.width-4, m.bodyHeight())
		case "v":
			f.CommandDetails = !f.CommandDetails
			f.ReviewOffset = 0
		case "pgdown":
			f.ReviewOffset += max(1, m.bodyHeight()-2)
		case "pgup":
			f.ReviewOffset = max(0, f.ReviewOffset-max(1, m.bodyHeight()-2))
		case "enter":
			if f.Operation.Destructive {
				m.pendingArgs = f.Args
				m.confirmation = "destructive"
			} else {
				_ = m.admitReviewed()
			}
		}
		return nil
	}
	if k == "esc" {
		m.form.Args = nil
		if f.Drafts == nil {
			f.Drafts = map[int]string{}
		}
		f.Drafts[f.Focus] = f.Draft
		if len(f.History) > 0 {
			last := len(f.History) - 1
			f.Focus = f.History[last]
			f.History = f.History[:last]
			f.Error = ""
			return f.initStep(m.width-4, m.bodyHeight())
		}
		if f.Focus == len(f.Operation.Fields) && len(f.visibleFields()) == 0 {
			m.form = nil
			return nil
		}
		if f.Focus == 0 {
			m.form = nil
			return nil
		}
		indices := f.visibleFields()
		previous := 0
		for _, i := range indices {
			if i >= f.Focus {
				break
			}
			previous = i
		}
		f.Focus = previous
		f.Error = ""
		return f.initStep(m.width-4, m.bodyHeight())
	}
	return f.updateStep(key, m.project)
}

// launch delegates only validated CLI argv and retains the resulting task.
func (m *model) launch(args []string) (int, error) {
	if m.switching {
		m.notice = "Wait for project tasks to stop before launching work"
		return 0, errors.New(m.notice)
	}
	if project := invocationProject(args); project != "" && project != m.project {
		m.notice = "Invocation belongs to a previous project; review it again for the selected project"
		return 0, errors.New(m.notice)
	}
	id, err := m.tasks.start(args)
	if err != nil {
		m.notice = err.Error()
		return 0, err
	}
	m.taskID = id
	m.section = "Processes"
	m.notice = ""
	m.updateLogs()
	return id, nil
}

// confirmKey requires an affirmative key for destructive actions and shutdown.
func (m *model) confirmKey(k string) tea.Cmd {
	if k == "esc" || k == "n" {
		m.confirmation = ""
		return nil
	}
	if k != "y" && k != "enter" {
		return nil
	}
	action := m.confirmation
	m.confirmation = ""
	switch action {
	case "quit":
		return tea.Quit
	case "destructive":
		if m.form != nil {
			_ = m.admitReviewed()
		} else {
			_, _ = m.launch(m.pendingArgs)
		}
		m.pendingArgs = nil
	case "switch":
		project := m.pendingProject
		m.switching = true
		m.tasks.stop(0)
		m.notice = "Stopping project tasks before switching..."
		m.workers.Add(1)
		done := make(chan tea.Msg, 1)
		go func() { defer m.workers.Done(); m.tasks.wg.Wait(); done <- switchedMsg{project} }()
		return func() tea.Msg {
			select {
			case msg := <-done:
				return msg
			case <-m.ctx.Done():
				return nil
			}
		}
	}
	return nil
}

// inputKey edits project paths, connection settings, and Inspect filters.
func (m *model) inputKey(key tea.KeyPressMsg) tea.Cmd {
	m.ensureInputEditor()
	switch key.String() {
	case "enter", "esc", "tab", "ctrl+u":
	default:
		return m.updateInput(key)
	}
	defer func() {
		if m.inputMode == "" {
			m.inputEditor = textinput.New()
			m.inputEditorMode = ""
		} else {
			m.inputEditor.SetValue(m.input)
		}
	}()

	switch key.String() {
	case "esc":
		m.input = ""
		m.inputMode = ""
		m.pendingInspectURL = ""
		m.pathChoices = nil
	case "backspace":
		m.input = popRune(m.input)
		m.pathChoices = nil
	case "ctrl+u":
		m.input = ""
		m.pathChoices = nil
	case "tab":
		if m.inputMode == "project" {
			m.completePath()
		}
	case "enter":
		switch m.inputMode {
		case "project":
			project, err := projectPath(m.input)
			if err != nil {
				m.notice = err.Error()
				return nil
			}
			m.inputMode = ""
			if project == m.project {
				return nil
			}
			if m.tasks.active() > 0 {
				m.pendingProject = project
				m.confirmation = "switch"
			} else {
				m.selectProject(project)
			}
		case "menu-filter":
			m.search = m.input
			m.selection = 0
			m.inputMode = ""
			return nil
		case "inspect-url":
			m.pendingInspectURL = m.input
			m.inputMode = "inspect-headers"
			m.input = m.options.InspectHeadersEnv
		case "inspect-session":
			var raw map[string]json.RawMessage
			if json.Unmarshal([]byte(m.input), &raw) != nil || raw == nil {
				m.notice = "Session headers require a JSON object of string values"
				return nil
			}
			headers := make(map[string]string, len(raw))
			for key, encoded := range raw {
				var value string
				if len(encoded) == 0 || encoded[0] != '"' || json.Unmarshal(encoded, &value) != nil {
					m.notice = "Session headers require a JSON object of string values"
					return nil
				}
				headers[key] = value
			}
			client, err := inspectclient.New(m.options.InspectURL, headers)
			if err != nil {
				m.notice = "Invalid Inspect URL or session headers"
				return nil
			}
			m.inspect.invalidate()
			m.inspect.client = client
			m.inspect.paused = false
			m.inspect.err = ""
			m.input = ""
			m.inputMode = ""
			return m.refreshInspect()
		case "inspect-headers":
			if m.pendingInspectURL != "" {
				headers, err := inspectclient.HeadersFromEnv(m.input)
				if err != nil {
					m.notice = "Inspect header settings are invalid"
					return nil
				}
				if _, err := inspectclient.New(m.pendingInspectURL, headers); err != nil {
					m.notice = "Inspect URL or header settings are invalid"
					return nil
				}
			}
			m.options.InspectURL = m.pendingInspectURL
			m.pendingInspectURL = ""
			m.options.InspectHeadersEnv = m.input
			m.inputMode = ""
			m.inspect.configure(m.options.InspectURL, m.input)
			return m.refreshInspect()
		default:
			switch m.inputMode {
			case "inspect-search":
				m.inspect.query.Search = m.input
			case "inspect-category":
				m.inspect.query.Category = m.input
			case "inspect-source":
				m.inspect.query.Source = m.input
			case "inspect-status":
				m.inspect.query.Status = m.input
			}
			m.inspect.invalidate()
			m.inspect.query.Cursor = ""
			m.inputMode = ""
			return m.refreshInspect()
		}
	default:
		if key.Text != "" {
			m.input = bounded(m.input + key.Text)
			m.pathChoices = nil
		}
	}
	return nil
}

// completePath cycles directory matches without opening or booting any project.
func (m *model) completePath() {
	if m.pathChoices == nil {
		directory, prefix := filepath.Split(m.input)
		if directory == "" {
			directory = "."
		}
		file, err := os.Open(directory)
		if err != nil {
			return
		}
		entries, _ := file.ReadDir(200)
		_ = file.Close()
		for _, entry := range entries {
			if len(m.pathChoices) >= 100 {
				break
			}
			if entry.IsDir() && strings.HasPrefix(entry.Name(), prefix) {
				m.pathChoices = append(m.pathChoices, filepath.Join(directory, entry.Name())+string(os.PathSeparator))
			}
		}
		m.pathIndex = 0
	}
	if len(m.pathChoices) > 0 {
		m.input = m.pathChoices[m.pathIndex%len(m.pathChoices)]
		m.pathIndex++
	}
}

// appendInput safely applies bracketed paste to the current text field.
func (m *model) appendInput(text string) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\n", " "), "\r", "")
	if m.inputMode != "" {
		m.input = bounded(m.input + text)
	} else if m.palette {
		m.search = bounded(m.search + text)
	} else if m.form != nil && !m.form.Review {
		field := &m.form.Operation.Fields[m.form.Focus]
		if len(field.Choices) == 0 {
			field.Value = bounded(field.Value + text)
		}
	}
}

// popRune removes one Unicode code point from an editable value.
func popRune(s string) string {
	if s == "" {
		return s
	}
	_, size := utf8.DecodeLastRuneInString(s)
	return s[:len(s)-size]
}

// selectedTask returns the selected retained invocation, or a zero snapshot.
func (m *model) selectedTask() task {
	if m.taskID != 0 {
		return m.currentTask()
	}
	tasks := m.tasks.snapshot()
	var rows []task
	for _, t := range tasks {
		if strings.Contains(strings.ToLower(strings.Join(t.Args, " ")), strings.ToLower(m.search)) {
			rows = append(rows, t)
		}
	}
	if len(rows) == 0 {
		return task{}
	}
	return rows[m.selection%len(rows)]
}

// updateLogs refreshes the selected task viewport while keeping user scroll position.
func (m *model) updateLogs() {
	for _, t := range m.tasks.snapshot() {
		if t.ID == m.taskID {
			bottom := m.viewport.AtBottom()
			m.viewport.SetContent(t.Logs.text())
			if bottom {
				m.viewport.GotoBottom()
			}
			return
		}
	}
}

// bodyHeight returns the available space below the single-line screen title.
func (m *model) bodyHeight() int {
	return measureLayout(m.width, m.height, m.selectionInfo()).BodyHeight
}

// resize sizes owned viewports using the same geometry as the frame renderer.
func (m *model) resize() {
	layout := measureLayout(m.width, m.height, m.selectionInfo())
	if m.form != nil {
		m.form.resizeStep(layout.BodyWidth, layout.BodyHeight)
	}
	m.inputEditor.SetWidth(max(1, layout.BodyWidth-4))
	m.viewport.SetWidth(layout.BodyWidth)
	m.viewport.SetHeight(max(1, layout.BodyHeight-8))
}

// operationSection groups all command forms into user-facing destinations.
func operationSection(op operation, section string) bool {
	command := op.Args[0]
	switch section {
	case "Routes":
		return command == "routes"
	case "Database":
		return command == "migrate" || command == "seed"
	case "Commands":
		return command == "command" || command == "schedule"
	case "Generate":
		return command == "make"
	case "Run":
		return command == "serve" || command == "worker"
	case "Outbox":
		return command == "outbox"
	default:
		return true
	}
}

// bounded limits editable values to a valid UTF-8 64 KiB string.
func bounded(value string) string {
	if len(value) <= 64<<10 {
		return value
	}
	value = value[:64<<10]
	for !utf8.ValidString(value) {
		value = value[:len(value)-1]
	}
	return value
}

// invocationProject extracts the explicit project owned by a retained invocation.
func invocationProject(args []string) string {
	for i, arg := range args {
		if arg == "--project" && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// destructiveArgs ensures replay never bypasses a destructive confirmation.
func destructiveArgs(args []string) bool {
	for i, arg := range args {
		if i+1 >= len(args) {
			continue
		}
		action := args[i+1]
		if arg == "migrate" && (action == "down" || action == "rollback") || arg == "seed" && action == "run" || arg == "outbox" && action == "prune" {
			return true
		}
	}
	return false
}

// selectProject invalidates frozen invocations before replacing the session project.
func (m *model) selectProject(project string) {
	m.project = project
	m.pendingProject = ""
	m.form = nil
	m.pendingArgs = nil
	m.confirmation = ""
	m.inputMode = ""
	m.input = ""
	m.palette = false
	m.inspect.invalidate()
	m.inspect.detailID = ""
	m.inspect.detail = nil
	m.section = "Overview"
	m.notice = "Project opened: " + project
}
