// Package app wires the application modules together and runs the
// interface.
package app

import (
	"fmt"
	"os"
	"os/signal"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/cheatsnake/minitower/internal/config"
	"github.com/cheatsnake/minitower/internal/screens"
	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/tui"
)

// Run builds the dependency graph and starts the interface.
// It returns an error when the interface fails to start.
func Run() error {
	installStopShim()

	store, settings := loadSettings()

	run := sys.NewOSRunner()
	row := screens.NewRow(screens.Deps{Run: run})
	program := tea.NewProgram(tui.New(settings, store, row, run), tea.WithAltScreen())
	_, err := program.Run()
	return err
}

// installStopShim makes a stop request stop the process for real.
//
// tea.Suspend works by sending SIGTSTP to its process group and waiting
// for SIGCONT. The Go runtime swallows SIGTSTP when no code listens for
// it, so the process would never stop and the app would hang in the
// background. The shim listens for SIGTSTP and answers with SIGSTOP,
// which the kernel always enforces. fg sends SIGCONT, which resumes
// the app as usual.
func installStopShim() {
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTSTP)
	go func() {
		for range sig {
			_ = syscall.Kill(0, syscall.SIGSTOP)
		}
	}()
}

// loadSettings returns the store and the settings loaded from it.
// A missing file gives the default settings; a broken file gives the
// default settings too, with a note on the terminal.
func loadSettings() (*config.Store, config.Settings) {
	path, err := config.DefaultPath()
	if err != nil {
		fmt.Fprintln(os.Stderr, "minitower: settings storage disabled:", err)
		return config.NewStore(""), config.Default()
	}
	store := config.NewStore(path)
	settings, err := store.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "minitower: using the default settings:", err)
	}
	return store, settings
}
