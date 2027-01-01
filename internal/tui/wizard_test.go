package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestWizardShowsOneQuestion prevents rendering unrelated fields around a step.
func TestWizardShowsOneQuestion(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := testModel(t, nil)
	m.openOperation("Create project")
	content := m.formView()
	if strings.Contains(content, "<choose:") || strings.Contains(content, "framework-version") || strings.Contains(content, "install-timeout") {
		t.Fatal("wizard exposes multiple fields")
	}
	if !strings.Contains(content, "directory") {
		t.Fatal("first question missing")
	}
}

// TestChoicePreviewRequiresAcceptance separates selection information from accepted argv.
func TestChoicePreviewRequiresAcceptance(t *testing.T) {
	f := findForm(t, "Create project")
	f.Focus = 2
	f.initStep(76, 18)
	f.updateStep(tea.KeyPressMsg{Code: tea.KeyDown}, "")
	f.updateStep(tea.KeyPressMsg{Code: tea.KeyDown}, "")
	if f.Operation.Fields[2].Value != "" {
		t.Fatal("highlight accepted database")
	}
	if !strings.Contains(f.stepInfo(), "running PostgreSQL server") {
		t.Fatalf("wrong preview %q", f.stepInfo())
	}
}

// TestWizardBackPreservesDraft retains an unfinished value when revisiting its step.
func TestWizardBackPreservesDraft(t *testing.T) {
	m := testModel(t, nil)
	m.openOperation("Create project")
	m.form.Focus = 1
	m.form.initStep(76, 18)
	m.form.updateStep(tea.PasteMsg{Content: "example.com/draft"}, m.project)
	m.key(press("esc"))
	m.form.Focus = 1
	m.form.initStep(76, 18)
	if m.form.Draft != "example.com/draft" {
		t.Fatalf("draft lost: %q", m.form.Draft)
	}
}

// TestWizardConditionalAndAdvancedSteps keeps hidden controls out of normal creation.
func TestWizardConditionalAndAdvancedSteps(t *testing.T) {
	f := findForm(t, "Create project")
	setField(t, f, "inspect", "false")
	for _, i := range f.visibleFields() {
		if advancedField(f.Operation.Fields[i]) || f.Operation.Fields[i].Flag == "inspect-store" {
			t.Fatal("hidden field visible")
		}
	}
	setField(t, f, "inspect", "true")
	found := false
	for _, i := range f.visibleFields() {
		found = found || f.Operation.Fields[i].Flag == "inspect-store"
	}
	if !found {
		t.Fatal("Inspect storage missing")
	}
}

// TestWizardRevalidatesChangedDependencies rejects SQL after choosing no database.
func TestWizardRevalidatesChangedDependencies(t *testing.T) {
	f := findForm(t, "Create project")
	setField(t, f, "database", "none")
	for _, label := range []string{"cache", "queue", "inspect-store"} {
		for _, v := range f.Operation.Fields {
			if v.Label == label {
				v.Value = "sql"
				if f.validateStep(v) == nil {
					t.Fatalf("accepted %s without database", label)
				}
			}
		}
	}
}

// TestWizardInputOwnership keeps printable shortcuts in a focused editor.
func TestWizardInputOwnership(t *testing.T) {
	m := testModel(t, nil)
	m.openOperation("Create project")
	for _, r := range "qno?" {
		m.key(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if m.form.Draft != "qno?" || m.palette || m.confirmation != "" {
		t.Fatal("editor keys activated unrelated actions")
	}
}

// TestWizardAdvancedOnlyAction begins at Advanced rather than exposing hidden controls.
func TestWizardAdvancedOnlyAction(t *testing.T) {
	m := testModel(t, nil)
	m.openOperation("Routes")
	if m.form.Focus != len(m.form.Operation.Fields) {
		t.Fatal("advanced-only action exposed a hidden field")
	}
}

// TestWizardAdvancedBackReturnsToChoice keeps Advanced options as its own navigable step.
func TestWizardAdvancedBackReturnsToChoice(t *testing.T) {
	m := testModel(t, nil)
	m.openOperation("Routes")
	if !strings.HasPrefix(m.form.stepView(), "Step 1\n") {
		t.Fatal("hidden fields affected visible step numbering")
	}
	m.form.updateStep(tea.KeyPressMsg{Code: tea.KeyDown}, m.project)
	m.form.updateStep(press("enter"), m.project)
	m.key(press("esc"))
	if m.form == nil || m.form.Focus != len(m.form.Operation.Fields) {
		t.Fatal("Back from customization did not restore Advanced choice")
	}
	if m.form.Draft != "Customize" {
		t.Fatal("Back reset the accepted customization choice")
	}
}

// TestWizardCustomizationOnlyAsksAdvancedFields avoids repeating ordinary arguments between controls.
func TestWizardCustomizationOnlyAsksAdvancedFields(t *testing.T) {
	f := findForm(t, "Command run")
	f.Focus = len(f.Operation.Fields)
	f.initStep(76, 18)
	f.updateStep(tea.KeyPressMsg{Code: tea.KeyDown}, "project")
	f.updateStep(press("enter"), "project")
	f.updateStep(press("enter"), "project")
	if !advancedField(f.Operation.Fields[f.Focus]) {
		t.Fatal("customization repeated a primary question")
	}
}
