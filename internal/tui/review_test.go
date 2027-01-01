package tui

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestReviewAdmissionFailurePreservesForm keeps a reviewed draft when all slots are occupied.
func TestReviewAdmissionFailurePreservesForm(t *testing.T) {
	m := testModel(t, func(ctx context.Context, _ []string, _ io.Writer) error { <-ctx.Done(); return ctx.Err() })
	for range 8 {
		if _, err := m.tasks.start([]string{"serve"}); err != nil {
			t.Fatal(err)
		}
	}
	m.openOperation("Routes")
	m.form.prepareReview(m.project)
	m.formKey(press("enter"))
	if m.form == nil || !m.form.Review {
		t.Fatal("admission failure discarded review")
	}
}

// TestReviewShowsEffectiveSettings displays labeled effective settings instead of raw flags.
func TestReviewShowsEffectiveSettings(t *testing.T) {
	m := testModel(t, nil)
	m.openOperation("Routes")
	m.form.prepareReview(m.project)
	text := m.formView()
	if strings.Contains(text, "--timeout") || !strings.Contains(text, "build-timeout") {
		t.Fatalf("review lacks readable settings: %s", text)
	}
}

// TestExecutionRechecksDestination prevents an old reviewed creation from overwriting a new directory.
func TestExecutionRechecksDestination(t *testing.T) {
	calls := make(chan struct{}, 1)
	m := testModel(t, func(context.Context, []string, io.Writer) error { calls <- struct{}{}; return nil })
	m.openOperation("Create project")
	dir := filepath.Join(t.TempDir(), "new")
	prefillCreate(m.form, []string{dir, "--module=example.com/demo", "--database=none", "--cache=memory", "--queue=none", "--storage=none", "--outbox=false", "--inspect=false"})
	m.form.prepareReview(m.project)
	if !m.form.Review {
		t.Fatal(m.form.Error)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	m.formKey(press("enter"))
	m.tasks.wg.Wait()
	if len(calls) != 0 || m.form == nil {
		t.Fatal("stale review admitted generation")
	}
}

// TestCreationCompletionRequiresSuccess offers Open only after observed successful generation.
func TestCreationCompletionRequiresSuccess(t *testing.T) {
	for _, state := range []string{"starting", "building", "running", "stopping", "failed", "canceled", "completed"} {
		task := task{State: state, Args: []string{"new", "example"}}
		if createdProject(task) != (state == "completed") {
			t.Fatalf("state %s incorrectly offers Open", state)
		}
	}
	m := testModel(t, nil)
	previous := m.project
	m.openCreatedProject()
	if m.project != previous {
		t.Fatal("unsuccessful generation switched project")
	}
}

// TestTaskOutputActionsMatchState distinguishes Stop from leaving an owned task running.
func TestTaskOutputActionsMatchState(t *testing.T) {
	m := testModel(t, func(ctx context.Context, _ []string, _ io.Writer) error { <-ctx.Done(); return ctx.Err() })
	if _, err := m.launch([]string{"--project", m.project, "serve"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(renderFooter(100, m.screenKeys()), "Stop") {
		t.Fatal("active output lacks Stop")
	}
	m.key(press("esc"))
	if m.taskID != 0 || m.tasks.active() != 1 {
		t.Fatal("Back stopped or lost ownership of a running task")
	}
}

// TestTaskStopTargetsVisibleOutput prevents stopping a different task left selected in the list.
func TestTaskStopTargetsVisibleOutput(t *testing.T) {
	m := testModel(t, func(ctx context.Context, _ []string, _ io.Writer) error { <-ctx.Done(); return ctx.Err() })
	for range 2 {
		if _, err := m.launch([]string{"--project", m.project, "serve"}); err != nil {
			t.Fatal(err)
		}
	}
	visible := m.taskID
	m.selection = 0
	m.key(press("s"))
	for _, task := range m.tasks.snapshot() {
		if task.ID == visible && task.State != "stopping" {
			t.Fatal("Stop did not target visible task")
		}
	}
}
