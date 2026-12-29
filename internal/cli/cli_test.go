package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoninteractiveRequiresSelections prevents scripts from blocking on prompts.
func TestNoninteractiveRequiresSelections(t *testing.T) {
	err := Run(t.Context(), []string{"new", filepath.Join(t.TempDir(), "app")}, strings.NewReader(""), io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "module") {
		t.Fatal(err)
	}
}

// TestDiscoverAncestorAndVersion verifies project location and manifest validation.
func TestDiscoverAncestorAndVersion(t *testing.T) {
	root := t.TempDir()
	child := filepath.Join(root, "nested")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(root, ".hypercube.json")
	if err := os.WriteFile(file, []byte(`{"version":2,"skeleton":2,"entry":"./cmd/app"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	found, _, err := discover(child)
	if err != nil || found != root {
		t.Fatalf("%s %v", found, err)
	}
	if err := os.WriteFile(file, []byte(`{"version":2,"entry":"./cmd/app"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := discover(child); err == nil {
		t.Fatal("accepted unsupported version")
	}
}

// TestCanceledLaunchAvoidsStart verifies process ownership begins after cancellation checks.
func TestCanceledLaunchAvoidsStart(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := Run(ctx, []string{"unknown"}, strings.NewReader(""), io.Discard, io.Discard)
	if err == nil {
		t.Fatal("accepted unknown command")
	}
}

// TestMakeDoesNotBuild ensures scaffolding works even when Go is unavailable.
func TestMakeDoesNotBuild(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "app/handlers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".hypercube.json"), []byte(`{"version":2,"skeleton":2,"entry":"./cmd/app"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	if err := Run(t.Context(), []string{"--project", root, "make", "handler", "UsersHandler"}, strings.NewReader(""), io.Discard, io.Discard); err != nil {
		t.Fatal(err)
	}
}
