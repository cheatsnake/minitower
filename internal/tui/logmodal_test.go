package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/screens"
)

// logsFixture returns a logs window with numbered lines.
func logsFixture(lines int) screens.LogsView {
	logs := screens.LogsView{Title: "Logs of ssh.service"}
	for i := range lines {
		logs.Lines = append(logs.Lines, fmt.Sprintf("line %02d", i))
	}
	return logs
}

func TestRenderLogsModalShowsTail(t *testing.T) {
	box := renderLogsModal(logsFixture(60), 0, 100, 30)
	for _, want := range []string{
		"Logs of ssh.service",
		"line 59",
		"f: follow live",
		"esc: close",
	} {
		if !strings.Contains(box, want) {
			t.Errorf("window lost %q: %q", want, box)
		}
	}
	if strings.Contains(box, "line 00") {
		t.Errorf("window shows a line scrolled out of the tail: %q", box)
	}
	if w, h := lipgloss.Width(box), lipgloss.Height(box); w > 100 || h > 30 {
		t.Errorf("window = %dx%d, want it inside the terminal", w, h)
	}

	// Scrolling five lines up shows older output and hides the tail.
	scrolled := renderLogsModal(logsFixture(60), 5, 100, 30)
	if !strings.Contains(scrolled, "line 54") {
		t.Errorf("scrolled window lost the older line: %q", scrolled)
	}
	if strings.Contains(scrolled, "line 59") {
		t.Errorf("scrolled window still shows the tail: %q", scrolled)
	}
}

func TestRenderLogsModalFollowing(t *testing.T) {
	logs := logsFixture(3)
	logs.Following = true
	box := renderLogsModal(logs, 0, 100, 30)
	for _, want := range []string{"following...", "f: pause"} {
		if !strings.Contains(box, want) {
			t.Errorf("window lost %q: %q", want, box)
		}
	}
}

func TestRenderLogsModalStates(t *testing.T) {
	for name, c := range map[string]struct {
		logs screens.LogsView
		want []string
	}{
		"loading": {
			logs: screens.LogsView{Title: "Logs of ssh.service", Loading: true},
			want: []string{"Loading the logs...", "loading..."},
		},
		"empty": {
			logs: screens.LogsView{Title: "Logs of ssh.service"},
			want: []string{"No log lines."},
		},
		"limited": {
			logs: screens.LogsView{Title: "Logs of ssh.service", Limited: true},
			want: []string{"No log lines.", "systemd-journal group"},
		},
		"error": {
			logs: screens.LogsView{Title: "Logs of ssh.service", Err: errors.New("journal gone")},
			want: []string{"Cannot read the logs.", "journal gone"},
		},
		"follow failed": {
			logs: screens.LogsView{Title: "Logs of ssh.service", FollowErr: errors.New("stream broke")},
			want: []string{"follow ended", "stream broke"},
		},
	} {
		box := renderLogsModal(c.logs, 0, 100, 30)
		for _, want := range c.want {
			if !strings.Contains(box, want) {
				t.Errorf("%s: window lost %q: %q", name, want, box)
			}
		}
	}
}

func TestLogsWindowRows(t *testing.T) {
	_, content := actionWindowSize(100, 30)
	rows := logsWindowRows(screens.LogsView{}, 100, 30)
	if rows < logsModalMinLines || rows >= content {
		t.Errorf("rows = %d, want inside the content height %d", rows, content)
	}
	// A follow error costs a line and keeps the window inside the
	// content height.
	failed := screens.LogsView{FollowErr: errors.New("boom")}
	if got := logsWindowRows(failed, 100, 30); got >= rows || got < logsModalMinLines {
		t.Errorf("failed rows = %d, want fewer lines inside the content height", got)
	}
}
