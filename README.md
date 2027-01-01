# Hypercube CLI

Install with `go install github.com/go-hypercube/cli/cmd/hypercube@<revision>`.
Go 1.27.3 or newer is required. The installed command uses the local Go compiler.

Alternatively, download a prebuilt archive from [GitHub Releases](https://github.com/go-hypercube/cli/releases).
Linux supports `amd64`, `arm64`, and `riscv64`; macOS (`darwin`) and Windows
support `amd64` and `arm64`. Choose `amd64` for 64-bit Intel/AMD machines or
`arm64` for Apple Silicon and other 64-bit ARM machines.

Extract the `.tar.gz` (Linux/macOS) or `.zip` (Windows), then put `hypercube`
or `hypercube.exe` in a directory on your `PATH`. Download `checksums.txt` from
the same release and verify the archive before extracting:

```sh
sha256sum --ignore-missing --check checksums.txt  # Linux
shasum -a 256 hypercube_v0.1.1_darwin_arm64.tar.gz  # macOS: compare with checksums.txt
```

On Windows, use `Get-FileHash .\hypercube_v0.1.1_windows_amd64.zip -Algorithm SHA256`
in PowerShell and compare the result with `checksums.txt`.
Prebuilt CLI binaries still need Go 1.27.3 or newer on `PATH` to generate and run
projects. SQLite projects additionally require CGO and a C compiler.

## Terminal workspace

Run `hypercube` in an interactive terminal, or use `hypercube tui` explicitly.

Ordinary commands (`hypercube serve`, `hypercube migrate up`, `--json`, and
fully specified `hypercube new ...`) continue to run directly. Redirected bare
invocations print help; explicit `tui` requires terminal input and output.

The interface shows one full-screen step at a time. Without a project, choose
Create project or Open project. With a project open, choose a category and then an
action. Creation and command setup ask one question per screen; timeouts, version
overrides and output settings are behind Advanced options. Review shows effective
settings before anything runs. Use `v` on review to inspect the exact argument list.

There is one bottom action bar. Information about the highlighted option appears
directly above it and updates before you accept that option. Enter continues or
executes the reviewed action; Esc goes Back and retains your draft. Ctrl+C cancels
an unsubmitted flow, requests Quit from menus, or requests Stop on active task
output. Exiting with active tasks requires an explicit confirmation. Inspect's
Actions menu contains filters, refresh, pagination and connection settings.

Successful creation offers Open project; it does not start the application.
Failed or canceled generation preserves files and output for recovery and never
restarts over an existing directory. All driver choices require explicit acceptance;
Inspect and Outbox remain opt-in, and infrastructure migrations remain explicit.

The interface uses standard Bubble Tea, Bubbles and Huh controls, terminal-native
background colors, and one active project. Use `--project` to select the initial
project, `--no-motion` for static indicators, and `NO_COLOR=1` to disable color.
Below 60 columns or 18 rows, a resize notice preserves your current step and
leaves cancellation and exit available.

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

New projects default to the published framework `v0.3.0`, which includes console,
Inspect, and application master-key rotation support. Local-storage projects use
`hypercube-storage-local v0.2.0` for rotating signed grants. Use
`--framework-version` to select another compatible published revision.

Databases: none, sqlite, postgres, mysql. Caches: memory, sql, redis, valkey.
Queues: none, memory, sql, redis, valkey, rabbitmq, sqs. Storage: none, local, s3.
SQL cache/queue require a database. SQLite requires CGO. Generated adapters import
only selected modules and pin their published revisions. Edit bootstrap code to
change drivers; there is no runtime driver switch or source rewriting.

The generator refuses existing destinations. It writes a .env with a new
application key, a safe .env.example, typed configuration, organized application packages, embedded welcome page and project
instructions. Failed dependency/build checks preserve the project for recovery.
External databases, buckets and queues must be provisioned separately.
The .env has mode `0600` on Unix. Windows access is governed by inherited
filesystem ACLs; use a project directory restricted to the intended account.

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

The release workflow must be merged before tagging its commit. After the normal
checks pass, create and push a new semantic version tag from the CLI repository:

```sh
git tag -a v0.1.1 -m "Release v0.1.1"
git push origin v0.1.1
```

This publishes a release titled exactly `v0.1.1`, with GitHub-generated notes
between the previous version tag and this tag, seven binary archives, and a
SHA-256 `checksums.txt`. Tags such as `v0.1.1-rc.1` create prereleases.
Existing tags are not released retroactively. Failed uploads leave a draft that
can be resumed by rerunning the workflow; published releases are preserved.

To validate packaging locally with GoReleaser Community v2.20.0:

```sh
python3 -m unittest discover -s .github/scripts -p 'test_*.py'
actionlint .github/workflows/release.yml
goreleaser check
goreleaser release --snapshot --clean --parallelism 2
```

The snapshot builds all seven archives in `dist/` without publishing a release.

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

### Application keys and rotation

Generated applications use `APP_KEY`, a canonical Base64-encoded 32-byte master
secret, and `APP_PREVIOUS_KEYS`, a JSON array of at most eight retained master
keys. Separate purpose-specific keys protect CSRF, outbox intents, job payloads
and local-storage signed grants. Other framework integrations can derive their
own keys from the same immutable keyring. Environment values override `.env`.

Key management runs in the CLI without compiling or booting the application:

```sh
hypercube key generate                 # fill an absent or empty APP_KEY
hypercube key generate --show          # print a new key for a secret manager
hypercube key rotate                   # immediate rotation; coordinated restart
hypercube key rotate --prepare         # retain a new read key; print its ID
hypercube key rotate --activate <id>    # promote the prepared key
```

Commands that edit files preserve unrelated `.env` settings and comments, use an
exclusive project lock, and atomically replace `.env` with mode `0600` on Unix, syncing both the file
and its parent directory before reporting success. Windows uses its filesystem
replacement semantics and does not guarantee durability through power loss. They reject
symlink files, duplicate managed assignments and process-level key overrides.
Use `--show` when your keys come from a secret manager. The command intentionally
prints the secret only with `--show`; other output contains key IDs only. An
interrupted operation may retain `.hypercube-keys.lock`; inspect before removing it.
`key generate` refuses to replace a configured key. No command removes old keys
automatically, and an invalid keyring prevents startup before connections open.

For rolling deployments, first prepare a key and deploy the expanded read keyring
to every web instance, worker, relay and maintenance process. Then activate it and
deploy again. Re-encrypt retained database ciphertext with `hypercube outbox
reencrypt` and, for installed auth plugins, `hypercube command run reencrypt-keys
--namespace auth --timeout 2m -- --batch-size 100`. Both support `--dry-run`.
These commands preserve delivery/authentication state and do not rewrite external
queues or backups. Keep old keys until in-flight/dead-letter jobs, auth proof
challenges, unexpired credentials and links, and recoverable backups no longer
need them. Old CSRF forms remain valid while their signing key is retained.

### Transactional outbox projects

Use `hypercube new <directory> ... --outbox` with an explicit SQL database and
queue selection. The wizard offers the same opt-in when those dependencies are
selected. Generated configuration requires `OUTBOX_SCOPE` and the application
master `APP_KEY`. Separate outbox and job-payload keys are derived automatically.
Startup never generates replacement keys. Keep retained keys while recoverable
intents, encrypted queued jobs, dead letters or backups still need them.

Run `hypercube migrate up` explicitly, then run `hypercube outbox relay` alongside
queue workers. `outbox status --json`, `outbox status --id ID`, `outbox retry ID`,
and `outbox prune --older-than 168h --limit 256 --force` provide scoped operations.
Existing projects can wire the store through bootstrap and its infrastructure
migration callback without regenerating their application.

The default framework pin includes the transactional outbox and its console
integration. CI tests the selected published framework and generated adapters.

### Coordinating master-key API releases

For development verification against the matching framework and local-storage
checkouts, set both replacements explicitly:

```sh
HYPERCUBE_FRAMEWORK_DIR=/absolute/path/to/go-hypercube \
HYPERCUBE_STORAGE_LOCAL_DIR=/absolute/path/to/hypercube-storage-local \
go test -count=1 -timeout=20m -run 'TestGeneratedProjects|TestGeneratedOutbox|TestGeneratedInspect|TestGeneratedKeyRotation' -v ./internal/starter ./internal/cli
```

Before releasing this generator, publish the framework master-key APIs and the
local-storage rotating signing API, then update the framework and local-storage
catalog pins and verify generated projects against those published versions.
Local replacements establish development compatibility only; they do not verify
consumer pins or remote CI. Auth and companion examples must likewise select
published revisions containing the shared key APIs.
