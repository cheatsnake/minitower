package sys

import (
	"context"
	"strconv"
	"strings"
	"time"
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

// listsStamp is the file apt itself touches after every successful
// package list update, manual or automatic. Even an update that finds
// nothing new stamps it, so its file time is the honest age.
const listsStamp = "/var/lib/apt/periodic/update-success-stamp"

// listsDir holds the downloaded package indexes. Their file times show
// when the mirror content last changed: the fallback for systems
// without the stamp. The lock file and the partial downloads are not
// index files, so they stay out.
const listsDir = "/var/lib/apt/lists"

// ListsUpdated returns when the package indexes were last refreshed.
// The stamp covers every completed update; the index file times catch
// systems without that stamp. When neither can be read, no time is
// known and the caller shows the age as unknown.
func ListsUpdated(ctx context.Context, run Runner) (time.Time, bool, error) {
	// The stamp is optional on small systems: a missing one is not an
	// error of this read.
	when, known := time.Time{}, false
	if out, err := run.Run(ctx, "stat", "-c", "%Y", listsStamp); err == nil {
		if stamp, ok := ParseEpochs(out); ok && (!known || stamp.After(when)) {
			when, known = stamp, true
		}
	}
	out, err := run.Run(ctx, "find", listsDir,
		"-maxdepth", "1", "-type", "f", "!", "-name", "lock",
		"-printf", "%T@\\n")
	if err != nil {
		if known {
			return when, true, nil // the stamp answered
		}
		return time.Time{}, false, err
	}
	if newest, ok := ParseEpochs(out); ok && (!known || newest.After(when)) {
		when, known = newest, true
	}
	return when, known, nil
}

// ParseEpochs reads unix epoch times, one per line: whole seconds from
// stat, or seconds with a fractional part from find -printf %T@. The
// newest line wins; broken lines are skipped, never fatal.
func ParseEpochs(out string) (time.Time, bool) {
	var newest int64
	found := false
	for line := range strings.SplitSeq(out, "\n") {
		sec, _, _ := strings.Cut(line, ".")
		if sec == "" {
			continue // a blank line, or a fraction without a whole part
		}
		value, err := strconv.ParseInt(sec, 10, 64)
		if err != nil {
			continue
		}
		if !found || value > newest {
			newest, found = value, true
		}
	}
	if !found {
		return time.Time{}, false
	}
	return time.Unix(newest, 0), true
}
