package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/cheatsnake/minitower/internal/screens"
)

// logsModalMinLines is how many log lines the window always keeps,
// even when the terminal is short.
const logsModalMinLines = 3

// logsModalLine is one rendered line of the logs window body.
type logsModalLine struct {
	text  string
	style lipgloss.Style
}

// renderLogsModal draws the logs window of a screen: the unit title,
// the log lines, and the follow state. scroll counts the lines the
// window moved up from the tail.
func renderLogsModal(logs screens.LogsView, scroll, termWidth, termHeight int) string {
	inner, _ := actionWindowSize(termWidth, termHeight)
	head := []string{
		modalLine(styleAccent, logs.Title, inner),
		modalLine(styleFaint, strings.Repeat("─", inner), inner),
	}
	foot := logsFoot(logs, inner)
	height := logsWindowRows(logs, termWidth, termHeight)

	rows := append([]string(nil), head...)
	body := logsBody(logs)
	hidden := max(len(body)-height, 0)
	offset := max(hidden-min(max(scroll, 0), hidden), 0)
	end := min(offset+height, len(body))
	for _, line := range body[offset:end] {
		rows = append(rows, modalLine(line.style, ansi.Strip(line.text), inner))
	}
	for len(rows) < len(head)+height {
		rows = append(rows, modalLine(styleFaint, "", inner))
	}
	rows = append(rows, foot...)
	return styleModalBox.Render(lipgloss.JoinVertical(lipgloss.Left, rows...))
}

// logsWindowRows returns how many log lines the window shows.
func logsWindowRows(logs screens.LogsView, termWidth, termHeight int) int {
	inner, content := actionWindowSize(termWidth, termHeight)
	foot := len(logsFoot(logs, inner))
	return max(content-2-foot, logsModalMinLines) // 2: title and rule
}

// logsBody turns the window state into styled body lines.
func logsBody(logs screens.LogsView) []logsModalLine {
	switch {
	case logs.Loading:
		return []logsModalLine{{"Loading the logs...", styleFaint}}
	case logs.Err != nil:
		return []logsModalLine{
			{"Cannot read the logs.", styleCritical},
			{logs.Err.Error(), styleFaint},
		}
	case len(logs.Lines) == 0:
		lines := []logsModalLine{{"No log lines.", styleFaint}}
		if logs.Limited {
			lines = append(lines,
				logsModalLine{"This account sees only its own journal.", styleFaint},
				logsModalLine{"Run as root, or add the user to the systemd-journal group.", styleFaint})
		}
		return lines
	}
	lines := make([]logsModalLine, len(logs.Lines))
	for i, text := range logs.Lines {
		lines[i] = logsModalLine{text, styleText}
	}
	return lines
}

// logsFoot returns the bottom lines of the window: the follow result
// and the key hint.
func logsFoot(logs screens.LogsView, inner int) []string {
	lines := []string{modalLine(styleFaint, "", inner)}
	if logs.FollowErr != nil {
		for _, line := range wrapWindow("✗ follow ended: "+logs.FollowErr.Error(), inner, 2) {
			lines = append(lines, modalLine(styleCritical, line, inner))
		}
	}
	hint, style := "f: follow live · ↑/↓ scroll · esc: close", styleFaint
	switch {
	case logs.Loading:
		hint, style = "loading... · esc: close", styleFaint
	case logs.Following:
		hint, style = "● following... · f: pause · ↑/↓ scroll · esc: close", styleOk
	}
	return append(lines, modalLine(style, hint, inner))
}
