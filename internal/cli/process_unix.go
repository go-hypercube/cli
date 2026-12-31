//go:build !windows

package cli

import (
	"os/exec"
	"syscall"
)

// prepareProcess assigns a private process group for owned descendants.
func prepareProcess(command *exec.Cmd) error {
	command.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return nil
}

// releaseProcess terminates descendants left behind after their owner exits.
func releaseProcess(command *exec.Cmd) { killProcess(command) }

// interruptProcess requests cooperative shutdown for the entire process group.
func interruptProcess(command *exec.Cmd) { _ = syscall.Kill(-command.Process.Pid, syscall.SIGINT) }

// killProcess terminates all processes belonging to this invocation.
func killProcess(command *exec.Cmd) {
	if command.Process == nil {
		return
	}
	_ = syscall.Kill(-command.Process.Pid, syscall.SIGKILL)
}

// startedProcess requires no extra setup after Unix process group creation.
func startedProcess(_ *exec.Cmd) error { return nil }
