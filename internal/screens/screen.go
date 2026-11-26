// Package screens holds the screen models of minitower. Screens are
// plain Go state machines: they receive messages, return new state and
// effects, and describe their look as neutral view frames. Nothing in
// this package imports an interface library.
package screens

import (
	"time"

	"github.com/cheatsnake/minitower/internal/view"
)

// Msg is a message for a screen: an input event, a tick, or the result
// of one of its commands.
type Msg any

// Cmd is a screen effect: it runs and returns a message for the screen.
type Cmd func() Msg

// InputKind is a neutral key press.
type InputKind uint8

const (
	InputUp InputKind = iota
	InputDown
	InputLeft
	InputRight
	InputSelect
	InputBack
	InputRefresh
	InputRune
	InputBackspace // the backspace key, for editing typed text
)

// Input is a key press for the focused screen.
type Input struct {
	Kind InputKind
	Rune rune // set for InputRune
}

// Tick is the periodic clock message. Screens decide on their own when
// a tick means a refresh.
type Tick struct {
	At time.Time
}

// Focus reports whether the pane of a screen has the input focus. A
// screen paints its cursor row as a full-width bar only while its
// pane is focused; without the focus the cursor keeps its small mark
// and the bar stays away.
type Focus struct {
	On bool
}

// Screen is one view of the screen row.
type Screen interface {
	// Title is shown at the top of the pane.
	Title() string
	// Init returns the first effect of the screen, usually a data load.
	Init() Cmd
	// Update handles a message and returns the next screen and an
	// effect to run.
	Update(msg Msg) (Screen, Cmd)
	// View describes the screen content for the given inner size.
	View(width, height int) view.Frame
}
