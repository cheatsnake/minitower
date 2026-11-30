# AGENTS.md

Rules for agents contributing to **minitower**, a Go TUI that helps users
secure simple Linux VPS servers (Debian 12+, Ubuntu 22.04+).

## Overview

minitower shows the security state of a simple VPS in eight screens:
checklist, SSH logins, system & packages, ports & firewall, users, fail2ban,
journal, and services, plus a live status bar (CPU, RAM, disk, uptime, load,
sessions, net rates, procs). The checklist runs the checks of
`internal/checks`: firewall, journal persistence and its size cap, time sync,
automatic security updates, an admin user with sudo, SSH password logins, SSH
root logins, and fail2ban with an sshd jail. Every system change runs in the
shared command window with live output; secrets travel as hidden input and
never appear in a command line.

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
- `internal/app` — wiring only: settings store, runners, `screens.NewRow`,
  `tui.New`, `tea.NewProgram`.
- `internal/config` — `Settings`, defaults, `Normalize`; atomic JSON at
  `~/.config/minitower/config.json` (XDG-aware; empty path disables storage).
- `internal/pkg` — domain-neutral helpers, one subpackage per domain,
  importing nothing outside `internal/pkg` (`textutil`, `fileutil`, `cache`).
- `internal/view` — neutral render model (`Style`, `Span`, `Line`, `Frame`);
  imports nothing.
- `internal/checks` — the security issues of the checklist; one file per
  issue plus its fixture tests, registered in the explicit `All`.
- `internal/screens` — screen state machines, one file per screen, plus the
  shared selection bar, tab bar, and window models (action, guide, logs,
  form, menu).
- `internal/sys` — all system reads and changes: injected
  `Runner`/`Fetcher`/`Streamer`, pure argv builders, collectors plus pure
  parsers.
- `internal/tui` — root model, pane grid, status bar, modals, key
  translation, `view.Frame` renderer, 1s clock, message routing.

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
  timeout, stderr kept, noninteractive. Argv comes from pure builders. Secrets
  travel as hidden input through `sys.InputStreamer`, never through argv. A
  screen with an action embeds `actionRun`, reports `Busy()` and `ActionView()`,
  shows a busy line, ignores keys, keeps the failure's last line, and reloads
  when done. The root keeps the app open while busy (`q` waits, `ctrl+c`
  quits). The checklist reuses this window.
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
  Users, fail2ban, journal, services.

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

## How to add a security issue (checklist)

- Add a `checks.Def` in `internal/checks`: `ID`, `Title` (the action, e.g.
  "Turn the firewall on"), `Severity` (critical → red, warning → yellow),
  `Why` (simple English), `Steps` (description, command argv, needs root;
  an empty argv marks a manual step), `Detect(ctx, sys.Runner)
  (Finding, error)`. One file per issue.
- Register it in the explicit `checks.All`; no `init()` magic.
- Test `Detect` with a fake `Runner` and fixture output: solved, open,
  unread (command missing, needs root, broken output).
- Nothing else: the screen runs every `Def` in `All`, sorts open issues
  critical first, then warnings, then unread, then solved (dim) at the
  bottom, and keeps its cursor on the same issue across reloads.
- Guided fixes use the same `actionRun`/`sys.Streamer` window as System &
  packages. The guide window (`GuideView`) comes from the issue data.
