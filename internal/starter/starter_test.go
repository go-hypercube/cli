package starter

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// testOptions supplies explicit selections without contacting a module proxy.
func testOptions() Options {
	return Options{Module: "example.com/demo", Database: "none", Cache: "memory", Queue: "none", Storage: "none", FrameworkVersion: "v0.0.0-20261229000000-cf8c0ab8cdef"}
}

// TestRenderCatalog checks every supported combination for valid formatted sources.
func TestRenderCatalog(t *testing.T) {
	for _, db := range Databases {
		for _, cache := range Caches {
			for _, queue := range Queues {
				for _, storage := range Storages {
					o := testOptions()
					o.Database = db
					o.Cache = cache
					o.Queue = queue
					o.Storage = storage
					if db == "none" && (cache == "sql" || queue == "sql") {
						if o.Validate() == nil {
							t.Fatal("accepted SQL without database")
						}
						continue
					}
					files, err := Render(o)
					if err != nil {
						t.Fatalf("%s/%s/%s/%s: %v", db, cache, queue, storage, err)
					}
					if !strings.Contains(files["bootstrap/app.go"], "func New(") {
						t.Fatal("no bootstrap")
					}
					if strings.Contains(files["go.mod"], "replace ") {
						t.Fatal("workspace replacement leaked")
					}
					if strings.Contains(files[".env.example"], "APP_KEY=\n") == false {
						t.Fatal("example secret")
					}
				}
			}
		}
	}
}

// TestGenerateProtectsDestination verifies validation and exclusive publication.
func TestGenerateProtectsDestination(t *testing.T) {
	root := t.TempDir()
	destination := filepath.Join(root, "app")
	o := testOptions()
	if err := Generate(destination, o); err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(filepath.Join(destination, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(destination, ".env"))
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		// Windows exposes the read-only attribute, not Unix access permissions.
		if info.Mode().Perm()&0o200 == 0 {
			t.Fatalf("generated .env is read-only: %v", info.Mode())
		}
	} else if info.Mode().Perm() != 0o600 {
		t.Fatalf("generated .env permissions = %v, want 0600", info.Mode())
	}
	if err := Generate(destination, o); err == nil {
		t.Fatal("overwrote existing directory")
	}
	again, _ := os.ReadFile(filepath.Join(destination, ".env"))
	if string(env) != string(again) {
		t.Fatal("secret overwritten")
	}
	o.Database = "invalid"
	bad := filepath.Join(root, "bad")
	if Generate(bad, o) == nil {
		t.Fatal("accepted invalid driver")
	}
	if _, err := os.Stat(bad); !os.IsNotExist(err) {
		t.Fatal("invalid project touched destination")
	}
}

// TestSecretsAreIndependent ensures generation never shares a fixed key.
func TestSecretsAreIndependent(t *testing.T) {
	a, err := Render(testOptions())
	if err != nil {
		t.Fatal(err)
	}
	b, err := Render(testOptions())
	if err != nil {
		t.Fatal(err)
	}
	if a[".env"] == b[".env"] {
		t.Fatal("shared application key")
	}
}

// TestPublishedFrameworkDefault verifies the reviewed default is usable without an override.
func TestPublishedFrameworkDefault(t *testing.T) {
	o := testOptions()
	o.FrameworkVersion = FrameworkVersion
	if _, err := Render(o); err != nil {
		t.Fatalf("published default rejected: %v", err)
	}
	o.FrameworkVersion = "UNRELEASED"
	if err := o.Validate(); err == nil {
		t.Fatal("unreleased placeholder accepted")
	}
}
