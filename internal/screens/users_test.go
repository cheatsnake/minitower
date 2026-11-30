package screens

import (
	"context"
	"errors"
	"fmt"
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
	u := NewUsers(errRunner{})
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
	u := NewUsers(errRunner{})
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
	u := NewUsers(errRunner{})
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
	u := NewUsers(errRunner{})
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
	u := NewUsers(errRunner{})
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
	u := NewUsers(errRunner{})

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
	u := NewUsers(errRunner{})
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
	rows := userTableRows([]sys.User{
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
	u := NewUsers(errRunner{})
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
	u := NewUsers(errRunner{})
	u.Update(usersLoaded{users: []sys.User{
		{Name: "verylongusername", UID: 1000, RealName: "Alice Smith", Home: "/home/alice", Shell: "/usr/local/bin/fish"},
	}})

	// A narrow pane keeps every value: the columns shrink and the wide
	// cells wrap.
	frame := u.View(30, 24)
	joined := frameText(frame)
	for _, want := range []string{"verylo", "nguser", "Alice", "Smith", "/usr/lo", "cal/bin", "/fish"} {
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
	u := NewUsers(errRunner{})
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
