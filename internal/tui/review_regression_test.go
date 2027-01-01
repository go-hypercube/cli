package tui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// TestCanceledInspectConnectionCannotRedirectHeaders keeps credentials on the confirmed endpoint.
func TestCanceledInspectConnectionCannotRedirectHeaders(t *testing.T) {
	var originalCalls, candidateCalls atomic.Int32
	original := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { originalCalls.Add(1); _, _ = io.WriteString(w, "{}") }))
	defer original.Close()
	candidate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { candidateCalls.Add(1); _, _ = io.WriteString(w, "{}") }))
	defer candidate.Close()
	m := testModel(t, nil)
	m.options.InspectURL = original.URL + "/inspect"
	m.inspect.configure(m.options.InspectURL, "")
	m.beginInput("inspect-url", candidate.URL+"/inspect")
	m.inputKey(press("enter"))
	m.inputKey(press("esc"))
	m.beginInput("inspect-session", `{"Authorization":"test-token"}`)
	m.inputKey(press("enter"))
	m.workers.Wait()
	if candidateCalls.Load() != 0 || originalCalls.Load() == 0 || m.options.InspectURL != original.URL+"/inspect" {
		t.Fatal("canceled URL redirected session credentials")
	}
}

// TestChoiceAcceptanceMatchesVisibleSelection covers Huh jumps and filter keys before acceptance.
func TestChoiceAcceptanceMatchesVisibleSelection(t *testing.T) {
	for _, keys := range [][]tea.KeyPressMsg{{{Code: tea.KeyEnd}}, {{Code: 'G', Text: "G"}}, {{Code: '/', Text: "/"}, {Code: 'm', Text: "m"}, {Code: 'y', Text: "y"}, {Code: 's', Text: "s"}, {Code: 'q', Text: "q"}, {Code: 'l', Text: "l"}}} {
		f := findForm(t, "Create project")
		f.Focus = 2
		f.initStep(76, 18)
		for _, key := range keys {
			f.updateStep(key, "")
		}
		selected := ""
		for _, line := range strings.Split(ansi.Strip(f.stepView()), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "> ") {
				selected = strings.TrimPrefix(line, "> ")
			}
		}
		if selected == "" {
			t.Fatal("choice has no visible selection")
		}
		f.updateStep(press("enter"), "")
		if f.Operation.Fields[2].Value != selected {
			t.Fatalf("visible %q accepted %q", selected, f.Operation.Fields[2].Value)
		}
	}
}

// TestSmallTerminalPreservesQuitConfirmation protects active tasks and editor ownership during resize.
func TestSmallTerminalPreservesQuitConfirmation(t *testing.T) {
	m := testModel(t, func(ctx context.Context, _ []string, _ io.Writer) error { <-ctx.Done(); return ctx.Err() })
	if _, err := m.launch([]string{"--project", m.project, "serve"}); err != nil {
		t.Fatal(err)
	}
	m.navigate("Overview")
	m.Update(tea.WindowSizeMsg{Width: 48, Height: 14})
	if cmd := m.key(press("q")); cmd != nil || m.confirmation != "quit" {
		t.Fatal("small terminal bypassed quit confirmation")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "Exit workspace") {
		t.Fatal("resize screen hides confirmation")
	}
	if cmd := m.key(press("enter")); cmd == nil {
		t.Fatal("small terminal cannot confirm exit")
	}
	m.confirmation = ""
	m.openOperation("Create project")
	if cmd := m.key(press("q")); cmd != nil || m.form == nil {
		t.Fatal("small terminal quit while editing")
	}
}

// TestPaletteRestoresMenuAndHidesUnavailableActions keeps palette state separate from navigation.
func TestPaletteRestoresMenuAndHidesUnavailableActions(t *testing.T) {
	m := testModel(t, nil)
	m.selection = 2
	m.key(tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl})
	m.search = "no matching result"
	m.key(press("esc"))
	if m.search != "" || m.selection != 2 || len(m.menuItems()) == 0 {
		t.Fatal("palette query leaked into menu")
	}
	m.project = ""
	for _, name := range m.paletteNames() {
		if name == "Serve" || name == "Worker" || strings.HasPrefix(name, "Migrate") {
			t.Fatal("palette exposed unavailable project operation")
		}
	}
}

// TestPaletteLastChoiceVisible reserves space for the query and pagination indicator.
func TestPaletteLastChoiceVisible(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := testModel(t, nil)
	m.width, m.height = 60, 18
	m.palette = true
	names := m.paletteNames()
	m.selection = len(names) - 1
	if !strings.Contains(m.View().Content, "> "+names[len(names)-1]) {
		t.Fatal("palette clipped its highlighted last choice")
	}
}

// TestReviewWrapsValuesAndSeparatesArguments preserves long destinations and literal argv boundaries.
func TestReviewWrapsValuesAndSeparatesArguments(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := testModel(t, nil)
	m.openOperation("Create project")
	path := "/" + strings.Repeat("folder/", 15) + "final-dir"
	setField(t, m.form, "directory", path)
	m.form.Review = true
	if !strings.Contains(m.View().Content, "final-dir") {
		t.Fatal("review truncated destination suffix")
	}
	m.form.CommandDetails = true
	m.form.Args = []string{"command", "run", "Example", "--", "one two", "three"}
	content := m.formView()
	if !strings.Contains(content, `"one two"`) || !strings.Contains(content, `"three"`) {
		t.Fatal("exact arguments lost their boundaries")
	}
}

// TestCatalogDescriptionsExplainChoices requires useful context for operations and driver selections.
func TestCatalogDescriptionsExplainChoices(t *testing.T) {
	for _, op := range operations() {
		if op.Description == "" {
			t.Errorf("missing operation information for %s", op.Name)
		}
		if op.Name != "Create project" {
			continue
		}
		for _, f := range op.Fields {
			if f.Label == "database" || f.Label == "cache" || f.Label == "queue" || f.Label == "storage" {
				for _, choice := range f.Choices {
					if f.ChoiceDescriptions[choice] == "" {
						t.Errorf("missing information for %s/%s", f.Label, choice)
					}
				}
			}
		}
	}
}

// TestPathCompletionInvalidatesAfterEdit prevents Tab from replacing newly typed or pasted paths.
func TestPathCompletionInvalidatesAfterEdit(t *testing.T) {
	for _, paste := range []bool{false, true} {
		m := testModel(t, nil)
		base := t.TempDir()
		if err := os.Mkdir(filepath.Join(base, "alpha"), 0o700); err != nil {
			t.Fatal(err)
		}
		m.beginInput("project", filepath.Join(base, "a"))
		m.inputKey(press("tab"))
		if paste {
			m.updateInput(tea.PasteMsg{Content: "child"})
		} else {
			m.inputKey(tea.KeyPressMsg{Code: 'x', Text: "x"})
		}
		edited := m.input
		m.inputKey(press("tab"))
		if m.input != edited {
			t.Fatal("Tab restored stale completion after editing")
		}
	}
}

// TestMenuFilterIsAnIsolatedInput exposes the filter draft and only its valid actions.
func TestMenuFilterIsAnIsolatedInput(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := testModel(t, nil)
	m.key(press("/"))
	if m.inputMode != "menu-filter" || !strings.Contains(m.View().Content, "Filter") {
		t.Fatal("filter is invisible")
	}
	m.updateInput(tea.PasteMsg{Content: "Database"})
	m.inputKey(press("enter"))
	if len(m.menuItems()) != 1 {
		t.Fatal("filter did not apply")
	}
}

// TestStoppedTaskFooterHasOnlyApplicableActions distinguishes output navigation from a runnable action.
func TestStoppedTaskFooterHasOnlyApplicableActions(t *testing.T) {
	m := testModel(t, func(context.Context, []string, io.Writer) error { return nil })
	if _, err := m.launch([]string{"--project", m.project, "routes"}); err != nil {
		t.Fatal(err)
	}
	m.tasks.wg.Wait()
	footer := ansi.Strip(renderFooter(200, m.screenKeys()))
	if strings.Contains(footer, "Stop") || strings.Contains(footer, "Open") {
		t.Fatal("completed output advertises inactive actions")
	}
	m.navigate("Processes")
	if m.taskID != 0 {
		t.Fatal("Tasks menu reopened old output instead of task list")
	}
}

// TestPaletteRetainsProjectIndependentInspect preserves explicit remote Inspect access without bootstrapping a project.
func TestPaletteRetainsProjectIndependentInspect(t *testing.T) {
	m := testModel(t, nil)
	m.project = ""
	found := false
	for _, name := range m.paletteNames() {
		found = found || name == "Inspect"
	}
	if !found {
		t.Fatal("project-independent Inspect navigation was removed")
	}
}

// TestFooterOnlyShowsChoiceNavigationOnChoices keeps the footer relevant to the current field.
func TestFooterOnlyShowsChoiceNavigationOnChoices(t *testing.T) {
	m := testModel(t, nil)
	m.openOperation("Create project")
	if strings.Contains(ansi.Strip(renderFooter(200, m.screenKeys())), "Choose") {
		t.Fatal("text input advertises choice navigation")
	}
	m.form.Focus = 2
	if !strings.Contains(ansi.Strip(renderFooter(200, m.screenKeys())), "Choose") {
		t.Fatal("choice input has no navigation hint")
	}
}
