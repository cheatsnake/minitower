package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

// resetSeq closes open ANSI styles.
const resetSeq = "\x1b[0m"

// Overlay draws box on top of base at cell position (left, top).
// Both are multi-line strings; the result keeps the line count of base.
// Short lines of base are padded with spaces before the box is drawn.
func Overlay(base, box string, top, left int) string {
	if top < 0 || left < 0 {
		return base
	}
	baseLines := strings.Split(base, "\n")
	if top >= len(baseLines) {
		return base
	}
	boxLines := strings.Split(box, "\n")
	for i, boxLine := range boxLines {
		y := top + i
		if y >= len(baseLines) {
			break
		}
		baseLines[y] = spliceLine(baseLines[y], boxLine, left)
	}
	return strings.Join(baseLines, "\n")
}

// spliceLine writes text over the cells of line, starting at column left.
// A cut through a styled span closes the open style first; the text
// carries its own styles.
func spliceLine(line, text string, left int) string {
	lineWidth := ansi.StringWidth(line)
	if lineWidth < left {
		return line + strings.Repeat(" ", left-lineWidth) + text
	}
	prefix := ansi.Truncate(line, left, "")
	if strings.Contains(prefix, "\x1b") {
		prefix += resetSeq
	}
	rest := skipCells(line, left+ansi.StringWidth(text))
	return prefix + text + rest
}

// skipCells returns the part of line that starts at the given cell.
// ANSI codes pass through, also the ones before the cell.
func skipCells(line string, cells int) string {
	var b strings.Builder
	seen := 0
	for i := 0; i < len(line); {
		if line[i] == '\x1b' {
			end := escapeEnd(line, i)
			b.WriteString(line[i:end])
			i = end
			continue
		}
		_, size := utf8.DecodeRuneInString(line[i:])
		if seen >= cells {
			b.WriteString(line[i : i+size])
		}
		seen++
		i += size
	}
	return b.String()
}

// escapeEnd returns the index just after the escape sequence at i.
func escapeEnd(line string, i int) int {
	end := i + 1
	if end < len(line) && line[end] == '[' {
		end++
		for end < len(line) && !isCSIEnd(line[end]) {
			end++
		}
	}
	if end < len(line) {
		end++
	}
	return end
}

func isCSIEnd(b byte) bool { return b >= 0x40 && b <= 0x7e }
