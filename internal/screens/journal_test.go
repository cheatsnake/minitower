package screens

import (
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// The journal fixtures: journalctl prints the oldest line first. The
// errors are one failed unit and one out-of-memory kill.
const journalErrorsFixture = `2026-11-26T08:00:01+0000 host systemd[1]: Failed to start nginx.service - A high performance web server.
2026-11-26T08:05:00+0000 host kernel: Out of memory: Killed process 1234 (postgres) total-vm:8192000kB
`

const journalSystemdContextFixture = `2026-11-26T07:59:00+0000 host systemd[1]: Starting nginx.service - A high performance web server...
2026-11-26T08:00:01+0000 host systemd[1]: Failed to start nginx.service - A high performance web server.
`

const journalKernelContextFixture = `2026-11-26T08:04:00+0000 host kernel: memory pressure detected
2026-11-26T08:05:00+0000 host kernel: Out of memory: Killed process 1234 (postgres)
`

// The journal screen commands: kept literal, so a changed read fails
// the test.
const (
	journalErrorsCmd  = "journalctl --no-pager -q -o short-iso -p 0..3 --since 24 hours ago -n 150"
	journalProbeCmd   = "journalctl --no-pager -q -o short-iso -n 1 _PID=1"
	journalSystemdCmd = "journalctl --no-pager -q -o short-iso -n 20 -t systemd"
	journalKernelCmd  = "journalctl --no-pager -q -o short-iso -n 20 -k"
)

// journalRunner answers the reads of the journal screen.
func journalRunner() *stubRunner {
	return &stubRunner{answers: map[string]stubResult{
		journalErrorsCmd:  {out: journalErrorsFixture},
		journalProbeCmd:   {out: journalSystemdContextFixture},
		journalSystemdCmd: {out: journalSystemdContextFixture},
		journalKernelCmd:  {out: journalKernelContextFixture},
	}}
}

// loadedJournal returns a screen with the fixture read applied.
func loadedJournal(t *testing.T, run *stubRunner) *Journal {
	t.Helper()
	j := NewJournal(run)
	j.Update(j.Init()())
	return j
}

func TestJournalInitLoads(t *testing.T) {
	run := journalRunner()
	j := NewJournal(run)
	msg := j.Init()()
	loaded, ok := msg.(journalLoaded)
	if !ok {
		t.Fatalf("Init produced %T, want journalLoaded", msg)
	}
	if loaded.read.Access != sys.JournalAccessFull || loaded.read.Missing {
		t.Errorf("read = %+v, want a full, present journal", loaded.read)
	}
	if len(loaded.read.Entries) != 2 {
		t.Errorf("entries = %d, want 2", len(loaded.read.Entries))
	}
	if len(run.commands) != 2 {
		t.Errorf("commands = %v, want two reads", run.commands)
	}
}

func TestJournalTableView(t *testing.T) {
	j := loadedJournal(t, journalRunner())
	j.Update(Focus{On: true})

	frame := j.View(80, 24)
	joined := frameText(frame)
	for _, want := range []string{
		"✗ 2 error messages in the last 24 hours.",
		"WHEN", "UNIT", "MESSAGE",
		"kernel", "Out of memory: Killed process",
		"systemd", "Failed to start nginx.service",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q: %q", want, joined)
		}
	}

	// The focused pane paints the cursor row as a bar.
	selected := false
	for _, line := range frame.Lines {
		if len(line) == 1 && line[0].Style == view.StyleSelected {
			selected = true
		}
	}
	if !selected {
		t.Error("the focused pane should paint the cursor row as a bar")
	}
}

func TestJournalDetail(t *testing.T) {
	run := journalRunner()
	j := loadedJournal(t, run)

	// The newest error is the kernel kill. The systemd failure is the
	// second row.
	j.Update(Input{Kind: InputDown})
	_, cmd := j.Update(Input{Kind: InputSelect})
	if j.mode != journalDetail {
		t.Fatalf("mode = %d after enter, want the detail page", j.mode)
	}
	if cmd == nil {
		t.Fatal("opening the detail page should read the context")
	}
	j.Update(cmd())

	joined := frameText(j.View(80, 24))
	for _, want := range []string{
		"Message from systemd",
		"2026-11-26 08:00:01",
		"Failed to start nginx.service - A high performance web server.",
		"Last lines of systemd",
		"Starting nginx.service",
		"esc back",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("detail lost %q: %q", want, joined)
		}
	}
	if contains(j.context, "Out of memory") {
		t.Errorf("the systemd context should hold only systemd lines: %+v", j.context)
	}

	// Esc goes back to the table.
	j.Update(Input{Kind: InputBack})
	if j.mode != journalTable {
		t.Errorf("mode = %d after esc, want the table", j.mode)
	}

	// The kernel message reads the kernel log, not a unit.
	j.Update(Input{Kind: InputUp})
	_, cmd = j.Update(Input{Kind: InputSelect})
	if cmd == nil {
		t.Fatal("opening the kernel message should read the context")
	}
	j.Update(cmd())
	if !slicesContain(run.commands, journalKernelCmd) {
		t.Errorf("commands = %v, want the kernel context read", run.commands)
	}
	joined = frameText(j.View(80, 24))
	if !strings.Contains(joined, "memory pressure detected") {
		t.Errorf("kernel detail lost its context: %q", joined)
	}
}

func TestJournalDetailContextFailure(t *testing.T) {
	run := &stubRunner{answers: map[string]stubResult{
		journalErrorsCmd: {out: journalErrorsFixture},
		journalProbeCmd:  {out: journalSystemdContextFixture},
	}}
	j := loadedJournal(t, run)
	_, cmd := j.Update(Input{Kind: InputSelect})
	if cmd == nil {
		t.Fatal("opening the detail page should read the context")
	}
	j.Update(cmd())

	joined := frameText(j.View(80, 24))
	for _, want := range []string{
		"Out of memory: Killed process",
		"Cannot read the last lines.",
		"esc back",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("detail lost %q: %q", want, joined)
		}
	}
}

func TestJournalLateContextIgnored(t *testing.T) {
	j := loadedJournal(t, journalRunner())

	// Open the kernel message, then leave it.
	_, kernelCmd := j.Update(Input{Kind: InputSelect})
	j.Update(Input{Kind: InputBack})

	// Open the systemd message while the kernel context is still on
	// its way.
	j.Update(Input{Kind: InputDown})
	_, systemdCmd := j.Update(Input{Kind: InputSelect})

	// The late kernel context must not land on the systemd page.
	j.Update(kernelCmd())
	if !j.contextLoading {
		t.Fatal("the late kernel context should be ignored")
	}
	if contains(j.context, "memory pressure") {
		t.Errorf("late context landed: %+v", j.context)
	}

	// The systemd context lands as usual.
	j.Update(systemdCmd())
	if j.contextLoading || j.contextErr != nil {
		t.Fatalf("systemd context: loading %v, err %v", j.contextLoading, j.contextErr)
	}
	if !contains(j.context, "Starting nginx.service") {
		t.Errorf("systemd context = %+v", j.context)
	}
}

func TestJournalEmptyAndAccess(t *testing.T) {
	const systemLine = "2026-11-26T08:00:00+0000 host systemd[1]: Started systemd-journald.\n"
	empty := func(probe string) *stubRunner {
		return &stubRunner{answers: map[string]stubResult{
			journalErrorsCmd: {},
			journalProbeCmd:  {out: probe},
		}}
	}

	// A full account with no errors is the healthy state.
	j := loadedJournal(t, empty(systemLine))
	joined := frameText(j.View(80, 24))
	if !strings.Contains(joined, "✓ No errors in the last 24 hours.") {
		t.Errorf("healthy view = %q", joined)
	}

	// A limited account cannot claim health: the notice pins above
	// the list, and the empty line stays neutral.
	j = loadedJournal(t, empty(""))
	joined = frameText(j.View(80, 24))
	for _, want := range []string{
		"△ This account reads only its own journal.",
		"systemd-journal group.",
		"No readable errors in the last 24 hours.",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("limited view lost %q: %q", want, joined)
		}
	}
	if strings.Contains(joined, "✓ No errors") {
		t.Errorf("a limited account should not show the healthy state: %q", joined)
	}

	// A broken probe claims nothing.
	j = loadedJournal(t, &stubRunner{answers: map[string]stubResult{
		journalErrorsCmd: {},
	}})
	joined = frameText(j.View(80, 24))
	if strings.Contains(joined, "reads only its own journal") {
		t.Errorf("an unknown access should show no notice: %q", joined)
	}
	if !strings.Contains(joined, "✓ No errors in the last 24 hours.") {
		t.Errorf("unknown access view = %q", joined)
	}
}

func TestJournalViewStates(t *testing.T) {
	j := NewJournal(errRunner{})
	frame := j.View(40, 10)
	if len(frame.Lines) != 1 || frame.Lines[0][0].Style != view.StyleFaint {
		t.Fatalf("loading view = %+v", frame)
	}

	// A missing command is the not-installed state.
	missing := fmt.Errorf("run journalctl: %w", exec.ErrNotFound)
	j = NewJournal(&stubRunner{answers: map[string]stubResult{
		journalErrorsCmd: {err: missing},
		journalProbeCmd:  {out: "system line\n"},
	}})
	j.Update(j.Init()())
	joined := frameText(j.View(40, 10))
	if !strings.Contains(joined, "journalctl is not installed.") {
		t.Errorf("missing view = %q", joined)
	}

	// A failed read is the screen error state.
	j = NewJournal(errRunner{})
	j.Update(j.Init()())
	frame = j.View(40, 10)
	if frame.Lines[0][0].Style != view.StyleCritical {
		t.Errorf("error view style = %v, want critical", frame.Lines[0][0].Style)
	}
	joined = frameText(frame)
	if !strings.Contains(joined, "Press r to try again.") {
		t.Errorf("error view lost the retry hint: %q", joined)
	}
}

func TestJournalRefresh(t *testing.T) {
	j := loadedJournal(t, journalRunner())
	if _, cmd := j.Update(Input{Kind: InputRefresh}); cmd == nil {
		t.Error("r should start a new load")
	}
	if _, cmd := j.Update(Tick{At: j.refreshed.Add(10 * time.Second)}); cmd != nil {
		t.Error("a tick inside the interval should not reload")
	}
	if _, cmd := j.Update(Tick{At: j.refreshed.Add(journalRefreshEvery + time.Second)}); cmd == nil {
		t.Error("a tick after the interval should reload")
	}
}

func TestJournalScrollsToCursor(t *testing.T) {
	entries := make([]sys.JournalEntry, 20)
	for i := range entries {
		entries[i] = sys.JournalEntry{
			When:    time.Date(2026, 11, 26, 8, i, 0, 0, time.UTC),
			Unit:    "unit",
			Message: fmt.Sprintf("message %02d", i),
		}
	}
	j := NewJournal(errRunner{})
	j.Update(journalLoaded{read: sys.JournalRead{
		Entries: entries,
		Access:  sys.JournalAccessFull,
	}})

	// A small pane shows five rows; the view fills exactly the pane.
	frame := j.View(40, 9)
	if len(frame.Lines) != 9 {
		t.Fatalf("lines = %d, want the full pane height 9", len(frame.Lines))
	}
	joined := frameText(frame)
	if !strings.Contains(joined, "message 00") || strings.Contains(joined, "message 09") {
		t.Errorf("top view = %q", joined)
	}

	// Move to the last row: the view scrolls with the cursor.
	for range 19 {
		j.Update(Input{Kind: InputDown})
	}
	joined = frameText(j.View(40, 9))
	if !strings.Contains(joined, "message 19") || strings.Contains(joined, "message 00") {
		t.Errorf("bottom view = %q", joined)
	}

	// Move back to the first row: the view scrolls up again.
	for range 19 {
		j.Update(Input{Kind: InputUp})
	}
	if joined = frameText(j.View(40, 9)); !strings.Contains(joined, "message 00") {
		t.Errorf("top view after scrolling up = %q", joined)
	}
}

func TestJournalDetailScrolls(t *testing.T) {
	var message strings.Builder
	for i := range 40 {
		if i > 0 {
			message.WriteByte('\n')
		}
		fmt.Fprintf(&message, "message line %02d", i)
	}
	entry := sys.JournalEntry{
		When:    time.Date(2026, 11, 26, 8, 0, 1, 0, time.UTC),
		Unit:    "kernel",
		Message: message.String(),
	}
	run := &stubRunner{answers: map[string]stubResult{
		journalKernelCmd: {out: ""},
	}}
	j := NewJournal(run)
	j.Update(journalLoaded{read: sys.JournalRead{
		Entries: []sys.JournalEntry{entry},
		Access:  sys.JournalAccessFull,
	}})
	_, cmd := j.Update(Input{Kind: InputSelect})
	j.Update(cmd())

	frame := j.View(40, 10)
	if len(frame.Lines) != 10 {
		t.Fatalf("lines = %d, want the full pane height 10", len(frame.Lines))
	}
	joined := frameText(frame)
	if !strings.Contains(joined, "message line 00") || strings.Contains(joined, "message line 39") {
		t.Errorf("detail top = %q", joined)
	}

	// The arrows scroll the window: the end of the message shows.
	for range 60 {
		j.Update(Input{Kind: InputDown})
	}
	joined = frameText(j.View(40, 10))
	for _, want := range []string{"message line 39", "esc back"} {
		if !strings.Contains(joined, want) {
			t.Errorf("detail bottom lost %q: %q", want, joined)
		}
	}
	if strings.Contains(joined, "message line 00") {
		t.Errorf("detail bottom still shows the top: %q", joined)
	}

	// Scrolling up returns to the top and stops there.
	for range 60 {
		j.Update(Input{Kind: InputUp})
	}
	if joined = frameText(j.View(40, 10)); !strings.Contains(joined, "message line 00") {
		t.Errorf("detail top after scrolling up = %q", joined)
	}
}

// contains reports whether a message of the entries holds text.
func contains(entries []sys.JournalEntry, text string) bool {
	for _, entry := range entries {
		if strings.Contains(entry.Message, text) {
			return true
		}
	}
	return false
}

// slicesContain reports whether the list holds want.
func slicesContain(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
