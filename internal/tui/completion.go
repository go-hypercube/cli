package tui

import (
	"errors"

	tea "charm.land/bubbletea/v2"
)

// currentTask returns the output task independently of the task list's selection.
func (m *model) currentTask() task {
	for _, t := range m.tasks.snapshot() {
		if t.ID == m.taskID {
			return t
		}
	}
	return task{}
}

// createdProject identifies an observed successful generation, never mere admission.
func createdProject(t task) bool {
	return t.State == "completed" && len(t.Args) > 1 && t.Args[0] == "new"
}

// openCreatedProject validates generation output and preserves task-draining project switches.
func (m *model) openCreatedProject() tea.Cmd {
	t := m.currentTask()
	if !createdProject(t) {
		m.notice = "Open is available after successful generation"
		return nil
	}
	project, err := projectPath(t.Args[1])
	if err != nil {
		m.notice = err.Error()
		return nil
	}
	if m.tasks.active() > 0 {
		m.pendingProject = project
		m.confirmation = "switch"
		return nil
	}
	m.selectProject(project)
	return nil
}

// admitReviewed revalidates the current draft and only discards it after task admission.
func (m *model) admitReviewed() error {
	args, err := m.form.invocation(m.project)
	if err != nil {
		m.form.ReviewOffset = 0
		m.form.Error = err.Error()
		return err
	}
	if m.project == "" && m.form.Operation.Args[0] != "new" {
		err = errors.New("open or create a project first")
		m.form.ReviewOffset = 0
		m.form.Error = err.Error()
		return err
	}
	_, err = m.launch(args)
	if err != nil {
		m.form.ReviewOffset = 0
		m.form.Error = err.Error()
		return err
	}
	m.form = nil
	return nil
}
