package tui

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/config"
	"github.com/cheatsnake/minitower/internal/screens"
	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// errRunner blocks every command in tui tests.
type errRunner struct{}

func (errRunner) Run(context.Context, string, ...string) (string, error) {
	return "", errors.New("no system in tests")
}

func newTestModel(t *testing.T) Model {
	t.Helper()
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	return New(config.Default(), store, screens.NewRow(screens.Deps{Run: errRunner{}}), errRunner{})
}

func keyMsg(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func update(m Model, msgs ...tea.Msg) Model {
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(Model)
	}
	return m
}

func TestNewNormalizesSettings(t *testing.T) {
	broken := config.Settings{Layout: config.LayoutKind("bogus")}
	m := New(broken, nil, screens.NewRow(screens.Deps{Run: errRunner{}}), nil)
	if m.Settings().Layout != config.LayoutSingle {
		t.Errorf("layout = %q, want single", m.Settings().Layout)
	}
}

func TestUpdateStoresSize(t *testing.T) {
	m := update(newTestModel(t), tea.WindowSizeMsg{Width: 100, Height: 30})
	w, h := m.Size()
	if w != 100 || h != 30 {
		t.Errorf("size = %dx%d, want 100x30", w, h)
	}
}

func TestFocusCycles(t *testing.T) {
	// A single pane has one focus slot only.
	m := update(newTestModel(t), specialKeyMsg(tea.KeyTab))
	if m.FocusedPane() != 0 {
		t.Errorf("single pane focus = %d, want 0", m.FocusedPane())
	}

	// In a dual layout the focus cycles through both panes.
	m = update(m, keyMsg("p"))
	m = update(m, specialKeyMsg(tea.KeyTab))
	if m.FocusedPane() != 1 {
		t.Errorf("dual focus = %d, want 1", m.FocusedPane())
	}
	m = update(m, specialKeyMsg(tea.KeyTab))
	if m.FocusedPane() != 0 {
		t.Errorf("dual focus wrap = %d, want 0", m.FocusedPane())
	}
	m = update(m, specialKeyMsg(tea.KeyShiftTab))
	if m.FocusedPane() != 1 {
		t.Errorf("dual focus back = %d, want 1", m.FocusedPane())
	}
}

func TestPagesClamp(t *testing.T) {
	m := update(newTestModel(t), keyMsg("]"))
	if m.Page() != 2 {
		t.Errorf("page = %d, want 2", m.Page())
	}
	m = update(m, keyMsg("["))
	if m.Page() != 1 {
		t.Errorf("page = %d, want 1", m.Page())
	}

	// Seven screens on one pane: seven pages, then the page sticks.
	for range 12 {
		m = update(m, keyMsg("]"))
	}
	if m.Page() != 7 {
		t.Errorf("page = %d, want 7", m.Page())
	}

	// A bigger layout has fewer pages: the page is clamped down.
	m = update(m, keyMsg("p")) // dual: 4 pages
	if m.Page() != 4 {
		t.Errorf("page = %d, want 4 after the layout change", m.Page())
	}
	m = update(m, keyMsg("p")) // quad: 2 pages
	if m.Page() != 2 {
		t.Errorf("page = %d, want 2 after the layout change", m.Page())
	}
}

func TestLayoutCycleResetsFocus(t *testing.T) {
	m := update(newTestModel(t), keyMsg("p"), keyMsg("p")) // quad
	for range 3 {
		m = update(m, specialKeyMsg(tea.KeyTab))
	}
	if m.FocusedPane() != 3 {
		t.Fatalf("quad focus = %d, want 3", m.FocusedPane())
	}
	m = update(m, keyMsg("p")) // back to a single pane
	if m.FocusedPane() != 0 {
		t.Errorf("focus = %d, want 0 after the layout shrank", m.FocusedPane())
	}
}

func TestSettingsModalOpenClose(t *testing.T) {
	m := update(newTestModel(t), keyMsg("s"))
	if !m.ModalOpen() {
		t.Fatal("the modal did not open")
	}
	m = update(m, specialKeyMsg(tea.KeyEsc))
	if m.ModalOpen() {
		t.Error("the modal did not close")
	}
}

func TestSettingsModalCyclesItem(t *testing.T) {
	m := update(newTestModel(t), keyMsg("s"))
	// The cursor starts on the first bar item row: cpu starts in the
	// left section.
	m = update(m, specialKeyMsg(tea.KeyEnter))
	if got := m.Settings().Bar.Placement(config.ItemCPU); got != config.SectionCenter {
		t.Errorf("cpu placement = %d, want center after the first enter", got)
	}

	// Enter walks on: right, then off, and wraps back to left.
	m = update(m,
		specialKeyMsg(tea.KeyEnter),
		specialKeyMsg(tea.KeyEnter),
		specialKeyMsg(tea.KeyEnter),
	)
	if got := m.Settings().Bar.Placement(config.ItemCPU); got != config.SectionLeft {
		t.Errorf("cpu placement = %d, want left after the wrap", got)
	}

	// The arrows cycle too: left goes back to none, right returns.
	m = update(m, specialKeyMsg(tea.KeyLeft))
	if got := m.Settings().Bar.Placement(config.ItemCPU); got != config.SectionNone {
		t.Errorf("cpu placement = %d, want none after the left key", got)
	}
	m = update(m, specialKeyMsg(tea.KeyRight))
	if got := m.Settings().Bar.Placement(config.ItemCPU); got != config.SectionLeft {
		t.Errorf("cpu placement = %d, want left after the right key", got)
	}
}

func TestSettingsModalIgnoresLayout(t *testing.T) {
	m := update(newTestModel(t), keyMsg("s"))
	m = update(m, keyMsg("l"), keyMsg("p"))
	if m.Settings().Layout != config.LayoutSingle {
		t.Errorf("layout = %q, want single inside the modal", m.Settings().Layout)
	}
	// l cycles the item under the cursor instead.
	if got := m.Settings().Bar.Placement(config.ItemCPU); got != config.SectionCenter {
		t.Errorf("cpu placement = %d, want center after the l key", got)
	}
	if !m.ModalOpen() {
		t.Error("the modal should stay open")
	}

	// p still cycles the layout when the modal is closed.
	m = update(m, specialKeyMsg(tea.KeyEsc), keyMsg("p"))
	if m.Settings().Layout != config.LayoutDual {
		t.Errorf("layout = %q, want dual outside the modal", m.Settings().Layout)
	}
}

func TestQuit(t *testing.T) {
	m := newTestModel(t)

	// q closes the app.
	if _, cmd := m.Update(keyMsg("q")); cmd == nil {
		t.Fatal("q should quit the app")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("q should return a quit message")
	}

	// Q does not quit: without the shift, the letter goes to the
	// focused screen like any other rune.
	m, rec := newRecordingModel(t)
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	next, cmd := m.Update(keyMsg("Q"))
	m = next.(Model)
	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Error("Q should not quit the app")
		}
	}
	if len(rec.inputs) != 1 || rec.inputs[0].Kind != screens.InputRune {
		t.Errorf("Q input = %v, want one InputRune", rec.inputs)
	}

	// ctrl+c works with the modal open too.
	m = update(m, keyMsg("s"))
	if _, cmd := m.Update(specialKeyMsg(tea.KeyCtrlC)); cmd == nil {
		t.Error("ctrl+c should quit with an open modal")
	}
}

// busyRecordingScreen is a recordingScreen that reports a running
// action.
type busyRecordingScreen struct {
	recordingScreen
	busy bool
}

// Busy implements the root's busy-screen check.
func (b *busyRecordingScreen) Busy() bool { return b.busy }

// Update records the message and returns the wrapper itself, so the
// root keeps seeing the Busy method of the wrapper.
func (b *busyRecordingScreen) Update(msg screens.Msg) (screens.Screen, screens.Cmd) {
	_, cmd := b.recordingScreen.Update(msg)
	return b, cmd
}

func TestQuitWaitsForRunningActions(t *testing.T) {
	busy := &busyRecordingScreen{title: "Busy", busy: true}
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	m := New(config.Default(), store, []screens.Screen{busy}, errRunner{})
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	// q waits while the action runs.
	if _, cmd := m.Update(keyMsg("q")); cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Error("q should not quit while a screen runs an action")
		}
	}

	// ctrl+c forces the app closed.
	if _, cmd := m.Update(specialKeyMsg(tea.KeyCtrlC)); cmd == nil {
		t.Fatal("ctrl+c should quit even while an action runs")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("ctrl+c should return a quit message")
	}

	// Once the action ends, q closes the app again.
	busy.busy = false
	if _, cmd := m.Update(keyMsg("q")); cmd == nil {
		t.Fatal("q should quit after the action ends")
	} else if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("q should return a quit message after the action ends")
	}
}

// actionRecordingScreen is a recordingScreen with a command window.
type actionRecordingScreen struct {
	recordingScreen
	action screens.ActionView
	open   bool
}

// ActionView implements the root's command window check.
func (a *actionRecordingScreen) ActionView() (screens.ActionView, bool) {
	return a.action, a.open
}

// Update records the message and returns the wrapper itself, so the
// root keeps seeing the ActionView method of the wrapper.
func (a *actionRecordingScreen) Update(msg screens.Msg) (screens.Screen, screens.Cmd) {
	_, cmd := a.recordingScreen.Update(msg)
	return a, cmd
}

// newActionModel returns a root with one screen that shows a command
// window.
func newActionModel(t *testing.T, action screens.ActionView) (Model, *actionRecordingScreen) {
	t.Helper()
	act := &actionRecordingScreen{
		recordingScreen: recordingScreen{title: "Act"},
		action:          action,
		open:            true,
	}
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	return New(config.Default(), store, []screens.Screen{act}, errRunner{}), act
}

func TestActionWindowShowsOverView(t *testing.T) {
	m, _ := newActionModel(t, screens.ActionView{
		Title:   "Upgrade 2 packages",
		Command: "apt-get install --yes openssl curl",
		Output:  []string{"Reading package lists..."},
		State:   screens.ActionPending,
	})
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	view := m.View()
	for _, want := range []string{
		"Upgrade 2 packages",
		"$ apt-get install --yes openssl curl",
		"Reading package lists...",
		"enter: run",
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

func TestActionWindowOwnsKeys(t *testing.T) {
	m, act := newActionModel(t, screens.ActionView{
		Title:   "Upgrade 2 packages",
		Command: "apt-get install --yes openssl curl",
		State:   screens.ActionPending,
	})
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	// Grid keys wait while the window is open.
	m = update(m, specialKeyMsg(tea.KeyTab), keyMsg("p"), keyMsg("s"), keyMsg("["))
	if len(act.inputs) != 0 {
		t.Errorf("a grid key reached the screen: %v", act.inputs)
	}
	if m.Settings().Layout != config.LayoutSingle || m.ModalOpen() || m.Page() != 1 {
		t.Errorf("grid state changed: layout %q, modal %v, page %d",
			m.Settings().Layout, m.ModalOpen(), m.Page())
	}

	// The arrows scroll the window, not the screen.
	m = update(m, specialKeyMsg(tea.KeyUp), specialKeyMsg(tea.KeyDown))
	if len(act.inputs) != 0 {
		t.Errorf("an arrow reached the screen: %v", act.inputs)
	}

	// Enter and esc reach the owning screen.
	m = update(m, specialKeyMsg(tea.KeyEnter), specialKeyMsg(tea.KeyEsc))
	want := []screens.Input{{Kind: screens.InputSelect}, {Kind: screens.InputBack}}
	if !reflect.DeepEqual(act.inputs, want) {
		t.Errorf("inputs = %v, want %v", act.inputs, want)
	}
}

func TestActionWindowQDoesNotQuit(t *testing.T) {
	m, act := newActionModel(t, screens.ActionView{
		Title:   "Upgrade 2 packages",
		Command: "apt-get install --yes openssl curl",
		State:   screens.ActionRunning,
	})
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	next, cmd := m.Update(keyMsg("q"))
	m = next.(Model)
	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Error("q must not quit a running command")
		}
	}
	if len(act.inputs) != 1 || act.inputs[0].Kind != screens.InputBack {
		t.Errorf("q should reach the screen as a cancel: %v", act.inputs)
	}
}

func TestActionWindowCloseRestoresKeys(t *testing.T) {
	output := make([]string, 60)
	for i := range output {
		output[i] = "line"
	}
	m, act := newActionModel(t, screens.ActionView{
		Title:   "Upgrade 2 packages",
		Command: "apt-get install --yes openssl curl",
		Output:  output,
		State:   screens.ActionRunning,
	})
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	// Scrolling up moves the window. The arrows and the vim keys work
	// alike.
	m = update(m, specialKeyMsg(tea.KeyUp))
	if m.actionScroll != 1 {
		t.Fatalf("scroll = %d, want 1", m.actionScroll)
	}
	m = update(m, keyMsg("k"))
	if m.actionScroll != 2 {
		t.Fatalf("scroll = %d, want 2 after k", m.actionScroll)
	}
	m = update(m, keyMsg("j"))
	if m.actionScroll != 1 {
		t.Fatalf("scroll = %d, want 1 after j", m.actionScroll)
	}

	// The screen closes its window on enter: the scroll resets and the
	// grid takes the keys back.
	act.open = false
	m = update(m, specialKeyMsg(tea.KeyEnter))
	if m.actionScroll != 0 {
		t.Errorf("scroll = %d, want a reset after the window closes", m.actionScroll)
	}
	m = update(m, keyMsg("s"))
	if !m.ModalOpen() {
		t.Error("settings should open once the window is gone")
	}
}

// guideRecordingScreen is a recordingScreen with a guide window.
type guideRecordingScreen struct {
	recordingScreen
	guide screens.GuideView
	open  bool
}

// GuideView implements the root's guide window check.
func (g *guideRecordingScreen) GuideView() (screens.GuideView, bool) {
	return g.guide, g.open
}

// Update records the message and returns the wrapper itself, so the
// root keeps seeing the GuideView method of the wrapper.
func (g *guideRecordingScreen) Update(msg screens.Msg) (screens.Screen, screens.Cmd) {
	_, cmd := g.recordingScreen.Update(msg)
	return g, cmd
}

// newGuideModel returns a root with one screen that shows a guide
// window.
func newGuideModel(t *testing.T, guide screens.GuideView) (Model, *guideRecordingScreen) {
	t.Helper()
	rec := &guideRecordingScreen{
		recordingScreen: recordingScreen{title: "Guide"},
		guide:           guide,
		open:            true,
	}
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	return New(config.Default(), store, []screens.Screen{rec}, errRunner{}), rec
}

func TestGuideWindowShowsOverView(t *testing.T) {
	m, _ := newGuideModel(t, guideFixture())
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	view := m.View()
	for _, want := range []string{
		"Turn the firewall on",
		"✗ ufw is installed but off",
		"$ ufw enable",
		"enter: run the marked step · esc: back",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("window lost %q: %q", want, view)
		}
	}
	if w, h := lipgloss.Width(view), lipgloss.Height(view); w != 100 || h != 30 {
		t.Errorf("view = %dx%d, want 100x30 with the window open", w, h)
	}
}

func TestGuideWindowOwnsKeys(t *testing.T) {
	m, rec := newGuideModel(t, guideFixture())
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

	// The arrows, the vim keys, and enter reach the owning screen.
	m = update(m,
		specialKeyMsg(tea.KeyUp), keyMsg("k"),
		specialKeyMsg(tea.KeyDown), keyMsg("j"),
		specialKeyMsg(tea.KeyEnter), keyMsg(" "),
	)
	want := []screens.Input{
		{Kind: screens.InputUp},
		{Kind: screens.InputUp},
		{Kind: screens.InputDown},
		{Kind: screens.InputDown},
		{Kind: screens.InputSelect},
		{Kind: screens.InputSelect},
	}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Errorf("inputs = %v, want %v", rec.inputs, want)
	}
}

func TestGuideWindowQDoesNotQuit(t *testing.T) {
	m, rec := newGuideModel(t, guideFixture())
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	next, cmd := m.Update(keyMsg("q"))
	m = next.(Model)
	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Error("q should not quit while a guide window is open")
		}
	}
	want := []screens.Input{{Kind: screens.InputBack}}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Errorf("inputs = %v, want q to close the window", rec.inputs)
	}

	// ctrl+c still quits.
	if _, cmd := m.Update(specialKeyMsg(tea.KeyCtrlC)); cmd == nil {
		t.Error("ctrl+c should quit with an open guide window")
	}
}

func TestGuideWindowCloseRestoresKeys(t *testing.T) {
	m, rec := newGuideModel(t, guideFixture())
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	// The screen closes its window on esc: the grid takes the keys
	// back.
	rec.open = false
	m = update(m, specialKeyMsg(tea.KeyEsc))
	m = update(m, keyMsg("s"))
	if !m.ModalOpen() {
		t.Error("settings should open once the window is gone")
	}
}

// actionGuideRecordingScreen is a recordingScreen with both a command
// window and a guide window, like the checklist while a fix runs.
type actionGuideRecordingScreen struct {
	actionRecordingScreen
	guide screens.GuideView
}

// GuideView implements the root's guide window check.
func (a *actionGuideRecordingScreen) GuideView() (screens.GuideView, bool) {
	return a.guide, true
}

// Update records the message and returns the wrapper itself, so the
// root keeps seeing both window methods of the wrapper.
func (a *actionGuideRecordingScreen) Update(msg screens.Msg) (screens.Screen, screens.Cmd) {
	_, cmd := a.recordingScreen.Update(msg)
	return a, cmd
}

func TestActionWindowSitsAboveGuide(t *testing.T) {
	rec := &actionGuideRecordingScreen{
		actionRecordingScreen: actionRecordingScreen{
			recordingScreen: recordingScreen{title: "Fix"},
			action: screens.ActionView{
				Title:   "Turn the firewall on.",
				Command: "ufw enable",
				State:   screens.ActionPending,
			},
			open: true,
		},
		guide: guideFixture(),
	}
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	m := New(config.Default(), store, []screens.Screen{rec}, errRunner{})
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	// The command window owns the keys while both windows show: the
	// arrows scroll the output, and the guide sees nothing.
	m = update(m, specialKeyMsg(tea.KeyUp), specialKeyMsg(tea.KeyDown))
	if len(rec.inputs) != 0 {
		t.Fatalf("an arrow reached the screen: %v", rec.inputs)
	}

	// Enter reaches the screen once, through the command window.
	m = update(m, specialKeyMsg(tea.KeyEnter))
	want := []screens.Input{{Kind: screens.InputSelect}}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Fatalf("inputs = %v, want %v", rec.inputs, want)
	}

	// The command window closes: the guide window takes the keys.
	rec.open = false
	m = update(m, specialKeyMsg(tea.KeyUp))
	want = []screens.Input{
		{Kind: screens.InputSelect},
		{Kind: screens.InputUp},
	}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Fatalf("inputs = %v, want the guide to own the keys: %v", rec.inputs, want)
	}
}

func TestChecklistGuideThroughRoot(t *testing.T) {
	m := newTestModel(t)
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)

	// The checklist starts: its checks fail on the test runner, and
	// the screen keeps the unread issues. A failed fail2ban client
	// reads as a stopped service, so that row stands first as an
	// open warning; the firewall is the first unread row after it.
	m = update(m, cmd())
	m = update(m, specialKeyMsg(tea.KeyDown))
	m = update(m, keyMsg("enter"))

	view := m.View()
	for _, want := range []string{
		"Turn the firewall on",
		"cannot read the state",
		"$ apt-get install --yes ufw (needs root)",
		"enter: run the marked step · esc: back",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("guide lost %q: %q", want, view)
		}
	}

	// Esc closes the guide: the list shows again.
	m = update(m, specialKeyMsg(tea.KeyEsc))
	if strings.Contains(m.View(), "Fix steps") {
		t.Error("esc should close the guide window")
	}
}

func TestSaveCommandWritesFile(t *testing.T) {
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	m := New(config.Default(), store, screens.NewRow(screens.Deps{Run: errRunner{}}), errRunner{})

	next, cmd := m.Update(keyMsg("p"))
	if cmd == nil {
		t.Fatal("a layout change should save the settings")
	}
	m = next.(Model)
	msg := cmd()
	save, ok := findSaveSettingsMsg(msg)
	if !ok {
		t.Fatalf("the layout change produced %T, want a settings save", msg)
	}
	if err := save.err; err != nil {
		t.Fatalf("save: %v", err)
	}
	m = update(m, save)
	if m.saveErr != "" {
		t.Errorf("save error kept after a good save: %q", m.saveErr)
	}

	got, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Layout != config.LayoutDual {
		t.Errorf("stored layout = %q, want dual", got.Layout)
	}
}

// findSaveSettingsMsg picks the settings save result out of a command
// result. A layout change also starts the screens that just became
// visible, so the save may arrive inside a batch.
func findSaveSettingsMsg(msg tea.Msg) (saveSettingsMsg, bool) {
	switch msg := msg.(type) {
	case saveSettingsMsg:
		return msg, true
	case tea.BatchMsg:
		for _, cmd := range msg {
			if cmd == nil {
				continue
			}
			if save, ok := findSaveSettingsMsg(cmd()); ok {
				return save, true
			}
		}
	}
	return saveSettingsMsg{}, false
}

// scriptRunner replays canned output per command, for bar reads.
type scriptRunner struct {
	cues map[string]string
}

func (s scriptRunner) Run(_ context.Context, name string, args ...string) (string, error) {
	key := strings.TrimSpace(name + " " + strings.Join(args, " "))
	out, ok := s.cues[key]
	if !ok {
		return "", errors.New("no canned output for " + key)
	}
	return out, nil
}

// barScriptCues holds one round of canned system output for a bar read.
func barScriptCues() map[string]string {
	return map[string]string{
		"cat /proc/stat":    "cpu  100 20 80 780 20 0 0 0 0 0\n",
		"cat /proc/meminfo": "MemTotal: 10000000 kB\nMemAvailable: 6000000 kB\n",
		"cat /proc/loadavg": "0.52 0.58 0.59 1/321 12345\n",
		"cat /proc/uptime":  "93672 352383\n",
		"cat /proc/net/dev": " eth0: 1000000 2000 0 0 0 0 0 0 500000 1800 0 0 0 0 0 0\n",
		"df -P /":           "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/vda1 41152812 29035124 9950564 75% /\n",
		"who":               "alice pts/0 2026-11-22 10:00 (10.0.0.5)\n",
	}
}

func TestTickStartsBarRead(t *testing.T) {
	m := update(newTestModel(t), tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.metricsPending {
		t.Fatal("no read should run before the first tick")
	}
	m = update(m, tickMsg{at: time.Now()})
	if !m.metricsPending {
		t.Fatal("the tick did not start a bar read")
	}
	if cmd := m.collectMetrics(); cmd != nil {
		t.Error("a second read started before the first returned")
	}

	// The read returns: the next tick may read again.
	m = update(m, metricsMsg{err: errors.New("read failed")})
	if m.metricsPending {
		t.Error("the flag did not clear when the read returned")
	}
	if cmd := m.collectMetrics(); cmd == nil {
		t.Error("no new read after the previous one returned")
	}
}

func TestMetricsMsgStoresValues(t *testing.T) {
	m := update(newTestModel(t),
		tea.WindowSizeMsg{Width: 100, Height: 30},
		tickMsg{at: time.Date(2026, 11, 22, 14, 3, 22, 0, time.UTC)},
	)
	good := sys.Metrics{
		CPU: 12, RAM: 41, Disk: 71,
		NetDown: 1024 * 1024, NetUp: 2048,
		Procs: 187,
	}
	m = update(m, metricsMsg{metrics: good})
	view := m.View()
	for _, want := range []string{"CPU 12%", "RAM 41%", "Disk 71%", "14:03:22", "Net ↓1M ↑2K"} {
		if !strings.Contains(view, want) {
			t.Errorf("the bar lost %q: %q", want, view)
		}
	}

	// A failed read keeps the last good values.
	m = update(m, metricsMsg{err: errors.New("read failed")})
	if m.metrics != good {
		t.Errorf("a failed read replaced the values: %+v", m.metrics)
	}
}

func TestCollectMetricsReadsSystem(t *testing.T) {
	run := scriptRunner{cues: barScriptCues()}
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	m := New(config.Default(), store, screens.NewRow(screens.Deps{Run: errRunner{}}), run)

	cmd := m.collectMetrics()
	if cmd == nil {
		t.Fatal("the first read should start")
	}
	msg, ok := cmd().(metricsMsg)
	if !ok {
		t.Fatalf("the read produced %T, want metricsMsg", msg)
	}
	if msg.err != nil {
		t.Fatalf("read: %v", msg.err)
	}
	if msg.metrics.RAM != 40 || msg.metrics.Disk != 75 || msg.metrics.Users != 1 {
		t.Errorf("first read values = %+v", msg.metrics)
	}
	if msg.metrics.CPU != sys.MetricsUnknown {
		t.Errorf("first read cpu = %v, want unknown", msg.metrics.CPU)
	}
}

// markerMsg marks the screen that received a routed command result.
type markerMsg struct{}

// recordingScreen is a fake screen that records what the root sends.
type recordingScreen struct {
	title   string
	inputs  []screens.Input
	ticks   int
	started bool
	marker  bool
	focus   bool // the last Focus message
}

func (r *recordingScreen) Title() string { return r.title }

func (r *recordingScreen) Init() screens.Cmd {
	r.started = true
	return func() screens.Msg { return markerMsg{} }
}

func (r *recordingScreen) Update(msg screens.Msg) (screens.Screen, screens.Cmd) {
	switch msg := msg.(type) {
	case screens.Input:
		r.inputs = append(r.inputs, msg)
		if msg.Kind == screens.InputSelect {
			return r, func() screens.Msg { return markerMsg{} }
		}
	case screens.Tick:
		r.ticks++
	case screens.Focus:
		r.focus = msg.On
	case markerMsg:
		r.marker = true
	}
	return r, nil
}

func (r *recordingScreen) View(width, height int) view.Frame {
	return view.New(view.Text("recording body"))
}

func newRecordingModel(t *testing.T) (Model, *recordingScreen) {
	t.Helper()
	rec := &recordingScreen{title: "Rec"}
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	return New(config.Default(), store, []screens.Screen{rec}, errRunner{}), rec
}

func TestScreensStartWhenVisible(t *testing.T) {
	m, rec := newRecordingModel(t)
	next, cmd := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)
	if !rec.started {
		t.Error("the visible screen did not start")
	}
	msg := cmd()
	routed, ok := msg.(screenMsg)
	if !ok || routed.screen != 0 {
		t.Fatalf("the start produced %T, want a screenMsg for screen 0", msg)
	}
	m = update(m, msg)
	if !rec.marker {
		t.Error("the started screen did not receive its first message")
	}
}

func TestInputsGoToFocusedScreen(t *testing.T) {
	m, rec := newRecordingModel(t)
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	// Grid keys stay with the grid and do not reach the screen.
	m = update(m, keyMsg("["))
	if len(rec.inputs) != 0 {
		t.Errorf("a page key reached the screen: %v", rec.inputs)
	}
	m = update(m, specialKeyMsg(tea.KeyRight))
	if m.Page() != 1 {
		t.Error("the right key should not switch pages anymore")
	}
	if len(rec.inputs) != 1 || rec.inputs[0].Kind != screens.InputRight {
		t.Errorf("inputs = %v, want one InputRight", rec.inputs)
	}

	m = update(m,
		specialKeyMsg(tea.KeyDown),
		specialKeyMsg(tea.KeyEnter),
		keyMsg("r"),
	)
	want := []screens.Input{
		{Kind: screens.InputRight},
		{Kind: screens.InputDown},
		{Kind: screens.InputSelect},
		{Kind: screens.InputRefresh},
	}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Errorf("inputs = %v, want %v", rec.inputs, want)
	}
}

// TestVimKeysAreArrows checks that h, j, k, l move the cursor like the
// arrows do.
func TestVimKeysAreArrows(t *testing.T) {
	m, rec := newRecordingModel(t)
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m = update(m, keyMsg("h"), keyMsg("j"), keyMsg("k"), keyMsg("l"))
	want := []screens.Input{
		{Kind: screens.InputLeft},
		{Kind: screens.InputDown},
		{Kind: screens.InputUp},
		{Kind: screens.InputRight},
	}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Errorf("inputs = %v, want %v", rec.inputs, want)
	}
}

// holds the input focus tells its screen, and every move re-tells the
// visible screens.
func TestFocusReachesVisibleScreens(t *testing.T) {
	settings := config.Default()
	settings.Layout = config.LayoutDual
	rec1 := &recordingScreen{title: "One"}
	rec2 := &recordingScreen{title: "Two"}
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	m := New(settings, store, []screens.Screen{rec1, rec2}, errRunner{})
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	if !rec1.focus || rec2.focus {
		t.Fatalf("the first pane should start focused: %v %v", rec1.focus, rec2.focus)
	}

	// Tab moves the focus to the second pane.
	m = update(m, specialKeyMsg(tea.KeyTab))
	if rec1.focus || !rec2.focus {
		t.Fatalf("focus after tab: %v %v", rec1.focus, rec2.focus)
	}

	// The layout cycle re-syncs: a single pane puts the focus back on
	// the first screen.
	m = update(m, keyMsg("p")) // dual -> quad
	m = update(m, keyMsg("p")) // quad -> single
	if !rec1.focus {
		t.Fatal("the layout change should focus the first pane")
	}
}

func TestScreenCommandRoutesBack(t *testing.T) {
	m, rec := newRecordingModel(t)
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})

	next, cmd := m.Update(specialKeyMsg(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("enter should produce the screen command")
	}
	msg := cmd()
	routed, ok := msg.(screenMsg)
	if !ok {
		t.Fatalf("the command produced %T, want screenMsg", msg)
	}
	if routed.screen != 0 {
		t.Errorf("routed to screen %d, want 0", routed.screen)
	}
	m = update(next.(Model), msg)
	if !rec.marker {
		t.Error("the routed message did not reach the screen")
	}
}

func TestTickReachesScreen(t *testing.T) {
	m, rec := newRecordingModel(t)
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	next, cmd := m.Update(tickMsg{at: time.Now()})
	if cmd == nil {
		t.Error("the tick should continue")
	}
	m = next.(Model)
	if rec.ticks != 1 {
		t.Errorf("ticks = %d, want 1", rec.ticks)
	}
}

func TestViewFillsScreen(t *testing.T) {
	m := update(newTestModel(t), tea.WindowSizeMsg{Width: 100, Height: 30})
	if got := lipgloss.Width(m.View()); got != 100 {
		t.Errorf("view width = %d, want 100", got)
	}
	if got := lipgloss.Height(m.View()); got != 30 {
		t.Errorf("view height = %d, want 30", got)
	}

	// With an open modal the view keeps its size.
	m = update(m, keyMsg("s"))
	if got := lipgloss.Height(m.View()); got != 30 {
		t.Errorf("view height with modal = %d, want 30", got)
	}
	if got := lipgloss.Width(m.View()); got != 100 {
		t.Errorf("view width with modal = %d, want 100", got)
	}
}

func TestViewShowsUsersScreen(t *testing.T) {
	m := update(newTestModel(t), tea.WindowSizeMsg{Width: 100, Height: 30})
	for range 4 {
		m = update(m, keyMsg("]"))
	}
	view := m.View()
	if !strings.Contains(view, "Users") {
		t.Error("the users screen is not in the view")
	}
	if !strings.Contains(view, "Loading users") {
		t.Errorf("the users screen does not show its loading state: %q", view)
	}
}

func TestViewTooSmall(t *testing.T) {
	m := update(newTestModel(t), tea.WindowSizeMsg{Width: 40, Height: 10})
	view := m.View()
	if lipgloss.Height(view) != 10 {
		t.Errorf("view height = %d, want 10", lipgloss.Height(view))
	}
	if !strings.Contains(view, "Terminal too small") {
		t.Errorf("view does not show the size hint: %q", view)
	}
}
