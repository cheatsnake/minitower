package sys

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"
)

// TimeSyncState is the clock state timedatectl reports.
type TimeSyncState struct {
	NTP    bool // network time sync is enabled
	Synced bool // the kernel reports the clock as synced
}

// TimeSyncRead is the result of one time sync read: whether network
// time sync is on and the clock is synced, plus the offset chrony
// measured when it answers. systemd-timesyncd reports no offset to
// the command line, so OffsetKnown stays false there.
type TimeSyncRead struct {
	NTP         bool
	Synced      bool
	Offset      time.Duration // chrony's estimate of the clock error, as a magnitude
	OffsetKnown bool
	Err         error // why the sync state could not be read
}

// ReadTimeSync reads the system clock state and, when chrony is
// installed, the offset chrony measured. A missing chrony is a plain
// state: timesyncd reports no offset, so the sync state alone answers
// then.
func ReadTimeSync(ctx context.Context, run Runner) TimeSyncRead {
	out, err := run.Run(ctx, "timedatectl", "show")
	if err != nil {
		return TimeSyncRead{Err: err}
	}
	state, ok := ParseTimedateShow(out)
	if !ok {
		return TimeSyncRead{Err: errors.New("timedatectl printed no time sync state")}
	}
	read := TimeSyncRead{NTP: state.NTP, Synced: state.Synced}
	if offset, ok := readChronyOffset(ctx, run); ok {
		read.Offset, read.OffsetKnown = offset, true
	}
	return read
}

// ParseTimedateShow parses timedatectl show output: KEY=value lines
// with NTP and NTPSynchronized among them. It reports false when the
// output lacks a full sync state.
func ParseTimedateShow(out string) (TimeSyncState, bool) {
	var state TimeSyncState
	foundNTP, foundSynced := false, false
	for line := range strings.SplitSeq(out, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		on := strings.TrimSpace(value) == "yes"
		switch key {
		case "NTP":
			state.NTP, foundNTP = on, true
		case "NTPSynchronized":
			state.Synced, foundSynced = on, true
		}
	}
	return state, foundNTP && foundSynced
}

// readChronyOffset asks chrony for its clock estimate. A missing or
// silent chrony tells nothing: the offset stays unknown.
func readChronyOffset(ctx context.Context, run Runner) (time.Duration, bool) {
	out, err := run.Run(ctx, "chronyc", "tracking")
	if err != nil {
		return 0, false
	}
	return ParseChronyOffset(out)
}

// ParseChronyOffset parses the System time line of chronyc tracking:
// "System time : 0.000006523 seconds slow of NTP time". The sign does
// not matter for the threshold, so only the magnitude comes back.
func ParseChronyOffset(out string) (time.Duration, bool) {
	for line := range strings.SplitSeq(out, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || strings.TrimSpace(key) != "System time" {
			continue
		}
		fields := strings.Fields(value)
		if len(fields) < 3 || fields[1] != "seconds" {
			return 0, false
		}
		if fields[2] != "fast" && fields[2] != "slow" {
			return 0, false
		}
		seconds, err := strconv.ParseFloat(fields[0], 64)
		if err != nil || seconds < 0 {
			return 0, false
		}
		return time.Duration(seconds * float64(time.Second)), true
	}
	return 0, false
}
