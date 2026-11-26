package sys

import (
	"context"
	"strconv"
	"strings"
)

// Fail2banState is the state of the fail2ban service.
type Fail2banState uint8

const (
	// Fail2banUnknown means the service state could not be read.
	Fail2banUnknown Fail2banState = iota
	// Fail2banMissing means fail2ban is not installed.
	Fail2banMissing
	// Fail2banInactive means fail2ban is installed but not running.
	Fail2banInactive
	// Fail2banActive means the fail2ban server answers.
	Fail2banActive
)

// Fail2banJail is one jail of fail2ban: its counters, the log sources
// of its filter, and the hosts it bans now.
type Fail2banJail struct {
	Name        string
	NowFailed   int      // failed matches in the window
	TotalFailed int      // failed matches since the start
	Files       []string // log files the filter watches
	Journal     string   // systemd journal matches, when the filter uses the journal
	NowBanned   int      // hosts banned now
	TotalBanned int      // hosts banned since the start
	Banned      []string // the hosts banned now
	Err         error    // why the status of this jail could not be read
}

// Fail2banRead is the result of one fail2ban read. The service state
// and the jail list fail on their own: a server that runs but refuses
// its client keeps its state and reports the jail error.
type Fail2banRead struct {
	State    Fail2banState
	Jails    []Fail2banJail // when active
	JailsErr error          // the jail list could not be read
}

// ReadFail2ban reads the fail2ban service state and every jail. The
// server status names the jails; one status read per jail fills their
// counters and banned hosts.
func ReadFail2ban(ctx context.Context, run Runner) Fail2banRead {
	out, err := run.Run(ctx, "fail2ban-client", "status")
	if err != nil {
		if IsCommandMissing(err) {
			return Fail2banRead{State: Fail2banMissing}
		}
		return fail2banDown(ctx, run, err)
	}
	read := Fail2banRead{State: Fail2banActive}
	names := ParseFail2banJails(out)
	for _, name := range names {
		read.Jails = append(read.Jails, readFail2banJail(ctx, run, name))
	}
	return read
}

// fail2banDown tells a stopped service from a server that runs but
// refused the client: without root the socket is not readable.
func fail2banDown(ctx context.Context, run Runner, clientErr error) Fail2banRead {
	out, err := run.Run(ctx, "systemctl", "is-active", "fail2ban")
	if err == nil && strings.TrimSpace(out) == "active" {
		return Fail2banRead{State: Fail2banActive, JailsErr: clientErr}
	}
	return Fail2banRead{State: Fail2banInactive}
}

// readFail2banJail reads the status of one jail. A failed read keeps
// the jail with its error, so the screen can still name it.
func readFail2banJail(ctx context.Context, run Runner, name string) Fail2banJail {
	out, err := run.Run(ctx, "fail2ban-client", "status", name)
	jail := ParseFail2banJail(out)
	jail.Name = name
	jail.Err = err
	return jail
}

// ParseFail2banJails returns the jail names of `fail2ban-client
// status` output. Broken lines are skipped, never fatal.
func ParseFail2banJails(out string) []string {
	for line := range strings.SplitSeq(out, "\n") {
		_, value, ok := strings.Cut(line, "Jail list:")
		if !ok {
			continue
		}
		var names []string
		for name := range strings.SplitSeq(value, ",") {
			if name = strings.TrimSpace(name); name != "" {
				names = append(names, name)
			}
		}
		return names
	}
	return nil
}

// ParseFail2banJail parses `fail2ban-client status <jail>` output: the
// failed and banned counters, the watched log files or journal
// matches, and the banned hosts. Broken lines are skipped, never
// fatal.
func ParseFail2banJail(out string) Fail2banJail {
	var jail Fail2banJail
	for line := range strings.SplitSeq(out, "\n") {
		switch {
		case strings.Contains(line, "Currently failed:"):
			jail.NowFailed = fail2banCount(line, "Currently failed:")
		case strings.Contains(line, "Total failed:"):
			jail.TotalFailed = fail2banCount(line, "Total failed:")
		case strings.Contains(line, "Currently banned:"):
			jail.NowBanned = fail2banCount(line, "Currently banned:")
		case strings.Contains(line, "Total banned:"):
			jail.TotalBanned = fail2banCount(line, "Total banned:")
		case strings.Contains(line, "Banned IP list:"):
			jail.Banned = strings.Fields(fail2banField(line, "Banned IP list:"))
		case strings.Contains(line, "File list:"):
			jail.Files = strings.Fields(fail2banField(line, "File list:"))
		case strings.Contains(line, "Journal matches:"):
			jail.Journal = fail2banField(line, "Journal matches:")
		}
	}
	return jail
}

// fail2banCount reads the number after a key. A broken number counts
// as zero.
func fail2banCount(line, key string) int {
	count, err := strconv.Atoi(fail2banField(line, key))
	if err != nil {
		return 0
	}
	return count
}

// fail2banField returns the text after a key of one output line.
func fail2banField(line, key string) string {
	_, value, ok := strings.Cut(line, key)
	if !ok {
		return ""
	}
	return strings.TrimSpace(value)
}
