// Package starter renders selected, typed driver adapters into runnable projects.
package starter

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/module"
)

// FrameworkVersion is set to a reviewed published console revision at release.
// Development builds require --framework-version until that revision exists.
const FrameworkVersion = "UNRELEASED"

// Databases lists supported shared database dialects.
var (
	Databases = []string{"none", "sqlite", "postgres", "mysql"}
	// Caches lists supported cache adapters.
	Caches = []string{"memory", "sql", "redis", "valkey"}
	// Queues lists supported queue adapters and the disabled choice.
	Queues = []string{"none", "memory", "sql", "redis", "valkey", "rabbitmq", "sqs"}
	// Storages lists supported disk adapters and the disabled choice.
	Storages = []string{"none", "local", "s3"}
)

// Manifest identifies the generated project executable.
type Manifest struct {
	// Version is the manifest format, currently two.
	Version int `json:"version"`
	// Entry is the module-relative executable package.
	Entry string `json:"entry"`
	// Skeleton identifies the generated layout.
	Skeleton int `json:"skeleton"`
	// SQL and Queue record scaffolding capabilities.
	SQL   bool `json:"sql"`
	Queue bool `json:"queue"`
}

// Options contains explicit generation decisions, never inferred driver defaults.
type Options struct {
	// Outbox enables explicit encrypted transactional dispatch configuration.
	Outbox bool
	// Module is the application's Go module path.
	Module string
	// Database, Cache, Queue, and Storage select generated adapters.
	Database, Cache, Queue, Storage string
	// FrameworkVersion pins a published revision containing the console package.
	FrameworkVersion string
}

// Validate rejects incompatible selections before filesystem changes.
func (o Options) Validate() error {
	if o.Outbox && (o.Database == "none" || o.Queue == "none") {
		return errors.New("outbox requires a SQL database and queue")
	}
	if err := module.CheckPath(o.Module); err != nil {
		return fmt.Errorf("module: %w", err)
	}
	for _, selection := range []struct {
		value   string
		choices []string
	}{{o.Database, Databases}, {o.Cache, Caches}, {o.Queue, Queues}, {o.Storage, Storages}} {
		if !slices.Contains(selection.choices, selection.value) {
			return fmt.Errorf("invalid or missing driver %q", selection.value)
		}
	}
	if o.Database == "none" && (o.Cache == "sql" || o.Queue == "sql") {
		return errors.New("SQL cache and queue require a database")
	}
	if o.FrameworkVersion == "" || o.FrameworkVersion == FrameworkVersion {
		return errors.New("console runtime is not released yet; --framework-version must identify a published revision containing console")
	}
	if err := module.Check("github.com/go-hypercube/go-hypercube", o.FrameworkVersion); err != nil {
		return fmt.Errorf("framework version: %w", err)
	}
	return nil
}

// Generate renders in staging and publishes exclusively into a new directory.
func Generate(destination string, o Options) error {
	if err := o.Validate(); err != nil {
		return err
	}
	if _, err := os.Lstat(destination); err == nil {
		return errors.New("destination already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	files, err := Render(o)
	if err != nil {
		return err
	}
	parent := filepath.Dir(destination)
	stage, err := os.MkdirTemp(parent, ".hypercube-stage-")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(stage) }()
	for name, content := range files {
		target := filepath.Join(stage, name)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		mode := os.FileMode(0o644)
		if name == ".env" {
			mode = 0o600
		}
		if err := os.WriteFile(target, []byte(content), mode); err != nil {
			return err
		}
	}
	// Mkdir is exclusive, so a racing invocation can never replace an existing tree.
	if err := os.Mkdir(destination, 0o755); err != nil {
		return err
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := os.Rename(filepath.Join(stage, entry.Name()), filepath.Join(destination, entry.Name())); err != nil {
			return fmt.Errorf("publishing project (partial files retained): %w", err)
		}
	}
	return nil
}

// Render produces formatted sources and configuration without executing Go tools.
func Render(o Options) (map[string]string, error) {
	if err := o.Validate(); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	source, deps, env, err := bootstrap(o)
	if err != nil {
		return nil, err
	}
	source, factory, err := splitFactories(source, o.Module)
	if err != nil {
		return nil, err
	}
	manifest, _ := json.MarshalIndent(Manifest{Version: 2, Entry: "./cmd/app", Skeleton: 2, SQL: o.Database != "none", Queue: o.Queue != "none"}, "", "  ")
	files := map[string]string{
		".hypercube.json":              string(manifest) + "\n",
		".gitignore":                   ".env\n/bin/\n/storage/app/*\n!/storage/app/.gitkeep\n/storage/logs/*\n!/storage/logs/.gitkeep\n*.lock\n*.db*\n",
		"go.mod":                       "module " + o.Module + "\n\ngo 1.27.3\n\nrequire (\n github.com/go-hypercube/go-hypercube " + o.FrameworkVersion + "\n" + deps + ")\n",
		".env.example":                 "HTTP_ADDR=127.0.0.1:8080\nHTTP_DEVELOPMENT=true\nAPP_KEY=\n" + env,
		".env":                         "HTTP_ADDR=127.0.0.1:8080\nHTTP_DEVELOPMENT=true\nAPP_KEY=" + base64.StdEncoding.EncodeToString(key) + "\n" + env,
		"bootstrap/drivers/drivers.go": factory,
		"bootstrap/app.go":             source,
		"resources/views/welcome.html": "<!doctype html><html lang=\"en\"><title>Hypercube</title><h1>Your Hypercube project is running</h1></html>\n",
		"cmd/app/main.go":              strings.ReplaceAll(mainTemplate, "MODULE", o.Module),
		"README.md":                    readme(o),
	}
	for name, content := range skeleton(o) {
		files[name] = content
	}
	for name, source := range files {
		if strings.HasSuffix(name, ".go") {
			formatted, err := format.Source([]byte(source))
			if err != nil {
				return nil, fmt.Errorf("format %s: %w", name, err)
			}
			files[name] = string(formatted)
		}
	}
	return files, nil
}

// mainTemplate owns signal cancellation and maps runtime failures to exit status.
const mainTemplate = `// Command app runs this project's registered application commands.
package main
import("context";"errors";"fmt";"os";"os/signal";"syscall";"MODULE/bootstrap";"github.com/go-hypercube/go-hypercube/console")
// main owns process signals and exit status.
func main(){ctx,stop:=signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM);defer stop();if err:=console.Run(ctx,os.Args[1:],console.Options{Factory:bootstrap.New,Stdout:os.Stdout,Stderr:os.Stderr});err!=nil{fmt.Fprintln(os.Stderr,err);if errors.Is(err,console.ErrUsage){os.Exit(2)};os.Exit(1)}}
`

// readme documents the selected adapters and explicit deployment responsibilities.
func readme(o Options) string {
	return fmt.Sprintf(`# %s

Generated with database=%s, cache=%s, queue=%s, storage=%s.

Run `+"`hypercube serve`"+` and open http://127.0.0.1:8080.
Use `+"`hypercube routes --json`"+` to inspect routes, including plugins.
Run `+"`hypercube migrate up`"+` before SQL-backed operations, then
`+"`hypercube seed`"+`. Inspect with `+"`hypercube migrate status`"+` and `+"`hypercube seed status`"+`.
Run `+"`hypercube command list`"+`, `+"`hypercube command run SendReport -- your-name`"+`,
`+"`hypercube worker --queue default`"+`, and `+"`hypercube schedule run`"+`.
Workers and schedulers start only through explicit commands. Memory queues cannot
exchange jobs between these separate processes. Use a persistent queue for that workflow.
Local storage allows one process owner per directory; choose S3 for shared disks.
SQLite requires CGO and a C compiler. Provision external databases, queues and buckets
before use. SQS needs Standard source queues and explicit <name>-dlq queues;
its default message ID registry is process-local. Configure a shared IDStore for
cross-process logical-ID uniqueness. Redis/Valkey connection settings are shared
between selected cache and queue adapters.

Edit bootstrap/providers.go to register services, plugins and schedules.
Routes in routes/web.go and routes/api.go mount app/handlers; resources/views is embedded.
Configuration lives in config/*.go; config.Load validates before opening connections.
Change selected drivers explicitly in bootstrap/drivers and go.mod.

Create components without building or booting the application:

    make make-migration NAME=create_users_table
    make make-seeder NAME=AdminSeeder
    make make-handler NAME=UsersHandler
    make make-job NAME=SendWelcomeEmail
    make make-command NAME=SendReport

Complete both SQL sections before running make migrate. Rebuild after adding SQL;
bootstrap discovers embedded database/migrations files automatically.
Implement generated executable stubs before running them: their initial methods
return explicit errors. Seeders, jobs and commands are registered automatically.
Mount handlers in routes/web.go or routes/api.go with your chosen method and path.
Use make command NAME=SendReport ARGS=your-name to forward command arguments.
Use make worker to consume jobs dispatched to the default queue.
Outbox-enabled projects require a persistent keyring and a separate hypercube outbox relay process. Use hypercube migrate up to create its schema.
The registries start empty. Keep Registry as an explicit slice literal return for
safe generator edits. Manifest version 2 records SQL and queue capabilities;
regenerate older demo projects. A failed or interrupted generator retains its lock;
inspect the component and registry before removing .hypercube-scaffold.lock.
APP_KEY is a persistent, base64-encoded 32-byte secret. Keep .env private; configure
HTTP_DEVELOPMENT=false and your production environment before deployment.
Environment variables override .env, including explicitly empty values.
S3_ENDPOINT is optional; S3_BUCKET and AWS_REGION are required when selecting S3.
Optional AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY and AWS_SESSION_TOKEN are passed
explicitly to the SDK; otherwise it uses the standard credential chain. SQS_ENDPOINT optionally selects a local emulator.
Optional CACHE_NAMESPACE and QUEUE_PREFIX configure supported adapter namespaces.
QUEUE_POLLING_TIMEOUT, QUEUE_POLLING_INTERVAL and QUEUE_VISIBILITY_TIMEOUT accept Go
durations. Absent optional settings retain driver defaults. S3_PATH_STYLE accepts
an explicit boolean. STORAGE_SIGNING_URL and STORAGE_SIGNING_KEY enable local
signed grants (mount the disk HTTP handler explicitly in your application).

Deploy with `+"`go build -o app ./cmd/app`"+` and `+"`./app serve`"+`.
The installed CLI uses your local Go compiler and project dependencies on each invocation.
`, o.Module, o.Database, o.Cache, o.Queue, o.Storage)
}
