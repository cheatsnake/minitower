package checks

import (
	"context"
	"errors"

	"github.com/cheatsnake/minitower/internal/sys"
)

// firewall is the issue of the ufw firewall: a server open to the
// internet with a switched-off firewall exposes every listening
// service.
var firewall = Def{
	ID:       "firewall",
	Title:    "Turn the firewall on",
	Severity: Critical,
	Why: "Without a firewall, every service that listens on this server is " +
		"open to the whole internet. Turn the firewall on, and only the " +
		"ports you allow accept connections.",
	Steps: []Step{
		{
			Description: "Install the ufw firewall.",
			Command:     []string{"apt-get", "install", "--yes", "ufw"},
			NeedsRoot:   true,
		},
		{
			Description: "Allow SSH, so the next step cannot cut this session. " +
				"Change 22 when SSH listens on another port.",
			Command:   []string{"ufw", "allow", "22/tcp"},
			NeedsRoot: true,
		},
		{
			Description: "Turn the firewall on. It runs now and after every reboot.",
			Command:     []string{"ufw", "enable"},
			NeedsRoot:   true,
		},
	},
	Detect: detectFirewall,
}

// detectFirewall reads the ufw state. A missing or switched-off ufw is
// the open issue; an active ufw passes the check.
func detectFirewall(ctx context.Context, run sys.Runner) (Finding, error) {
	status, err := sys.ReadUFW(ctx, run)
	switch status.State {
	case sys.UFWActive:
		return Finding{Solved: true, Details: "ufw is active"}, nil
	case sys.UFWInactive:
		return Finding{Details: "ufw is installed but off"}, nil
	case sys.UFWMissing:
		return Finding{Details: "ufw is not installed"}, nil
	}
	if err == nil {
		err = errors.New("ufw printed no state")
	}
	return Finding{}, err
}
