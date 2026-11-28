package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/screens"
)

// The guide window keeps a fixed shape on the terminal.
const (
	guideModalMaxWidth  = 84 // the window never grows wider
	guideModalMaxHeight = 28 // the window never grows taller
	guideModalMaxWhy    = 8  // wrapped why lines before the cut
	guideModalMaxState  = 2  // wrapped state lines before the cut
	guideModalMaxStep   = 3  // wrapped command lines before the cut
)

// guideModalLine is one rendered line of the guide window body. step
// tells which fix step the line belongs to, so the window can keep the
// marked step visible.
type guideModalLine struct {
	step int
	text string
}

// renderGuideModal draws the guide window of a screen: the issue, its
// current state, why it matters, and the fix steps with the marked
// one. The steps scroll when they run taller than the window.
func renderGuideModal(guide screens.GuideView, termWidth, termHeight int) string {
	inner, budget := guideWindowSize(termWidth, termHeight)
	severity := styleFor(guide.Severity)

	var head []string
	head = append(head, modalLine(severity, guide.Title, inner))
	for _, line := range wrapWindow(guide.State, inner, guideModalMaxState) {
		head = append(head, modalLine(severity, line, inner))
	}
	head = append(head, modalLine(styleFaint, strings.Repeat("─", inner), inner))
	for _, line := range wrapWindow(guide.Why, inner, guideModalMaxWhy) {
		head = append(head, modalLine(styleText, line, inner))
	}

	var body []guideModalLine
	if len(guide.Steps) > 0 {
		head = append(head,
			modalLine(styleText, "", inner),
			modalLine(styleTitle, "Fix steps", inner))
		for i, step := range guide.Steps {
			style := styleText
			if i == guide.Cursor {
				style = styleAccent
			}
			for j, line := range wrapCells(step.Description, inner-2) {
				mark := "  "
				if j == 0 && i == guide.Cursor {
					mark = "▸ "
				}
				body = append(body, guideModalLine{
					step: i,
					text: modalLine(style, mark+line, inner),
				})
			}
			if step.Command == "" {
				continue // a manual step has no command line
			}
			command := "$ " + step.Command
			if step.NeedsRoot {
				command += " (needs root)"
			}
			for _, line := range wrapWindow(command, inner-2, guideModalMaxStep) {
				body = append(body, guideModalLine{
					step: i,
					text: modalLine(styleText, "  "+line, inner),
				})
			}
		}
	}

	hint, hintStyle := "enter: run the marked step · esc: back", styleFaint
	if guide.Solved {
		hint, hintStyle = "✓ solved · "+hint, styleOk
	}
	foot := []string{
		modalLine(styleFaint, "", inner),
		modalLine(hintStyle, hint, inner),
	}

	// The step window keeps the marked step visible when the steps run
	// taller than the window.
	room := max(budget-len(head)-len(foot), 0)
	if room == 0 {
		body = nil
	} else if len(body) > room {
		top := 0
		for i, line := range body {
			if line.step == guide.Cursor {
				top = min(max(i-room+1, 0), len(body)-room)
				break
			}
		}
		body = body[top : top+room]
	}

	rows := make([]string, 0, len(head)+len(body)+len(foot))
	rows = append(rows, head...)
	for _, line := range body {
		rows = append(rows, line.text)
	}
	rows = append(rows, foot...)
	return styleModalBox.Render(lipgloss.JoinVertical(lipgloss.Left, rows...))
}

// guideWindowSize returns the inner width and the line budget of the
// window: the content size without the border and the padding.
func guideWindowSize(termWidth, termHeight int) (width, height int) {
	boxWidth := min(max(termWidth-4, 24), guideModalMaxWidth)
	boxHeight := min(max(termHeight-4, 8), guideModalMaxHeight)
	return boxWidth - 6, boxHeight - 2
}

// wrapWindow wraps text into lines of at most width cells and keeps
// at most max lines, cutting the rest with an ellipsis.
func wrapWindow(text string, width, max int) []string {
	lines := wrapCells(text, width)
	if len(lines) > max {
		lines = lines[:max]
		lines[len(lines)-1] = truncateCells(lines[len(lines)-1]+" …", width)
	}
	return lines
}
