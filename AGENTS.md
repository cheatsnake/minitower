# AGENTS.md

Rules and working knowledge for agents contributing to **minitower**, a Go TUI
that helps users secure simple Linux VPS servers (Debian 12+, Ubuntu 22.04+).

## Project status

- Live screens: Users, SSH logins, System & packages, Ports & firewall,
  Fail2ban, Journal.
- Live status bar: CPU, RAM, disk, uptime, load, sessions, net rates, procs.
- Every system change runs in the command window.
- Next: the security checklist (`internal/checks`) with guided fixes.

## Commands

Use Makefile targets, never ad-hoc `go` commands:

    make run      # run from source
    make build    # compile to bin/minitower
    make test     # unit tests
    make lint     # go vet + gofmt check
    make fmt      # format all sources
    make tidy     # go mod tidy
    make clean    # remove bin/

After every task run `make fmt lint test build`.

## Architecture

Dependencies point one way only:

    tui  ->  screens  ->  { view, sys, checks, pkg }

- `internal/tui` is the only package that imports Bubble Tea or Lip Gloss.
  It is a pure adapter: keys in, neutral events and `view.Frame`s out.
- `internal/screens`, `internal/view`, `internal/sys`, `internal/pkg`, and
  `internal/checks` are plain Go: no TUI imports, terminal output, or ANSI.
  They must stay testable without a terminal. Screens never import tui.
- The status bar is the one non-screen collector: the tui root owns
  `sys.Sampler` behind the injected `sys.Runner` and reads once per tick.

### Packages

- `cmd/minitower` — entry point; calls `app.Run()`.
- `internal/app` — wiring only: settings store, `sys.NewOSRunner()` (reads),
  `sys.NewActionRunner()` (changes), `screens.NewRow(Deps{Run, Act, EOL})`,
  `tui.New(...)`, `tea.NewProgram`; `newEOLSource` builds the endoflife.date
  fetcher with its cache.
- `internal/config` — `Settings`, defaults, `Normalize`; atomic JSON at
  `~/.config/minitower/config.json` (XDG-aware; empty path disables storage).
- `internal/pkg` — domain helpers. `textutil`: `Pad`, `RuneLen`, `HumanBytes`;
  `fileutil`: atomic writes; `cache`: JSON values + fetch time. Imports nothing
  outside `internal/pkg`.
- `internal/view` — neutral render model (`Style`, `Span`, `Line`, `Frame`);
  imports nothing.
- `internal/screens` — screen state machines, one file per screen. `screen.go`:
  `Screen`, `Msg`, `Cmd`, `Input`, `Tick`, `Focus`. `action.go`: shared
  command-window state (`actionRun`, `ActionView`, `ActionState`). `select.go`:
  selection bar. `tabbar.go`: pinned tabs. `row.go`: `NewRow`.
- `internal/sys` — all system reads. `Runner`/`OSRunner` (5s;
  `NewActionRunner` 10min, keeps stderr); `Streamer`/`Stream`/`StartAction`
  stream action output; pure argv builders (`UpgradeCommand`, `RestartCommand`,
  `UpdateListsCommand`, `UFWAllowCommand`, `UFWDenyCommand`, `KillCommand`,
  `DockerStopCommand`, `Fail2banBanCommand`, `Fail2banUnbanCommand`);
  `Fetcher`/`OSFetcher` (5s); collectors plus pure
  parsers. `EOLSource` caches endoflife.date (stale page on fetch failure);
  `ListsUpdated` (apt stamp, then index times); `ReadPorts` (`ss`, `ps`, ufw,
  Docker), `SystemPort`, `MatchUFW`; `ReadJournal`/`ReadJournalContext`
  (error list, PID 1 access probe); `Sampler`.
- `internal/tui` — root model, pane grid, status bar, settings modal, command
  window (`actionmodal.go`), focus sync, key translation, `view.Frame`
  renderer, 1s clock, message routing.

### Runtime data flow

- `Screen.Init()` runs on first visibility (`startVisible`); results return as
  `screenMsg{screen index, msg}` and route to the owner.
- The 1s tick forwards `Tick{At}` to started visible screens. Screens own their
  interval (e.g. `Users.due` = 60s); never start timers in a screen.
- The root owns focus and re-syncs visible screens with `Focus{On}` on every
  tab/page/layout move. Only the focused screen paints a full-width cursor bar;
  System & packages keeps its small `▸` on mixed status rows.
- One status read per tick when the previous returned (`metricsPending`). A
  failed read keeps the last good values; rates need a baseline, so they are
  blank on the first read.
- Grid keys are consumed by the root; the rest go through `translateInput` as
  neutral `screens.Input`.
- A screen with an action returns `ActionView()`. The root overlays the command
  window and gives it the keys: enter/esc become `InputSelect`/`InputBack`;
  arrows and `j`/`k` scroll.

### Key bindings

| key                               | action                             |
| --------------------------------- | ---------------------------------- |
| `tab` / `shift+tab`               | move the pane focus                |
| `[` / `]`                         | switch pages                       |
| `↑` `↓` `←` `→` / `h` `j` `k` `l` | control the focused screen         |
| `enter` / `esc`                   | select / go back in the screen     |
| `r`                               | refresh the focused screen         |
| `p`                               | cycle the layout (1 → 2 → 4 panes) |
| `s`                               | open settings (`esc`/`q` closes)   |
| `q` / `ctrl+c`                    | close the app                      |

**System & packages.** Every persistent line is a row: arrows walk, right opens
a section, left/esc closes, enter runs a section (all items) or one row. Status
rows do nothing. The lists row runs `apt update` and warns when indexes are
older than 7 days.

**Ports & firewall.** Left/right switch Apps/System tabs, arrows walk, enter
opens the detail page (address, process and owner, command line, matching ufw
rule). There, arrows mark an action, enter runs it, esc goes back. Actions:
allow/block/remove a ufw rule, kill (SIGTERM/SIGKILL), or stop a Docker
container. Docker ports show `docker △` and never offer ufw changes that
Docker would bypass.

**Fail2ban.** The status line shows the service state and the totals; arrows
walk the jails, enter opens a jail. The detail page shows the watched logs, the
failed and banned counters, and the banned hosts: enter on a host unbans it.
The actions ban a typed host (backspace deletes, enter confirms, esc cancels)
or unban every host of the jail with one command.

**Journal.** Arrows walk the error messages, enter opens one with the last
lines of its unit, esc goes back. The screen warns when the account cannot
read the system journal, so an empty list is never mistaken for a healthy one.

**Command window.** Shows the exact command and live output. Enter runs or
closes; esc/q closes; arrows scroll. While running, keys are ignored (`q`
waits, `ctrl+c` still quits). A failure shows the last printed line.

## Code style

- Modular, testable, dependency-injected; plain functions when stateless,
  structs with methods when state is needed.
- Test public contracts, not internals.
- One entry point with a clear init/start sequence.
- Use current stable dependencies.
- Keep Makefile targets current and verify with `make fmt lint test build`.

## Project conventions

- Helpers live in `internal/pkg`, one subpackage per domain, importing nothing
  outside it. Move domain-neutral helpers there.
- Screens are pointer models: `Update(msg) (Screen, Cmd)` mutates and returns
  the same pointer. No goroutines; effects are `Cmd func() Msg`, run and routed
  by the root.
- Reads go through injected `sys.Runner` (local) or `sys.Fetcher` (web); never
  `os/exec` or `net/http` in screens or collectors. Parsers are pure and
  tested; broken input lines are skipped, never fatal.
- System changes use `sys.Streamer` (`Deps.Act` from `NewActionRunner`): long
  timeout, stderr kept, noninteractive. Argv comes from pure builders. A screen
  with an action embeds `actionRun`, reports `Busy()` and `ActionView()`, shows
  a busy line, ignores keys, keeps the failure's last line, and reloads when
  done. The root keeps the app open while busy (`q` waits, `ctrl+c` quits). The
  checklist reuses this window.
- Views emit plain `view.Frame` text; no ANSI, short rows. Tables use
  `renderTable` (content-sized columns, two-cell gap, wrap). Long tables scroll
  with `layoutTable`/`scrollTable`: the screen owns the offset, but only `View`
  adjusts it. Stacked lists (System & packages) may scroll the whole frame.
- Every screen renders loading (faint), error (critical + "Press r to try
  again."), empty, and data states.
- User-facing text and comments use simple English (ASD-STE100 spirit).
- Colors exist only in `internal/tui/theme.go`; screens choose semantic
  `view.Style` values.
- Settings save atomically on every change. Missing/broken files fall back to
  defaults; `Normalize` repairs unknown layouts/items. Never block startup on
  settings I/O.
- Collector errors become rendered state, never panics.
- Keep screen order fixed: checklist, SSH logins, system & packages, ports,
  Users, fail2ban, journal.

## Testing rules

- No terminal needed: drive screens with synthetic `Input`/`Tick`/data and
  assert `Frame` text; parsers use fixture strings; the tui root uses fake
  screens and geometry assertions.
- Use `fakeRunner`/`errRunner`; real exec only in small `OSRunner` `echo`/
  `printf` smokes.
- Never touch the real `~/.config`: use `t.TempDir()` or an empty store path.
- TUI invariants: `View()` is exactly `width x height`; below 80x24 show
  "Terminal too small"; pane boxes fill `Rect`; grids tile without gaps for
  1/2/4 layouts at odd sizes; status bar is one exact-width line; modal
  overlays without resizing.
- For e2e, drive `bin/minitower` through a pty (python `pty.fork`, answer
  OSC 11/cursor queries, send keys, expect a clean exit on `q`).

## How to add a screen

1. Collector + pure parser in `internal/sys/<thing>.go`; fixture tests for
   happy path, broken lines, empty output, command error.
2. Model in `internal/screens/<name>.go`: data, cursor, `err`, `loaded`,
   `refreshed`; `Init`; `Update` for loaded/`Tick`/`Input`; `View` for all
   states. Use `renderTable` for tables.
3. Add one line to `screens.NewRow`; keep the row order.
4. State-machine tests with a fake runner.
5. `make fmt lint test build`.

## How to add a security issue (checklist phase)

- Add a `checks.Def` in `internal/checks`: `ID`, `Title`, `Severity` (critical
  → red, warning → yellow), `Why` (simple English), `Steps` (description,
  command, needs root), `Detect(ctx, sys.Runner) (Finding, error)`.
- Register it in the explicit `checks.All`; no `init()` magic.
- Test `Detect` with a fake `Runner` and fixture output.
- Guided fixes use the same `actionRun`/`sys.Streamer` window as System &
  packages.
- Sort open issues critical first, then warnings, then solved (dim) at the
  bottom.
