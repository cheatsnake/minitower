// Package tui renders the minitower interface with Bubble Tea and Lip
// Gloss. It translates keys into neutral screen events, runs screen
// commands, and paints neutral view frames.
package tui

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/config"
	"github.com/cheatsnake/minitower/internal/screens"
	"github.com/cheatsnake/minitower/internal/sys"
)

// Minimum terminal size for the full interface.
const (
	MinWidth  = 80
	MinHeight = 24
)

// headerHeight is the number of lines above the pane grid.
const headerHeight = 1

// tickEvery is the clock period for the visible screens.
const tickEvery = time.Second

// Model is the root model of the interface.
type Model struct {
	settings config.Settings
	store    *config.Store
	screens  []screens.Screen
	started  []bool // true when a screen ran its Init

	page  int // current page in the screen row, starts at 1
	focus int // index of the focused pane slot

	width  int
	height int

	run            sys.Runner   // system reader for the status bar
	sampler        *sys.Sampler // keeps the rate baselines between reads
	metrics        sys.Metrics  // last good bar values
	metricsPending bool         // true while a bar read is on its way
	now            time.Time    // time of the last tick, for the clock

	modal     settingsModal
	modalOpen bool
	saveErr   string // last settings save error, shown in the modal
}

// New returns the root model for the given screen row. The runner
// reads the status bar values.
func New(settings config.Settings, store *config.Store, row []screens.Screen, run sys.Runner) Model {
	settings = settings.Normalize()
	return Model{
		settings: settings,
		store:    store,
		screens:  row,
		started:  make([]bool, len(row)),
		page:     ClampPage(1, len(row), settings.Layout.Panes()),
		run:      run,
		sampler:  sys.NewSampler(),
		metrics:  sys.NoMetrics,
	}
}

// Init implements tea.Model. It starts the interface clock.
func (m Model) Init() tea.Cmd {
	return tea.Tick(tickEvery, func(t time.Time) tea.Msg { return tickMsg{at: t} })
}

// tickMsg drives the periodic refresh of the visible screens.
type tickMsg struct{ at time.Time }

// screenMsg routes a message from a screen command back to its screen.
type screenMsg struct {
	screen int // row index of the target screen
	msg    screens.Msg
}

// screenCmd wraps a screen command so its result returns to the screen.
func screenCmd(index int, cmd screens.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		return screenMsg{screen: index, msg: cmd()}
	}
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, m.startVisible()
	case tickMsg:
		m.now = msg.at
		cmds := []tea.Cmd{
			tea.Tick(tickEvery, func(t time.Time) tea.Msg { return tickMsg{at: t} }),
		}
		cmds = append(cmds, m.startVisible())
		cmds = append(cmds, m.tickScreens(msg.at)...)
		if cmd := m.collectMetrics(); cmd != nil {
			cmds = append(cmds, cmd)
		}
		return m, tea.Batch(cmds...)
	case screenMsg:
		if msg.screen < 0 || msg.screen >= len(m.screens) {
			return m, nil
		}
		next, cmd := m.screens[msg.screen].Update(msg.msg)
		m.screens[msg.screen] = next
		return m, screenCmd(msg.screen, cmd)
	case saveSettingsMsg:
		if msg.err != nil {
			m.saveErr = msg.err.Error()
		} else {
			m.saveErr = ""
		}
		return m, nil
	case metricsMsg:
		m.metricsPending = false
		if msg.err == nil {
			m.metrics = msg.metrics
		}
		return m, nil
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

// handleKey routes a key press: close or suspend, grid navigation, or
// screen input.
func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == keyForceQuit {
		return m, tea.Quit
	}
	if m.modalOpen {
		return m.handleModalKey(msg.String())
	}
	switch msg.String() {
	case keySuspend:
		// q keeps the app alive in the background: fg brings it back,
		// and the visible screens refresh on the next tick after that.
		return m, tea.Suspend
	case keyFullQuit:
		return m, tea.Quit
	case keyNextPane:
		m.focus = (m.focus + 1) % m.panes()
	case keyPrevPane:
		m.focus = (m.focus - 1 + m.panes()) % m.panes()
	case keyNextPage:
		m.page = ClampPage(m.page+1, len(m.screens), m.panes())
		return m, m.startVisible()
	case keyPrevPage:
		m.page = ClampPage(m.page-1, len(m.screens), m.panes())
		return m, m.startVisible()
	case keyLayoutCycle:
		return m.withLayout(m.settings.Layout.Next())
	case keySettings:
		m.modalOpen = true
		m.modal = newSettingsModal()
		m.saveErr = ""
	default:
		return m.forwardInput(msg)
	}
	return m, nil
}

// handleModalKey handles keys while the settings window is open.
func (m Model) handleModalKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case keyModalClose, keyModalCloseAlt:
		m.modalOpen = false
	case keyModalUp, keyModalUpAlt:
		m.modal.up()
	case keyModalDown, keyModalDownAlt:
		m.modal.down()
	case keyModalLeft, keyModalLeftArrow:
		if m.modal.onLayoutRow() {
			return m.withLayout(m.settings.Layout.Prev())
		}
		return m.withBarCycleBack(m.modal.barItem())
	case keyModalRight, keyModalRightArrow:
		if m.modal.onLayoutRow() {
			return m.withLayout(m.settings.Layout.Next())
		}
		return m.withBarCycle(m.modal.barItem())
	case keyModalSelect, keyModalToggle:
		if m.modal.onLayoutRow() {
			return m.withLayout(m.settings.Layout.Next())
		}
		return m.withBarCycle(m.modal.barItem())
	}
	return m, nil
}

// withLayout returns a copy of the model with a new layout. The page and
// the focus stay in range, newly visible screens start, and the settings
// are saved to disk.
func (m Model) withLayout(kind config.LayoutKind) (tea.Model, tea.Cmd) {
	m.settings.Layout = kind
	m.page = ClampPage(m.page, len(m.screens), kind.Panes())
	if m.focus >= kind.Panes() {
		m.focus = 0
	}
	return m, tea.Batch(SaveSettingsCmd(m.store, m.settings), m.startVisible())
}

// withBarCycle returns a copy with the bar item moved to the next
// section, and saves the settings to disk.
func (m Model) withBarCycle(item config.BarItem) (tea.Model, tea.Cmd) {
	m.settings.Bar.Cycle(item)
	return m, SaveSettingsCmd(m.store, m.settings)
}

// withBarCycleBack returns a copy with the bar item moved to the
// previous section, and saves the settings to disk.
func (m Model) withBarCycleBack(item config.BarItem) (tea.Model, tea.Cmd) {
	m.settings.Bar.CycleBack(item)
	return m, SaveSettingsCmd(m.store, m.settings)
}

// forwardInput translates a key press and sends it to the focused
// screen.
func (m Model) forwardInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	input, ok := translateInput(msg)
	if !ok {
		return m, nil
	}
	row := PageRow(len(m.screens), m.panes(), m.page)
	index := row[m.focus]
	if index < 0 {
		return m, nil
	}
	next, cmd := m.screens[index].Update(input)
	m.screens[index] = next
	return m, screenCmd(index, cmd)
}

// startVisible starts the screens that just became visible and have not
// started yet. It returns their first commands.
func (m *Model) startVisible() tea.Cmd {
	var cmds []tea.Cmd
	for _, index := range m.visibleScreens() {
		if m.started[index] {
			continue
		}
		m.started[index] = true
		if cmd := m.screens[index].Init(); cmd != nil {
			cmds = append(cmds, screenCmd(index, cmd))
		}
	}
	return tea.Batch(cmds...)
}

// tickScreens forwards the clock to the started screens on the current
// page.
func (m *Model) tickScreens(at time.Time) []tea.Cmd {
	var cmds []tea.Cmd
	for _, index := range m.visibleScreens() {
		if !m.started[index] {
			continue
		}
		next, cmd := m.screens[index].Update(screens.Tick{At: at})
		m.screens[index] = next
		if cmd != nil {
			cmds = append(cmds, screenCmd(index, cmd))
		}
	}
	return cmds
}

// visibleScreens returns the row indexes of the screens on the current
// page.
func (m Model) visibleScreens() []int {
	row := PageRow(len(m.screens), m.panes(), m.page)
	indexes := make([]int, 0, len(row))
	for _, index := range row {
		if index >= 0 {
			indexes = append(indexes, index)
		}
	}
	return indexes
}

// metricsMsg reports the result of one status bar read.
type metricsMsg struct {
	metrics sys.Metrics
	err     error
}

// collectMetrics starts one status bar read. Reads never overlap: a
// new one waits until the running one returns. The first tick starts
// the first read, and a failed read keeps the last good values.
func (m *Model) collectMetrics() tea.Cmd {
	if m.run == nil || m.metricsPending {
		return nil
	}
	m.metricsPending = true
	sampler, run := m.sampler, m.run
	return func() tea.Msg {
		metrics, err := sampler.Sample(context.Background(), run)
		return metricsMsg{metrics: metrics, err: err}
	}
}

// Page returns the current page number, starting at 1.
func (m Model) Page() int { return m.page }

// FocusedPane returns the index of the focused pane slot.
func (m Model) FocusedPane() int { return m.focus }

// ModalOpen reports whether the settings window is open.
func (m Model) ModalOpen() bool { return m.modalOpen }

// Settings returns the current settings.
func (m Model) Settings() config.Settings { return m.settings }

// Size returns the current terminal size in cells.
func (m Model) Size() (int, int) { return m.width, m.height }

func (m Model) panes() int { return m.settings.Layout.Panes() }

// View implements tea.Model.
func (m Model) View() string {
	if m.width < MinWidth || m.height < MinHeight {
		return m.viewTooSmall()
	}
	grid := m.viewGrid(m.width, m.height-headerHeight-BarHeight)
	view := lipgloss.JoinVertical(lipgloss.Left,
		m.viewHeader(),
		grid,
		RenderBar(m.settings.Bar, m.metrics, m.now, m.width),
	)
	view = styleBase.Width(m.width).Height(m.height).Render(view)
	if m.modalOpen {
		view = m.viewModal(view)
	}
	return view
}

// viewGrid renders the pane grid of the current page.
func (m Model) viewGrid(width, height int) string {
	kind := m.settings.Layout
	rects := PanesRects(kind, width, height)
	row := PageRow(len(m.screens), kind.Panes(), m.page)

	boxes := make([]string, len(rects))
	for i, rect := range rects {
		focused := m.focus == i
		if row[i] < 0 {
			boxes[i] = paneBox("", styleFaint.Render("empty"), rect, focused)
			continue
		}
		screen := m.screens[row[i]]
		title := fmt.Sprintf("%d. %s", row[i]+1, screen.Title())
		body := renderFrame(screen.View(rect.W-4, rect.H-3), rect.W-4, rect.H-3)
		boxes[i] = paneBox(title, body, rect, focused)
	}
	return joinPanes(kind, boxes)
}

// viewHeader renders the top line: app name, key hints, page state.
func (m Model) viewHeader() string {
	hint := styleFaint.Render("tab focus · [ ] pages · l layout · s settings · q quit")
	right := styleFaint.Render(fmt.Sprintf("page %d/%d · %s",
		m.page, PageCount(len(m.screens), m.panes()), m.settings.Layout))
	return ComposeSections(m.width, styleHeaderApp.Render("minitower"), hint, right)
}

// viewModal draws the settings window over the rendered view.
func (m Model) viewModal(base string) string {
	box := m.modal.view(m.settings, m.saveErr)
	top := (m.height - lipgloss.Height(box)) / 2
	left := (m.width - lipgloss.Width(box)) / 2
	return Overlay(base, box, top, left)
}

// viewTooSmall renders the hint shown below the minimum size.
func (m Model) viewTooSmall() string {
	msg := styleFaint.Render(fmt.Sprintf(
		"Terminal too small: need %dx%d, have %dx%d.",
		MinWidth, MinHeight, m.width, m.height))
	msg = truncateCells(msg, m.width) // keep the line count, whatever the width
	return styleBase.
		Width(m.width).Height(m.height).
		Render(lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, msg))
}

// saveSettingsMsg reports the result of writing settings to disk.
type saveSettingsMsg struct{ err error }

// SaveSettingsCmd returns a command that writes settings to the store.
func SaveSettingsCmd(store *config.Store, settings config.Settings) tea.Cmd {
	return func() tea.Msg {
		if store == nil {
			return saveSettingsMsg{}
		}
		return saveSettingsMsg{err: store.Save(settings)}
	}
}
