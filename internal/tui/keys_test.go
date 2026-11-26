package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/cheatsnake/minitower/internal/screens"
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

// TestTranslateInput checks the screen key translation: the vim keys
// send the same inputs as the arrows, and any other rune still goes to
// the screen unchanged.
func TestTranslateInput(t *testing.T) {
	cases := []struct {
		msg  tea.KeyMsg
		want screens.InputKind
	}{
		{specialKeyMsg(tea.KeyUp), screens.InputUp},
		{keyMsg("k"), screens.InputUp},
		{specialKeyMsg(tea.KeyDown), screens.InputDown},
		{keyMsg("j"), screens.InputDown},
		{specialKeyMsg(tea.KeyLeft), screens.InputLeft},
		{keyMsg("h"), screens.InputLeft},
		{specialKeyMsg(tea.KeyRight), screens.InputRight},
		{keyMsg("l"), screens.InputRight},
	}
	for _, c := range cases {
		got, ok := translateInput(c.msg)
		if !ok || got.Kind != c.want {
			t.Errorf("translateInput(%q) = %d, %v; want %d", c.msg.String(), got.Kind, ok, c.want)
		}
	}

	got, ok := translateInput(keyMsg("z"))
	if !ok || got.Kind != screens.InputRune || got.Rune != 'z' {
		t.Errorf("translateInput(z) = %v, %v; want an InputRune for z", got, ok)
	}

	got, ok = translateInput(specialKeyMsg(tea.KeyBackspace))
	if !ok || got.Kind != screens.InputBackspace {
		t.Errorf("translateInput(backspace) = %v, %v; want an InputBackspace", got.Kind, ok)
	}
}
