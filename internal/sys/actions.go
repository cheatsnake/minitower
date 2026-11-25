package sys

import (
	"context"
	"errors"
)

// UpgradeCommand returns the command that upgrades the named packages
// to their newest versions. The command never asks a question: dpkg
// keeps the old configuration files on a conflict, and the action
// environment answers every package question with its default.
func UpgradeCommand(names []string) []string {
	args := []string{
		"apt-get",
		"install",
		"--yes",
		"-o", "Dpkg::Options::=--force-confdef",
		"-o", "Dpkg::Options::=--force-confold",
	}
	return append(args, names...)
}

// RestartCommand returns the command that restarts the named systemd
// units. One command restarts them all; systemd names the units that
// failed.
func RestartCommand(units []string) []string {
	return append([]string{"systemctl", "restart"}, units...)
}

// UpdateListsCommand returns the command that refreshes the package
// indexes. It asks no question, and apt itself stamps the success
// time, so the age of the lists is honest after the run.
func UpdateListsCommand() []string {
	return []string{"apt-get", "update"}
}

// ActionEvent is one piece of a running action: an output line, or the
// end of the command with its error.
type ActionEvent struct {
	Line string // one printed line, when the command runs
	Done bool   // the command ended; Line is empty
	Err  error  // why the command failed, when Done and Err is set
}

// StartAction runs the command in its own goroutine and streams its
// output as events. The channel closes after the end event, so the
// reader stops waiting on Done. The goroutine lives here, never in a
// screen: screens only wait for the next event.
func StartAction(ctx context.Context, streamer Streamer, argv []string) <-chan ActionEvent {
	events := make(chan ActionEvent, 64)
	if streamer == nil {
		events <- ActionEvent{Done: true, Err: errors.New("no action runner configured")}
		close(events)
		return events
	}
	if len(argv) == 0 {
		events <- ActionEvent{Done: true, Err: errors.New("empty command")}
		close(events)
		return events
	}
	go func() {
		defer close(events)
		err := streamer.Stream(ctx, func(line string) {
			events <- ActionEvent{Line: line}
		}, argv[0], argv[1:]...)
		events <- ActionEvent{Done: true, Err: err}
	}()
	return events
}
