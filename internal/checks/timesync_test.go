package checks

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"testing"
	"time"
)

const (
	timedateCmd = "timedatectl show"
	chronyCmd   = "chronyc tracking"
)

func TestDetectTimeSyncSolved(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		timedateCmd: {out: "NTP=yes\nNTPSynchronized=yes\n"},
		chronyCmd:   {out: "System time     : 0.000006523 seconds slow of NTP time\n"},
	}}
	finding, err := timeSync.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the solved state", finding)
	}
}

func TestDetectTimeSyncOff(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		timedateCmd: {out: "NTP=no\nNTPSynchronized=no\n"},
		chronyCmd:   {err: fmt.Errorf("run chronyc: %w", exec.ErrNotFound)},
	}}
	finding, err := timeSync.Detect(context.Background(), run)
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

func TestDetectTimeSyncNotSynced(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		timedateCmd: {out: "NTP=yes\nNTPSynchronized=no\n"},
		chronyCmd:   {err: errors.New("501 Cannot talk to daemon")},
	}}
	finding, err := timeSync.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
}

func TestDetectTimeSyncOffset(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		timedateCmd: {out: "NTP=yes\nNTPSynchronized=yes\n"},
		chronyCmd:   {out: "System time     : 5.500000000 seconds fast of NTP time\n"},
	}}
	finding, err := timeSync.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue: 5.5s beats the 3s limit", finding)
	}
}

func TestDetectTimeSyncTimesyncd(t *testing.T) {
	// timesyncd reports no offset; the sync state alone answers.
	run := &fakeRunner{answers: map[string]fakeAnswer{
		timedateCmd: {out: "NTP=yes\nNTPSynchronized=yes\n"},
		chronyCmd:   {err: fmt.Errorf("run chronyc: %w", exec.ErrNotFound)},
	}}
	finding, err := timeSync.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the solved state", finding)
	}
}

func TestDetectTimeSyncUnread(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		timedateCmd: {err: errors.New("timedatectl failed")},
	}}
	if _, err := timeSync.Detect(context.Background(), run); err == nil {
		t.Fatal("a failed state read should report its own error")
	}
}

func TestTimeSyncIssue(t *testing.T) {
	if timeSync.Severity != Warning {
		t.Errorf("severity = %v, want warning", timeSync.Severity)
	}
	if timeSyncMaxOffset != 3*time.Second {
		t.Errorf("limit = %v, want 3 seconds", timeSyncMaxOffset)
	}
}
