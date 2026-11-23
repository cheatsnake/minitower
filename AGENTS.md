# AGENTS.md

Rules and working knowledge for agents contributing to **minitower**.

minitower is a CLI (TUI) application written in Go that helps users secure
simple Linux VPS servers (Debian 12+, Ubuntu 22.04+).

## Project status

- Phase 1 (done): interface skeleton — 3 layouts, paging, status bar,
  settings modal with JSON persistence, placeholder screens.
- Phase 2 (done): screen logic moved out of the TUI library; live
  **Users** screen reads real data via `getent`.
- Phase 3 (done): live status-bar values — `sys.Sampler` reads CPU,
  RAM, disk, uptime, load, sessions, net rates, and process count; the
  clock comes from the interface tick.
- Phase 4 (done): live **SSH logins** and **System & packages**
  screens — SSH server state and newest logins from the journal;
  distro identity and support end (endoflife.date API behind the
  `pkg/cache` file cache), restart state (`needrestart -b` with a
  flag-file/kernel fallback), and pending upgrades
  (`apt list --upgradable`).
- Next: the remaining live monitors (ports, fail2ban, journalctl),
  then the security checklist (`internal/checks`) with guided fix execution.

## Commands

All project management goes through Makefile targets. Do not use ad-hoc
`go` commands for anything that has a target.

    make run      # run from source
    make build    # compile to bin/minitower
    make test     # unit tests
    make lint     # go vet + gofmt check
    make fmt      # format all sources
    make tidy     # go mod tidy
    make clean    # remove bin/

After every task, run:

    make fmt lint test build

## Architecture — the rule that matters most

Dependencies point one way only:

    tui  ->  screens  ->  { view, sys, checks, pkg }

- `internal/tui` is the **only** package that may import Bubble Tea or
  Lip Gloss. It is a pure adapter: it translates key presses into
  neutral events, runs screen commands, and paints neutral frames.
- `internal/screens`, `internal/view`, `internal/sys`, the helper
  subpackages under `internal/pkg` (and the future `internal/checks`)
  are plain Go: no TUI library imports, no terminal output, no ANSI
  codes. They must stay testable without a terminal.
- `internal/screens` never imports `internal/tui`. Screens decide, the
  adapter renders.
- The status bar is the one non-screen collector: the tui root owns a
  `sys.Sampler` behind the same injected `sys.Runner` and starts one
  read per tick. The dependency direction stays one-way.

### Packages

| Package            | Role                                                                                                                                                                                                                                                            |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `cmd/minitower`    | Entry point. Calls `app.Run()`, exit code on error.                                                                                                                                                                                                             |
| `internal/app`     | Wiring only: settings store → one `sys.NewOSRunner()` shared by `screens.NewRow(screens.Deps{Run, EOL})` and `tui.New(settings, store, row, run)` → `tea.NewProgram`; `newEOLSource` builds the endoflife.date fetcher with its cache.                                        |
| `internal/config`  | `Settings` + defaults + `Normalize` repair + atomic JSON store at `~/.config/minitower/config.json` (XDG aware; empty path disables storage).                                                                                                                   |
| `internal/pkg`     | Reusable helpers, one subpackage per domain. `textutil` holds the text width helpers (`Pad`, `RuneLen`) and `HumanBytes` for rates; `fileutil` writes files atomically; `cache` keeps fetched values in one JSON file with their fetch time. A helper subpackage imports nothing outside `internal/pkg`, so every layer may use it. |
| `internal/view`    | Neutral render model: `Style` (semantic), `Span`, `Line`, `Frame` + constructors. Imports nothing.                                                                                                                                                              |
| `internal/screens` | Screen state machines. Flat package, one file per screen. Contracts in `screen.go`: `Screen`, `Msg`, `Cmd`, `Input`, `Tick`. `row.go` builds the screen row.                                                                                                    |
| `internal/sys`     | All system reads. `Runner` interface; `OSRunner` wraps `os/exec` with a 5s timeout. `Fetcher` interface; `OSFetcher` wraps `net/http` with a 5s timeout. Collectors call commands through a `Runner` and web pages through a `Fetcher`; parsers are pure functions. `EOLSource` resolves support ends from endoflife.date through the `pkg/cache` file cache (a stale page answers when the fetch fails). `Sampler` reads the status bar metrics (CPU, RAM, disk, uptime, load, sessions, net rates, procs). |
| `internal/tui`     | Root model, pane grid, status bar with live values (`sys.Sampler` on the 1s tick), settings modal, key translation, `view.Frame` renderer, 1s clock, message routing.                                                                                           |

### Runtime data flow

- The root calls `Screen.Init()` the first time a screen becomes
  visible (`startVisible`); results come back as
  `screenMsg{screen index, msg}` and are routed to the owning screen.
- The root ticks every second and forwards `screens.Tick{At}` to
  started, visible screens. Each screen owns its refresh interval
  (see `Users.due`, 60s) — never create timers inside screens.
- The same tick starts one status bar read when the previous one
  returned (`metricsPending` guard). A failed read keeps the last good
  values, and the rates need a baseline, so they are unknown on the
  first read and the bar shows the item placeholders.
- Grid keys are consumed by the root: `tab`/`shift+tab` focus,
  `[`/`]` pages, `l` layout cycle, `s` settings, `q`/`ctrl+c` close the app.
  Everything else is translated by `translateInput` and delivered to the
  focused screen as neutral `screens.Input`.

### Key bindings

| key                               | action                             |
| --------------------------------- | ---------------------------------- |
| `tab` / `shift+tab`               | move the pane focus                |
| `[` / `]`                         | switch pages                       |
| `↑` `↓` `←` `→` / `enter` / `esc` | control the focused screen         |
| `r`                               | refresh the focused screen         |
| `l`                               | cycle the layout (1 → 2 → 4 panes) |
| `s`                               | open settings (`esc`/`q` closes)   |
| `q` / `ctrl+c`                    | close the app                      |

## Code Style

- Keep the code modular, testable, and consistent with the conventions of the chosen programming language.
- Use simple functions for stateless functionality.
- Use classes or structs with attributes and methods when state is required.
- Test the exported public contract of each module rather than its internal implementation details, which may change frequently.
- Use Dependency Injection to decouple modules and support reuse and independent testing.
- Maintain a single application entry point that initializes, starts, and coordinates modules in a clear sequence.
- Use current documentation and the latest stable, compatible versions of dependencies and libraries.
- After each task, run the relevant tests and build the project to verify that nothing is broken.
- Run available linters and formatters as well.
- Define main project management commands as Makefile targets (test, build, run, etc). Use these targets instead of ad-hoc commands.

## Project conventions

- Reusable helpers live under `internal/pkg`, one subpackage per
  domain (`textutil`, `fileutil`, `cache`). A helper subpackage
  imports nothing outside `internal/pkg`, so every layer may use it.
  Do not leave a domain-neutral helper inside a feature package —
  move it there.
- Screens are pointer-based models: `Update(msg) (Screen, Cmd)` mutates
  in place and returns the same pointer. No goroutines inside screens —
  effects are `Cmd func() Msg`, executed and routed by the root.
- Every local command read goes through an injected `sys.Runner`,
  every web read through an injected `sys.Fetcher`. Never call
  `os/exec` or `net/http` from screens or collectors. Parsers
  (`ParsePasswd`, ...) are pure functions tested against fixture
  strings; broken input lines are skipped, never fatal.
- Screen views produce `view.Frame` lines of plain text. The tui
  renderer truncates lines to the pane width and caps the line count.
  Keep rows short; never emit ANSI from screens. Tables are the
  exception: build them with `renderTable` — content-sized columns, a
  two-cell gap, and word wrap inside columns when the pane is narrow.
  Long tables scroll: `layoutTable` with `scrollTable` keeps the cursor
  row visible; the screen owns the row offset, and View is the only
  place that adjusts it (only View knows the pane height).
- Every screen renders explicit states: loading (faint), error
  (critical + "Press r to try again."), empty, and data.
- User-facing text is simple English: short sentences, plain words, no
  idioms (ASD-STE100 spirit). The same applies to code
  comments.
- Colors live only in `internal/tui/theme.go`, mapped from semantic
  `view.Style` values. Screens choose styles (`StyleCritical`,
  `StyleFaint`, ...), never colors.
- Settings are saved on every change with an atomic write (temp file +
  rename). A missing or broken file falls back to defaults; `Normalize`
  repairs unknown layouts/items. Never block startup on settings I/O.
- Collector errors become screen state (rendered), never panics.
- Keep the screen row order fixed: checklist, SSH logins, system &
  packages, ports, Users, fail2ban, journalctl.

## Testing rules

- Unit tests need no terminal: drive screens with synthetic
  `Input`/`Tick`/data messages and assert plain `Frame` content; test
  parsers against fixture strings; test the tui root with fake screens
  and geometry assertions.
- Use fake runners (`fakeRunner`, `errRunner`) instead of real commands.
  The only real-exec test is the small `OSRunner` smoke with `echo`.
- Never write to the real `~/.config` in tests: use `t.TempDir()` or an
  empty store path.
- `internal/tui` invariants are guarded by tests and must stay true:
  `View()` fills exactly `width x height` cells; below 80x24 it shows
  the "Terminal too small" hint; pane boxes fill their `Rect` exactly;
  the grid tiles with no gaps for 1/2/4 layouts at any odd size; the
  status bar is one line of exact width; the modal overlays without
  resizing the view.
- For end-to-end confidence, drive `bin/minitower` through a pty
  (python `pty.fork` driver: answer the OSC 11 / cursor-position
  queries, then send keys and read frames; the app must exit cleanly on
  `q`).

## How to add a screen

1. Collector + pure parser in `internal/sys/<thing>.go`, with fixture
   tests (happy path, broken lines, empty output, command error).
2. Model in `internal/screens/<name>.go`: fields for data, cursor,
   `err`, `loaded`, `refreshed`; `Init` loads; `Update` handles the
   loaded message, `Tick` (interval via `due`), and `Input`; `View`
   builds the frame states. Tabular screens lay out through
   `renderTable`, never by hand.
3. One line in `screens.NewRow` — keep the row order above.
4. State-machine tests with a fake runner.
5. `make fmt lint test build`.

## How to add a security issue (checklist phase)

- A `checks.Def` in `internal/checks`: `ID`, `Title`, `Severity`
  (critical → red, warning → yellow), `Why` (simple English), `Steps`
  (each with description, command, and whether it needs root), and
  `Detect(ctx, sys.Runner) (Finding, error)`.
- Register it in the explicit `checks.All` slice — no `init()` magic.
- Test `Detect` with a fake `Runner` replaying fixture output.
- The checklist screen sorts open issues: critical first, then
  warnings, then solved issues (dim) at the bottom.
