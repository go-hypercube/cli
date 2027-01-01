package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// TestWelcomeOnlyOffersCreateOpenHelp hides operations until a project is selected.
func TestWelcomeOnlyOffersCreateOpenHelp(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := testModel(t, nil)
	m.project = ""
	m.notice = ""
	content := m.View().Content
	for _, label := range []string{"Create project", "Open project", "Help"} {
		if !strings.Contains(content, label) {
			t.Errorf("missing %s", label)
		}
	}
	if strings.Contains(content, "Migrate status") || strings.Contains(content, "Serve") {
		t.Fatal("welcome exposes project actions")
	}
}

// TestInputKeysStayWithActiveScreen checks that cursor movement edits an Open path.
func TestInputKeysStayWithActiveScreen(t *testing.T) {
	m := testModel(t, nil)
	m.inputMode = "project"
	m.input = "ab"
	m.inputKey(tea.KeyPressMsg{Code: tea.KeyLeft})
	m.inputKey(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if m.input != "axb" {
		t.Fatalf("cursor editing failed: %q", m.input)
	}
}

// TestProjectMenuCoversExistingOperations preserves every existing TUI command path.
func TestProjectMenuCoversExistingOperations(t *testing.T) {
	m := testModel(t, nil)
	reachable := map[string]bool{}
	for _, section := range []string{"Run", "Routes", "Database", "Commands", "Generate", "Outbox", "Create / Open"} {
		m.section = section
		for _, item := range m.menuItems() {
			target := item.(menuItem).target
			reachable[strings.TrimPrefix(target, "op:")] = true
		}
	}
	for _, op := range operations() {
		if !reachable[op.Name] {
			t.Errorf("unreachable operation %s", op.Name)
		}
	}
}

// TestMenuDescriptionFollowsFilteredSelection clears stale context for empty results.
func TestMenuDescriptionFollowsFilteredSelection(t *testing.T) {
	m := testModel(t, nil)
	m.project = ""
	m.search = "Open"
	if !strings.Contains(m.selectionInfo(), "manifest") {
		t.Fatal("filtered choice has wrong explanation")
	}
	m.search = "no matching option"
	if m.selectionInfo() != "" {
		t.Fatal("empty results retain stale information")
	}
}

// TestContextualCancelAndBack cancels a form without quitting its session.
func TestContextualCancelAndBack(t *testing.T) {
	m := testModel(t, nil)
	m.openOperation("Create project")
	m.key(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if m.form != nil || m.confirmation != "" {
		t.Fatal("form cancel requested workspace exit")
	}
	m.navigate("Database")
	m.key(press("esc"))
	if m.section != "Overview" {
		t.Fatal("Back did not return to project menu")
	}
}

// TestStartupProjectErrors distinguishes onboarding from invalid explicitly requested projects.
func TestStartupProjectErrors(t *testing.T) {
	m := testModel(t, nil)
	for _, explicit := range []bool{false, true} {
		n := newModel(t.Context(), Options{Project: t.TempDir(), ProjectExplicit: explicit}, m.tasks, m.workers)
		if (n.notice != "") != explicit {
			t.Fatalf("explicit=%t notice=%q", explicit, n.notice)
		}
		if explicit && n.inputMode != "project" {
			t.Fatal("invalid explicit project has no retry editor")
		}
	}
}
