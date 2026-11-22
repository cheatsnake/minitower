// Package textutil holds small text helpers shared by the layers of
// minitower. It imports nothing from this module.
package textutil

import (
	"strconv"
	"strings"
)

// Pad right-pads text with spaces to width cells.
func Pad(s string, width int) string {
	runes := []rune(s)
	if len(runes) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(runes))
}

// RuneLen returns the length of text in runes. Screens count cells as
// runes; the interface layer makes the final cut.
func RuneLen(s string) int {
	return len([]rune(s))
}

// HumanBytes renders a byte count in the short form 512B, 84K, 1.2M,
// 40G. Big units keep one decimal, a whole number drops it. A negative
// count reads as zero.
func HumanBytes(n float64) string {
	if n < 0 {
		n = 0
	}
	const unit = 1024
	switch size := n; {
	case size < unit:
		return strconv.Itoa(int(size)) + "B"
	case size < unit*unit:
		return trimZero(size/unit) + "K"
	case size < unit*unit*unit:
		return trimZero(size/(unit*unit)) + "M"
	default:
		return trimZero(size/(unit*unit*unit)) + "G"
	}
}

// trimZero renders a value with one decimal and drops a trailing .0.
func trimZero(v float64) string {
	return strings.TrimSuffix(strconv.FormatFloat(v, 'f', 1, 64), ".0")
}
