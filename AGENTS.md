# AGENTS.md

Rules and working knowledge for agents contributing to **minitower**, a Go TUI
that helps users secure simple Linux VPS servers (Debian 12+, Ubuntu 22.04+).

## Project status

- Live screens: Checklist, SSH logins, System & packages, Ports &
  firewall, Users, Fail2ban, Journal, Services.
- Live status bar: CPU, RAM, disk, uptime, load, sessions, net rates, procs.
- Every system change runs in the command window.
- The Users screen manages the regular accounts: create a user with `n`,
  and delete one, change its password, add it to or remove it from the
  sudo group, or set its public SSH key from the account menu.
- The checklist runs the checks of `internal/checks`: the firewall,
  journal persistence and its size cap, time sync, automatic security
  updates, an admin user with sudo, SSH password logins, SSH root
  logins, and fail2ban with an sshd jail. Next: more issues on the same
  pattern.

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
  `sys.NewActionRunner()` (changes),
  `screens.NewRow(Deps{Run, Act, EOL, Lists})`, `tui.New(...)`,
  `tea.NewProgram`; `newEOLSource` builds the endoflife.date fetcher with its
  cache, `newListsCache` keeps the last package list update next to the
  settings.
- `internal/config` — `Settings`, defaults, `Normalize`; atomic JSON at
  `~/.config/minitower/config.json` (XDG-aware; empty path disables storage).
- `internal/pkg` — domain helpers. `textutil`: `Pad`, `RuneLen`, `HumanBytes`;
  `fileutil`: atomic writes; `cache`: JSON values + fetch time. Imports nothing
  outside `internal/pkg`.
- `internal/view` — neutral render model (`Style`, `Span`, `Line`, `Frame`);
  imports nothing.
- `internal/checks` — the security issues of the checklist. `Def`: `ID`,
  `Title`, `Severity` (critical/warning), `Why`, `Steps` (description,
  argv, needs root), `Detect(ctx, sys.Runner) (Finding, error)`; the
  explicit `All` registry; one file per issue plus its fixture tests.
- `internal/screens` — screen state machines, one file per screen. `screen.go`:
  `Screen`, `Msg`, `Cmd`, `Input`, `Tick`, `Focus`. `action.go`: shared
  command-window state (`actionRun`, `ActionView`, `ActionState`).
  `checklist.go`: the checklist screen and its guide-window model
  (`GuideView`, `GuideStep`). `logs.go`: shared logs-window state
  (`LogsView`, `logsRun`). `form.go`/`menu.go`: shared form and menu window
  models (`FormView`, `MenuView`); `users.go`: the users screen, its create
  form, and its account menu. `select.go`:
  selection bar. `tabbar.go`: pinned tabs. `row.go`: `NewRow`.
- `internal/sys` — all system reads. `Runner`/`OSRunner` (5s;
  `NewActionRunner` 10min, keeps stderr; `NewFollowRunner` no timeout for
  live streams); `Streamer`/`Stream`/`StartAction`
  stream action output, and `InputStreamer`/`StreamInput` feed hidden input
  (passwords, keys) that never shows in the command window; pure argv builders
  (`UpgradeCommand`, `RestartCommand`,
  `StopCommand`, `UpdateListsCommand`, `UFWAllowCommand`, `UFWDenyCommand`,
  `KillCommand`, `DockerStopCommand`, `Fail2banBanCommand`,
  `Fail2banUnbanCommand`, `UnitLogsCommand`, `UnitLogsFollowCommand`,
  `AddUserCommand`, `CreateUserCommand`, `DeleteUserCommand`,
  `AddToSudoCommand`, `RemoveFromSudoCommand`, `SetSSHKeyCommand`) plus their
  input builders (`SetPasswordInput`, `SetSSHKeyInput`) and login rules
  (`ValidLogin`, `CleanRealName`);
  `Fetcher`/`OSFetcher` (5s); collectors plus pure
  parsers. `EOLSource` caches endoflife.date (stale page on fetch failure);
  `ListsCache`/`ListsRecorder` keep the date of the last package list update
  through the app (unknown until one runs); `ReadPorts` (`ss`, `ps`, ufw,
  Docker), `ReadUFW` (state read with a root probe for blind failures),
  `SystemPort`, `MatchUFW`; `ReadJournal`/`ReadJournalContext`
  (error list, PID 1 access probe); `ReadServices`/`ReadServiceFacts`
  (`systemctl list-units`, `systemctl show`), `ReadUnitLogs`
  (`journalctl -u`, access probe on an empty read); `Sampler`.
- `internal/tui` — root model, pane grid, status bar, settings modal, command
  window (`actionmodal.go`), guide window (`guidemodal.go`), logs window
  (`logmodal.go`), form window (`formmodal.go`), menu window (`menumodal.go`),
  pane title hints, focus sync, key translation, `view.Frame` renderer, 1s
  clock, message routing.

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
- A screen with a guide returns `GuideView()`. The root overlays the guide
  window and gives it the keys: arrows and `j`/`k` become `InputUp`/`InputDown`,
  enter becomes `InputSelect`, esc and `q` become `InputBack`. While both
  windows show, the command window sits on top and owns the keys.
- A screen with a logs window returns `LogsView()`. The root overlays it and
  gives it the keys: arrows and `j`/`k` scroll (the root keeps the offset),
  `f` becomes `InputRune` (`f` toggles the live follow in the screen), esc and
  `q` become `InputBack`. The command window sits above the logs window.
- A screen with a form returns `FormView()`. The root overlays the form window
  and gives it the keys: arrows become `InputUp`/`InputDown`, runes and
  backspace edit the focused field (`InputRune`/`InputBackspace`; a space
  arrives as a rune, and `j`, `k`, `q` are text), enter becomes `InputSelect`,
  esc becomes `InputBack`.
- A screen with a menu returns `MenuView()`. The root overlays the menu window
  and gives it the keys like the guide window: arrows and `j`/`k` walk the
  actions, enter selects, esc and `q` close.
- A screen may show a key hint right of its pane title through the optional
  `TitleHint() string` method; Users shows "n new user" on its regular tab.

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

**Checklist.** One row per security issue, sorted: open critical first, open
warnings next, unread checks after them, solved rows last and dim. Arrows walk,
enter opens the guide window of one issue, `r` runs every check again. The
cursor stays on its issue when the list re-sorts after a fix.

**System & packages.** Every persistent line is a row: arrows walk, right opens
a section, left/esc closes, enter runs a section (all items) or one row. Status
rows do nothing. The lists row runs `apt update`, records the date in the
cache, and warns when that date is older than 7 days. Without a recorded
update the date shows as unknown.

**Ports & firewall.** Left/right switch Apps/System tabs, arrows walk, enter
opens the detail page (address, process and owner, command line, matching ufw
rule). There, arrows mark an action, enter runs it, esc goes back. Actions:
allow/block/remove a ufw rule, kill (SIGTERM/SIGKILL), or stop a Docker
container. Docker ports show `docker △` and never offer ufw changes that
Docker would bypass.

**Users.** Left/right switch Regular/System tabs, arrows walk. The regular
table adds a SUDO column (`yes`, `—`, or `?` when the group read failed). `n`
opens the create form (login, real name, password); enter opens the action menu
of an account: delete the user with its home, change the password, add it to
the sudo group or remove it from that group, or set a public SSH key (appended
to the account's `~/.ssh/authorized_keys`). A delete or a group change opens
the pending command window as the confirmation. Forms check the input before
they open a command; the password and the key travel as hidden input and never
show in the command line. The system tab is read-only.

**Fail2ban.** Arrows walk the jails, enter opens a jail. The detail page shows
the watched logs, the failed and banned counters, and the banned hosts: enter
on a host unbans it. The actions ban a typed host (backspace deletes, enter
confirms, esc cancels) or unban every host of the jail with one command.

**Journal.** Arrows walk the error messages, enter opens one with the last
lines of its unit, esc goes back. The screen warns when the account cannot
read the system journal, so an empty list is never mistaken for a healthy one.

**Services.** One table: failed units first, then running ones, then stopped
ones, with a summary line that counts each class. Arrows walk, enter opens the
detail page with the compact facts from `systemctl show` (loaded, active, main
PID, memory), esc goes back. There, arrows mark an action and enter runs it:
show the logs, restart the unit (a stopped unit starts again), or stop a
running one. The detail page reloads its facts after an action and on every
refresh.

**Command window.** Shows the exact command and live output. Enter runs or
closes; esc/q closes; arrows scroll. While running, keys are ignored (`q`
waits, `ctrl+c` still quits). A failure shows the last printed line. A command
that reads hidden input, like `chpasswd`, says so next to the command; the
input itself never shows.

**Guide window.** Shows the issue, its current state, why it matters, and the
fix steps. Arrows and `j`/`k` mark a step, enter opens the command window for
the marked step's command, esc/q goes back to the list. Steps that need root
say so next to the command; a step without a command explains itself and runs
nothing. When the steps run taller than the window, they scroll around the
marked step.

**Logs window.** Shows the last journal lines of one unit. Arrows and `j`/`k`
scroll, `f` toggles the live follow (`journalctl -f`): new lines keep the view
at the tail while it sits there, and scrolling up holds the reading position.
esc/q closes the window and stops the follow. A follow that fails shows the
reason; an empty list tells a quiet unit from an account that cannot read the
system journal.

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
