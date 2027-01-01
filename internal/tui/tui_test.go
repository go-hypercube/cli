package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/go-hypercube/cli/internal/tui/inspectclient"
)

// testModel constructs an isolated project workspace with owned cleanup.
func testModel(t *testing.T, execute func(context.Context, []string, io.Writer) error) *model {
	t.Helper()
	project := testProject(t)
	ctx, cancel := context.WithCancel(t.Context())
	if execute == nil {
		execute = func(context.Context, []string, io.Writer) error {
			t.Error("navigation unexpectedly executed a command")
			return nil
		}
	}
	tasks := newManager(ctx, execute)
	workers := &sync.WaitGroup{}
	t.Cleanup(func() { cancel(); tasks.shutdown(); workers.Wait() })
	return newModel(ctx, Options{Project: project}, tasks, workers)
}

// testProject writes the minimal validated generated-project manifest.
func testProject(t *testing.T) string {
	t.Helper()
	directory := t.TempDir()
	if err := os.WriteFile(filepath.Join(directory, ".hypercube.json"), []byte(`{"version":2,"skeleton":2,"entry":"./cmd/app"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return directory
}

// press delivers ordinary keyboard events without a terminal or timer.
func press(name string) tea.KeyPressMsg {
	switch name {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	}
	return tea.KeyPressMsg{Code: rune(name[0]), Text: name}
}

// findForm finds one catalog action for invocation behavior tests.
func findForm(t *testing.T, name string) *form {
	t.Helper()
	for _, op := range operations() {
		if op.Name == name {
			return prepareForm(op)
		}
	}
	t.Fatalf("missing action %s", name)
	return nil
}

// setField supplies one explicitly selected typed value.
func setField(t *testing.T, f *form, name, value string) {
	t.Helper()
	for i := range f.Operation.Fields {
		if f.Operation.Fields[i].Label == name {
			f.Operation.Fields[i].Value = value
			return
		}
	}
	t.Fatalf("missing field %s", name)
}

// TestNavigationDoesNotBoot verifies that navigation and resizing never invoke CLI.
func TestNavigationDoesNotBoot(t *testing.T) {
	m := testModel(t, nil)
	for _, section := range sections {
		if section == "Inspect" {
			continue
		}
		m.navigate(section)
		_ = m.View()
	}
	m.key(press("right"))
	m.Update(tea.WindowSizeMsg{Width: 48, Height: 14})
	if !strings.Contains(m.View().Content, "Resize terminal") {
		t.Fatal("missing resize recovery screen")
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	if strings.Contains(m.View().Content, "Resize terminal") {
		t.Fatal("resize recovery did not restore workspace")
	}
}

// TestEveryOperationHasValidatedExplicitArgv checks complete command coverage.
func TestEveryOperationHasValidatedExplicitArgv(t *testing.T) {
	want := []string{"serve", "routes", "migrate up", "migrate status", "migrate rollback", "migrate down", "seed status", "seed run", "worker", "command list", "command run", "schedule list", "schedule run", "outbox status", "outbox relay", "outbox retry", "outbox prune", "make", "new"}
	found := map[string]bool{}
	for _, op := range operations() {
		t.Run(op.Name, func(t *testing.T) {
			f := prepareForm(op)
			for i := range f.Operation.Fields {
				field := &f.Operation.Fields[i]
				if field.Value == "" && len(field.Choices) > 0 {
					field.Value = field.Choices[0]
				}
				if field.Required && field.Value == "" {
					field.Value = "example"
				}
			}
			if op.Args[0] == "new" {
				setField(t, f, "directory", filepath.Join(t.TempDir(), "app"))
				setField(t, f, "module", "example.com/application")
			}
			args, err := f.invocation("/workspace/project")
			if err != nil {
				t.Fatal(err)
			}
			if op.Args[0] != "new" {
				if len(args) < 2 || args[0] != "--project" || args[1] != "/workspace/project" {
					t.Fatalf("missing explicit project: %v", args)
				}
			}
			found[strings.Join(op.Args, " ")] = true
		})
	}
	for _, name := range want {
		if !found[name] {
			t.Errorf("missing command form %s", name)
		}
	}
}

// TestCommandArgumentsRemainLiteral verifies no shell parsing or interpolation.
func TestCommandArgumentsRemainLiteral(t *testing.T) {
	f := findForm(t, "Command run")
	setField(t, f, "name", "rebuild")
	setField(t, f, "namespace", "plugin")
	literal := []string{"two words", "$(touch /tmp/never)", "; echo secret", `C:\work\app`}
	encoded, _ := json.Marshal(literal)
	setField(t, f, "arguments (JSON array)", string(encoded))
	args, err := f.invocation("/tmp/project with spaces")
	if err != nil {
		t.Fatal(err)
	}
	index := -1
	for i, arg := range args {
		if arg == "--" {
			index = i
			break
		}
	}
	if index < 0 || !reflect.DeepEqual(args[index+1:], literal) {
		t.Fatalf("arguments changed: %v", args)
	}
	if !strings.Contains(strings.Join(args, "|"), "command|run|rebuild|--namespace=plugin") {
		t.Fatalf("invalid FlagSet order %v", args)
	}
}

// TestCreationRequiresSelectionsAndPreservesDestination verifies safe wizard review.
func TestCreationRequiresSelectionsAndPreservesDestination(t *testing.T) {
	f := findForm(t, "Create project")
	destination := filepath.Join(t.TempDir(), "new-app")
	prefillCreate(f, []string{destination, "--module", "example.com/application", "--database", "none", "--cache", "memory", "--queue", "none", "--storage", "none", "--outbox=false", "--inspect=false"})
	args, err := f.invocation("")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(destination); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("review wrote destination")
	}
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--outbox=false") || strings.Contains(joined, "--inspect-store") {
		t.Fatalf("wrong disabled flags: %v", args)
	}
	setField(t, f, "database", "")
	if _, err := f.invocation(""); err == nil {
		t.Fatal("implicit database accepted")
	}
	setField(t, f, "database", "none")
	setField(t, f, "inspect", "true")
	setField(t, f, "inspect-store", "sql")
	if _, err := f.invocation(""); err == nil {
		t.Fatal("SQL Inspect without database accepted")
	}
	setField(t, f, "inspect-store", "memory")
	if _, err := f.invocation(""); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(destination, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := f.invocation(""); err == nil {
		t.Fatal("existing empty destination accepted")
	}
}

// TestDestructiveActionRequiresReviewAndConfirmation proves navigation cannot delete.
func TestDestructiveActionRequiresReviewAndConfirmation(t *testing.T) {
	executed := make(chan []string, 1)
	m := testModel(t, func(_ context.Context, args []string, _ io.Writer) error { executed <- args; return nil })
	m.openOperation("Migrate down")
	for i := 0; i < 10 && !m.form.Review; i++ {
		m.key(press("enter"))
	}
	if !m.form.Review {
		t.Fatal("did not enter review")
	}
	m.key(press("enter"))
	if m.confirmation != "destructive" {
		t.Fatal("destructive confirmation absent")
	}
	select {
	case <-executed:
		t.Fatal("ran before confirmation")
	default:
	}
	m.key(press("y"))
	select {
	case args := <-executed:
		if !strings.Contains(strings.Join(args, " "), "migrate down") {
			t.Fatal(args)
		}
	case <-t.Context().Done():
		t.Fatal("execution never started")
	}
	m.tasks.wg.Wait()
}

// TestTaskOwnershipCancellationAndLimits covers bounded execution and shutdown.
func TestTaskOwnershipCancellationAndLimits(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{}, 8)
	tasks := newManager(ctx, func(ctx context.Context, _ []string, out io.Writer) error {
		ReportStage(ctx, "building")
		ReportStage(ctx, "running")
		_, _ = io.WriteString(out, "ready\n")
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
	for range 8 {
		if _, err := tasks.start([]string{"serve"}); err != nil {
			t.Fatal(err)
		}
	}
	for range 8 {
		<-started
	}
	if _, err := tasks.start([]string{"worker"}); !errors.Is(err, ErrTaskLimit) {
		t.Fatalf("task cap: %v", err)
	}
	tasks.stop(1)
	if tasks.snapshot()[0].State != "stopping" && tasks.snapshot()[0].State != "canceled" {
		t.Fatal("stop not reflected")
	}
	tasks.shutdown()
	if tasks.active() != 0 {
		t.Fatal("shutdown left active executions")
	}
	for _, task := range tasks.snapshot() {
		if task.State != "canceled" || !strings.Contains(task.Logs.text(), "ready") {
			t.Fatalf("lost task history: %+v", task)
		}
	}
	if _, err := tasks.start(nil); !errors.Is(err, context.Canceled) {
		t.Fatal("shutdown admitted new work")
	}
}

// TestTaskHistoryBound retains at most 32 invocations, including active work.
func TestTaskHistoryBound(t *testing.T) {
	tasks := newManager(t.Context(), func(context.Context, []string, io.Writer) error { return nil })
	defer tasks.shutdown()
	for range 50 {
		if _, err := tasks.start([]string{"routes"}); err != nil {
			t.Fatal(err)
		}
		tasks.wg.Wait()
	}
	snapshots := tasks.snapshot()
	if len(snapshots) != 32 || snapshots[0].ID != 19 {
		t.Fatalf("history not bounded: %d", len(snapshots))
	}
}

// TestLogsBoundAndSanitizeAcrossWrites covers split escape attacks and memory caps.
func TestLogsBoundAndSanitizeAcrossWrites(t *testing.T) {
	b := &logBuffer{}
	for _, part := range []string{"safe\x1b[", "2Jclear\x1b]52;c;", "credential\aend\x00\u202e\n"} {
		_, _ = io.WriteString(b, part)
	}
	if got := b.text(); got != "safeclearend\n" {
		t.Fatalf("terminal controls leaked: %q", got)
	}
	_, _ = io.WriteString(b, strings.Repeat("x", 70<<10))
	if b.current.Len() > 64<<10 {
		t.Fatal("oversize line retained")
	}
	for range 40 {
		_, _ = io.WriteString(b, "\n"+strings.Repeat("x", 64<<10))
	}
	if b.bytes+b.current.Len() > 2<<20 {
		t.Fatal("pending line exceeded byte budget")
	}
	for range 2200 {
		_, _ = io.WriteString(b, "line\n")
	}
	if len(b.lines) > 2000 || !strings.Contains(b.text(), "discarded") {
		t.Fatal("line retention is unbounded")
	}
}

// TestSwitchStopsTasksBeforeChangingProject verifies the one-project boundary.
func TestSwitchStopsTasksBeforeChangingProject(t *testing.T) {
	started := make(chan struct{})
	stopped := make(chan struct{})
	m := testModel(t, func(ctx context.Context, _ []string, _ io.Writer) error {
		close(started)
		<-ctx.Done()
		close(stopped)
		return ctx.Err()
	})
	if _, err := m.launch([]string{"--project", m.project, "serve"}); err != nil {
		t.Fatal(err)
	}
	<-started
	previous := m.project
	next := testProject(t)
	m.inputMode = "project"
	m.input = next
	m.inputKey(press("enter"))
	if m.confirmation != "switch" || m.project != previous {
		t.Fatal("switched before confirmation")
	}
	cmd := m.confirmKey("y")
	if !m.switching {
		t.Fatal("switch did not block new commands")
	}
	msg := cmd()
	<-stopped
	m.Update(msg)
	if m.project != next || m.switching || m.tasks.active() != 0 {
		t.Fatal("project switch did not drain commands")
	}
}

// TestInspectOwnershipAndStaleResults verifies discarded Bubble Tea commands cannot leak.
func TestInspectOwnershipAndStaleResults(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { close(started); <-r.Context().Done() }))
	defer server.Close()
	m := testModel(t, nil)
	m.inspect.configure(server.URL, "")
	cmd := m.refreshInspect()
	if cmd == nil {
		t.Fatal("no refresh command")
	}
	<-started
	m.inspect.invalidate()
	m.workers.Wait()
	m.inspect.inflight = true
	m.Update(inspectMsg{generation: m.inspect.generation - 1, err: errors.New("obsolete")})
	if !m.inspect.inflight || m.inspect.err != "" {
		t.Fatal("obsolete response changed current refresh")
	}
}

// TestInspectAuthenticationPauseAndLastGoodData checks safe failure recovery state.
func TestInspectAuthenticationPauseAndLastGoodData(t *testing.T) {
	m := testModel(t, nil)
	m.inspect.page = inspectclient.Page{Entries: []inspectclient.Entry{{Observation: inspectclient.Observation{ID: "retained", Title: "Last known invocation"}}}}
	m.Update(inspectMsg{generation: m.inspect.generation, err: &inspectclient.StatusError{StatusCode: http.StatusUnauthorized}})
	if !m.inspect.paused || !m.inspect.stale || m.inspect.page.Entries[0].ID != "retained" {
		t.Fatal("auth failure lost data or kept polling")
	}
	m.inputMode = "inspect-session"
	m.input = `{"Authorization":"Bearer very-secret-value"}`
	m.width = 120
	m.height = 36
	if strings.Contains(m.View().Content, "very-secret-value") {
		t.Fatal("session header was visible")
	}
}

// TestResponsiveViewsStayWithinTerminal checks layout recovery, navigation, and plain text.
func TestResponsiveViewsStayWithinTerminal(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := testModel(t, nil)
	m.notice = ""
	m.project = "/workspace/example"
	for _, size := range [][2]int{{48, 14}, {60, 18}, {80, 24}, {120, 36}, {200, 60}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, section := range sections {
			m.section = section
			content := m.View().Content
			if strings.Contains(content, "\x1b") {
				t.Fatal("NO_COLOR emitted ANSI")
			}
			if len(strings.Split(content, "\n")) > size[1] {
				t.Fatalf("%v %s overflow height", size, section)
			}
			for _, line := range strings.Split(content, "\n") {
				if ansi.StringWidth(line) > size[0] {
					t.Fatalf("%v %s overflow width", size, section)
				}
			}
		}
	}
	m.width = 120
	m.height = 36
	m.section = "Overview"
	if strings.Contains(m.View().Content, "WORKSPACE") {
		t.Fatal("focused screen contains sidebar")
	}
	if destination := os.Getenv("HYPERCUBE_TUI_SNAPSHOTS"); destination != "" {
		var snapshots strings.Builder
		for _, size := range [][2]int{{60, 18}, {80, 24}, {120, 36}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			fmt.Fprintf(&snapshots, "%dx%d\n%s\n\n", size[0], size[1], m.View().Content)
		}
		if err := os.WriteFile(destination, []byte(snapshots.String()), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTypedValidationRejectsInvalidBudgets covers meaningful negative form paths.
func TestTypedValidationRejectsInvalidBudgets(t *testing.T) {
	for _, field := range []field{{Label: "concurrency", Value: "0", Kind: "positive"}, {Label: "timeout", Flag: "timeout", Value: "-1s", Kind: "duration"}, {Label: "job-timeout", Flag: "job-timeout", Value: "0s", Kind: "duration"}, {Label: "arguments", Value: `[1]`, Kind: "arguments"}, {Label: "enum", Value: "unexpected", Choices: []string{"valid"}}, {Label: "required", Required: true}} {
		if validateField(field) == nil {
			t.Errorf("accepted invalid field %+v", field)
		}
	}
	relay := findForm(t, "Outbox relay")
	setField(t, relay, "lease-duration", "20s")
	if _, err := relay.invocation("/project"); err == nil {
		t.Fatal("unsafe relay budgets accepted")
	}
}

// TestInspectRefreshSerializesRequests verifies reentry and two-second refresh gating.
func TestInspectRefreshSerializesRequests(t *testing.T) {
	calls := make(chan string, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls <- r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "entries") {
			_, _ = io.WriteString(w, `{"entries":[]}`)
		} else {
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer server.Close()
	m := testModel(t, nil)
	m.inspect.configure(server.URL, "")
	cmd := m.refreshInspect()
	if m.refreshInspect() != nil {
		t.Fatal("overlapping refresh admitted")
	}
	m.Update(cmd())
	if m.inspect.err != "" {
		t.Fatal(m.inspect.err)
	}
	m.section = "Inspect"
	m.inspect.attempted = time.Now()
	m.Update(heartbeatMsg(time.Now()))
	if m.inspect.inflight {
		t.Fatal("heartbeat refreshed before two seconds")
	}
	if len(calls) != 2 {
		t.Fatalf("wanted entries and diagnostics; got %d", len(calls))
	}
}

// TestRestartCannotCrossSelectedProject preserves the single-project session boundary.
func TestRestartCannotCrossSelectedProject(t *testing.T) {
	executed := make(chan []string, 3)
	m := testModel(t, func(_ context.Context, args []string, _ io.Writer) error { executed <- args; return nil })
	original := m.project
	if _, err := m.launch([]string{"--project", original, "routes"}); err != nil {
		t.Fatal(err)
	}
	m.tasks.wg.Wait()
	<-executed
	m.project = testProject(t)
	m.section = "Processes"
	m.key(press("r"))
	if !strings.Contains(m.notice, "previous project") {
		t.Fatal("old project replay was not explained")
	}
	select {
	case args := <-executed:
		t.Fatalf("replayed old project %v", args)
	default:
	}
	m.project = original
	m.tasks.mu.Lock()
	m.tasks.tasks[0].Args = []string{"--project", original, "migrate", "down"}
	m.tasks.mu.Unlock()
	m.key(press("r"))
	if m.confirmation != "destructive" {
		t.Fatal("destructive replay bypassed confirmation")
	}
	select {
	case args := <-executed:
		t.Fatalf("replayed destructive command without confirmation %v", args)
	default:
	}
}

// TestInspectTerminalControlsNeverReachRenderer checks hostile redacted metadata.
func TestInspectTerminalControlsNeverReachRenderer(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := testModel(t, nil)
	m.width = 120
	m.height = 36
	m.section = "Inspect"
	m.inspect.configure("http://localhost:8080/_inspect", "")
	attack := "title\x1b[2J\x1b]52;c;secret\a"
	m.inspect.detailID = "example"
	m.inspect.detail = &inspectclient.Entry{Observation: inspectclient.Observation{ID: "example", Title: attack, Error: attack, Data: map[string]string{attack: attack}}, Stages: []inspectclient.Stage{{Phase: attack, Error: attack}}}
	m.updateInspectDetail()
	if got := m.View().Content; strings.Contains(got, "\x1b") || strings.Contains(got, "secret") {
		t.Fatalf("hostile controls reached renderer: %q", got)
	}
}

// TestReviewedInvocationIsDiscardedOnProjectSwitch prevents hidden old-project review.
func TestReviewedInvocationIsDiscardedOnProjectSwitch(t *testing.T) {
	m := testModel(t, nil)
	previous := m.project
	m.openOperation("Migrate down")
	for i := 0; i < 10 && !m.form.Review; i++ {
		m.formKey(press("enter"))
	}
	old := append([]string(nil), m.form.Args...)
	if !m.form.Review {
		t.Fatal("missing review")
	}
	m.inputMode = "project"
	m.input = testProject(t)
	m.inputKey(press("enter"))
	if m.project == previous || m.form != nil || m.pendingArgs != nil {
		t.Fatal("project switch retained frozen invocation")
	}
	if _, err := m.launch(old); err == nil {
		t.Fatal("old project invocation accepted")
	}
	if !strings.Contains(m.notice, "previous project") {
		t.Fatal("central invocation project guard missing")
	}
}

// TestSessionHeadersRejectNull checks the strict masked authentication editor.
func TestSessionHeadersRejectNull(t *testing.T) {
	m := testModel(t, nil)
	m.options.InspectURL = "http://localhost:8080/_inspect"
	m.inputMode = "inspect-session"
	m.input = `{"Authorization":null}`
	m.inputKey(press("enter"))
	if m.inspect.client != nil || m.inputMode != "inspect-session" {
		t.Fatal("null header value accepted")
	}
	if strings.Contains(m.notice, "Authorization") {
		t.Fatal("authentication input leaked in diagnostic")
	}
}
