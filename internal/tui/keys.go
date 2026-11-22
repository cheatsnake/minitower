package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/cheatsnake/minitower/internal/screens"
)

// Key bindings. The grid keys suspend or close the app, and move the
// focus, the pages and the layout. The screen keys go to the focused
// screen. The modal keys work while the settings window is open.
const (
	keyForceQuit   = "ctrl+c" // always closes the app fully
	keySuspend     = "q"      // puts the app in the background; fg returns
	keyFullQuit    = "Q"      // closes the app fully
	keySettings    = "s"
	keyLayoutCycle = "l"
	keyNextPage    = "]"
	keyPrevPage    = "["
	keyNextPane    = "tab"
	keyPrevPane    = "shift+tab"

	keyScreenUp      = "up"
	keyScreenDown    = "down"
	keyScreenLeft    = "left"
	keyScreenRight   = "right"
	keyScreenSelect  = "enter"
	keyScreenSelect2 = " " // the space key
	keyScreenBack    = "esc"
	keyScreenRefresh = "r"

	keyModalClose      = "esc"
	keyModalCloseAlt   = "q" // the modal close key
	keyModalUp         = "up"
	keyModalUpAlt      = "k"
	keyModalDown       = "down"
	keyModalDownAlt    = "j"
	keyModalLeft       = "h"
	keyModalLeftArrow  = "left"
	keyModalRight      = "l"
	keyModalRightArrow = "right"
	keyModalSelect     = "enter"
	keyModalToggle     = " " // the space key
)

// translateInput maps a key press to a screen input event. It reports
// false when the key has no meaning for a screen.
func translateInput(msg tea.KeyMsg) (screens.Input, bool) {
	switch msg.String() {
	case keyScreenUp:
		return screens.Input{Kind: screens.InputUp}, true
	case keyScreenDown:
		return screens.Input{Kind: screens.InputDown}, true
	case keyScreenLeft:
		return screens.Input{Kind: screens.InputLeft}, true
	case keyScreenRight:
		return screens.Input{Kind: screens.InputRight}, true
	case keyScreenSelect, keyScreenSelect2:
		return screens.Input{Kind: screens.InputSelect}, true
	case keyScreenBack:
		return screens.Input{Kind: screens.InputBack}, true
	case keyScreenRefresh:
		return screens.Input{Kind: screens.InputRefresh}, true
	}
	if msg.Type == tea.KeyRunes && len(msg.Runes) == 1 {
		return screens.Input{Kind: screens.InputRune, Rune: msg.Runes[0]}, true
	}
	return screens.Input{}, false
}
