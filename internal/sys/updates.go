package sys

import (
	"context"
	"strings"
	"time"

	"github.com/cheatsnake/minitower/internal/pkg/cache"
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

// listsCacheKey is the cache entry that holds the time of the last
// package list update through the app.
const listsCacheKey = "updated"

// ListsRecorder remembers when the package lists were last refreshed.
// The app keeps its own date: the file times of apt answer the wrong
// question on systems with a daily apt timer, because the timer
// refreshes the lists and stamps them every day.
type ListsRecorder interface {
	// Last returns the time of the last refresh through the app.
	Last() (time.Time, bool)
	// Mark records one finished refresh at at.
	Mark(at time.Time)
}

// ListsCache keeps the time of the last package list refresh in a
// cache file. A missing entry means no refresh through the app yet.
type ListsCache struct {
	Cache *cache.Store
}

// NewListsCache returns a recorder that keeps its date in store.
func NewListsCache(store *cache.Store) ListsCache {
	return ListsCache{Cache: store}
}

// Last implements ListsRecorder. The date sits in the fetch time of
// the entry: it is the moment of the update.
func (c ListsCache) Last() (time.Time, bool) {
	entry, ok := c.Cache.Get(listsCacheKey)
	if !ok || entry.FetchedAt.IsZero() {
		return time.Time{}, false
	}
	return entry.FetchedAt, true
}

// Mark implements ListsRecorder. A failed write only costs the date,
// so the caller may ignore it.
func (c ListsCache) Mark(at time.Time) {
	_ = c.Cache.Put(listsCacheKey, cache.Entry{FetchedAt: at})
}
