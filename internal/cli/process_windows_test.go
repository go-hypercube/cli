package cli

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TestWindowsDescendantFixture starts a descendant immediately, before the root exits.
func TestWindowsDescendantFixture(t *testing.T) {
	switch os.Getenv("HYPERCUBE_WINDOWS_FIXTURE") {
	case "parent":
		child := exec.Command(os.Args[0], "-test.run=^TestWindowsDescendantFixture$")
		child.Env = append(os.Environ(), "HYPERCUBE_WINDOWS_FIXTURE=child")
		if err := child.Start(); err != nil {
			os.Exit(2)
		}
		_, _ = fmt.Fprintln(os.Stdout, child.Process.Pid)
		os.Exit(0)
	case "child":
		timer := time.NewTimer(time.Hour)
		defer timer.Stop()
		<-timer.C
	}
}

// TestWindowsJobOwnsEarlyDescendant verifies ownership before any child code executes.
func TestWindowsJobOwnsEarlyDescendant(t *testing.T) {
	command := exec.Command(os.Args[0], "-test.run=^TestWindowsDescendantFixture$")
	command.Env = append(os.Environ(), "HYPERCUBE_WINDOWS_FIXTURE=parent")
	var out bytes.Buffer
	command.Stdout = &out
	if err := launch(t.Context(), command, time.Second); err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(out.String()))
	if err != nil {
		t.Fatalf("child PID: %q", out.String())
	}
	process, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return
	}
	defer func() {
		_ = windows.TerminateProcess(process, 1)
		_, _ = windows.WaitForSingleObject(process, 5000)
		_ = windows.CloseHandle(process)
	}()
	result, err := windows.WaitForSingleObject(process, 5000)
	if err != nil || result != windows.WAIT_OBJECT_0 {
		t.Fatalf("descendant survived owner exit: %v %v", result, err)
	}
}
