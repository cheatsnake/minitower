package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/screens"
	"github.com/cheatsnake/minitower/internal/view"
)

// guideFixture returns one guide window with two fix steps and the
// second one marked.
func guideFixture() screens.GuideView {
	return screens.GuideView{
		Title:    "Turn the firewall on",
		Severity: view.StyleCritical,
		State:    "✗ ufw is installed but off",
		Why:      "Without a firewall, every service that listens on this server is open to the whole internet.",
		Steps: []screens.GuideStep{
			{
				Description: "Install the ufw firewall.",
				Command:     "apt-get install --yes ufw",
				NeedsRoot:   true,
			},
			{Description: "Turn the firewall on.", Command: "ufw enable"},
		},
		Cursor: 1,
	}
}

func TestRenderGuideModalOpen(t *testing.T) {
	box := renderGuideModal(guideFixture(), 100, 30)
	for _, want := range []string{
		"Turn the firewall on",
		"✗ ufw is installed but off",
		"Without a firewall",
		"Fix steps",
		"Install the ufw firewall.",
		"$ apt-get install --yes ufw (needs root)",
		"▸ Turn the firewall on.",
		"$ ufw enable",
		"enter: run the marked step · esc: back",
	} {
		if !strings.Contains(box, want) {
			t.Errorf("window lost %q: %q", want, box)
		}
	}

	// Only the marked step carries the cursor mark.
	if strings.Contains(box, "▸ Install") {
		t.Errorf("window marks the wrong step: %q", box)
	}
}

func TestRenderGuideModalSolved(t *testing.T) {
	guide := guideFixture()
	guide.Severity = view.StyleOK
	guide.Solved = true
	guide.State = "✓ ufw is active"
	box := renderGuideModal(guide, 100, 30)
	if !strings.Contains(box, "✓ solved · enter: run the marked step · esc: back") {
		t.Errorf("window lost the solved hint: %q", box)
	}
}

func TestRenderGuideModalManualStep(t *testing.T) {
	guide := guideFixture()
	guide.Steps = []screens.GuideStep{{Description: "Read the manual of the service."}}
	guide.Cursor = 0
	box := renderGuideModal(guide, 100, 30)
	if !strings.Contains(box, "▸ Read the manual of the service.") {
		t.Errorf("window lost the manual step: %q", box)
	}
	if strings.Contains(box, "$ ") {
		t.Errorf("a manual step shows no command: %q", box)
	}
}

func TestRenderGuideModalFitsTerminal(t *testing.T) {
	box := renderGuideModal(guideFixture(), 80, 24)
	for line := range strings.SplitSeq(box, "\n") {
		if w := lipgloss.Width(line); w > 80 {
			t.Errorf("window line = %d cells, want at most 80: %q", w, line)
		}
	}
	if h := lipgloss.Height(box); h > 24 {
		t.Errorf("window height = %d, want at most 24", h)
	}
}

func TestRenderGuideModalScrollsSteps(t *testing.T) {
	guide := guideFixture()
	guide.Steps = make([]screens.GuideStep, 20)
	for i := range guide.Steps {
		guide.Steps[i] = screens.GuideStep{
			Description: fmt.Sprintf("Step %02d", i),
			Command:     fmt.Sprintf("command-%02d", i),
		}
	}
	guide.Cursor = 19

	box := renderGuideModal(guide, 80, 24)
	if !strings.Contains(box, "▸ Step 19") {
		t.Errorf("window lost the marked step: %q", box)
	}
	if strings.Contains(box, "Step 00") {
		t.Errorf("window shows a step scrolled away: %q", box)
	}
	if h := lipgloss.Height(box); h > guideModalMaxHeight {
		t.Errorf("window height = %d, want at most %d", h, guideModalMaxHeight)
	}
}

func TestGuideWindowSize(t *testing.T) {
	inner, budget := guideWindowSize(100, 30)
	if inner <= 0 || budget <= 0 {
		t.Fatalf("window size = %d/%d, want room for the content", inner, budget)
	}
	if inner > guideModalMaxWidth-6 || budget > guideModalMaxHeight-2 {
		t.Errorf("window size = %d/%d, want it capped", inner, budget)
	}

	// The window keeps room at the minimum terminal size too.
	inner, budget = guideWindowSize(80, 24)
	if inner <= 0 || budget <= 0 {
		t.Errorf("window size at the minimum = %d/%d", inner, budget)
	}
}
