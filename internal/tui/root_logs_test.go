package tui

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/config"
	"github.com/cheatsnake/minitower/internal/screens"
)

// logsRecordingScreen is a recordingScreen with a logs window.
type logsRecordingScreen struct {
	recordingScreen
	logs screens.LogsView
	open bool
}

// LogsView implements the root's logs window check.
func (l *logsRecordingScreen) LogsView() (screens.LogsView, bool) {
	return l.logs, l.open
}

// Update records the message and returns the wrapper itself, so the
// root keeps seeing the LogsView method of the wrapper.
func (l *logsRecordingScreen) Update(msg screens.Msg) (screens.Screen, screens.Cmd) {
	_, cmd := l.recordingScreen.Update(msg)
	return l, cmd
}

// newLogsModel returns a root with one screen that shows a logs
// window.
func newLogsModel(t *testing.T, logs screens.LogsView) (Model, *logsRecordingScreen) {
	t.Helper()
	rec := &logsRecordingScreen{
		recordingScreen: recordingScreen{title: "Logs"},
		logs:            logs,
		open:            true,
	}
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	return New(config.Default(), store, []screens.Screen{rec}, errRunner{}), rec
}

func TestLogsWindowShowsOverView(t *testing.T) {
	m, _ := newLogsModel(t, logsFixture(5))
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	view := m.View()
	for _, want := range []string{
		"Logs of ssh.service",
		"line 04",
		"f: follow live",
		"esc: close",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("window lost %q: %q", want, view)
		}
	}
	if w, h := lipgloss.Width(view), lipgloss.Height(view); w != 100 || h != 30 {
		t.Errorf("view = %dx%d, want 100x30 with the window open", w, h)
	}
}

func TestLogsWindowOwnsKeys(t *testing.T) {
	m, rec := newLogsModel(t, logsFixture(60))
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	// Grid keys wait while the window is open.
	m = update(m, specialKeyMsg(tea.KeyTab), keyMsg("p"), keyMsg("s"), keyMsg("["))
	if len(rec.inputs) != 0 {
		t.Errorf("a grid key reached the screen: %v", rec.inputs)
	}
	if m.Settings().Layout != config.LayoutSingle || m.ModalOpen() || m.Page() != 1 {
		t.Errorf("grid state changed: layout %q, modal %v, page %d",
			m.Settings().Layout, m.ModalOpen(), m.Page())
	}

	// The arrows scroll the window, not the screen.
	m = update(m, specialKeyMsg(tea.KeyUp), keyMsg("k"), keyMsg("j"))
	if len(rec.inputs) != 0 {
		t.Errorf("a scroll key reached the screen: %v", rec.inputs)
	}
	if m.logsScroll != 1 {
		t.Errorf("scroll = %d, want 1 after up, k, j", m.logsScroll)
	}

	// f toggles the follow, esc and q close the window.
	m = update(m, keyMsg("f"), specialKeyMsg(tea.KeyEsc))
	want := []screens.Input{
		{Kind: screens.InputRune, Rune: 'f'},
		{Kind: screens.InputBack},
	}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Errorf("inputs = %v, want %v", rec.inputs, want)
	}
}

func TestLogsWindowFollowJumpsToTail(t *testing.T) {
	m, rec := newLogsModel(t, logsFixture(60))
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	m = update(m, specialKeyMsg(tea.KeyUp), specialKeyMsg(tea.KeyUp))
	if m.logsScroll != 2 {
		t.Fatalf("scroll = %d, want 2", m.logsScroll)
	}

	// The screen reports a running follow after f: the window jumps
	// back to the live tail.
	rec.logs.Following = true
	m = update(m, keyMsg("f"))
	if m.logsScroll != 0 {
		t.Errorf("scroll = %d, want the tail after the follow starts", m.logsScroll)
	}
}

func TestLogsWindowCloseRestoresKeys(t *testing.T) {
	m, rec := newLogsModel(t, logsFixture(60))
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = update(m, specialKeyMsg(tea.KeyUp))
	if m.logsScroll != 1 {
		t.Fatalf("scroll = %d, want 1", m.logsScroll)
	}

	// The screen closes its window on esc: the scroll resets and the
	// grid takes the keys back.
	rec.open = false
	m = update(m, specialKeyMsg(tea.KeyEsc))
	if m.logsScroll != 0 {
		t.Errorf("scroll = %d, want a reset after the window closes", m.logsScroll)
	}
	m = update(m, keyMsg("s"))
	if !m.ModalOpen() {
		t.Error("settings should open once the window is gone")
	}
}

func TestLogsScrollKeepsPosition(t *testing.T) {
	m, rec := newLogsModel(t, logsFixture(60))
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	// One screen message syncs the line count before the scroll.
	m = update(m, screenMsg{screen: 0, msg: screens.Input{Kind: screens.InputRefresh}})

	m = update(m, specialKeyMsg(tea.KeyUp), specialKeyMsg(tea.KeyUp))
	if m.logsScroll != 2 {
		t.Fatalf("scroll = %d, want 2", m.logsScroll)
	}

	// Five lines arrive: the view keeps its reading position, so the
	// distance from the tail grows by the same five lines.
	rec.logs.Lines = append(rec.logs.Lines, "new 1", "new 2", "new 3", "new 4", "new 5")
	m = update(m, screenMsg{screen: 0, msg: screens.Input{Kind: screens.InputRefresh}})
	if m.logsScroll != 7 {
		t.Errorf("scroll = %d, want the position kept", m.logsScroll)
	}
}

// actionLogsRecordingScreen is a recordingScreen with both a command
// window and a logs window.
type actionLogsRecordingScreen struct {
	actionRecordingScreen
	logs screens.LogsView
}

// LogsView implements the root's logs window check.
func (a *actionLogsRecordingScreen) LogsView() (screens.LogsView, bool) {
	return a.logs, true
}

// Update records the message and returns the wrapper itself, so the
// root keeps seeing both window methods of the wrapper.
func (a *actionLogsRecordingScreen) Update(msg screens.Msg) (screens.Screen, screens.Cmd) {
	_, cmd := a.recordingScreen.Update(msg)
	return a, cmd
}

func TestActionWindowSitsAboveLogs(t *testing.T) {
	rec := &actionLogsRecordingScreen{
		actionRecordingScreen: actionRecordingScreen{
			recordingScreen: recordingScreen{title: "Svc"},
			action: screens.ActionView{
				Title:   "Restart nginx.service",
				Command: "systemctl restart nginx.service",
				Output:  logsFixture(60).Lines,
				State:   screens.ActionPending,
			},
			open: true,
		},
		logs: logsFixture(10),
	}
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	m := New(config.Default(), store, []screens.Screen{rec}, errRunner{})
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	// The command window owns the keys while both windows show: f
	// does not reach the screen, and the arrows scroll the command
	// window.
	m = update(m, keyMsg("f"), specialKeyMsg(tea.KeyUp))
	if len(rec.inputs) != 0 {
		t.Fatalf("a key reached the screen: %v", rec.inputs)
	}
	if m.logsScroll != 0 {
		t.Errorf("logs scroll = %d, want it untouched", m.logsScroll)
	}
	if m.actionScroll != 1 {
		t.Errorf("action scroll = %d, want 1", m.actionScroll)
	}

	// Enter reaches the screen through the command window.
	m = update(m, specialKeyMsg(tea.KeyEnter))
	want := []screens.Input{{Kind: screens.InputSelect}}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Fatalf("inputs = %v, want %v", rec.inputs, want)
	}
}

func TestLogsFollowErrorDoesNotBreakView(t *testing.T) {
	logs := logsFixture(2)
	logs.FollowErr = fmt.Errorf("run journalctl: killed")
	m, _ := newLogsModel(t, logs)
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	view := m.View()
	if !strings.Contains(view, "follow ended") {
		t.Errorf("view lost the follow error: %q", view)
	}
	if w, h := lipgloss.Width(view), lipgloss.Height(view); w != 100 || h != 30 {
		t.Errorf("view = %dx%d, want 100x30", w, h)
	}
}
