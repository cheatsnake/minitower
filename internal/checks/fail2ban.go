package checks

import (
	"context"
	"errors"

	"github.com/cheatsnake/minitower/internal/sys"
)

// fail2ban is the issue of SSH brute force: without a jail that
// blocks a host after failed logins, the guesses run on.
var fail2ban = Def{
	ID:       "fail2ban-sshd",
	Title:    "Install fail2ban with an sshd jail",
	Severity: Warning,
	Why: "SSH password guesses run for hours from the same hosts. fail2ban " +
		"counts the failed logins of sshd and blocks a host that keeps " +
		"trying, so the guessing stops after a few attempts.",
	Steps: []Step{
		{
			Description: "Install fail2ban. Debian and Ubuntu turn on the sshd jail with the package.",
			Command:     []string{"apt-get", "install", "--yes", "fail2ban"},
			NeedsRoot:   true,
		},
		{
			Description: "Force the sshd jail on, also when a local file turned it off. The file loads after the vendor jails.",
			Command:     []string{"bash", "-c", `printf '[sshd]\nenabled = true\n' > /etc/fail2ban/jail.d/99-minitower-sshd.local`},
			NeedsRoot:   true,
		},
		{
			Description: "Restart fail2ban. It reads the jail files and starts the sshd jail.",
			Command:     []string{"systemctl", "restart", "fail2ban"},
			NeedsRoot:   true,
		},
	},
	Detect: detectFail2ban,
}

// detectFail2ban reads the service state and the jail list. The jail
// list needs root, so an unreadable list stays an error: the check
// must not count a jail it cannot see.
func detectFail2ban(ctx context.Context, run sys.Runner) (Finding, error) {
	read := sys.ReadFail2ban(ctx, run)
	switch read.State {
	case sys.Fail2banMissing:
		return Finding{Details: "fail2ban is not installed"}, nil
	case sys.Fail2banInactive:
		return Finding{Details: "fail2ban is installed but off"}, nil
	case sys.Fail2banActive:
		if read.JailsErr != nil {
			return Finding{}, read.JailsErr
		}
		for _, jail := range read.Jails {
			if jail.Name == "sshd" {
				return Finding{Solved: true, Details: "the sshd jail is active"}, nil
			}
		}
		return Finding{Details: "fail2ban runs without an sshd jail"}, nil
	}
	return Finding{}, errors.New("fail2ban printed no state")
}
