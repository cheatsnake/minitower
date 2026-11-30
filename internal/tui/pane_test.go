package tui

import (
	"testing"

	"github.com/charmbracelet/lipgloss"
)

func TestPaneBoxExactSize(t *testing.T) {
	cases := []Rect{
		{W: 40, H: 11},
		{W: 41, H: 12},
		{W: 20, H: 5},
		{W: 76, H: 22},
	}
	for _, rect := range cases {
		for _, focused := range []bool{true, false} {
			box := paneBox("Screen title", "n new user", "body text", rect, focused)
			if got := lipgloss.Width(box); got != rect.W {
				t.Errorf("rect %v focused=%v: width %d, want %d", rect, focused, got, rect.W)
			}
			if got := lipgloss.Height(box); got != rect.H {
				t.Errorf("rect %v focused=%v: height %d, want %d", rect, focused, got, rect.H)
			}
		}
	}
}

func TestPaneBoxWithoutTitle(t *testing.T) {
	box := paneBox("", "", "body", Rect{W: 20, H: 5}, false)
	if lipgloss.Width(box) != 20 || lipgloss.Height(box) != 5 {
		t.Errorf("box = %dx%d, want 20x5", lipgloss.Width(box), lipgloss.Height(box))
	}
}
