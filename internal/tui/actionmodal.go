package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/cheatsnake/minitower/internal/screens"
)

// The command window keeps a fixed shape on the terminal.
const (
	actionModalMaxWidth   = 100 // the window never grows wider
	actionModalMaxHeight  = 26  // the window never grows taller
	actionModalMaxCommand = 4   // wrapped command lines before the cut
	actionModalMinOutput  = 3   // output lines always kept
)

// renderActionModal draws the command window of a screen: the title,
// the command, the live output, and the state hint.
func renderActionModal(action screens.ActionView, scroll, termWidth, termHeight int) string {
	inner, _ := actionWindowSize(termWidth, termHeight)
	rows := actionHead(action, inner)
	output := outputWindow(action.Output, actionOutputRows(action, termWidth, termHeight), scroll)
	for _, line := range output {
		rows = append(rows, modalLine(styleText, ansi.Strip(line), inner))
	}
	rows = append(rows, actionFoot(action, inner)...)
	return styleModalBox.Render(lipgloss.JoinVertical(lipgloss.Left, rows...))
}

// actionWindowSize returns the inner width and height of the window:
// the content size without the border and the padding.
func actionWindowSize(termWidth, termHeight int) (width, height int) {
	boxWidth := min(max(termWidth-4, 24), actionModalMaxWidth)
	boxHeight := min(max(termHeight-4, 8), actionModalMaxHeight)
	return boxWidth - 6, boxHeight - 2
}

// actionOutputRows returns how many output lines the window shows.
func actionOutputRows(action screens.ActionView, termWidth, termHeight int) int {
	inner, content := actionWindowSize(termWidth, termHeight)
	used := len(actionHead(action, inner)) + len(actionFoot(action, inner))
	return max(content-used, actionModalMinOutput)
}

// actionHead returns the top lines of the window: the title, the
// command, and a rule.
func actionHead(action screens.ActionView, inner int) []string {
	lines := []string{modalLine(styleAccent, action.Title, inner)}
	command := wrapCells("$ "+action.Command, inner)
	if len(command) > actionModalMaxCommand {
		command = command[:actionModalMaxCommand]
		command[len(command)-1] = truncateCells(command[len(command)-1]+" …", inner)
	}
	for _, line := range command {
		lines = append(lines, modalLine(styleText, line, inner))
	}
	if action.HiddenInput {
		lines = append(lines, modalLine(styleFaint, "(input sent hidden)", inner))
	}
	return append(lines, modalLine(styleFaint, strings.Repeat("─", inner), inner))
}

// actionFoot returns the bottom lines of the window: the state hint,
// and the reason when the command failed.
func actionFoot(action screens.ActionView, inner int) []string {
	hint, style := "enter: run · esc: close", styleFaint
	switch action.State {
	case screens.ActionRunning:
		hint = "running... · ↑/↓ scroll"
	case screens.ActionDone:
		hint, style = "✓ done · enter/esc: close", styleOk
	case screens.ActionFailed:
		hint, style = "✗ failed · enter/esc: close", styleCritical
	}
	lines := []string{modalLine(style, hint, inner)}
	if action.State == screens.ActionFailed && action.Err != nil {
		reason := wrapCells("  "+action.Err.Error(), inner)
		if len(reason) > 2 {
			reason = reason[:2]
			reason[len(reason)-1] = truncateCells(reason[len(reason)-1]+" …", inner)
		}
		for _, line := range reason {
			lines = append(lines, modalLine(styleCritical, line, inner))
		}
		return lines
	}
	return append(lines, modalLine(styleFaint, "", inner))
}

// outputWindow returns the visible output lines: the tail when scroll
// is 0, and older lines as scroll grows. Short output is padded, so
// the window keeps its height.
func outputWindow(output []string, height, scroll int) []string {
	if height <= 0 {
		return nil
	}
	hidden := max(len(output)-height, 0)
	offset := max(hidden-min(max(scroll, 0), hidden), 0)
	end := min(offset+height, len(output))
	window := make([]string, 0, height)
	window = append(window, output[offset:end]...)
	for len(window) < height {
		window = append(window, "")
	}
	return window
}

// modalLine renders one window line, padded to the inner width.
func modalLine(style lipgloss.Style, text string, width int) string {
	return style.Render(padCells(truncateCells(text, width), width))
}
