package checks

import (
	"context"

	"github.com/cheatsnake/minitower/internal/sys"
)

// defaultRootLogin is the sshd default when the config does not set
// the option: root logs in with a key only.
const defaultRootLogin = "prohibit-password"

// sshRootLogin is the issue of root logins over SSH: root is the
// first name an attacker tries and the account with all the power.
var sshRootLogin = Def{
	ID:       "ssh-root-login",
	Title:    "Disable root logins over SSH",
	Severity: Warning,
	Why: "The root account is the first name an attacker tries, and it can " +
		"do everything. With root logins off, an attacker must also find a " +
		"normal user name and its password or key.",
	Steps: []Step{
		{
			Description: "Refuse root logins in a drop-in file. It counts where sshd_config includes sshd_config.d, which Debian 12 and Ubuntu 22.04 do by default.",
			Command:     []string{"bash", "-c", `printf 'PermitRootLogin no\n' > /etc/ssh/sshd_config.d/11-no-root-login.conf`},
			NeedsRoot:   true,
		},
		{
			Description: "Test the SSH config. Stop here when the command prints an error.",
			Command:     []string{"sshd", "-t"},
			NeedsRoot:   true,
		},
		{
			Description: "Restart the SSH server. Open sessions stay; log in as your user in a second window before you close this one.",
			Command:     []string{"systemctl", "restart", "ssh"},
			NeedsRoot:   true,
		},
	},
	Detect: detectSSHRootLogin,
}

// detectSSHRootLogin reads the effective PermitRootLogin value. An
// unset value keeps the sshd default, which lets root in with a key,
// so only a full block counts as solved.
func detectSSHRootLogin(ctx context.Context, run sys.Runner) (Finding, error) {
	read := sys.ReadSSHD(ctx, run)
	if read.Err != nil {
		return Finding{}, read.Err
	}
	value := read.Options.RootLogin
	if value == "" {
		value = defaultRootLogin
	}
	switch value {
	case "no", "forced-commands-only":
		return Finding{Solved: true, Details: "root cannot log in over SSH"}, nil
	case "yes":
		return Finding{Details: "root can log in"}, nil
	}
	return Finding{Details: "root can log in with a key"}, nil
}
