package checks

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"testing"
)

const (
	fail2banStatusCmd = "fail2ban-client status"
	fail2banSSHDCmd   = "fail2ban-client status sshd"
	fail2banJailCmd   = "fail2ban-client status recidive"
	fail2banActiveCmd = "systemctl is-active fail2ban"
)

// fail2banSSHDFixture is a running server with the sshd jail.
const fail2banSSHDFixture = "Status\n" +
	"|- Number of jail:\t1\n" +
	"`- Jail list:\tsshd\n"

// fail2banSSHDJailFixture is the status of the sshd jail.
const fail2banSSHDJailFixture = "Status for the jail: sshd\n" +
	"|- Filter\n" +
	"|  |- Currently failed:\t6\n" +
	"|  |- Total failed:\t1234\n" +
	"|  `- Journal matches:\t_SYSTEMD_UNIT=ssh.service + _COMM=sshd\n" +
	"`- Actions\n" +
	"   |- Currently banned:\t2\n" +
	"   |- Total banned:\t345\n" +
	"   `- Banned IP list:\t198.51.100.7 203.0.113.9\n"

func TestDetectFail2banSolved(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		fail2banStatusCmd: {out: fail2banSSHDFixture},
		fail2banSSHDCmd:   {out: fail2banSSHDJailFixture},
	}}
	finding, err := fail2ban.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the solved state", finding)
	}
}

func TestDetectFail2banMissing(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		fail2banStatusCmd: {err: fmt.Errorf("run fail2ban-client: %w", exec.ErrNotFound)},
	}}
	finding, err := fail2ban.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("a missing fail2ban is a state, not an error: %v", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
	if finding.Details == "" {
		t.Error("the open finding should tell the state in its details")
	}
}

func TestDetectFail2banInactive(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		fail2banStatusCmd: {err: errors.New("exit status 1")},
		fail2banActiveCmd: {out: "inactive\n", err: errors.New("exit status 3")},
	}}
	finding, err := fail2ban.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("a stopped service is a state, not an error: %v", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
}

func TestDetectFail2banNoSSHDJail(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		fail2banStatusCmd: {out: "Status\n`- Jail list:\trecidive\n"},
		fail2banJailCmd:   {out: "Status for the jail: recidive\n"},
	}}
	finding, err := fail2ban.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
}

func TestDetectFail2banUnread(t *testing.T) {
	// The server runs but refuses its client, so the jail list stays
	// unread: the check must not count a jail it cannot see.
	run := &fakeRunner{answers: map[string]fakeAnswer{
		fail2banStatusCmd: {err: errors.New("Failed to access socket path")},
		fail2banActiveCmd: {out: "active\n"},
	}}
	if _, err := fail2ban.Detect(context.Background(), run); err == nil {
		t.Fatal("an unreadable jail list should report an error")
	}
}

func TestFail2banIssue(t *testing.T) {
	if fail2ban.Severity != Warning {
		t.Errorf("severity = %v, want warning", fail2ban.Severity)
	}
	if len(fail2ban.Steps) == 0 {
		t.Fatal("the fail2ban issue should have fix steps")
	}
}
