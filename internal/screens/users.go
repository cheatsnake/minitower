package screens

import (
	"context"
	"fmt"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// usersRefreshEvery is how often the users screen reloads on its own.
const usersRefreshEvery = 60 * time.Second

// The tabs of the users screen: the login accounts of human users
// first, then the system accounts that programs and services use.
const (
	usersTabRegular = 0
	usersTabSystem  = 1
)

// usersTab is one tab of the users screen: its accounts, the cursor,
// and the scroll offset.
type usersTab struct {
	users  []sys.User
	cursor int
	offset int // first visible row of the tab
}

// userColumns describes the table of the users screen. The caps stop
// one long value from blowing up the whole layout.
var userColumns = []tableColumn{
	{title: "NAME", cap: 20},
	{title: "UID"},
	{title: "REAL NAME", cap: 24},
	{title: "SHELL", cap: 24},
}

// Users shows the users of the system.
type Users struct {
	run       sys.Runner
	tabs      [2]usersTab
	tab       int  // active tab
	focused   bool // the pane of the screen has the input focus
	err       error
	loaded    bool
	refreshed time.Time
}

// NewUsers returns a users screen that reads with run.
func NewUsers(run sys.Runner) *Users {
	return &Users{run: run}
}

// Title implements Screen.
func (u *Users) Title() string { return "Users" }

// usersLoaded carries the result of a user list load.
type usersLoaded struct {
	users []sys.User
	err   error
}

// loadUsers returns a command that reads the user list.
func loadUsers(run sys.Runner) Cmd {
	return func() Msg {
		users, err := sys.ListUsers(context.Background(), run)
		return usersLoaded{users: users, err: err}
	}
}

// Init implements Screen.
func (u *Users) Init() Cmd { return loadUsers(u.run) }

// Update implements Screen.
func (u *Users) Update(msg Msg) (Screen, Cmd) {
	switch msg := msg.(type) {
	case usersLoaded:
		u.err = msg.err
		u.loaded = true
		u.refreshed = time.Now()
		u.splitUsers(msg.users)
		return u, nil
	case Tick:
		if u.due(msg.At) {
			return u, loadUsers(u.run)
		}
		return u, nil
	case Focus:
		u.focused = msg.On
		return u, nil
	case Input:
		return u.updateInput(msg)
	}
	return u, nil
}

// splitUsers fills the tabs from the full account list and clamps the
// cursor of both tabs.
func (u *Users) splitUsers(users []sys.User) {
	for i := range u.tabs {
		u.tabs[i].users = nil
	}
	for _, user := range users {
		tab := usersTabSystem
		if user.IsRegular() {
			tab = usersTabRegular
		}
		u.tabs[tab].users = append(u.tabs[tab].users, user)
	}
	for i := range u.tabs {
		if u.tabs[i].cursor >= len(u.tabs[i].users) {
			u.tabs[i].cursor = max(len(u.tabs[i].users)-1, 0)
		}
	}
}

func (u *Users) updateInput(in Input) (Screen, Cmd) {
	tab := &u.tabs[u.tab]
	switch in.Kind {
	case InputUp:
		if tab.cursor > 0 {
			tab.cursor--
		}
	case InputDown:
		if tab.cursor < len(tab.users)-1 {
			tab.cursor++
		}
	case InputLeft:
		u.tab = (u.tab + len(u.tabs) - 1) % len(u.tabs)
	case InputRight:
		u.tab = (u.tab + 1) % len(u.tabs)
	case InputRefresh:
		return u, loadUsers(u.run)
	}
	return u, nil
}

// due reports whether the screen should reload at the tick time.
func (u *Users) due(at time.Time) bool {
	return u.refreshed.IsZero() || at.Sub(u.refreshed) >= usersRefreshEvery
}

// userTableRows turns the users into table rows. The cursor row shows
// the accent mark, and its name cell uses the accent style.
func userTableRows(users []sys.User, cursor int) []tableRow {
	rows := make([]tableRow, len(users))
	for i, user := range users {
		mark := view.Span{Style: view.StyleText}
		nameStyle := view.StyleText
		if i == cursor {
			mark = view.Span{Text: "▸ ", Style: view.StyleAccent}
			nameStyle = view.StyleAccent
		}
		who := user.RealName
		if who == "" {
			who = user.Home // accounts without a real name show their home
		}
		shell := user.Shell
		if base := path.Base(shell); base == "nologin" || base == "false" {
			shell = "" // accounts that cannot log in show no shell
		}
		rows[i] = tableRow{
			mark: mark,
			cells: []tableCell{
				{text: user.Name, style: nameStyle},
				{text: strconv.Itoa(user.UID), style: view.StyleFaint},
				{text: who, style: view.StyleText},
				{text: shell, style: view.StyleFaint},
			},
		}
	}
	return rows
}

// View implements Screen. The tab row and the title row stay pinned;
// the rows of the active tab scroll to keep its cursor row visible.
// Only View knows the pane height, so it adjusts the scroll offset
// here.
func (u *Users) View(width, height int) view.Frame {
	if !u.loaded {
		return view.New(view.Faint("Loading users..."))
	}
	if u.err != nil {
		return view.New(
			view.Critical("Cannot read the users."),
			view.Faint(u.err.Error()),
			view.Faint("Press r to try again."),
		)
	}
	tab := &u.tabs[u.tab]
	if len(tab.users) == 0 {
		return view.New(
			u.tabRow(0, 0),
			view.Faint(u.emptyTabText()),
		)
	}

	layout := layoutTable(userColumns, userTableRows(tab.users, tab.cursor), width)
	bodyHeight := height - 1 - layout.header
	if bodyHeight < 1 {
		// No room for rows: show only the tab row.
		return view.New(u.tabRow(0, 0))
	}
	offset, first, last := scrollTable(layout, tab.offset, tab.cursor, bodyHeight)
	tab.offset = offset

	lines := make([]view.Line, 0, 1+layout.header+height)
	lines = append(lines, u.tabRow(first, len(tab.users)-last))
	lines = append(lines, layout.lines[:layout.header]...)
	lines = append(lines, layout.windowLines(first, last)...)
	if u.focused && tab.cursor >= first && tab.cursor < last {
		// A focused pane paints the cursor row as a full-width bar.
		base := 1 + layout.header + (layout.starts[tab.cursor] - layout.starts[first])
		selectedLines(lines, base, base+layout.rowHeight(tab.cursor)-1, width)
	}
	return view.New(lines...)
}

// tabRow renders the pinned tab row: every tab with its account count,
// and the hidden-row hints of the active tab.
func (u *Users) tabRow(above, below int) view.Line {
	var line view.Line
	for i := range u.tabs {
		label := fmt.Sprintf("%s (%d)", usersTabName(i), len(u.tabs[i].users))
		if i > 0 {
			line = append(line, view.Span{Text: strings.Repeat(" ", 3), Style: view.StyleFaint})
		}
		if i == u.tab {
			line = append(line, view.Span{Text: "▸ " + label, Style: view.StyleAccent})
		} else {
			line = append(line, view.Span{Text: "  " + label, Style: view.StyleFaint})
		}
	}
	if above > 0 {
		line = append(line, view.Span{Text: fmt.Sprintf("  · %d above", above), Style: view.StyleFaint})
	}
	if below > 0 {
		line = append(line, view.Span{Text: fmt.Sprintf("  · %d below", below), Style: view.StyleFaint})
	}
	return line
}

// usersTabName returns the label of one tab.
func usersTabName(tab int) string {
	if tab == usersTabRegular {
		return "Regular"
	}
	return "System"
}

// emptyTabText returns the empty state of the active tab.
func (u *Users) emptyTabText() string {
	if u.tab == usersTabRegular {
		return "No regular users."
	}
	return "No system users."
}
