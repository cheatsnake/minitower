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

// padRight pads a plain text string with spaces up to the given width.
func padRight(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(s))
}
