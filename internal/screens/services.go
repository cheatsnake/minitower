package screens

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/cheatsnake/minitower/internal/pkg/textutil"
	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// servicesRefreshEvery is how often the Services screen reloads on its
// own. Services move slowly: half a minute keeps the screen fresh, and
// r reloads at once.
const servicesRefreshEvery = 30 * time.Second

// servicesColumns describes the table of the services screen. The caps
// stop one long value from blowing up the whole layout.
var servicesColumns = []tableColumn{
	{title: "UNIT", cap: 28},
	{title: "STATE", cap: 8},
	{title: "SUB", cap: 10},
	{title: "DESCRIPTION"},
}

// servicesMode tells whether the screen shows the table or the detail
// page of one service.
type servicesMode uint8

const (
	servicesTable servicesMode = iota
	servicesDetail
)

// serviceActionKind tells what one action of the detail page does.
type serviceActionKind uint8

const (
	serviceActionLogs serviceActionKind = iota
	serviceActionRestart
	serviceActionStop
)

// serviceAction is one action of the detail page. The unit name is a
// snapshot: the action keeps its target when the list reloads.
type serviceAction struct {
	kind serviceActionKind
	unit string
}

// Services shows the systemd services of the system: failed units
// first, then running ones, then stopped ones. Every service has a
// detail page with its facts and its actions: show the logs, restart
// the unit, or stop a running one. The logs open in their own window,
// with an optional live follow.
type Services struct {
	run    sys.Runner
	act    sys.Streamer
	follow sys.Streamer

	services []sys.Service
	err      error
	missing  bool

	cursor int
	offset int // first visible row

	mode         servicesMode
	detail       sys.Service
	facts        sys.ServiceFacts
	factsErr     error
	factsLoading bool
	actionCursor int
	detailScroll int

	focused bool

	logs logsRun

	action  actionRun
	current serviceAction
	note    string
	noteErr error

	loaded    bool
	refreshed time.Time
}

// NewServices returns a Services screen that reads with run, runs
// actions with act, and streams log follows with follow. A nil act
// reuses run when it can stream; a nil follow falls back to act.
func NewServices(run sys.Runner, act, follow sys.Streamer) *Services {
	if act == nil {
		act, _ = run.(sys.Streamer)
	}
	if follow == nil {
		follow = act
	}
	return &Services{run: run, act: act, follow: follow}
}

// Title implements Screen.
func (s *Services) Title() string { return "Services" }

// Busy reports whether an action is running. The interface asks
// before it closes the app: a restart should not be cut in half.
func (s *Services) Busy() bool { return s.action.busy() }

// ActionView reports the command window of the screen: a pending
// action, a running command, or its result, until the user closes
// the window.
func (s *Services) ActionView() (ActionView, bool) { return s.action.view() }

// LogsView reports the logs window of the screen: the unit logs and
// their follow state, until the user closes the window.
func (s *Services) LogsView() (LogsView, bool) { return s.logs.view() }

// servicesLoaded carries the result of one service list read.
type servicesLoaded struct {
	read sys.ServicesRead
}

// serviceFactsLoaded carries the result of one facts read.
type serviceFactsLoaded struct {
	unit string
	read sys.ServiceFactsRead
}

// serviceLogsLoaded carries the result of one log read.
type serviceLogsLoaded struct {
	unit string
	read sys.UnitLogsRead
}

// loadServices returns a command that reads the service list.
func loadServices(run sys.Runner) Cmd {
	return func() Msg {
		return servicesLoaded{read: sys.ReadServices(context.Background(), run)}
	}
}

// loadFacts returns a command that reads the facts of the detail
// unit.
func (s *Services) loadFacts() Cmd {
	unit := s.detail.Unit
	return func() Msg {
		return serviceFactsLoaded{
			unit: unit,
			read: sys.ReadServiceFacts(context.Background(), s.run, unit),
		}
	}
}

// refreshFacts starts a fresh facts read of the detail unit.
func (s *Services) refreshFacts() Cmd { return s.loadFacts() }

// loadServiceLogs returns a command that reads the last logs of one
// unit.
func loadServiceLogs(run sys.Runner, unit string) Cmd {
	return func() Msg {
		return serviceLogsLoaded{
			unit: unit,
			read: sys.ReadUnitLogs(context.Background(), run, unit),
		}
	}
}

// Init implements Screen.
func (s *Services) Init() Cmd { return loadServices(s.run) }

// Update implements Screen.
func (s *Services) Update(msg Msg) (Screen, Cmd) {
	switch msg := msg.(type) {
	case servicesLoaded:
		s.applyLoaded(msg.read)
		if s.mode == servicesDetail {
			// Keep the open facts fresh after the reload.
			return s, s.refreshFacts()
		}
		return s, nil
	case serviceFactsLoaded:
		if s.mode == servicesDetail && msg.unit == s.detail.Unit {
			s.facts = msg.read.Facts
			s.factsErr = msg.read.Err
			s.factsLoading = false
		}
		return s, nil
	case serviceLogsLoaded:
		s.logs.loaded(msg.unit, msg.read)
		return s, nil
	case logsEventMsg:
		return s.updateLogsEvent(msg)
	case actionEventMsg:
		if !s.action.event(msg.event) {
			// The command prints on: wait for its next event.
			return s, waitActionEvent(s.action.events)
		}
		s.finishAction()
		// The service state and the facts move after an action, so
		// read them again while the window shows the result.
		return s, loadServices(s.run)
	case Tick:
		if s.action.busy() {
			// The command owns the screen; the state reloads when it
			// ends.
			return s, nil
		}
		if s.due(msg.At) {
			s.note, s.noteErr = "", nil
			return s, loadServices(s.run)
		}
		return s, nil
	case Focus:
		s.focused = msg.On
		return s, nil
	case Input:
		return s.updateInput(msg)
	}
	return s, nil
}

// updateLogsEvent applies one event of the current live stream. A
// stream that a closed or replaced window left behind is drained
// quietly, so its goroutine and the journalctl child end.
func (s *Services) updateLogsEvent(msg logsEventMsg) (Screen, Cmd) {
	if msg.events == s.logs.events {
		if s.logs.event(msg.event) {
			return s, nil
		}
		return s, waitLogEvent(msg.events)
	}
	if msg.event.Done {
		return s, nil
	}
	return s, waitLogEvent(msg.events)
}

// applyLoaded stores one list read. The cursor stays on its unit when
// the list re-sorts, and the open detail page follows its unit.
func (s *Services) applyLoaded(read sys.ServicesRead) {
	selected := ""
	if service, ok := s.focusedService(); ok {
		selected = service.Unit
	}
	s.err = read.Err
	s.missing = read.Missing
	s.services = read.Services
	s.loaded = true
	s.refreshed = time.Now()

	if s.mode == servicesDetail {
		if service, ok := findService(s.services, s.detail.Unit); ok {
			s.detail = service
		}
	}

	s.cursor = min(s.cursor, max(len(s.services)-1, 0))
	for i, service := range s.services {
		if service.Unit == selected {
			s.cursor = i
			break
		}
	}
}

// findService returns the service of a unit name.
func findService(services []sys.Service, unit string) (sys.Service, bool) {
	for _, service := range services {
		if service.Unit == unit {
			return service, true
		}
	}
	return sys.Service{}, false
}

// updateInput handles a key. The command window owns enter and esc; a
// running command ignores every key. The logs window owns the keys
// while it shows, then the detail page, and otherwise the table.
func (s *Services) updateInput(in Input) (Screen, Cmd) {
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
	if s.logs.open() {
		return s.updateLogs(in)
	}
	if s.mode == servicesDetail {
		return s.updateDetail(in)
	}
	return s.updateTable(in)
}

// updateLogs handles a key of the logs window: esc closes it, f
// toggles the live follow. The arrows scroll in the interface layer.
func (s *Services) updateLogs(in Input) (Screen, Cmd) {
	switch {
	case in.Kind == InputBack:
		s.logs.close()
	case in.Kind == InputRune && in.Rune == 'f' && !s.logs.loading:
		if s.logs.following {
			s.logs.stopFollow()
			return s, nil
		}
		return s, s.logs.startFollow(s.follow, s.logs.unit)
	}
	return s, nil
}

// updateTable moves the cursor, opens the detail page of a service,
// or starts a refresh.
func (s *Services) updateTable(in Input) (Screen, Cmd) {
	switch in.Kind {
	case InputUp:
		if s.cursor > 0 {
			s.cursor--
		}
	case InputDown:
		if s.cursor < len(s.services)-1 {
			s.cursor++
		}
	case InputSelect:
		if service, ok := s.focusedService(); ok {
			s.mode = servicesDetail
			s.detail = service
			s.facts = sys.ServiceFacts{MemoryBytes: -1}
			s.factsErr = nil
			s.factsLoading = true
			s.actionCursor = 0
			s.detailScroll = 0
			s.note, s.noteErr = "", nil
			return s, s.loadFacts()
		}
	case InputRefresh:
		s.note, s.noteErr = "", nil
		return s, loadServices(s.run)
	}
	return s, nil
}

// updateDetail moves through the actions of the detail page, starts
// the marked action, or goes back to the table.
func (s *Services) updateDetail(in Input) (Screen, Cmd) {
	actions := s.detailActions()
	switch in.Kind {
	case InputUp:
		if s.actionCursor > 0 {
			s.actionCursor--
		}
	case InputDown:
		if s.actionCursor < len(actions)-1 {
			s.actionCursor++
		}
	case InputLeft, InputBack:
		s.mode = servicesTable
	case InputSelect:
		if s.actionCursor >= 0 && s.actionCursor < len(actions) {
			return s.selectDetail(actions[s.actionCursor])
		}
	case InputRefresh:
		s.note, s.noteErr = "", nil
		return s, loadServices(s.run)
	}
	return s, nil
}

// selectDetail starts the marked action: the logs window, or the
// command window of a restart or stop.
func (s *Services) selectDetail(action serviceAction) (Screen, Cmd) {
	if action.kind == serviceActionLogs {
		s.logs.beginLogs(action.unit)
		return s, loadServiceLogs(s.run, action.unit)
	}
	s.beginAction(action)
	return s, nil
}

// beginAction opens the command window for an action and waits for
// the user to run it.
func (s *Services) beginAction(action serviceAction) {
	s.action.begin(action.title(), action.argv(), "")
	s.current = action
	s.note, s.noteErr = "", nil
}

// closeAction drops the command window and keeps its result note.
func (s *Services) closeAction() {
	s.action.close()
	s.current = serviceAction{}
}

// finishAction turns the end of the command into the note of the
// screen. The detail page stays open, so the fresh facts show at
// once. The window stays open with the output.
func (s *Services) finishAction() {
	if s.action.err != nil {
		s.note, s.noteErr = "", fmt.Errorf("%s failed: %w", s.current.verb(), s.action.err)
		return
	}
	s.note, s.noteErr = s.current.done(), nil
}

// focusedService returns the service under the cursor of the table.
func (s *Services) focusedService() (sys.Service, bool) {
	if len(s.services) == 0 {
		return sys.Service{}, false
	}
	return s.services[min(s.cursor, len(s.services)-1)], true
}

// detailActions returns the actions of the service on the detail
// page: the logs always come first, since they explain a failed unit.
// Restart works in every state, since systemctl restarts a stopped
// unit by starting it; stop only makes sense for a running one.
func (s *Services) detailActions() []serviceAction {
	actions := []serviceAction{
		{kind: serviceActionLogs, unit: s.detail.Unit},
		{kind: serviceActionRestart, unit: s.detail.Unit},
	}
	if s.detail.State == sys.ServiceRunning {
		actions = append(actions, serviceAction{kind: serviceActionStop, unit: s.detail.Unit})
	}
	return actions
}

// due reports whether the screen should reload at the tick time.
func (s *Services) due(at time.Time) bool {
	return s.refreshed.IsZero() || at.Sub(s.refreshed) >= servicesRefreshEvery
}

// View implements Screen.
func (s *Services) View(width, height int) view.Frame {
	if !s.loaded {
		return view.New(view.Faint("Loading services..."))
	}
	if s.missing {
		return view.New(
			view.Critical("✗ systemctl is not installed."),
			view.Faint("This system does not run systemd."),
		)
	}
	if s.err != nil {
		return view.New(
			view.Critical("Cannot read the services."),
			view.Faint(s.err.Error()),
			view.Faint("Press r to try again."),
		)
	}
	if s.mode == servicesDetail {
		return s.detailView(width, height)
	}
	return s.tableView(width, height)
}

// tableView renders the summary and the service table. The rows
// scroll to keep the cursor row visible.
func (s *Services) tableView(width, height int) view.Frame {
	bottom := s.noteLines()
	if len(s.services) == 0 {
		lines := []view.Line{s.summaryLine(), view.Faint("No services found.")}
		return view.New(append(lines, bottom...)...)
	}

	layout := layoutTable(servicesColumns, servicesTableRows(s.services), width)
	bodyHeight := height - 1 - layout.header - len(bottom)
	if bodyHeight < 1 {
		// No room for rows: show only the summary and the header.
		lines := []view.Line{s.summaryLine()}
		lines = append(lines, layout.lines[:layout.header]...)
		return view.New(append(lines, bottom...)...)
	}
	offset, first, last := scrollTable(layout, s.offset, s.cursor, bodyHeight)
	s.offset = offset

	lines := make([]view.Line, 0, height)
	lines = append(lines, s.summaryLine())
	lines = append(lines, layout.lines[:layout.header]...)
	lines = append(lines, layout.windowLines(first, last)...)
	if s.focused && s.cursor >= first && s.cursor < last {
		// A focused pane paints the cursor row as a full-width bar.
		base := 1 + layout.header + (layout.starts[s.cursor] - layout.starts[first])
		selectedLines(lines, base, base+layout.rowHeight(s.cursor)-1, width)
	}
	lines = append(lines, bottom...)
	return view.New(lines...)
}

// detailView renders the facts and the actions of one service. The
// logs live in their own window, so the page stays short. The window
// scrolls to keep the marked action visible.
func (s *Services) detailView(width, height int) view.Frame {
	service := s.detail
	lines := []view.Line{
		view.Title(service.Unit),
		detailLine("State", serviceStateText(service)),
	}
	if service.Description != "" {
		lines = append(lines, detailLine("Descr", service.Description))
	}
	lines = append(lines, s.factsLines()...)

	actions := s.detailActions()
	s.actionCursor = min(max(s.actionCursor, 0), max(len(actions)-1, 0))
	lines = append(lines, view.Row(), view.Title("Actions"))
	cursorTop := -1
	for i, action := range actions {
		mark := view.Span{Style: view.StyleText}
		style := view.StyleText
		if i == s.actionCursor {
			mark = view.Span{Text: "▸ ", Style: view.StyleAccent}
			style = view.StyleAccent
			cursorTop = len(lines)
		}
		lines = append(lines, view.Row(mark, view.Span{Text: action.label(), Style: style}))
	}
	lines = append(lines, s.noteLines()...)
	lines = append(lines, view.Row(), view.Faint("esc back"))

	if height > 0 {
		maxOffset := max(len(lines)-height, 0)
		offset := min(max(s.detailScroll, 0), maxOffset)
		if cursorTop >= 0 {
			if cursorTop < offset {
				offset = cursorTop
			}
			if cursorTop >= offset+height {
				offset = cursorTop - height + 1
			}
			offset = min(max(offset, 0), maxOffset)
		}
		s.detailScroll = offset
		lines = lines[offset:min(offset+height, len(lines))]
	}
	return view.New(lines...)
}

// factsLines renders the compact facts of the detail unit. The values
// come from systemctl show, so they stay readable in every locale.
func (s *Services) factsLines() []view.Line {
	if s.factsLoading {
		return []view.Line{view.Faint("  Loading service facts...")}
	}
	if s.factsErr != nil {
		return []view.Line{
			view.Faint("  Cannot read the service facts."),
			view.Faint("  " + s.factsErr.Error()),
		}
	}
	facts := s.facts
	var lines []view.Line
	if facts.LoadState != "" {
		lines = append(lines, detailLine("Loaded", facts.LoadState))
	}
	active := facts.ActiveState
	if facts.SubState != "" && facts.SubState != facts.ActiveState {
		active += " (" + facts.SubState + ")"
	}
	if active != "" {
		lines = append(lines, detailLine("Active", active))
	}
	if facts.MainPID > 0 {
		lines = append(lines, detailLine("Main PID", strconv.Itoa(facts.MainPID)))
	}
	if facts.MemoryBytes >= 0 {
		lines = append(lines, detailLine("Memory", textutil.HumanBytes(float64(facts.MemoryBytes))))
	}
	if len(lines) == 0 {
		lines = append(lines, view.Faint("  No service facts."))
	}
	return lines
}

// summaryLine counts the three state classes of the list. A failed
// unit leads in the critical style; the rest stays faint.
func (s *Services) summaryLine() view.Line {
	var failed, running, stopped int
	for _, service := range s.services {
		switch service.State {
		case sys.ServiceFailed:
			failed++
		case sys.ServiceRunning:
			running++
		default:
			stopped++
		}
	}
	rest := fmt.Sprintf(" · %d running · %d stopped", running, stopped)
	if failed > 0 {
		return view.Row(
			view.Span{Text: fmt.Sprintf("✗ %d failed", failed), Style: view.StyleCritical},
			view.Span{Text: rest, Style: view.StyleFaint},
		)
	}
	return view.Faint(fmt.Sprintf("%d running · %d stopped", running, stopped))
}

// servicesTableRows turns the services into table rows. Failed rows
// lead in the critical style, stopped rows stay faint. The cursor row
// gets no mark: the focused pane paints it as a selection bar instead.
func servicesTableRows(services []sys.Service) []tableRow {
	rows := make([]tableRow, len(services))
	for i, service := range services {
		unitStyle, stateStyle, descStyle := view.StyleText, view.StyleText, view.StyleText
		subStyle := view.StyleFaint
		switch service.State {
		case sys.ServiceFailed:
			unitStyle, stateStyle = view.StyleCritical, view.StyleCritical
		case sys.ServiceStopped:
			unitStyle, stateStyle, descStyle = view.StyleFaint, view.StyleFaint, view.StyleFaint
		}
		rows[i] = tableRow{
			cells: []tableCell{
				{text: service.Unit, style: unitStyle},
				{text: serviceStateText(service), style: stateStyle},
				{text: service.Sub, style: subStyle},
				{text: service.Description, style: descStyle},
			},
		}
	}
	return rows
}

// serviceStateText names the state of a service in one word.
func serviceStateText(service sys.Service) string {
	switch service.State {
	case sys.ServiceFailed:
		return "failed"
	case sys.ServiceRunning:
		return "running"
	}
	return "stopped"
}

// noteLines renders the result of the last action, or the line of the
// running one.
func (s *Services) noteLines() []view.Line {
	switch {
	case s.action.busy():
		return []view.Line{view.Faint(s.current.running())}
	case s.noteErr != nil:
		return []view.Line{view.Row(
			view.Span{Text: "✗ ", Style: view.StyleCritical},
			view.Span{Text: s.noteErr.Error(), Style: view.StyleCritical},
		)}
	case s.note != "":
		return []view.Line{view.OK("✓ " + s.note)}
	}
	return nil
}

// label returns the menu text of the action.
func (a serviceAction) label() string {
	if a.kind == serviceActionLogs {
		return "Show logs"
	}
	return a.title()
}

// title returns the window title and the menu text of the command
// actions.
func (a serviceAction) title() string { return a.verb() + " " + a.unit }

// verb names the action in one word, for the failure note.
func (a serviceAction) verb() string {
	switch a.kind {
	case serviceActionLogs:
		return "Show logs"
	case serviceActionStop:
		return "Stop"
	}
	return "Restart"
}

// running returns the line of the running action.
func (a serviceAction) running() string {
	if a.kind == serviceActionStop {
		return "Stopping " + a.unit + "..."
	}
	return "Restarting " + a.unit + "..."
}

// done returns the result line of a finished action.
func (a serviceAction) done() string {
	if a.kind == serviceActionStop {
		return a.unit + " stopped."
	}
	return a.unit + " restarted."
}

// argv returns the command that runs the action.
func (a serviceAction) argv() []string {
	if a.kind == serviceActionStop {
		return sys.StopCommand(a.unit)
	}
	return sys.RestartCommand([]string{a.unit})
}
