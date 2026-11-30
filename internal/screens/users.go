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

// The input caps of the user forms keep one long value from blowing up
// the window.
const (
	userLoginMaxLen    = 32
	userRealNameMaxLen = 64
	userPasswordMaxLen = 128
	userSSHKeyMaxLen   = 4096
)

// usersTab is one tab of the users screen: its accounts, the cursor,
// and the scroll offset.
type usersTab struct {
	users  []sys.User
	cursor int
	offset int // first visible row of the tab
}

// userColumnsRegular describes the table of the regular tab. The sudo
// column tells whether the account may raise rights.
var userColumnsRegular = []tableColumn{
	{title: "NAME", cap: 20},
	{title: "UID"},
	{title: "REAL NAME", cap: 24},
	{title: "SUDO", cap: 6},
	{title: "SHELL", cap: 24},
}

// userColumnsSystem describes the table of the system tab.
var userColumnsSystem = []tableColumn{
	{title: "NAME", cap: 20},
	{title: "UID"},
	{title: "REAL NAME", cap: 24},
	{title: "SHELL", cap: 24},
}

// usersFormKind names the form window that is open.
type usersFormKind uint8

const (
	usersFormNone usersFormKind = iota
	usersFormCreate
	usersFormPassword
	usersFormSSHKey
)

// usersForm is the state of the form window: its kind, the account it
// changes, the typed values, and the field under the cursor.
type usersForm struct {
	kind   usersFormKind
	user   sys.User  // the account of a password or key form
	values [3]string // create: login, real name, password; others: one value
	cursor int
	err    string
}

// open reports whether a form window shows.
func (f usersForm) open() bool { return f.kind != usersFormNone }

// close drops the form window and its values.
func (f *usersForm) close() { *f = usersForm{} }

// fieldCount returns the number of fields of the form.
func (f usersForm) fieldCount() int {
	if f.kind == usersFormCreate {
		return 3
	}
	return 1
}

// fieldLimit returns the input cap of one field.
func (f usersForm) fieldLimit(i int) int {
	switch {
	case f.kind == usersFormCreate && i == 0:
		return userLoginMaxLen
	case f.kind == usersFormCreate && i == 1:
		return userRealNameMaxLen
	case f.kind == usersFormCreate && i == 2, f.kind == usersFormPassword:
		return userPasswordMaxLen
	}
	return userSSHKeyMaxLen
}

// appendRune adds one printable rune to the focused field.
func (f *usersForm) appendRune(r rune) {
	if r < ' ' || r == 0x7f {
		return
	}
	field := &f.values[f.cursor]
	if len([]rune(*field)) >= f.fieldLimit(f.cursor) {
		return
	}
	*field += string(r)
}

// deleteLast drops the last rune of the focused field.
func (f *usersForm) deleteLast() {
	field := &f.values[f.cursor]
	if runes := []rune(*field); len(runes) > 0 {
		*field = string(runes[:len(runes)-1])
	}
}

// usersActionKind tells what one command of the screen does.
type usersActionKind uint8

const (
	usersActionCreate usersActionKind = iota
	usersActionDelete
	usersActionPassword
	usersActionSudoAdd
	usersActionSudoRemove
	usersActionSSHKey
)

// usersAction is one command of the screen. The account is a snapshot:
// the action keeps its target when the lists reload.
type usersAction struct {
	kind     usersActionKind
	login    string // the new account of a create
	realName string // the new real name of a create
	password string // the password of a create or a change
	user     sys.User
	key      string // the public key of a key action
}

// usersMenuOption is one row of the action menu of an account.
type usersMenuOption struct {
	kind   usersActionKind
	label  string
	danger bool
}

// Users shows the users of the system. The regular tab has a sudo
// column and lets the user create an account with n and open the
// actions of an account with enter: delete it, change its password,
// add it to the sudo group, or set its public SSH key. The system tab
// stays read-only.
type Users struct {
	run sys.Runner
	act sys.Streamer

	tabs        [2]usersTab
	tab         int             // active tab
	sudo        map[string]bool // members of the sudo group
	sudoUnknown bool            // the sudo group could not be read
	focused     bool            // the pane of the screen has the input focus
	err         error
	loaded      bool
	refreshed   time.Time

	menuOpen   bool
	menuUser   sys.User // the account whose action menu shows
	menuCursor int

	form usersForm

	action  actionRun
	current usersAction
	note    string
	noteErr error
}

// NewUsers returns a users screen that reads with run and runs changes
// with act. A nil act reuses run when it can stream.
func NewUsers(run sys.Runner, act sys.Streamer) *Users {
	if act == nil {
		act, _ = run.(sys.Streamer)
	}
	return &Users{run: run, act: act}
}

// Title implements Screen.
func (u *Users) Title() string { return "Users" }

// TitleHint implements the optional title hint of the interface: the
// regular tab creates an account with n.
func (u *Users) TitleHint() string {
	if u.tab == usersTabRegular {
		return "n new user"
	}
	return ""
}

// Busy reports whether an action is running. The interface asks
// before it closes the app: a user change must not be cut in half.
func (u *Users) Busy() bool { return u.action.busy() }

// ActionView reports the command window of the screen: a pending
// action, a running command, or its result, until the user closes the
// window.
func (u *Users) ActionView() (ActionView, bool) { return u.action.view() }

// MenuView reports the action menu of one account, until the user
// closes it.
func (u *Users) MenuView() (MenuView, bool) {
	if !u.menuOpen {
		return MenuView{}, false
	}
	options := u.menuOptions()
	menu := MenuView{
		Title:  "User " + u.menuUser.Name,
		Cursor: min(u.menuCursor, max(len(options)-1, 0)),
	}
	for _, option := range options {
		menu.Options = append(menu.Options, MenuOption{Label: option.label, Danger: option.danger})
	}
	return menu, true
}

// FormView reports the open form window, until the user closes it.
func (u *Users) FormView() (FormView, bool) {
	if !u.form.open() {
		return FormView{}, false
	}
	var form FormView
	switch u.form.kind {
	case usersFormCreate:
		form = FormView{
			Title: "Create a new user",
			Fields: []FormField{
				{Label: "Login", Value: u.form.values[0]},
				{Label: "Real name", Value: u.form.values[1]},
				{Label: "Password", Value: u.form.values[2], Secret: true},
			},
		}
	case usersFormPassword:
		form = FormView{
			Title:  "New password for " + u.form.user.Name,
			Fields: []FormField{{Label: "Password", Value: u.form.values[0], Secret: true}},
		}
	case usersFormSSHKey:
		form = FormView{
			Title:  "Public SSH key for " + u.form.user.Name,
			Fields: []FormField{{Label: "Key", Value: u.form.values[0]}},
		}
	}
	form.Cursor = min(u.form.cursor, max(len(form.Fields)-1, 0))
	form.Err = u.form.err
	return form, true
}

// usersLoaded carries the result of a user list load: the accounts and
// the members of the sudo group.
type usersLoaded struct {
	users       []sys.User
	sudo        []string
	sudoUnknown bool
	err         error
}

// loadUsers returns a command that reads the user list and the sudo
// group. A missing sudo group is no error: it simply has no members.
func loadUsers(run sys.Runner) Cmd {
	return func() Msg {
		ctx := context.Background()
		users, err := sys.ListUsers(ctx, run)
		if err != nil {
			return usersLoaded{err: err}
		}
		members, sudoErr := sys.GroupMembers(ctx, run, "sudo")
		return usersLoaded{
			users:       users,
			sudo:        members,
			sudoUnknown: sudoErr != nil && sys.IsCommandMissing(sudoErr),
		}
	}
}

// Init implements Screen.
func (u *Users) Init() Cmd { return loadUsers(u.run) }

// Update implements Screen.
func (u *Users) Update(msg Msg) (Screen, Cmd) {
	switch msg := msg.(type) {
	case usersLoaded:
		u.applyLoaded(msg)
		return u, nil
	case actionEventMsg:
		if !u.action.event(msg.event) {
			// The command prints on: wait for its next event.
			return u, waitActionEvent(u.action.events)
		}
		u.finishAction()
		// The accounts move after an action, so read them again while
		// the window shows the result.
		return u, loadUsers(u.run)
	case Tick:
		if u.action.busy() {
			// The command owns the screen; the list reloads when it
			// ends.
			return u, nil
		}
		if u.due(msg.At) {
			u.note, u.noteErr = "", nil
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

// applyLoaded stores one read and refills the tabs.
func (u *Users) applyLoaded(msg usersLoaded) {
	u.err = msg.err
	u.loaded = true
	u.refreshed = time.Now()
	if msg.err != nil {
		u.splitUsers(nil)
		return
	}
	u.sudo = make(map[string]bool, len(msg.sudo))
	for _, name := range msg.sudo {
		u.sudo[name] = true
	}
	u.sudoUnknown = msg.sudoUnknown
	u.splitUsers(msg.users)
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

// updateInput handles a key. The command window owns enter and esc; a
// running command ignores every key. The form and the action menu own
// the keys while they show; otherwise the table takes them.
func (u *Users) updateInput(in Input) (Screen, Cmd) {
	if u.action.open() {
		switch u.action.state {
		case ActionPending:
			if in.Kind == InputSelect {
				return u, u.action.start(u.act)
			}
			u.closeAction() // any other key answers no
			return u, nil
		case ActionRunning:
			return u, nil // one command at a time
		default:
			// Done or failed: the window shows the output until the
			// user closes it.
			if in.Kind == InputSelect || in.Kind == InputBack {
				u.closeAction()
			}
			return u, nil
		}
	}
	if u.form.open() {
		return u.updateForm(in)
	}
	if u.menuOpen {
		return u.updateMenu(in)
	}
	return u.updateTable(in)
}

// updateTable moves the cursor, opens the action menu of an account,
// opens the create form, or starts a refresh.
func (u *Users) updateTable(in Input) (Screen, Cmd) {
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
	case InputSelect:
		if u.tab == usersTabRegular {
			if user, ok := u.focusedUser(); ok {
				u.menuOpen = true
				u.menuUser = user
				u.menuCursor = 0
				u.note, u.noteErr = "", nil
			}
		}
	case InputRune:
		if u.tab == usersTabRegular && in.Rune == 'n' {
			u.form = usersForm{kind: usersFormCreate}
			u.note, u.noteErr = "", nil
		}
	case InputRefresh:
		u.note, u.noteErr = "", nil
		return u, loadUsers(u.run)
	}
	return u, nil
}

// updateForm edits the form window: the arrows move between its
// fields, runes and backspace edit the focused one, enter submits, and
// esc drops the form.
func (u *Users) updateForm(in Input) (Screen, Cmd) {
	switch in.Kind {
	case InputBack:
		u.form.close()
	case InputUp:
		if u.form.cursor > 0 {
			u.form.cursor--
		}
	case InputDown:
		if u.form.cursor < u.form.fieldCount()-1 {
			u.form.cursor++
		}
	case InputBackspace:
		u.form.deleteLast()
		u.form.err = ""
	case InputRune:
		u.form.appendRune(in.Rune)
		u.form.err = ""
	case InputSelect:
		return u.submitForm()
	}
	return u, nil
}

// submitForm checks the typed values and opens the command window of
// the change. A value that cannot work keeps the form open with a
// reason next to the fields.
func (u *Users) submitForm() (Screen, Cmd) {
	form := &u.form
	switch form.kind {
	case usersFormCreate:
		login := strings.TrimSpace(form.values[0])
		realName := sys.CleanRealName(form.values[1])
		password := form.values[2]
		switch {
		case !sys.ValidLogin(login):
			form.cursor = 0
			form.err = "Enter a login: lowercase letters, digits, _ and -, like alice."
		case u.userExists(login):
			form.cursor = 0
			form.err = "The user " + login + " already exists."
		case password == "":
			form.cursor = 2
			form.err = "Enter a password."
		default:
			form.close()
			u.beginAction(usersAction{
				kind:     usersActionCreate,
				login:    login,
				realName: realName,
				password: password,
			})
		}
	case usersFormPassword:
		if form.values[0] == "" {
			form.err = "Enter a password."
			return u, nil
		}
		user, password := form.user, form.values[0]
		form.close()
		u.beginAction(usersAction{kind: usersActionPassword, user: user, password: password})
	case usersFormSSHKey:
		key := strings.TrimSpace(form.values[0])
		if key == "" {
			form.err = "Paste the public key."
			return u, nil
		}
		user := form.user
		form.close()
		u.beginAction(usersAction{kind: usersActionSSHKey, user: user, key: key})
	}
	return u, nil
}

// updateMenu walks the action menu of an account, runs the marked
// action, or closes the menu.
func (u *Users) updateMenu(in Input) (Screen, Cmd) {
	options := u.menuOptions()
	switch in.Kind {
	case InputUp:
		if u.menuCursor > 0 {
			u.menuCursor--
		}
	case InputDown:
		if u.menuCursor < len(options)-1 {
			u.menuCursor++
		}
	case InputBack:
		u.closeMenu()
	case InputSelect:
		if u.menuCursor >= 0 && u.menuCursor < len(options) {
			u.selectMenu(options[u.menuCursor])
		}
	}
	return u, nil
}

// selectMenu runs one action of the menu: the command window for a
// delete or a group change, a form for a password or a key.
func (u *Users) selectMenu(option usersMenuOption) {
	user := u.menuUser
	u.closeMenu()
	switch option.kind {
	case usersActionDelete:
		u.beginAction(usersAction{kind: usersActionDelete, user: user})
	case usersActionPassword:
		u.form = usersForm{kind: usersFormPassword, user: user}
	case usersActionSudoAdd, usersActionSudoRemove:
		u.beginAction(usersAction{kind: option.kind, user: user})
	case usersActionSSHKey:
		u.form = usersForm{kind: usersFormSSHKey, user: user}
	}
}

// menuOptions returns the actions of the menu for the account. The
// sudo row flips with the group membership; a key needs a home folder.
func (u *Users) menuOptions() []usersMenuOption {
	options := []usersMenuOption{
		{kind: usersActionDelete, label: "Delete user", danger: true},
		{kind: usersActionPassword, label: "Change password"},
	}
	if u.inSudo(u.menuUser.Name) {
		options = append(options, usersMenuOption{
			kind: usersActionSudoRemove, label: "Remove from sudo group",
		})
	} else {
		options = append(options, usersMenuOption{
			kind: usersActionSudoAdd, label: "Add to sudo group",
		})
	}
	if u.menuUser.Home != "" {
		options = append(options, usersMenuOption{
			kind: usersActionSSHKey, label: "Set public SSH key",
		})
	}
	return options
}

// closeMenu drops the action menu.
func (u *Users) closeMenu() {
	u.menuOpen = false
	u.menuUser = sys.User{}
	u.menuCursor = 0
}

// beginAction opens the command window for an action and waits for the
// user to run it.
func (u *Users) beginAction(action usersAction) {
	u.action.begin(action.title(), action.argv(), action.input())
	u.current = action
	u.note, u.noteErr = "", nil
}

// closeAction drops the command window and keeps its result note.
func (u *Users) closeAction() {
	u.action.close()
	u.current = usersAction{}
}

// finishAction turns the end of the command into the note of the
// screen. The window stays open with the output; the list reloads.
func (u *Users) finishAction() {
	if u.action.err != nil {
		u.note, u.noteErr = "", fmt.Errorf("%s failed: %w", u.current.verb(), u.action.err)
		return
	}
	u.note, u.noteErr = u.current.done(), nil
}

// focusedUser returns the account under the cursor of the active tab.
func (u *Users) focusedUser() (sys.User, bool) {
	tab := &u.tabs[u.tab]
	if len(tab.users) == 0 {
		return sys.User{}, false
	}
	return tab.users[min(tab.cursor, len(tab.users)-1)], true
}

// inSudo reports whether the account belongs to the sudo group.
func (u *Users) inSudo(name string) bool { return u.sudo[name] }

// userExists reports whether an account with the login is known.
func (u *Users) userExists(login string) bool {
	for _, tab := range u.tabs {
		for _, user := range tab.users {
			if user.Name == login {
				return true
			}
		}
	}
	return false
}

// due reports whether the screen should reload at the tick time.
func (u *Users) due(at time.Time) bool {
	return u.refreshed.IsZero() || at.Sub(u.refreshed) >= usersRefreshEvery
}

// noteLines renders the result of the last action.
func (u *Users) noteLines() []view.Line {
	switch {
	case u.action.busy():
		return []view.Line{view.Faint(u.current.running())}
	case u.noteErr != nil:
		return []view.Line{view.Row(
			view.Span{Text: "✗ ", Style: view.StyleCritical},
			view.Span{Text: u.noteErr.Error(), Style: view.StyleCritical},
		)}
	case u.note != "":
		return []view.Line{view.OK("✓ " + u.note)}
	}
	return nil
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
		lines := []view.Line{
			u.tabRow(0, 0),
			view.Faint(u.emptyTabText()),
		}
		return view.New(append(lines, u.noteLines()...)...)
	}

	columns, rows := userColumnsSystem, systemUserTableRows(tab.users)
	if u.tab == usersTabRegular {
		columns = userColumnsRegular
		rows = regularUserTableRows(tab.users, u.sudo, u.sudoUnknown)
	}
	layout := layoutTable(columns, rows, width)
	bottom := u.noteLines()
	bodyHeight := height - 1 - layout.header - len(bottom)
	if bodyHeight < 1 {
		// No room for rows: show only the tab row and the notes.
		lines := []view.Line{u.tabRow(0, 0)}
		return view.New(append(lines, bottom...)...)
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
	lines = append(lines, bottom...)
	return view.New(lines...)
}

// tabRow renders the pinned tab row: every tab with its account count,
// and the hidden-row hints of the active tab.
func (u *Users) tabRow(above, below int) view.Line {
	return tabBar(
		[]string{usersTabName(0), usersTabName(1)},
		[]int{len(u.tabs[0].users), len(u.tabs[1].users)},
		u.tab, above, below,
	)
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

// userCells returns the shared cells of one account: name, uid, real
// name, and shell. Accounts without a real name show their home, and
// accounts that cannot log in show no shell.
func userCells(user sys.User) []tableCell {
	who := user.RealName
	if who == "" {
		who = user.Home
	}
	shell := user.Shell
	if base := path.Base(shell); base == "nologin" || base == "false" {
		shell = ""
	}
	return []tableCell{
		{text: user.Name, style: view.StyleText},
		{text: strconv.Itoa(user.UID), style: view.StyleFaint},
		{text: who, style: view.StyleText},
		{text: shell, style: view.StyleFaint},
	}
}

// regularUserTableRows turns the regular users into table rows with
// the sudo column. The cursor row gets no mark: the focused pane
// paints it as a selection bar instead.
func regularUserTableRows(users []sys.User, sudo map[string]bool, sudoUnknown bool) []tableRow {
	rows := make([]tableRow, len(users))
	for i, user := range users {
		cells := userCells(user)
		sudoCell := tableCell{text: "—", style: view.StyleFaint}
		switch {
		case sudoUnknown:
			sudoCell = tableCell{text: "?", style: view.StyleFaint}
		case sudo[user.Name]:
			sudoCell = tableCell{text: "yes", style: view.StyleOK}
		}
		rows[i] = tableRow{cells: []tableCell{cells[0], cells[1], cells[2], sudoCell, cells[3]}}
	}
	return rows
}

// systemUserTableRows turns the system users into table rows.
func systemUserTableRows(users []sys.User) []tableRow {
	rows := make([]tableRow, len(users))
	for i, user := range users {
		rows[i] = tableRow{cells: userCells(user)}
	}
	return rows
}

// title returns the window title of the action.
func (a usersAction) title() string {
	switch a.kind {
	case usersActionCreate:
		return "Create user " + a.login
	case usersActionDelete:
		return "Delete user " + a.user.Name
	case usersActionPassword:
		return "Change the password of " + a.user.Name
	case usersActionSudoAdd:
		return "Add " + a.user.Name + " to the sudo group"
	case usersActionSudoRemove:
		return "Remove " + a.user.Name + " from the sudo group"
	}
	return "Set the SSH key of " + a.user.Name
}

// verb names the action in one word, for the failure note.
func (a usersAction) verb() string {
	switch a.kind {
	case usersActionCreate:
		return "Create user"
	case usersActionDelete:
		return "Delete user"
	case usersActionPassword:
		return "Change password"
	case usersActionSudoAdd:
		return "Add to sudo"
	case usersActionSudoRemove:
		return "Remove from sudo"
	}
	return "Set SSH key"
}

// running returns the line of the running action.
func (a usersAction) running() string {
	switch a.kind {
	case usersActionCreate:
		return "Creating user " + a.login + "..."
	case usersActionDelete:
		return "Deleting user " + a.user.Name + "..."
	case usersActionPassword:
		return "Changing the password of " + a.user.Name + "..."
	case usersActionSudoAdd:
		return "Adding " + a.user.Name + " to the sudo group..."
	case usersActionSudoRemove:
		return "Removing " + a.user.Name + " from the sudo group..."
	}
	return "Setting the SSH key of " + a.user.Name + "..."
}

// done returns the result line of a finished action.
func (a usersAction) done() string {
	switch a.kind {
	case usersActionCreate:
		return "User " + a.login + " is created."
	case usersActionDelete:
		return "User " + a.user.Name + " is deleted."
	case usersActionPassword:
		return "The password of " + a.user.Name + " is changed."
	case usersActionSudoAdd:
		return a.user.Name + " can use sudo now."
	case usersActionSudoRemove:
		return a.user.Name + " cannot use sudo now."
	}
	return "The SSH key of " + a.user.Name + " is set."
}

// argv returns the command that runs the action.
func (a usersAction) argv() []string {
	switch a.kind {
	case usersActionCreate:
		return sys.CreateUserCommand(a.login, a.realName)
	case usersActionDelete:
		return sys.DeleteUserCommand(a.user.Name)
	case usersActionPassword:
		return sys.SetPasswordCommand()
	case usersActionSudoAdd:
		return sys.AddToSudoCommand(a.user.Name)
	case usersActionSudoRemove:
		return sys.RemoveFromSudoCommand(a.user.Name)
	}
	return sys.SetSSHKeyCommand(a.user.Name, a.user.GID, a.user.Home)
}

// input returns the hidden input of the action, "" for none.
func (a usersAction) input() string {
	switch a.kind {
	case usersActionCreate:
		return sys.SetPasswordInput(a.login, a.password)
	case usersActionPassword:
		return sys.SetPasswordInput(a.user.Name, a.password)
	case usersActionSSHKey:
		return sys.SetSSHKeyInput(a.key)
	}
	return ""
}
