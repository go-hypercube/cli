package tui

import (
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
	"unicode"
)

// ErrTaskLimit means all eight managed execution slots are occupied.
var ErrTaskLimit = errors.New("eight tasks are already active; stop a task first")

// task is an invocation snapshot. Mutable state is guarded by manager.mu.
type task struct {
	// ID is unique within the workspace session.
	ID int
	// Args contains explicit CLI arguments, never shell input.
	Args []string
	// State is starting, building, running, stopping, completed, failed, or canceled.
	State string
	// Started and Finished record execution boundaries.
	Started, Finished time.Time
	// Logs is the invocation's bounded and terminal-safe output.
	Logs *logBuffer
	// cancel requests cooperative termination.
	cancel context.CancelFunc
}

// manager owns all invocations and waits for them before the session returns.
type manager struct {
	// mu guards tasks, serial, and closed.
	mu sync.Mutex
	// ctx is the session cancellation boundary.
	ctx context.Context
	// execute invokes the existing CLI with context cancellation support.
	execute func(context.Context, []string, io.Writer) error
	// tasks retains active invocations and at most 32 completed invocations.
	tasks []*task
	// serial supplies unique task IDs.
	serial int
	// wg joins every owned execution goroutine.
	wg sync.WaitGroup
	// closed prevents starting work after shutdown.
	closed bool
}

// newManager creates an idle session owner without launching work.
func newManager(ctx context.Context, execute func(context.Context, []string, io.Writer) error) *manager {
	return &manager{ctx: ctx, execute: execute}
}

// start reserves a slot and starts exactly one cancellable invocation.
func (m *manager) start(args []string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed || m.ctx.Err() != nil {
		return 0, context.Canceled
	}
	active := 0
	for _, t := range m.tasks {
		if taskActive(t.State) {
			active++
		}
	}
	if active >= 8 {
		return 0, ErrTaskLimit
	}
	ctx, cancel := context.WithCancel(m.ctx)
	m.serial++
	t := &task{ID: m.serial, Args: append([]string(nil), args...), State: "starting", Started: time.Now(), Logs: &logBuffer{}, cancel: cancel}
	ctx = context.WithValue(ctx, stageKey{}, func(stage string) {
		m.mu.Lock()
		defer m.mu.Unlock()
		if t.State != "stopping" && taskActive(t.State) && (stage == "building" || stage == "running") {
			t.State = stage
		}
	})
	m.tasks = append(m.tasks, t)
	m.trim()
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel()
		err := m.execute(ctx, append([]string(nil), t.Args...), t.Logs)
		m.mu.Lock()
		defer m.mu.Unlock()
		t.Finished = time.Now()
		switch {
		case ctx.Err() != nil:
			t.State = "canceled"
		case err != nil:
			t.State = "failed"
			_, _ = io.WriteString(t.Logs, "\nCommand failed: "+err.Error()+"\n")
		default:
			t.State = "completed"
		}
		m.trim()
	}()
	return t.ID, nil
}

// trim removes the oldest completed tasks while retaining every active task.
func (m *manager) trim() {
	for len(m.tasks) > 32 {
		for i, t := range m.tasks {
			if !taskActive(t.State) {
				m.tasks = append(m.tasks[:i], m.tasks[i+1:]...)
				break
			}
		}
	}
}

// snapshot returns immutable metadata with independently synchronized log buffers.
func (m *manager) snapshot() []task {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]task, len(m.tasks))
	for i, t := range m.tasks {
		result[i] = *t
		result[i].Args = append([]string(nil), t.Args...)
	}
	return result
}

// stop cancels an invocation without removing its output or history.
func (m *manager) stop(id int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tasks {
		if (id == 0 || t.ID == id) && taskActive(t.State) && t.State != "stopping" {
			t.State = "stopping"
			t.cancel()
		}
	}
}

// active reports the number of running or stopping invocations.
func (m *manager) active() int {
	count := 0
	for _, t := range m.snapshot() {
		if taskActive(t.State) {
			count++
		}
	}
	return count
}

// shutdown closes admission, cancels every task, and joins every execution.
// Execute must return promptly after its context is canceled.
func (m *manager) shutdown() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.stop(0)
	m.wg.Wait()
}

// logBuffer bounds output to 2000 lines, 2 MiB, and 64 KiB per line.
type logBuffer struct {
	// mu serializes output writes and UI snapshots.
	mu sync.Mutex
	// lines and current hold complete and pending plain-text lines.
	lines   []string
	current strings.Builder
	// bytes counts retained complete line bytes.
	bytes int
	// escape tracks ANSI CSI/OSC and string terminators across writes.
	escape byte
	// truncated indicates discarded output.
	truncated bool
}

// Write strips terminal control sequences before retaining bounded plain text.
func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range string(p) {
		switch b.escape {
		case 1:
			switch c {
			case '[':
				b.escape = 2
			case ']', 'P', '^', '_':
				b.escape = 3
			default:
				b.escape = 0
			}
			continue
		case 2:
			if c >= 0x40 && c <= 0x7e {
				b.escape = 0
			}
			continue
		case 3:
			switch c {
			case '\a':
				b.escape = 0
			case '\x1b':
				b.escape = 4
			}
			continue
		case 4:
			if c == '\\' {
				b.escape = 0
			} else {
				b.escape = 3
			}
			continue
		}
		if c == '\x1b' {
			b.escape = 1
			continue
		}
		if c == '\n' {
			line := b.current.String()
			b.lines = append(b.lines, line)
			b.bytes += len(line) + 1
			b.current.Reset()
			for len(b.lines) > 2000 || b.bytes > 2<<20 {
				b.bytes -= len(b.lines[0]) + 1
				b.lines = b.lines[1:]
				b.truncated = true
			}
			continue
		}
		if c == '\t' {
			c = ' '
		}
		if unicode.IsControl(c) || unicode.In(c, unicode.Cf) {
			continue
		}
		if b.current.Len()+len(string(c)) > 64<<10 {
			b.truncated = true
			continue
		}
		b.current.WriteRune(c)
	}
	for b.bytes+b.current.Len() > 2<<20 && len(b.lines) > 0 {
		b.bytes -= len(b.lines[0]) + 1
		b.lines = b.lines[1:]
		b.truncated = true
	}
	return len(p), nil
}

// text returns retained terminal-safe output and a truncation marker.
func (b *logBuffer) text() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	text := strings.Join(b.lines, "\n")
	if len(b.lines) > 0 {
		text += "\n"
	}
	text += b.current.String()
	if b.truncated {
		text = "[older or oversized output discarded]\n" + text
	}
	return text
}

// safe removes terminal controls from any untrusted label or Inspect value.
func safe(s string) string {
	b := &logBuffer{}
	_, _ = b.Write([]byte(s))
	return b.text()
}

// stageKey scopes execution stage reporting to one managed invocation.
type stageKey struct{}

// ReportStage records a confirmed execution transition from the shared launcher.
// Unknown stages and calls outside a managed invocation are ignored.
func ReportStage(ctx context.Context, stage string) {
	if report, ok := ctx.Value(stageKey{}).(func(string)); ok {
		report(stage)
	}
}

// taskActive identifies states that still own an execution slot.
func taskActive(state string) bool {
	return state == "starting" || state == "building" || state == "running" || state == "stopping"
}
