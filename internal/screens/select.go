package screens

import (
	"strings"

	"github.com/cheatsnake/minitower/internal/pkg/textutil"
	"github.com/cheatsnake/minitower/internal/view"
)

// selectedLine turns a line into a selection bar: one span in the
// selected style, padded to the pane width, so the bar fills the row
// edge to edge. The interface layer paints the selected style as the
// highlight of the cursor row, and screens draw it only while their
// pane has the input focus.
func selectedLine(line view.Line, width int) view.Line {
	var text strings.Builder
	for _, span := range line {
		text.WriteString(span.Text)
	}
	return view.Line{{
		Text:  textutil.Pad(text.String(), max(width, 0)),
		Style: view.StyleSelected,
	}}
}

// selectedLines turns every line of a range into a selection bar: one
// cursor row can wrap over several lines, and the bar covers them all.
func selectedLines(lines []view.Line, from, to, width int) {
	if from < 0 || to < from {
		return
	}
	to = min(to, len(lines)-1)
	for i := from; i <= to; i++ {
		lines[i] = selectedLine(lines[i], width)
	}
}
