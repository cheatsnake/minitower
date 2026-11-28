package checks

import (
	"context"
	"errors"
	"testing"
)

func TestDetectSSHRootSolved(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd: {out: "passwordauthentication no\npermitrootlogin no\n"},
	}}
	finding, err := sshRootLogin.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the solved state", finding)
	}
}

func TestDetectSSHRootForcedCommands(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd: {out: "passwordauthentication no\npermitrootlogin forced-commands-only\n"},
	}}
	finding, err := sshRootLogin.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the forced commands state to pass", finding)
	}
}

func TestDetectSSHRootPasswordAllowed(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd: {out: sshdPasswordOn},
	}}
	finding, err := sshRootLogin.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
}

func TestDetectSSHRootKeyOnly(t *testing.T) {
	// The sshd default lets root in with a key: only a full block
	// counts.
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd: {out: sshdPasswordOff},
	}}
	finding, err := sshRootLogin.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue for prohibit-password", finding)
	}
}

func TestDetectSSHRootUnset(t *testing.T) {
	// Without sshd -T the files answer, and an unset setting keeps
	// the default prohibit-password.
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd:  {err: errors.New("no hostkeys")},
		sshdCatCmd:    {out: sshdCommentedConfig},
		sshdDropinCmd: {err: errors.New("exit status 1")},
	}}
	finding, err := sshRootLogin.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
}

func TestDetectSSHRootDropin(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd:  {err: errors.New("no hostkeys")},
		sshdCatCmd:    {out: sshdCommentedConfig},
		sshdDropinCmd: {out: "PermitRootLogin no\n"},
	}}
	finding, err := sshRootLogin.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the drop-in to solve the issue", finding)
	}
}

func TestDetectSSHRootUnread(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd: {err: errors.New("no hostkeys")},
		sshdCatCmd:   {err: errors.New("no sshd_config")},
	}}
	if _, err := sshRootLogin.Detect(context.Background(), run); err == nil {
		t.Fatal("two failed reads should report an error")
	}
}

func TestSSHRootIssue(t *testing.T) {
	if sshRootLogin.Severity != Warning {
		t.Errorf("severity = %v, want warning", sshRootLogin.Severity)
	}
	if len(sshRootLogin.Steps) == 0 {
		t.Fatal("the SSH root issue should have fix steps")
	}
}
