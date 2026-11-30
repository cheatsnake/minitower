package sys

import (
	"context"
	"errors"
	"fmt"
	"strconv"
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
// failed. A stopped unit starts again.
func RestartCommand(units []string) []string {
	return append([]string{"systemctl", "restart"}, units...)
}

// StopCommand returns the command that stops a systemd unit.
func StopCommand(unit string) []string {
	return []string{"systemctl", "stop", unit}
}

// UpdateListsCommand returns the command that refreshes the package
// indexes. It asks no question, and apt itself stamps the success
// time, so the age of the lists is honest after the run.
func UpdateListsCommand() []string {
	return []string{"apt-get", "update"}
}

// UFWAllowCommand returns the command that opens the port in the ufw
// firewall. proto is "tcp" or "udp".
func UFWAllowCommand(port int, proto string) []string {
	return []string{"ufw", "allow", ufwPortRule(port, proto)}
}

// UFWDenyCommand returns the command that blocks the port in the ufw
// firewall.
func UFWDenyCommand(port int, proto string) []string {
	return []string{"ufw", "deny", ufwPortRule(port, proto)}
}

// UFWDeleteAllowCommand returns the command that removes an allow
// rule of the port, so the default policy governs it again.
func UFWDeleteAllowCommand(port int, proto string) []string {
	return []string{"ufw", "delete", "allow", ufwPortRule(port, proto)}
}

// UFWDeleteDenyCommand returns the command that removes a deny rule
// of the port, so the default policy governs it again.
func UFWDeleteDenyCommand(port int, proto string) []string {
	return []string{"ufw", "delete", "deny", ufwPortRule(port, proto)}
}

// ufwPortRule names one port with its protocol: "3000/tcp".
func ufwPortRule(port int, proto string) string {
	if proto == "" {
		return strconv.Itoa(port)
	}
	return fmt.Sprintf("%d/%s", port, proto)
}

// KillCommand returns the command that asks the process to stop.
func KillCommand(pid int) []string {
	return []string{"kill", strconv.Itoa(pid)}
}

// KillForceCommand returns the command that stops the process at
// once. A process that ignores SIGTERM needs it.
func KillForceCommand(pid int) []string {
	return []string{"kill", "-9", strconv.Itoa(pid)}
}

// DockerStopCommand returns the command that stops a container.
func DockerStopCommand(name string) []string {
	return []string{"docker", "stop", name}
}

// Fail2banBanCommand returns the command that bans a host in a jail.
func Fail2banBanCommand(jail, ip string) []string {
	return []string{"fail2ban-client", "set", jail, "banip", ip}
}

// Fail2banUnbanCommand returns the command that unbans hosts in a
// jail. One unbanip call takes every host, so a whole jail is unbanned
// with one command.
func Fail2banUnbanCommand(jail string, ips []string) []string {
	args := []string{"fail2ban-client", "set", jail, "unbanip"}
	return append(args, ips...)
}

// ActionEvent is one piece of a running action: an output line, or the
// end of the command with its error.
type ActionEvent struct {
	Line string // one printed line, when the command runs
	Done bool   // the command ended; Line is empty
	Err  error  // why the command failed, when Done and Err is set
}

// StartAction runs the command in its own goroutine and streams its
// output as events. input, when not empty, is sent to the command as
// its standard input, hidden from the command window. The channel
// closes after the end event, so the reader stops waiting on Done. The
// goroutine lives here, never in a screen: screens only wait for the
// next event.
func StartAction(ctx context.Context, streamer Streamer, argv []string, input string) <-chan ActionEvent {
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
		var err error
		if input == "" {
			err = streamer.Stream(ctx, func(line string) {
				events <- ActionEvent{Line: line}
			}, argv[0], argv[1:]...)
		} else if inputer, ok := streamer.(InputStreamer); ok {
			err = inputer.StreamInput(ctx, input, func(line string) {
				events <- ActionEvent{Line: line}
			}, argv[0], argv[1:]...)
		} else {
			err = errors.New("the action runner cannot send hidden input")
		}
		events <- ActionEvent{Done: true, Err: err}
	}()
	return events
}
