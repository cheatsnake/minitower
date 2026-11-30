package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/cheatsnake/minitower/internal/screens"
)

// The form and menu windows keep one small shape on the terminal.
const (
	promptModalMaxWidth = 72 // the window never grows wider
	formModalMaxValue   = 3  // wrapped value lines before the cut
)

// promptWindowWidth returns the inner width of a form or menu window:
// the content size without the border and the padding.
func promptWindowWidth(termWidth int) int {
	boxWidth := min(max(termWidth-4, 24), promptModalMaxWidth)
	return boxWidth - 6
}

// renderFormModal draws the form window of a screen: the title, the
// fields with the focused one marked, the reason a value cannot work,
// and the key hint.
func renderFormModal(form screens.FormView, termWidth int) string {
	inner := promptWindowWidth(termWidth)
	labelWidth := formLabelWidth(form.Fields)
	valueWidth := max(inner-labelWidth-6, 1)

	rows := []string{
		modalLine(styleAccent, form.Title, inner),
		modalLine(styleFaint, strings.Repeat("─", inner), inner),
	}
	for i, field := range form.Fields {
		rows = append(rows, formFieldRows(field, i == form.Cursor, labelWidth, valueWidth, inner)...)
	}
	if form.Err != "" {
		rows = append(rows, modalLine(styleFaint, "", inner))
		for _, line := range wrapWindow(form.Err, inner, 2) {
			rows = append(rows, modalLine(styleCritical, line, inner))
		}
	}
	rows = append(rows,
		modalLine(styleFaint, "", inner),
		modalLine(styleFaint, "enter submit · ↑/↓ move · esc cancel", inner),
	)
	return styleModalBox.Render(lipgloss.JoinVertical(lipgloss.Left, rows...))
}

// formFieldRows renders one field: the focused one gets the accent
// mark and a caret, a secret value reads as dots, and a long value
// wraps under the label into one column.
func formFieldRows(field screens.FormField, focused bool, labelWidth, valueWidth, inner int) []string {
	value := field.Value
	if field.Secret {
		value = strings.Repeat("•", len([]rune(value)))
	}
	lines := wrapFormValue(value, valueWidth, formModalMaxValue)
	if len(lines) == 0 {
		lines = []string{""}
	}
	style, mark := styleText, "  "
	if focused {
		style, mark = styleAccent, "▸ "
	}
	indent := strings.Repeat(" ", labelWidth)
	rows := make([]string, 0, len(lines))
	for i, line := range lines {
		prefix := "  " + indent + "  "
		if i == 0 {
			prefix = mark + padRight(field.Label, labelWidth) + "  "
		}
		if focused && i == len(lines)-1 {
			line += "▏"
		}
		rows = append(rows, modalLine(style, prefix+line, inner))
	}
	return rows
}

// wrapFormValue wraps one field value into lines of at most width
// cells. A word longer than a line is split, so a public key reads in
// full until the line cap; a value that goes on says so with an
// ellipsis on its last line.
func wrapFormValue(value string, width, max int) []string {
	if width <= 0 || max <= 0 {
		return nil
	}
	var lines []string
	line := ""
	for word := range strings.FieldsSeq(value) {
		runes := []rune(word)
		for len(runes) > width {
			if line != "" {
				lines = append(lines, line)
				line = ""
			}
			lines = append(lines, string(runes[:width]))
			runes = runes[width:]
		}
		word = string(runes)
		switch {
		case word == "":
		case line == "":
			line = word
		case ansi.StringWidth(line)+1+ansi.StringWidth(word) <= width:
			line += " " + word
		default:
			lines = append(lines, line)
			line = word
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	if len(lines) > max {
		lines = lines[:max]
		if width > 3 {
			lines[max-1] = truncateCells(lines[max-1], width-2) + " …"
		}
	}
	return lines
}

// formLabelWidth returns the width of the widest field label, so the
// values start in one column.
func formLabelWidth(fields []screens.FormField) int {
	width := 0
	for _, field := range fields {
		width = max(width, ansi.StringWidth(field.Label))
	}
	return width
}
