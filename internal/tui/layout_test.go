package tui

import (
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// TestSingleScreenChrome prevents workspace navigation leaking into a focused action.
func TestSingleScreenChrome(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := testModel(t, nil)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m.openOperation("Create project")
	content := m.View().Content
	for _, unwanted := range []string{"WORKSPACE", "terminal workspace", "Ctrl+P palette", "+--+"} {
		if strings.Contains(content, unwanted) {
			t.Errorf("focused action contains %q", unwanted)
		}
	}
	lines := strings.Split(content, "\n")
	if len(lines) != 36 {
		t.Fatalf("got %d rows, want 36", len(lines))
	}
	if !strings.Contains(lines[35], "Enter") {
		t.Fatal("primary action missing from bottom row")
	}
}

// TestScreenLayout reserves exactly the space used by contextual information.
func TestScreenLayout(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, size := range [][2]int{{48, 14}, {60, 18}, {80, 24}, {120, 36}, {200, 60}} {
		m := testModel(t, nil)
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		content := m.View().Content
		lines := strings.Split(content, "\n")
		if len(lines) != size[1] {
			t.Errorf("%v: got %d rows", size, len(lines))
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > size[0] {
				t.Fatalf("%v overflow", size)
			}
		}
	}
}

// TestScreenLayoutInformation keeps explanations above the footer without reserving empty space.
func TestScreenLayoutInformation(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	plain := measureLayout(80, 24, "")
	for _, info := range []string{"SQLite stores data in a local file.", strings.Repeat("description ", 40)} {
		layout := measureLayout(80, 24, info)
		if layout.InfoHeight < 1 || layout.InfoHeight > 2 || plain.BodyHeight-layout.BodyHeight != layout.InfoHeight {
			t.Fatalf("invalid layout: %+v", layout)
		}
		view := renderScreen(80, 24, screenContent{Title: "Hypercube", Body: strings.Repeat("body\n", 100), Info: info, Keys: []key.Binding{binding("enter", "Enter", "Continue")}})
		lines := strings.Split(view.Content, "\n")
		if !strings.Contains(lines[23], "Enter") || strings.TrimSpace(lines[21]) == "" {
			t.Fatal("information displaced footer")
		}
		if layout.InfoHeight == 1 && !strings.Contains(lines[21], "SQLite") {
			t.Fatal("explanation not directly above footer separator")
		}
	}
	if plain.InfoHeight != 0 {
		t.Fatal("empty information reserves rows")
	}
}
