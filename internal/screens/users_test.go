package screens

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cheatsnake/minitower/internal/pkg/textutil"
	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// errRunner blocks every command in screen tests.
type errRunner struct{}

func (errRunner) Run(context.Context, string, ...string) (string, error) {
	return "", errors.New("no system in tests")
}

func TestNewRow(t *testing.T) {
	row := NewRow(Deps{Run: errRunner{}})
	wantTitles := []string{
		"Security checklist", "SSH logins", "System & packages", "Ports & firewall",
		"Users", "Fail2ban", "Journal", "Services",
	}
	if len(row) != len(wantTitles) {
		t.Fatalf("got %d screens, want %d", len(row), len(wantTitles))
	}
	for i, want := range wantTitles {
		if row[i].Title() != want {
			t.Errorf("screen %d title = %q, want %q", i+1, row[i].Title(), want)
		}
	}
	if _, ok := row[0].(*Checklist); !ok {
		t.Error("screen 1 should be the live checklist screen")
	}
	if _, ok := row[1].(*SSH); !ok {
		t.Error("screen 2 should be the live SSH logins screen")
	}
	if _, ok := row[2].(*System); !ok {
		t.Error("screen 3 should be the live System & packages screen")
	}
	if _, ok := row[3].(*Ports); !ok {
		t.Error("screen 4 should be the live Ports & firewall screen")
	}
	if _, ok := row[4].(*Users); !ok {
		t.Error("screen 5 should be the live users screen")
	}
	if _, ok := row[5].(*Fail2ban); !ok {
		t.Error("screen 6 should be the live fail2ban screen")
	}
	if _, ok := row[6].(*Journal); !ok {
		t.Error("screen 7 should be the live journal screen")
	}
	if _, ok := row[7].(*Services); !ok {
		t.Error("screen 8 should be the live services screen")
	}
}

func TestPlaceholder(t *testing.T) {
	p := NewPlaceholder("T", view.Text("a"), view.Faint("b"))
	if p.Title() != "T" {
		t.Errorf("title = %q", p.Title())
	}
	next, cmd := p.Update(Input{Kind: InputDown})
	if next != Screen(p) || cmd != nil {
		t.Error("a placeholder should ignore updates")
	}
	frame := p.View(10, 10)
	if len(frame.Lines) != 2 || frame.Lines[1][0].Style != view.StyleFaint {
		t.Errorf("view = %+v", frame)
	}
}

func TestUsersInitLoads(t *testing.T) {
	u := NewUsers(errRunner{}, nil)
	cmd := u.Init()
	if cmd == nil {
		t.Fatal("Init should load the user list")
	}
	msg := cmd()
	loaded, ok := msg.(usersLoaded)
	if !ok {
		t.Fatalf("Init produced %T, want usersLoaded", msg)
	}
	if loaded.err == nil {
		t.Error("the failing runner should produce an error")
	}
}

func TestUsersUpdate(t *testing.T) {
	u := NewUsers(errRunner{}, nil)
	next, _ := u.Update(usersLoaded{
		users: []sys.User{
			{Name: "alice", UID: 1000},
			{Name: "bob", UID: 1001},
		},
	})
	u = next.(*Users)

	if _, cmd := u.Update(Input{Kind: InputDown}); cmd != nil {
		t.Error("moving the cursor should not load")
	}
	if u.tabs[usersTabRegular].cursor != 1 {
		t.Errorf("cursor = %d, want 1", u.tabs[usersTabRegular].cursor)
	}
	u.Update(Input{Kind: InputDown})
	if u.tabs[usersTabRegular].cursor != 1 {
		t.Errorf("cursor = %d, want it to stick at the last row", u.tabs[usersTabRegular].cursor)
	}
	u.Update(Input{Kind: InputUp})
	if u.tabs[usersTabRegular].cursor != 0 {
		t.Errorf("cursor = %d, want 0", u.tabs[usersTabRegular].cursor)
	}

	if _, cmd := u.Update(Input{Kind: InputRefresh}); cmd == nil {
		t.Error("refresh should start a new load")
	}

	// A tick inside the interval does nothing, a tick after it reloads.
	if _, cmd := u.Update(Tick{At: u.refreshed.Add(10 * time.Second)}); cmd != nil {
		t.Error("a tick inside the interval should not reload")
	}
	if _, cmd := u.Update(Tick{At: u.refreshed.Add(usersRefreshEvery + time.Second)}); cmd == nil {
		t.Error("a tick after the interval should reload")
	}
}

func TestUsersTabs(t *testing.T) {
	u := NewUsers(errRunner{}, nil)
	u.Update(usersLoaded{users: []sys.User{
		{Name: "root", UID: 0, Home: "/root", Shell: "/usr/bin/zsh"},
		{Name: "daemon", UID: 1, Shell: "/usr/sbin/nologin"},
		{Name: "alice", UID: 1000, Home: "/home/alice", Shell: "/bin/bash"},
		{Name: "bob", UID: 1001, Home: "/home/bob", Shell: "/bin/zsh"},
	}})

	// The default tab lists the regular users only, and the tab row
	// shows both counts.
	joined := frameText(u.View(40, 10))
	if !strings.Contains(joined, "alice") || strings.Contains(joined, "root") {
		t.Errorf("regular tab = %q", joined)
	}
	if !strings.Contains(joined, "Regular (2)") || !strings.Contains(joined, "System (2)") {
		t.Errorf("tab counts missing: %q", joined)
	}

	// Switch to the system tab: its accounts show instead.
	u.Update(Input{Kind: InputDown}) // regular cursor moves to bob
	u.Update(Input{Kind: InputRight})
	joined = frameText(u.View(40, 10))
	if !strings.Contains(joined, "root") || strings.Contains(joined, "alice") {
		t.Errorf("system tab = %q", joined)
	}

	// Switch back: each tab kept its cursor.
	u.Update(Input{Kind: InputLeft})
	if u.tabs[usersTabRegular].cursor != 1 || u.tabs[usersTabSystem].cursor != 0 {
		t.Errorf("cursors = %v, want each tab to keep its place", u.tabs)
	}

	// The tabs cycle in both directions.
	u.Update(Input{Kind: InputLeft})
	if u.tab != usersTabSystem {
		t.Errorf("tab = %d, want the system tab", u.tab)
	}
	u.Update(Input{Kind: InputRight})
	if u.tab != usersTabRegular {
		t.Errorf("tab = %d, want the regular tab", u.tab)
	}
}

func TestUsersEmptyTab(t *testing.T) {
	u := NewUsers(errRunner{}, nil)
	u.Update(usersLoaded{users: []sys.User{
		{Name: "root", UID: 0, Shell: "/usr/bin/zsh"},
	}})

	// The regular tab is empty on a root-only machine.
	joined := frameText(u.View(40, 10))
	if !strings.Contains(joined, "No regular users.") || !strings.Contains(joined, "Regular (0)") {
		t.Errorf("empty regular tab = %q", joined)
	}

	// The system tab lists the account.
	u.Update(Input{Kind: InputRight})
	joined = frameText(u.View(40, 10))
	if !strings.Contains(joined, "root") || !strings.Contains(joined, "System (1)") {
		t.Errorf("system tab = %q", joined)
	}
}

func TestUsersCursorClampedAfterLoad(t *testing.T) {
	u := NewUsers(errRunner{}, nil)
	first := make([]sys.User, 5)
	for i := range first {
		first[i] = sys.User{Name: fmt.Sprintf("user%d", i), UID: 1000 + i}
	}
	u.Update(usersLoaded{users: first})
	for range 5 {
		u.Update(Input{Kind: InputDown})
	}
	if u.tabs[usersTabRegular].cursor != 4 {
		t.Fatalf("cursor = %d, want 4", u.tabs[usersTabRegular].cursor)
	}
	u.Update(usersLoaded{users: []sys.User{{Name: "alice", UID: 1000}}})
	if u.tabs[usersTabRegular].cursor != 0 {
		t.Errorf("cursor = %d, want a clamp after the list shrank", u.tabs[usersTabRegular].cursor)
	}

	// The system tab clamps too: fill it, move its cursor, shrink it.
	u.Update(usersLoaded{users: []sys.User{
		{Name: "root", UID: 0},
		{Name: "daemon", UID: 1},
		{Name: "www", UID: 33},
	}})
	u.Update(Input{Kind: InputRight}) // system tab
	for range 3 {
		u.Update(Input{Kind: InputDown})
	}
	if u.tabs[usersTabSystem].cursor != 2 {
		t.Fatalf("system cursor = %d, want 2", u.tabs[usersTabSystem].cursor)
	}
	u.Update(usersLoaded{users: []sys.User{{Name: "root", UID: 0}}})
	if u.tabs[usersTabSystem].cursor != 0 {
		t.Errorf("system cursor = %d, want a clamp after the list shrank", u.tabs[usersTabSystem].cursor)
	}
}

func TestUsersView(t *testing.T) {
	u := NewUsers(errRunner{}, nil)

	// Loading state.
	frame := u.View(40, 10)
	if len(frame.Lines) != 1 || frame.Lines[0][0].Style != view.StyleFaint {
		t.Fatalf("loading view = %+v", frame)
	}

	// Error state.
	u.Update(usersLoaded{err: errors.New("boom")})
	frame = u.View(40, 10)
	if frame.Lines[0][0].Style != view.StyleCritical {
		t.Errorf("error view style = %v, want critical", frame.Lines[0][0].Style)
	}

	// Data state: the regular tab lists the login accounts.
	u.Update(usersLoaded{users: []sys.User{
		{Name: "alice", UID: 1000, RealName: "Alice", Home: "/home/alice", Shell: "/bin/bash"},
	}})
	frame = u.View(40, 10)
	joined := frameText(frame)
	if !strings.Contains(joined, "alice") || !strings.Contains(joined, "Regular (1)") {
		t.Errorf("view does not show the row: %q", joined)
	}
}

func TestUsersTableView(t *testing.T) {
	u := NewUsers(errRunner{}, nil)
	u.Update(usersLoaded{users: []sys.User{
		{Name: "alice", UID: 1000, RealName: "Alice Smith", Home: "/home/alice", Shell: "/bin/zsh"},
		{Name: "bob", UID: 1001, RealName: "Bob", Home: "/home/bob", Shell: "/bin/bash"},
	}})
	frame := u.View(80, 24)
	if len(frame.Lines) != 4 {
		t.Fatalf("lines = %d, want tab row + title row + two rows", len(frame.Lines))
	}

	// The tab row leads: both tabs are solid chips, the active one on
	// the selected background with a mark, and both show their counts.
	tabs := frame.Lines[0]
	if tabs[0].Text != " Regular (2) " || tabs[0].Style != view.StyleTabActive {
		t.Errorf("active tab = %+v", tabs[0])
	}
	if tabs[1].Text != " " || tabs[1].Style != view.StyleFaint {
		t.Errorf("tab gap = %+v", tabs[1])
	}
	if tabs[2].Text != " System (0) " || tabs[2].Style != view.StyleTab {
		t.Errorf("inactive tab = %+v", tabs[2])
	}

	// The full cell content is there, and the titles are on top.
	joined := frameText(frame)
	for _, want := range []string{
		"NAME", "UID", "REAL NAME", "SHELL",
		"alice", "bob", "Alice Smith", "/bin/zsh",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q: %q", want, joined)
		}
	}

	// Every table line has the same span widths, so the columns align.
	header := frame.Lines[1]
	for li, line := range frame.Lines[1:] {
		if len(line) != len(header) {
			t.Fatalf("table line %d has %d spans, want %d", li+1, len(line), len(header))
		}
		for i, span := range line {
			if textutil.RuneLen(span.Text) != textutil.RuneLen(header[i].Text) {
				t.Errorf("line %d span %d width = %d, want %d",
					li+1, i, textutil.RuneLen(span.Text), textutil.RuneLen(header[i].Text))
			}
		}
	}

	// The columns never touch: a two-cell gap separates them.
	for _, at := range []int{2, 4, 6} {
		if header[at].Text != "  " {
			t.Errorf("gap span %d = %q, want two spaces", at, header[at].Text)
		}
	}

	// Without the focus the table shows no cursor mark at all: the
	// focused pane paints the cursor row as a selection bar.
	if frame.Lines[2][0].Text != " " || frame.Lines[2][0].Style != view.StyleText {
		t.Errorf("cursor mark = %+v, want a plain blank", frame.Lines[2][0])
	}
	if frame.Lines[2][1].Style != view.StyleText || strings.TrimSpace(frame.Lines[2][1].Text) != "alice" {
		t.Errorf("cursor name = %+v, want the plain name", frame.Lines[2][1])
	}
}

func TestUsersHidesNoLoginShells(t *testing.T) {
	rows := systemUserTableRows([]sys.User{
		{Name: "bin", Shell: "/usr/sbin/nologin"},
		{Name: "arch", Shell: "/usr/bin/nologin"},
		{Name: "sync", Shell: "/bin/false"},
		{Name: "root", Shell: "/usr/bin/zsh"},
	})
	for _, row := range rows[:3] {
		if row.cells[3].text != "" {
			t.Errorf("shell %q should be blank", row.cells[3].text)
		}
	}
	if rows[3].cells[3].text != "/usr/bin/zsh" {
		t.Errorf("a login shell should show: %q", rows[3].cells[3].text)
	}
}

func TestUsersScrollsToCursor(t *testing.T) {
	users := make([]sys.User, 20)
	for i := range users {
		users[i] = sys.User{Name: fmt.Sprintf("user%02d", i), UID: 1000 + i}
	}
	u := NewUsers(errRunner{}, nil)
	u.Update(usersLoaded{users: users})

	// A small pane shows four rows; the view fills exactly the pane.
	frame := u.View(40, 6)
	if len(frame.Lines) != 6 {
		t.Fatalf("lines = %d, want the full pane height 6", len(frame.Lines))
	}
	joined := frameText(frame)
	if !strings.Contains(joined, "user00") || strings.Contains(joined, "user04") {
		t.Errorf("top view = %q", joined)
	}

	// Move to the last row: the view scrolls with the cursor, and the
	// count line reports the hidden rows.
	for range 19 {
		u.Update(Input{Kind: InputDown})
	}
	frame = u.View(40, 6)
	joined = frameText(frame)
	if !strings.Contains(joined, "user19") || strings.Contains(joined, "user00") {
		t.Errorf("bottom view = %q", joined)
	}
	if !strings.Contains(joined, "16 above") {
		t.Errorf("count line hides the scroll state: %q", joined)
	}

	// Move back to the first row: the view scrolls up again.
	for range 19 {
		u.Update(Input{Kind: InputUp})
	}
	frame = u.View(40, 6)
	joined = frameText(frame)
	if !strings.Contains(joined, "user00") || !strings.Contains(joined, "16 below") {
		t.Errorf("top view after scrolling up = %q", joined)
	}
}

func TestUsersTableNarrowPane(t *testing.T) {
	u := NewUsers(errRunner{}, nil)
	u.Update(usersLoaded{users: []sys.User{
		{Name: "verylongusername", UID: 1000, RealName: "Alice Smith", Home: "/home/alice", Shell: "/usr/local/bin/fish"},
	}})

	// A narrow pane keeps every value: the columns shrink and the wide
	// cells wrap. The sudo column takes its own share of the width.
	frame := u.View(30, 24)
	joined := frameText(frame)
	for _, want := range []string{
		"very", "long", "user", "name",
		"Alic", "e", "Smit", "h",
		"/usr/", "local", "/bin/", "fish",
		"SUDO", "—",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("narrow view lost %q: %q", want, joined)
		}
	}

	// Every line fits the pane.
	for li, line := range frame.Lines {
		total := 0
		for _, span := range line {
			total += textutil.RuneLen(span.Text)
		}
		if total > 30 {
			t.Errorf("line %d is %d cells wide, want at most 30", li, total)
		}
	}
}

// usersRunner answers the user list and the sudo group: alice has
// sudo, bob does not.
func usersRunner() *stubRunner {
	return &stubRunner{answers: map[string]stubResult{
		"getent passwd": {out: "root:x:0:0:root:/root:/bin/bash\n" +
			"alice:x:1000:1000:Alice Smith:/home/alice:/bin/bash\n" +
			"bob:x:1001:1001:Bob:/home/bob:/bin/bash\n"},
		"getent group sudo": {out: "sudo:x:27:alice\n"},
	}}
}

// loadedUsers returns a users screen with the fixture read applied.
func loadedUsers(t *testing.T, act sys.Streamer) *Users {
	t.Helper()
	u := NewUsers(usersRunner(), act)
	u.Update(u.Init()())
	return u
}

// menuLabels returns the option labels of a menu window.
func menuLabels(menu MenuView) []string {
	labels := make([]string, len(menu.Options))
	for i, option := range menu.Options {
		labels[i] = option.Label
	}
	return labels
}

// typeUserText types one string into the open form as runes.
func typeUserText(u *Users, text string) {
	for _, r := range text {
		u.Update(Input{Kind: InputRune, Rune: r})
	}
}

// runUsersWindow starts the pending command, feeds every event back,
// and runs the reload that follows the end.
func runUsersWindow(t *testing.T, u *Users) {
	t.Helper()
	window, ok := u.ActionView()
	if !ok || window.State != ActionPending {
		t.Fatalf("window = %+v, want a pending one", window)
	}
	_, cmd := u.Update(Input{Kind: InputSelect})
	if cmd == nil {
		t.Fatal("enter on a pending window should start the command")
	}
	for range 1000 {
		msg, ok := cmd().(actionEventMsg)
		if !ok {
			t.Fatalf("the stream produced %T, want actionEventMsg", msg)
		}
		_, next := u.Update(msg)
		if msg.event.Done {
			if next != nil {
				u.Update(next())
			}
			return
		}
		if next == nil {
			t.Fatal("the stream stopped before its end")
		}
		cmd = next
	}
	t.Fatal("the action did not end")
}

// inputStreamStub records the hidden input of every command it runs.
type inputStreamStub struct {
	streamStub
	inputs []string
}

// StreamInput implements sys.InputStreamer.
func (s *inputStreamStub) StreamInput(ctx context.Context, input string, out func(string), name string, args ...string) error {
	s.inputs = append(s.inputs, input)
	return s.Stream(ctx, out, name, args...)
}

func TestUsersSudoColumn(t *testing.T) {
	u := loadedUsers(t, nil)
	joined := frameText(u.View(80, 24))
	if !strings.Contains(joined, "SUDO") {
		t.Errorf("view lost the sudo column: %q", joined)
	}

	rows := regularUserTableRows(u.tabs[usersTabRegular].users, u.sudo, u.sudoUnknown)
	if len(rows) != 2 {
		t.Fatalf("rows = %d, want 2", len(rows))
	}
	if rows[0].cells[3].text != "yes" || rows[1].cells[3].text != "—" {
		t.Errorf("sudo cells = %q, %q, want yes and a dash",
			rows[0].cells[3].text, rows[1].cells[3].text)
	}
	if !frameHasStyle(u.View(80, 24), view.StyleOK) {
		t.Error("the sudo member should read in the ok style")
	}

	// The system tab has no sudo column.
	u.Update(Input{Kind: InputRight})
	if strings.Contains(frameText(u.View(80, 24)), "SUDO") {
		t.Error("the system tab should show no sudo column")
	}
}

func TestUsersSudoUnknown(t *testing.T) {
	run := &stubRunner{answers: map[string]stubResult{
		"getent passwd": {out: "alice:x:1000:1000:Alice:/home/alice:/bin/bash\n"},
		"getent group sudo": {
			err: fmt.Errorf("getent: %w", exec.ErrNotFound),
		},
	}}
	u := NewUsers(run, nil)
	u.Update(u.Init()())
	if !u.sudoUnknown {
		t.Fatal("a missing getent should leave the sudo state unknown")
	}
	rows := regularUserTableRows(u.tabs[usersTabRegular].users, u.sudo, true)
	if rows[0].cells[3].text != "?" {
		t.Errorf("sudo cell = %q, want a question mark", rows[0].cells[3].text)
	}
}

func TestUsersTitleHint(t *testing.T) {
	u := loadedUsers(t, nil)
	if got := u.TitleHint(); got != "n new user" {
		t.Errorf("regular hint = %q, want the create key", got)
	}
	u.Update(Input{Kind: InputRight})
	if got := u.TitleHint(); got != "" {
		t.Errorf("system hint = %q, want none", got)
	}
}

func TestUsersCreateForm(t *testing.T) {
	u := loadedUsers(t, &streamStub{})
	u.Update(Input{Kind: InputRune, Rune: 'n'})
	form, ok := u.FormView()
	if !ok || form.Title != "Create a new user" || len(form.Fields) != 3 {
		t.Fatalf("form = %+v, open = %v", form, ok)
	}

	// Fill the form: login, a real name with a space, and a password.
	typeUserText(u, "carol")
	u.Update(Input{Kind: InputDown})
	typeUserText(u, "Carol Jones")
	u.Update(Input{Kind: InputBackspace})
	u.Update(Input{Kind: InputDown})
	typeUserText(u, "s3cret!")
	form, _ = u.FormView()
	if form.Fields[0].Value != "carol" || form.Fields[1].Value != "Carol Jone" ||
		form.Fields[2].Value != "s3cret!" {
		t.Errorf("fields = %+v", form.Fields)
	}
	if !form.Fields[2].Secret || form.Fields[0].Secret {
		t.Errorf("secret flags = %+v", form.Fields)
	}

	// Submit opens the pending command window without running it.
	u.Update(Input{Kind: InputSelect})
	if _, ok := u.FormView(); ok {
		t.Error("submit should close the form")
	}
	action, ok := u.ActionView()
	if !ok || action.State != ActionPending {
		t.Fatalf("action = %+v, open = %v", action, ok)
	}
	if !strings.Contains(action.Command, "useradd") ||
		!strings.Contains(action.Command, "chpasswd") {
		t.Errorf("command = %q, want the create and password commands", action.Command)
	}
	if !action.HiddenInput {
		t.Error("the create action should send hidden input")
	}

	// Esc drops the pending window without running it.
	u.Update(Input{Kind: InputBack})
	if _, ok := u.ActionView(); ok {
		t.Error("esc on a pending window should drop it")
	}
}

func TestUsersCreateFormValidation(t *testing.T) {
	u := loadedUsers(t, nil)
	u.Update(Input{Kind: InputRune, Rune: 'n'})
	u.Update(Input{Kind: InputSelect}) // an empty login
	form, _ := u.FormView()
	if form.Err == "" || form.Cursor != 0 {
		t.Errorf("empty login: err = %q, cursor = %d", form.Err, form.Cursor)
	}

	// An existing account is refused.
	typeUserText(u, "alice")
	u.Update(Input{Kind: InputSelect})
	form, _ = u.FormView()
	if !strings.Contains(form.Err, "already exists") {
		t.Errorf("existing login: err = %q", form.Err)
	}

	// A valid login without a password is refused.
	for range 5 {
		u.Update(Input{Kind: InputBackspace})
	}
	typeUserText(u, "carol")
	u.Update(Input{Kind: InputSelect})
	form, _ = u.FormView()
	if form.Err != "Enter a password." || form.Cursor != 2 {
		t.Errorf("empty password: err = %q, cursor = %d", form.Err, form.Cursor)
	}
	if _, ok := u.ActionView(); ok {
		t.Error("a broken form should not open a command window")
	}

	// Esc closes the form and drops the values.
	u.Update(Input{Kind: InputBack})
	if _, ok := u.FormView(); ok {
		t.Error("esc should close the form")
	}
	u.Update(Input{Kind: InputRune, Rune: 'n'})
	form, _ = u.FormView()
	if form.Fields[0].Value != "" {
		t.Errorf("the reopened form kept a value: %+v", form.Fields)
	}
}

func TestUsersMenu(t *testing.T) {
	u := loadedUsers(t, nil)
	u.Update(Input{Kind: InputSelect}) // alice
	menu, ok := u.MenuView()
	if !ok || menu.Title != "User alice" {
		t.Fatalf("menu = %+v, open = %v", menu, ok)
	}
	want := []string{"Delete user", "Change password", "Remove from sudo group", "Set public SSH key"}
	if got := menuLabels(menu); !slices.Equal(got, want) {
		t.Errorf("options = %v, want %v", got, want)
	}
	if !menu.Options[0].Danger {
		t.Error("the delete action should read as a danger")
	}
	u.Update(Input{Kind: InputBack})
	if _, ok := u.MenuView(); ok {
		t.Error("esc should close the menu")
	}

	// bob is not in sudo, so his menu offers the add action.
	u.Update(Input{Kind: InputDown})
	u.Update(Input{Kind: InputSelect})
	menu, _ = u.MenuView()
	want = []string{"Delete user", "Change password", "Add to sudo group", "Set public SSH key"}
	if got := menuLabels(menu); !slices.Equal(got, want) {
		t.Errorf("bob options = %v, want %v", got, want)
	}
}

func TestUsersMenuSudoActions(t *testing.T) {
	u := loadedUsers(t, nil)
	u.Update(Input{Kind: InputSelect})
	u.Update(Input{Kind: InputDown})
	u.Update(Input{Kind: InputDown}) // Remove from sudo group
	u.Update(Input{Kind: InputSelect})
	if _, ok := u.MenuView(); ok {
		t.Error("running an action should close the menu")
	}
	action, ok := u.ActionView()
	if !ok || action.Command != "gpasswd --delete alice sudo" {
		t.Errorf("action = %+v", action)
	}

	// bob gets the add command.
	u.Update(Input{Kind: InputBack})
	u.Update(Input{Kind: InputDown})
	u.Update(Input{Kind: InputSelect})
	u.Update(Input{Kind: InputDown})
	u.Update(Input{Kind: InputDown}) // Add to sudo group
	u.Update(Input{Kind: InputSelect})
	action, _ = u.ActionView()
	if action.Command != "usermod --append --groups sudo bob" {
		t.Errorf("add command = %q", action.Command)
	}
}

func TestUsersMenuDelete(t *testing.T) {
	u := loadedUsers(t, nil)
	u.Update(Input{Kind: InputDown})   // bob
	u.Update(Input{Kind: InputSelect}) // menu
	u.Update(Input{Kind: InputSelect}) // Delete user
	action, ok := u.ActionView()
	if !ok || action.State != ActionPending || action.Command != "userdel --remove bob" {
		t.Fatalf("action = %+v, open = %v", action, ok)
	}
	if action.HiddenInput {
		t.Error("a delete sends no hidden input")
	}
}

func TestUsersMenuPasswordForm(t *testing.T) {
	u := loadedUsers(t, nil)
	u.Update(Input{Kind: InputSelect}) // alice menu
	u.Update(Input{Kind: InputDown})   // Change password
	u.Update(Input{Kind: InputSelect})
	form, ok := u.FormView()
	if !ok || form.Title != "New password for alice" || len(form.Fields) != 1 {
		t.Fatalf("form = %+v, open = %v", form, ok)
	}
	if !form.Fields[0].Secret {
		t.Error("the password field should be secret")
	}
	typeUserText(u, "hunter2")
	u.Update(Input{Kind: InputSelect})
	action, ok := u.ActionView()
	if !ok || action.Command != "chpasswd" || !action.HiddenInput {
		t.Errorf("action = %+v, open = %v", action, ok)
	}
}

func TestUsersMenuSSHKeyForm(t *testing.T) {
	u := loadedUsers(t, nil)
	u.Update(Input{Kind: InputSelect}) // alice menu
	for range 3 {
		u.Update(Input{Kind: InputDown}) // Set public SSH key
	}
	u.Update(Input{Kind: InputSelect})
	form, ok := u.FormView()
	if !ok || form.Title != "Public SSH key for alice" || len(form.Fields) != 1 {
		t.Fatalf("form = %+v, open = %v", form, ok)
	}
	typeUserText(u, "ssh-ed25519 AAAAC3Nza alice@laptop")
	u.Update(Input{Kind: InputSelect})
	action, ok := u.ActionView()
	if !ok || !action.HiddenInput ||
		!strings.Contains(action.Command, "authorized_keys") {
		t.Errorf("action = %+v, open = %v", action, ok)
	}
}

func TestUsersDeleteActionRuns(t *testing.T) {
	run := usersRunner()
	act := &streamStub{lines: []string{"removing"}}
	u := NewUsers(run, act)
	u.Update(u.Init()())
	u.Update(Input{Kind: InputDown})   // bob
	u.Update(Input{Kind: InputSelect}) // menu
	u.Update(Input{Kind: InputSelect}) // Delete user
	runUsersWindow(t, u)

	if !slices.Contains(act.commands, "userdel --remove bob") {
		t.Errorf("commands = %v", act.commands)
	}
	if u.note != "User bob is deleted." || u.noteErr != nil {
		t.Errorf("note = %q, err = %v", u.note, u.noteErr)
	}
	reads := 0
	for _, command := range run.commands {
		if command == "getent passwd" {
			reads++
		}
	}
	if reads != 2 {
		t.Errorf("getent passwd reads = %d, want the load and the reload", reads)
	}

	// The result window stays open until the user closes it.
	action, ok := u.ActionView()
	if !ok || action.State != ActionDone {
		t.Fatalf("window after the end = %+v, open = %v", action, ok)
	}
	u.Update(Input{Kind: InputSelect})
	if _, ok := u.ActionView(); ok {
		t.Error("enter on the result should close the window")
	}
}

func TestUsersPasswordSendsHiddenInput(t *testing.T) {
	act := &inputStreamStub{}
	u := NewUsers(usersRunner(), act)
	u.Update(u.Init()())
	u.Update(Input{Kind: InputSelect}) // alice menu
	u.Update(Input{Kind: InputDown})   // Change password
	u.Update(Input{Kind: InputSelect})
	typeUserText(u, "hunter2")
	u.Update(Input{Kind: InputSelect}) // submit
	runUsersWindow(t, u)

	if !slices.Equal(act.inputs, []string{"alice:hunter2\n"}) {
		t.Errorf("inputs = %q, want the password line", act.inputs)
	}
	if u.note != "The password of alice is changed." {
		t.Errorf("note = %q", u.note)
	}
}

func TestUsersActionFailureKeepsTheReason(t *testing.T) {
	act := &streamStub{lines: []string{"userdel: user bob is currently used"}, err: errors.New("exit status 8")}
	u := loadedUsers(t, act)
	u.Update(Input{Kind: InputDown})
	u.Update(Input{Kind: InputSelect})
	u.Update(Input{Kind: InputSelect}) // Delete user
	runUsersWindow(t, u)
	if u.noteErr == nil || !strings.Contains(u.noteErr.Error(), "Delete user failed") {
		t.Errorf("noteErr = %v, want the action and the reason", u.noteErr)
	}
}

func TestUsersSystemTabReadOnly(t *testing.T) {
	u := loadedUsers(t, nil)
	u.Update(Input{Kind: InputRight})
	u.Update(Input{Kind: InputSelect})
	if _, ok := u.MenuView(); ok {
		t.Error("the system tab should open no action menu")
	}
	u.Update(Input{Kind: InputRune, Rune: 'n'})
	if _, ok := u.FormView(); ok {
		t.Error("the system tab should open no create form")
	}
}

func TestUsersMenuHidesTheKeyWithoutHome(t *testing.T) {
	u := NewUsers(errRunner{}, nil)
	u.Update(usersLoaded{users: []sys.User{{Name: "alice", UID: 1000}}})
	u.Update(Input{Kind: InputSelect})
	menu, _ := u.MenuView()
	for _, label := range menuLabels(menu) {
		if label == "Set public SSH key" {
			t.Error("an account without a home needs no key action")
		}
	}
}

// frameText joins all span texts of a frame for test assertions.
func frameText(f view.Frame) string {
	var b strings.Builder
	for _, line := range f.Lines {
		for _, span := range line {
			b.WriteString(span.Text)
		}
	}
	return b.String()
}

// TestUsersSelectionBar checks the cursor row bar of the users table.
func TestUsersSelectionBar(t *testing.T) {
	u := NewUsers(errRunner{}, nil)
	u.Update(usersLoaded{users: []sys.User{{Name: "alice", UID: 1000}}})

	// Without the focus the table shows no cursor mark at all.
	frame := u.View(40, 24)
	for _, line := range frame.Lines[2:] {
		for _, span := range line {
			if span.Style == view.StyleSelected || span.Style == view.StyleAccent {
				t.Fatalf("unfocused table shows a cursor mark: %+v", span)
			}
		}
	}

	// The focused pane paints the cursor row as one full-width bar.
	u.Update(Focus{On: true})
	frame = u.View(40, 24)
	line := frame.Lines[2]
	if len(line) != 1 || line[0].Style != view.StyleSelected {
		t.Fatalf("cursor row = %+v, want one selected span", line)
	}
	if textutil.RuneLen(line[0].Text) != 40 {
		t.Errorf("bar = %d cells, want the full pane width", textutil.RuneLen(line[0].Text))
	}
	if !strings.Contains(line[0].Text, "alice") {
		t.Errorf("bar lost the user name: %q", line[0].Text)
	}

	// The focus leaves: the bar goes away and the row turns plain.
	u.Update(Focus{On: false})
	frame = u.View(40, 24)
	for _, line := range frame.Lines[2:] {
		for _, span := range line {
			if span.Style == view.StyleSelected {
				t.Fatalf("the bar stayed without the focus: %+v", span)
			}
		}
	}
}
