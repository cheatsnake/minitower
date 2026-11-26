package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/view"
)

// renderFrame paints a screen frame with the theme styles. It cuts
// every line to width and keeps at most height lines.
func renderFrame(frame view.Frame, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	lines := frame.Lines
	if len(lines) > height {
		lines = lines[:height]
	}
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		var b strings.Builder
		for _, span := range line {
			b.WriteString(styleFor(span.Style).Render(span.Text))
		}
		out = append(out, truncateCells(b.String(), width))
	}
	return strings.Join(out, "\n")
}

// styleFor maps a semantic style to its theme style.
func styleFor(style view.Style) lipgloss.Style {
	switch style {
	case view.StyleTitle:
		return styleTitle
	case view.StyleFaint:
		return styleFaint
	case view.StyleAccent:
		return styleAccent
	case view.StyleCritical:
		return styleCritical
	case view.StyleWarning:
		return styleWarning
	case view.StyleOK:
		return styleOk
	case view.StyleSelected:
		return styleSelected
	case view.StyleTab:
		return styleTab
	case view.StyleTabActive:
		return styleTabActive
	default:
		return styleText
	}
}
