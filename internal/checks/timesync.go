package checks

import (
	"context"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
)

// timeSyncMaxOffset is the largest clock error the check accepts: a
// clock further off breaks certificate checks and makes log times
// useless.
const timeSyncMaxOffset = 3 * time.Second

// timeSync is the issue of the system clock: the time must come from
// the network and stay close to it.
var timeSync = Def{
	ID:       "time-sync",
	Title:    "Keep the clock in sync",
	Severity: Warning,
	Why: "TLS certificates, backups, and logs all trust the clock. A clock " +
		"that drifts breaks certificate checks and makes the times in logs " +
		"compare wrong. Network time sync keeps the error under a second.",
	Steps: []Step{
		{
			Description: "Turn network time sync on. It starts the installed service, chrony or systemd-timesyncd.",
			Command:     []string{"timedatectl", "set-ntp", "true"},
			NeedsRoot:   true,
		},
		{
			Description: "Install chrony when no time service answered the step above. Debian and Ubuntu install it with the standard system.",
			Command:     []string{"apt-get", "install", "--yes", "chrony"},
			NeedsRoot:   true,
		},
		{
			Description: "Step the clock to the right time at once. chrony corrects slowly by default, so a big error needs this push.",
			Command:     []string{"chronyc", "makestep"},
			NeedsRoot:   true,
		},
	},
	Detect: detectTimeSync,
}

// detectTimeSync reads the sync state and, when chrony answers, the
// offset it measured. timesyncd reports no offset to the command
// line, so the sync state alone answers there.
func detectTimeSync(ctx context.Context, run sys.Runner) (Finding, error) {
	read := sys.ReadTimeSync(ctx, run)
	if read.Err != nil {
		return Finding{}, read.Err
	}
	switch {
	case !read.NTP:
		return Finding{Details: "time sync is off"}, nil
	case !read.Synced:
		return Finding{Details: "sync is on, but the clock is not synced yet"}, nil
	case read.OffsetKnown && read.Offset > timeSyncMaxOffset:
		return Finding{Details: "clock is " + read.Offset.String() + " off NTP time"}, nil
	}
	details := "clock is synced"
	if read.OffsetKnown {
		details = "clock is " + read.Offset.String() + " off NTP time"
	}
	return Finding{Solved: true, Details: details}, nil
}
