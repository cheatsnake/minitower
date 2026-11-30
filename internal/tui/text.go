package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// truncateCells shortens a line to at most width visible cells and keeps
// ANSI style codes intact.
func truncateCells(line string, width int) string {
	return ansi.Truncate(line, width, "")
}

// padCells pads a string with spaces up to the given cell width.
func padCells(s string, width int) string {
	gap := width - ansi.StringWidth(s)
	if gap <= 0 {
		return s
	}
	return s + strings.Repeat(" ", gap)
}

// padRight pads a plain text string with spaces up to the given width.
func padRight(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(s))
}

// wrapCells splits plain text into lines of at most width cells,
// breaking at spaces. A word longer than a line is cut.
func wrapCells(text string, width int) []string {
	if width <= 0 {
		return nil
	}
	var lines []string
	current := ""
	for word := range strings.FieldsSeq(text) {
		switch {
		case current == "":
			current = word
		case ansi.StringWidth(current)+1+ansi.StringWidth(word) <= width:
			current += " " + word
		default:
			lines = append(lines, current)
			current = word
		}
	}
	if current != "" {
		lines = append(lines, current)
	}
	for i, line := range lines {
		lines[i] = truncateCells(line, width)
	}
	return lines
}
