package sys

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"time"
)

// JournalEntry is one important journal message.
type JournalEntry struct {
	When    time.Time
	Unit    string // the syslog identifier: sshd, systemd, kernel
	Message string // the whole text; a multi-line message keeps its lines
}

// JournalWindow is the time window of the journal screen.
const JournalWindow = "24 hours"

// JournalSince is the same window in the journalctl syntax.
const JournalSince = JournalWindow + " ago"

// JournalLimit caps each priority list: only the newest messages
// matter for the journal screen.
const JournalLimit = 150

// JournalContextLines bounds the context read of one unit.
const JournalContextLines = 20

// JournalAccess tells whether the account reads the whole system
// journal. A user without access sees only their own messages, so an
// empty list would hide real system errors.
type JournalAccess uint8

const (
	// JournalAccessUnknown means the access could not be read.
	JournalAccessUnknown JournalAccess = iota
	// JournalAccessFull means the account reads the system journal.
	JournalAccessFull
	// JournalAccessLimited means the account reads only its own messages.
	JournalAccessLimited
)

// JournalRead is the result of one journal read.
type JournalRead struct {
	Entries []JournalEntry
	Err     error
	Access  JournalAccess
	Missing bool // journalctl is not installed
}

// JournalErrorsCommand returns the read of the error messages:
// priority err and worse, of the last day, newest last.
func JournalErrorsCommand() []string { return journalListCommand("0..3") }

// journalListCommand builds the priority read. The priority is a
// numeric range: a range keeps its exact meaning on every systemd
// version, where a single level word has not.
func journalListCommand(priority string) []string {
	return []string{
		"journalctl", "--no-pager", "-q", "-o", "short-iso",
		"-p", priority, "--since", JournalSince,
		"-n", strconv.Itoa(JournalLimit),
	}
}

// JournalContextCommand returns the read of the last lines of one
// syslog identifier. The kernel log goes under its own filter.
func JournalContextCommand(unit string) []string {
	if unit == "kernel" {
		return []string{
			"journalctl", "--no-pager", "-q", "-o", "short-iso",
			"-n", strconv.Itoa(JournalContextLines), "-k",
		}
	}
	return []string{
		"journalctl", "--no-pager", "-q", "-o", "short-iso",
		"-n", strconv.Itoa(JournalContextLines), "-t", unit,
	}
}

// ReadJournal reads the important messages of the last day: the
// errors, and whether this account sees the whole system journal. The
// access probe fails on its own; a broken message read keeps it.
func ReadJournal(ctx context.Context, run Runner) JournalRead {
	read := JournalRead{Access: journalAccess(ctx, run)}
	argv := JournalErrorsCommand()
	out, err := run.Run(ctx, argv[0], argv[1:]...)
	if err != nil {
		read.Err = err
		read.Missing = IsCommandMissing(err)
		return read
	}
	// The messages come back newest first, cut to the limit.
	entries := ParseJournalEntries(out)
	slices.Reverse(entries)
	if len(entries) > JournalLimit {
		entries = entries[:JournalLimit]
	}
	read.Entries = entries
	return read
}

// ReadJournalContext reads the last lines of one unit, so the detail
// page can show what led to an important message. The lines keep the
// print order: oldest first.
func ReadJournalContext(ctx context.Context, run Runner, unit string) ([]JournalEntry, error) {
	argv := JournalContextCommand(unit)
	out, err := run.Run(ctx, argv[0], argv[1:]...)
	if err != nil {
		return nil, err
	}
	return ParseJournalEntries(out), nil
}

// journalAccess probes the system journal: a message of PID 1 proves
// that the account sees system messages. Group names alone would miss
// systems that grant the journal with an access control list.
func journalAccess(ctx context.Context, run Runner) JournalAccess {
	out, err := run.Run(ctx, "journalctl",
		"--no-pager", "-q", "-o", "short-iso", "-n", "1", "_PID=1")
	if err != nil {
		return JournalAccessUnknown
	}
	if strings.TrimSpace(out) == "" {
		return JournalAccessLimited
	}
	return JournalAccessFull
}

// ParseJournalEntries parses journalctl short-iso output in print
// order. A line without a timestamp extends the message above it:
// journalctl prints a multi-line message on raw follow-up lines.
// Broken lines are skipped, never fatal.
func ParseJournalEntries(out string) []JournalEntry {
	var entries []JournalEntry
	for line := range strings.SplitSeq(out, "\n") {
		if entry, ok := parseJournalLine(line); ok {
			entries = append(entries, entry)
			continue
		}
		if len(entries) == 0 || strings.TrimSpace(line) == "" || strings.HasPrefix(line, "-- ") {
			continue
		}
		entries[len(entries)-1].Message += "\n" + line
	}
	return entries
}

// parseJournalLine reads one short-iso line:
// <time> <host> <unit>[<pid>]: <message>
func parseJournalLine(line string) (JournalEntry, bool) {
	timeEnd := strings.IndexByte(line, ' ')
	if timeEnd < 0 {
		return JournalEntry{}, false
	}
	when, ok := parseShortISOTime(line[:timeEnd])
	if !ok {
		return JournalEntry{}, false
	}
	rest := line[timeEnd+1:]
	hostEnd := strings.IndexByte(rest, ' ')
	if hostEnd < 0 {
		return JournalEntry{}, false
	}
	rest = rest[hostEnd+1:]
	sep := strings.Index(rest, ": ")
	if sep <= 0 {
		return JournalEntry{}, false
	}
	unit := rest[:sep]
	if i := strings.LastIndexByte(unit, '['); i > 0 && strings.HasSuffix(unit, "]") {
		unit = unit[:i]
	}
	return JournalEntry{When: when, Unit: unit, Message: rest[sep+2:]}, true
}

// shortISOTimeLayouts parse the short-iso timestamp. The zone offset
// carries a colon on some systemd versions and none on others.
var shortISOTimeLayouts = []string{
	"2006-01-02T15:04:05-0700",
	time.RFC3339,
}

// parseShortISOTime parses one short-iso timestamp.
func parseShortISOTime(text string) (time.Time, bool) {
	for _, layout := range shortISOTimeLayouts {
		if t, err := time.Parse(layout, text); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}
