package screens

import (
	"context"
	"errors"
	"testing"

	"github.com/cheatsnake/minitower/internal/sys"
)

func TestLogsRunOpenLoad(t *testing.T) {
	var l logsRun
	l.beginLogs("ssh.service")
	if !l.open() {
		t.Fatal("the window should be open")
	}
	view, ok := l.view()
	if !ok || view.Title != "Logs of ssh.service" || !view.Loading {
		t.Fatalf("view = %+v, want a loading window", view)
	}

	l.loaded("ssh.service", sys.UnitLogsRead{Lines: []string{"one", "two"}})
	view, _ = l.view()
	if view.Loading || len(view.Lines) != 2 || view.Err != nil {
		t.Errorf("view = %+v, want the loaded lines", view)
	}

	// A result for another unit is dropped.
	l.loaded("nginx.service", sys.UnitLogsRead{Lines: []string{"stale"}})
	view, _ = l.view()
	if len(view.Lines) != 2 {
		t.Errorf("lines = %q, want the stale result dropped", view.Lines)
	}

	l.close()
	if _, ok := l.view(); ok {
		t.Error("close should drop the window")
	}
}

func TestLogsRunLimited(t *testing.T) {
	var l logsRun
	l.beginLogs("ssh.service")
	l.loaded("ssh.service", sys.UnitLogsRead{Access: sys.JournalAccessLimited})
	view, _ := l.view()
	if !view.Limited || len(view.Lines) != 0 {
		t.Errorf("view = %+v, want the limited access hint", view)
	}
}

func TestLogsRunFollowLines(t *testing.T) {
	var l logsRun
	l.beginLogs("ssh.service")
	l.loaded("ssh.service", sys.UnitLogsRead{Lines: []string{"old"}})

	stream := newFollowStub("new")
	cmd := l.startFollow(stream, "ssh.service")
	if cmd == nil {
		t.Fatal("the follow should wait for its first event")
	}
	if view, _ := l.view(); !view.Following {
		t.Fatal("the window should follow")
	}

	msg := cmd().(logsEventMsg)
	if msg.event.Done {
		t.Fatal("the stream ended before its line")
	}
	if l.event(msg.event) {
		t.Fatal("a line should not end the stream")
	}
	if view, _ := l.view(); len(view.Lines) != 2 {
		t.Errorf("lines = %q, want the live line appended", view.Lines)
	}

	// The screen stops the follow: the end event is clean.
	next := waitLogEvent(msg.events)
	l.stopFollow()
	if view, _ := l.view(); view.Following {
		t.Error("the window should not follow after the stop")
	}
	end := next().(logsEventMsg)
	if !end.event.Done {
		t.Fatal("the canceled stream should end")
	}
	l.event(end.event)
	if view, _ := l.view(); view.FollowErr != nil {
		t.Errorf("a stop the screen asked for is no error: %v", view.FollowErr)
	}
	if !stream.sawCancel() {
		t.Error("the stream should see the canceled context")
	}
}

func TestLogsRunDropsPausedLines(t *testing.T) {
	var l logsRun
	l.beginLogs("ssh.service")

	stream := newFollowStub("one", "two")
	cmd := l.startFollow(stream, "ssh.service")
	first := cmd().(logsEventMsg)
	l.event(first.event)

	// Pause before the second line arrives: it must not land.
	l.stopFollow()
	second := waitLogEvent(first.events)().(logsEventMsg)
	l.event(second.event)

	view, _ := l.view()
	if len(view.Lines) != 1 || view.Lines[0] != "one" {
		t.Errorf("lines = %q, want only the line read while following", view.Lines)
	}
}

func TestLogsRunFollowFailure(t *testing.T) {
	var l logsRun
	l.beginLogs("ssh.service")

	cmd := l.startFollow(failStream{err: errors.New("journal gone")}, "ssh.service")
	end := cmd().(logsEventMsg)
	if !end.event.Done {
		t.Fatal("the failing stream should end")
	}
	l.event(end.event)

	view, _ := l.view()
	if view.Following {
		t.Error("the window should not follow after the failure")
	}
	if view.FollowErr == nil {
		t.Error("a stream failure should show its reason")
	}
}

func TestLogsRunCap(t *testing.T) {
	var l logsRun
	l.beginLogs("ssh.service")
	l.following = true
	for range logsLineLimit + 100 {
		l.event(sys.ActionEvent{Line: "line"})
	}
	if len(l.lines) != logsLineLimit {
		t.Errorf("lines = %d, want the cap %d", len(l.lines), logsLineLimit)
	}
}

// failStream ends at once with its error.
type failStream struct{ err error }

// Stream implements sys.Streamer.
func (f failStream) Stream(context.Context, func(string), string, ...string) error {
	return f.err
}

// sawCancel reports whether the stream saw the canceled context.
func (f *followStub) sawCancel() bool {
	select {
	case <-f.canceled:
		return true
	default:
		return false
	}
}
