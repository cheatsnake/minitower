package screens

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cheatsnake/minitower/internal/pkg/textutil"
	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// stubRunner answers each command with canned output.
type stubRunner struct {
	answers  map[string]stubResult
	commands []string
}

// stubResult is one canned command answer.
type stubResult struct {
	out string
	err error
}

// Run implements sys.Runner.
func (f *stubRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.commands = append(f.commands, cmd)
	if result, ok := f.answers[cmd]; ok {
		return result.out, result.err
	}
	return "", errors.New("no canned answer for " + cmd)
}

// sshJournalFixture holds two logins, alice first and dave second:
// the newest one is dave.
const sshJournalFixture = `2026-11-21T09:15:02+0000 host sshd[1234]: Accepted password for alice from 198.51.100.9 port 41022 ssh2
2026-11-22T08:50:00+0000 host sshd[1238]: Accepted publickey for dave from 203.0.113.8 port 50234 ssh2
`

func TestSSHInitLoads(t *testing.T) {
	run := &stubRunner{answers: map[string]stubResult{
		"systemctl is-enabled ssh sshd ssh.socket": {out: "enabled\n"},
		"journalctl --no-pager -o short-iso -u ssh -u sshd --grep Accepted -n 50": {
			out: sshJournalFixture,
		},
	}}
	s := NewSSH(run)
	cmd := s.Init()
	if cmd == nil {
		t.Fatal("Init should load the SSH state")
	}
	msg := cmd()
	loaded, ok := msg.(sshLoaded)
	if !ok {
		t.Fatalf("Init produced %T, want sshLoaded", msg)
	}
	if loaded.server != sys.SSHServerPresent || loaded.serverErr != nil {
		t.Errorf("server = %v, err = %v", loaded.server, loaded.serverErr)
	}
	if len(loaded.logins) != 2 || loaded.loginsErr != nil {
		t.Errorf("logins = %v, err = %v", loaded.logins, loaded.loginsErr)
	}
	if len(run.commands) != 2 {
		t.Errorf("commands = %v, want two reads", run.commands)
	}
}

func TestSSHUpdate(t *testing.T) {
	s := NewSSH(errRunner{})
	s.Update(sshLoaded{
		server: sys.SSHServerPresent,
		logins: []sys.SSHLogin{{User: "alice"}, {User: "bob"}},
	})

	if _, cmd := s.Update(Input{Kind: InputDown}); cmd != nil {
		t.Error("moving the cursor should not load")
	}
	if s.cursor != 1 {
		t.Errorf("cursor = %d, want 1", s.cursor)
	}
	s.Update(Input{Kind: InputDown})
	if s.cursor != 1 {
		t.Errorf("cursor = %d, want it to stick at the last row", s.cursor)
	}
	s.Update(Input{Kind: InputUp})
	if s.cursor != 0 {
		t.Errorf("cursor = %d, want 0", s.cursor)
	}

	if _, cmd := s.Update(Input{Kind: InputRefresh}); cmd == nil {
		t.Error("refresh should start a new load")
	}

	// A tick inside the interval does nothing, a tick after it reloads.
	if _, cmd := s.Update(Tick{At: s.refreshed.Add(10 * time.Second)}); cmd != nil {
		t.Error("a tick inside the interval should not reload")
	}
	if _, cmd := s.Update(Tick{At: s.refreshed.Add(sshRefreshEvery + time.Second)}); cmd == nil {
		t.Error("a tick after the interval should reload")
	}

	// A shrunken login list clamps the cursor.
	s.Update(sshLoaded{server: sys.SSHServerPresent, logins: []sys.SSHLogin{{User: "alice"}}})
	if s.cursor != 0 {
		t.Errorf("cursor = %d, want a clamp after the list shrank", s.cursor)
	}
}

func TestSSHViewStates(t *testing.T) {
	s := NewSSH(errRunner{})

	// Loading state.
	frame := s.View(40, 10)
	if len(frame.Lines) != 1 || frame.Lines[0][0].Style != view.StyleFaint {
		t.Fatalf("loading view = %+v", frame)
	}

	// Both reads failed: error state.
	s.Update(sshLoaded{serverErr: errors.New("state boom"), loginsErr: errors.New("log boom")})
	frame = s.View(40, 10)
	if frame.Lines[0][0].Style != view.StyleCritical {
		t.Errorf("error view style = %v, want critical", frame.Lines[0][0].Style)
	}
	if !strings.Contains(frameText(frame), "Press r to try again.") {
		t.Errorf("error view lost the retry hint: %q", frameText(frame))
	}

	// No SSH server: the screen says so and nothing else.
	s.Update(sshLoaded{server: sys.SSHServerMissing, loginsErr: errors.New("log boom")})
	joined := frameText(s.View(40, 10))
	if !strings.Contains(joined, "SSH is not installed on this system.") {
		t.Errorf("missing view = %q", joined)
	}

	// An enabled server without recorded logins.
	s.Update(sshLoaded{server: sys.SSHServerPresent})
	joined = frameText(s.View(40, 10))
	if !strings.Contains(joined, "No successful SSH logins yet.") {
		t.Errorf("empty view = %q", joined)
	}

	// A disabled server pins its notice above the empty state.
	s.Update(sshLoaded{server: sys.SSHServerDisabled})
	joined = frameText(s.View(40, 10))
	if !strings.Contains(joined, "SSH is installed but disabled.") {
		t.Errorf("disabled view = %q", joined)
	}
	if !strings.Contains(joined, "No successful SSH logins yet.") {
		t.Errorf("disabled view lost the empty state: %q", joined)
	}

	// The server state is known, but its login log is not.
	s.Update(sshLoaded{server: sys.SSHServerPresent, loginsErr: errors.New("journal boom")})
	frame = s.View(40, 10)
	if frame.Lines[0][0].Style != view.StyleCritical {
		t.Errorf("login log error style = %v, want critical", frame.Lines[0][0].Style)
	}
}

func TestSSHDisabledFullLoad(t *testing.T) {
	s := NewSSH(&stubRunner{answers: map[string]stubResult{
		"systemctl is-enabled ssh sshd ssh.socket": {out: "not-found\ndisabled\n", err: errors.New("exit status 1")},
		"journalctl --no-pager -o short-iso -u ssh -u sshd --grep Accepted -n 50": {
			out: sshJournalFixture,
		},
	}})
	s.Update(s.Init()())
	joined := frameText(s.View(80, 24))
	if !strings.Contains(joined, "SSH is installed but disabled.") {
		t.Errorf("view lost the disabled notice: %q", joined)
	}
	if !strings.Contains(joined, "dave") || !strings.Contains(joined, "alice") {
		t.Errorf("view lost the logins: %q", joined)
	}
}

func TestSSHTableView(t *testing.T) {
	s := NewSSH(errRunner{})
	s.Update(sshLoaded{
		server: sys.SSHServerPresent,
		logins: []sys.SSHLogin{
			{When: time.Date(2026, 11, 22, 8, 50, 0, 0, time.UTC), User: "dave", Method: "publickey", IP: "203.0.113.8"},
			{When: time.Date(2026, 11, 21, 9, 15, 2, 0, time.UTC), User: "alice", Method: "password", IP: "198.51.100.9"},
		},
	})
	frame := s.View(80, 24)
	if len(frame.Lines) != 3 {
		t.Fatalf("lines = %d, want title row + two rows", len(frame.Lines))
	}
	joined := frameText(frame)
	for _, want := range []string{
		"WHEN", "USER", "METHOD", "FROM",
		"dave", "alice", "publickey", "password", "198.51.100.9",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q: %q", want, joined)
		}
	}

	// The cursor row shows no mark: the focused pane paints it as a
	// selection bar instead.
	if frame.Lines[1][0].Style != view.StyleText {
		t.Errorf("cursor mark = %+v, want a plain blank", frame.Lines[1][0])
	}
	if frame.Lines[1][3].Style != view.StyleText {
		t.Errorf("cursor user style = %v, want text", frame.Lines[1][3].Style)
	}

	// A password login shows its method in the warning style.
	if frame.Lines[2][5].Style != view.StyleWarning {
		t.Errorf("password method style = %v, want warning", frame.Lines[2][5].Style)
	}

	// A password login carries the warning icon before its method.
	if got := strings.TrimSpace(frame.Lines[2][5].Text); got != "△ password" {
		t.Errorf("password method = %q, want the warning icon", got)
	}

	// Every table line has the same span count, so the columns align.
	header := frame.Lines[0]
	for li, line := range frame.Lines {
		if len(line) != len(header) {
			t.Fatalf("table line %d has %d spans, want %d", li, len(line), len(header))
		}
	}
}

func TestSSHPasswordHint(t *testing.T) {
	s := NewSSH(errRunner{})
	s.Update(sshLoaded{
		server: sys.SSHServerPresent,
		logins: []sys.SSHLogin{
			{When: time.Date(2026, 11, 22, 8, 50, 0, 0, time.UTC), User: "dave", Method: "publickey"},
			{When: time.Date(2026, 11, 21, 9, 15, 2, 0, time.UTC), User: "alice", Method: "password"},
		},
	})

	// The cursor sits on the key row: no hint anywhere.
	frame := s.View(40, 10)
	if strings.Contains(frameText(frame), "Prefer a key") {
		t.Errorf("a key row should not show the hint: %q", frameText(frame))
	}

	// Navigate to the password row: the hint pins to the bottom line
	// and the frame fills the pane height.
	s.Update(Input{Kind: InputDown})
	frame = s.View(40, 10)
	if len(frame.Lines) != 10 {
		t.Fatalf("lines = %d, want the full pane height 10", len(frame.Lines))
	}
	last := frame.Lines[9]
	if last[0].Text != "△ " || last[0].Style != view.StyleWarning {
		t.Errorf("hint icon = %+v", last[0])
	}
	joined := frameText(frame)
	if !strings.Contains(joined, "Prefer a key") {
		t.Errorf("view lost the hint: %q", joined)
	}
	// The cursor row keeps no mark on a password row either: the
	// weak-auth icon lives in the method cell.
	cursorLine := frame.Lines[2]
	if cursorLine[0].Style != view.StyleText {
		t.Errorf("cursor mark on password row = %+v, want a plain blank", cursorLine[0])
	}
	if got := strings.TrimSpace(cursorLine[5].Text); got != "△ password" {
		t.Errorf("password method = %q, want the warning icon", got)
	}
	// The hint stands below the rows, not above them.
	if strings.Index(joined, "Prefer a key") < strings.Index(joined, "dave") {
		t.Errorf("hint is not at the bottom: %q", joined)
	}

	// Move away: the hint hides again.
	s.Update(Input{Kind: InputUp})
	frame = s.View(40, 10)
	if strings.Contains(frameText(frame), "Prefer a key") {
		t.Errorf("the hint should hide on a key row: %q", frameText(frame))
	}
}

func TestSSHScrollsToCursor(t *testing.T) {
	logins := make([]sys.SSHLogin, 20)
	for i := range logins {
		logins[i] = sys.SSHLogin{User: fmt.Sprintf("user%02d", i)}
	}
	s := NewSSH(errRunner{})
	s.Update(sshLoaded{server: sys.SSHServerPresent, logins: logins})

	// A small pane shows five rows; the view fills exactly the pane.
	frame := s.View(40, 6)
	if len(frame.Lines) != 6 {
		t.Fatalf("lines = %d, want the full pane height 6", len(frame.Lines))
	}
	joined := frameText(frame)
	if !strings.Contains(joined, "user00") || strings.Contains(joined, "user05") {
		t.Errorf("top view = %q", joined)
	}

	// Move to the last row: the view scrolls with the cursor.
	for range 19 {
		s.Update(Input{Kind: InputDown})
	}
	joined = frameText(s.View(40, 6))
	if !strings.Contains(joined, "user19") || strings.Contains(joined, "user00") {
		t.Errorf("bottom view = %q", joined)
	}

	// Move back to the first row: the view scrolls up again.
	for range 19 {
		s.Update(Input{Kind: InputUp})
	}
	joined = frameText(s.View(40, 6))
	if !strings.Contains(joined, "user00") {
		t.Errorf("top view after scrolling up = %q", joined)
	}
}

func TestWhenText(t *testing.T) {
	now := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if got := whenText(time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC), now); got != "Jan 02 03:04" {
		t.Errorf("same year = %q", got)
	}
	if got := whenText(time.Date(2025, 1, 2, 3, 4, 0, 0, time.UTC), now); got != "2025-01-02" {
		t.Errorf("old year = %q", got)
	}
}

// TestSSHSelectionBar checks the cursor row bar of the logins table.
func TestSSHSelectionBar(t *testing.T) {
	s := NewSSH(errRunner{})
	s.Update(sshLoaded{
		server: sys.SSHServerPresent,
		logins: []sys.SSHLogin{{User: "alice", Method: sshMethodPassword}},
	})

	// Without the focus the table shows no cursor mark at all.
	s.Update(Focus{On: false})
	frame := s.View(60, 24)
	for _, line := range frame.Lines {
		for _, span := range line {
			if span.Style == view.StyleSelected || span.Style == view.StyleAccent {
				t.Fatalf("unfocused table shows a cursor mark: %+v", span)
			}
		}
	}

	// The focused pane paints the cursor row as one full-width bar.
	s.Update(Focus{On: true})
	frame = s.View(60, 24)
	line := frame.Lines[1]
	if len(line) != 1 || line[0].Style != view.StyleSelected {
		t.Fatalf("cursor row = %+v, want one selected span", line)
	}
	if textutil.RuneLen(line[0].Text) != 60 {
		t.Errorf("bar = %d cells, want the full pane width", textutil.RuneLen(line[0].Text))
	}
	if !strings.Contains(line[0].Text, "alice") {
		t.Errorf("bar lost the login user: %q", line[0].Text)
	}

	// The focus leaves: the bar goes away and the row turns plain.
	s.Update(Focus{On: false})
	frame = s.View(60, 24)
	for _, line := range frame.Lines {
		for _, span := range line {
			if span.Style == view.StyleSelected {
				t.Fatalf("the bar stayed without the focus: %+v", span)
			}
		}
	}
}
