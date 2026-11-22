package tui

import "github.com/cheatsnake/minitower/internal/config"

// Rect is a rectangle of terminal cells.
type Rect struct {
	X, Y int
	W, H int
}

// PanesRects returns the pane rectangles of a layout inside a region of
// width x height cells. The panes tile the region exactly, without gaps.
// Order: single [full]; dual [left, right]; quad [top-left, top-right,
// bottom-left, bottom-right]. An unknown layout gives one full pane.
func PanesRects(kind config.LayoutKind, width, height int) []Rect {
	switch kind {
	case config.LayoutDual:
		left := width / 2
		return []Rect{
			{X: 0, Y: 0, W: left, H: height},
			{X: left, Y: 0, W: width - left, H: height},
		}
	case config.LayoutQuad:
		left := width / 2
		top := height / 2
		return []Rect{
			{X: 0, Y: 0, W: left, H: top},
			{X: left, Y: 0, W: width - left, H: top},
			{X: 0, Y: top, W: left, H: height - top},
			{X: left, Y: top, W: width - left, H: height - top},
		}
	default:
		return []Rect{{X: 0, Y: 0, W: width, H: height}}
	}
}
