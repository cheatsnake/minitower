package screens

import (
	"fmt"

	"github.com/cheatsnake/minitower/internal/view"
)

// tabBar renders the pinned tab row of a screen as a strip of solid
// chips: the active tab on the selected background with a mark, the
// other tabs on the bar background, and the hidden-row hints of the
// active tab after the strip.
func tabBar(names []string, counts []int, active, above, below int) view.Line {
	var line view.Line
	for i, name := range names {
		count := 0
		if i < len(counts) {
			count = counts[i]
		}
		label := fmt.Sprintf("%s (%d)", name, count)
		if i > 0 {
			line = append(line, view.Span{Text: " ", Style: view.StyleFaint})
		}
		if i == active {
			line = append(line, view.Span{Text: fmt.Sprintf(" %s ", label), Style: view.StyleTabActive})
		} else {
			line = append(line, view.Span{Text: fmt.Sprintf(" %s ", label), Style: view.StyleTab})
		}
	}
	if above > 0 {
		line = append(line, view.Span{Text: fmt.Sprintf("  · %d above", above), Style: view.StyleFaint})
	}
	if below > 0 {
		line = append(line, view.Span{Text: fmt.Sprintf("  · %d below", below), Style: view.StyleFaint})
	}
	return line
}
