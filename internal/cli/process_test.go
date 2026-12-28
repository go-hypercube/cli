package cli

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"testing"
	"time"
)

// TestSignalChild is a subprocess fixture that reports readiness before waiting.
func TestSignalChild(t *testing.T) {
	if os.Getenv("HYPERCUBE_SIGNAL_CHILD") != "1" {
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	_, _ = os.Stdout.WriteString("ready\n")
	<-ctx.Done()
	os.Exit(0)
}

// TestLaunchDrainsChild synchronizes cancellation through the child's readiness pipe.
func TestLaunchDrainsChild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("os.Interrupt delivery is unavailable on Windows")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	command := exec.Command(os.Args[0], "-test.run=^TestSignalChild$")
	command.Env = append(os.Environ(), "HYPERCUBE_SIGNAL_CHILD=1")
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	defer func() { _ = writer.Close() }()
	command.Stdout = writer
	done := make(chan error, 1)
	go func() { done <- launch(ctx, command, 5*time.Second) }()
	line, err := bufio.NewReader(reader).ReadString('\n')
	if err != nil || line != "ready\n" {
		cancel()
		t.Fatalf("readiness: %q %v", line, err)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
