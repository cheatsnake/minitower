package checks

import (
	"context"

	"github.com/cheatsnake/minitower/internal/sys"
)

// defaultPasswordAuth is the sshd default when the config does not
// set the option: passwords are accepted.
const defaultPasswordAuth = "yes"

// sshPassword is the issue of SSH password logins: a server that
// accepts passwords can be guessed at forever.
var sshPassword = Def{
	ID:       "ssh-password",
	Title:    "Turn off SSH password logins",
	Severity: Critical,
	Why: "Every server on the internet gets thousands of SSH password guesses " +
		"a day. A key cannot be guessed, so with passwords off an attacker " +
		"needs your key file, not just your user name.",
	Steps: []Step{
		{
			Description: "Copy your key to the server first: run ssh-copy-id on your own computer and log in with the key once. Without a working key login the next steps can lock you out.",
			// ssh-copy-id runs on the local computer, not on the server.
		},
		{
			Description: "Refuse password logins in a drop-in file. It counts where sshd_config includes sshd_config.d, which Debian 12 and Ubuntu 22.04 do by default.",
			Command:     []string{"bash", "-c", `printf 'PasswordAuthentication no\n' > /etc/ssh/sshd_config.d/10-no-password-auth.conf`},
			NeedsRoot:   true,
		},
		{
			Description: "Test the SSH config. Stop here when the command prints an error.",
			Command:     []string{"sshd", "-t"},
			NeedsRoot:   true,
		},
		{
			Description: "Restart the SSH server. Open sessions stay; log in again in a second window before you close this one.",
			Command:     []string{"systemctl", "restart", "ssh"},
			NeedsRoot:   true,
		},
	},
	Detect: detectSSHPassword,
}

// detectSSHPassword reads the effective PasswordAuthentication value.
// An unset value keeps the sshd default, which accepts passwords.
func detectSSHPassword(ctx context.Context, run sys.Runner) (Finding, error) {
	read := sys.ReadSSHD(ctx, run)
	if read.Err != nil {
		return Finding{}, read.Err
	}
	value := read.Options.PasswordAuth
	if value == "" {
		value = defaultPasswordAuth
	}
	if value == "no" {
		return Finding{Solved: true, Details: "sshd refuses passwords"}, nil
	}
	return Finding{Details: "sshd accepts passwords"}, nil
}
