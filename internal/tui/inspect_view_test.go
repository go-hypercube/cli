package tui

import (
	"strings"
	"testing"
)

// TestInspectEditorsSuspendRefresh prevents live refresh from competing with an isolated editor.
func TestInspectEditorsSuspendRefresh(t *testing.T) {
	m := testModel(t, nil)
	m.section = "Inspect"
	m.inspect.configure("http://localhost:8080/inspect", "")
	m.inputMode = "inspect-search"
	_, cmd := m.Update(heartbeatMsg{})
	if m.inspect.inflight {
		t.Fatal("editor started a refresh")
	}
	_ = cmd
}

// TestInspectUsesSingleContextualFooter offers secondary operations through one actions menu.
func TestInspectUsesSingleContextualFooter(t *testing.T) {
	m := testModel(t, nil)
	m.section = "Inspect"
	if !strings.Contains(renderFooter(100, m.screenKeys()), "Actions") {
		t.Fatal("Inspect footer lacks contextual actions")
	}
}

// TestInspectSecretInputCancellation clears both canonical and widget secret drafts.
func TestInspectSecretInputCancellation(t *testing.T) {
	m := testModel(t, nil)
	m.beginInput("inspect-session", `{"Authorization":"secret-token"}`)
	if strings.Contains(m.View().Content, "secret-token") {
		t.Fatal("secret rendered")
	}
	m.inputKey(press("esc"))
	if m.input != "" || strings.Contains(m.inputEditor.Value(), "secret-token") {
		t.Fatal("canceled secret retained")
	}
}

// TestInspectActionDescriptions explains choices before acceptance and restores entry focus.
func TestInspectActionDescriptions(t *testing.T) {
	m := testModel(t, nil)
	m.section = "Inspect"
	m.selection = 4
	m.key(press("a"))
	if m.actionMenu != "inspect" || !strings.Contains(m.selectionInfo(), "literal") {
		t.Fatal("actions lack highlighted context")
	}
	for _, item := range m.inspectActionItems() {
		if item.(menuItem).info == "" {
			t.Fatal("unexplained Inspect action")
		}
	}
	m.key(press("esc"))
	if m.actionMenu != "" || m.selection != 4 {
		t.Fatal("Back lost entry selection")
	}
}
