// Package checks holds the security issues of the checklist: one Def
// per issue, each with a detector that reads the system through a
// sys.Runner and the steps that fix it. The package is plain Go: no
// interface library, no terminal output.
package checks

import (
	"context"

	"github.com/cheatsnake/minitower/internal/sys"
)

// Severity is how bad an open issue is.
type Severity uint8

const (
	// Critical marks an issue that opens the system to attacks now.
	Critical Severity = iota
	// Warning marks an issue that should be fixed soon.
	Warning
)

// Finding is what one check found on this system.
type Finding struct {
	// Solved reports that the issue is not present.
	Solved bool
	// Details tells the current state in one short line, e.g. "ufw is
	// off". The guide window shows it under the issue title.
	Details string
}

// Step is one move that helps to solve an issue.
type Step struct {
	// Description says what the step does, e.g. "Turn the firewall
	// on".
	Description string
	// Command is the argv that runs the step. The guide window shows
	// it, and enter runs it through the action runner. A nil Command
	// is a manual step: the guide explains it, but nothing runs.
	Command []string
	// NeedsRoot marks a command that only root can run.
	NeedsRoot bool
}

// Def is one issue of the security checklist.
type Def struct {
	// ID names the issue. The screen keeps its cursor and its guide
	// window on the issue by this name.
	ID string
	// Title is the action the user should do, e.g. "Turn the firewall
	// on". Open rows show it after the ✗ or △ mark, solved rows after
	// the ✓ mark.
	Title string
	// Severity is how bad the open issue is.
	Severity Severity
	// Why tells why the issue matters, in simple English. The guide
	// window shows it.
	Why string
	// Steps are the moves that fix the issue, in run order.
	Steps []Step
	// Detect reads the system and reports whether the issue is
	// present. A broken read returns the error; the screen shows the
	// issue as unread then.
	Detect func(ctx context.Context, run sys.Runner) (Finding, error)
}

// All lists every issue of the checklist, in no fixed order: the
// screen sorts the rows by severity and state.
var All = []Def{
	firewall,
	journal,
	timeSync,
	autoUpdates,
	adminUser,
	sshPassword,
	sshRootLogin,
	fail2ban,
}
