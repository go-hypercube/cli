package tui

import (
	"os"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// screenContent supplies the active screen without any surrounding navigation.
type screenContent struct {
	// Title identifies the current action.
	Title string
	// Body contains only the active screen's content.
	Body string
	// Info explains the current highlighted choice.
	Info string
	// Keys lists the actions available on this screen.
	Keys []key.Binding
}

// screenLayout reserves space for the persistent action bar and current explanation.
type screenLayout struct {
	// BodyWidth is the usable width after horizontal padding.
	BodyWidth int
	// BodyHeight is the space between the title and information area.
	BodyHeight int
	// InfoHeight is zero, one, or two explanatory rows.
	InfoHeight int
}

// informationLines wraps trusted explanatory copy to at most two terminal rows.
func informationLines(info string, width int) []string {
	if info == "" {
		return nil
	}
	lines := strings.Split(ansi.Wrap(safe(info), max(1, width), ""), "\n")
	if len(lines) > 2 {
		lines = lines[:2]
		lines[1] = ansi.Truncate(lines[1], max(1, width-3), "") + "..."
	}
	return lines
}

// measureLayout computes the same bounds used by the renderer and child controls.
func measureLayout(width, height int, info string) screenLayout {
	w := max(1, width-4)
	n := len(informationLines(info, w))
	return screenLayout{BodyWidth: w, BodyHeight: max(1, height-4-n), InfoHeight: n}
}

// renderScreen composes one full terminal frame with its footer on the final row.
func renderScreen(width, height int, content screenContent) tea.View {
	width, height = max(1, width), max(1, height)
	layout := measureLayout(width, height, content.Info)
	rows := make([]string, height)
	rows[0] = "  " + mint.Render(safe(content.Title))
	body := strings.Split(fit(content.Body, layout.BodyWidth, layout.BodyHeight), "\n")
	for i, line := range body {
		if i+2 < height-2-layout.InfoHeight {
			rows[i+2] = "  " + line
		}
	}
	for i, line := range informationLines(content.Info, layout.BodyWidth) {
		row := height - 2 - layout.InfoHeight + i
		if row > 0 {
			rows[row] = "  " + muted.Render(line)
		}
	}
	if height >= 2 {
		rows[height-2] = muted.Render(strings.Repeat("-", width))
	}
	rows[height-1] = "  " + renderFooter(layout.BodyWidth, content.Keys)
	text := fit(strings.Join(rows, "\n"), width, height)
	if _, disabled := os.LookupEnv("NO_COLOR"); disabled {
		text = ansi.Strip(text)
	}
	view := tea.NewView(text)
	view.AltScreen = true
	return view
}
