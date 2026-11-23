package screens

import (
	"context"
	"fmt"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// systemRefreshEvery is how often the System & packages screen
// reloads on its own. The read runs needrestart, the heaviest check
// of the app, and the state moves only after an upgrade: five
// minutes are plenty, and r reloads at once.
const systemRefreshEvery = 5 * time.Minute

// Support end thresholds in days: support ending soon is a warning,
// support ending now is critical.
const (
	eolWarnDays     = 100
	eolCriticalDays = 30
)

// eolDateLayout is the printed support end format: "29 May 2031".
const eolDateLayout = "2 January 2006"

// packageColumns describes the package table of the system screen.
var packageColumns = []tableColumn{
	{title: "PACKAGE", cap: 32},
	{title: "CURRENT", cap: 24},
	{title: "CANDIDATE", cap: 24},
}

// serviceColumns describes the service table of the system screen.
var serviceColumns = []tableColumn{
	{title: "SERVICE", cap: 32},
}

// systemRowKind tells what one cursor row of the screen is.
type systemRowKind uint8

const (
	rowPackagesHeader systemRowKind = iota
	rowPackage
	rowServicesHeader
	rowService
)

// systemRow is one row the cursor can stand on: a section header, or
// one item of an open section.
type systemRow struct {
	kind systemRowKind
	item int // index in the list of the section; unused for headers
}

// systemAction is one action the screen can run: an upgrade of the
// named packages, or a restart of the named services. The names are
// a snapshot: the action keeps its targets when the lists reload.
type systemAction struct {
	upgrade bool
	names   []string
	all     bool // every item of the section, not just one
}

// target names what the action works on: "6 packages", "openssl".
func (a systemAction) target() string {
	if a.all {
		plural := "services"
		if a.upgrade {
			plural = "packages"
		}
		return fmt.Sprintf("%d %s", len(a.names), plural)
	}
	if len(a.names) == 0 {
		return "nothing"
	}
	return a.names[0]
}

// title returns the window title of the action: "Upgrade 6 packages".
func (a systemAction) title() string {
	verb := "Upgrade"
	if !a.upgrade {
		verb = "Restart"
	}
	return fmt.Sprintf("%s %s", verb, a.target())
}

// argv returns the command that runs the action.
func (a systemAction) argv() []string {
	if a.upgrade {
		return sys.UpgradeCommand(a.names)
	}
	return sys.RestartCommand(a.names)
}

// running returns the line of the running action.
func (a systemAction) running() string {
	verb := "Upgrading"
	if !a.upgrade {
		verb = "Restarting"
	}
	return fmt.Sprintf("%s %s...", verb, a.target())
}

// done returns the result line of a finished action.
func (a systemAction) done() string {
	verb := "upgraded"
	if !a.upgrade {
		verb = "restarted"
	}
	return fmt.Sprintf("%s %s.", a.target(), verb)
}

// System shows the state of the system itself: the distro and its
// support end, the restart state, and the packages that wait for an
// upgrade or a restart. The package list and the service list are
// collapsible sections: enter acts on the whole section, and each row
// of an open section can be upgraded or restarted on its own. Every
// action opens a command window that shows the output live.
type System struct {
	run        sys.Runner   // the reads
	act        sys.Streamer // the actions that change the system
	eol        sys.EOLResolver
	info       sys.OSInfo
	infoErr    error
	eolDate    time.Time // support end of the running distro version
	eolKnown   bool      // false when the support end is unknown
	restart    sys.RestartCheck
	restartErr error // needrestart did not run; the check is basic
	updates    []sys.PackageUpdate
	updatesErr error

	packagesOpen bool // the package list shows its rows
	servicesOpen bool // the service list shows its rows
	cursor       int  // row of the cursor across headers and items
	scroll       int  // first visible line of the screen

	action  actionRun    // the command window of the screen
	current systemAction // the action of the window
	note    string       // result of the last action
	noteErr error        // the last action failed

	loaded    bool
	refreshed time.Time
}

// NewSystem returns a System & packages screen that reads with run,
// runs actions with act, and resolves support ends with eol. A nil
// act reuses run when it can stream, and a nil eol leaves the support
// end unknown.
func NewSystem(run sys.Runner, act sys.Streamer, eol sys.EOLResolver) *System {
	if act == nil {
		act, _ = run.(sys.Streamer)
	}
	return &System{run: run, act: act, eol: eol}
}

// Title implements Screen.
func (s *System) Title() string { return "System & packages" }

// Busy reports whether an action is running. The interface asks
// before it closes the app: quitting in the middle of an upgrade
// could leave the package manager half done.
func (s *System) Busy() bool { return s.action.busy() }

// ActionView reports the command window of the screen: a pending
// action, a running command, or its result, until the user closes
// the window.
func (s *System) ActionView() (ActionView, bool) { return s.action.view() }

// systemLoaded carries the result of one system read.
type systemLoaded struct {
	info       sys.OSInfo
	infoErr    error
	eolDate    time.Time
	eolKnown   bool
	restart    sys.RestartCheck
	restartErr error
	updates    []sys.PackageUpdate
	updatesErr error
}

// loadSystem returns a command that reads the system identity, the
// support end, the restart state, and the pending upgrades. The
// support end may read a web API, so it runs here in the background,
// never in View.
func loadSystem(run sys.Runner, eol sys.EOLResolver) Cmd {
	return func() Msg {
		ctx := context.Background()
		info, infoErr := sys.ReadOSInfo(ctx, run)
		var eolDate time.Time
		eolKnown := false
		if infoErr == nil && eol != nil {
			eolDate, eolKnown = eol.Lookup(ctx, info.ID, info.VersionID)
		}
		restart, restartErr := sys.NeedRestart(ctx, run)
		updates, updatesErr := sys.PendingUpdates(ctx, run)
		return systemLoaded{
			info:       info,
			infoErr:    infoErr,
			eolDate:    eolDate,
			eolKnown:   eolKnown,
			restart:    restart,
			restartErr: restartErr,
			updates:    updates,
			updatesErr: updatesErr,
		}
	}
}

// Init implements Screen.
func (s *System) Init() Cmd { return loadSystem(s.run, s.eol) }

// Update implements Screen.
func (s *System) Update(msg Msg) (Screen, Cmd) {
	switch msg := msg.(type) {
	case systemLoaded:
		s.info = msg.info
		s.infoErr = msg.infoErr
		s.eolDate = msg.eolDate
		s.eolKnown = msg.eolKnown
		s.restart = msg.restart
		s.restartErr = msg.restartErr
		s.updates = msg.updates
		s.updatesErr = msg.updatesErr
		s.loaded = true
		s.refreshed = time.Now()
		// An empty list has no header to open: its section starts
		// closed again when items appear later.
		if s.updatesErr != nil || len(s.updates) == 0 {
			s.packagesOpen = false
		}
		if !s.restart.ServicesKnown || len(s.restart.Services) == 0 {
			s.servicesOpen = false
		}
		s.cursor = min(s.cursor, max(len(s.rows())-1, 0))
		return s, nil
	case actionEventMsg:
		if !s.action.event(msg.event) {
			// The command prints on: wait for its next event.
			return s, waitActionEvent(s.action.events)
		}
		s.finishAction()
		// The counts and the service list move after an action, so
		// read the system again while the window shows the result.
		return s, loadSystem(s.run, s.eol)
	case Tick:
		if s.action.busy() {
			// The command owns the screen; the state reloads when it
			// ends.
			return s, nil
		}
		if s.due(msg.At) {
			s.note, s.noteErr = "", nil
			return s, loadSystem(s.run, s.eol)
		}
		return s, nil
	case Input:
		return s.updateInput(msg)
	}
	return s, nil
}

// updateInput handles a key. The command window owns enter and esc; a
// running command ignores every key; the other keys move the cursor,
// open and close sections, or start a refresh.
func (s *System) updateInput(in Input) (Screen, Cmd) {
	if s.action.open() {
		switch s.action.state {
		case ActionPending:
			if in.Kind == InputSelect {
				return s, s.action.start(s.act)
			}
			s.closeAction() // any other key answers no
			if in.Kind == InputBack {
				return s, nil
			}
		case ActionRunning:
			return s, nil // one command at a time
		default:
			// Done or failed: the window shows the output until the
			// user closes it.
			if in.Kind == InputSelect || in.Kind == InputBack {
				s.closeAction()
			}
			return s, nil
		}
	}
	switch in.Kind {
	case InputUp:
		s.cursor = max(s.cursor-1, 0)
	case InputDown:
		s.cursor = min(s.cursor+1, max(len(s.rows())-1, 0))
	case InputRight:
		if row, ok := s.focusedRow(); ok {
			s.open(row.kind)
		}
	case InputLeft, InputBack:
		if row, ok := s.focusedRow(); ok {
			s.close(row.kind)
		}
	case InputSelect:
		row, ok := s.focusedRow()
		if !ok {
			return s, nil
		}
		action := s.actionFor(row)
		if len(action.names) > 0 {
			s.beginAction(action)
		}
	case InputRefresh:
		s.note, s.noteErr = "", nil
		return s, loadSystem(s.run, s.eol)
	}
	return s, nil
}

// beginAction opens the command window for an action and waits for
// the user to run it.
func (s *System) beginAction(action systemAction) {
	s.action.begin(action.title(), action.argv())
	s.current = action
	s.note, s.noteErr = "", nil
}

// closeAction drops the command window and keeps its result note.
func (s *System) closeAction() {
	s.action.close()
	s.current = systemAction{}
}

// finishAction turns the end of the command into the note of the
// screen. The window stays open with the output.
func (s *System) finishAction() {
	if s.action.err != nil {
		verb := "Upgrade"
		if !s.current.upgrade {
			verb = "Restart"
		}
		s.note, s.noteErr = "", fmt.Errorf("%s failed: %w", verb, s.action.err)
		return
	}
	s.note, s.noteErr = s.current.done(), nil
}

// rows returns the cursor rows in view order: each section header,
// then its items when the section is open. A section with no items is
// a plain status line, not a row.
func (s *System) rows() []systemRow {
	rows := make([]systemRow, 0, len(s.updates)+len(s.restart.Services)+2)
	if s.updatesErr == nil && len(s.updates) > 0 {
		rows = append(rows, systemRow{kind: rowPackagesHeader})
		if s.packagesOpen {
			for i := range s.updates {
				rows = append(rows, systemRow{kind: rowPackage, item: i})
			}
		}
	}
	if s.restart.ServicesKnown && len(s.restart.Services) > 0 {
		rows = append(rows, systemRow{kind: rowServicesHeader})
		if s.servicesOpen {
			for i := range s.restart.Services {
				rows = append(rows, systemRow{kind: rowService, item: i})
			}
		}
	}
	return rows
}

// focusedRow returns the row under the cursor.
func (s *System) focusedRow() (systemRow, bool) {
	rows := s.rows()
	if len(rows) == 0 {
		return systemRow{}, false
	}
	return rows[min(s.cursor, len(rows)-1)], true
}

// open expands the section of a header row. An item row has no
// toggle: right on it does nothing.
func (s *System) open(kind systemRowKind) {
	switch kind {
	case rowPackagesHeader:
		s.packagesOpen = true
	case rowServicesHeader:
		s.servicesOpen = true
	}
}

// close collapses the section of a header or item row and moves the
// cursor onto the section header, so the cursor never stands on a
// hidden row.
func (s *System) close(kind systemRowKind) {
	headerKind := rowPackagesHeader
	switch kind {
	case rowServicesHeader, rowService:
		headerKind = rowServicesHeader
	}
	header := -1
	for i, row := range s.rows() {
		if row.kind == headerKind {
			header = i
			break
		}
	}
	switch headerKind {
	case rowPackagesHeader:
		s.packagesOpen = false
	case rowServicesHeader:
		s.servicesOpen = false
	}
	if header >= 0 && s.cursor > header {
		s.cursor = header
	}
}

// actionFor returns the action of a cursor row: a header acts on the
// whole section, an item on itself.
func (s *System) actionFor(row systemRow) systemAction {
	switch row.kind {
	case rowPackagesHeader:
		return systemAction{upgrade: true, all: true, names: packageNames(s.updates)}
	case rowPackage:
		if row.item < len(s.updates) {
			return systemAction{upgrade: true, names: []string{s.updates[row.item].Name}}
		}
	case rowServicesHeader:
		return systemAction{all: true, names: append([]string(nil), s.restart.Services...)}
	case rowService:
		if row.item < len(s.restart.Services) {
			return systemAction{names: []string{s.restart.Services[row.item]}}
		}
	}
	return systemAction{}
}

// packageNames returns the package names of the pending upgrades, in
// list order.
func packageNames(updates []sys.PackageUpdate) []string {
	names := make([]string, len(updates))
	for i, update := range updates {
		names[i] = update.Name
	}
	return names
}

// due reports whether the screen should reload at the tick time.
func (s *System) due(at time.Time) bool {
	return s.refreshed.IsZero() || at.Sub(s.refreshed) >= systemRefreshEvery
}

// View implements Screen. The section headers and the rows of open
// sections make one line list; the window scrolls to keep the cursor
// row visible. Only View knows the pane height, so it adjusts the
// scroll offset here.
func (s *System) View(width, height int) view.Frame {
	if !s.loaded {
		return view.New(view.Faint("Loading system state..."))
	}

	// Nothing could be read: the state of the system is unknown.
	if s.infoErr != nil && s.restartErr != nil && s.updatesErr != nil {
		return view.New(
			view.Critical("Cannot read the system state."),
			view.Faint(s.infoErr.Error()),
			view.Faint(s.restartErr.Error()),
			view.Faint(s.updatesErr.Error()),
			view.Faint("Press r to try again."),
		)
	}

	var lines []view.Line
	if s.infoErr != nil {
		lines = append(lines, view.Critical("Cannot read /etc/os-release."))
	} else {
		lines = append(lines, view.Title(s.osName()), s.eolLine(time.Now()))
	}
	lines = append(lines, s.rebootLines()...)

	rows := s.rows()
	focused := -1
	if len(rows) > 0 {
		focused = min(s.cursor, len(rows)-1)
	}
	packageCursor, serviceCursor := -1, -1
	if focused >= 0 {
		switch rows[focused].kind {
		case rowPackage:
			packageCursor = rows[focused].item
		case rowService:
			serviceCursor = rows[focused].item
		}
	}
	rowIndex := 0
	cursorTop, cursorBottom := -1, -1
	markRow := func(from, to int) {
		if focused == rowIndex {
			cursorTop, cursorBottom = from, to
		}
	}

	// The package section: a header row, then the table when open.
	// Without a readable list or without updates it is a status line.
	switch {
	case s.updatesErr != nil:
		lines = append(lines, view.Faint("Cannot read pending updates."))
	case len(s.updates) == 0:
		lines = append(lines, view.OK("✓ All packages are up to date."))
	default:
		markRow(len(lines), len(lines))
		lines = append(lines, sectionLine(s.packagesOpen, focused == rowIndex, "△ ", packagesSummary(s.updates)))
		rowIndex++
		if s.packagesOpen {
			layout := layoutTable(packageColumns, packageTableRows(s.updates, packageCursor), width)
			tableStart := len(lines)
			lines = append(lines, layout.lines...)
			for i := range s.updates {
				row := tableStart + layout.starts[i]
				markRow(row, row+layout.rowHeight(i)-1)
				rowIndex++
			}
		}
	}

	// The service section: the same shape. A clean or unreadable
	// list is a status line, and the reboot block above already
	// covers the status when a reboot is due.
	switch {
	case !s.restart.ServicesKnown:
		if !s.restart.Restart {
			lines = append(lines, view.OK("✓ No restart needed."))
		}
		lines = append(lines, view.Faint("Service restarts are unknown (needrestart did not run)."))
	case len(s.restart.Services) == 0:
		if !s.restart.Restart {
			lines = append(lines, view.OK("✓ No restart needed."))
		}
	default:
		markRow(len(lines), len(lines))
		lines = append(lines, sectionLine(s.servicesOpen, focused == rowIndex, "△ ", servicesSummary(s.restart.Services)))
		rowIndex++
		if s.servicesOpen {
			layout := layoutTable(serviceColumns, serviceTableRows(s.restart.Services, serviceCursor), width)
			tableStart := len(lines)
			lines = append(lines, layout.lines...)
			for i := range s.restart.Services {
				row := tableStart + layout.starts[i]
				markRow(row, row+layout.rowHeight(i)-1)
				rowIndex++
			}
		}
	}

	// The status line: the running command or the result of the last
	// one. A pending or finished command shows in its window, so the
	// pane keeps no line for it.
	switch {
	case s.action.busy():
		lines = append(lines, view.Faint(s.current.running()))
	case s.noteErr != nil:
		lines = append(lines, view.Row(
			view.Span{Text: "✗ ", Style: view.StyleCritical},
			view.Span{Text: s.noteErr.Error(), Style: view.StyleCritical},
		))
	case s.note != "":
		lines = append(lines, view.OK("✓ "+s.note))
	}

	// Keep the cursor row visible: the window moves only when the
	// cursor leaves it.
	if height > 0 {
		maxOffset := max(len(lines)-height, 0)
		offset := min(max(s.scroll, 0), maxOffset)
		if cursorTop >= 0 {
			if cursorTop < offset {
				offset = cursorTop
			}
			if cursorBottom >= offset+height {
				offset = cursorBottom - height + 1
			}
			offset = min(max(offset, 0), maxOffset)
		}
		s.scroll = offset
		lines = lines[offset:min(offset+height, len(lines))]
	}
	return view.New(lines...)
}

// sectionLine renders one section header: the twisty, the status
// glyph, and the summary. The focused row shows in accent style.
func sectionLine(open, focused bool, glyph, text string) view.Line {
	twisty := "▸ "
	if open {
		twisty = "▾ "
	}
	style := view.StyleWarning
	if focused {
		style = view.StyleAccent
	}
	return view.Row(
		view.Span{Text: twisty, Style: style},
		view.Span{Text: glyph, Style: style},
		view.Span{Text: text, Style: style},
	)
}

// packagesSummary returns the state sentence of the package list.
func packagesSummary(updates []sys.PackageUpdate) string {
	security := 0
	for _, update := range updates {
		if update.Security {
			security++
		}
	}
	text := fmt.Sprintf("%d packages can be upgraded", len(updates))
	if len(updates) == 1 {
		text = "1 package can be upgraded"
	}
	if security > 0 {
		text += fmt.Sprintf(" (%d security)", security)
	}
	return text + "."
}

// servicesSummary returns the state sentence of the service list.
func servicesSummary(services []string) string {
	if len(services) == 1 {
		return "1 service needs a restart."
	}
	return fmt.Sprintf("Some services need a restart (%d).", len(services))
}

// osName returns the display name of the running system.
func (s *System) osName() string {
	if s.info.Pretty == "" {
		return "Unknown system"
	}
	return s.info.Pretty
}

// eolLine renders the support end of the system. An unknown date
// stays faint: no warning without facts.
func (s *System) eolLine(now time.Time) view.Line {
	if !s.eolKnown {
		return view.Faint("Support end date unknown for this system.")
	}
	days := eolDays(s.eolDate, now)
	switch {
	case days < 0:
		return view.Row(
			view.Span{Text: "✗ ", Style: view.StyleCritical},
			view.Span{Text: fmt.Sprintf("Support ended %s (%d days ago).", s.eolDate.Format(eolDateLayout), -days), Style: view.StyleCritical},
		)
	case days < eolCriticalDays:
		return view.Row(
			view.Span{Text: "✗ ", Style: view.StyleCritical},
			view.Span{Text: fmt.Sprintf("Support until %s (%d days).", s.eolDate.Format(eolDateLayout), days), Style: view.StyleCritical},
		)
	case days < eolWarnDays:
		return view.Row(
			view.Span{Text: "△ ", Style: view.StyleWarning},
			view.Span{Text: fmt.Sprintf("Support until %s (%d days).", s.eolDate.Format(eolDateLayout), days), Style: view.StyleWarning},
		)
	}
	return view.Row(
		view.Span{Text: "✓ ", Style: view.StyleOK},
		view.Span{Text: fmt.Sprintf("Support until %s (%d days).", s.eolDate.Format(eolDateLayout), days), Style: view.StyleOK},
	)
}

// rebootLines renders the reboot state: a warning when a reboot is
// due, with the reason when one is known. No reboot due adds nothing:
// the service section reports its own state.
func (s *System) rebootLines() []view.Line {
	if !s.restart.Restart {
		return nil
	}
	lines := []view.Line{view.Warning("△ System restart needed.")}
	switch {
	case s.restart.NewestKernel != "" && s.restart.NewestKernel != s.restart.RunningKernel:
		lines = append(lines,
			view.Faint("  installed: "+s.restart.NewestKernel),
			view.Faint("  running:  "+s.restart.RunningKernel),
		)
	default:
		lines = append(lines, view.Faint("  an upgrade asked for a reboot."))
	}
	return lines
}

// packageTableRows turns the pending upgrades into table rows. The
// cursor row shows the accent mark and accent cells.
func packageTableRows(updates []sys.PackageUpdate, cursor int) []tableRow {
	rows := make([]tableRow, len(updates))
	for i, update := range updates {
		mark := view.Span{Style: view.StyleText}
		style := view.StyleText
		if i == cursor {
			mark = view.Span{Text: "▸ ", Style: view.StyleAccent}
			style = view.StyleAccent
		}
		rows[i] = tableRow{
			mark: mark,
			cells: []tableCell{
				{text: update.Name, style: style},
				{text: update.From, style: style},
				{text: update.Version, style: style},
			},
		}
	}
	return rows
}

// serviceTableRows turns the services into table rows. The cursor
// row shows the accent mark and the accent service cell.
func serviceTableRows(services []string, cursor int) []tableRow {
	rows := make([]tableRow, len(services))
	for i, service := range services {
		mark := view.Span{Style: view.StyleText}
		style := view.StyleText
		if i == cursor {
			mark = view.Span{Text: "▸ ", Style: view.StyleAccent}
			style = view.StyleAccent
		}
		rows[i] = tableRow{
			mark:  mark,
			cells: []tableCell{{text: service, style: style}},
		}
	}
	return rows
}

// eolDays returns the whole days between now and the support end.
// The value is negative when the support has ended.
func eolDays(eol, now time.Time) int {
	return int(eol.Sub(now).Hours() / 24)
}
