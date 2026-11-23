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

// systemColumns describes the service table of the system screen.
var systemColumns = []tableColumn{
	{title: "SERVICE", cap: 32},
}

// System shows the state of the system itself: the distro and its
// support end, the restart state, and the packages that wait for an
// upgrade or a restart.
type System struct {
	run        sys.Runner
	eol        sys.EOLResolver
	info       sys.OSInfo
	infoErr    error
	eolDate    time.Time // support end of the running distro version
	eolKnown   bool      // false when the support end is unknown
	restart    sys.RestartCheck
	restartErr error // needrestart did not run; the check is basic
	updates    []sys.PackageUpdate
	updatesErr error
	cursor     int // row of the service table
	offset     int // first visible row of the service table
	loaded     bool
	refreshed  time.Time
}

// NewSystem returns a System & packages screen that reads with run
// and resolves support ends with eol. A nil eol leaves the support
// end unknown.
func NewSystem(run sys.Runner, eol sys.EOLResolver) *System {
	return &System{run: run, eol: eol}
}

// Title implements Screen.
func (s *System) Title() string { return "System & packages" }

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
		s.cursor = min(s.cursor, max(len(s.restart.Services)-1, 0))
		return s, nil
	case Tick:
		if s.due(msg.At) {
			return s, loadSystem(s.run, s.eol)
		}
		return s, nil
	case Input:
		return s.updateInput(msg)
	}
	return s, nil
}

// updateInput moves the cursor or starts a refresh.
func (s *System) updateInput(in Input) (Screen, Cmd) {
	switch in.Kind {
	case InputUp:
		if s.cursor > 0 {
			s.cursor--
		}
	case InputDown:
		if s.cursor < len(s.restart.Services)-1 {
			s.cursor++
		}
	case InputRefresh:
		return s, loadSystem(s.run, s.eol)
	}
	return s, nil
}

// due reports whether the screen should reload at the tick time.
func (s *System) due(at time.Time) bool {
	return s.refreshed.IsZero() || at.Sub(s.refreshed) >= systemRefreshEvery
}

// View implements Screen. The status lines pin above the service
// table, and the table rows scroll to keep the cursor row visible.
// Only View knows the pane height, so it adjusts the scroll offset
// here.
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

	head := make([]view.Line, 0, height)
	if s.infoErr != nil {
		head = append(head, view.Critical("Cannot read /etc/os-release."))
	} else {
		head = append(head, view.Title(s.osName()), s.eolLine(time.Now()))
	}
	head = append(head, s.restartLines()...)
	head = append(head, s.updatesLine())

	// The service table ends the screen: a title line, then rows.
	switch {
	case s.restart.ServicesKnown && len(s.restart.Services) == 0:
		return view.New(append(head, view.OK("✓ No services need a restart."))...)
	case !s.restart.ServicesKnown:
		return view.New(append(head,
			view.Faint("Service restarts are unknown (needrestart did not run)."),
		)...)
	}

	title := view.Title(fmt.Sprintf("Services that need a restart (%d):", len(s.restart.Services)))
	layout := layoutTable(systemColumns, systemTableRows(s.restart.Services, s.cursor), width)
	bodyHeight := height - len(head) - 1 - layout.header
	if bodyHeight < 1 {
		// No room for rows: show only the pinned lines.
		return view.New(append(head, title)...)
	}
	offset, first, last := scrollTable(layout, s.offset, s.cursor, bodyHeight)
	s.offset = offset

	lines := make([]view.Line, 0, len(head)+1+layout.header+bodyHeight)
	lines = append(lines, head...)
	lines = append(lines, title)
	lines = append(lines, layout.lines[:layout.header]...)
	lines = append(lines, layout.windowLines(first, last)...)
	return view.New(lines...)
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

// restartLines renders the restart state: the status line, then a
// faint reason when one is known.
func (s *System) restartLines() []view.Line {
	if s.restart.Restart {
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
	// No reboot is due, but services may still run outdated
	// libraries: they ask for a restart too.
	if s.restart.ServicesKnown && len(s.restart.Services) > 0 {
		return []view.Line{view.Warning("△ Some services need a restart.")}
	}
	return []view.Line{view.OK("✓ No restart needed.")}
}

// updatesLine renders the pending upgrades: a warning while packages
// wait, an ok line when nothing waits.
func (s *System) updatesLine() view.Line {
	if s.updatesErr != nil {
		return view.Faint("Cannot read pending updates.")
	}
	if len(s.updates) == 0 {
		return view.OK("✓ All packages are up to date.")
	}
	security := 0
	for _, update := range s.updates {
		if update.Security {
			security++
		}
	}
	text := fmt.Sprintf("%d packages can be upgraded", len(s.updates))
	if len(s.updates) == 1 {
		text = "1 package can be upgraded"
	}
	if security > 0 {
		text += fmt.Sprintf(" (%d security)", security)
	}
	return view.Row(
		view.Span{Text: "△ ", Style: view.StyleWarning},
		view.Span{Text: text + ".", Style: view.StyleWarning},
	)
}

// systemTableRows turns the services into table rows. The cursor row
// shows the accent mark and the accent service cell.
func systemTableRows(services []string, cursor int) []tableRow {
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
