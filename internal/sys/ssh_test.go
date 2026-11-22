package sys

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

const sshJournalSample = `2026-11-20T18:02:11+0000 host alpha[10]: Accepted publickey for root from 203.0.113.7 port 50234 ssh2: ED25519 SHA256:abc
2026-11-21T09:15:02+0000 host sshd[1234]: Accepted password for alice from 198.51.100.9 port 41022 ssh2
2026-11-21T10:00:00+0000 host sshd[1235]: Accepted publickey for invalid user bob from 192.0.2.44 port 5555 ssh2
2026-11-21T11:30:00+0000 host sshd[1236]: Failed password for eve from 192.0.2.66 port 2222 ssh2
-- No entries --
2026-11-22T07:45:00+0000 host sshd[1237]: Accepted keyboard-interactive/pam for carol from 2001:db8::1 port 33322 ssh2
broken line
2026-11-22T08:50:00+0000 host sshd[1238]: Accepted publickey for dave from 203.0.113.8 ssh2
`

// cmdRunner answers each command from a canned table.
type cmdRunner struct {
	answers  map[string]cmdResult
	commands []string
}

// cmdResult is the canned answer for one command.
type cmdResult struct {
	out string
	err error
}

// Run implements Runner.
func (f *cmdRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
	f.commands = append(f.commands, cmd)
	result, ok := f.answers[cmd]
	if !ok {
		return "", errors.New("no canned answer for " + cmd)
	}
	return result.out, result.err
}

func TestParseSSHLogins(t *testing.T) {
	logins := ParseSSHLogins(sshJournalSample)
	if len(logins) != 5 {
		t.Fatalf("got %d logins, want 5 (junk lines skipped)", len(logins))
	}
	// The list reads top down in time order: newest first.
	wantUsers := []string{"dave", "carol", "bob", "alice", "root"}
	for i, want := range wantUsers {
		if logins[i].User != want {
			t.Errorf("login %d user = %q, want %q", i, logins[i].User, want)
		}
	}
	alice := logins[3]
	if alice.Method != "password" || alice.IP != "198.51.100.9" {
		t.Errorf("alice = %+v", alice)
	}
	if !alice.When.Equal(time.Date(2026, 11, 21, 9, 15, 2, 0, time.UTC)) {
		t.Errorf("alice when = %v", alice.When)
	}
	if logins[1].IP != "2001:db8::1" || logins[1].Method != "keyboard-interactive/pam" {
		t.Errorf("carol = %+v", logins[1])
	}
	if logins[4].IP != "203.0.113.7" {
		t.Errorf("root = %+v", logins[4])
	}
}

func TestParseSSHLoginsEmpty(t *testing.T) {
	for name, out := range map[string]string{
		"empty output": "",
		"no entries":   "-- No entries --\n",
		"broken lines": "broken line\nanother broken one\n",
	} {
		if got := ParseSSHLogins(out); len(got) != 0 {
			t.Errorf("%s: got %d logins, want none", name, len(got))
		}
	}
}

func TestParseSSHLoginsLimit(t *testing.T) {
	var b strings.Builder
	for i := range 40 {
		fmt.Fprintf(&b, "2026-11-22T10:%02d:00+0000 host sshd[%d]: Accepted publickey for user%02d from 10.0.0.1 port 22 ssh2\n", i, i, i)
	}
	logins := ParseSSHLogins(b.String())
	if len(logins) != SSHLoginLimit {
		t.Fatalf("got %d logins, want %d", len(logins), SSHLoginLimit)
	}
	// The cut keeps the newest logins, not the oldest.
	if logins[0].User != "user39" || logins[len(logins)-1].User != "user10" {
		t.Errorf("kept range = %q..%q, want user39..user10",
			logins[len(logins)-1].User, logins[0].User)
	}
}

func TestParseSSHLoginsColonZone(t *testing.T) {
	logins := ParseSSHLogins("2026-11-22T19:23:24+03:00 host sshd[1]: Accepted publickey for eve from 192.0.2.10 port 22222 ssh2\n")
	if len(logins) != 1 {
		t.Fatalf("got %d logins, want 1", len(logins))
	}
	if _, offset := logins[0].When.Zone(); offset != 3*60*60 {
		t.Errorf("zone offset = %d seconds, want +3h", offset)
	}
}

func TestParseSSHServerState(t *testing.T) {
	cases := []struct {
		name string
		out  string
		want SSHServer
	}{
		{"enabled", "enabled\n", SSHServerPresent},
		{"two enabled units", "enabled\nenabled\n", SSHServerPresent},
		{"enabled after disabled", "disabled\nenabled\n", SSHServerPresent},
		{"socket activated", "disabled\nalias\nenabled\n", SSHServerPresent},
		{"static", "static\n", SSHServerPresent},
		{"disabled", "disabled\n", SSHServerDisabled},
		{"disabled beside missing", "not-found\ndisabled\n", SSHServerDisabled},
		{"only missing units", "not-found\nnot-found\n", SSHServerMissing},
		{"empty output", "", SSHServerMissing},
		{"junk", "some junk\n", SSHServerUnknown},
	}
	for _, c := range cases {
		if got := ParseSSHServerState(c.out); got != c.want {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestSSHServerState(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"systemctl is-enabled ssh sshd ssh.socket": {out: "disabled\n", err: errors.New("exit status 1")},
	}}
	state, err := SSHServerState(context.Background(), run)
	if err != nil {
		t.Fatalf("a disabled unit exits non-zero; the error should not pass: %v", err)
	}
	if state != SSHServerDisabled {
		t.Errorf("state = %v, want disabled", state)
	}
	if len(run.commands) != 1 || run.commands[0] != "systemctl is-enabled ssh sshd ssh.socket" {
		t.Errorf("commands = %v, want one systemctl call", run.commands)
	}
}

func TestSSHServerStateMissing(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"systemctl is-enabled ssh sshd ssh.socket": {out: "not-found\nnot-found\n", err: errors.New("exit status 4")},
	}}
	state, err := SSHServerState(context.Background(), run)
	if err != nil {
		t.Fatalf("a missing unit is a state, not an error: %v", err)
	}
	if state != SSHServerMissing {
		t.Errorf("state = %v, want missing", state)
	}
}

func TestSSHServerStateUnknownError(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"systemctl is-enabled ssh sshd ssh.socket": {out: "some junk\n", err: errors.New("exit status 1")},
	}}
	state, err := SSHServerState(context.Background(), run)
	if err == nil {
		t.Error("an unreadable state should pass the error through")
	}
	if state != SSHServerUnknown {
		t.Errorf("state = %v, want unknown", state)
	}
}

func TestLatestSSHLogins(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"journalctl --no-pager -o short-iso -n 2000 -u ssh -u sshd": {out: sshJournalSample},
	}}
	logins, err := LatestSSHLogins(context.Background(), run)
	if err != nil {
		t.Fatalf("latest logins: %v", err)
	}
	if len(logins) != 5 {
		t.Fatalf("got %d logins, want 5", len(logins))
	}
	if logins[0].User != "dave" {
		t.Errorf("first login = %+v, want the newest", logins[0])
	}
	if len(run.commands) != 1 ||
		run.commands[0] != "journalctl --no-pager -o short-iso -n 2000 -u ssh -u sshd" {
		t.Errorf("commands = %v, want one journalctl call", run.commands)
	}
}

func TestLatestSSHLoginsError(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"journalctl --no-pager -o short-iso -n 2000 -u ssh -u sshd": {err: errors.New("journalctl failed")},
	}}
	logins, err := LatestSSHLogins(context.Background(), run)
	if err == nil {
		t.Error("an error should pass through")
	}
	if logins != nil {
		t.Errorf("logins = %v, want nil", logins)
	}
}
