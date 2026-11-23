package sys

import (
	"context"
	"strings"
)

// PackageUpdate is one package that waits for an upgrade.
type PackageUpdate struct {
	Name     string
	From     string // the version that runs now, when known
	Version  string // the new version
	Security bool   // the upgrade closes a security hole
}

// PendingUpdates returns the packages that can be upgraded. It reads
// the local apt cache, so no root and no network are needed. The
// list is as fresh as the last apt update run.
func PendingUpdates(ctx context.Context, run Runner) ([]PackageUpdate, error) {
	out, err := run.Run(ctx, "apt", "list", "--upgradable")
	if err != nil {
		return nil, err
	}
	return ParseUpgradable(out), nil
}

// ParseUpgradable parses `apt list --upgradable` output. Lines with
// the wrong shape are skipped, never fatal.
func ParseUpgradable(out string) []PackageUpdate {
	var updates []PackageUpdate
	for line := range strings.SplitSeq(out, "\n") {
		if update, ok := parseUpgradableLine(line); ok {
			updates = append(updates, update)
		}
	}
	return updates
}

// parseUpgradableLine reads one line of apt list output:
// name/suite version arch [upgradable from: old version]
func parseUpgradableLine(line string) (PackageUpdate, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 || strings.HasPrefix(line, "Listing") {
		return PackageUpdate{}, false // the banner line, or a broken line
	}
	name, suite, ok := strings.Cut(fields[0], "/")
	if !ok || name == "" || suite == "" {
		return PackageUpdate{}, false
	}
	// A suite can hold several pockets, and any security pocket makes
	// the update a security one.
	security := false
	for pocket := range strings.SplitSeq(suite, ",") {
		if strings.Contains(pocket, "security") {
			security = true
		}
	}
	return PackageUpdate{
		Name:     name,
		From:     installedVersion(line),
		Version:  fields[1],
		Security: security,
	}, true
}

// installedVersion returns the version a package upgrades from: the
// value of the "[upgradable from: ...]" tail. A missing tail gives an
// empty version, never a broken line.
func installedVersion(line string) string {
	_, tail, ok := strings.Cut(line, "[upgradable from:")
	if !ok {
		return ""
	}
	from, _, ok := strings.Cut(tail, "]")
	if !ok {
		return ""
	}
	return strings.TrimSpace(from)
}
