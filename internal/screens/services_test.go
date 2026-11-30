package screens

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// servicesFixture holds one line per state class: a failed unit, three
// running ones (one of them an exited oneshot), a stopped one, and a
// unit that is named but not installed.
const servicesFixture = `  UNIT                     LOAD      ACTIVE   SUB     DESCRIPTION
  nginx.service            loaded    failed   failed  A high performance web server
  ssh.service              loaded    active   running OpenBSD Secure Shell server
  cron.service             loaded    active   running Regular background daemon
  getty@tty1.service       loaded    inactive dead    Getty on tty1
  dbus.service             loaded    active   exited  D-Bus System Message Bus
  ghost.service            not-found inactive dead   A unit that is not installed
`

// serviceFactsFixture is the systemctl show output of the failed
// nginx unit.
const serviceFactsFixture = `LoadState=loaded
ActiveState=failed
SubState=failed
MainPID=812
MemoryCurrent=5242880
`

// sshFactsFixture is the systemctl show output of the running ssh
// unit.
const sshFactsFixture = `LoadState=loaded
ActiveState=active
SubState=running
MainPID=815
MemoryCurrent=3670016
`

// nginxLogsFixture is the last log of the failed nginx unit.
const nginxLogsFixture = `2026-11-30T09:00:00+0000 host nginx[812]: nginx: [emerg] bind() failed
2026-11-30T09:00:01+0000 host nginx[812]: giving up
`

// servicesRunner answers every read of the services screen.
func servicesRunner() *stubRunner {
	answers := map[string]stubResult{
		"systemctl list-units --type=service --all --no-pager --plain --no-legend": {
			out: servicesFixture,
		},
		strings.Join(sys.ServiceFactsCommand("nginx.service"), " "): {
			out: serviceFactsFixture,
		},
		strings.Join(sys.ServiceFactsCommand("ssh.service"), " "): {
			out: sshFactsFixture,
		},
		strings.Join(sys.UnitLogsCommand("nginx.service", sys.UnitLogsLines), " "): {
			out: nginxLogsFixture,
		},
		strings.Join(sys.UnitLogsCommand("ssh.service", sys.UnitLogsLines), " "): {
			out: "2026-11-30T09:00:00+0000 host sshd[815]: Server listening on 0.0.0.0 port 22.\n",
		},
	}
	return &stubRunner{answers: answers}
}

// loadedServices returns a screen with the fixture read applied.
func loadedServices(t *testing.T, act, follow sys.Streamer) *Services {
	t.Helper()
	s := NewServices(servicesRunner(), act, follow)
	s.Update(s.Init()())
	return s
}

// cursorToService walks the cursor onto a unit.
func cursorToService(t *testing.T, s *Services, unit string) {
	t.Helper()
	for range 32 {
		if got, ok := s.focusedService(); ok && got.Unit == unit {
			return
		}
		s.Update(Input{Kind: InputDown})
	}
	t.Fatalf("the cursor never reached %s", unit)
}

// openService presses enter on the focused row, reads the facts, and
// applies them.
func openService(t *testing.T, s *Services) {
	t.Helper()
	_, cmd := s.Update(Input{Kind: InputSelect})
	if s.mode != servicesDetail {
		t.Fatal("enter should open the detail page")
	}
	if cmd == nil {
		t.Fatal("the detail page should read the facts")
	}
	s.Update(cmd())
}

// openLogs marks the Show logs action of the open detail page and
// reads the first log lines.
func openLogs(t *testing.T, s *Services) {
	t.Helper()
	_, cmd := s.Update(Input{Kind: InputSelect}) // Show logs is first
	if !s.logs.open() {
		t.Fatal("Show logs should open the logs window")
	}
	if cmd == nil {
		t.Fatal("the logs window should read the last lines")
	}
	s.Update(cmd())
}

// runServicesWindow starts the pending command, feeds every event
// back, and runs the reload that follows the end.
func runServicesWindow(t *testing.T, s *Services) {
	t.Helper()
	action, ok := s.ActionView()
	if !ok || action.State != ActionPending {
		t.Fatalf("window = %+v, want a pending one", action)
	}
	_, cmd := s.Update(Input{Kind: InputSelect})
	if cmd == nil {
		t.Fatal("enter on a pending window should start the command")
	}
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
}

// frameHasStyle reports whether any span of the frame has the style.
func frameHasStyle(f view.Frame, style view.Style) bool {
	for _, line := range f.Lines {
		for _, span := range line {
			if span.Style == style {
				return true
			}
		}
	}
	return false
}

func TestServicesInitLoads(t *testing.T) {
	s := NewServices(servicesRunner(), nil, nil)
	msg := s.Init()()
	loaded, ok := msg.(servicesLoaded)
	if !ok {
		t.Fatalf("Init produced %T, want servicesLoaded", msg)
	}
	if loaded.read.Err != nil || loaded.read.Missing {
		t.Fatalf("read errors: %v", loaded.read.Err)
	}
	if len(loaded.read.Services) != 5 {
		t.Fatalf("got %d services, want 5", len(loaded.read.Services))
	}
}

func TestServicesTable(t *testing.T) {
	s := loadedServices(t, nil, nil)
	joined := frameText(s.View(80, 24))

	for _, want := range []string{
		"✗ 1 failed", "3 running", "1 stopped",
		"nginx.service", "cron.service", "getty@tty1.service",
		"UNIT", "STATE", "SUB", "DESCRIPTION",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q: %q", want, joined)
		}
	}

	// Failed units lead, then running ones, then stopped ones.
	failedAt := strings.Index(joined, "nginx.service")
	runningAt := strings.Index(joined, "cron.service")
	stoppedAt := strings.Index(joined, "getty@tty1.service")
	if failedAt < 0 || runningAt < 0 || stoppedAt < 0 ||
		failedAt > runningAt || runningAt > stoppedAt {
		t.Errorf("order = failed %d, running %d, stopped %d", failedAt, runningAt, stoppedAt)
	}
}

func TestServicesTableSelectionBar(t *testing.T) {
	s := loadedServices(t, nil, nil)
	s.Update(Focus{On: true})
	if !frameHasStyle(s.View(80, 24), view.StyleSelected) {
		t.Error("the focused pane should paint the cursor row as a bar")
	}
}

func TestServicesEmpty(t *testing.T) {
	s := NewServices(&stubRunner{answers: map[string]stubResult{
		"systemctl list-units --type=service --all --no-pager --plain --no-legend": {out: ""},
	}}, nil, nil)
	s.Update(s.Init()())
	joined := frameText(s.View(80, 24))
	if !strings.Contains(joined, "No services found.") {
		t.Errorf("view = %q, want the empty state", joined)
	}
}

func TestServicesError(t *testing.T) {
	s := NewServices(&stubRunner{answers: map[string]stubResult{
		"systemctl list-units --type=service --all --no-pager --plain --no-legend": {
			err: errors.New("exit status 1"),
		},
	}}, nil, nil)
	s.Update(s.Init()())
	joined := frameText(s.View(80, 24))
	if !strings.Contains(joined, "Cannot read the services.") ||
		!strings.Contains(joined, "Press r to try again.") {
		t.Errorf("view = %q, want the error state", joined)
	}
}

func TestServicesMissing(t *testing.T) {
	s := NewServices(&stubRunner{answers: map[string]stubResult{
		"systemctl list-units --type=service --all --no-pager --plain --no-legend": {
			err: fmt.Errorf("run systemctl: %w", exec.ErrNotFound),
		},
	}}, nil, nil)
	s.Update(s.Init()())
	joined := frameText(s.View(80, 24))
	if !strings.Contains(joined, "systemctl is not installed.") {
		t.Errorf("view = %q, want the missing state", joined)
	}
}

func TestServicesDetail(t *testing.T) {
	s := loadedServices(t, nil, nil)
	openService(t, s)

	joined := frameText(s.View(80, 24))
	for _, want := range []string{
		"nginx.service", "failed",
		"Loaded", "loaded",
		"Active", "failed",
		"Main PID", "812",
		"Memory", "5M",
		"Show logs", "Restart nginx.service",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("detail lost %q: %q", want, joined)
		}
	}
	// The raw status dump moved into the logs window.
	if strings.Contains(joined, "systemctl status") {
		t.Errorf("the detail page should not show the raw status: %q", joined)
	}
	// A failed unit is not running, so stopping it is no action.
	if strings.Contains(joined, "Stop nginx.service") {
		t.Errorf("a failed unit should not offer stop: %q", joined)
	}
	// The actions stay in reach when the pane is short.
	short := frameText(s.View(80, 8))
	if !strings.Contains(short, "Show logs") {
		t.Errorf("short detail lost the actions: %q", short)
	}
}

func TestServicesDetailRunning(t *testing.T) {
	s := loadedServices(t, nil, nil)
	cursorToService(t, s, "ssh.service")
	openService(t, s)

	joined := frameText(s.View(80, 24))
	if !strings.Contains(joined, "Restart ssh.service") ||
		!strings.Contains(joined, "Stop ssh.service") {
		t.Errorf("running detail lost an action: %q", joined)
	}
	if !strings.Contains(joined, "active (running)") {
		t.Errorf("detail lost the facts: %q", joined)
	}
}

func TestServicesFactsFailure(t *testing.T) {
	run := servicesRunner()
	run.answers[strings.Join(sys.ServiceFactsCommand("nginx.service"), " ")] = stubResult{
		err: errors.New("exit status 4"),
	}
	s := NewServices(run, nil, nil)
	s.Update(s.Init()())
	openService(t, s)

	joined := frameText(s.View(80, 24))
	if !strings.Contains(joined, "Cannot read the service facts.") {
		t.Errorf("view = %q, want the facts error", joined)
	}
}

func TestServicesLogsWindow(t *testing.T) {
	s := loadedServices(t, nil, nil)
	openService(t, s)
	openLogs(t, s)

	logs, ok := s.LogsView()
	if !ok {
		t.Fatal("the logs window should be open")
	}
	if logs.Title != "Logs of nginx.service" {
		t.Errorf("title = %q", logs.Title)
	}
	if len(logs.Lines) != 2 || !strings.Contains(logs.Lines[0], "bind() failed") {
		t.Errorf("lines = %q, want the nginx log", logs.Lines)
	}
	if logs.Following {
		t.Error("the window should start without a follow")
	}

	// Esc closes the window and keeps the detail page.
	s.Update(Input{Kind: InputBack})
	if _, ok := s.LogsView(); ok {
		t.Error("esc should close the logs window")
	}
	if s.mode != servicesDetail {
		t.Error("the detail page should stay open under the logs window")
	}
}

func TestServicesLogsFollow(t *testing.T) {
	stream := newFollowStub("live line one", "live line two")
	s := loadedServices(t, nil, stream)
	openService(t, s)
	openLogs(t, s)

	// f starts the live stream.
	_, cmd := s.Update(Input{Kind: InputRune, Rune: 'f'})
	if cmd == nil {
		t.Fatal("f should start the follow stream")
	}
	logs, _ := s.LogsView()
	if !logs.Following {
		t.Fatal("the window should follow after f")
	}

	// Two lines arrive and extend the window.
	for range 2 {
		msg, ok := cmd().(logsEventMsg)
		if !ok {
			t.Fatalf("the stream produced %T, want logsEventMsg", msg)
		}
		if msg.event.Done {
			t.Fatal("the stream ended before its lines")
		}
		_, cmd = s.Update(msg)
		if cmd == nil {
			t.Fatal("the follow should wait for the next line")
		}
	}
	logs, _ = s.LogsView()
	if len(logs.Lines) != 4 {
		t.Errorf("lines = %d, want the 2 read lines and the 2 live ones", len(logs.Lines))
	}

	// f pauses the follow. The pending wait gets the end event, and a
	// stop the screen asked for is no error.
	s.Update(Input{Kind: InputRune, Rune: 'f'})
	msg := cmd().(logsEventMsg)
	if !msg.event.Done {
		t.Fatal("the canceled stream should end")
	}
	s.Update(msg)
	logs, _ = s.LogsView()
	if logs.Following {
		t.Error("the window should not follow after the pause")
	}
	if logs.FollowErr != nil {
		t.Errorf("a paused follow is no error: %v", logs.FollowErr)
	}

	commands := stream.sentCommands()
	want := strings.Join(sys.UnitLogsFollowCommand("nginx.service"), " ")
	if len(commands) != 1 || commands[0] != want {
		t.Errorf("follow commands = %v, want %q", commands, want)
	}
}

func TestServicesLogsCloseCancelsFollow(t *testing.T) {
	stream := newFollowStub("live line")
	s := loadedServices(t, nil, stream)
	openService(t, s)
	openLogs(t, s)

	_, cmd := s.Update(Input{Kind: InputRune, Rune: 'f'})
	if cmd == nil {
		t.Fatal("f should start the follow stream")
	}
	msg := cmd().(logsEventMsg)
	s.Update(msg)

	// Esc closes the window and cancels the stream.
	s.Update(Input{Kind: InputBack})
	stream.waitCanceled(t)
	if _, ok := s.LogsView(); ok {
		t.Error("esc should close the logs window")
	}
}

func TestServicesRestartAction(t *testing.T) {
	stream := &streamStub{lines: []string{"Restarting nginx.service"}}
	s := loadedServices(t, stream, nil)
	openService(t, s)

	// The logs action comes first; the restart comes next.
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputSelect})
	action, ok := s.ActionView()
	if !ok || action.State != ActionPending {
		t.Fatalf("window = %+v, want pending", action)
	}
	if action.Title != "Restart nginx.service" {
		t.Errorf("title = %q", action.Title)
	}
	if action.Command != "systemctl restart nginx.service" {
		t.Errorf("command = %q", action.Command)
	}

	runServicesWindow(t, s)
	if !slices.Equal(stream.commands, []string{"systemctl restart nginx.service"}) {
		t.Errorf("stream commands = %v", stream.commands)
	}
	action, ok = s.ActionView()
	if !ok || action.State != ActionDone {
		t.Fatalf("window = %+v, want done", action)
	}
	if s.mode != servicesDetail {
		t.Errorf("mode = %d after the action, want the detail page", s.mode)
	}
	joined := frameText(s.View(80, 24))
	if !strings.Contains(joined, "✓ nginx.service restarted.") {
		t.Errorf("view lost the result note: %q", joined)
	}

	// Enter closes the finished window and keeps the note.
	s.Update(Input{Kind: InputSelect})
	if _, ok := s.ActionView(); ok {
		t.Error("enter should close the finished window")
	}
	if !strings.Contains(frameText(s.View(80, 24)), "nginx.service restarted.") {
		t.Error("closing the window should keep the note")
	}
}

func TestServicesStopAction(t *testing.T) {
	stream := &streamStub{}
	s := loadedServices(t, stream, nil)
	cursorToService(t, s, "ssh.service")
	openService(t, s)

	// Show logs, restart, stop: the stop is the third action.
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputSelect})
	action, ok := s.ActionView()
	if !ok || action.Command != "systemctl stop ssh.service" {
		t.Fatalf("window = %+v, want the stop command", action)
	}
	runServicesWindow(t, s)
	if !slices.Equal(stream.commands, []string{"systemctl stop ssh.service"}) {
		t.Errorf("stream commands = %v", stream.commands)
	}
	if !strings.Contains(frameText(s.View(80, 24)), "ssh.service stopped.") {
		t.Errorf("view lost the stop note: %q", frameText(s.View(80, 24)))
	}
}

func TestServicesActionFailure(t *testing.T) {
	stream := &streamStub{err: errors.New("exit status 1")}
	s := loadedServices(t, stream, nil)
	openService(t, s)
	s.Update(Input{Kind: InputDown})
	s.Update(Input{Kind: InputSelect})
	runServicesWindow(t, s)

	joined := frameText(s.View(80, 24))
	if !strings.Contains(joined, "Restart failed: exit status 1") {
		t.Errorf("view lost the failure: %q", joined)
	}
}

func TestServicesCursorStays(t *testing.T) {
	s := loadedServices(t, nil, nil)
	cursorToService(t, s, "cron.service")

	// nginx recovers: the list re-sorts, and the cursor stays on cron.
	recovered := strings.Replace(servicesFixture,
		"nginx.service            loaded    failed   failed ",
		"nginx.service            loaded    active   running", 1)
	s.Update(servicesLoaded{read: sys.ServicesRead{Services: sys.ParseServices(recovered)}})

	if got, ok := s.focusedService(); !ok || got.Unit != "cron.service" {
		t.Errorf("cursor = %+v, want cron.service", got)
	}
}

func TestServicesRefresh(t *testing.T) {
	run := servicesRunner()
	s := NewServices(run, nil, nil)
	s.Update(s.Init()())

	_, cmd := s.Update(Input{Kind: InputRefresh})
	if cmd == nil {
		t.Fatal("r should start a reload")
	}
	s.Update(cmd())
	count := 0
	for _, command := range run.commands {
		if command == "systemctl list-units --type=service --all --no-pager --plain --no-legend" {
			count++
		}
	}
	if count != 2 {
		t.Errorf("list reads = %d, want 2", count)
	}
}

func TestServicesTick(t *testing.T) {
	s := loadedServices(t, nil, nil)
	if _, cmd := s.Update(Tick{At: time.Now().Add(time.Second)}); cmd != nil {
		t.Error("a fresh screen should not reload on the next tick")
	}
	if _, cmd := s.Update(Tick{At: time.Now().Add(servicesRefreshEvery + time.Second)}); cmd == nil {
		t.Error("a due screen should reload on the tick")
	}
}

// followStub is a fake follow stream: it sends its lines, then waits
// for the context to end, like journalctl -f.
type followStub struct {
	mu       sync.Mutex
	lines    []string
	commands []string
	started  chan struct{}
	canceled chan struct{}
}

// newFollowStub returns a follow stream that prints the lines.
func newFollowStub(lines ...string) *followStub {
	return &followStub{
		lines:    lines,
		started:  make(chan struct{}),
		canceled: make(chan struct{}),
	}
}

// Stream implements sys.Streamer.
func (f *followStub) Stream(ctx context.Context, out func(string), name string, args ...string) error {
	f.mu.Lock()
	f.commands = append(f.commands, strings.TrimSpace(name+" "+strings.Join(args, " ")))
	lines := f.lines
	f.mu.Unlock()
	for _, line := range lines {
		out(line)
	}
	close(f.started)
	<-ctx.Done()
	close(f.canceled)
	return ctx.Err()
}

// sentCommands returns the commands the stream ran.
func (f *followStub) sentCommands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.commands...)
}

// waitCanceled waits until the stream saw the canceled context.
func (f *followStub) waitCanceled(t *testing.T) {
	t.Helper()
	select {
	case <-f.canceled:
	case <-time.After(5 * time.Second):
		t.Fatal("the follow stream was not canceled")
	}
}
