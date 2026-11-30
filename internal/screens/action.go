package screens

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/cheatsnake/minitower/internal/sys"
)

// actionOutputLines is how many output lines an action window keeps.
// A long upgrade prints a lot; the window scrolls, so lines older
// than this fall away.
const actionOutputLines = 500

// ActionState is where the action window of a screen stands.
type ActionState uint8

const (
	actionIdle ActionState = iota // no window
	// ActionPending waits for the user to run the command.
	ActionPending
	// ActionRunning means the command runs now.
	ActionRunning
	// ActionDone means the command ended well.
	ActionDone
	// ActionFailed means the command ended with an error.
	ActionFailed
)

// ActionView describes the action window of a screen: the command, its
// output as it arrives, and the state. The interface draws it as a
// window over the panes and forwards enter and esc to the screen.
type ActionView struct {
	Title       string      // what the action does, e.g. "Upgrade 6 packages"
	Command     string      // the command line that runs
	Output      []string    // printed lines, oldest first
	State       ActionState // pending, running, done, or failed
	Err         error       // why the command failed, when State is ActionFailed
	HiddenInput bool        // the command reads its input from this window, hidden
}

// actionRun is the action window state of a screen: one command at a
// time, its output buffer, and the stream events that fill it. A
// screen embeds it and gives its actions their meaning. The security
// checklist uses the same state for its guided fixes.
type actionRun struct {
	state  ActionState
	title  string
	argv   []string
	input  string // hidden input for the command, "" for none
	output []string
	err    error
	events <-chan sys.ActionEvent
}

// begin puts an action in the window, waiting for the user to run it.
func (a *actionRun) begin(title string, argv []string, input string) {
	a.state = ActionPending
	a.title = title
	a.argv = argv
	a.input = input
	a.output = nil
	a.err = nil
	a.events = nil
}

// open reports whether a window shows an action.
func (a *actionRun) open() bool { return a.state != actionIdle }

// busy reports whether the command runs now.
func (a *actionRun) busy() bool { return a.state == ActionRunning }

// view returns the window description. It reports false when no
// window is open.
func (a *actionRun) view() (ActionView, bool) {
	if !a.open() {
		return ActionView{}, false
	}
	return ActionView{
		Title:       a.title,
		Command:     strings.Join(a.argv, " "),
		Output:      a.output,
		State:       a.state,
		Err:         a.err,
		HiddenInput: a.input != "",
	}, true
}

// close drops the window.
func (a *actionRun) close() {
	a.state = actionIdle
	a.title = ""
	a.argv = nil
	a.input = ""
	a.output = nil
	a.err = nil
	a.events = nil
}

// start runs the command of a pending action and returns the first
// event wait. A screen calls it when the user confirms the window.
func (a *actionRun) start(streamer sys.Streamer) Cmd {
	if a.state != ActionPending {
		return nil
	}
	a.state = ActionRunning
	a.events = sys.StartAction(context.Background(), streamer, a.argv, a.input)
	return waitActionEvent(a.events)
}

// event applies one stream event. It reports true when the command
// ended; the screen then gives the event its meaning and reloads.
func (a *actionRun) event(event sys.ActionEvent) bool {
	if !event.Done {
		a.addLine(event.Line)
		return false
	}
	a.events = nil
	if event.Err != nil {
		a.state = ActionFailed
		a.err = failureReason(event.Err, a.output)
		return true
	}
	a.state = ActionDone
	return true
}

// addLine appends one output line, dropping the oldest when the
// buffer is full.
func (a *actionRun) addLine(line string) {
	a.output = append(a.output, line)
	if len(a.output) > actionOutputLines {
		a.output = a.output[len(a.output)-actionOutputLines:]
	}
}

// waitActionEvent returns a command that waits for the next stream
// event. An already closed stream reports the end, so a screen never
// waits forever.
func waitActionEvent(events <-chan sys.ActionEvent) Cmd {
	return func() Msg {
		event, ok := <-events
		if !ok {
			return actionEventMsg{event: sys.ActionEvent{Done: true}}
		}
		return actionEventMsg{event: event}
	}
}

// actionEventMsg carries one streamed event to the screen.
type actionEventMsg struct {
	event sys.ActionEvent
}

// failureReason adds the last printed line to the error of a failed
// command, so the window shows the reason the command gave. A command
// that printed nothing keeps its own error.
func failureReason(err error, output []string) error {
	for _, o := range slices.Backward(output) {
		if line := strings.TrimSpace(o); line != "" {
			return fmt.Errorf("%w: %s", err, line)
		}
	}
	return err
}
