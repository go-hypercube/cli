# Focused Terminal Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Replace the crowded workspace with isolated full-screen steps, one contextual bottom bar, and useful information about the highlighted option directly above it.

**Architecture:** Retain the existing Bubble Tea session, command catalog, executor, task manager, and Inspect client. Render one active screen through shared measured chrome, use standard Huh/Bubbles controls inside it, and keep draft editing separate from validated executable argv. Route keys to the active screen before menu shortcuts.

**Tech Stack:** Go 1.27.3; existing `charm.land/bubbletea/v2 v2.4.2`, `charm.land/bubbles/v2 v2.2.2`, `charm.land/lipgloss/v2 v2.1.2`; `charm.land/huh/v2 v2.0.3`; test-only `charm.land/cvt v1.0.0`; existing ANSI and Linux PTY helpers.

**Spec:** [Focused terminal interaction design](../specs/2027-01-02-focused-terminal-design.md). Read it before executing any task. The user approved the design and subsequently requested implementation with “start”; native execution follows the proposal below.

## Global constraints

- One active screen, one focused decision, and one bottom action bar.
- Contextual information belongs immediately above the bottom bar and updates when the highlighted option changes, before Enter. It is absent when there is nothing useful to explain.
- Maintain the current minimum interactive size of 60 columns by 18 rows.
- Use the terminal's default background and foreground, adaptive muted text, and one restrained accent.
- Preserve public commands/flags, literal argv, explicit driver acceptance, optional-feature opt-in, generator defaults/catalog, task ownership, Inspect authorization/read-only behavior, and existing resource bounds.
- Keep ordinary scripted/redirected entrypoints, `NO_COLOR`, and `--no-motion` working.
- No new terminal renderer, nested terminal program, hidden execution on navigation, automatic migrations/data reset, startup key generation, or framework/adapter API changes.
- Document every new or changed Go function, type, field, interface/method, and global. Use repository formatting, tests, lint, and deterministic synchronization.
- Before execution, recheck the branch, worktree, instructions, and exact framework/CLI revisions; preserve unrelated work. Work only in the CLI repository unless evidence changes the ecosystem disposition.

## Review focus

1. Highlighting is different from accepting: a library selection preview must not satisfy an untouched required driver or start work. Task 2 tests preview, canonical values, and review admission.
2. A changing one/two-row description must not move the footer, hide the selection, or leave stale text after filtering/back/resize. Tasks 1–3 test geometry and selection changes.
3. Keyboard/paste must belong to the current editor; authentication values must not enter information text or survive cancellation. Tasks 2, 3, and 5 test actual messages, Unicode, and masked state.
4. Revisiting upstream selections, existing destinations, admission failure, and partial generation must not reuse stale argv or destroy files. Tasks 2 and 4 test these transitions.
5. Leaving screens, stopping work, switching projects, and exiting must retain cancellation/join guarantees; an admitted/running task is not successful generation. Tasks 4–6 test ownership and confirmed completion.

## File structure

Paths are relative to `/home/nidal/mynidal/proj/go/go-hypercube/cli`.

| File | Responsibility |
| --- | --- |
| `internal/tui/tui.go` | Session owner, event dispatch, active screen, admission, existing lifecycle integration. |
| Create `internal/tui/completion.go` | Validated task admission and explicit post-generation Open. |
| `internal/tui/view.go` | Screen/review/task/Inspect bodies; remove repeated legends and workspace frame. |
| Create `internal/tui/layout.go` | Measured title/body/information/footer geometry and alternate-screen composition. |
| Create `internal/tui/footer.go` | Shared screen key maps and one Bubbles help footer. |
| `internal/tui/forms.go` | Typed fields, validation, literal argv, manifest checks, presentation metadata. |
| Create `internal/tui/wizard.go` | One-step Huh editor, draft acceptance, Back, conditional/advanced steps, review preparation. |
| Create `internal/tui/navigation.go` | Bubbles menus, standard input screens, focused navigation and descriptions. |
| `internal/tui/inspect.go` | Read-only state/request ownership and focused Inspect actions. |
| `internal/tui/tasks.go`, `internal/tui/inspectclient/*` | Preserve contracts; retain their behavioral tests. |
| `internal/tui/*_test.go` | Focused layout/widget/model regressions and existing ownership/redaction coverage. |
| `internal/cli/terminal.go`, `internal/cli/terminal_test.go` | Explicit-project distinction and entrypoint coverage. |
| `internal/cli/terminal_linux_test.go`; create `internal/cli/terminal_runtime_linux_test.go` | Real PTY navigation/restoration and opt-in published creation/runtime workflow. |
| `go.mod`, `go.sum` | Huh dependency; retain current Go/existing direct TUI versions. |
| `README.md`, `.github/workflows/go-test.yml` | Actual interaction/verification documentation and new real PTY workflow. |

No task requires starter-template, framework/adapter API, migration SQL, or driver-pin changes. The design records why those surfaces are checked and unchanged.

### Task 1: Shared screen layout, selection information, and one footer

**Files:** Create `internal/tui/layout.go`, `internal/tui/footer.go`, `internal/tui/layout_test.go`; modify `internal/tui/view.go`, `internal/tui/tui.go`, `internal/tui/forms.go`, `internal/tui/tui_test.go`, `internal/cli/terminal_linux_test.go`.

**Interfaces:**
- Define `screenKind` and `func (m *model) activeScreen() screenKind`, deriving the visible screen from existing state: undersized terminal; confirmation; help; input/actions; palette; review; form; task output/list; Inspect detail/list; home/category. Do not add a second independent screen state machine.
- Define `screenContent` with documented `Title`, `Body`, `Info string`, and `Keys []key.Binding`; `screenLayout` with documented `BodyWidth`, `BodyHeight`, and `InfoHeight int`.
- Produce `func measureLayout(width, height int, info string) screenLayout`, `func renderScreen(width, height int, content screenContent) tea.View`, `func renderFooter(width int, bindings []key.Binding) string`, `func (m *model) screenKeys() []key.Binding`, and `func (m *model) selectionInfo() string`.
- Add documented `Description string` to operations/fields and `ChoiceDescriptions map[string]string` to fields. These are explanatory catalog text, never argv inputs. Preserve existing labels, flags, choice IDs, and values.

- [ ] **Step 1: Write layout/screen regression tests.** For a one-line description at 80x24, assert `len(lines) == 24`, `strings.Contains(lines[21], "SQLite")`, and `strings.Contains(lines[23], "Enter")` after stripping styles. Assert `measureLayout(80, 24, "").InfoHeight == 0` and its body is taller than the one-description layout. For long text assert `InfoHeight == 2`, the primary action remains on the final row, and all `ansi.StringWidth(line) <= 80`. Assert creation/confirmation bodies lack `WORKSPACE`, `terminal workspace`, and `Ctrl+P palette`. Cover 48x14, 60x18, 80x24, 120x36, 200x60 in normal/`NO_COLOR` output. Replace the existing test that requires a wide sidebar; retain behavioral checks.
- [ ] **Step 2: Run `go test ./internal/tui -run 'TestScreenLayout|TestSingleScreen|TestResponsiveViewsStayWithinTerminal' -count=1`.** New tests must fail against current rendering before implementation.
- [ ] **Step 3: Implement these interfaces and route `model.View()` through `renderScreen`.** Reserve two title rows, one separator and one final action row; subtract the actual zero-to-two wrapped info rows before sizing content. Use Bubbles `help`/`key`; suppress expanded help. Remove cube/sidebar, narrow-screen navigation legend, per-body action legends, and the fixed full-screen background. Keep `AltScreen`. Reuse measured geometry in `resize` and all viewports instead of independent `height-15`/`height-17`/`height-22` budgets. Selection/info changes recalculate sizes without recreating controls or losing scroll. Put actual diagnostics in the affected screen body, and retain important execution warnings there. Update `TestTerminalWorkspacePTY` to wait for the actual new `Hypercube` title instead of the removed `HYPERCUBE` banner in this same task.
- [ ] **Step 4: Run `make fmt`, the Step 2 tests, `go test ./internal/tui ./internal/cli -count=1`, and `git diff --check`.** Expect layout, existing navigation, real PTY entry/restoration, and redaction tests to pass. Investigate failures rather than removing behavioral coverage.
- [ ] **Step 5: Commit these files with `refactor(tui): render focused screens with one contextual footer` after applicable checks pass.**

### Task 2: Standard one-question forms and Advanced options

**Files:** Create `internal/tui/wizard.go`, `internal/tui/wizard_test.go`; modify `internal/tui/forms.go`, `internal/tui/tui.go`, `internal/tui/view.go`, `internal/tui/tui_test.go`, `go.mod`, `go.sum`.

**Interfaces:**
- Retain `prepareForm(operation) *form`, `prefillCreate(*form, []string)`, `validateField(field) error`, and `(*form).invocation(project string) ([]string, error)` as canonical validation/argv boundaries.
- Extend `form` with documented draft/editor/accepted-step and Advanced state. Produce `func (f *form) initStep(width, height int) tea.Cmd`, `func (f *form) updateStep(msg tea.Msg, project string) tea.Cmd`, `func (f *form) resizeStep(width, height int)`, `func (f *form) stepView() string`, `func (f *form) stepInfo() string`, and `func (f *form) visibleFields() []int`.
- Change `openOperation` to `func (m *model) openOperation(name string) tea.Cmd` so callers schedule editor initialization. `Init()` initializes a prefilled creation flow alongside the existing heartbeat.
- Consume Task 1's dimensions/metadata. `selectionInfo()` reads the highlighted draft; canonical values change only on accepted validation.

- [ ] **Step 1: Write `TestWizardShowsOneQuestion`, `TestChoicePreviewRequiresAcceptance`, `TestWizardBackPreservesDraft`, `TestWizardConditionalAndAdvancedSteps`, `TestWizardRevalidatesChangedDependencies`, and `TestWizardInputOwnership`.** Add a test-only driver for finite editor messages/commands without running the heartbeat; extend `press` with real arrow/editing/modified/control messages. In the database step, assert `f.Operation.Fields[f.Focus].Value == ""`, highlight PostgreSQL, assert `strings.Contains(f.stepInfo(), "running PostgreSQL server")`, and assert the canonical value remains empty until Enter. Cover explicit driver/feature decisions, hidden Inspect storage/flag when disabled, Advanced defaults/customization, Back into prefilled arguments, existing directories, invalid module paths, SQL-without-database, and changed Outbox dependencies. Assert `qno?`, cursor editing, and Unicode paste remain input, hostile/oversized paste stays sanitized/bounded, and no executor runs before final confirmation.
- [ ] **Step 2: Run `go test ./internal/tui -run 'TestWizard|TestChoicePreview|TestCreationRequiresSelections|TestEveryOperationHasValidatedExplicitArgv|TestCommandArgumentsRemainLiteral' -count=1`.** Expect new sequential-flow tests to fail before implementation.
- [ ] **Step 3: Add/integrate `charm.land/huh/v2 v2.0.3` and implement the interfaces.** Import the pinned version, then `go mod tidy`; retain Go 1.27.3/current direct TUI versions. Verify that exact combination compiles; report an actual incompatibility instead of silently downgrading dependencies. Embed a one-control Huh form with `WithShowHelp(false)`, temporary draft bindings, Enter advancement, parent-owned Esc/Cancel, and resize in place. Follow the spec's creation sequence and Advanced choice. Hidden advanced fields retain exact defaults. Validate the current field/dependencies on acceptance; re-ask invalidated downstream values without selecting replacements. Revalidate all argv for review. Delegate editing/navigation to the library instead of append/backspace/left-right code.
- [ ] **Step 4: Run `make fmt`, Step 2 tests, `go test ./internal/tui -count=1`, and `git diff --check`.** Review module/checksum changes for unintended upgrades; rerun affected tests if resolution changes the intended combination. Expect live descriptions before Enter and unchanged literal argv for existing operations.
- [ ] **Step 5: Commit these files with `feat(tui): guide command setup through isolated form steps` after applicable checks pass.**

### Task 3: Clear onboarding, project menus, and standard Open input

**Files:** Create `internal/tui/navigation.go`, `internal/tui/navigation_test.go`; modify `internal/tui/tui.go`, `internal/tui/forms.go`, `internal/tui/view.go`, `internal/tui/footer.go`, `internal/cli/terminal.go`, `internal/cli/terminal_test.go`, `internal/cli/terminal_linux_test.go`.

**Interfaces:**
- Produce `func (m *model) menuItems() []list.Item` and `func (m *model) updateMenu(msg tea.Msg) tea.Cmd`, using Bubbles selection/filtering. Selected-item metadata drives `selectionInfo()`; never index the unfiltered catalog to describe a filtered result.
- Produce `func (m *model) beginInput(mode, value string) tea.Cmd` and `func (m *model) updateInput(msg tea.Msg) tea.Cmd`, using Bubbles `textinput` for Open and existing single-input modes. Preserve bounded directory completion and manifest-only project selection.
- Add documented `Options.ProjectExplicit bool`, set by visiting parsed `--project` in `terminalWorkspace`. Add documented `var ErrProjectNotFound = errors.New("no generated project found")` in `forms.go`, returned/wrapped only for absent manifests. Use `errors.Is` to suppress only implicit-not-found onboarding; preserve invalid-path, malformed, unreadable, and explicit-project errors.
- Retain the session/task owner. Track only the originating section/current selection; do not add unbounded navigation history.

- [ ] **Step 1: Write `TestWelcomeOnlyOffersCreateOpenHelp`, `TestProjectMenuCoversExistingOperations`, `TestStartupProjectErrors`, `TestMenuDescriptionFollowsFilteredSelection`, `TestInputKeysStayWithActiveScreen`, and `TestContextualCancelAndBack`.** Assert ordinary missing-manifest startup has no error banner and cannot launch Serve; explicit/malformed/unreadable project paths show an Open error with retry. Enumerate `operations()` and assert all are reachable through the spec's menus. Filter/move selection and assert info describes the selected result; no-match/screen changes clear it. Test Back/Cancel and typed `qno?`/Ctrl+P/Unicode without opening menus/quitting; Tab completes Open paths only. Assert zero execution during navigation/discovery. Extend launcher tests for explicit-project propagation; retain `TestPlainEntryPoints`, `TestNeedsWizard`, and `TestExplicitCreationNeverPrompts`.
- [ ] **Step 2: Run `go test ./internal/tui ./internal/cli -run 'TestWelcome|TestProjectMenu|TestStartupProject|TestMenuDescription|TestInputKeys|TestContextualCancel|TestPlainEntryPoints|TestNeedsWizard|TestExplicitCreationNeverPrompts' -count=1`.** New onboarding/navigation tests must fail before implementation.
- [ ] **Step 3: Implement these interfaces and the welcome/project/category menus.** Disable list-owned title/help/status/inline descriptions so only shared chrome explains the selection. Put Serve/Worker under Run, commands/schedules under Commands, and scaffolding under Generate; Change project offers Open/Create. Route editors/confirmations/steps before menu shortcuts. Apply the spec's screen-specific Ctrl+C behavior and retain origin/drafts on Esc. Help/palette replace the active screen. Remove old sidebar focus and left/right section navigation after migrating all references. Update the existing PTY test's `qy` exit sequence to the new explicit context-appropriate quit behavior now, rather than leaving that required test broken until Task 6.
- [ ] **Step 4: Run `make fmt`, Step 2 tests, `go test ./internal/tui ./internal/cli -count=1`, and `git diff --check`.** Expect unchanged ordinary/redirected behavior, reachable TUI operations, and no editor key activating unrelated screens.
- [ ] **Step 5: Commit these files with `feat(tui): simplify project onboarding and action navigation` after applicable checks pass.**

### Task 4: Readable review, accurate progress, and explicit completion actions

**Files:** Modify `internal/tui/tui.go`, `internal/tui/view.go`, `internal/tui/wizard.go`, `internal/tui/footer.go`, `internal/tui/tui_test.go`; create `internal/tui/review_test.go`. Preserve the `internal/tui/tasks.go` manager contract.

**Interfaces:**
- Produce `func (f *form) reviewView(project string) string` with labeled effective settings and separate command details. The invocation remains authoritative exact argv.
- Change admission to `func (m *model) launch(args []string) (int, error)`, using the existing manager's start result. Clear the form/leave review only after successful admission. Revalidate current fields/project/destination at the final execution boundary; do not trust frozen argv after edits.
- Produce `func (m *model) openCreatedProject() tea.Cmd`, enabled only for the selected successfully completed creation task. Resolve its reviewed destination and reuse manifest validation plus stop/join-before-switch.
- Use existing snapshots/states/heartbeat; no new completion goroutine is needed.

- [ ] **Step 1: Write `TestReviewShowsEffectiveSettings`, `TestReviewAdmissionFailurePreservesForm`, `TestExecutionRechecksDestination`, `TestCreationCompletionRequiresSuccess`, and `TestTaskOutputActionsMatchState`.** Assert readable review contains advanced defaults without requiring raw flags; command details retain literal argv. Occupy all eight slots with channel-controlled executors, assert `errors.Is(err, ErrTaskLimit)`, and keep review/draft. Create the destination after review and assert no generator call or overwritten file. Exercise starting/building/running/failed/canceled/completed and assert Open appears only after successful generation. Assert no automatic switch/server start, preserved files/logs after failure/cancel, and no destructive retry over a destination. Check Ctrl+C Stop, Esc leaving work active, restart/project isolation, destructive confirmation, quit cancellation, and task drain before switching. Use channels, not sleeps.
- [ ] **Step 2: Run `go test ./internal/tui -run 'TestReview|TestExecutionRechecks|TestCreationCompletion|TestTaskOutput|TestTaskOwnership|TestSwitchStops|TestRestartCannotCross|TestReviewedInvocation|TestDestructiveAction' -count=1`.** New admission/completion tests must fail before implementation.
- [ ] **Step 3: Implement review/detail/output and state-specific action/completion menus.** Review writes nothing; final Enter starts once; destructive actions keep a separate explicit confirmation. Distinguish admission/building/running from completion. Admission/validation failure retains the draft. Canceling confirmation restores its predecessor. Successful generation offers explicit Open; active old-project tasks still require stop confirmation. Failed/canceled generation keeps files/output and recovery text without automatic rerun/deletion. Keep the existing launcher grace/forced-termination policy and manager cleanup.
- [ ] **Step 4: Run `make fmt`, Step 2 tests, `go test -race -count=1 -timeout=5m ./internal/tui ./internal/cli`, and `git diff --check`.** Expect all old/new task bounds, log sanitization, project isolation, and ownership tests to pass without races.
- [ ] **Step 5: Commit these files with `feat(tui): clarify execution review and project creation results` after applicable checks pass.**

### Task 5: Focused Inspect and contextual secondary actions

**Files:** Modify `internal/tui/inspect.go`, `internal/tui/tui.go`, `internal/tui/navigation.go`, `internal/tui/view.go`, `internal/tui/footer.go`, `internal/tui/tui_test.go`; create `internal/tui/inspect_view_test.go`. Retain `internal/tui/inspectclient/*` behavior.

**Interfaces:**
- Produce `func (m *model) inspectActionItems() []list.Item` and `func (m *model) updateInspectActions(msg tea.Msg) tea.Cmd`, reusing Task 3's focused-menu contract.
- Produce `func (m *model) shouldRefreshInspect() bool`; refresh only on the active list/detail screen with existing paused/inflight/request-generation checks. Editing filters/connections or visiting Actions does not launch refreshes.
- Reuse standard inputs for search, category/source/status, endpoint, header environment name, and masked session headers. Keep existing client methods/request cancellation ownership.

- [ ] **Step 1: Write `TestInspectUsesSingleContextualFooter`, `TestInspectActionDescriptions`, `TestInspectEditorsSuspendRefresh`, and `TestInspectSecretInputCancellation`.** Assert one footer on list/detail/filter/action screens; search/filter/pause/refresh/pagination/correlation/connection remain reachable through Actions with descriptions above the footer. With `httptest` request channels, assert editing does not start refresh, leaving cancels obsolete work, and stale responses cannot change a new filter/connection. Assert session headers are masked, absent from descriptions/review, and cleared on cancel. Retain authorization pauses, one in-flight request, last-good snapshots, related history, and hostile-control tests.
- [ ] **Step 2: Run `go test ./internal/tui ./internal/tui/inspectclient -run 'TestInspect|TestSessionHeaders' -count=1`.** Expect new presentation/editor tests to fail before implementation; preserve existing transport expectations.
- [ ] **Step 3: Implement isolated Inspect list/detail/actions/editors.** Show only primary open/back/actions or scroll/back/actions hints; expose other operations in Actions. Put notes in selected-option information and actual failures in the relevant body. Keep stage/error/message/activity data and existing input/request bounds. Navigation cannot boot applications or start workers.
- [ ] **Step 4: Run `make fmt`, Step 2 tests, `go test -race -count=1 -timeout=5m ./internal/tui/...`, and `git diff --check`.** Expect read-only requests, cancellation, redaction, and isolated screens to pass without races.
- [ ] **Step 5: Commit these files with `refactor(tui): focus inspect navigation and contextual actions` after applicable checks pass.**

### Task 6: Real terminal workflow, documentation, and final verification

**Files:** Modify `internal/cli/terminal_linux_test.go`, `.github/workflows/go-test.yml`, `README.md`; create `internal/cli/terminal_runtime_linux_test.go`; finish affected GoDoc/test updates. Do not change templates/catalogs to manufacture passing results.

**Interfaces:**
- Reuse Linux `/dev/ptmx`/`unix` setup and terminal restoration checks. Test fixture helpers own/close streams, readers, program goroutines, and contexts explicitly.
- Produce `TestTerminalCreateRuntimePTY`, gated by `HYPERCUBE_TEST_PUBLISHED=1`, using actual published dependencies without replacements. It complements the existing local-framework matrix.

- [ ] **Step 1: Add `TestTerminalFocusedNavigationPTY` and `TestTerminalCreateRuntimePTY`.** The focused test enters Create, edits directory/module, highlights database choices and their descriptions, goes Back, resizes, cancels, exits, and verifies terminal flags restore. The published test creates SQLite / memory-cache / SQL-queue / no-storage with Outbox and Inspect disabled, waits for successful generation, explicitly Opens, runs migrate up then routes, starts the default worker, requests Stop, waits for its confirmed cancellation/completion, and exits. Assert generated manifest/settings and successful route/migration exits; navigation alone cannot execute them. Wait on output/state events and bounded contexts, not sleeps; retain bounded raw transcripts on failure. Preserve the fast PTY test's 15-second budget; give dependency-resolving runtime its own nine-minute context inside a ten-minute suite.
- [ ] **Step 2: Run `go test ./internal/cli -run 'TestTerminalWorkspacePTY|TestTerminalFocusedNavigationPTY' -count=1 -timeout=1m`.** Expect navigation/restoration to pass. On non-Linux hosts record the platform limitation and run Linux CI; compilation does not provide PTY coverage.
- [ ] **Step 3: Update README/GoDoc with actual screens, selected-option information placement, Back/Cancel/Quit/Stop, Advanced options, completion/recovery, and scripting/ownership behavior.** Add a separate Linux CI step for the published PTY workflow; keep all existing unit/race/Windows/generated/published suites and pins. Recheck the spec's ecosystem disposition against the final implementation; extend the work if a runtime contract changes instead of assuming companion repositories are unaffected.
- [ ] **Step 4: Run final checks from the CLI module root after relevant edits and inspect exit statuses/logs.** Use writable temporary caches when needed without weakening checksum or service checks.

```sh
make fmt
go mod tidy
make test
make lint
go test -race -count=1 -timeout=5m ./...
git diff --check
```

Verify the intended local checkout combination separately:

```sh
HYPERCUBE_FRAMEWORK_DIR=/home/nidal/mynidal/proj/go/go-hypercube/go-hypercube go test -race -count=1 -timeout=10m -v ./internal/starter -run 'TestGeneratedProjects|TestGeneratedOutbox|TestGeneratedInspect'
```

Verify the dependencies consumers resolve, with `HYPERCUBE_FRAMEWORK_DIR` and `HYPERCUBE_STORAGE_LOCAL_DIR` unset for these commands:

```sh
HYPERCUBE_TEST_PUBLISHED=1 go test -race -count=1 -timeout=10m -v ./internal/starter -run 'TestGeneratedProjects|TestGeneratedOutbox|TestGeneratedInspect'
HYPERCUBE_TEST_PUBLISHED=1 go test -race -count=1 -timeout=10m -v ./internal/cli -run '^TestTerminalCreateRuntimePTY$'
```

Expected: selected adapter projects compile; memory/SQLite generated runtime, Outbox and Inspect workflows pass; real TUI generation/runtime/cancellation passes; no required check fails. Generated PostgreSQL/MySQL Inspect subtests need `INSPECT_POSTGRES_DSN`/`INSPECT_MYSQL_DSN` and ready disposable test databases. Discover actual services before choosing DSNs; these suites explicitly create test infrastructure, so never select an application database. Run relevant live suites when available and report missing settings/skips. SQLite needs CGO and a C compiler. The CI framework pin stays `v0.3.0`; local replacements alone do not establish published readiness.

- [ ] **Step 5: Capture/review 60x18, 80x24, 120x36 terminal views with normal/light/dark backgrounds and `NO_COLOR`.** Extend existing `HYPERCUBE_TUI_SNAPSHOTS` support with a choice step containing one/two/zero info rows and review/task/Inspect screens. Visually inspect real terminal clearing, patchy background, selection, footer placement, description spacing, Back, and resize. Record the terminal/platform and any Windows/live-service coverage pending. `View().Content` bounds alone do not prove the screenshot issue is resolved. Prose-only edits after passing checks need diff review, not repeated expensive suites.
- [ ] **Step 6: Commit with `test(tui): verify focused terminal flows and document navigation` only after required checks pass.** Prepare the PR with final tested revisions, affected surfaces, commands/results/log paths, skips, pins, and release follow-up. Never commit/create a PR with an unresolved required check failure without explicit user authorization; never equate local checks with remote CI/publication.

## Plan review and execution handoff

Trace the approved design and subsequent selection-information requirement to these tasks, verify interface names/types match between tasks, and check each Review Focus item has its owning tests. No command-catalog expansion, framework migration, schema change, or documentation website belongs in this work.

Planning baseline: CLI `75e24a3da01060744d02501f64f6013eea45c79c`; framework `5973961b2626e42613012633c99223cbd2ffa165`. Execution must record the final tested combination. Huh's versioned requirements/APIs were inspected; it has not been installed or compatibility-tested during planning.

When the user asks to implement, obtain their plan review and execution-method choice per Superpowers Writing Plans. For this interdependent single-package redesign, native execution with a final independent review is proposed. This planning document does not authorize product-code changes.
