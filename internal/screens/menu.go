package screens

// MenuView describes a menu window of a screen: a title and the actions
// under the cursor. The interface draws it as a small window over the
// panes and gives it the keys: the arrows and j/k walk the actions,
// enter runs the marked one, esc closes the window.
type MenuView struct {
	Title   string       // e.g. "User alice"
	Options []MenuOption // the actions, top to bottom
	Cursor  int          // the marked action
}

// MenuOption is one action of a menu window. Danger marks an action
// that removes something, so it reads in the critical style.
type MenuOption struct {
	Label  string
	Danger bool
}
