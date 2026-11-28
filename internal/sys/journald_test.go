package sys

import (
	"context"
	"errors"
	"testing"
)

// journaldConfigFixture is systemd-analyze cat-config output: the
// main file first, then the drop-ins, with the defaults commented
// out. The last value of a key wins.
const journaldConfigFixture = `# /etc/systemd/journald.conf
#  This file is part of systemd.
#
# Use 'systemd-analyze cat-config systemd/journald.conf' to display the full config.

[Journal]
#Storage=persistent
#SystemMaxUse=
#Compress=yes

# /etc/systemd/journald.conf.d/50-site.conf
[Journal]
Storage=auto
SystemMaxUse=1G

# /etc/systemd/journald.conf.d/99-minitower.conf
[Journal]
Storage=persistent
SystemMaxUse=500M
`

const (
	journaldConfigCmd = "systemd-analyze cat-config systemd/journald.conf"
	journaldDirCmd    = "ls -d /var/log/journal"
)

func TestParseJournaldConfig(t *testing.T) {
	cfg := ParseJournaldConfig(journaldConfigFixture)
	if cfg.Storage != "persistent" {
		t.Errorf("storage = %q, want the last value", cfg.Storage)
	}
	if cfg.MaxUse != "500M" {
		t.Errorf("max use = %q, want the last value", cfg.MaxUse)
	}
}

func TestParseJournaldConfigDefaults(t *testing.T) {
	for name, out := range map[string]string{
		"comments only": "#Storage=persistent\n#SystemMaxUse=4G\n",
		"empty":         "",
		"broken lines":  "Storage\n=x\nno setting here\n",
	} {
		cfg := ParseJournaldConfig(out)
		if cfg.Storage != "" || cfg.MaxUse != "" {
			t.Errorf("%s: config = %+v, want no values", name, cfg)
		}
	}
}

func TestReadJournald(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		journaldConfigCmd: {out: journaldConfigFixture},
		journaldDirCmd:    {out: "/var/log/journal\n"},
	}}
	read := ReadJournald(context.Background(), run)
	if read.Err != nil {
		t.Fatalf("read journald: %v", read.Err)
	}
	if !read.DiskDir {
		t.Error("disk dir = false, want true")
	}
	if read.Config.Storage != "persistent" || read.Config.MaxUse != "500M" {
		t.Errorf("config = %+v", read.Config)
	}
}

func TestReadJournaldNoDir(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		journaldConfigCmd: {out: "[Journal]\nStorage=auto\n"},
		journaldDirCmd:    {err: errors.New("exit status 2")},
	}}
	read := ReadJournald(context.Background(), run)
	if read.Err != nil {
		t.Fatalf("a missing journal directory is a state: %v", read.Err)
	}
	if read.DiskDir {
		t.Error("disk dir = true, want false")
	}
}

func TestReadJournaldError(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		journaldConfigCmd: {err: errors.New("systemd-analyze failed")},
	}}
	if read := ReadJournald(context.Background(), run); read.Err == nil {
		t.Error("a failed config read should keep its error")
	}
}
