// Package view holds the neutral render model: screens describe their
// content as frames of styled lines, and the interface layer paints
// them. Nothing in this package imports an interface library.
package view

// Style is a semantic text style. The interface layer maps every style
// to concrete colors.
type Style uint8

const (
	StyleText      Style = iota // normal content
	StyleTitle                  // headers inside a screen
	StyleFaint                  // dim hints, solved rows
	StyleAccent                 // cursors and focus marks
	StyleCritical               // critical issues
	StyleWarning                // warnings
	StyleOK                     // solved or healthy rows
	StyleSelected               // the cursor row of the focused pane
	StyleTab                    // an inactive tab of a tab row
	StyleTabActive              // the active tab of a tab row, on a solid chip
)

// Span is a piece of text with one style.
type Span struct {
	Text  string
	Style Style
}

// Line is one rendered line of spans.
type Line []Span

// Frame is a full screen render.
type Frame struct {
	Lines []Line
}

// Text returns a line of normal text.
func Text(s string) Line { return []Span{{Text: s, Style: StyleText}} }

// Title returns a line of title text.
func Title(s string) Line { return []Span{{Text: s, Style: StyleTitle}} }

// Faint returns a dim line.
func Faint(s string) Line { return []Span{{Text: s, Style: StyleFaint}} }

// Accent returns a line in the accent style.
func Accent(s string) Line { return []Span{{Text: s, Style: StyleAccent}} }

// Critical returns a line in the critical style.
func Critical(s string) Line { return []Span{{Text: s, Style: StyleCritical}} }

// Warning returns a line in the warning style.
func Warning(s string) Line { return []Span{{Text: s, Style: StyleWarning}} }

// OK returns a line in the ok style.
func OK(s string) Line { return []Span{{Text: s, Style: StyleOK}} }

// Row joins spans into one line.
func Row(spans ...Span) Line { return spans }

// New returns a frame from lines.
func New(lines ...Line) Frame { return Frame{Lines: lines} }
