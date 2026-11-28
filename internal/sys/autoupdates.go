package sys

import (
	"context"
	"strings"
)

// unattendedPackage is the dpkg name of the tool that applies the
// security updates.
const unattendedPackage = "unattended-upgrades"

// unattendedKey is the apt setting that turns the daily upgrade on.
const unattendedKey = "APT::Periodic::Unattended-Upgrade"

// UnattendedRead is the result of one unattended-upgrades read: whether
// the package is installed and whether apt runs it each day.
type UnattendedRead struct {
	// Installed reports that the unattended-upgrades package is on the
	// system. A missing package is a state, not an error.
	Installed bool
	// AutoUpgrade is the effective APT::Periodic::Unattended-Upgrade
	// value: "1" when the daily run is on, "0" or "" when it is off.
	AutoUpgrade string
	// Err says why the apt configuration could not be read.
	Err error
}

// ReadUnattended reads the package state and the merged apt
// configuration. The package alone is not enough: apt upgrades only
// when the daily run is on. A missing package is a state; only a
// failed apt configuration read is an error.
func ReadUnattended(ctx context.Context, run Runner) UnattendedRead {
	var read UnattendedRead
	if out, err := run.Run(ctx, "dpkg-query", "-W", "-f=${Status}", unattendedPackage); err == nil {
		read.Installed = ParseDpkgStatus(out)
	}
	out, err := run.Run(ctx, "apt-config", "dump")
	if err != nil {
		read.Err = err
		return read
	}
	read.AutoUpgrade = ParseAptPeriodic(out)
	return read
}

// ParseDpkgStatus reports whether a dpkg-query status line says the
// package is installed: "install ok installed".
func ParseDpkgStatus(out string) bool {
	return strings.TrimSpace(out) == "install ok installed"
}

// ParseAptPeriodic reads the effective APT::Periodic::Unattended-Upgrade
// value from apt-config dump output. apt-config prints only the keys
// that a file sets, so an unset key gives "". The last value of the key
// wins, and broken lines are skipped, never fatal.
func ParseAptPeriodic(out string) string {
	value := ""
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 || fields[0] != unattendedKey {
			continue
		}
		value = strings.Trim(strings.TrimSuffix(fields[1], ";"), `"`)
	}
	return value
}
