package screens

import (
	"context"
	"errors"

	"github.com/cheatsnake/minitower/internal/sys"
)

// logsLineLimit caps the lines a logs window keeps: the newest lines
// win when a follow runs long.
const logsLineLimit = 500

// LogsView describes the logs window of a screen: the unit logs, the
// follow state, and the load result. The interface draws it as a
// window over the panes and forwards the keys to the screen.
type LogsView struct {
	Title     string   // e.g. "Logs of nginx.service"
	Lines     []string // printed lines, oldest first
	Following bool     // the live stream runs
	Loading   bool     // the first read is on its way
	Limited   bool     // the account sees only its own journal
	Err       error    // why the first read failed
	FollowErr error    // why the live stream ended badly
}

// logsRun is the logs window state of a screen: the unit, the lines,
// and the live stream. A screen embeds it and gives its logs their
// meaning.
type logsRun struct {
	unit          string
	lines         []string
	loading       bool
	limited       bool
	err           error
	following     bool
	followErr     error
	stopRequested bool // the screen stopped the stream, not the system
	cancel        context.CancelFunc
	events        <-chan sys.ActionEvent
}

// beginLogs opens the window for one unit and marks the first read as
// loading. An older window and its stream are dropped.
func (l *logsRun) beginLogs(unit string) {
	l.close()
	l.unit = unit
	l.loading = true
}

// open reports whether a window shows logs.
func (l *logsRun) open() bool { return l.unit != "" }

// loaded stores the first read of the logs. A result for a window
// that closed or moved on is dropped.
func (l *logsRun) loaded(unit string, read sys.UnitLogsRead) {
	if !l.open() || unit != l.unit {
		return
	}
	l.loading = false
	l.err = read.Err
	l.limited = read.Access == sys.JournalAccessLimited
	l.lines = append(l.lines, read.Lines...)
	l.capLines()
}

// view returns the window description. It reports false when no
// window is open.
func (l *logsRun) view() (LogsView, bool) {
	if !l.open() {
		return LogsView{}, false
	}
	return LogsView{
		Title:     "Logs of " + l.unit,
		Lines:     l.lines,
		Following: l.following,
		Loading:   l.loading,
		Limited:   l.limited,
		Err:       l.err,
		FollowErr: l.followErr,
	}, true
}

// close drops the window and stops the live stream. The stream events
// still on their way are drained by the screen.
func (l *logsRun) close() {
	l.stopFollow()
	l.unit = ""
	l.lines = nil
	l.loading = false
	l.limited = false
	l.err = nil
	l.followErr = nil
	l.stopRequested = false
	l.events = nil
}

// startFollow starts the live stream of the window unit and returns
// the first event wait. A stream that already runs is stopped first.
func (l *logsRun) startFollow(streamer sys.Streamer, unit string) Cmd {
	l.stopFollow()
	ctx, cancel := context.WithCancel(context.Background())
	l.cancel = cancel
	l.following = true
	l.stopRequested = false
	l.followErr = nil
	l.events = sys.StartAction(ctx, streamer, sys.UnitLogsFollowCommand(unit), "")
	return waitLogEvent(l.events)
}

// stopFollow cancels the live stream, if one runs. The window stays
// open and keeps the lines read so far.
func (l *logsRun) stopFollow() {
	if !l.following {
		return
	}
	l.following = false
	l.stopRequested = true
	if l.cancel != nil {
		l.cancel()
		l.cancel = nil
	}
}

// event applies one event of the current live stream. It reports true
// when the stream ended. A stop the screen asked for is no error.
func (l *logsRun) event(event sys.ActionEvent) bool {
	if event.Done {
		l.events = nil
		l.following = false
		if l.cancel != nil {
			l.cancel()
			l.cancel = nil
		}
		if !l.stopRequested && event.Err != nil && !errors.Is(event.Err, context.Canceled) {
			l.followErr = event.Err
		}
		l.stopRequested = false
		return true
	}
	if l.open() && l.following {
		l.lines = append(l.lines, event.Line)
		l.capLines()
	}
	return false
}

// capLines drops the oldest lines when the buffer runs over.
func (l *logsRun) capLines() {
	if len(l.lines) > logsLineLimit {
		l.lines = l.lines[len(l.lines)-logsLineLimit:]
	}
}

// waitLogEvent returns a command that waits for the next event of one
// stream. The stream channel comes back with the message, so a stream
// that a closed window left behind can still be drained.
func waitLogEvent(events <-chan sys.ActionEvent) Cmd {
	return func() Msg {
		event, ok := <-events
		if !ok {
			return logsEventMsg{events: events, event: sys.ActionEvent{Done: true}}
		}
		return logsEventMsg{events: events, event: event}
	}
}

// logsEventMsg carries one live log event to the screen.
type logsEventMsg struct {
	events <-chan sys.ActionEvent
	event  sys.ActionEvent
}
