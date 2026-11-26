package sys

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// The journal fixtures. journalctl prints the oldest line first.
const journalErrorsFixture = `2026-11-26T08:00:01+0000 host systemd[1]: Failed to start nginx.service - A high performance web server.
2026-11-26T08:05:00+0000 host kernel: Out of memory: Killed process 1234 (postgres) total-vm:8192kB
`

const journalContextFixture = `2026-11-26T08:04:00+0000 host sshd[1234]: Accepted publickey for root from 203.0.113.7 port 50234 ssh2
2026-11-26T08:05:00+0000 host sshd[1234]: error: kex_exchange_identification: read: Connection reset by peer
`

// The commands of the journal screen: kept literal, so a changed read
// fails the test.
const (
	journalErrorsCmd = "journalctl --no-pager -q -o short-iso -p 0..3 --since 24 hours ago -n 150"
	journalProbeCmd  = "journalctl --no-pager -q -o short-iso -n 1 _PID=1"
)

func journalRunner(errorsOut, probeOut string) *cmdRunner {
	return &cmdRunner{answers: map[string]cmdResult{
		journalErrorsCmd: {out: errorsOut},
		journalProbeCmd:  {out: probeOut},
	}}
}

func TestJournalCommands(t *testing.T) {
	if got := strings.Join(JournalErrorsCommand(), " "); got != journalErrorsCmd {
		t.Errorf("errors command = %q, want %q", got, journalErrorsCmd)
	}
}

func TestJournalContextCommand(t *testing.T) {
	unit := "journalctl --no-pager -q -o short-iso -n 20 -t sshd"
	if got := strings.Join(JournalContextCommand("sshd"), " "); got != unit {
		t.Errorf("unit command = %q, want %q", got, unit)
	}
	kernel := "journalctl --no-pager -q -o short-iso -n 20 -k"
	if got := strings.Join(JournalContextCommand("kernel"), " "); got != kernel {
		t.Errorf("kernel command = %q, want %q", got, kernel)
	}
}

func TestParseJournalEntries(t *testing.T) {
	const out = `2026-11-26T08:00:01+0000 host systemd[1]: Failed to start nginx.service.
-- No entries --
2026-11-26T08:05:00+0000 host kernel: Out of memory: Killed process 1234 (postgres)
2026-11-26T08:06:00+0000 host sshd[1234]: error: connection reset
    at main.main (main.go:12)
broken line at the end without a timestamp
`
	entries := ParseJournalEntries(out)
	if len(entries) != 3 {
		t.Fatalf("got %d entries, want 3 (the banner and the raw lines follow)", len(entries))
	}
	wantUnits := []string{"systemd", "kernel", "sshd"}
	for i, want := range wantUnits {
		if entries[i].Unit != want {
			t.Errorf("entry %d unit = %q, want %q", i, entries[i].Unit, want)
		}
	}
	if !entries[0].When.Equal(time.Date(2026, 11, 26, 8, 0, 1, 0, time.UTC)) {
		t.Errorf("entry 0 when = %v", entries[0].When)
	}
	// The raw lines below a message belong to it: journalctl prints a
	// multi-line message this way.
	wantMessage := "error: connection reset\n    at main.main (main.go:12)\nbroken line at the end without a timestamp"
	if entries[2].Message != wantMessage {
		t.Errorf("entry 2 message = %q, want %q", entries[2].Message, wantMessage)
	}
}

func TestParseJournalEntriesEmpty(t *testing.T) {
	for name, out := range map[string]string{
		"empty output": "",
		"no entries":   "-- No entries --\n",
		"broken lines": "broken line\nanother broken one\n",
	} {
		if got := ParseJournalEntries(out); len(got) != 0 {
			t.Errorf("%s: got %d entries, want none", name, len(got))
		}
	}
}

func TestParseJournalEntriesColonZone(t *testing.T) {
	entries := ParseJournalEntries("2026-11-26T19:23:24+03:00 host sshd[1]: error: connection reset\n")
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	if _, offset := entries[0].When.Zone(); offset != 3*60*60 {
		t.Errorf("zone offset = %d seconds, want +3h", offset)
	}
}

func TestReadJournal(t *testing.T) {
	const probe = "2026-11-26T08:00:00+0000 host systemd[1]: Started systemd-journald.\n"
	run := journalRunner(journalErrorsFixture, probe)
	read := ReadJournal(context.Background(), run)

	if read.Access != JournalAccessFull {
		t.Errorf("access = %v, want full", read.Access)
	}
	if read.Missing {
		t.Error("journalctl is present; missing should stay false")
	}
	if read.Err != nil {
		t.Fatalf("read error = %v", read.Err)
	}
	if len(read.Entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(read.Entries))
	}
	// The list reads top down in time order: newest first.
	if read.Entries[0].Unit != "kernel" || read.Entries[1].Unit != "systemd" {
		t.Errorf("error order = %q, %q, want kernel first",
			read.Entries[0].Unit, read.Entries[1].Unit)
	}
	if len(run.commands) != 2 {
		t.Errorf("commands = %v, want two reads", run.commands)
	}
}

func TestReadJournalAccess(t *testing.T) {
	const probe = "2026-11-26T08:00:00+0000 host systemd[1]: Started systemd-journald.\n"

	// A PID 1 message proves that the account sees system messages.
	read := ReadJournal(context.Background(), journalRunner("", probe))
	if read.Access != JournalAccessFull {
		t.Errorf("probed access = %v, want full", read.Access)
	}

	// An empty probe means the account reads only its own journal.
	read = ReadJournal(context.Background(), journalRunner("", ""))
	if read.Access != JournalAccessLimited {
		t.Errorf("empty probe access = %v, want limited", read.Access)
	}

	// A probe that cannot run stays unknown: the screen then claims
	// nothing about the access.
	run := &cmdRunner{answers: map[string]cmdResult{
		journalErrorsCmd: {out: ""},
	}}
	if read := ReadJournal(context.Background(), run); read.Access != JournalAccessUnknown {
		t.Errorf("broken probe: access = %v, want unknown", read.Access)
	}
}

func TestReadJournalError(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		journalErrorsCmd: {err: errors.New("journal read failed")},
		journalProbeCmd:  {out: "system line\n"},
	}}
	read := ReadJournal(context.Background(), run)
	if read.Err == nil {
		t.Error("a broken read should keep its error")
	}
	if len(read.Entries) != 0 {
		t.Errorf("entries = %v, want none", read.Entries)
	}
	if read.Missing {
		t.Error("a failed read is not a missing command")
	}
	if read.Access != JournalAccessFull {
		t.Errorf("access = %v, want the probe result", read.Access)
	}
}

func TestReadJournalMissing(t *testing.T) {
	missing := fmt.Errorf("run journalctl: %w", exec.ErrNotFound)
	run := &cmdRunner{answers: map[string]cmdResult{
		journalErrorsCmd: {err: missing},
		journalProbeCmd:  {out: "system line\n"},
	}}
	if read := ReadJournal(context.Background(), run); !read.Missing {
		t.Error("a missing journalctl should mark the read missing")
	}
}

func TestReadJournalLimit(t *testing.T) {
	var b strings.Builder
	for i := range JournalLimit + 10 {
		fmt.Fprintf(&b, "2026-11-26T10:%02d:00+0000 host unit%d[1]: message %d\n", i%60, i, i)
	}
	read := ReadJournal(context.Background(), journalRunner(b.String(), "system line\n"))
	if len(read.Entries) != JournalLimit {
		t.Fatalf("got %d entries, want %d", len(read.Entries), JournalLimit)
	}
	// The cut keeps the newest messages.
	if got := read.Entries[0].Message; got != fmt.Sprintf("message %d", JournalLimit+9) {
		t.Errorf("first message = %q, want the newest", got)
	}
	if got := read.Entries[JournalLimit-1].Message; got != "message 10" {
		t.Errorf("last message = %q, want message 10", got)
	}
}

func TestReadJournalContext(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"journalctl --no-pager -q -o short-iso -n 20 -t sshd": {out: journalContextFixture},
	}}
	entries, err := ReadJournalContext(context.Background(), run, "sshd")
	if err != nil {
		t.Fatalf("context read: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("got %d context lines, want 2", len(entries))
	}
	// The context keeps the print order: oldest first.
	if !strings.Contains(entries[0].Message, "Accepted publickey") {
		t.Errorf("first context line = %+v, want the oldest", entries[0])
	}

	run = &cmdRunner{answers: map[string]cmdResult{
		"journalctl --no-pager -q -o short-iso -n 20 -t sshd": {err: errors.New("read failed")},
	}}
	if _, err := ReadJournalContext(context.Background(), run, "sshd"); err == nil {
		t.Error("a failed context read should pass its error through")
	}
}
