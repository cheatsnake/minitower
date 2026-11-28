package sys

import (
	"context"
	"strings"
)

// SSHDOptions are the sshd settings the checklist watches.
type SSHDOptions struct {
	// PasswordAuth is PasswordAuthentication in lowercase: "yes",
	// "no", or "" when the config does not set it.
	PasswordAuth string
	// RootLogin is PermitRootLogin in lowercase: "yes", "no",
	// "prohibit-password", "forced-commands-only", or "" when unset.
	RootLogin string
}

// SSHDRead is the result of one sshd configuration read.
type SSHDRead struct {
	Options SSHDOptions
	// Effective reports that sshd -T answered with the values sshd
	// would use. Without root sshd -T cannot load the host keys, so
	// the values then come from the config files (Effective false).
	Effective bool
	Err       error
}

// ReadSSHD reads the SSH server options. sshd -T prints the effective
// config; it needs root and fails on Match blocks without connection
// parameters, so a failed test falls back to the config files, which
// every account can read.
func ReadSSHD(ctx context.Context, run Runner) SSHDRead {
	if out, err := run.Run(ctx, "sshd", "-T"); err == nil {
		return SSHDRead{Options: ParseSSHDPrint(out), Effective: true}
	}
	options, err := readSSHDFiles(ctx, run)
	if err != nil {
		return SSHDRead{Err: err}
	}
	return SSHDRead{Options: options}
}

// ParseSSHDPrint parses sshd -T output: one "key value" line per
// setting, in lowercase. Broken lines are skipped, never fatal.
func ParseSSHDPrint(out string) SSHDOptions {
	var options SSHDOptions
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		switch fields[0] {
		case sshdKeyPassword:
			options.PasswordAuth = strings.ToLower(fields[1])
		case sshdKeyRootLogin:
			options.RootLogin = normalizeRootLogin(fields[1])
		}
	}
	return options
}

// readSSHDFiles reads the config files directly. The main file is
// read whole; the drop-ins come from the shell, whose sorted glob
// expands to the order sshd loads them in.
func readSSHDFiles(ctx context.Context, run Runner) (SSHDOptions, error) {
	main, err := run.Run(ctx, "cat", "/etc/ssh/sshd_config")
	if err != nil {
		return SSHDOptions{}, err
	}
	dropins, err := run.Run(ctx, "bash", "-c", "cat /etc/ssh/sshd_config.d/*.conf")
	if err != nil {
		// A missing directory or no matching file is a state: no
		// drop-ins load.
		dropins = ""
	}
	return ParseSSHDConfig(main, dropins), nil
}

// The settings the checklist watches, in lowercase.
const (
	sshdKeyPassword  = "passwordauthentication"
	sshdKeyRootLogin = "permitrootlogin"
)

// ParseSSHDConfig reads the base settings out of the main sshd_config
// text and the drop-in texts. Settings inside a Match block apply to
// single connections, not to the server, so they are skipped. The
// drop-ins count where an Include line names their directory; the
// first value of a setting wins, as in sshd. Broken lines are
// skipped, never fatal.
func ParseSSHDConfig(main, dropins string) SSHDOptions {
	var options SSHDOptions
	inMatch := false
	for line := range strings.SplitSeq(main, "\n") {
		fields := sshdFields(line)
		if len(fields) == 0 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "match":
			inMatch = len(fields) < 2 || !strings.EqualFold(fields[1], "all")
		case "include":
			if !inMatch && sshdIncludesDropins(fields[1:]) {
				for dropin := range strings.SplitSeq(dropins, "\n") {
					applySSHDSetting(&options, dropin)
				}
			}
		default:
			if !inMatch {
				applySSHDSetting(&options, line)
			}
		}
	}
	return options
}

// applySSHDSetting stores one setting line. The first value wins, so
// a setting keeps the value it already has.
func applySSHDSetting(options *SSHDOptions, line string) {
	fields := sshdFields(line)
	if len(fields) < 2 {
		return
	}
	switch strings.ToLower(fields[0]) {
	case sshdKeyPassword:
		if options.PasswordAuth == "" {
			options.PasswordAuth = strings.ToLower(fields[1])
		}
	case sshdKeyRootLogin:
		if options.RootLogin == "" {
			options.RootLogin = normalizeRootLogin(fields[1])
		}
	}
}

// sshdFields splits one config line. Comment and empty lines give no
// fields.
func sshdFields(line string) []string {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return nil
	}
	return strings.Fields(line)
}

// sshdIncludesDropins reports whether an Include line names the
// standard drop-in directory. Other includes stay unread: the parser
// knows the sshd_config.d layout only.
func sshdIncludesDropins(paths []string) bool {
	for _, path := range paths {
		if strings.Contains(path, "sshd_config.d") {
			return true
		}
	}
	return false
}

// normalizeRootLogin maps the old name of the setting to the new one.
func normalizeRootLogin(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	if value == "without-password" {
		return "prohibit-password"
	}
	return value
}
