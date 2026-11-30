package sys

import (
	"cmp"
	"context"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ServiceState is the state class of one service unit.
type ServiceState uint8

const (
	// ServiceFailed marks a unit that failed.
	ServiceFailed ServiceState = iota
	// ServiceRunning marks a unit that is active.
	ServiceRunning
	// ServiceStopped marks a unit that is not active.
	ServiceStopped
)

// Service is one systemd service unit.
type Service struct {
	Unit        string       // unit name, e.g. "ssh.service"
	State       ServiceState // failed, running, or stopped
	Sub         string       // systemd sub state: running, exited, dead, failed
	Description string       // one-line description, when systemd prints one
}

// ServicesLimit caps the service list: a long-lived system can carry
// hundreds of units, and the screen only walks the interesting ones.
const ServicesLimit = 200

// UnitLogsLines is how many journal lines the logs window opens with.
const UnitLogsLines = 200

// ServicesCommand returns the read of every service unit, active or
// not. The plain, legend-free form keeps the parser simple.
func ServicesCommand() []string {
	return []string{
		"systemctl", "list-units", "--type=service", "--all",
		"--no-pager", "--plain", "--no-legend",
	}
}

// ServicesRead is the result of one service list read.
type ServicesRead struct {
	Services []Service
	Err      error
	Missing  bool // systemctl is not installed
}

// ReadServices reads the service units of the system.
func ReadServices(ctx context.Context, run Runner) ServicesRead {
	argv := ServicesCommand()
	out, err := run.Run(ctx, argv[0], argv[1:]...)
	if err != nil {
		return ServicesRead{Err: err, Missing: IsCommandMissing(err)}
	}
	return ServicesRead{Services: ParseServices(out)}
}

// ParseServices parses systemctl list-units output: one service per
// line, failed units first, then active ones, then the rest, each
// group by unit name. Broken lines and units that are not installed
// are skipped, never fatal.
func ParseServices(out string) []Service {
	var services []Service
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) > 0 && fields[0] == "●" {
			fields = fields[1:] // the failure bullet of a terminal listing
		}
		if len(fields) < 4 || !strings.HasSuffix(fields[0], ".service") {
			continue
		}
		unit, load, active, sub := fields[0], fields[1], fields[2], fields[3]
		if load == "not-found" || active == "not-found" {
			continue // the unit is named somewhere but not installed
		}
		services = append(services, Service{
			Unit:        unit,
			State:       serviceState(active, sub),
			Sub:         sub,
			Description: strings.Join(fields[4:], " "),
		})
	}
	slices.SortStableFunc(services, func(a, b Service) int {
		if a.State != b.State {
			return cmp.Compare(a.State, b.State)
		}
		return cmp.Compare(a.Unit, b.Unit)
	})
	if len(services) > ServicesLimit {
		services = services[:ServicesLimit]
	}
	return services
}

// serviceState maps the state columns of systemctl to the three
// classes of the screen. A unit that is starting or stopping counts as
// running: it is not stopped.
func serviceState(active, sub string) ServiceState {
	if active == "failed" || sub == "failed" {
		return ServiceFailed
	}
	switch active {
	case "active", "activating", "deactivating", "reloading":
		return ServiceRunning
	}
	return ServiceStopped
}

// ServiceFacts are the details of one unit for its detail page. The
// values come from systemctl show, which prints them machine readable:
// the labels never translate.
type ServiceFacts struct {
	LoadState   string // loaded, not-found, ...
	ActiveState string // active, inactive, failed, ...
	SubState    string // running, exited, dead, failed, ...
	MainPID     int    // 0 when the unit has no main process
	MemoryBytes int64  // -1 when the value is not set
}

// ServiceFactsCommand returns the read of the facts of one unit.
func ServiceFactsCommand(unit string) []string {
	return []string{
		"systemctl", "show", unit, "--no-pager",
		"-p", "LoadState",
		"-p", "ActiveState",
		"-p", "SubState",
		"-p", "MainPID",
		"-p", "MemoryCurrent",
	}
}

// ServiceFactsRead is the result of one facts read.
type ServiceFactsRead struct {
	Facts   ServiceFacts
	Err     error
	Missing bool // systemctl is not installed
}

// ReadServiceFacts reads the facts of one unit.
func ReadServiceFacts(ctx context.Context, run Runner, unit string) ServiceFactsRead {
	argv := ServiceFactsCommand(unit)
	out, err := run.Run(ctx, argv[0], argv[1:]...)
	if err != nil {
		return ServiceFactsRead{Err: err, Missing: IsCommandMissing(err)}
	}
	return ServiceFactsRead{Facts: ParseServiceFacts(out)}
}

// ParseServiceFacts parses systemctl show output: one Key=Value line
// per fact. Unknown keys and broken lines are skipped, never fatal.
func ParseServiceFacts(out string) ServiceFacts {
	facts := ServiceFacts{MemoryBytes: -1}
	for line := range strings.SplitSeq(out, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch key {
		case "LoadState":
			facts.LoadState = value
		case "ActiveState":
			facts.ActiveState = value
		case "SubState":
			facts.SubState = value
		case "MainPID":
			if pid, err := strconv.Atoi(value); err == nil {
				facts.MainPID = pid
			}
		case "MemoryCurrent":
			if value == "" || value == "[not set]" {
				continue
			}
			if bytes, err := strconv.ParseInt(value, 10, 64); err == nil && bytes >= 0 {
				facts.MemoryBytes = bytes
			}
		}
	}
	return facts
}

// UnitLogsCommand returns the read of the last log lines of one unit,
// oldest first.
func UnitLogsCommand(unit string, lines int) []string {
	return []string{
		"journalctl", "--no-pager", "-q", "-o", "short-iso",
		"-u", unit, "-n", strconv.Itoa(lines),
	}
}

// UnitLogsFollowCommand returns the live log stream of one unit. The
// stream starts at the newest line: the window already read the past.
func UnitLogsFollowCommand(unit string) []string {
	return []string{
		"journalctl", "--no-pager", "-q", "-o", "short-iso",
		"-u", unit, "-n", "0", "-f",
	}
}

// UnitLogsRead is the result of one unit log read.
type UnitLogsRead struct {
	Lines   []string
	Err     error
	Missing bool          // journalctl is not installed
	Access  JournalAccess // set only when the read found no lines
}

// ReadUnitLogs reads the last log lines of one unit, oldest first.
// When the read finds nothing, it probes the journal access, so the
// window can tell a quiet unit from an account that cannot see it.
func ReadUnitLogs(ctx context.Context, run Runner, unit string) UnitLogsRead {
	argv := UnitLogsCommand(unit, UnitLogsLines)
	out, err := run.Run(ctx, argv[0], argv[1:]...)
	if err != nil {
		return UnitLogsRead{Err: err, Missing: IsCommandMissing(err)}
	}
	lines := ParseLogLines(out)
	if len(lines) == 0 {
		return UnitLogsRead{Access: journalAccess(ctx, run)}
	}
	return UnitLogsRead{Lines: lines}
}

// ansiEscape matches the color sequences that a command adds when a
// caller forces colors through the environment.
var ansiEscape = regexp.MustCompile("\x1b\\[[0-9;]*[A-Za-z]")

// ParseLogLines splits command output into plain lines. Carriage
// returns and color escapes are dropped, and blank lines are skipped.
func ParseLogLines(out string) []string {
	var lines []string
	for line := range strings.SplitSeq(out, "\n") {
		line = ansiEscape.ReplaceAllString(line, "")
		line = strings.TrimRight(line, " \r\t")
		if strings.TrimSpace(line) == "" {
			continue
		}
		lines = append(lines, line)
	}
	return lines
}
