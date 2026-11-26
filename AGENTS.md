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
  (`apt list --upgradable`). The system screen lists packages and
  services in collapsible sections and runs guided upgrades and
  service restarts from the list. Every action opens a command window
  that shows the command and its output live.
- Phase 5 (done): live **Ports & firewall** screen — listening sockets
  from `ss` with their process owners (`ps`), the ufw state and rules,
  and Docker published ports. The screen splits the ports into Apps
  (programs, databases, containers) and System (the OS itself) tabs,
  shows the firewall state of every port, warns that Docker rules run
  before ufw rules, and runs per-port actions: kill the process, change
  the ufw rule, or stop the container.
- Next: the remaining live monitors (fail2ban, journalctl), then the
  security checklist (`internal/checks`) with guided fix execution.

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
| `internal/app`     | Wiring only: settings store → `sys.NewOSRunner()` for reads and `sys.NewActionRunner()` for changes, shared by `screens.NewRow(screens.Deps{Run, Act, EOL})` and `tui.New(settings, store, row, run)` → `tea.NewProgram`; `newEOLSource` builds the endoflife.date fetcher with its cache. |
| `internal/config`  | `Settings` + defaults + `Normalize` repair + atomic JSON store at `~/.config/minitower/config.json` (XDG aware; empty path disables storage).                                                                                                                   |
| `internal/pkg`     | Reusable helpers, one subpackage per domain. `textutil` holds the text width helpers (`Pad`, `RuneLen`) and `HumanBytes` for rates; `fileutil` writes files atomically; `cache` keeps fetched values in one JSON file with their fetch time. A helper subpackage imports nothing outside `internal/pkg`, so every layer may use it. |
| `internal/view`    | Neutral render model: `Style` (semantic), `Span`, `Line`, `Frame` + constructors. Imports nothing.                                                                                                                                                              |
| `internal/screens` | Screen state machines. Flat package, one file per screen. Contracts in `screen.go`: `Screen`, `Msg`, `Cmd`, `Input`, `Tick`, `Focus`. `action.go` holds the shared command window state (`actionRun`, `ActionView`, `ActionState`) that screens with actions embed. `select.go` turns a cursor row into a full-width selection bar (`selectedLine`/`selectedLines`). `tabbar.go` renders the pinned tab row of the Users and Ports screens. `row.go` builds the screen row.                        |
| `internal/sys`     | All system reads. `Runner` interface; `OSRunner` wraps `os/exec` with a 5s timeout (`NewOSRunner`) or a 10min timeout with stderr kept (`NewActionRunner`). `Streamer` interface + `OSRunner.Stream` report command output line by line; `sys.StartAction` runs an action in a goroutine and streams `ActionEvent`s over a channel. Pure builders `UpgradeCommand`/`RestartCommand`/`UpdateListsCommand`/`UFWAllowCommand`/`UFWDenyCommand`/`KillCommand`/`DockerStopCommand` hold the action argv. `Fetcher` interface; `OSFetcher` wraps `net/http` with a 5s timeout. Collectors call commands through a `Runner` and web pages through a `Fetcher`; parsers are pure functions. `EOLSource` resolves support ends from endoflife.date through the `pkg/cache` file cache (a stale page answers when the fetch fails). `ListsUpdated` returns when apt last refreshed its indexes (success stamp first, index file times as the fallback). `ReadPorts` reads the listening sockets (`ss`), their owners (`ps`), the ufw rules, and the Docker published ports; `SystemPort` splits OS daemons from apps, and `MatchUFW` finds the first rule that governs a port. `Sampler` reads the status bar metrics (CPU, RAM, disk, uptime, load, sessions, net rates, procs). |
| `internal/tui`     | Root model, pane grid, status bar with live values (`sys.Sampler` on the 1s tick), settings modal, command window (`actionmodal.go`), focus sync (`screens.Focus` on every tab/page/layout move), key translation, `view.Frame` renderer, 1s clock, message routing.                                                                                           |

### Runtime data flow

- The root calls `Screen.Init()` the first time a screen becomes
  visible (`startVisible`); results come back as
  `screenMsg{screen index, msg}` and are routed to the owning screen.
- The root ticks every second and forwards `screens.Tick{At}` to
  started, visible screens. Each screen owns its refresh interval
  (see `Users.due`, 60s) — never create timers inside screens.
- The root owns the pane focus. Every tab/page/layout move re-syncs
  the visible screens with `screens.Focus{On}`; a screen paints its
  cursor row as a full-width bar (`view.StyleSelected`) only while
  focused. Users, SSH logins, and Ports keep no cursor mark without the
  focus; the System screen keeps its small `▸` mark because its
  cursor walks mixed status rows.
- The same tick starts one status bar read when the previous one
  returned (`metricsPending` guard). A failed read keeps the last good
  values, and the rates need a baseline, so they are unknown on the
  first read and the bar shows the item placeholders.
- Grid keys are consumed by the root: `tab`/`shift+tab` focus,
  `[`/`]` pages, `p` layout cycle, `s` settings, `q`/`ctrl+c` close the app.
  Everything else is translated by `translateInput` and delivered to the
  focused screen as neutral `screens.Input`.
- A screen with an action reports `ActionView()` (optional interface,
  like `Busy()`). The root checks the focused screen, draws the command
  window over the whole view, and gives the keys to that window: enter
  and esc become `InputSelect`/`InputBack` for the owning screen, the
  arrows and `j`/`k` scroll the output, and everything else waits. A pending window
  runs the command on enter; a running command ignores keys (`ctrl+c`
  still quits); a finished window stays until enter/esc closes it.

### Key bindings

| key                                     | action                             |
| --------------------------------------- | ---------------------------------- |
| `tab` / `shift+tab`                     | move the pane focus                |
| `[` / `]`                               | switch pages                       |
| `↑` `↓` `←` `→` / `h` `j` `k` `l`       | control the focused screen         |
| `enter` / `esc`                         | select / go back in the screen     |
| `r`                                     | refresh the focused screen         |
| `p`                                     | cycle the layout (1 → 2 → 4 panes) |
| `s`                                     | open settings (`esc`/`q` closes)   |
| `q` / `ctrl+c`                          | close the app                      |

On the **System & packages** screen every persistent line is a row:
`↑`/`↓` walk them, `→` opens a section, `←`/`esc` closes it, and
`enter` opens the command window of a section (all items) or of one
row inside it. Status rows (support end, reboot, lists age, "all up
to date") have no action: enter on them does nothing. The lists row
runs `apt update` through the window and warns when the package
indexes are older than 7 days. The cursor row of the focused pane
shows as a full-width bar; tab moves the bar, and an unfocused pane
shows no bar.

On the **Ports & firewall** screen `←`/`→` switch the Apps and System
tabs, `↑`/`↓` walk the rows, and `enter` opens the detail page of the
focused port. The detail page shows the address, the process and its
owner, the command line, and the matching ufw rule. `↑`/`↓` mark an
action there, `enter` opens its command window, and `esc` goes back
to the table. The actions are: open or block the port in ufw, remove
an existing allow or deny rule, kill the process (SIGTERM or SIGKILL),
and — for a Docker port — stop the container. A Docker port shows the
`docker △` cell and the detail hint that ufw does not govern it; the
screen never offers a ufw change that Docker would bypass. The cursor
row of the focused pane shows as a full-width bar.

The **command window** shows the exact command and its output as it
arrives. `enter` runs the pending command or closes a finished one,
`esc` (and `q`) closes a pending or finished one, and `↑`/`↓` scroll
the output. While the command runs the window ignores keys; `q` waits
until the command ends, while `ctrl+c` always closes the app. A failed
command shows its last printed line.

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
- Commands that change the system run through the injected action
  `sys.Streamer` (`Deps.Act`, built by `sys.NewActionRunner`): long
  timeout, stderr kept, noninteractive. The argv comes from a pure
  builder (`sys.UpgradeCommand`, `sys.RestartCommand`); the screen
  opens an `ActionView` window with it, and `sys.StartAction` streams
  the output line by line. A screen with an action embeds `actionRun`
  (`internal/screens/action.go`), reports `Busy() bool` and
  `ActionView() (ActionView, bool)`, shows a busy line while the
  command runs, ignores keys meanwhile, keeps the failure reason (last
  printed line), and reloads the data when the command ends. The root
  keeps the app open while a screen reports busy (`q` waits, `ctrl+c`
  still quits). The security checklist reuses the same window for its
  guided fixes.
- Screen views produce `view.Frame` lines of plain text. The tui
  renderer truncates lines to the pane width and caps the line count.
  Keep rows short; never emit ANSI from screens. Tables are the
  exception: build them with `renderTable` — content-sized columns, a
  two-cell gap, and word wrap inside columns when the pane is narrow.
  Long tables scroll: `layoutTable` with `scrollTable` keeps the cursor
  row visible; the screen owns the row offset, and View is the only
  place that adjusts it (only View knows the pane height). A screen
  that stacks several lists (System & packages) may scroll the whole
  frame instead: it keeps a `scroll` line offset, and View moves the
  window only when the cursor row leaves it.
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
  The only real-exec tests are the small `OSRunner` smokes with `echo`
  and `printf`.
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
- Guided fixes embed `actionRun` exactly like the System & packages
  screen: the command runs through the action `sys.Streamer`, and the
  command window shows the command and its output live.
- The checklist screen sorts open issues: critical first, then
  warnings, then solved issues (dim) at the bottom.
