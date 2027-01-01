//go:build linux

package cli

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// TestTerminalWorkspacePTY verifies real terminal entry, rendering, exit and raw-mode restoration.
func TestTerminalWorkspacePTY(t *testing.T) {
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = master.Close() }()
	if err = unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		t.Fatal(err)
	}
	number, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		t.Fatal(err)
	}
	slave, err := os.OpenFile(fmt.Sprintf("/dev/pts/%d", number), os.O_RDWR|unix.O_NOCTTY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = slave.Close() }()
	if err = unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 36, Col: 120}); err != nil {
		t.Fatal(err)
	}
	before, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERM", "xterm-256color")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	done := make(chan error, 1)
	runDone := make(chan struct{})
	go func() { defer close(runDone); done <- Run(ctx, []string{"tui", "--no-motion"}, slave, slave, slave) }()
	rendered := make(chan struct{}, 1)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		var output strings.Builder
		buffer := make([]byte, 8192)
		announced := false
		for {
			n, err := master.Read(buffer)
			if n > 0 && !announced {
				output.Write(buffer[:n])
				if strings.Contains(output.String(), "Hypercube") {
					announced = true
					rendered <- struct{}{}
				}
			}
			if err != nil {
				return
			}
		}
	}()
	defer func() { cancel(); <-runDone; _ = slave.Close(); _ = master.Close(); <-readerDone }()
	select {
	case <-rendered:
	case err := <-done:
		t.Fatalf("workspace exited before rendering: %v", err)
	case <-ctx.Done():
		t.Fatal("terminal did not render")
	}
	if _, err := master.WriteString("\x03"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal("workspace did not exit")
	}
	after, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	if before.Lflag != after.Lflag {
		t.Fatalf("terminal flags were not restored: before=%x after=%x", before.Lflag, after.Lflag)
	}
}
