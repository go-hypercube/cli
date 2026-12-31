package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/go-hypercube/cli/internal/starter"
)

// keyProject creates a minimal generated project with no Go sources or services.
func keyProject(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".hypercube.json"), []byte(`{"version":2,"skeleton":2,"entry":"./cmd/app"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	return root
}

// TestKeyLifecycle verifies generation, staged activation, preservation and private writes.
func TestKeyLifecycle(t *testing.T) {
	root := keyProject(t)
	path := filepath.Join(root, ".env")
	original := "# comment\nOTHER=keep me\nAPP_KEY= # persistent secret\nAPP_PREVIOUS_KEYS=[]\n"
	if err := os.WriteFile(path, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		t.Helper()
		var out bytes.Buffer
		if err := keyCommand(t.Context(), root, args, &out, &out); err != nil {
			t.Fatal(err)
		}
		return out.String()
	}
	run("generate")
	data, _ := os.ReadFile(path)
	_, values, err := keyAssignments(data)
	if err != nil {
		t.Fatal(err)
	}
	old := values["APP_KEY"]
	if _, err = masterID(old); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "OTHER=keep me\n") || !strings.Contains(string(data), " # persistent secret") {
		t.Fatal("unrelated content lost")
	}
	out := run("rotate", "--prepare")
	if strings.Contains(out, old) {
		t.Fatal("secret printed")
	}
	data, _ = os.ReadFile(path)
	_, values, _ = keyAssignments(data)
	if values["APP_KEY"] != old {
		t.Fatal("prepare activated key")
	}
	var previous []string
	if err = json.Unmarshal([]byte(values["APP_PREVIOUS_KEYS"]), &previous); err != nil || len(previous) != 1 {
		t.Fatal("missing prepared key")
	}
	id, _ := masterID(previous[0])
	run("rotate", "--activate", id)
	data, _ = os.ReadFile(path)
	_, values, _ = keyAssignments(data)
	if values["APP_KEY"] != previous[0] || !strings.Contains(values["APP_PREVIOUS_KEYS"], old) {
		t.Fatal("activation lost key")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows does not expose POSIX permission bits through os.Stat.
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode %v", info.Mode())
	}
	if err = keyCommand(t.Context(), root, []string{"generate"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
		t.Fatal("overwrote key")
	}
}

// TestKeyShowNeedsNoProject verifies output-only generation bypasses external settings and discovery.
func TestKeyShowNeedsNoProject(t *testing.T) {
	t.Setenv("APP_KEY", "external")
	var out bytes.Buffer
	if err := keyCommand(t.Context(), "/missing", []string{"generate", "--show"}, &out, &out); err != nil {
		t.Fatal(err)
	}
	if _, err := masterID(strings.TrimSpace(out.String())); err != nil {
		t.Fatal(err)
	}
}

// TestKeyRejectsUnsafeInput preserves malformed, duplicate, externally overridden and locked files.
func TestKeyRejectsUnsafeInput(t *testing.T) {
	key, _ := newMasterKey()
	for name, content := range map[string]string{"duplicate": "APP_KEY=\n# duplicate follows\nAPP_KEY=\n", "invalid": "APP_KEY=bad\n", "empty-previous": "APP_KEY=\nAPP_PREVIOUS_KEYS=[\"\"]\n", "duplicate-key": "APP_KEY=" + key + "\nAPP_PREVIOUS_KEYS=[\"" + key + "\"]\n"} {
		t.Run(name, func(t *testing.T) {
			root := keyProject(t)
			path := filepath.Join(root, ".env")
			_ = os.WriteFile(path, []byte(content), 0o600)
			if err := keyCommand(t.Context(), root, []string{"generate"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
				t.Fatal("accepted invalid input")
			}
			got, _ := os.ReadFile(path)
			if string(got) != content {
				t.Fatal("modified failed operation")
			}
		})
	}
	t.Run("symlink", func(t *testing.T) {
		root := keyProject(t)
		target := filepath.Join(t.TempDir(), "secret")
		_ = os.WriteFile(target, []byte("APP_KEY=\n"), 0o600)
		if err := os.Symlink(target, filepath.Join(root, ".env")); err != nil {
			t.Skip(err)
		}
		if err := keyCommand(t.Context(), root, []string{"generate"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
			t.Fatal("followed symlink")
		}
	})
	t.Run("lock", func(t *testing.T) {
		root := keyProject(t)
		_ = os.WriteFile(filepath.Join(root, ".hypercube-keys.lock"), nil, 0o600)
		if err := keyCommand(t.Context(), root, []string{"generate"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
			t.Fatal("ignored lock")
		}
	})
	t.Run("override", func(t *testing.T) {
		t.Setenv("APP_KEY", "")
		if err := keyCommand(t.Context(), keyProject(t), []string{"generate"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
			t.Fatal("ignored override")
		}
	})
	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if err := keyCommand(ctx, keyProject(t), []string{"generate"}, &bytes.Buffer{}, &bytes.Buffer{}); err == nil {
			t.Fatal("ignored cancellation")
		}
	})
}

// TestGeneratedKeyRotation validates CLI-written key files with the actual core loader.
func TestGeneratedKeyRotation(t *testing.T) {
	framework := os.Getenv("HYPERCUBE_FRAMEWORK_DIR")
	if framework == "" {
		t.Skip("set HYPERCUBE_FRAMEWORK_DIR for generated key configuration integration")
	}
	root := filepath.Join(t.TempDir(), "project")
	if err := starter.Generate(root, starter.Options{Module: "example.com/keytest", Database: "none", Cache: "memory", Queue: "none", Storage: "none", FrameworkVersion: starter.FrameworkVersion}); err != nil {
		t.Fatal(err)
	}
	if err := keyCommand(t.Context(), root, []string{"rotate"}, &bytes.Buffer{}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	source := `package config
import("testing";"os";"github.com/go-hypercube/go-hypercube/config")
// TestRotatedConfig verifies the generated application reads both keys.
func TestRotatedConfig(t *testing.T){
 c,err:=Load("../.env");if err!=nil{t.Fatal(err)}
 keys,err:=c.App.Keys.Derive("csrf");if err!=nil||len(keys.IDs())!=2{t.Fatal("rotated keyring unavailable")}
 data,err:=os.ReadFile("../.env");if err!=nil{t.Fatal(err)};values,err:=config.NewEnvConfigFromString(string(data));if err!=nil{t.Fatal(err)};ring,err:=config.AppKeys(values);if err!=nil{t.Fatal(err)};same,err:=ring.Derive("csrf");if err!=nil||same.ActiveID()!=keys.ActiveID(){t.Fatal("key ID mismatch")}
}
`
	if err := os.WriteFile(filepath.Join(root, "config/rotation_test.go"), []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"mod", "edit", "-replace=github.com/go-hypercube/go-hypercube=" + framework}, {"mod", "tidy"}, {"test", "./config"}} {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
		cmd := exec.CommandContext(ctx, "go", args...)
		cmd.Dir = root
		cmd.Env = append(os.Environ(), "GOWORK=off")
		output, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			t.Fatalf("go %v: %v\n%s", args, err, output)
		}
	}
}

// TestKeyAssignmentSyntax preserves native dotenv forms and unrelated multiline values.
func TestKeyAssignmentSyntax(t *testing.T) {
	key, _ := newMasterKey()
	for _, assignment := range []string{"APP_KEY: " + key, "export\tAPP_KEY=" + key, "APP_KEY=\"" + key + "\"# keep", "APP_KEY='" + key + "'\t# keep"} {
		t.Run(assignment[:7], func(t *testing.T) {
			root := keyProject(t)
			path := filepath.Join(root, ".env")
			original := "OTHER='first\nAPP_KEY=unrelated\nlast'\n" + assignment + "\nAPP_PREVIOUS_KEYS=[]\n"
			if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
				t.Fatal(err)
			}
			var out bytes.Buffer
			if err := keyCommand(t.Context(), root, []string{"generate"}, &out, &out); err == nil {
				t.Fatal("replaced existing key")
			}
			if err := keyCommand(t.Context(), root, []string{"rotate"}, &out, &out); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(data), "OTHER='first\nAPP_KEY=unrelated\nlast'\n") {
				t.Fatal("unrelated multiline setting changed")
			}
			_, values, err := keyAssignments(data)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(values["APP_PREVIOUS_KEYS"], key) {
				t.Fatal("original key lost")
			}
			if strings.Contains(assignment, "# keep") && !strings.Contains(string(data), "# keep") {
				t.Fatal("comment lost")
			}
		})
	}
}
