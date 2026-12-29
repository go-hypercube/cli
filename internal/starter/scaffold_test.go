package starter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestScaffoldComponents checks typed registry edits and collision protection without services.
func TestScaffoldComponents(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	o := testOptions()
	o.Database = "sqlite"
	o.Queue = "memory"
	if err := Generate(root, o); err != nil {
		t.Fatal(err)
	}
	manifest := Manifest{Version: 2, Skeleton: 2, SQL: true, Queue: true}
	for _, kind := range []string{"handler", "seeder", "job", "command", "migration"} {
		name := "Example"
		if kind == "migration" {
			name = "create_users"
		}
		created, err := Scaffold(root, manifest, kind, name)
		if err != nil {
			t.Fatal(kind, err)
		}
		if _, err = os.Stat(filepath.Join(root, created)); err != nil {
			t.Fatal(err)
		}
		if kind != "migration" {
			if _, err = Scaffold(root, manifest, kind, name); err == nil {
				t.Fatal("accepted collision")
			}
		}
	}
	for _, path := range []string{"app/jobs/registry.go", "app/commands/registry.go", "database/seeders/registry.go"} {
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil || !strings.Contains(string(data), "Example{}") {
			t.Fatalf("%s: %s %v", path, data, err)
		}
	}
	for _, kind := range []string{"migration", "seeder", "job"} {
		if _, err := Scaffold(root, Manifest{Version: 2, Skeleton: 2}, kind, "Blocked"); err == nil {
			t.Fatal("missing capability", kind)
		}
	}
	for _, name := range []string{"../escape", "a-b", "for", "_"} {
		if _, err := Scaffold(root, manifest, "handler", name); err == nil {
			t.Fatal("invalid name", name)
		}
	}
}

// TestModifiedRegistryIsPreserved verifies unrelated comments and unsupported edits.
func TestModifiedRegistryIsPreserved(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	o := testOptions()
	if err := Generate(root, o); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "app/commands/registry.go")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	original := "// custom comment kept verbatim\n" + string(data) + "\n// other returns a user value.\nfunc other() int { return 42 }\n"
	if err = os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	m := Manifest{Version: 2, Skeleton: 2}
	if _, err = Scaffold(root, m, "command", "First"); err != nil {
		t.Fatal(err)
	}
	result, _ := os.ReadFile(path)
	if !strings.Contains(string(result), "func other() int { return 42 }") || !strings.HasPrefix(string(result), "// custom comment kept verbatim") {
		t.Fatal(string(result))
	}
	if _, err = Scaffold(root, m, "command", "Second"); err != nil {
		t.Fatal(err)
	}
	broken := strings.Replace(string(data), "return []cmd.Command{}", "panic(\"custom\")", 1)
	if err = os.WriteFile(path, []byte(broken), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err = Scaffold(root, m, "command", "Third"); err == nil {
		t.Fatal("accepted modified registry")
	}
	if _, err = os.Stat(filepath.Join(root, "app/commands/third.go")); !os.IsNotExist(err) {
		t.Fatal("partial scaffold", err)
	}
}

// TestInterruptedScaffoldRefusesFurtherWrites protects recovery from an interrupted process.
func TestInterruptedScaffoldRefusesFurtherWrites(t *testing.T) {
	root := filepath.Join(t.TempDir(), "app")
	if err := Generate(root, testOptions()); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".hypercube-scaffold.lock"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Scaffold(root, Manifest{Version: 2, Skeleton: 2}, "command", "Blocked"); err == nil {
		t.Fatal("ignored interrupted generator lock")
	}
	if _, err := os.Stat(filepath.Join(root, "app/commands/blocked.go")); !os.IsNotExist(err) {
		t.Fatal("partial component", err)
	}
}
