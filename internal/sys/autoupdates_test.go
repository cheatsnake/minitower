package sys

import (
	"context"
	"errors"
	"testing"
)

const (
	unattendedStatusCmd = "dpkg-query -W -f=${Status} unattended-upgrades"
	unattendedConfigCmd = "apt-config dump"
)

// unattendedConfigFixture is apt-config dump output: one "key value;"
// line per setting, only for the keys a file sets.
const unattendedConfigFixture = `APT "";
APT::Architecture "amd64";
APT::Install-Recommends "1";
APT::Periodic "";
APT::Periodic::Update-Package-Lists "1";
APT::Periodic::Unattended-Upgrade "1";
Dir::Etc "/etc/apt";
`

func TestParseDpkgStatus(t *testing.T) {
	for _, tt := range []struct {
		name string
		out  string
		want bool
	}{
		{"installed", "install ok installed", true},
		{"installed with newline", "install ok installed\n", true},
		{"config files only", "deinstall ok config-files\n", false},
		{"not installed", "unknown ok not-installed\n", false},
		{"empty", "", false},
	} {
		if got := ParseDpkgStatus(tt.out); got != tt.want {
			t.Errorf("%s: installed = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestParseAptPeriodic(t *testing.T) {
	if got := ParseAptPeriodic(unattendedConfigFixture); got != "1" {
		t.Errorf("value = %q, want 1", got)
	}
}

func TestParseAptPeriodicOff(t *testing.T) {
	out := "APT::Periodic::Update-Package-Lists \"1\";\n" +
		"APT::Periodic::Unattended-Upgrade \"0\";\n"
	if got := ParseAptPeriodic(out); got != "0" {
		t.Errorf("value = %q, want 0", got)
	}
}

func TestParseAptPeriodicLastWins(t *testing.T) {
	out := "APT::Periodic::Unattended-Upgrade \"0\";\n" +
		"APT::Periodic::Unattended-Upgrade \"1\";\n"
	if got := ParseAptPeriodic(out); got != "1" {
		t.Errorf("value = %q, want the last value", got)
	}
}

func TestParseAptPeriodicUnset(t *testing.T) {
	for name, out := range map[string]string{
		"empty":        "",
		"other keys":   "APT::Periodic::Update-Package-Lists \"1\";\n",
		"group header": "APT::Periodic \"\";\n",
		"broken lines": "APT::Periodic::Unattended-Upgrade\nno setting here\n",
		"similar key":  "APT::Periodic::Unattended-Upgrade::Days \"1\";\n",
	} {
		if got := ParseAptPeriodic(out); got != "" {
			t.Errorf("%s: value = %q, want unset", name, got)
		}
	}
}

func TestReadUnattended(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		unattendedStatusCmd: {out: "install ok installed\n"},
		unattendedConfigCmd: {out: unattendedConfigFixture},
	}}
	read := ReadUnattended(context.Background(), run)
	if read.Err != nil {
		t.Fatalf("read unattended: %v", read.Err)
	}
	if !read.Installed {
		t.Error("installed = false, want true")
	}
	if read.AutoUpgrade != "1" {
		t.Errorf("auto upgrade = %q, want 1", read.AutoUpgrade)
	}
}

func TestReadUnattendedMissingPackage(t *testing.T) {
	// dpkg-query fails for a package that was never installed: that is
	// a state, not an error.
	run := &cmdRunner{answers: map[string]cmdResult{
		unattendedStatusCmd: {err: errors.New("exit status 1")},
		unattendedConfigCmd: {out: unattendedConfigFixture},
	}}
	read := ReadUnattended(context.Background(), run)
	if read.Err != nil {
		t.Fatalf("a missing package is a state: %v", read.Err)
	}
	if read.Installed {
		t.Error("installed = true, want false")
	}
	if read.AutoUpgrade != "1" {
		t.Errorf("auto upgrade = %q, want the apt value", read.AutoUpgrade)
	}
}

func TestReadUnattendedError(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		unattendedStatusCmd: {out: "install ok installed\n"},
		unattendedConfigCmd: {err: errors.New("apt-config failed")},
	}}
	if read := ReadUnattended(context.Background(), run); read.Err == nil {
		t.Error("a failed apt config read should keep its error")
	}
}
