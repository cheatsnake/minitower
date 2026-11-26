package screens

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// fail2banRefreshEvery is how often the fail2ban screen reloads on its
// own. Bans move slowly: half a minute keeps the screen fresh, and r
// reloads at once.
const fail2banRefreshEvery = 30 * time.Second

// fail2banBanMaxLen bounds one typed host, so the line cannot run
// wide. The longest IPv6 address is 45 cells.
const fail2banBanMaxLen = 45

// fail2banColumns describes the jail table.
var fail2banColumns = []tableColumn{
	{title: "JAIL", cap: 20},
	{title: "BANNED", cap: 8},
	{title: "TOTAL", cap: 8},
	{title: "FAILED", cap: 8},
}

// fail2banMode tells whether the screen shows the jail table or the
// detail page of one jail.
type fail2banMode uint8

const (
	fail2banTable fail2banMode = iota
	fail2banDetail
)

// fail2banActionKind tells what one action of the screen does.
type fail2banActionKind uint8

const (
	fail2banActionBan fail2banActionKind = iota
	fail2banActionUnban
	fail2banActionUnbanAll
)

// fail2banAction is one action of the detail page. The jail and the
// hosts are a snapshot: the action keeps its target when the lists
// reload.
type fail2banAction struct {
	kind fail2banActionKind
	jail string
	ip   string   // the host of a ban or a single unban
	ips  []string // all banned hosts of an unban all
}

// Fail2ban shows the fail2ban service and its jails. The table lists
// every jail with its counters; the detail page of a jail shows the
// watched logs, the banned hosts, and the actions: ban a host, unban
// one banned host, or unban all hosts of the jail.
type Fail2ban struct {
	run sys.Runner
	act sys.Streamer

	read   sys.Fail2banRead
	cursor int
	offset int

	mode         fail2banMode
	detail       sys.Fail2banJail // the jail of the detail page
	detailCursor int              // walks the banned hosts, then the actions
	detailScroll int

	banning bool   // the ban input line is open
	banIP   string // the typed host
	banErr  string // why the typed host cannot be banned

	focused bool

	action  actionRun
	current fail2banAction
	note    string
	noteErr error

	loaded    bool
	refreshed time.Time
}

// NewFail2ban returns a fail2ban screen that reads with run and runs
// actions with act. A nil act reuses run when it can stream.
func NewFail2ban(run sys.Runner, act sys.Streamer) *Fail2ban {
	if act == nil {
		act, _ = run.(sys.Streamer)
	}
	return &Fail2ban{run: run, act: act}
}

// Title implements Screen.
func (f *Fail2ban) Title() string { return "Fail2ban" }

// Busy reports whether an action is running. The interface asks
// before it closes the app: a ban must not be cut in half.
func (f *Fail2ban) Busy() bool { return f.action.busy() }

// ActionView reports the command window of the screen: a pending
// action, a running command, or its result, until the user closes the
// window.
func (f *Fail2ban) ActionView() (ActionView, bool) { return f.action.view() }

// fail2banLoaded carries the result of one fail2ban read.
type fail2banLoaded struct {
	read sys.Fail2banRead
}

// loadFail2ban returns a command that reads the service and its jails.
func loadFail2ban(run sys.Runner) Cmd {
	return func() Msg {
		return fail2banLoaded{read: sys.ReadFail2ban(context.Background(), run)}
	}
}

// Init implements Screen.
func (f *Fail2ban) Init() Cmd { return loadFail2ban(f.run) }

// Update implements Screen.
func (f *Fail2ban) Update(msg Msg) (Screen, Cmd) {
	switch msg := msg.(type) {
	case fail2banLoaded:
		f.applyLoaded(msg.read)
		return f, nil
	case actionEventMsg:
		if !f.action.event(msg.event) {
			// The command prints on: wait for its next event.
			return f, waitActionEvent(f.action.events)
		}
		f.finishAction()
		// The jails move after an action, so read them again while
		// the window shows the result.
		return f, loadFail2ban(f.run)
	case Tick:
		if f.action.busy() {
			// The command owns the screen; the state reloads when it
			// ends.
			return f, nil
		}
		if f.due(msg.At) {
			f.note, f.noteErr = "", nil
			return f, loadFail2ban(f.run)
		}
		return f, nil
	case Focus:
		f.focused = msg.On
		return f, nil
	case Input:
		return f.updateInput(msg)
	}
	return f, nil
}

// applyLoaded stores one read. The detail page follows its jail: it
// shows the new state, or returns to the table when the jail is gone.
func (f *Fail2ban) applyLoaded(read sys.Fail2banRead) {
	f.read = read
	f.loaded = true
	f.refreshed = time.Now()
	f.cursor = min(f.cursor, max(len(read.Jails)-1, 0))
	if read.State != sys.Fail2banActive {
		f.mode = fail2banTable
		f.resetBanInput()
		return
	}
	if f.mode != fail2banDetail {
		return
	}
	jail, ok := f.findJail(f.detail.Name)
	if !ok {
		f.mode = fail2banTable
		f.resetBanInput()
		return
	}
	f.detail = jail
	f.clampDetailCursor()
}

// findJail returns the jail with the given name.
func (f *Fail2ban) findJail(name string) (sys.Fail2banJail, bool) {
	for _, jail := range f.read.Jails {
		if jail.Name == name {
			return jail, true
		}
	}
	return sys.Fail2banJail{}, false
}

// updateInput handles a key. The command window owns enter and esc; a
// running command ignores every key. The ban input owns the keys
// while it shows; otherwise the detail page or the table takes them.
func (f *Fail2ban) updateInput(in Input) (Screen, Cmd) {
	if f.action.open() {
		switch f.action.state {
		case ActionPending:
			if in.Kind == InputSelect {
				return f, f.action.start(f.act)
			}
			f.closeAction() // any other key answers no
			if in.Kind == InputBack {
				return f, nil
			}
		case ActionRunning:
			return f, nil // one command at a time
		default:
			// Done or failed: the window shows the output until the
			// user closes it.
			if in.Kind == InputSelect || in.Kind == InputBack {
				f.closeAction()
			}
			return f, nil
		}
	}
	if f.mode == fail2banDetail {
		if f.banning {
			return f.updateBanInput(in)
		}
		return f.updateDetail(in)
	}
	return f.updateTable(in)
}

// updateTable moves the cursor, opens the detail page of a jail, or
// starts a refresh.
func (f *Fail2ban) updateTable(in Input) (Screen, Cmd) {
	switch in.Kind {
	case InputUp:
		if f.cursor > 0 {
			f.cursor--
		}
	case InputDown:
		if f.cursor < len(f.read.Jails)-1 {
			f.cursor++
		}
	case InputSelect:
		if jail, ok := f.focusedJail(); ok {
			f.mode = fail2banDetail
			f.detail = jail
			f.detailCursor = 0
			f.detailScroll = 0
			f.resetBanInput()
		}
	case InputRefresh:
		f.note, f.noteErr = "", nil
		return f, loadFail2ban(f.run)
	}
	return f, nil
}

// updateDetail moves through the banned hosts and the actions, starts
// the marked action, or goes back to the table.
func (f *Fail2ban) updateDetail(in Input) (Screen, Cmd) {
	switch in.Kind {
	case InputUp:
		if f.detailCursor > 0 {
			f.detailCursor--
		}
	case InputDown:
		if f.detailCursor < f.detailRows()-1 {
			f.detailCursor++
		}
	case InputLeft, InputBack:
		f.mode = fail2banTable
	case InputSelect:
		return f.selectDetail()
	case InputRefresh:
		f.note, f.noteErr = "", nil
		return f, loadFail2ban(f.run)
	}
	return f, nil
}

// selectDetail starts the action under the cursor: unban one banned
// host, open the ban input, or unban every host of the jail.
func (f *Fail2ban) selectDetail() (Screen, Cmd) {
	if f.detail.Err != nil {
		return f, nil
	}
	if f.detailCursor < len(f.detail.Banned) {
		ip := f.detail.Banned[f.detailCursor]
		f.beginAction(fail2banAction{kind: fail2banActionUnban, jail: f.detail.Name, ip: ip})
		return f, nil
	}
	actions := f.detailActions()
	index := f.detailCursor - len(f.detail.Banned)
	if index < 0 || index >= len(actions) {
		return f, nil
	}
	if actions[index].kind == fail2banActionBan {
		f.banning = true
		f.banIP = ""
		f.banErr = ""
		return f, nil
	}
	f.beginAction(actions[index])
	return f, nil
}

// updateBanInput edits the inline ban line. Enter opens the command
// window with the typed host; esc drops the line.
func (f *Fail2ban) updateBanInput(in Input) (Screen, Cmd) {
	switch in.Kind {
	case InputBack:
		f.resetBanInput()
	case InputBackspace:
		if runes := []rune(f.banIP); len(runes) > 0 {
			f.banIP = string(runes[:len(runes)-1])
		}
	case InputRune:
		if len([]rune(f.banIP)) < fail2banBanMaxLen {
			f.banIP += string(in.Rune)
		}
	case InputSelect:
		ip := strings.TrimSpace(f.banIP)
		if net.ParseIP(ip) == nil {
			f.banErr = "Enter an IP address, like 203.0.113.7."
			return f, nil
		}
		action := fail2banAction{kind: fail2banActionBan, jail: f.detail.Name, ip: ip}
		f.resetBanInput()
		f.beginAction(action)
	}
	return f, nil
}

// resetBanInput closes the ban input line and drops its state.
func (f *Fail2ban) resetBanInput() {
	f.banning = false
	f.banIP = ""
	f.banErr = ""
}

// beginAction opens the command window for an action and waits for
// the user to run it.
func (f *Fail2ban) beginAction(action fail2banAction) {
	f.action.begin(action.title(), action.argv())
	f.current = action
	f.note, f.noteErr = "", nil
}

// closeAction drops the command window and keeps its result note.
func (f *Fail2ban) closeAction() {
	f.action.close()
	f.current = fail2banAction{}
}

// finishAction turns the end of the command into the note of the
// screen. The detail page stays open, so the fresh state of the jail
// shows at once. The window stays open with the output.
func (f *Fail2ban) finishAction() {
	if f.action.err != nil {
		f.note, f.noteErr = "", fmt.Errorf("%s failed: %w", f.current.verb(), f.action.err)
		return
	}
	f.note, f.noteErr = f.current.done(), nil
}

// focusedJail returns the jail under the cursor of the table.
func (f *Fail2ban) focusedJail() (sys.Fail2banJail, bool) {
	if len(f.read.Jails) == 0 {
		return sys.Fail2banJail{}, false
	}
	return f.read.Jails[min(f.cursor, len(f.read.Jails)-1)], true
}

// detailActions returns the actions of the detail page. A jail whose
// status could not be read offers no actions. The unban all action
// carries the banned hosts of the snapshot.
func (f *Fail2ban) detailActions() []fail2banAction {
	if f.detail.Err != nil {
		return nil
	}
	actions := []fail2banAction{{kind: fail2banActionBan, jail: f.detail.Name}}
	if len(f.detail.Banned) > 0 {
		actions = append(actions, fail2banAction{
			kind: fail2banActionUnbanAll,
			jail: f.detail.Name,
			ips:  append([]string(nil), f.detail.Banned...),
		})
	}
	return actions
}

// detailRows counts the cursor rows of the detail page: the banned
// hosts, then the actions.
func (f *Fail2ban) detailRows() int {
	if f.detail.Err != nil {
		return 0
	}
	return len(f.detail.Banned) + len(f.detailActions())
}

// clampDetailCursor keeps the detail cursor on a row.
func (f *Fail2ban) clampDetailCursor() {
	f.detailCursor = min(max(f.detailCursor, 0), max(f.detailRows()-1, 0))
}

// due reports whether the screen should reload at the tick time.
func (f *Fail2ban) due(at time.Time) bool {
	return f.refreshed.IsZero() || at.Sub(f.refreshed) >= fail2banRefreshEvery
}

// View implements Screen.
func (f *Fail2ban) View(width, height int) view.Frame {
	if !f.loaded {
		return view.New(view.Faint("Loading fail2ban..."))
	}
	switch f.read.State {
	case sys.Fail2banMissing:
		return view.New(
			view.Warning("△ fail2ban is not installed."),
			view.Faint("Install it with: apt install fail2ban"),
		)
	case sys.Fail2banInactive:
		return view.New(
			view.Warning("△ fail2ban is not running."),
			view.Faint("Start it with: systemctl start fail2ban"),
		)
	}
	if f.read.JailsErr != nil {
		return view.New(
			f.serviceLine(),
			view.Critical("Cannot read the jails."),
			view.Faint(f.read.JailsErr.Error()),
			view.Faint("Press r to try again."),
		)
	}
	if f.read.State != sys.Fail2banActive {
		return view.New(view.Faint("fail2ban state unknown."))
	}
	if f.mode == fail2banDetail {
		return f.detailView(height)
	}
	return f.tableView(width, height)
}

// tableView renders the service line and the jail table. The cursor
// row scrolls into view.
func (f *Fail2ban) tableView(width, height int) view.Frame {
	head := []view.Line{f.serviceLine()}
	jails := f.read.Jails
	if len(jails) == 0 {
		return view.New(append(head, view.Faint("No jails are enabled."))...)
	}

	layout := layoutTable(fail2banColumns, fail2banTableRows(jails), width)
	bottom := f.noteLines()
	bodyHeight := height - len(head) - layout.header - len(bottom)
	if bodyHeight < 1 {
		// No room for rows: show only the pinned lines.
		return view.New(append(head, layout.lines[:layout.header]...)...)
	}
	offset, first, last := scrollTable(layout, f.offset, f.cursor, bodyHeight)
	f.offset = offset

	lines := make([]view.Line, 0, len(head)+layout.header+bodyHeight+len(bottom))
	lines = append(lines, head...)
	lines = append(lines, layout.lines[:layout.header]...)
	lines = append(lines, layout.windowLines(first, last)...)
	if f.focused && f.cursor >= first && f.cursor < last {
		// A focused pane paints the cursor row as a full-width bar.
		base := len(head) + layout.header + (layout.starts[f.cursor] - layout.starts[first])
		selectedLines(lines, base, base+layout.rowHeight(f.cursor)-1, width)
	}
	lines = append(lines, bottom...)
	return view.New(lines...)
}

// detailView renders the facts, the banned hosts, and the actions of
// one jail. The page scrolls to keep the cursor, or the ban input,
// visible.
func (f *Fail2ban) detailView(height int) view.Frame {
	jail := f.detail
	lines := []view.Line{view.Title("Jail " + jail.Name)}
	cursorTop := -1

	if jail.Err != nil {
		lines = append(lines,
			view.Critical("Cannot read this jail."),
			view.Faint(jail.Err.Error()),
			view.Faint("Press r to try again."),
		)
	} else {
		if len(jail.Files) > 0 {
			lines = append(lines, detailLine("Watches", strings.Join(jail.Files, " ")))
		}
		if jail.Journal != "" {
			lines = append(lines, detailLine("Journal", jail.Journal))
		}
		lines = append(lines,
			detailLine("Failed", fmt.Sprintf("%d now, %d total", jail.NowFailed, jail.TotalFailed)),
			detailLine("Banned", fmt.Sprintf("%d now, %d total", jail.NowBanned, jail.TotalBanned)),
			view.Row(),
			view.Title(fmt.Sprintf("Banned hosts (%d)", len(jail.Banned))),
		)
		if len(jail.Banned) == 0 {
			lines = append(lines, view.Faint("No hosts are banned."))
		}
		for i, ip := range jail.Banned {
			mark, style := fail2banCursor(f.focused && !f.banning && i == f.detailCursor)
			if mark.Style == view.StyleAccent {
				cursorTop = len(lines)
			}
			lines = append(lines, view.Row(mark, view.Span{Text: ip, Style: style}))
		}

		actions := f.detailActions()
		lines = append(lines, view.Row(), view.Title("Actions"))
		if len(actions) == 0 {
			lines = append(lines, view.Faint("No actions for this jail."))
		}
		for i, action := range actions {
			index := len(jail.Banned) + i
			mark, style := fail2banCursor(f.focused && !f.banning && index == f.detailCursor)
			if mark.Style == view.StyleAccent {
				cursorTop = len(lines)
			}
			lines = append(lines, view.Row(mark, view.Span{Text: action.label(), Style: style}))
		}

		if f.banning {
			lines = append(lines, view.Row(), view.Title("Ban a host"))
			cursorTop = len(lines)
			lines = append(lines, view.Row(
				view.Span{Text: "  Host to ban:  ", Style: view.StyleFaint},
				view.Span{Text: f.banIP + "▏", Style: view.StyleText},
			))
			if f.banErr != "" {
				lines = append(lines, view.Warning("  "+f.banErr))
			}
			lines = append(lines, view.Faint("  enter confirm · backspace delete · esc cancel"))
		}
	}

	lines = append(lines, f.noteLines()...)
	lines = append(lines, view.Row(), view.Faint("esc back"))
	return view.New(f.windowDetail(lines, height, cursorTop)...)
}

// fail2banCursor returns the mark and the style of one detail row. The
// accent mark shows only while the pane has the focus.
func fail2banCursor(selected bool) (view.Span, view.Style) {
	if selected {
		return view.Span{Text: "▸ ", Style: view.StyleAccent}, view.StyleAccent
	}
	return view.Span{Style: view.StyleText}, view.StyleText
}

// windowDetail cuts the detail lines to the pane height and keeps the
// cursor line, or the ban input line, visible.
func (f *Fail2ban) windowDetail(lines []view.Line, height, cursorTop int) []view.Line {
	if height <= 0 {
		return lines
	}
	maxOffset := max(len(lines)-height, 0)
	offset := min(max(f.detailScroll, 0), maxOffset)
	if cursorTop >= 0 {
		if cursorTop < offset {
			offset = cursorTop
		}
		if cursorTop >= offset+height {
			offset = cursorTop - height + 1
		}
		offset = min(max(offset, 0), maxOffset)
	}
	f.detailScroll = offset
	return lines[offset:min(offset+height, len(lines))]
}

// noteLines renders the result of the last action, or the line of the
// running one.
func (f *Fail2ban) noteLines() []view.Line {
	switch {
	case f.action.busy():
		return []view.Line{view.Faint(f.current.running())}
	case f.noteErr != nil:
		return []view.Line{view.Row(
			view.Span{Text: "✗ ", Style: view.StyleCritical},
			view.Span{Text: f.noteErr.Error(), Style: view.StyleCritical},
		)}
	case f.note != "":
		return []view.Line{view.OK("✓ " + f.note)}
	}
	return nil
}

// serviceLine renders the fail2ban service state and its totals.
func (f *Fail2ban) serviceLine() view.Line {
	if f.read.State != sys.Fail2banActive {
		return view.Faint("fail2ban state unknown.")
	}
	text := "fail2ban is active"
	if f.read.JailsErr == nil {
		text += ": " + fail2banCountText(len(f.read.Jails), "jail")
		if total, known := f.bannedTotal(); known {
			text += ", " + fail2banCountText(total, "host") + " banned"
		}
	}
	return view.Row(
		view.Span{Text: "✓ ", Style: view.StyleOK},
		view.Span{Text: text + ".", Style: view.StyleOK},
	)
}

// bannedTotal counts the hosts banned now. It reports false when a
// jail hides its count.
func (f *Fail2ban) bannedTotal() (int, bool) {
	total := 0
	for _, jail := range f.read.Jails {
		if jail.Err != nil {
			return 0, false
		}
		total += jail.NowBanned
	}
	return total, true
}

// fail2banCountText names a count with its noun: "1 jail", "2 jails".
func fail2banCountText(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// fail2banTableRows turns the jails into table rows. The cursor row
// gets no mark: the focused pane paints it as a selection bar instead.
func fail2banTableRows(jails []sys.Fail2banJail) []tableRow {
	rows := make([]tableRow, len(jails))
	for i, jail := range jails {
		banned, bannedStyle := fail2banCountCell(jail.NowBanned, jail.Err)
		total, totalStyle := fail2banTotalCell(jail.TotalBanned, jail.Err)
		failed, failedStyle := fail2banCountCell(jail.NowFailed, jail.Err)
		rows[i] = tableRow{
			cells: []tableCell{
				{text: jail.Name, style: view.StyleText},
				{text: banned, style: bannedStyle},
				{text: total, style: totalStyle},
				{text: failed, style: failedStyle},
			},
		}
	}
	return rows
}

// fail2banCountCell renders a current count: unknown when the jail
// read failed, warning when hosts are affected, faint for zero.
func fail2banCountCell(count int, err error) (string, view.Style) {
	if err != nil {
		return "?", view.StyleFaint
	}
	if count > 0 {
		return strconv.Itoa(count), view.StyleWarning
	}
	return "0", view.StyleFaint
}

// fail2banTotalCell renders a total count: unknown when the jail read
// failed, faint otherwise.
func fail2banTotalCell(total int, err error) (string, view.Style) {
	if err != nil {
		return "?", view.StyleFaint
	}
	return strconv.Itoa(total), view.StyleFaint
}

// label returns the menu text of the action.
func (a fail2banAction) label() string {
	switch a.kind {
	case fail2banActionBan:
		return "Ban a host"
	case fail2banActionUnban:
		return "Unban " + a.ip
	}
	return fmt.Sprintf("Unban all hosts (%d)", len(a.ips))
}

// verb names the action in one word, for the failure note.
func (a fail2banAction) verb() string {
	switch a.kind {
	case fail2banActionBan:
		return "Ban"
	case fail2banActionUnban:
		return "Unban"
	}
	return "Unban all"
}

// title returns the window title of the action.
func (a fail2banAction) title() string {
	switch a.kind {
	case fail2banActionBan:
		return fmt.Sprintf("Ban host %s in jail %s", a.ip, a.jail)
	case fail2banActionUnban:
		return fmt.Sprintf("Unban host %s from jail %s", a.ip, a.jail)
	}
	return fmt.Sprintf("Unban %s from jail %s", fail2banCountText(len(a.ips), "host"), a.jail)
}

// running returns the line of the running action.
func (a fail2banAction) running() string {
	switch a.kind {
	case fail2banActionBan:
		return fmt.Sprintf("Banning host %s in jail %s...", a.ip, a.jail)
	case fail2banActionUnban:
		return fmt.Sprintf("Unbanning host %s from jail %s...", a.ip, a.jail)
	}
	return fmt.Sprintf("Unbanning %s from jail %s...", fail2banCountText(len(a.ips), "host"), a.jail)
}

// done returns the result line of a finished action.
func (a fail2banAction) done() string {
	switch a.kind {
	case fail2banActionBan:
		return fmt.Sprintf("Host %s is banned in jail %s.", a.ip, a.jail)
	case fail2banActionUnban:
		return fmt.Sprintf("Host %s is unbanned from jail %s.", a.ip, a.jail)
	}
	return fmt.Sprintf("%s unbanned from jail %s.", fail2banCountText(len(a.ips), "host"), a.jail)
}

// argv returns the command that runs the action.
func (a fail2banAction) argv() []string {
	switch a.kind {
	case fail2banActionBan:
		return sys.Fail2banBanCommand(a.jail, a.ip)
	case fail2banActionUnban:
		return sys.Fail2banUnbanCommand(a.jail, []string{a.ip})
	}
	return sys.Fail2banUnbanCommand(a.jail, a.ips)
}
