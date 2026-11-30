package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/screens"
)

// renderMenuModal draws the action menu of a screen: the title, the
// actions with the marked one, and the key hint. A danger action, such
// as a delete, reads in the critical style.
func renderMenuModal(menu screens.MenuView, termWidth int) string {
	inner := promptWindowWidth(termWidth)
	rows := []string{
		modalLine(styleAccent, menu.Title, inner),
		modalLine(styleFaint, strings.Repeat("─", inner), inner),
	}
	for i, option := range menu.Options {
		style, mark := styleText, "  "
		if option.Danger {
			style = styleCritical
		}
		if i == menu.Cursor {
			style, mark = styleAccent, "▸ "
		}
		rows = append(rows, modalLine(style, mark+option.Label, inner))
	}
	rows = append(rows,
		modalLine(styleFaint, "", inner),
		modalLine(styleFaint, "enter select · ↑/↓ move · esc close", inner),
	)
	return styleModalBox.Render(lipgloss.JoinVertical(lipgloss.Left, rows...))
}
