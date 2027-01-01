package tui

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"golang.org/x/mod/module"
)

// advancedField identifies execution controls kept behind the Advanced choice.
func advancedField(f field) bool {
	return strings.Contains(f.Flag, "timeout") || f.Flag == "framework-version" || f.Flag == "json" || f.Flag == "lease-duration"
}

// visibleFields returns applicable canonical indices in their original order.
func (f *form) visibleFields() []int {
	var out []int
	for i, v := range f.Operation.Fields {
		if v.Flag == "inspect-store" && f.value("inspect") != "true" {
			continue
		}
		if advancedField(v) && !f.Advanced {
			continue
		}
		out = append(out, i)
	}
	return out
}

// value retrieves a canonical field by its stable label.
func (f *form) value(label string) string {
	for _, v := range f.Operation.Fields {
		if v.Label == label {
			return v.Value
		}
	}
	return ""
}

// initStep builds one standard control with an uncommitted preview value.
func (f *form) initStep(width, height int) tea.Cmd {
	f.Width, f.Height = width, height
	var control huh.Field
	if f.Focus == len(f.Operation.Fields) {
		f.Draft = "Use defaults"
		if f.Advanced {
			f.Draft = "Customize"
		}
		if draft, ok := f.Drafts[f.Focus]; ok {
			f.Draft = draft
		}
		control = huh.NewSelect[string]().Title("Advanced options").Options(huh.NewOption("Use defaults", "Use defaults"), huh.NewOption("Customize", "Customize")).Value(&f.Draft)
	} else {
		v := f.Operation.Fields[f.Focus]
		f.Draft = v.Value
		if draft, ok := f.Drafts[f.Focus]; ok {
			f.Draft = draft
		}
		if len(v.Choices) > 0 {
			options := make([]huh.Option[string], len(v.Choices))
			for i, choice := range v.Choices {
				options[i] = huh.NewOption(choice, choice)
			}
			control = huh.NewSelect[string]().Title(v.Label).Options(options...).Value(&f.Draft)
		} else {
			control = huh.NewInput().Title(v.Label).Value(&f.Draft).CharLimit(64 << 10)
		}
	}
	keys := huh.NewDefaultKeyMap()
	// Only advertised choice navigation is enabled: Huh's filtered/jump selection does not update its accessor consistently in this pinned version.
	keys.Quit.SetKeys()
	keys.Input.Next.SetKeys()
	keys.Input.Prev.SetKeys()
	keys.Input.Submit.SetKeys()
	keys.Select.Next.SetKeys()
	keys.Select.Prev.SetKeys()
	keys.Select.Submit.SetKeys()
	keys.Select.GotoTop.SetKeys()
	keys.Select.GotoBottom.SetKeys()
	keys.Select.HalfPageUp.SetKeys()
	keys.Select.HalfPageDown.SetKeys()
	keys.Select.Filter.SetKeys()
	keys.Select.SetFilter.SetKeys()
	keys.Select.ClearFilter.SetKeys()
	f.Editor = huh.NewForm(huh.NewGroup(control)).WithKeyMap(keys).WithTheme(huh.ThemeFunc(terminalFormTheme)).WithShowHelp(false).WithShowErrors(false).WithWidth(max(1, width)).WithHeight(max(1, height-3))
	return f.Editor.Init()
}

// resizeStep resizes the active control without discarding the draft or selection.
func (f *form) resizeStep(width, height int) {
	f.Width, f.Height = width, height
	if f.Editor != nil {
		f.Editor.WithWidth(max(1, width)).WithHeight(max(1, height-3))
	}
}

// updateStep delegates editing to Huh while Enter explicitly commits one value.
func (f *form) updateStep(msg tea.Msg, project string) tea.Cmd {
	if f.Editor == nil {
		f.initStep(76, 18)
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && k.String() == "enter" {
		if f.Focus == len(f.Operation.Fields) {
			f.AdvancedDecided = true
			delete(f.Drafts, f.Focus)
			if f.Draft == "Customize" {
				f.Advanced = true
				f.History = append(f.History, f.Focus)
				for i, v := range f.Operation.Fields {
					if advancedField(v) {
						f.Focus = i
						return f.initStep(f.Width, f.Height)
					}
				}
			}
			f.Advanced = false
			for i, v := range f.Operation.Fields {
				if advancedField(v) {
					f.Operation.Fields[i].Value = f.Defaults[i]
				}
			}
			return f.prepareReview(project)
		}
		candidate := f.Operation.Fields[f.Focus]
		candidate.Value = f.Draft
		if err := f.validateStep(candidate); err != nil {
			f.Error = err.Error()
			return nil
		}
		f.Operation.Fields[f.Focus].Value = f.Draft
		delete(f.Drafts, f.Focus)
		f.Error = ""
		for _, index := range f.visibleFields() {
			if advancedField(f.Operation.Fields[index]) != advancedField(candidate) {
				continue
			}
			if index > f.Focus {
				f.History = append(f.History, f.Focus)
				f.Focus = index
				return f.initStep(f.Width, f.Height)
			}
		}
		if !advancedField(candidate) {
			f.History = append(f.History, f.Focus)
			f.Focus = len(f.Operation.Fields)
			return f.initStep(f.Width, f.Height)
		}
		return f.prepareReview(project)
	}
	if paste, ok := msg.(tea.PasteMsg); ok {
		paste.Content = bounded(safe(paste.Content))
		msg = paste
	}
	_, cmd := f.Editor.Update(msg)
	f.Draft = bounded(f.Draft)
	return cmd
}

// prepareReview freezes only a currently valid invocation.
func (f *form) prepareReview(project string) tea.Cmd {
	args, err := f.invocation(project)
	if err != nil {
		f.Error = err.Error()
		return nil
	}
	if project == "" && f.Operation.Args[0] != "new" {
		f.Error = "Open or create a project first"
		return nil
	}
	f.Args = args
	f.Review = true
	f.Error = ""
	return nil
}

// validateStep rejects invalid typed values and dependency choices before advancement.
func (f *form) validateStep(v field) error {
	if err := validateField(v); err != nil {
		return err
	}
	if f.Operation.Args[0] != "new" {
		return nil
	}
	switch v.Label {
	case "module":
		if err := module.CheckPath(v.Value); err != nil {
			return errors.New("module must be a valid Go module path")
		}
	case "directory":
		if _, err := os.Stat(v.Value); err == nil {
			return errors.New("destination already exists; choose a new directory")
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("inspect destination: %w", err)
		}
	case "cache", "queue", "inspect-store":
		if v.Value == "sql" && f.value("database") == "none" {
			return errors.New("SQL selections require a database")
		}
	case "outbox":
		if v.Value == "true" && (f.value("database") == "none" || f.value("queue") == "none") {
			return errors.New("outbox requires a database and queue")
		}
	}
	return nil
}

// stepView displays only the current question and its validation diagnostic.
func (f *form) stepView() string {
	text := fmt.Sprintf("Step %d\n\n", len(f.History)+1)
	if f.Editor != nil {
		text += f.Editor.View()
	}
	if f.Error != "" {
		text += "\n" + safe(f.Error)
	}
	return text
}

// stepInfo explains the highlighted value before it is accepted.
func (f *form) stepInfo() string {
	if f.Focus == len(f.Operation.Fields) {
		return "Use the current defaults, or customize version and execution controls."
	}
	v := f.Operation.Fields[f.Focus]
	if text := v.ChoiceDescriptions[f.Draft]; text != "" {
		return text
	}
	return v.Description
}

// reviewView renders effective settings and important execution effects before argv details.
func (f *form) reviewView(project string) string {
	var b strings.Builder
	b.WriteString("Review " + f.Operation.Name + "\n\n")
	if f.Operation.Destructive {
		b.WriteString("This operation may change or delete persistent data.\n\n")
	}
	if f.Operation.Args[0] == "new" {
		b.WriteString("Creates a directory and resolves dependencies.\nServices and migrations remain explicit.\n\n")
	} else {
		b.WriteString("Project: " + safe(project) + "\n\n")
	}
	if f.CommandDetails {
		b.WriteString(formattedInvocation(f.Args))
	} else {
		for _, v := range f.Operation.Fields {
			if v.Flag == "inspect-store" && f.value("inspect") != "true" {
				continue
			}
			value := safe(v.Value)
			if value == "" {
				value = "(configured default)"
			}
			fmt.Fprintf(&b, "%s: %s\n", v.Label, value)
		}
	}
	if f.Error != "" {
		b.WriteString("\n" + safe(f.Error))
	}
	return b.String()
}

// captureDefaults records advanced defaults without accepting any new driver selection.
func (f *form) captureDefaults() {
	f.Defaults = map[int]string{}
	for i, v := range f.Operation.Fields {
		if advancedField(v) {
			f.Defaults[i] = v.Value
		}
	}
}

// terminalFormTheme uses terminal foreground colors and one accent without another frame.
func terminalFormTheme(dark bool) *huh.Styles {
	s := huh.ThemeBase(dark)
	s.Focused.Base = lipgloss.NewStyle()
	s.Focused.Card = s.Focused.Base
	s.Focused.Title = lipgloss.NewStyle().Bold(true)
	s.Focused.SelectedOption = mint
	s.Focused.UnselectedOption = lipgloss.NewStyle()
	s.Focused.SelectSelector = mint.SetString("> ")
	s.Focused.TextInput.Prompt = mint
	s.Focused.TextInput.Cursor = mint
	s.Blurred = s.Focused
	return s
}

// formattedInvocation preserves individual argv boundaries and escapes control characters for review.
func formattedInvocation(args []string) string {
	var b strings.Builder
	for i, arg := range args {
		fmt.Fprintf(&b, "%d: %s\n", i, strconv.Quote(arg))
	}
	return b.String()
}
