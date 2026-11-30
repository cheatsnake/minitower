package screens

// FormView describes a form window of a screen: a title and the fields
// whose values the user types. The interface draws it as a small window
// over the panes and gives it the keys: the arrows move between the
// fields, runes and backspace edit the focused one, enter submits, esc
// closes the window.
type FormView struct {
	Title  string      // e.g. "Create a new user"
	Fields []FormField // the fields, top to bottom
	Cursor int         // the focused field
	Err    string      // why the form cannot be submitted, when set
}

// FormField is one input field of a form window. Secret masks the value
// on screen, so a password never reads in the open.
type FormField struct {
	Label  string
	Value  string
	Secret bool
}
