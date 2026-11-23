package screens

import (
	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// Deps carries the environment that screens use.
type Deps struct {
	// Run executes system commands that read state.
	Run sys.Runner
	// Act executes commands that change the system, such as package
	// upgrades and service restarts. Such commands run far longer
	// than reads, so the app gives them their own runner. Their
	// output streams into the command window of a screen. A nil Act
	// reuses Run when it can stream.
	Act sys.Streamer
	// EOL resolves distro support end days. A nil EOL leaves the
	// support end unknown: the screen then shows no warning.
	EOL sys.EOLResolver
}

// NewRow returns the seven screens of the screen row, in order.
func NewRow(deps Deps) []Screen {
	soon := view.Faint("(live data arrives in a later phase)")
	return []Screen{
		NewPlaceholder("Security checklist",
			view.Text("This screen lists the security issues of this system."),
			view.Text("Critical issues show in red. other issues show in yellow."),
			view.Text("Select an issue to see why it matters and how to fix it."),
			view.Row(),
			view.Faint("Example rows:"),
			view.Row(
				view.Span{Text: "✗ ", Style: view.StyleCritical},
				view.Span{Text: "SSH: password login is on", Style: view.StyleText},
			),
			view.Row(
				view.Span{Text: "△ ", Style: view.StyleWarning},
				view.Span{Text: "journalctl: logs are not kept", Style: view.StyleText},
			),
			view.Row(
				view.Span{Text: "✓ ", Style: view.StyleOK},
				view.Span{Text: "ufw: firewall is active (solved items go down)", Style: view.StyleText},
			),
			view.Row(),
			soon,
		),
		NewSSH(deps.Run),
		NewSystem(deps.Run, deps.Act, deps.EOL),
		NewPlaceholder("Open ports",
			view.Text("This screen lists the open ports of this system (ss -tulpn)."),
			view.Text("It also shows the firewall status."),
			view.Text("A port that no service needs is a small risk. Close it."),
			view.Row(),
			soon,
		),
		NewUsers(deps.Run),
		NewPlaceholder("fail2ban",
			view.Text("This screen shows the fail2ban service: its status and its jails."),
			view.Text("Jails block hosts that try to break in."),
			view.Row(),
			soon,
		),
		NewPlaceholder("journalctl",
			view.Text("This screen shows the last important system logs."),
			view.Text("Read it when something looks wrong."),
			view.Row(),
			soon,
		),
	}
}
