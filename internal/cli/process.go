package cli

import (
	"context"
	"os/exec"
	"time"

	"github.com/go-hypercube/cli/internal/tui"
)

// launch owns and joins the child, allowing cooperative cleanup before killing it.
func launch(ctx context.Context, command *exec.Cmd, grace time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	command.WaitDelay = 5 * time.Second
	if err := prepareProcess(command); err != nil {
		return err
	}
	defer releaseProcess(command)
	if err := command.Start(); err != nil {
		return err
	}
	if err := startedProcess(command); err != nil {
		killProcess(command)
		_ = command.Process.Kill()
		_ = command.Wait()
		return err
	}
	tui.ReportStage(ctx, "running")
	done := make(chan error, 1)
	go func() { done <- command.Wait() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	interruptProcess(command)

	timer := time.NewTimer(grace)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		killProcess(command)
		return <-done
	}
}

// runBuild bounds Go child output drains and kills owned subprocesses on cancellation.
func runBuild(ctx context.Context, command *exec.Cmd) error {
	command.Cancel = nil
	return launch(ctx, command, 0)
}
