package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/screens"
)

func TestRenderActionModalPending(t *testing.T) {
	action := screens.ActionView{
		Title:   "Upgrade 2 packages",
		Command: "apt-get install --yes openssl curl",
		State:   screens.ActionPending,
	}
	box := renderActionModal(action, 0, 100, 30)
	for _, want := range []string{
		"Upgrade 2 packages",
		"$ apt-get install --yes openssl curl",
		"enter: run",
		"esc: close",
	} {
		if !strings.Contains(box, want) {
			t.Errorf("window lost %q: %q", want, box)
		}
	}
	if w, h := lipgloss.Width(box), lipgloss.Height(box); w > 100 || h > 30 {
		t.Errorf("window = %dx%d, want it inside the terminal", w, h)
	}
}

func TestRenderActionModalWrapsCommand(t *testing.T) {
	action := screens.ActionView{
		Title:   "Upgrade 6 packages",
		Command: "apt-get install --yes -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold openssl libssl3t64 curl libcurl4t64 nano sudo",
		State:   screens.ActionPending,
	}
	box := renderActionModal(action, 0, 80, 24)
	inner, _ := actionWindowSize(80, 24)
	command := actionHead(action, inner)
	if len(command) < 3 || len(command) > actionModalMaxCommand+2 {
		t.Errorf("command lines = %d, want a wrapped command", len(command))
	}
	for line := range strings.SplitSeq(box, "\n") {
		if w := lipgloss.Width(line); w > 80 {
			t.Errorf("window line = %d cells, want at most 80: %q", w, line)
		}
	}
}

func TestRenderActionModalOutputTail(t *testing.T) {
	output := make([]string, 60)
	for i := range output {
		output[i] = fmt.Sprintf("line %02d", i)
	}
	action := screens.ActionView{
		Title:   "Restart ssh.service",
		Command: "systemctl restart ssh.service",
		Output:  output,
		State:   screens.ActionRunning,
	}
	box := renderActionModal(action, 0, 100, 30)
	if !strings.Contains(box, "line 59") {
		t.Errorf("window lost the newest line: %q", box)
	}
	if strings.Contains(box, "line 00") {
		t.Errorf("window shows a line scrolled out of the tail: %q", box)
	}
	if !strings.Contains(box, "running...") {
		t.Errorf("window lost its running hint: %q", box)
	}

	// Scrolling five lines up shows older output and hides the tail.
	scrolled := renderActionModal(action, 5, 100, 30)
	if !strings.Contains(scrolled, "line 54") {
		t.Errorf("scrolled window lost the older line: %q", scrolled)
	}
	if strings.Contains(scrolled, "line 59") {
		t.Errorf("scrolled window still shows the tail: %q", scrolled)
	}
}

func TestRenderActionModalFailure(t *testing.T) {
	action := screens.ActionView{
		Title:   "Upgrade 2 packages",
		Command: "apt-get install --yes openssl curl",
		State:   screens.ActionFailed,
		Err:     errors.New("run apt-get: exit status 100: E: broken package"),
	}
	box := renderActionModal(action, 0, 100, 30)
	for _, want := range []string{"✗ failed", "exit status 100", "enter/esc: close"} {
		if !strings.Contains(box, want) {
			t.Errorf("window lost %q: %q", want, box)
		}
	}
}

func TestRenderActionModalHiddenInput(t *testing.T) {
	action := screens.ActionView{
		Title:       "Change the password of alice",
		Command:     "chpasswd",
		State:       screens.ActionPending,
		HiddenInput: true,
	}
	box := renderActionModal(action, 0, 100, 30)
	for _, want := range []string{"$ chpasswd", "input sent hidden"} {
		if !strings.Contains(box, want) {
			t.Errorf("window lost %q: %q", want, box)
		}
	}
}

func TestOutputWindow(t *testing.T) {
	output := []string{"a", "b", "c"}
	if got := outputWindow(output, 2, 0); !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("tail = %q, want the newest lines", got)
	}
	if got := outputWindow(output, 2, 5); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("clamped scroll = %q, want the oldest lines", got)
	}
	if got := outputWindow(output, 5, 0); len(got) != 5 || got[0] != output[0] || got[3] != "" {
		t.Errorf("short output = %q, want a padded window", got)
	}
}

func TestActionOutputRows(t *testing.T) {
	action := screens.ActionView{Title: "Upgrade", Command: "true", State: screens.ActionPending}
	inner, content := actionWindowSize(100, 30)
	if inner <= 0 || content <= 0 {
		t.Fatalf("window size = %d/%d", inner, content)
	}
	rows := actionOutputRows(action, 100, 30)
	if rows < actionModalMinOutput || rows >= content {
		t.Errorf("output rows = %d, want inside the content height %d", rows, content)
	}

	// A failed window adds reason lines but keeps the content height.
	failed := screens.ActionView{State: screens.ActionFailed, Err: errors.New("boom")}
	if rows := actionOutputRows(failed, 100, 30); rows < actionModalMinOutput {
		t.Errorf("failed output rows = %d", rows)
	}
}
