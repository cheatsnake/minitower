package sys

import (
	"context"
	"slices"
	"strings"
	"time"
)

// SSHLogin is one successful login made through sshd.
type SSHLogin struct {
	When   time.Time
	User   string
	Method string // publickey, password, ...
	IP     string
}

// SSHLoginLimit caps the login list: only the newest logins matter
// for the logins screen.
const SSHLoginLimit = 30

// SSHServer is the state of the SSH server of this system.
type SSHServer uint8

const (
	// SSHServerUnknown: the state is not read yet, or the read could
	// not tell.
	SSHServerUnknown SSHServer = iota
	// SSHServerMissing: no SSH server is installed.
	SSHServerMissing
	// SSHServerDisabled: an SSH server is installed but switched off.
	SSHServerDisabled
	// SSHServerPresent: an SSH server is installed and on.
	SSHServerPresent
)

// SSHServerState reports the state of the SSH server. The service
// goes under two names, ssh and sshd, and newer distros start it
// through the ssh.socket activation socket, so all three are asked.
// systemctl is-enabled exits with a non-zero code for a disabled
// unit, so the output is parsed even when the run reports an error.
func SSHServerState(ctx context.Context, run Runner) (SSHServer, error) {
	out, err := run.Run(ctx, "systemctl", "is-enabled", "ssh", "sshd", "ssh.socket")
	state := ParseSSHServerState(out)
	if state == SSHServerUnknown && err != nil {
		return state, err
	}
	return state, nil
}

// ParseSSHServerState maps systemctl is-enabled output to a server
// state. An answering unit beats a missing one, and an on unit beats
// a disabled one. Output without any unit state means that no SSH
// server is installed. Broken lines are skipped, never fatal.
func ParseSSHServerState(out string) SSHServer {
	state := SSHServerUnknown // best state seen so far
	missing := false          // some unit answered not-found
	for line := range strings.SplitSeq(out, "\n") {
		switch strings.TrimSpace(line) {
		case "enabled", "enabled-runtime", "static", "alias", "generated", "indirect", "transient":
			return SSHServerPresent
		case "disabled":
			state = SSHServerDisabled
		case "not-found":
			missing = true
		}
	}
	if state == SSHServerDisabled {
		return SSHServerDisabled
	}
	if missing || strings.TrimSpace(out) == "" {
		return SSHServerMissing
	}
	return SSHServerUnknown
}

// LatestSSHLogins returns the successful SSH logins, newest first.
// It reads the journal of the ssh units.
func LatestSSHLogins(ctx context.Context, run Runner) ([]SSHLogin, error) {
	out, err := run.Run(ctx, "journalctl",
		"--no-pager", "-o", "short-iso", "-n", "2000", "-u", "ssh", "-u", "sshd")
	if err != nil {
		return nil, err
	}
	return ParseSSHLogins(out), nil
}

// ParseSSHLogins parses journalctl short-iso output and returns the
// successful SSH logins, newest first. Lines without a login are
// skipped, never fatal.
func ParseSSHLogins(out string) []SSHLogin {
	var logins []SSHLogin
	for line := range strings.SplitSeq(out, "\n") {
		if login, ok := parseSSHLoginLine(line); ok {
			logins = append(logins, login)
		}
	}
	slices.Reverse(logins) // journalctl prints the oldest entry first
	if len(logins) > SSHLoginLimit {
		logins = logins[:SSHLoginLimit]
	}
	return logins
}

// sshTimeLayouts parse the short-iso timestamp. The zone offset
// carries a colon on some systemd versions and none on others.
var sshTimeLayouts = []string{
	"2006-01-02T15:04:05-0700",
	time.RFC3339,
}

// parseSSHLoginLine reads one journal line. The login shape is:
// <time> <host> <process>: Accepted <method> for [invalid user] <name>
// from <ip> ...
func parseSSHLoginLine(line string) (SSHLogin, bool) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return SSHLogin{}, false
	}
	when := time.Time{}
	parsed := false
	for _, layout := range sshTimeLayouts {
		if t, err := time.Parse(layout, fields[0]); err == nil {
			when, parsed = t, true
			break
		}
	}
	if !parsed {
		return SSHLogin{}, false
	}

	// Walk to the "Accepted" marker: the host and the process name
	// stand before it.
	i := slices.Index(fields, "Accepted")
	if i < 0 {
		return SSHLogin{}, false
	}
	rest := fields[i+1:]
	if len(rest) < 5 {
		return SSHLogin{}, false // method, "for", user, "from", ip
	}
	login := SSHLogin{When: when, Method: rest[0]}
	if rest[1] != "for" {
		return SSHLogin{}, false
	}
	nameAt := 2
	if rest[2] == "invalid" && rest[3] == "user" {
		nameAt = 4 // "for invalid user <name> from <ip>"
	}
	if len(rest) < nameAt+3 {
		return SSHLogin{}, false
	}
	login.User = rest[nameAt]
	if rest[nameAt+1] != "from" {
		return SSHLogin{}, false
	}
	login.IP = rest[nameAt+2]
	return login, true
}
