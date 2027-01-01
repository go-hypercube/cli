# Focused terminal interaction design

Status: the user approved the full-screen direction, one question per screen, one contextual footer, explicit driver choices, advanced settings behind a separate choice, and review before execution. The user subsequently requested information about the highlighted option directly above the footer. This document records that design and the implementation decisions proposed below; the user subsequently authorized implementation with “start”.

## Intent

Make the CLI understandable one action at a time. A person should immediately see what they are choosing, what happens next, how to go back, and only the information relevant to the current choice.

## Approaches

- **Focused full-screen TUI — selected by the user.** Each step replaces the preceding screen. This supports creation, command execution, task output, and Inspect with the same interaction model.
- **Inline shell prompts — considered.** Answers remain in scrollback, but ongoing task output and Inspect need a separate interaction model. The user selected full-screen instead.
- **Library choice — proposed implementation decision.** Keep Bubble Tea v2, Bubbles v2, and Lip Gloss v2. Add `charm.land/huh/v2 v2.0.3` for standard input/select controls. Integrate forms into the existing Bubble Tea program; never run a second terminal program inside it. Verify this version against the existing dependency combination before relying on it. A framework replacement adds migration work without addressing the navigation problem.

## Scope and constraints

- One active screen, one focused decision, and one bottom action bar.
- No sidebar, decorative cube, repeated workspace title, or global shortcut legend around a flow.
- Contextual information belongs immediately above the bottom bar and updates when the highlighted option changes, before Enter. It is absent when there is nothing useful to explain.
- Preserve the existing CLI arguments, driver catalog, generation defaults, validation, opt-in features, task ownership, and read-only Inspect contract. This is a TUI redesign, not a new command catalog or generator feature.
- Keep `hypercube tui`, bare interactive startup, incomplete `hypercube new`, complete scripted commands, redirected help, `NO_COLOR`, and `--no-motion` supported.
- Maintain the current minimum interactive size of 60 columns by 18 rows. Smaller sizes get a bounded resize screen that preserves state and allows cancellation/exit.
- Use the terminal's default background and foreground, adaptive muted text, and one restrained accent. Do not require special fonts, emoji, images, or true color.
- Keep existing task, history, log, input, path-completion, and HTTP request bounds. Do not introduce unowned goroutines, unbounded navigation history, automatic migrations, infrastructure provisioning, data deletion, or replacement keys.

## Screen composition

Use a small single-line breadcrumb/title, a spacious main content area, an optional information area, and the bottom bar. A wizard title includes its current step, without displaying unrelated destinations. Number only the currently applicable steps; advanced and conditional pages must not leave misleading totals.

```text
  Hypercube / Create project                          Step 1

  Where should we create your project?

  > myapp




  A new directory will be created; existing folders are kept.
------------------------------------------------------------
  Enter Continue   Esc Back   Ctrl+C Cancel
```

```text
  Hypercube / Create project                          Step 3

  Which database would you like to use?

    None
  > SQLite
    PostgreSQL
    MySQL


  SQLite stores data in a local file. Requires CGO and a C compiler.
------------------------------------------------------------
  Up/Down Choose   Enter Continue   Esc Back   Ctrl+C Cancel
```

The sketches show content placement, not a fixed terminal size. Wrap the information to at most two terminal rows. Measure those rows before sizing the main viewport. Keep the bottom bar on the final terminal row; truncate secondary hints before losing the primary action or Back. Do not leave a blank information band when there is no description. Clear/repaint through Bubble Tea's renderer so prior screens do not remain visible. Reproduce the screenshot's patchy appearance during terminal verification; the image alone does not establish its cause.

Selection descriptions are plain explanatory text, never more shortcut legends. For example: None explains that no database is configured; PostgreSQL explains that a running server is needed; a memory queue explains its process-local behavior; Open explains that choosing a directory only reads the project manifest. Warnings that are essential to execution, especially destructive effects, also belong in the review/confirmation body and must remain visible when the information area is shortened. Validation errors stay beside the current input.

## Navigation and keyboard rules

- Without a selected project, show Create project, Open project, and Help. A missing manifest during implicit discovery is ordinary onboarding, not an error banner. A malformed/unreadable manifest or invalid explicitly requested project remains a visible, actionable error on Open.
- With a selected project, show a compact menu of Run, Routes, Database, Commands, Generate, Outbox, Tasks, Inspect, Change project, and Help. Run contains Serve and Worker; Commands includes commands and schedules; Generate contains scaffolding. Change project offers Open and Create. Categories lead to their own single action list.
- All existing TUI operations remain reachable. Hide project-required operations until a project is open. Do not expand the operation catalog as part of this work.
- Enter opens the highlighted action or validates the current step and advances. An invalid value keeps focus on that step. Highlighting an option only previews its description; it does not accept the choice or launch anything.
- Esc returns one step and retains the draft. At a flow's first step, Esc returns to its originating menu. Esc from review returns to editing. Canceling a flow discards its reviewed argv.
- Ctrl+C cancels an unsubmitted form/input/review and returns to its originating menu. From menus, task lists, or Inspect it requests workspace exit; active tasks require an explicit stop-and-exit confirmation. On an active task's output screen it requests cancellation of that task. The footer names the current behavior: Cancel, Quit, or Stop. An external session-context cancellation always triggers existing owned cleanup.
- Ctrl+C/Esc on a confirmation decline it; Enter explicitly confirms it. Returning from a confirmation restores the preceding screen. Do not use repeated Ctrl+C as an undocumented forced quit.
- Text input owns printable keys, paste, cursor editing, and Unicode. Letters such as `q`, `n`, `o`, and `?` must remain literal input. Ctrl+P must not open an unrelated palette while a field is being edited. Keep the palette available from menus and document it in Help.
- Help, confirmations, filters, palette, and connection settings replace the screen. They do not add another frame, footer, or shortcut block to the previous screen.

Use shared key bindings to drive both accepted keyboard actions and the footer. Limit the normal footer to the current primary action, Back, cancellation/exit, and an essential navigation hint. Extra Inspect/task operations are available through a focused Actions menu instead of a long keyboard legend. Hide component-provided help when the app supplies the footer.

## Create project flow

1. Directory.
2. Go module path.
3. Database.
4. Cache.
5. Queue.
6. Storage.
7. Outbox: explicit yes/no.
8. Inspect: explicit yes/no.
9. Inspect storage, only when Inspect is enabled.
10. Advanced options: Use defaults or Customize. Customize reveals framework version and install timeout, one field at a time.
11. Review, then Create, then task output, then completion.

Every driver choice still requires explicit acceptance. Incomplete command-line arguments prefill the flow and begin at the first missing applicable required value; Back can reach the prefilled values. A highlighted library default is not an accepted value. Bind controls to a temporary draft and write into canonical argument fields only when Enter successfully completes the step.

Validate directory/module/typed values on their relevant step, and dependency combinations before advancing the affected selection. SQL adapters require a database; Outbox requires a database and queue; SQL Inspect storage requires a database. Keep final `form.invocation` validation immediately before review/execution, including destination-exists checks. Editing an upstream choice must not silently convert a downstream choice: re-ask any previously accepted dependent value that becomes invalid. Disabled Inspect suppresses its storage flag.

Review shows readable labels and effective values, the target directory, and a short explanation of filesystem/dependency work. Include effective advanced defaults. The exact CLI argv can be opened as a separate detail screen; do not make it the primary review content. Nothing writes files or runs a command before the final Create action.

Task admission is not completion. Show the existing build/run/stop/completed/failed/canceled states accurately. Only successful generation offers Open project. Opening uses manifest validation and the existing task-draining project-switch path; it does not start the generated application. Preserve generated files and bounded output on failure/cancellation, show recovery guidance, and never automatically delete the destination or re-run creation over it.

## Other flows

Command actions use the same one-field-per-step controls, readable review, final invocation validation, and destructive confirmation where applicable. Put runtime timeouts and JSON output configuration behind Advanced options; keep action-specific values in the main flow. Retain default values exactly.

Open uses a standard text input with existing bounded directory completion and manifest validation. Inspect URL/header settings use isolated standard inputs; session header values stay masked and are cleared on cancellation. Do not show credentials in descriptions, review, logs, or footer.

Tasks show a list, then dedicated output for the selected task. Esc leaves a running task owned by the workspace; Stop requests cancellation. Restart keeps the existing current-project and destructive-operation safeguards. Inspect keeps entry lists, details, filters, related activity/message timelines, connection settings, and actions in focused screens. Preserve request cancellation, one request in flight, stale-data handling, authorization failures, and read-only endpoints.

## Acceptance and verification

- No flow renders the old sidebar, large logo, global footer, or an unrelated screen underneath it.
- On a choice screen, moving the highlight updates the bottom information before acceptance; returning, filtering to no results, or changing screens never leaves stale information.
- One footer occupies the final row, with at most two contextual information rows immediately above its separator. There is no information row when the description is empty.
- Back/edit/resize retain the draft and focused choice; cancellation does not execute it. A completed task does not silently switch projects or start a server.
- Footer hints match accepted keys in every screen state, including confirmations, stopped tasks, Inspect filters, and narrow terminals.
- Test 48x14 recovery, 60x18, 80x24, 120x36, and 200x60 with normal color and `NO_COLOR`, plus long paths, pasted Unicode, empty choices, changing dependencies, and secret-bearing input.
- Run model tests, real PTY entry/navigation/exit and terminal restoration, one actual TUI-generated application workflow, and the existing generated adapter/runtime matrix. Record platform/service skips instead of treating them as passing coverage.
- Compare terminal sketches/snapshots after implementation, especially whether the selection information is useful and leaves enough breathing room at 80x24. Confirm the final appearance in a real terminal; `View().Content` bounds alone do not prove correct screen clearing.

## Ecosystem review and handoff

The located CLI checkout is `/home/nidal/mynidal/proj/go/go-hypercube/cli`, inspected at `75e24a3da01060744d02501f64f6013eea45c79c`. The located framework checkout is `/home/nidal/mynidal/proj/go/go-hypercube/go-hypercube`, inspected at `5973961b2626e42613012633c99223cbd2ffa165`.

- **Change:** CLI interaction, CLI GoDoc/README, CLI TUI dependencies/checksums, focused regression tests, and the existing PTY test's obsolete banner/quit expectations.
- **Check and retain:** CLI entrypoint rules, argv generation/allowlists, starter generation/defaults/driver pins, generated bootstrap/configuration, task/process ownership, secret handling, and Inspect client contracts.
- **Framework checked; no planned edits:** `console/README.md`, the root lifecycle documentation, and `inspect/README.md` confirm that command Boot behavior and Inspect access are existing runtime contracts. The redesign calls the same executor and read-only endpoints.
- **Other surfaces:** no planned changes to plugins/drivers, HTTP/OpenAPI, persistence/schema, telemetry/logging APIs, CI framework pins, or release catalogs, because their runtime behavior and dependency selections are preserved. Existing generated-project suites exercise the selected adapter dependencies. Revisit this disposition if implementation changes any runtime contract.
- **Documentation:** update repository README and GoDoc; the separate documentation website remains deferred.
- **Release:** verify local intended checkout combination and published/pinned dependencies separately. No coordinated framework/adapter release is anticipated; publish a CLI release only after required checks pass. Record final tested revisions and any missing live-service or Windows terminal coverage.

## Upstream references

- [Bubble Tea](https://github.com/charmbracelet/bubbletea): the existing full-screen application framework.
- [Bubbles](https://github.com/charmbracelet/bubbles): standard lists, key bindings, help, input, and viewports.
- [Huh](https://github.com/charmbracelet/huh): standard forms that integrate into Bubble Tea.
- [Huh v2.0.3 module requirements](https://github.com/charmbracelet/huh/blob/v2.0.3/go.mod): versioned dependency baseline, to test against the CLI's newer existing v2 dependencies.
