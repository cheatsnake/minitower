package checks

import (
	"context"
	"errors"
	"testing"
)

const (
	unattendedStatusCmd = "dpkg-query -W -f=${Status} unattended-upgrades"
	unattendedConfigCmd = "apt-config dump"
)

// unattendedRunner answers the package probe and the apt configuration.
func unattendedRunner(installed, enabled bool) *fakeRunner {
	status := fakeAnswer{out: "install ok installed\n"}
	if !installed {
		status = fakeAnswer{err: errors.New("exit status 1")}
	}
	value := "0"
	if enabled {
		value = "1"
	}
	config := "APT::Periodic::Update-Package-Lists \"1\";\n" +
		"APT::Periodic::Unattended-Upgrade \"" + value + "\";\n"
	return &fakeRunner{answers: map[string]fakeAnswer{
		unattendedStatusCmd: status,
		unattendedConfigCmd: {out: config},
	}}
}

func TestDetectAutoUpdatesSolved(t *testing.T) {
	finding, err := autoUpdates.Detect(context.Background(), unattendedRunner(true, true))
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

func TestDetectAutoUpdatesOff(t *testing.T) {
	finding, err := autoUpdates.Detect(context.Background(), unattendedRunner(true, false))
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue: the daily run is off", finding)
	}
	if finding.Details == "" {
		t.Error("the open finding should tell the state in its details")
	}
}

func TestDetectAutoUpdatesMissing(t *testing.T) {
	finding, err := autoUpdates.Detect(context.Background(), unattendedRunner(false, false))
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue: the package is missing", finding)
	}
	if finding.Details == "" {
		t.Error("the open finding should tell the state in its details")
	}
}

func TestDetectAutoUpdatesEnabledWithoutPackage(t *testing.T) {
	// The apt setting alone upgrades nothing: the tool must be there.
	finding, err := autoUpdates.Detect(context.Background(), unattendedRunner(false, true))
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue: the package is missing", finding)
	}
}

func TestDetectAutoUpdatesUnread(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		unattendedStatusCmd: {out: "install ok installed\n"},
		unattendedConfigCmd: {err: errors.New("apt-config failed")},
	}}
	if _, err := autoUpdates.Detect(context.Background(), run); err == nil {
		t.Fatal("a failed apt config read should report its own error")
	}
}

func TestAutoUpdatesIssue(t *testing.T) {
	if autoUpdates.Severity != Warning {
		t.Errorf("severity = %v, want warning: the server rots over time, it is not open today", autoUpdates.Severity)
	}
	if len(autoUpdates.Steps) == 0 {
		t.Fatal("the auto-updates issue should have fix steps")
	}
}
