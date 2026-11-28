package checks

import (
	"context"
	"errors"
	"testing"
)

const (
	sshdPrintCmd  = "sshd -T"
	sshdCatCmd    = "cat /etc/ssh/sshd_config"
	sshdDropinCmd = "bash -c cat /etc/ssh/sshd_config.d/*.conf"
)

// sshdPasswordOff is the effective config of a hardened server.
const sshdPasswordOff = `port 22
passwordauthentication no
permitrootlogin prohibit-password
`

// sshdPasswordOn is the effective config that still takes passwords.
const sshdPasswordOn = `port 22
passwordauthentication yes
permitrootlogin yes
`

// sshdCommentedConfig is the stock config: the setting stays unset,
// so the sshd default counts.
const sshdCommentedConfig = "# Include drop-in configurations\n" +
	"Include /etc/ssh/sshd_config.d/*.conf\n\n" +
	"#PasswordAuthentication yes\n"

func TestDetectSSHPasswordSolved(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd: {out: sshdPasswordOff},
	}}
	finding, err := sshPassword.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the solved state", finding)
	}
}

func TestDetectSSHPasswordOpen(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd: {out: sshdPasswordOn},
	}}
	finding, err := sshPassword.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
	if finding.Details == "" {
		t.Error("the open finding should tell the state in its details")
	}
}

func TestDetectSSHPasswordDefault(t *testing.T) {
	// Without sshd -T the check reads the files, where the setting
	// stays commented: the default accepts passwords.
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd:  {err: errors.New("sshd: no hostkeys available -- exiting.")},
		sshdCatCmd:    {out: sshdCommentedConfig},
		sshdDropinCmd: {err: errors.New("exit status 1")},
	}}
	finding, err := sshPassword.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
}

func TestDetectSSHPasswordDropin(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd:  {err: errors.New("sshd: no hostkeys available -- exiting.")},
		sshdCatCmd:    {out: sshdCommentedConfig},
		sshdDropinCmd: {out: "PasswordAuthentication no\n"},
	}}
	finding, err := sshPassword.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the drop-in to solve the issue", finding)
	}
}

func TestDetectSSHPasswordUnread(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		sshdPrintCmd: {err: errors.New("no hostkeys")},
		sshdCatCmd:   {err: errors.New("no sshd_config")},
	}}
	if _, err := sshPassword.Detect(context.Background(), run); err == nil {
		t.Fatal("two failed reads should report an error")
	}
}

func TestSSHPasswordIssue(t *testing.T) {
	if sshPassword.Severity != Critical {
		t.Errorf("severity = %v, want critical: password guesses never stop", sshPassword.Severity)
	}
	if len(sshPassword.Steps) == 0 {
		t.Fatal("the SSH password issue should have fix steps")
	}
}
