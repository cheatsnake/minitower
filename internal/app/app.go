// Package app wires the application modules together and runs the
// interface.
package app

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/cheatsnake/minitower/internal/config"
	"github.com/cheatsnake/minitower/internal/pkg/cache"
	"github.com/cheatsnake/minitower/internal/screens"
	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/tui"
)

// Run builds the dependency graph and starts the interface.
// It returns an error when the interface fails to start.
func Run() error {
	store, settings := loadSettings()

	run := sys.NewOSRunner()
	act := sys.NewActionRunner()
	row := screens.NewRow(screens.Deps{
		Run:    run,
		Act:    act,
		Follow: sys.NewFollowRunner(),
		EOL:    newEOLSource(),
		Lists:  newListsCache(),
	})
	program := tea.NewProgram(tui.New(settings, store, row, run), tea.WithAltScreen())
	_, err := program.Run()
	return err
}

// newEOLSource returns the support-end source: the endoflife.date
// API behind a file cache, so the app asks the network at most once
// per cache life per distro. The cache sits next to the settings
// file; when that path cannot be found, the cache is disabled and
// every load fetches again.
func newEOLSource() sys.EOLSource {
	cachePath := ""
	if path, err := config.DefaultPath(); err == nil {
		cachePath = filepath.Join(filepath.Dir(path), "eol.json")
	}
	fetch := sys.NewOSFetcher(5 * time.Second)
	return sys.NewEOLSource(fetch, cache.New(cachePath))
}

// newListsCache returns the record of the last package list update.
// The date sits next to the settings file; when that path cannot be
// found, the record is disabled and the screen shows the date as
// unknown.
func newListsCache() sys.ListsRecorder {
	cachePath := ""
	if path, err := config.DefaultPath(); err == nil {
		cachePath = filepath.Join(filepath.Dir(path), "lists.json")
	}
	return sys.NewListsCache(cache.New(cachePath))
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
