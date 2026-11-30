package screens

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cheatsnake/minitower/internal/pkg/textutil"
	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

const osReleaseFixture = `PRETTY_NAME="Ubuntu 26.04.1 LTS"
NAME="Ubuntu"
VERSION_ID="26.04"
ID=ubuntu
`

const needrestartRestartFixture = `NEEDRESTART-VER: 3.11
NEEDRESTART-KCUR: 6.1.0-18-amd64
NEEDRESTART-KEXP: 6.1.0-19-amd64
NEEDRESTART-KSTA: 3
NEEDRESTART-SVC: ssh.service
NEEDRESTART-SVC: nginx.service
`

const needrestartServicesFixture = `NEEDRESTART-VER: 3.11
NEEDRESTART-KCUR: 6.1.0-19-amd64
NEEDRESTART-KEXP: 6.1.0-19-amd64
NEEDRESTART-KSTA: 1
NEEDRESTART-SVC: ssh.service
NEEDRESTART-SVC: nginx.service
`

const needrestartCleanFixture = `NEEDRESTART-VER: 3.11
NEEDRESTART-KCUR: 6.1.0-19-amd64
NEEDRESTART-KEXP: 6.1.0-19-amd64
NEEDRESTART-KSTA: 1
`

const aptListFixture = `Listing...
libssl3/stable-security 3.0.15-1~deb12u1 amd64 [upgradable from: 3.0.13-2]
curl/noble-updates 8.5.0-2ubuntu10 amd64 [upgradable from: 8.5.0-2ubuntu1]
`

const packageRunCommand = "apt-get install --yes -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold libssl3 curl"

// systemRunner answers every read of the system screen.
func systemRunner(needReader, apt string) *stubRunner {
	return &stubRunner{answers: map[string]stubResult{
		"cat /etc/os-release":   {out: osReleaseFixture},
		"needrestart -b":        {out: needReader},
		"apt list --upgradable": {out: apt},
	}}
}

// fakeLists is a fake package list record: it answers one canned date
// and keeps every mark.
type fakeLists struct {
	at     time.Time
	known  bool
	marked []time.Time
}

// Last implements sys.ListsRecorder.
func (f *fakeLists) Last() (time.Time, bool) { return f.at, f.known }

// Mark implements sys.ListsRecorder.
func (f *fakeLists) Mark(at time.Time) {
	f.marked = append(f.marked, at)
	f.at, f.known = at, true
}

// testLists returns a record with a fresh package list date.
func testLists() *fakeLists {
	return &fakeLists{at: time.Now().Add(-time.Hour), known: true}
}

// streamStub is a fake action runner: it records every command and
// replays one canned result.
type streamStub struct {
	lines    []string
	err      error
	commands []string
}

// Stream implements sys.Streamer.
func (s *streamStub) Stream(ctx context.Context, out func(string), name string, args ...string) error {
	s.commands = append(s.commands, strings.TrimSpace(name+" "+strings.Join(args, " ")))
	for _, line := range s.lines {
		out(line)
	}
	return s.err
}

// fakeEOL answers every lookup with one canned result and records
// the ask.
type fakeEOL struct {
	date    time.Time
	known   bool
	lookups int
	product string
	version string
}

// Lookup implements sys.EOLResolver.
func (f *fakeEOL) Lookup(ctx context.Context, product, versionID string) (time.Time, bool) {
	f.lookups++
	f.product = product
	f.version = versionID
	return f.date, f.known
}

// testEOL returns a resolver with a far away support end.
func testEOL() *fakeEOL {
	return &fakeEOL{date: time.Date(2031, time.May, 29, 0, 0, 0, 0, time.UTC), known: true}
}

// loadedSystem returns a screen with the state of one read applied.
func loadedSystem(t *testing.T, needReader, apt string, act sys.Streamer) *System {
	t.Helper()
	s := NewSystem(systemRunner(needReader, apt), act, testEOL(), testLists())
	s.Update(s.Init()())
	return s
}

// cursorTo walks the cursor down to the first row of a kind.
func cursorTo(t *testing.T, s *System, kind systemRowKind) {
	t.Helper()
	for range 32 {
		if row, ok := s.focusedRow(); ok && row.kind == kind {
			return
		}
		s.Update(Input{Kind: InputDown})
	}
	t.Fatalf("the cursor never reached a %v row", kind)
}

// openWindow presses enter on the focused row and returns the opened
// command window.
func openWindow(t *testing.T, s *System) ActionView {
	t.Helper()
	s.Update(Input{Kind: InputSelect})
	action, ok := s.ActionView()
	if !ok {
		t.Fatal("enter should open the command window")
	}
	return action
}

// startWindow confirms the pending window and returns the first
// stream wait.
func startWindow(t *testing.T, s *System) Cmd {
	t.Helper()
	action, ok := s.ActionView()
	if !ok || action.State != ActionPending {
		t.Fatalf("window = %+v, want a pending one", action)
	}
	_, cmd := s.Update(Input{Kind: InputSelect})
	if cmd == nil {
		t.Fatal("enter on a pending window should start the command")
	}
	return cmd
}

// runWindow starts the pending command, feeds every event back to the
// screen, and runs the reload that follows the end.
func runWindow(t *testing.T, s *System) {
	t.Helper()
	cmd := startWindow(t, s)
	for range 1000 {
		msg, ok := cmd().(actionEventMsg)
		if !ok {
			t.Fatalf("the stream produced %T, want actionEventMsg", msg)
		}
		_, next := s.Update(msg)
		if msg.event.Done {
			if next != nil {
				s.Update(next())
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

// TestSystemInitLoads runs the load command and checks what it
// reads, including the support-end lookup.
func TestSystemInitLoads(t *testing.T) {
	eol := testEOL()
	s := NewSystem(systemRunner(needrestartCleanFixture, aptListFixture), nil, eol, nil)
	cmd := s.Init()
	if cmd == nil {
		t.Fatal("Init should load the system state")
	}
	msg := cmd()
	loaded, ok := msg.(systemLoaded)
	if !ok {
		t.Fatalf("Init produced %T, want systemLoaded", msg)
	}
	if loaded.infoErr != nil || loaded.info.ID != "ubuntu" {
		t.Errorf("info = %+v, err = %v", loaded.info, loaded.infoErr)
	}
	if !loaded.eolKnown || !loaded.eolDate.Equal(eol.date) {
		t.Errorf("eol date = %v, known = %v", loaded.eolDate, loaded.eolKnown)
	}
	if eol.lookups != 1 || eol.product != "ubuntu" || eol.version != "26.04" {
		t.Errorf("lookup calls = %d for %q %q", eol.lookups, eol.product, eol.version)
	}
	if loaded.restartErr != nil || loaded.restart.Restart {
		t.Errorf("restart = %+v, err = %v", loaded.restart, loaded.restartErr)
	}
	if len(loaded.updates) != 2 || !loaded.updates[0].Security {
		t.Fatalf("updates = %+v", loaded.updates)
	}
	if loaded.updates[0].From != "3.0.13-2" || loaded.updates[0].Version != "3.0.15-1~deb12u1" {
		t.Errorf("libssl3 versions = %q -> %q", loaded.updates[0].From, loaded.updates[0].Version)
	}
}

// TestSystemCollapsedByDefault checks that both lists start closed
// and only their summary lines show.
func TestSystemCollapsedByDefault(t *testing.T) {
	s := loadedSystem(t, needrestartServicesFixture, aptListFixture, nil)
	joined := frameText(s.View(80, 24))
	for _, want := range []string{
		"▸ △ 2 packages can be upgraded (1 security).",
		"▸ △ Some services need a restart (2).",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("collapsed view lost %q: %q", want, joined)
		}
	}
	for _, hide := range []string{"PACKAGE", "CURRENT", "libssl3", "SERVICE", "ssh.service"} {
		if strings.Contains(joined, hide) {
			t.Errorf("collapsed view should hide %q: %q", hide, joined)
		}
	}
}

// TestSystemExpandAndCollapse opens a section with right, walks its
// rows, and closes it with left.
func TestSystemExpandAndCollapse(t *testing.T) {
	s := loadedSystem(t, needrestartServicesFixture, aptListFixture, nil)

	cursorTo(t, s, rowPackagesHeader)
	s.Update(Input{Kind: InputRight})
	if !s.packagesOpen {
		t.Fatal("right on the packages header should expand it")
	}
	joined := frameText(s.View(80, 24))
	for _, want := range []string{
		"▾ △ 2 packages can be upgraded (1 security).",
		"PACKAGE", "CURRENT", "CANDIDATE",
		"libssl3", "3.0.13-2", "3.0.15-1~deb12u1",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("open package list lost %q: %q", want, joined)
		}
	}
	if strings.Contains(joined, "ssh.service") {
		t.Errorf("the closed service list should stay hidden: %q", joined)
	}

	// Down moves onto the first package row.
	s.Update(Input{Kind: InputDown})
	row, ok := s.focusedRow()
	if !ok || row.kind != rowPackage || row.item != 0 {
		t.Errorf("focused row = %+v, want the first package", row)
	}

	// Left closes the section and puts the cursor back on its
	// header, never on a hidden row.
	s.Update(Input{Kind: InputLeft})
	if s.packagesOpen {
		t.Error("left should close the package list")
	}
	if row, _ := s.focusedRow(); row.kind != rowPackagesHeader {
		t.Errorf("focused row = %+v, want the packages header", row)
	}
	if strings.Contains(frameText(s.View(80, 24)), "PACKAGE") {
		t.Error("the closed package list should hide its table")
	}

	// The service section opens the same way.
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputRight})
	joined = frameText(s.View(80, 24))
	if !strings.Contains(joined, "ssh.service") || !strings.Contains(joined, "nginx.service") {
		t.Errorf("open service list lost its rows: %q", joined)
	}
	if !strings.Contains(joined, "▾ △ Some services need a restart (2).") {
		t.Errorf("open service list lost its twisty: %q", joined)
	}

	// Right on an item has no toggle; left closes its section.
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputRight})
	if !s.servicesOpen {
		t.Error("right on an item should not close the list")
	}
	s.Update(Input{Kind: InputBack})
	if s.servicesOpen {
		t.Error("esc should close the service list")
	}
	if row, _ := s.focusedRow(); row.kind != rowServicesHeader {
		t.Errorf("focused row = %+v, want the services header", row)
	}

	// The status rows above the sections have no toggle: left and
	// right change nothing, and no section closes.
	for range 4 {
		if row, _ := s.focusedRow(); row.kind == rowLists {
			break
		}
		s.Update(Input{Kind: InputUp})
	}
	if row, _ := s.focusedRow(); row.kind != rowLists {
		t.Fatalf("focused row = %+v, want the lists row", row)
	}
	s.Update(Input{Kind: InputRight})
	s.Update(Input{Kind: InputLeft})
	if s.packagesOpen || s.servicesOpen {
		t.Error("right and left on a status row should touch no section")
	}
	if row, _ := s.focusedRow(); row.kind != rowLists {
		t.Errorf("left on a status row moved the cursor: %+v", row)
	}
}

// TestSystemActionWindow checks the window that enter opens: it shows
// the command and waits, and esc closes it without running anything.
func TestSystemActionWindow(t *testing.T) {
	act := &streamStub{lines: []string{"Reading package lists..."}}
	s := loadedSystem(t, needrestartServicesFixture, aptListFixture, act)
	cursorTo(t, s, rowPackagesHeader)

	action := openWindow(t, s)
	if action.State != ActionPending {
		t.Errorf("state = %v, want pending", action.State)
	}
	if action.Title != "Upgrade 2 packages" {
		t.Errorf("title = %q, want the whole package section", action.Title)
	}
	if action.Command != packageRunCommand {
		t.Errorf("command = %q, want %q", action.Command, packageRunCommand)
	}
	if len(act.commands) != 0 {
		t.Fatalf("opening the window ran %v", act.commands)
	}

	// Esc closes it without running the command.
	s.Update(Input{Kind: InputBack})
	if _, ok := s.ActionView(); ok {
		t.Error("esc should close the window")
	}
	if len(act.commands) != 0 {
		t.Errorf("a closed window ran %v", act.commands)
	}
	if s.Busy() {
		t.Error("a closed window should not be busy")
	}

	// Any other key cancels too, and still moves the cursor.
	openWindow(t, s)
	s.Update(Input{Kind: InputDown})
	if _, ok := s.ActionView(); ok {
		t.Error("an arrow should close the window")
	}
	if s.cursor != 3 {
		t.Errorf("cursor = %d, want the move after the cancel", s.cursor)
	}
}

// TestSystemRunsPackages walks a bulk upgrade: the window turns
// running, streams its output, ends done, and keeps the result.
func TestSystemRunsPackages(t *testing.T) {
	act := &streamStub{lines: []string{"Reading package lists...", "Setting up libssl3...", ""}}
	s := loadedSystem(t, needrestartServicesFixture, aptListFixture, act)
	cursorTo(t, s, rowPackagesHeader)
	openWindow(t, s)

	cmd := startWindow(t, s)
	action, ok := s.ActionView()
	if !ok || action.State != ActionRunning {
		t.Fatalf("window = %+v, want running", action)
	}
	if !s.Busy() {
		t.Error("a running command should report busy")
	}
	if joined := frameText(s.View(80, 24)); !strings.Contains(joined, "Upgrading 2 packages...") {
		t.Errorf("the pane lost its running line: %q", joined)
	}

	// While the command runs, keys change nothing.
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputSelect})
	if s.cursor != 2 {
		t.Errorf("cursor = %d, want it to stay during the run", s.cursor)
	}
	if action, ok := s.ActionView(); !ok || action.State != ActionRunning {
		t.Errorf("window = %+v, want it to stay running", action)
	}

	// Feed the stream, then check the output and the note.
	for range 1000 {
		msg, ok := cmd().(actionEventMsg)
		if !ok {
			t.Fatalf("the stream produced %T", msg)
		}
		_, next := s.Update(msg)
		if msg.event.Done {
			if next != nil {
				s.Update(next())
			}
			break
		}
		cmd = next
	}
	action, ok = s.ActionView()
	if !ok || action.State != ActionDone {
		t.Fatalf("window = %+v, want done", action)
	}
	wantOutput := []string{"Reading package lists...", "Setting up libssl3...", ""}
	if !slices.Equal(action.Output, wantOutput) {
		t.Errorf("output = %q, want %q", action.Output, wantOutput)
	}
	if !slices.Equal(act.commands, []string{packageRunCommand}) {
		t.Errorf("commands = %v, want the one bulk upgrade", act.commands)
	}
	if s.Busy() {
		t.Error("a finished command should not be busy")
	}
	joined := frameText(s.View(80, 24))
	if !strings.Contains(joined, "✓ 2 packages upgraded.") {
		t.Errorf("the finished window lost its note: %q", joined)
	}

	// Enter closes the window; the note stays on the screen.
	s.Update(Input{Kind: InputSelect})
	if _, ok := s.ActionView(); ok {
		t.Error("enter on a finished window should close it")
	}
	if joined := frameText(s.View(80, 24)); !strings.Contains(joined, "✓ 2 packages upgraded.") {
		t.Errorf("closing the window dropped its note: %q", joined)
	}

	// A manual refresh clears the note.
	s.Update(Input{Kind: InputRefresh})
	if s.note != "" {
		t.Errorf("note = %q, want it cleared by the refresh", s.note)
	}
}

// TestSystemRunsSinglePackage upgrades one package of the open list.
func TestSystemRunsSinglePackage(t *testing.T) {
	act := &streamStub{lines: []string{"Setting up libssl3..."}}
	s := loadedSystem(t, needrestartServicesFixture, aptListFixture, act)
	cursorTo(t, s, rowPackagesHeader)
	s.Update(Input{Kind: InputRight})
	s.Update(Input{Kind: InputDown}) // first package: libssl3

	action := openWindow(t, s)
	if action.Title != "Upgrade libssl3" {
		t.Errorf("title = %q", action.Title)
	}
	runWindow(t, s)
	want := "apt-get install --yes -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold libssl3"
	if !slices.Equal(act.commands, []string{want}) {
		t.Errorf("commands = %v, want only the one package", act.commands)
	}
	if joined := frameText(s.View(80, 24)); !strings.Contains(joined, "✓ libssl3 upgraded.") {
		t.Errorf("the result lost its note: %q", joined)
	}
}

// TestSystemRestartsServices restarts all services, then one alone.
func TestSystemRestartsServices(t *testing.T) {
	act := &streamStub{lines: []string{"Restarting ssh.service..."}}

	// No packages wait, so the services header holds the restart-all
	// action.
	s := loadedSystem(t, needrestartServicesFixture, "Listing...\n", act)
	cursorTo(t, s, rowServicesHeader)

	action := openWindow(t, s)
	if action.Title != "Restart 2 services" {
		t.Errorf("title = %q", action.Title)
	}
	runWindow(t, s)
	if !slices.Equal(act.commands, []string{"systemctl restart ssh.service nginx.service"}) {
		t.Errorf("commands = %v", act.commands)
	}
	if joined := frameText(s.View(80, 24)); !strings.Contains(joined, "✓ 2 services restarted.") {
		t.Errorf("service result lost its note: %q", joined)
	}

	// One service alone.
	act.commands = nil
	s = loadedSystem(t, needrestartServicesFixture, "Listing...\n", act)
	cursorTo(t, s, rowServicesHeader)
	s.Update(Input{Kind: InputRight})
	s.Update(Input{Kind: InputDown}) // first service: ssh.service
	action = openWindow(t, s)
	if action.Title != "Restart ssh.service" {
		t.Errorf("title = %q", action.Title)
	}
	runWindow(t, s)
	if !slices.Equal(act.commands, []string{"systemctl restart ssh.service"}) {
		t.Errorf("commands = %v", act.commands)
	}
	if joined := frameText(s.View(80, 24)); !strings.Contains(joined, "✓ ssh.service restarted.") {
		t.Errorf("single service result lost its note: %q", joined)
	}
}

// TestSystemActionFailure keeps the reason of a failed command in the
// window and on the screen.
func TestSystemActionFailure(t *testing.T) {
	act := &streamStub{
		lines: []string{"Reading package lists...", "E: broken package"},
		err:   errors.New("run apt-get: exit status 100"),
	}
	s := loadedSystem(t, needrestartServicesFixture, aptListFixture, act)
	cursorTo(t, s, rowPackagesHeader)
	openWindow(t, s)
	runWindow(t, s)

	action, ok := s.ActionView()
	if !ok || action.State != ActionFailed {
		t.Fatalf("window = %+v, want failed", action)
	}
	for _, want := range []string{"exit status 100", "E: broken package"} {
		if action.Err == nil || !strings.Contains(action.Err.Error(), want) {
			t.Errorf("error = %v, want it to hold %q", action.Err, want)
		}
	}
	if s.note != "" || s.noteErr == nil {
		t.Fatalf("note = %q, noteErr = %v, want a failure note", s.note, s.noteErr)
	}
	joined := frameText(s.View(80, 24))
	for _, want := range []string{"Upgrade failed", "E: broken package"} {
		if !strings.Contains(joined, want) {
			t.Errorf("failure view lost %q: %q", want, joined)
		}
	}
	lines := s.View(80, 24).Lines
	if last := lines[len(lines)-1]; last[len(last)-1].Style != view.StyleCritical {
		t.Errorf("failure line style = %v, want critical", last[len(last)-1].Style)
	}

	// Closing the window keeps the failure note.
	s.Update(Input{Kind: InputBack})
	if _, ok := s.ActionView(); ok {
		t.Error("esc should close a failed window")
	}
	if !strings.Contains(frameText(s.View(80, 24)), "Upgrade failed") {
		t.Error("closing the window dropped the failure note")
	}
}

// TestSystemBusyBlocksTicks checks that a running command owns the
// screen: the clock waits and the state reloads after the end.
func TestSystemBusyBlocksTicks(t *testing.T) {
	act := &streamStub{lines: []string{"working..."}}
	s := loadedSystem(t, needrestartServicesFixture, aptListFixture, act)
	cursorTo(t, s, rowPackagesHeader)
	openWindow(t, s)
	startWindow(t, s)

	if _, cmd := s.Update(Tick{At: s.refreshed.Add(systemRefreshEvery + time.Second)}); cmd != nil {
		t.Error("a tick during an action should not reload")
	}
	if _, cmd := s.Update(Input{Kind: InputRefresh}); cmd != nil {
		t.Error("keys during an action should do nothing")
	}
}

// TestSystemEmptySections checks the rows of a system without
// upgrades: the status lines are rows, but no row has an action.
func TestSystemEmptySections(t *testing.T) {
	s := loadedSystem(t, needrestartCleanFixture, "Listing...\n", nil)
	rows := s.rows()
	want := []systemRowKind{rowEOL, rowLists, rowPackagesStatus, rowServicesStatus}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v, want %v", rows, want)
	}
	for i, kind := range want {
		if rows[i].kind != kind {
			t.Fatalf("rows = %+v, want %v", rows, want)
		}
	}
	// Only the lists row of a clean system acts: enter opens the
	// update window, and every other row answers nothing.
	for i, row := range rows {
		s.Update(Input{Kind: InputSelect})
		_, open := s.ActionView()
		if row.kind == rowLists {
			if !open {
				t.Fatalf("enter on the lists row should open the window: %+v", row)
			}
			s.Update(Input{Kind: InputBack})
		} else if open {
			t.Fatalf("row %d of a clean system should have no action", i)
		}
		s.Update(Input{Kind: InputDown})
	}
	if s.packagesOpen || s.servicesOpen {
		t.Error("a clean system should have no section to open")
	}

	// Empty packages, waiting services: the service header is the
	// only action row.
	s = loadedSystem(t, needrestartServicesFixture, "Listing...\n", nil)
	rows = s.rows()
	if len(rows) != 4 || rows[3].kind != rowServicesHeader {
		t.Fatalf("rows = %+v, want the services header last", rows)
	}
	for i, row := range rows[:3] {
		if row.kind == rowLists {
			continue // the lists row keeps its update action
		}
		if s.actionFor(row).ready() {
			t.Errorf("row %d of an empty package list should have no action", i)
		}
	}
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputDown})
	if row, _ := s.focusedRow(); row.kind != rowServicesHeader {
		t.Errorf("focused row = %+v, want it to stick at the services header", row)
	}

	// A list that empties after a reload closes its section again.
	s = loadedSystem(t, needrestartServicesFixture, aptListFixture, nil)
	cursorTo(t, s, rowPackagesHeader)
	s.Update(Input{Kind: InputRight}) // packages open
	cursorTo(t, s, rowServicesHeader)
	s.Update(Input{Kind: InputRight}) // services open
	if !s.packagesOpen || !s.servicesOpen {
		t.Fatal("both sections should be open for the reload")
	}
	s.Update(systemLoaded{restart: sys.RestartCheck{ServicesKnown: true}})
	if s.packagesOpen || s.servicesOpen {
		t.Error("an empty list should close its section after a reload")
	}
	for _, row := range s.rows() {
		if row.kind == rowLists {
			continue // the lists row keeps its update action
		}
		if s.actionFor(row).ready() {
			t.Errorf("row %+v of a clean system should have no action", row)
		}
	}
}

// TestSystemUpdate covers the cursor over the rows and the clock.
func TestSystemUpdate(t *testing.T) {
	s := loadedSystem(t, needrestartServicesFixture, aptListFixture, nil)
	rows := s.rows()
	want := []systemRowKind{rowEOL, rowLists, rowPackagesHeader, rowServicesHeader}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v, want %v", rows, want)
	}
	for i, kind := range want {
		if rows[i].kind != kind {
			t.Fatalf("rows = %+v, want %v", rows, want)
		}
	}

	if _, cmd := s.Update(Input{Kind: InputDown}); cmd != nil {
		t.Error("moving the cursor should not load")
	}
	if s.cursor != 1 {
		t.Errorf("cursor = %d, want 1", s.cursor)
	}
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputDown})
	if s.cursor != 3 {
		t.Errorf("cursor = %d, want it to stick at the last row", s.cursor)
	}
	s.Update(Input{Kind: InputUp})
	s.Update(Input{Kind: InputUp})
	if s.cursor != 1 {
		t.Errorf("cursor = %d, want 1", s.cursor)
	}

	// An open section adds its items behind the cursor movement.
	cursorTo(t, s, rowPackagesHeader)
	s.Update(Input{Kind: InputRight})
	s.Update(Input{Kind: InputDown})
	if row, _ := s.focusedRow(); row.kind != rowPackage || row.item != 0 {
		t.Errorf("focused row = %+v, want the first package", row)
	}

	if _, cmd := s.Update(Input{Kind: InputRefresh}); cmd == nil {
		t.Error("refresh should start a new load")
	}

	// A tick inside the interval does nothing, a tick after it
	// reloads.
	if _, cmd := s.Update(Tick{At: s.refreshed.Add(time.Minute)}); cmd != nil {
		t.Error("a tick inside the interval should not reload")
	}
	if _, cmd := s.Update(Tick{At: s.refreshed.Add(systemRefreshEvery + time.Second)}); cmd == nil {
		t.Error("a tick after the interval should reload")
	}

	// A shrunken list clamps the cursor onto a real row.
	s.Update(systemLoaded{restart: sys.RestartCheck{Services: []string{"a.service"}, ServicesKnown: true}})
	if row, ok := s.focusedRow(); !ok || s.cursor >= len(s.rows()) || row.kind == rowPackage {
		t.Errorf("cursor = %d on rows %+v, want a clamp", s.cursor, s.rows())
	}
}

func TestSystemViewStates(t *testing.T) {
	s := NewSystem(errRunner{}, nil, nil, nil)

	// Loading state.
	frame := s.View(40, 10)
	if len(frame.Lines) != 1 || frame.Lines[0][0].Style != view.StyleFaint {
		t.Fatalf("loading view = %+v", frame)
	}

	// Every read failed: error state with the retry hint.
	s.Update(s.Init()())
	frame = s.View(40, 10)
	if frame.Lines[0][0].Style != view.StyleCritical {
		t.Errorf("error view style = %v, want critical", frame.Lines[0][0].Style)
	}
	if !strings.Contains(frameText(frame), "Press r to try again.") {
		t.Errorf("error view lost the retry hint: %q", frameText(frame))
	}

	// A partial failure keeps the good parts: the os-release read
	// works, the other two do not.
	s.Update(systemLoaded{
		info:       sys.OSInfo{ID: "debian", VersionID: "12", Pretty: "Debian GNU/Linux 12 (bookworm)"},
		eolDate:    time.Date(2028, time.June, 30, 0, 0, 0, 0, time.UTC),
		eolKnown:   true,
		restartErr: errors.New("needrestart missing"),
		updatesErr: errors.New("apt missing"),
	})
	joined := frameText(s.View(40, 10))
	for _, want := range []string{
		"Debian GNU/Linux 12 (bookworm)",
		"Support until 30 June 2028",
		"✓ No restart needed.",
		"Cannot read pending updates.",
		"Service restarts are unknown",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("partial view lost %q: %q", want, joined)
		}
	}

	// A resolver without an answer keeps the line faint: no warning
	// without facts.
	s.Update(systemLoaded{
		info:     sys.OSInfo{ID: "debian", VersionID: "12", Pretty: "Debian GNU/Linux 12 (bookworm)"},
		eolKnown: false,
	})
	joined = frameText(s.View(40, 10))
	if !strings.Contains(joined, "Support end date unknown") {
		t.Errorf("unknown support end lost its line: %q", joined)
	}

	// No reboot is due, but services run outdated libraries: the
	// section line warns about them, not the ok mark.
	s.Update(systemLoaded{
		info: sys.OSInfo{ID: "debian", VersionID: "12", Pretty: "Debian GNU/Linux 12 (bookworm)"},
		restart: sys.RestartCheck{
			Services:      []string{"ssh.service", "nginx.service"},
			ServicesKnown: true,
		},
	})
	joined = frameText(s.View(40, 16))
	if !strings.Contains(joined, "△ Some services need a restart (2).") {
		t.Errorf("services-only view lost its warning: %q", joined)
	}
	if strings.Contains(joined, "✓ No restart needed.") {
		t.Errorf("services-only view should not say all is fine: %q", joined)
	}
}

func TestSystemView(t *testing.T) {
	s := loadedSystem(t, needrestartRestartFixture, aptListFixture, nil)
	frame := s.View(80, 24)

	// The head lines: the system, the support end, the reboot
	// warning with its kernel detail, the age of the package lists,
	// and the two section headers.
	head := []struct {
		text  string
		style view.Style
	}{
		{"Ubuntu 26.04.1 LTS", view.StyleTitle},
		{"Support until 29 May 2031", view.StyleOK},
		{"System restart needed.", view.StyleWarning},
		{"installed: 6.1.0-19-amd64", view.StyleFaint},
		{"running:   6.1.0-18-amd64", view.StyleFaint},
		{"Package lists: refreshed today.", view.StyleOK},
		{"▸ △ 2 packages can be upgraded (1 security).", view.StyleWarning},
		{"▸ △ Some services need a restart (2).", view.StyleWarning},
	}
	lines := frame.Lines
	for i, want := range head {
		if i >= len(lines) {
			t.Fatalf("frame has %d lines, want the head line %d", len(lines), i)
		}
		joined := strings.Join(spanTexts(lines[i]), "")
		if !strings.Contains(joined, want.text) || lines[i][len(lines[i])-1].Style != want.style {
			t.Errorf("line %d = %q, style %v, want %q in %v",
				i, joined, lines[i][len(lines[i])-1].Style, want.text, want.style)
		}
	}
	if len(lines) != len(head) {
		t.Errorf("frame has %d lines, want only the head while both lists are closed", len(lines))
	}

	// A clean system shows the ok states and no section rows.
	s = loadedSystem(t, needrestartCleanFixture, "Listing...\n", nil)
	joined := frameText(s.View(80, 24))
	for _, want := range []string{
		"✓ No restart needed.",
		"✓ All packages are up to date.",
		"✓ Package lists: refreshed today.",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("clean view lost %q: %q", want, joined)
		}
	}
}

func TestSystemFallbackView(t *testing.T) {
	// needrestart is missing: the fallback reads the flag file and
	// the kernels, and the service list stays unknown.
	run := systemRunner(needrestartCleanFixture, aptListFixture)
	run.answers["needrestart -b"] = stubResult{err: errors.New("not installed")}
	run.answers["cat /run/reboot-required"] = stubResult{err: errors.New("no such file")}
	run.answers["uname -r"] = stubResult{out: "6.1.0-19-amd64\n"}
	run.answers["ls /boot"] = stubResult{out: "vmlinuz-6.1.0-19-amd64\n"}

	s := NewSystem(run, nil, nil, nil)
	s.Update(s.Init()())
	joined := frameText(s.View(80, 24))
	for _, want := range []string{
		"✓ No restart needed.",
		"Service restarts are unknown (needrestart did not run).",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("fallback view lost %q: %q", want, joined)
		}
	}

	// A newer kernel turns the status into a warning with its
	// detail lines.
	run.answers["uname -r"] = stubResult{out: "6.1.0-18-amd64\n"}
	s.Update(s.Init()())
	joined = frameText(s.View(80, 24))
	if !strings.Contains(joined, "△ System restart needed.") ||
		!strings.Contains(joined, "installed: 6.1.0-19-amd64") {
		t.Errorf("fallback view lost the kernel warning: %q", joined)
	}
}

func TestSystemEOLLine(t *testing.T) {
	s := NewSystem(errRunner{}, nil, nil, nil)
	eol := time.Date(2027, time.June, 1, 0, 0, 0, 0, time.UTC)
	s.eolKnown = true

	// Support lasts far away still: ok.
	day := 24 * time.Hour
	s.eolDate = eol
	okLine := s.eolLine(eol.Add(-200 * day))
	if okLine[1].Style != view.StyleOK {
		t.Errorf("200 days: style %v, want ok", okLine[1].Style)
	}
	if !strings.Contains(strings.Join(spanTexts(okLine), ""), "Support until") {
		t.Errorf("future line = %q, want the until wording", strings.Join(spanTexts(okLine), ""))
	}

	// Support runs out within the warning window.
	if line := s.eolLine(eol.Add(-50 * day)); line[1].Style != view.StyleWarning {
		t.Errorf("50 days: style %v, want warning", line[1].Style)
	}

	// Support runs out within the critical window.
	if line := s.eolLine(eol.Add(-10 * day)); line[1].Style != view.StyleCritical {
		t.Errorf("10 days: style %v, want critical", line[1].Style)
	}

	// Support has ended: critical, with the days that passed.
	past := s.eolLine(eol.Add(10 * day))
	if past[1].Style != view.StyleCritical || past[0].Text != "✗ " {
		t.Errorf("past line = %+v", past)
	}
	if !strings.Contains(strings.Join(spanTexts(past), ""), "Support ended 1 June 2027 (10 days ago).") {
		t.Errorf("past line = %q", strings.Join(spanTexts(past), ""))
	}

	// An unknown support end stays faint.
	s.eolKnown = false
	line := s.eolLine(time.Now())
	if line[0].Style != view.StyleFaint || !strings.Contains(line[0].Text, "unknown") {
		t.Errorf("unknown line = %+v", line)
	}
}

func TestSystemSummaries(t *testing.T) {
	// The singular forms.
	if got := packagesSummary([]sys.PackageUpdate{{Name: "bash"}}); got != "1 package can be upgraded." {
		t.Errorf("package summary = %q", got)
	}
	if got := servicesSummary([]string{"ssh.service"}); got != "1 service needs a restart." {
		t.Errorf("service summary = %q", got)
	}

	// The counts: security only when some upgrades are security ones.
	updates := []sys.PackageUpdate{
		{Name: "a", Security: true},
		{Name: "b", Security: true},
		{Name: "c"},
	}
	if got := packagesSummary(updates); got != "3 packages can be upgraded (2 security)." {
		t.Errorf("package summary = %q", got)
	}
	if got := servicesSummary([]string{"a.service", "b.service"}); got != "Some services need a restart (2)." {
		t.Errorf("service summary = %q", got)
	}
}

// TestSystemScrollsToCursor checks the window over a long open list.
func TestSystemScrollsToCursor(t *testing.T) {
	updates := make([]sys.PackageUpdate, 20)
	for i := range updates {
		updates[i] = sys.PackageUpdate{Name: fmt.Sprintf("pkg%02d", i), From: "1.0", Version: "2.0"}
	}
	s := NewSystem(errRunner{}, nil, nil, nil)
	s.Update(systemLoaded{
		info:    sys.OSInfo{ID: "debian", VersionID: "12"},
		updates: updates,
	})
	cursorTo(t, s, rowPackagesHeader)
	s.Update(Input{Kind: InputRight})

	// A small pane shows the head plus a few rows.
	joined := frameText(s.View(40, 11))
	if !strings.Contains(joined, "pkg00") || strings.Contains(joined, "pkg10") {
		t.Errorf("top view = %q", joined)
	}

	// Move to the last row: the view scrolls with the cursor.
	for range 20 {
		s.Update(Input{Kind: InputDown})
	}
	joined = frameText(s.View(40, 11))
	if !strings.Contains(joined, "pkg19") || strings.Contains(joined, "pkg00") {
		t.Errorf("bottom view = %q", joined)
	}

	// Move back to the first row: the view scrolls up again.
	for range 20 {
		s.Update(Input{Kind: InputUp})
	}
	joined = frameText(s.View(40, 11))
	if !strings.Contains(joined, "pkg00") || strings.Contains(joined, "pkg19") {
		t.Errorf("top view after scrolling up = %q", joined)
	}
}

// spanTexts returns the texts of the spans of one line.
func spanTexts(line view.Line) []string {
	texts := make([]string, len(line))
	for i, span := range line {
		texts[i] = span.Text
	}
	return texts
}

// TestSystemListsLine renders the age of the package lists: fresh
// ages show the ok mark, a week and more warns, unknown stays quiet.
func TestSystemListsLine(t *testing.T) {
	s := &System{}
	day := 24 * time.Hour
	now := time.Now()

	// No facts, no warning: the date is unknown until an update runs
	// through the app.
	s.listsKnown = false
	line := s.listsLine(now)
	if line[0].Style != view.StyleFaint ||
		!strings.Contains(strings.Join(spanTexts(line), ""), "last update date unknown") {
		t.Errorf("unknown date = %+v, want the faint unknown line", line)
	}

	// Fresh ages.
	s.listsKnown = true
	s.listsAt = now.Add(-2 * time.Hour)
	line = s.listsLine(now)
	if line[0].Text != "✓ " || !strings.Contains(strings.Join(spanTexts(line), ""), "refreshed today") {
		t.Errorf("today line = %q", strings.Join(spanTexts(line), ""))
	}
	s.listsAt = now.Add(-25 * time.Hour)
	if line := s.listsLine(now); !strings.Contains(strings.Join(spanTexts(line), ""), "refreshed 1 day ago") {
		t.Errorf("one-day line = %q", strings.Join(spanTexts(line), ""))
	}

	// The threshold: seven days stay fine, more warn.
	s.listsAt = now.Add(-7 * day)
	if line := s.listsLine(now); line[0].Text != "✓ " {
		t.Errorf("seven-day line = %q, want the ok mark", strings.Join(spanTexts(line), ""))
	}
	s.listsAt = now.Add(-(7*day + time.Hour))
	line = s.listsLine(now)
	if line[0].Text != "△ " || !strings.Contains(strings.Join(spanTexts(line), ""), "7 days old") {
		t.Errorf("week-old line = %q, want the warning", strings.Join(spanTexts(line), ""))
	}
	s.listsAt = now.Add(-30 * day)
	if line := s.listsLine(now); !strings.Contains(strings.Join(spanTexts(line), ""), "30 days old") {
		t.Errorf("month-old line = %q", strings.Join(spanTexts(line), ""))
	}
}

// TestSystemListsAction runs an apt update through the command window.
func TestSystemListsAction(t *testing.T) {
	act := &streamStub{lines: []string{"Hit:1 http://archive.example/ubuntu resolute InRelease"}}
	run := systemRunner(needrestartCleanFixture, "Listing...\n")
	lists := &fakeLists{}
	s := NewSystem(run, act, testEOL(), lists)
	s.Update(s.Init()())
	cursorTo(t, s, rowLists)

	action := openWindow(t, s)
	if action.State != ActionPending {
		t.Fatalf("state = %v, want pending", action.State)
	}
	if action.Title != "Update the package lists" {
		t.Errorf("title = %q", action.Title)
	}
	if action.Command != "apt-get update" {
		t.Errorf("command = %q, want apt-get update", action.Command)
	}

	// The window streams, ends done, and keeps a result note.
	runWindow(t, s)
	if !slices.Equal(act.commands, []string{"apt-get update"}) {
		t.Errorf("commands = %v, want one apt-get update", act.commands)
	}
	action, ok := s.ActionView()
	if !ok || action.State != ActionDone {
		t.Fatalf("window = %+v, want done", action)
	}
	if !slices.Equal(action.Output, act.lines) {
		t.Errorf("window output = %q, want the streamed lines", action.Output)
	}
	joined := frameText(s.View(80, 24))
	if !strings.Contains(joined, "✓ the package lists updated.") {
		t.Errorf("the result lost its note: %q", joined)
	}

	// The finished update becomes the new lists date, and the reload
	// shows it.
	if len(lists.marked) != 1 {
		t.Fatalf("marks = %v, want one date", lists.marked)
	}
	if !strings.Contains(frameText(s.View(80, 24)), "Package lists: refreshed today.") {
		t.Errorf("the reload lost the new lists date: %q", frameText(s.View(80, 24)))
	}

	// A failed update keeps the reason with its own verb and records
	// no date: the lists did not refresh.
	act = &streamStub{err: errors.New("run apt-get: exit status 100")}
	lists = &fakeLists{}
	s = NewSystem(systemRunner(needrestartCleanFixture, "Listing...\n"), act, testEOL(), lists)
	s.Update(s.Init()())
	cursorTo(t, s, rowLists)
	openWindow(t, s)
	runWindow(t, s)
	joined = frameText(s.View(80, 24))
	if !strings.Contains(joined, "Update failed") {
		t.Errorf("failure view lost its verb: %q", joined)
	}
	if len(lists.marked) != 0 {
		t.Errorf("marks = %v, want none after a failed update", lists.marked)
	}
	if !strings.Contains(joined, "Package lists: last update date unknown.") {
		t.Errorf("the failure view lost the unknown date: %q", joined)
	}
}

// TestSystemSelectionBar checks the full-width bar of the cursor row:
// it paints only while the pane has the focus, and a wrapped row gets
// the bar on every line.
func TestSystemSelectionBar(t *testing.T) {
	// The long "from" version wraps the row over several lines in a
	// narrow pane.
	updates := []sys.PackageUpdate{
		{Name: "pkg0", From: "3.0.13-2+reallylongsuffix", Version: "2.0"},
		{Name: "pkg1", From: "3.0.13-2+reallylongsuffix", Version: "2.0"},
	}
	s := NewSystem(errRunner{}, nil, nil, nil)
	s.Update(systemLoaded{updates: updates})

	// Without the focus every line keeps its own style.
	for _, line := range s.View(80, 24).Lines {
		for _, span := range line {
			if span.Style == view.StyleSelected {
				t.Fatalf("an unfocused view paints a bar: %+v", span)
			}
		}
	}

	// The focused pane paints the cursor row as one bar of the full
	// width.
	s.Update(Focus{On: true})
	frame := s.View(80, 24)
	line := frame.Lines[1] // the support end row holds the cursor
	if len(line) != 1 || line[0].Style != view.StyleSelected {
		t.Fatalf("cursor line = %+v, want one selected span", line)
	}
	if textutil.RuneLen(line[0].Text) != 80 {
		t.Errorf("bar = %d cells, want the full pane width", textutil.RuneLen(line[0].Text))
	}

	// A wrapped table row gets the bar on every line of the row, and
	// the bar stops at the end of the row.
	cursorTo(t, s, rowPackagesHeader)
	s.Update(Input{Kind: InputRight})
	s.Update(Input{Kind: InputDown})
	frame = s.View(24, 24) // narrow pane: the version cells wrap
	start := -1
	for i, line := range frame.Lines {
		if strings.Contains(strings.Join(spanTexts(line), ""), "pkg0") {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("narrow view lost the cursor row: %q", frameText(frame))
	}
	barLines := 0
	for i := start; i < len(frame.Lines); i++ {
		if len(frame.Lines[i]) != 1 || frame.Lines[i][0].Style != view.StyleSelected {
			break
		}
		barLines++
	}
	if barLines < 2 {
		t.Fatalf("the wrapped cursor row spans %d bar lines, want several", barLines)
	}
	if i := start + barLines; i < len(frame.Lines) &&
		len(frame.Lines[i]) == 1 && frame.Lines[i][0].Style == view.StyleSelected {
		t.Errorf("the bar bled past the cursor row into line %d", i)
	}

	// The focus leaves: the bar goes away with it.
	s.Update(Focus{On: false})
	for _, line := range s.View(24, 24).Lines {
		for _, span := range line {
			if span.Style == view.StyleSelected {
				t.Fatalf("the bar stayed without the focus: %+v", span)
			}
		}
	}
}
