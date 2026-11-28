package checks

import (
	"context"

	"github.com/cheatsnake/minitower/internal/sys"
)

// autoUpdates is the issue of patching: an unpatched server keeps every
// security hole that comes out after setup day.
var autoUpdates = Def{
	ID:       "auto-updates",
	Title:    "Install security updates automatically",
	Severity: Warning,
	Why: "Security holes come out in the software of this server every week. " +
		"A server that nobody patches keeps all of them open. The " +
		"unattended-upgrades tool installs the security updates of Debian or " +
		"Ubuntu every day, so the server stays patched on its own.",
	Steps: []Step{
		{
			Description: "Install unattended-upgrades, the tool that applies security updates.",
			Command:     []string{"apt-get", "install", "--yes", "unattended-upgrades"},
			NeedsRoot:   true,
		},
		{
			Description: "Turn the daily run on. It refreshes the package lists and installs the waiting security updates.",
			Command: []string{"bash", "-c",
				`install -d /etc/apt/apt.conf.d && printf 'APT::Periodic::Update-Package-Lists "1";\nAPT::Periodic::Unattended-Upgrade "1";\n' > /etc/apt/apt.conf.d/20auto-upgrades`},
			NeedsRoot: true,
		},
		{
			Description: "Watch a dry run. It prints what a real run would install today, and changes nothing.",
			Command:     []string{"unattended-upgrade", "--dry-run", "--debug"},
			NeedsRoot:   true,
		},
	},
	Detect: detectAutoUpdates,
}

// detectAutoUpdates reads the package state and the effective apt
// configuration. The package alone is not enough: apt upgrades only
// when the daily run is on.
func detectAutoUpdates(ctx context.Context, run sys.Runner) (Finding, error) {
	read := sys.ReadUnattended(ctx, run)
	if read.Err != nil {
		return Finding{}, read.Err
	}
	enabled := read.AutoUpgrade == "1"
	switch {
	case read.Installed && enabled:
		return Finding{Solved: true, Details: "security updates install every day"}, nil
	case enabled:
		return Finding{Details: "the daily upgrade is on, but the package is missing"}, nil
	case read.Installed:
		return Finding{Details: "unattended-upgrades is installed but off"}, nil
	}
	return Finding{Details: "unattended-upgrades is not installed"}, nil
}
