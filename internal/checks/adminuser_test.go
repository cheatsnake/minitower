package checks

import (
	"context"
	"errors"
	"testing"
)

const (
	passwdCmd    = "getent passwd"
	sudoGroupCmd = "getent group sudo"
)

// adminPasswdFixture holds root, a system account, and one regular
// user.
const adminPasswdFixture = `root:x:0:0:root:/root:/bin/bash
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin
alice:x:1000:1000:Alice Smith,,,:/home/alice:/bin/bash
`

func adminRunner(group fakeAnswer) *fakeRunner {
	return &fakeRunner{answers: map[string]fakeAnswer{
		passwdCmd:    {out: adminPasswdFixture},
		sudoGroupCmd: group,
	}}
}

func TestDetectAdminUserSolved(t *testing.T) {
	run := adminRunner(fakeAnswer{out: "sudo:x:27:alice\n"})
	finding, err := adminUser.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the solved state", finding)
	}
	if finding.Details == "" {
		t.Error("the solved finding should tell the state in its details")
	}
}

func TestDetectAdminUserNoSudo(t *testing.T) {
	run := adminRunner(fakeAnswer{out: "sudo:x:27:\n"})
	finding, err := adminUser.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
}

func TestDetectAdminUserNoRegular(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		passwdCmd:    {out: "root:x:0:0:root:/root:/bin/bash\n"},
		sudoGroupCmd: {out: "sudo:x:27:\n"},
	}}
	finding, err := adminUser.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
}

func TestDetectAdminUserNoSudoGroup(t *testing.T) {
	// getent exits with code 2 for an unknown group.
	run := adminRunner(fakeAnswer{err: errors.New("run getent: exit status 2")})
	finding, err := adminUser.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("a missing group is a state, not an error: %v", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
}

func TestDetectAdminUserUnread(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		passwdCmd: {err: errors.New("getent failed")},
	}}
	if _, err := adminUser.Detect(context.Background(), run); err == nil {
		t.Fatal("a failed user read should report its own error")
	}
}

func TestAdminUserIssue(t *testing.T) {
	if adminUser.Severity != Warning {
		t.Errorf("severity = %v, want warning", adminUser.Severity)
	}
	if len(adminUser.Steps) == 0 {
		t.Fatal("the admin user issue should have fix steps")
	}
}
