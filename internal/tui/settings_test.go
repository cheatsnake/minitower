package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/config"
)

func TestSettingsModalCursor(t *testing.T) {
	var m settingsModal
	if !m.onLayoutRow() {
		t.Fatal("the cursor starts on the layout row")
	}
	m.down()
	if m.onLayoutRow() {
		t.Fatal("down did not leave the layout row")
	}
	if m.barItem() != config.ItemCPU {
		t.Errorf("first bar row item = %v, want cpu", m.barItem())
	}
	m.up()
	if !m.onLayoutRow() {
		t.Error("up did not return to the layout row")
	}
	for range 2 * len(config.AllBarItems) {
		m.down()
	}
	if m.row != len(config.AllBarItems) {
		t.Errorf("row = %d, want %d (no overflow)", m.row, len(config.AllBarItems))
	}
}

func TestSettingsModalViewShowsVisibility(t *testing.T) {
	mod := newSettingsModal()
	view := mod.view(config.Default(), "")

	// The bar table carries its title.
	if !strings.Contains(view, "Bottom bar") {
		t.Errorf("bar table title missing: %q", view)
	}
	// The table header names both columns.
	if !strings.Contains(view, "NAME") || !strings.Contains(view, "VISIBILITY") {
		t.Errorf("table header missing: %q", view)
	}
	// The default settings show cpu in the left section and keep
	// uptime off, and the table shows both states.
	if !strings.Contains(view, "left") {
		t.Errorf("a placed item does not show its section: %q", view)
	}
	if !strings.Contains(view, "none") {
		t.Errorf("an off item does not show none: %q", view)
	}
}

func TestSettingsModalViewFitsMinSize(t *testing.T) {
	mod := newSettingsModal()
	view := mod.view(config.Default(), "save failed: test error")
	if w := lipgloss.Width(view); w > MinWidth-4 {
		t.Errorf("modal width %d, want at most %d", w, MinWidth-4)
	}
	if h := lipgloss.Height(view); h > MinHeight-4 {
		t.Errorf("modal height %d, want at most %d", h, MinHeight-4)
	}
}
