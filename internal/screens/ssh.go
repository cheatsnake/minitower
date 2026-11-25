package screens

import (
	"context"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// sshRefreshEvery is how often the SSH logins screen reloads on its
// own.
const sshRefreshEvery = 60 * time.Second

// sshMethodPassword marks the weakest common login method.
const sshMethodPassword = "password"

// sshColumns describes the login table. The caps stop one long value
// from blowing up the whole layout.
var sshColumns = []tableColumn{
	{title: "WHEN", cap: 14},
	{title: "USER", cap: 16},
	{title: "METHOD", cap: 16},
	{title: "FROM", cap: 24},
}

// SSH shows the latest successful SSH logins.
type SSH struct {
	run       sys.Runner
	server    sys.SSHServer
	serverErr error // the state read failed and told nothing
	logins    []sys.SSHLogin
	loginsErr error // the login log could not be read
	cursor    int
	offset    int  // first visible row
	focused   bool // the pane of the screen has the input focus
	loaded    bool
	refreshed time.Time
}

// NewSSH returns an SSH logins screen that reads with run.
func NewSSH(run sys.Runner) *SSH {
	return &SSH{run: run}
}

// Title implements Screen.
func (s *SSH) Title() string { return "SSH logins" }

// sshLoaded carries the result of one SSH read.
type sshLoaded struct {
	server    sys.SSHServer
	serverErr error
	logins    []sys.SSHLogin
	loginsErr error
}

// loadSSH returns a command that reads the SSH server state and the
// login list.
func loadSSH(run sys.Runner) Cmd {
	return func() Msg {
		server, serverErr := sys.SSHServerState(context.Background(), run)
		logins, loginsErr := sys.LatestSSHLogins(context.Background(), run)
		return sshLoaded{
			server:    server,
			serverErr: serverErr,
			logins:    logins,
			loginsErr: loginsErr,
		}
	}
}

// Init implements Screen.
func (s *SSH) Init() Cmd { return loadSSH(s.run) }

// Update implements Screen.
func (s *SSH) Update(msg Msg) (Screen, Cmd) {
	switch msg := msg.(type) {
	case sshLoaded:
		s.server = msg.server
		s.serverErr = msg.serverErr
		s.logins = msg.logins
		s.loginsErr = msg.loginsErr
		s.loaded = true
		s.refreshed = time.Now()
		s.cursor = min(s.cursor, max(len(s.logins)-1, 0))
		return s, nil
	case Tick:
		if s.due(msg.At) {
			return s, loadSSH(s.run)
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

// updateInput moves the cursor or starts a refresh.
func (s *SSH) updateInput(in Input) (Screen, Cmd) {
	switch in.Kind {
	case InputUp:
		if s.cursor > 0 {
			s.cursor--
		}
	case InputDown:
		if s.cursor < len(s.logins)-1 {
			s.cursor++
		}
	case InputRefresh:
		return s, loadSSH(s.run)
	}
	return s, nil
}

// due reports whether the screen should reload at the tick time.
func (s *SSH) due(at time.Time) bool {
	return s.refreshed.IsZero() || at.Sub(s.refreshed) >= sshRefreshEvery
}

// sshTableRows turns the logins into table rows. The cursor row shows
// the accent mark and the accent user cell. A login made with a
// password gets the warning icon in front of its method word.
func sshTableRows(logins []sys.SSHLogin, cursor int, now time.Time) []tableRow {
	rows := make([]tableRow, len(logins))
	for i, login := range logins {
		mark := view.Span{Style: view.StyleText}
		userStyle := view.StyleText
		if i == cursor {
			mark = view.Span{Text: "▸ ", Style: view.StyleAccent}
			userStyle = view.StyleAccent
		}
		method, methodStyle := login.Method, view.StyleFaint
		if method == sshMethodPassword {
			method = "△ " + method
			methodStyle = view.StyleWarning // weak auth is worth a look
		}
		rows[i] = tableRow{
			mark: mark,
			cells: []tableCell{
				{text: sshWhenText(login.When, now), style: view.StyleFaint},
				{text: login.User, style: userStyle},
				{text: method, style: methodStyle},
				{text: login.IP, style: view.StyleText},
			},
		}
	}
	return rows
}

// sshWhenText renders the login time: short in the current year,
// date-only for older logins.
func sshWhenText(when, now time.Time) string {
	if when.Year() == now.Year() {
		return when.Format("Jan 02 15:04")
	}
	return when.Format("2006-01-02")
}

// View implements Screen. State notices pin above the rows, and the
// rows scroll to keep the cursor row visible. Only View knows the
// pane height, so it adjusts the scroll offset here.
func (s *SSH) View(width, height int) view.Frame {
	if !s.loaded {
		return view.New(view.Faint("Loading SSH logins..."))
	}

	// Nothing could be read: the SSH state is unknown.
	if s.serverErr != nil && s.loginsErr != nil {
		return view.New(
			view.Critical("Cannot read the SSH logins."),
			view.Faint(s.serverErr.Error()),
			view.Faint(s.loginsErr.Error()),
			view.Faint("Press r to try again."),
		)
	}

	// Without an SSH server there is nothing to watch.
	if s.server == sys.SSHServerMissing {
		return view.New(
			view.Text("SSH is not installed on this system."),
			view.Faint("Remote logins cannot happen."),
		)
	}

	var head []view.Line
	if s.server == sys.SSHServerDisabled {
		head = append(head, view.Warning("SSH is installed but disabled."))
	}
	if s.loginsErr != nil {
		// The server state is known, but its login log is not.
		head = append(head,
			view.Critical("Cannot read the SSH login log."),
			view.Faint(s.loginsErr.Error()),
			view.Faint("Press r to try again."),
		)
		return view.New(head...)
	}
	if len(s.logins) == 0 {
		head = append(head, view.Faint("No successful SSH logins yet."))
		return view.New(head...)
	}

	// The cursor row pins a hint when its login used a password.
	var hint view.Line
	if s.cursorOnPassword() {
		hint = sshPasswordHint()
	}
	hintHeight := 0
	if hint != nil {
		hintHeight = 1
	}

	layout := layoutTable(sshColumns, sshTableRows(s.logins, s.cursor, time.Now()), width)
	bodyHeight := height - len(head) - layout.header - hintHeight
	if bodyHeight < 1 {
		// No room for rows: show only the pinned lines.
		return view.New(head...)
	}
	offset, first, last := scrollTable(layout, s.offset, s.cursor, bodyHeight)
	s.offset = offset

	lines := make([]view.Line, 0, height)
	lines = append(lines, head...)
	lines = append(lines, layout.lines[:layout.header]...)
	lines = append(lines, layout.windowLines(first, last)...)
	if s.focused && s.cursor >= first && s.cursor < last {
		// A focused pane paints the cursor row as a full-width bar.
		base := len(head) + layout.header + (layout.starts[s.cursor] - layout.starts[first])
		selectedLines(lines, base, base+layout.rowHeight(s.cursor)-1, width)
	}
	// Blank lines push the hint to the bottom line of the pane.
	if hint != nil {
		for range max(height-len(lines)-1, 0) {
			lines = append(lines, view.Row())
		}
		lines = append(lines, hint)
	}
	return view.New(lines...)
}

// cursorOnPassword reports whether the cursor row is a login made
// with a password.
func (s *SSH) cursorOnPassword() bool {
	return s.cursor >= 0 && s.cursor < len(s.logins) &&
		s.logins[s.cursor].Method == sshMethodPassword
}

// sshPasswordHint explains why a password login is a warning.
func sshPasswordHint() view.Line {
	return view.Row(
		view.Span{Text: "△ ", Style: view.StyleWarning},
		view.Span{
			Text:  "Password login: a password can be stolen or guessed. Prefer a key.",
			Style: view.StyleFaint,
		},
	)
}
