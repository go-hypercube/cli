package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPlainEntryPoints keeps help and nonterminal invocations free of terminal controls.
func TestPlainEntryPoints(t *testing.T) {
	for _, args := range [][]string{nil, {"--help"}, {"help"}} {
		var out bytes.Buffer
		if err := Run(t.Context(), args, strings.NewReader(""), &out, &out); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "hypercube tui") || strings.Contains(out.String(), "\x1b") {
			t.Fatalf("unexpected help: %q", out.String())
		}
	}
	var out bytes.Buffer
	if err := Run(t.Context(), []string{"tui"}, strings.NewReader(""), &out, &out); err == nil {
		t.Fatal("TUI accepted redirected terminal")
	}
}

// TestNeedsWizard distinguishes complete scripted selections from missing fields.
func TestNeedsWizard(t *testing.T) {
	if needsWizard([]string{"--help"}) {
		t.Fatal("help must stay plain")
	}
	if !needsWizard([]string{"demo", "--module", "example.com/demo"}) {
		t.Fatal("missing fields accepted")
	}
	if needsWizard([]string{"demo", "--module=example.com/demo", "--database=none", "--cache=memory", "--queue=none", "--storage=none"}) {
		t.Fatal("complete flags need wizard")
	}
}

// TestExplicitCreationNeverPrompts verifies optional features stay opt-in for ordinary commands.
func TestExplicitCreationNeverPrompts(t *testing.T) {
	input, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	var out bytes.Buffer
	err = Run(t.Context(), []string{"new", filepath.Join(t.TempDir(), "demo"), "--module=example.com/demo", "--database=sqlite", "--cache=memory", "--queue=sql", "--storage=none", "--framework-version=UNRELEASED"}, input, &out, &out)
	if err == nil || !strings.Contains(err.Error(), "framework-version") {
		t.Fatalf("expected version validation without reading stdin, got %v; output %q", err, out.String())
	}
	if strings.Contains(out.String(), "outbox?") {
		t.Fatal("ordinary creation prompted for an optional feature")
	}
}
