package tui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/config"
)

// paneBox renders a pane frame around the body of a screen. The first
// body line is the pane title. The box fills the rectangle exactly:
// W cells wide, H cells tall.
func paneBox(title, body string, rect Rect, focused bool) string {
	frame := stylePane
	if focused {
		frame = stylePaneFocus
	}
	content := body
	if title != "" {
		titleStyle := styleText.Bold(true)
		if focused {
			titleStyle = styleAccent
		}
		content = titleStyle.Render(title) + "\n" + body
	}
	return frame.
		Width(rect.W - 2).
		Height(rect.H - 2).
		Render(content)
}

// joinPanes joins the rendered pane boxes into the layout grid.
func joinPanes(kind config.LayoutKind, boxes []string) string {
	switch kind {
	case config.LayoutDual:
		return lipgloss.JoinHorizontal(lipgloss.Top, boxes[0], boxes[1])
	case config.LayoutQuad:
		top := lipgloss.JoinHorizontal(lipgloss.Top, boxes[0], boxes[1])
		bottom := lipgloss.JoinHorizontal(lipgloss.Top, boxes[2], boxes[3])
		return lipgloss.JoinVertical(lipgloss.Left, top, bottom)
	default:
		return boxes[0]
	}
}
