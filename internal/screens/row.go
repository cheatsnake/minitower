package screens

import (
	"github.com/cheatsnake/minitower/internal/checks"
	"github.com/cheatsnake/minitower/internal/sys"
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
	// Follow streams live log lines. It has no timeout, unlike Act: a
	// follow runs until the screen stops it. A nil Follow reuses Act.
	Follow sys.Streamer
	// EOL resolves distro support end days. A nil EOL leaves the
	// support end unknown: the screen then shows no warning.
	EOL sys.EOLResolver
	// Lists remembers when the app last refreshed the package lists.
	// A nil Lists leaves that date unknown: the screen shows no age.
	Lists sys.ListsRecorder
}

// NewRow returns the eight screens of the screen row, in order.
func NewRow(deps Deps) []Screen {
	return []Screen{
		NewChecklist(deps.Run, deps.Act, checks.All),
		NewSSH(deps.Run),
		NewSystem(deps.Run, deps.Act, deps.EOL, deps.Lists),
		NewPorts(deps.Run, deps.Act),
		NewUsers(deps.Run, deps.Act),
		NewFail2ban(deps.Run, deps.Act),
		NewJournal(deps.Run),
		NewServices(deps.Run, deps.Act, deps.Follow),
	}
}
