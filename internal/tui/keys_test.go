package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// specialKeyMsg builds a key message for a non-rune key.
func specialKeyMsg(key tea.KeyType) tea.KeyMsg {
	return tea.KeyMsg{Type: key}
}

// TestSpecialKeyMsg checks the helper used by the key tests: every key
// message must carry its key name.
func TestSpecialKeyMsg(t *testing.T) {
	cases := map[tea.KeyType]string{
		tea.KeyTab:      "tab",
		tea.KeyShiftTab: "shift+tab",
		tea.KeyEsc:      "esc",
		tea.KeyCtrlC:    "ctrl+c",
		tea.KeyEnter:    "enter",
		tea.KeyLeft:     "left",
		tea.KeyRight:    "right",
		tea.KeyDown:     "down",
	}
	for keyType, want := range cases {
		if got := specialKeyMsg(keyType).String(); got != want {
			t.Errorf("key %v string = %q, want %q", keyType, got, want)
		}
	}
}
