package checks

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"testing"
)

func TestDetectFirewallActive(t *testing.T) {
	run := &fakeRunner{out: "Status: active\n" +
		"Logging: on (low)\n" +
		"Default: deny (incoming), allow (outgoing)\n"}
	finding, err := firewall.Detect(context.Background(), run)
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

func TestDetectFirewallInactive(t *testing.T) {
	run := &fakeRunner{out: "Status: inactive\n"}
	finding, err := firewall.Detect(context.Background(), run)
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

func TestDetectFirewallMissing(t *testing.T) {
	run := &fakeRunner{err: fmt.Errorf("run ufw: %w", exec.ErrNotFound)}
	finding, err := firewall.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("a missing ufw is a state, not an error: %v", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
	if finding.Details == "" {
		t.Error("the open finding should tell the state in its details")
	}
}

func TestDetectFirewallNeedsRoot(t *testing.T) {
	run := &fakeRunner{
		out: "ERROR: You need to be root to run this script\n",
		err: errors.New("exit status 1"),
	}
	finding, err := firewall.Detect(context.Background(), run)
	if err == nil || err.Error() != "ufw needs root" {
		t.Fatalf("err = %v, want the root hint", err)
	}
	if finding.Solved {
		t.Error("an unread state must not count as solved")
	}
}

func TestDetectFirewallNoState(t *testing.T) {
	run := &fakeRunner{out: "\n"}
	_, err := firewall.Detect(context.Background(), run)
	if err == nil {
		t.Fatal("an empty answer should report its own error")
	}
}

func TestFirewallIssue(t *testing.T) {
	if firewall.Severity != Critical {
		t.Errorf("severity = %v, want critical: a server without a firewall is open", firewall.Severity)
	}
	if len(firewall.Steps) == 0 {
		t.Fatal("the firewall issue should have fix steps")
	}
	for _, step := range firewall.Steps {
		if len(step.Command) == 0 {
			t.Errorf("step %q has no command; manual steps need a why", step.Description)
		}
	}
}
