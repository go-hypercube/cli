//go:build linux

package cli

import (
	"context"
	"fmt"
	"image/color"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"charm.land/cvt"
	"golang.org/x/sys/unix"
)

// terminalFixture owns a real terminal program and its bounded output transcript.
type terminalFixture struct {
	// master and slave are closed by fixture cleanup after the program stops.
	master, slave *os.File
	// ctx bounds output waits and command execution.
	ctx context.Context
	// cancel interrupts the program and all commands it owns.
	cancel context.CancelFunc
	// done reports the program result exactly once.
	done chan error
	// stopped and readDone join the program and transcript reader.
	stopped, readDone chan struct{}
	// changed signals new transcript data without blocking the renderer.
	changed chan struct{}
	// mu guards output and cursor.
	mu sync.Mutex
	// output retains at most 512 KiB of terminal data.
	output string
	// screen applies terminal updates so expectations inspect visible cells, not redraw fragments.
	screen *cvt.SafeEmulator
	// responsesDone joins the terminal protocol response reader.
	responsesDone chan struct{}
	// captures counts optional exported screen snapshots.
	captures int
	// flags records terminal attributes before entering raw mode.
	flags uint32
}

// startTerminal launches the actual CLI with owned terminal handles and cleanup.
func startTerminal(t *testing.T, budget time.Duration, args []string) *terminalFixture {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = master.Close() })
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
	t.Cleanup(func() { _ = slave.Close() })
	if err = unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: 24, Col: 80}); err != nil {
		t.Fatal(err)
	}
	before, err := unix.IoctlGetTermios(int(slave.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TERM", "xterm-256color")
	ctx, cancel := context.WithTimeout(t.Context(), budget)
	f := &terminalFixture{master: master, slave: slave, ctx: ctx, cancel: cancel, done: make(chan error, 1), stopped: make(chan struct{}), readDone: make(chan struct{}), changed: make(chan struct{}, 1), flags: before.Lflag, screen: cvt.NewSafeEmulator(80, 24), responsesDone: make(chan struct{})}
	if os.Getenv("HYPERCUBE_TUI_LIGHT") == "1" {
		f.screen.SetDefaultBackgroundColor(color.White)
		f.screen.SetDefaultForegroundColor(color.Black)
	}
	go func() { defer close(f.stopped); f.done <- Run(ctx, args, slave, slave, slave) }()
	go func() { defer close(f.responsesDone); _, _ = io.Copy(master, f.screen) }()
	go func() {
		defer close(f.readDone)
		buffer := make([]byte, 8192)
		for {
			n, readErr := master.Read(buffer)
			if n > 0 {
				f.mu.Lock()
				_, _ = f.screen.Write(buffer[:n])
				f.output += string(buffer[:n])
				if len(f.output) > 512<<10 {
					removed := len(f.output) - (256 << 10)
					f.output = f.output[removed:]
				}
				f.mu.Unlock()
				select {
				case f.changed <- struct{}{}:
				default:
				}
			}
			if readErr != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-f.stopped:
		case <-time.After(45 * time.Second):
			t.Error("terminal program did not finish cleanup")
		}
		_ = f.screen.Close()
		_ = slave.Close()
		_ = master.Close()
		select {
		case <-f.responsesDone:
		case <-time.After(time.Second):
			t.Error("terminal response reader did not stop")
		}
		select {
		case <-f.readDone:
		case <-time.After(time.Second):
			t.Error("terminal reader did not stop")
		}
	})
	return f
}

// wait consumes newly rendered output through a distinctive expected prompt or state.
func (f *terminalFixture) wait(t *testing.T, text string) {
	t.Helper()
	waitContext := f.ctx
	if text != "Project created." && text != "completed" && text != "running" && text != "canceled" {
		var cancel context.CancelFunc
		waitContext, cancel = context.WithTimeout(f.ctx, 15*time.Second)
		defer cancel()
	}
	for {
		f.mu.Lock()
		output := f.screen.String()
		matched := strings.Contains(output, text)
		if text == "Run" || text == "Tasks" {
			matched = false
			for _, line := range strings.Split(output, "\n") {
				if strings.Trim(line, " │>") == text {
					matched = true
					break
				}
			}
		}
		if matched {
			f.mu.Unlock()
			if destination := os.Getenv("HYPERCUBE_TUI_CAPTURE_DIR"); destination != "" {
				if err := os.MkdirAll(destination, 0o700); err != nil {
					t.Fatal(err)
				}
				f.captures++
				file := filepath.Join(destination, fmt.Sprintf("%s-%02d.txt", strings.ReplaceAll(t.Name(), "/", "_"), f.captures))
				if err := os.WriteFile(file, []byte(output+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			t.Logf("terminal reached %q", text)
			return
		}
		f.mu.Unlock()
		if strings.Contains(output, "Command failed:") || strings.Contains(output, "/ failed") {
			t.Fatalf("command failed while waiting for %q: %s", text, output)
		}
		select {
		case <-f.changed:
		case <-f.stopped:
			t.Fatalf("terminal exited waiting for %q; output:\n%s", text, output)
		case <-waitContext.Done():
			t.Fatalf("terminal timed out waiting for %q; output:\n%s", text, output)
		}
	}
}

// send delivers real terminal input and waits for its resulting screen.
func (f *terminalFixture) send(t *testing.T, input, expect string) {
	t.Helper()
	if _, err := f.master.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if expect != "" {
		f.wait(t, expect)
	}
}

// finish checks clean program exit and restoration of terminal flags.
func (f *terminalFixture) finish(t *testing.T) {
	t.Helper()
	select {
	case err := <-f.done:
		if err != nil {
			t.Fatal(err)
		}
	case <-f.ctx.Done():
		t.Fatal("terminal did not exit")
	}
	after, err := unix.IoctlGetTermios(int(f.slave.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	if after.Lflag != f.flags {
		t.Fatal("terminal flags were not restored")
	}
}

// TestTerminalFocusedNavigationPTY verifies real wizard selection, Back, cancellation and exit.
func TestTerminalFocusedNavigationPTY(t *testing.T) {
	for _, profile := range []string{"Dark", "Light", "NoColor"} {
		t.Run(profile, func(t *testing.T) {
			t.Setenv("HYPERCUBE_TUI_LIGHT", "0")
			if profile == "Light" {
				t.Setenv("HYPERCUBE_TUI_LIGHT", "1")
			}
			if profile == "NoColor" {
				t.Setenv("NO_COLOR", "1")
			}
			f := startTerminal(t, 15*time.Second, []string{"tui", "--no-motion"})
			f.wait(t, "Create project")
			f.send(t, "\r", "directory")
			f.send(t, "demo\r", "module")
			f.send(t, "example.com/demo\r", "database")
			f.send(t, "\x1b[B", "SQLite stores")
			f.send(t, "\x1b[B", "PostgreSQL server")
			f.send(t, "\x1b", "module")
			f.resize(t, 48, 14)
			f.wait(t, "Resize terminal")
			f.resize(t, 80, 24)
			f.wait(t, "module")
			f.send(t, "\x03", "Create project")
			f.send(t, "\x03", "")
			f.finish(t)
		})
	}
}

// resize delivers a real terminal size change while preserving editor state.
func (f *terminalFixture) resize(t *testing.T, width, height int) {
	t.Helper()
	f.mu.Lock()
	f.screen.Resize(width, height)
	f.mu.Unlock()
	if err := unix.IoctlSetWinsize(int(f.slave.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(height), Col: uint16(width)}); err != nil {
		t.Fatal(err)
	}
	if err := unix.Kill(unix.Getpid(), unix.SIGWINCH); err != nil {
		t.Fatal(err)
	}
}

// TestTerminalCreateRuntimePTY exercises published generation and actual project commands through the TUI.
func TestTerminalCreateRuntimePTY(t *testing.T) {
	if os.Getenv("HYPERCUBE_TEST_PUBLISHED") != "1" {
		t.Skip("set HYPERCUBE_TEST_PUBLISHED=1 for the real terminal generation/runtime workflow")
	}
	workspace := t.TempDir()
	// Keep VCS discovery within this owned fixture rather than an unrelated ancestor repository.
	if output, err := exec.CommandContext(t.Context(), "git", "init", "--quiet", workspace).CombinedOutput(); err != nil {
		t.Fatalf("initialize fixture repository: %v: %s", err, output)
	}
	directory := filepath.Join(workspace, "project")
	f := startTerminal(t, 9*time.Minute, []string{"new", directory, "--module=example.com/terminal-runtime", "--database=sqlite", "--cache=memory", "--queue=sql", "--outbox=false", "--inspect=false"})
	f.wait(t, "storage")
	f.send(t, "\r", "outbox")
	f.send(t, "\r", "inspect")
	f.send(t, "\r", "Advanced options")
	f.send(t, "\r", "Review Create project")
	f.send(t, "\r", "Project created.")
	if _, err := os.Stat(filepath.Join(directory, ".hypercube.json")); err != nil {
		t.Fatal(err)
	}
	f.send(t, "\r", "Run")
	// Run the explicitly reviewed infrastructure migration.
	f.send(t, "\x1b[B\x1b[B\r", "Migrate status")
	f.send(t, "\x1b[B\r", "namespace")
	f.send(t, "\r", "Advanced options")
	f.send(t, "\r", "Review Migrate up")
	f.send(t, "\r", "completed")
	f.send(t, "\x1b", "Tasks")
	f.send(t, "\x1b", "Run")
	// Discover routes with the actual generated application's runtime.
	f.send(t, "\x1b[B\r", "Routes")
	f.send(t, "\r", "Advanced options")
	f.send(t, "\r", "Review Routes")
	f.send(t, "\r", "completed")
	f.send(t, "\x1b", "Tasks")
	f.send(t, "\x1b", "Run")
	// Start and cooperatively stop the generated queue worker.
	f.send(t, "\r", "Worker")
	f.send(t, "\x1b[B\r", "queue")
	f.send(t, "default\r", "concurrency")
	f.send(t, "\r", "Advanced options")
	f.send(t, "\r", "Review Worker")
	f.send(t, "\r", "running")
	f.send(t, "\x03", "canceled")
	f.send(t, "\x03", "")
	f.finish(t)
}
