package sys

import (
	"context"
	"errors"
	"testing"
)

const sshdPrintFixture = `port 22
addressfamily any
permitrootlogin prohibit-password
passwordauthentication no
pubkeyauthentication yes
`

// sshdConfigFixture is the Debian and Ubuntu layout: the drop-in
// include sits at the top, and the rest of the file keeps the
// defaults commented.
const sshdConfigFixture = `# Include drop-in configurations
Include /etc/ssh/sshd_config.d/*.conf

# This is the sshd server system-wide configuration file.  See
# sshd_config(5) for more information.

#Port 22
#PermitRootLogin prohibit-password
#PasswordAuthentication yes
PermitRootLogin yes
`

const sshdDropinFixture = `PasswordAuthentication no
PermitRootLogin no
`

const (
	sshdPrintCmd  = "sshd -T"
	sshdCatCmd    = "cat /etc/ssh/sshd_config"
	sshdDropinCmd = "bash -c cat /etc/ssh/sshd_config.d/*.conf"
)

func TestParseSSHDPrint(t *testing.T) {
	options := ParseSSHDPrint(sshdPrintFixture)
	if options.PasswordAuth != "no" {
		t.Errorf("password auth = %q, want no", options.PasswordAuth)
	}
	if options.RootLogin != "prohibit-password" {
		t.Errorf("root login = %q, want prohibit-password", options.RootLogin)
	}
}

func TestParseSSHDPrintEmpty(t *testing.T) {
	if options := ParseSSHDPrint("broken\n\n"); options != (SSHDOptions{}) {
		t.Errorf("options = %+v, want none", options)
	}
}

func TestParseSSHDConfig(t *testing.T) {
	// The drop-in loads at the Include line, so its values beat the
	// one at the bottom of the main file.
	options := ParseSSHDConfig(sshdConfigFixture, sshdDropinFixture)
	if options.PasswordAuth != "no" {
		t.Errorf("password auth = %q, want the drop-in value", options.PasswordAuth)
	}
	if options.RootLogin != "no" {
		t.Errorf("root login = %q, want the drop-in value", options.RootLogin)
	}
}

func TestParseSSHDConfigNoInclude(t *testing.T) {
	main := "PasswordAuthentication yes\nPermitRootLogin no\n"
	options := ParseSSHDConfig(main, sshdDropinFixture)
	if options.PasswordAuth != "yes" || options.RootLogin != "no" {
		t.Errorf("options = %+v, want the main file values", options)
	}
}

func TestParseSSHDConfigMatch(t *testing.T) {
	main := "PasswordAuthentication yes\n" +
		"Match User alice\n" +
		"  PasswordAuthentication no\n" +
		"Match all\n" +
		"PermitRootLogin no\n"
	options := ParseSSHDConfig(main, "")
	if options.PasswordAuth != "yes" {
		t.Errorf("password auth = %q, want the base value", options.PasswordAuth)
	}
	if options.RootLogin != "no" {
		t.Errorf("root login = %q, want the value after Match all", options.RootLogin)
	}
}

func TestParseSSHDConfigAlias(t *testing.T) {
	options := ParseSSHDConfig("PermitRootLogin without-password\n", "")
	if options.RootLogin != "prohibit-password" {
		t.Errorf("root login = %q, want the new name", options.RootLogin)
	}
}

func TestParseSSHDConfigBroken(t *testing.T) {
	for name, main := range map[string]string{
		"empty":    "",
		"comments": "#PasswordAuthentication no\n   #PermitRootLogin no\n",
		"broken":   "PasswordAuthentication\nInclude\n",
	} {
		if options := ParseSSHDConfig(main, ""); options != (SSHDOptions{}) {
			t.Errorf("%s: options = %+v, want none", name, options)
		}
	}
}

func TestReadSSHDEffective(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		sshdPrintCmd: {out: sshdPrintFixture},
	}}
	read := ReadSSHD(context.Background(), run)
	if read.Err != nil {
		t.Fatalf("read sshd: %v", read.Err)
	}
	if !read.Effective {
		t.Error("effective = false, want the sshd -T values")
	}
	if read.Options.PasswordAuth != "no" {
		t.Errorf("options = %+v", read.Options)
	}
	if len(run.commands) != 1 {
		t.Errorf("commands = %v, want only sshd -T", run.commands)
	}
}

func TestReadSSHDFallback(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		sshdPrintCmd:  {err: errors.New("sshd: no hostkeys available -- exiting.")},
		sshdCatCmd:    {out: sshdConfigFixture},
		sshdDropinCmd: {out: sshdDropinFixture},
	}}
	read := ReadSSHD(context.Background(), run)
	if read.Err != nil {
		t.Fatalf("read sshd: %v", read.Err)
	}
	if read.Effective {
		t.Error("effective = true, want the file fallback")
	}
	if read.Options.PasswordAuth != "no" || read.Options.RootLogin != "no" {
		t.Errorf("options = %+v", read.Options)
	}
}

func TestReadSSHDNoDropins(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		sshdPrintCmd:  {err: errors.New("no hostkeys")},
		sshdCatCmd:    {out: sshdConfigFixture},
		sshdDropinCmd: {err: errors.New("exit status 1")},
	}}
	read := ReadSSHD(context.Background(), run)
	if read.Err != nil {
		t.Fatalf("a missing drop-in directory is a state: %v", read.Err)
	}
	if read.Options.PasswordAuth != "" {
		t.Errorf("password auth = %q, want unset", read.Options.PasswordAuth)
	}
	if read.Options.RootLogin != "yes" {
		t.Errorf("root login = %q, want the main file value", read.Options.RootLogin)
	}
}

func TestReadSSHDUnreadable(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		sshdPrintCmd: {err: errors.New("no hostkeys")},
		sshdCatCmd:   {err: errors.New("no sshd_config")},
	}}
	if read := ReadSSHD(context.Background(), run); read.Err == nil {
		t.Error("two failed reads should keep an error")
	}
}
