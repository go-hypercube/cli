# Hypercube CLI

Install with `go install github.com/go-hypercube/cli/cmd/hypercube@<revision>`.
Go 1.27.3 or newer is required. The installed command uses the local Go compiler.

## Terminal workspace

Run `hypercube` in an interactive terminal, or use `hypercube tui` explicitly.

Ordinary commands (`hypercube serve`, `hypercube migrate up`, `--json`, and
fully specified `hypercube new ...`) continue to run directly. Redirected bare
invocations print help; explicit `tui` requires terminal input and output.

The workspace uses the framework's mint wireframe identity, standard terminal
characters, keyboard navigation, and one active project. Use `--project` to
select the initial project, `--no-motion` for static indicators, and `NO_COLOR=1`
to disable color. A narrow terminal collapses the sidebar; below 60 columns or
18 rows the resize notice leaves cancellation and exit available.

The workspace owns processes it starts. Leaving a screen keeps them running;
exiting or switching projects stops and joins them. Running means a child process
started, not that a service passed a readiness check. Builds are serialized,
process and log history are bounded, and cancellation permits the configured
shutdown grace before forced termination. Windows termination uses a kill-on-close job object
for the process tree because interrupt delivery is unavailable.

Route and schedule discovery require explicit execution: these commands can
invoke application Boot hooks. Navigation never starts project services or
creates database schemas. Memory queues remain process-local, and local storage
retains its exclusive ownership restriction.

Connect to an existing authorized Inspect mount with:

```sh
hypercube tui --inspect-url http://127.0.0.1:8080/inspect
```

Provide authentication through `HYPERCUBE_INSPECT_HEADERS`, a JSON object mapping
header names to values, or select another environment variable with
`--inspect-headers-env`. Keep credentials out of URLs and command arguments.
Use HTTPS for remote connections. Inspect uses read-only endpoints and existing
application authorization; it never bypasses authentication or enables collection.
The execution timelines show best-effort captured history, including incomplete,
expired, truncated and dropped observations; they are not an audit ledger.

## Create a project

`hypercube new myapp` prompts for a module path and each driver category on a
terminal. Every driver selection is explicit. For scripts, provide all choices:

```sh
hypercube new myapp --module example.com/myapp --database sqlite --cache memory --queue sql --storage none --framework-version <published-version>
cd myapp
hypercube migrate up
hypercube seed
hypercube serve --addr 127.0.0.1:8080
```

New projects default to the published framework `v0.2.0`, which includes console
and Inspect support. Use `--framework-version` to select another compatible
published revision.

Databases: none, sqlite, postgres, mysql. Caches: memory, sql, redis, valkey.
Queues: none, memory, sql, redis, valkey, rabbitmq, sqs. Storage: none, local, s3.
SQL cache/queue require a database. SQLite requires CGO. Generated adapters import
only selected modules and pin their published revisions. Edit bootstrap code to
change drivers; there is no runtime driver switch or source rewriting.

The generator refuses existing destinations. It writes a private .env with a new
application key, a safe .env.example, typed configuration, organized application packages, embedded welcome page and project
instructions. Failed dependency/build checks preserve the project for recovery.
External databases, buckets and queues must be provisioned separately.

## Run project commands

Commands are serve, routes, migrate up/status/down/rollback, seed run/status,
worker, command list/run, and schedule list/run. Use --help on any project command.
Lists/status support --json. Worker requires --queue; --concurrency, --job-timeout
and --settlement-timeout configure consumption. Named commands default to the
owner namespace; pass command arguments after --.

The tool discovers .hypercube.json in the current directory or its ancestors.
`hypercube --project /path/to/app routes --json` selects a project explicitly.
Each invocation builds into a private temporary directory, then starts the
project's executable with its environment, streams and working directory.
--build-timeout defaults to 5m. Cancellation allows cleanup before the tool kills
an unresponsive child after --shutdown-timeout (default 2m). On Windows, delivery
of os.Interrupt is unavailable and cancellation falls back to termination.

Serve, workers and schedulers run as separate processes. Memory queues do not
exchange jobs across them. Local storage uses an exclusive sidecar lock; use S3
when processes must share a disk. Provider schemas initialize only through migrate
up; status commands do not initialize them. Application/plugin hooks can perform
their own IO.

## Verification and release

Run make fmt, make test, make lint, and
`go test -race -count=1 -timeout=5m ./...`.

For generated-project compilation and SQLite lifecycle checks:

```sh
HYPERCUBE_FRAMEWORK_DIR=/absolute/path/to/go-hypercube go test -count=1 -timeout=15m -run TestGeneratedProjects -v ./internal/starter
```

This explicit development replacement is used only inside temporary test modules;
it does not establish published-version compatibility. The matrix covers every
adapter and each SQL dialect. Live external-provider behavior additionally
requires the services documented by the selected driver repositories.

Verify published dependencies without a local replacement:

```sh
HYPERCUBE_TEST_PUBLISHED=1 go test -count=1 -timeout=15m -run 'TestGeneratedProjects|TestGeneratedOutbox|TestGeneratedInspect' -v ./internal/starter
```

This uses the generated framework and adapter pins directly. Never ship a
workspace-relative replacement. Test changed runtime pins before releasing the CLI.

## Optional Inspect setup

The creation wizard offers Inspect setup. For scripts, select it explicitly:

```sh
hypercube new demo --module example.com/demo --database sqlite --cache memory --queue sql --storage none --inspect --inspect-store sql
```

Omit `--inspect-store` to use memory history; SQL history requires a database.
Generated Inspect is disabled at runtime until `INSPECT_ENABLED=true` and a private
`INSPECT_ACCESS_KEY` are supplied. Its generated redactor omits free-form content;
review that application-owned policy before enabling richer diagnostics. SQL
history requires explicit `hypercube migrate up`. Follow the generated README
for authorization, shared history identity, ownership, and redaction settings.

## Generate application components

New projects use manifest and skeleton version 2. Regenerate older demo projects.
The application starts with empty command, job and seeder registries. Use:

```sh
hypercube make migration create_users_table
hypercube make seeder AdminSeeder
hypercube make handler UsersHandler
hypercube make job SendWelcomeEmail
hypercube make command SendReport
```

These commands do not compile or boot the application. SQL is required for migrations
and seeders; jobs require a queue. Complete both migration SQL sections before
startup, implement executable stubs, and mount handlers in routes/web.go or
routes/api.go with your chosen method and path. Component registries are updated
through AST-validated edits; custom unsupported Registry bodies are refused.
Equivalent Makefile targets use `make make-handler NAME=UsersHandler`, etc.
Run `make migrate`, `make seed`, `make command NAME=SendReport ARGS=example`,
and `make worker` after implementation. SQL and views are embedded on rebuild.

Configuration lives in config/*.go. config.Load combines Go defaults, optional
.env and environment overrides before opening connections. bootstrap/drivers owns
selected adapters; bootstrap/providers.go registers application providers.

### Transactional outbox projects

Use `hypercube new <directory> ... --outbox` with an explicit SQL database and
queue selection. The wizard offers the same opt-in when those dependencies are
selected. Generated configuration requires `OUTBOX_SCOPE`,
`OUTBOX_ACTIVE_KEY_ID`, and `OUTBOX_KEYS` (a JSON object mapping IDs to
base64-encoded persistent 32-byte keys). Blank example keys intentionally fail
startup. Load real keys from your secret manager; startup never generates keys or
reuses the HTTP APP_KEY. Keep old keys during rotation while recoverable intents
or queued encrypted payloads still need them.

Run `hypercube migrate up` explicitly, then run `hypercube outbox relay` alongside
queue workers. `outbox status --json`, `outbox status --id ID`, `outbox retry ID`,
and `outbox prune --older-than 168h --limit 256 --force` provide scoped operations.
Existing projects can wire the store through bootstrap and its infrastructure
migration callback without regenerating their application.

The default framework pin includes the transactional outbox and its console
integration. CI tests the selected published framework and generated adapters.
