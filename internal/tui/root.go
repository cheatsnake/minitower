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

	actionScroll int // lines the command window scrolled up from the tail
	logsScroll   int // lines the logs window scrolled up from the tail
	logsLines    int // log lines seen at the last scroll sync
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
		return m, m.revisible()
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
		m.syncLogsScroll()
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

// handleKey routes a key press: close, grid navigation, or screen
// input.
func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if msg.String() == keyForceQuit {
		return m, tea.Quit
	}
	if m.modalOpen {
		return m.handleModalKey(msg.String())
	}
	if action, owner, ok := m.actionWindow(); ok {
		return m.handleActionKey(msg, action, owner)
	}
	if _, owner, ok := m.formWindow(); ok {
		// A form owns the keys until it closes: the arrows move
		// between the fields, and every rune is text.
		return m.handleFormKey(msg, owner)
	}
	if _, owner, ok := m.menuWindow(); ok {
		// A menu walks its actions like a guide walks its steps.
		return m.handleMenuKey(msg, owner)
	}
	if _, owner, ok := m.guideWindow(); ok {
		// No command window can be open now: a guide holds the keys
		// until it closes.
		m.actionScroll = 0
		return m.handleGuideKey(msg, owner)
	}
	if logs, owner, ok := m.logsWindow(); ok {
		return m.handleLogsKey(msg, logs, owner)
	}
	// No command window: a scroll left by the last one means nothing.
	m.actionScroll = 0
	m.logsScroll = 0
	switch msg.String() {
	case keyQuit:
		// A running action owns the app: quitting in the middle of an
		// upgrade could leave the package manager half done. ctrl+c
		// still closes it.
		if m.anyBusy() {
			return m, nil
		}
		return m, tea.Quit
	case keyNextPane:
		m.focus = (m.focus + 1) % m.panes()
		m.syncFocus()
	case keyPrevPane:
		m.focus = (m.focus - 1 + m.panes()) % m.panes()
		m.syncFocus()
	case keyNextPage:
		m.page = ClampPage(m.page+1, len(m.screens), m.panes())
		return m, m.revisible()
	case keyPrevPage:
		m.page = ClampPage(m.page-1, len(m.screens), m.panes())
		return m, m.revisible()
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
		return m.withBarCycleBack(m.modal.barItem())
	case keyModalRight, keyModalRightArrow, keyModalSelect, keyModalToggle:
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
	return m, tea.Batch(SaveSettingsCmd(m.store, m.settings), m.revisible())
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

// handleActionKey handles keys while a command window is open. The
// window owns the keys: enter runs the command or closes the window,
// esc (and q) close it, the arrows and j/k scroll the output, and every
// other key waits. A running command ignores enter and esc inside the
// screen, so the app cannot quit in the middle of an upgrade.
func (m Model) handleActionKey(msg tea.KeyMsg, action screens.ActionView, owner int) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case keyScreenSelect, keyScreenSelect2:
		return m.sendActionKey(owner, screens.Input{Kind: screens.InputSelect})
	case keyScreenBack, keyQuit:
		return m.sendActionKey(owner, screens.Input{Kind: screens.InputBack})
	case keyScreenUp, keyScreenUpAlt:
		limit := max(len(action.Output)-actionOutputRows(action, m.width, m.height), 0)
		m.actionScroll = min(m.actionScroll+1, limit)
	case keyScreenDown, keyScreenDownAlt:
		m.actionScroll = max(m.actionScroll-1, 0)
	}
	return m, nil
}

// sendActionKey forwards a key to the screen that owns the command
// window and resets the scroll when the window closes.
func (m Model) sendActionKey(owner int, input screens.Input) (tea.Model, tea.Cmd) {
	next, cmd := m.sendInput(owner, input)
	if _, _, ok := next.actionWindow(); !ok {
		next.actionScroll = 0
	}
	return next, cmd
}

// handleGuideKey handles keys while a guide window is open. The window
// owns the keys: the arrows and j/k walk the fix steps, enter runs the
// marked one, esc (and q) close the window, and every other key waits.
func (m Model) handleGuideKey(msg tea.KeyMsg, owner int) (tea.Model, tea.Cmd) {
	var input screens.Input
	switch msg.String() {
	case keyScreenUp, keyScreenUpAlt:
		input = screens.Input{Kind: screens.InputUp}
	case keyScreenDown, keyScreenDownAlt:
		input = screens.Input{Kind: screens.InputDown}
	case keyScreenSelect, keyScreenSelect2:
		input = screens.Input{Kind: screens.InputSelect}
	case keyScreenBack, keyQuit:
		input = screens.Input{Kind: screens.InputBack}
	default:
		return m, nil
	}
	return m.sendInput(owner, input)
}

// handleMenuKey handles keys while a menu window is open. The window
// owns the keys: the arrows and j/k walk the actions, enter runs the
// marked one, esc (and q) close the window, and every other key waits.
func (m Model) handleMenuKey(msg tea.KeyMsg, owner int) (tea.Model, tea.Cmd) {
	var input screens.Input
	switch msg.String() {
	case keyScreenUp, keyScreenUpAlt:
		input = screens.Input{Kind: screens.InputUp}
	case keyScreenDown, keyScreenDownAlt:
		input = screens.Input{Kind: screens.InputDown}
	case keyScreenSelect, keyScreenSelect2:
		input = screens.Input{Kind: screens.InputSelect}
	case keyScreenBack, keyQuit:
		input = screens.Input{Kind: screens.InputBack}
	default:
		return m, nil
	}
	return m.sendInput(owner, input)
}

// handleFormKey handles keys while a form window is open. The window
// owns the keys: the arrows move between the fields, runes and
// backspace edit the focused one, enter submits, esc closes the window,
// and every other key waits. The vim keys j and k and the q key are
// plain text here, and a space stays a space: a real name needs both.
func (m Model) handleFormKey(msg tea.KeyMsg, owner int) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case keyScreenUp:
		return m.sendInput(owner, screens.Input{Kind: screens.InputUp})
	case keyScreenDown:
		return m.sendInput(owner, screens.Input{Kind: screens.InputDown})
	case keyScreenSelect:
		return m.sendInput(owner, screens.Input{Kind: screens.InputSelect})
	case keyScreenBack:
		return m.sendInput(owner, screens.Input{Kind: screens.InputBack})
	case keyScreenBackspace:
		return m.sendInput(owner, screens.Input{Kind: screens.InputBackspace})
	case keyScreenSelect2:
		return m.sendInput(owner, screens.Input{Kind: screens.InputRune, Rune: ' '})
	}
	if msg.Type != tea.KeyRunes || len(msg.Runes) == 0 {
		return m, nil
	}
	// A paste arrives as one key message: feed every rune to the form as
	// text, so a public key pastes whole.
	for _, r := range msg.Runes {
		next, cmd := m.sendInput(owner, screens.Input{Kind: screens.InputRune, Rune: r})
		m = next
		if cmd != nil {
			return m, cmd
		}
	}
	return m, nil
}

// handleLogsKey handles keys while a logs window is open. The window
// owns the keys: the arrows and j/k scroll the lines, f toggles the
// live follow, esc (and q) close the window, and every other key
// waits.
func (m Model) handleLogsKey(msg tea.KeyMsg, logs screens.LogsView, owner int) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case keyScreenBack, keyQuit:
		return m.sendLogsKey(owner, screens.Input{Kind: screens.InputBack})
	case keyFollowToggle:
		next, cmd := m.sendLogsKey(owner, screens.Input{Kind: screens.InputRune, Rune: 'f'})
		// A follow that just started jumps back to the live tail.
		if view, _, ok := next.logsWindow(); ok && view.Following {
			next.logsScroll = 0
		}
		return next, cmd
	case keyScreenUp, keyScreenUpAlt:
		limit := max(len(logs.Lines)-logsWindowRows(logs, m.width, m.height), 0)
		m.logsScroll = min(m.logsScroll+1, limit)
	case keyScreenDown, keyScreenDownAlt:
		m.logsScroll = max(m.logsScroll-1, 0)
	}
	return m, nil
}

// sendLogsKey forwards a key to the screen that owns the logs window
// and resets the scroll when the window closes.
func (m Model) sendLogsKey(owner int, input screens.Input) (Model, tea.Cmd) {
	next, cmd := m.sendInput(owner, input)
	if _, _, ok := next.logsWindow(); !ok {
		next.logsScroll = 0
		next.logsLines = 0
	}
	return next, cmd
}

// syncLogsScroll keeps the reading position while a live stream adds
// lines. The scroll counts up from the tail, so growing output must
// grow the distance when the user scrolled away from the tail.
func (m *Model) syncLogsScroll() {
	logs, _, ok := m.logsWindow()
	if !ok {
		m.logsScroll, m.logsLines = 0, 0
		return
	}
	if m.logsScroll > 0 {
		m.logsScroll = max(m.logsScroll+len(logs.Lines)-m.logsLines, 0)
	}
	m.logsLines = len(logs.Lines)
}

// actionViewer is a screen with a command window: a pending action, a
// running command, or its result.
type actionViewer interface {
	ActionView() (screens.ActionView, bool)
}

// actionWindow returns the command window of the focused screen and
// its screen index.
func (m Model) actionWindow() (screens.ActionView, int, bool) {
	index := m.focusedScreen()
	if index < 0 {
		return screens.ActionView{}, 0, false
	}
	viewer, ok := m.screens[index].(actionViewer)
	if !ok {
		return screens.ActionView{}, 0, false
	}
	action, open := viewer.ActionView()
	return action, index, open
}

// guideViewer is a screen with a guide window: the issue guide of the
// checklist.
type guideViewer interface {
	GuideView() (screens.GuideView, bool)
}

// guideWindow returns the guide window of the focused screen and its
// screen index.
func (m Model) guideWindow() (screens.GuideView, int, bool) {
	index := m.focusedScreen()
	if index < 0 {
		return screens.GuideView{}, 0, false
	}
	viewer, ok := m.screens[index].(guideViewer)
	if !ok {
		return screens.GuideView{}, 0, false
	}
	guide, open := viewer.GuideView()
	return guide, index, open
}

// logsViewer is a screen with a logs window: the journal lines of one
// unit, and their live follow.
type logsViewer interface {
	LogsView() (screens.LogsView, bool)
}

// logsWindow returns the logs window of the focused screen and its
// screen index.
func (m Model) logsWindow() (screens.LogsView, int, bool) {
	index := m.focusedScreen()
	if index < 0 {
		return screens.LogsView{}, 0, false
	}
	viewer, ok := m.screens[index].(logsViewer)
	if !ok {
		return screens.LogsView{}, 0, false
	}
	logs, open := viewer.LogsView()
	return logs, index, open
}

// formViewer is a screen with a form window: the typed fields of one
// change.
type formViewer interface {
	FormView() (screens.FormView, bool)
}

// formWindow returns the form window of the focused screen and its
// screen index.
func (m Model) formWindow() (screens.FormView, int, bool) {
	index := m.focusedScreen()
	if index < 0 {
		return screens.FormView{}, 0, false
	}
	viewer, ok := m.screens[index].(formViewer)
	if !ok {
		return screens.FormView{}, 0, false
	}
	form, open := viewer.FormView()
	return form, index, open
}

// menuViewer is a screen with a menu window: the actions of one item.
type menuViewer interface {
	MenuView() (screens.MenuView, bool)
}

// menuWindow returns the menu window of the focused screen and its
// screen index.
func (m Model) menuWindow() (screens.MenuView, int, bool) {
	index := m.focusedScreen()
	if index < 0 {
		return screens.MenuView{}, 0, false
	}
	viewer, ok := m.screens[index].(menuViewer)
	if !ok {
		return screens.MenuView{}, 0, false
	}
	menu, open := viewer.MenuView()
	return menu, index, open
}

// titleHinter is a screen that shows a key hint right of its title.
type titleHinter interface {
	TitleHint() string
}

// focusedScreen returns the screen row index of the focused pane, or
// -1 when the pane is empty.
func (m Model) focusedScreen() int {
	row := PageRow(len(m.screens), m.panes(), m.page)
	if m.focus < 0 || m.focus >= len(row) {
		return -1
	}
	return row[m.focus]
}

// forwardInput translates a key press and sends it to the focused
// screen.
func (m Model) forwardInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	input, ok := translateInput(msg)
	if !ok {
		return m, nil
	}
	index := m.focusedScreen()
	if index < 0 {
		return m, nil
	}
	return m.sendInput(index, input)
}

// sendInput delivers one input event to a screen and wraps its
// command for the screen.
func (m Model) sendInput(index int, input screens.Input) (Model, tea.Cmd) {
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

// revisible starts the screens that just became visible and re-syncs
// the input focus of every visible pane. It is the reaction to size,
// page, and layout moves.
func (m *Model) revisible() tea.Cmd {
	cmd := m.startVisible()
	m.syncFocus()
	return cmd
}

// syncFocus tells every visible screen whether its pane has the
// input focus. Screens paint their cursor row as a full-width bar
// only in the focused pane, so every focus move re-syncs the panes.
func (m *Model) syncFocus() {
	row := PageRow(len(m.screens), m.panes(), m.page)
	for slot, index := range row {
		if index < 0 || !m.started[index] {
			continue
		}
		next, _ := m.screens[index].Update(screens.Focus{On: m.focus == slot})
		m.screens[index] = next
	}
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

// busyScreen is a screen with a running action.
type busyScreen interface {
	Busy() bool
}

// anyBusy reports whether any screen runs an action. The app stays
// open while one runs: quitting in the middle of an upgrade could
// leave the package manager half done.
func (m Model) anyBusy() bool {
	for _, screen := range m.screens {
		if busy, ok := screen.(busyScreen); ok && busy.Busy() {
			return true
		}
	}
	return false
}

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
	if logs, _, ok := m.logsWindow(); ok {
		view = m.viewLogsModal(view, logs)
	}
	if guide, _, ok := m.guideWindow(); ok {
		view = m.viewGuideModal(view, guide)
	}
	if menu, _, ok := m.menuWindow(); ok {
		view = m.viewMenuModal(view, menu)
	}
	if form, _, ok := m.formWindow(); ok {
		view = m.viewFormModal(view, form)
	}
	if action, _, ok := m.actionWindow(); ok {
		view = m.viewActionModal(view, action)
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
			boxes[i] = paneBox("", "", styleFaint.Render("empty"), rect, focused)
			continue
		}
		screen := m.screens[row[i]]
		title := screen.Title()
		hint := ""
		if hinter, ok := screen.(titleHinter); ok {
			hint = hinter.TitleHint()
		}
		body := renderFrame(screen.View(rect.W-4, rect.H-4), rect.W-4, rect.H-4)
		boxes[i] = paneBox(title, hint, body, rect, focused)
	}
	return joinPanes(kind, boxes)
}

// viewHeader renders the top line: app name, key hints, page state.
func (m Model) viewHeader() string {
	hint := styleFaint.Render("tab focus · [ ] pages · p layout · s settings · q quit")
	right := styleFaint.Render(fmt.Sprintf("page %d/%d · %s",
		m.page, PageCount(len(m.screens), m.panes()), m.settings.Layout))
	return ComposeSections(m.width, styleHeaderApp.Render("♖ minitower"), hint, right)
}

// viewModal draws the settings window over the rendered view.
func (m Model) viewModal(base string) string {
	box := m.modal.view(m.settings, m.saveErr)
	top := (m.height - lipgloss.Height(box)) / 2
	left := (m.width - lipgloss.Width(box)) / 2
	return Overlay(base, box, top, left)
}

// viewGuideModal draws the guide window over the rendered view.
func (m Model) viewGuideModal(base string, guide screens.GuideView) string {
	box := renderGuideModal(guide, m.width, m.height)
	top := (m.height - lipgloss.Height(box)) / 2
	left := (m.width - lipgloss.Width(box)) / 2
	return Overlay(base, box, max(top, 0), max(left, 0))
}

// viewMenuModal draws the action menu over the rendered view.
func (m Model) viewMenuModal(base string, menu screens.MenuView) string {
	box := renderMenuModal(menu, m.width)
	top := (m.height - lipgloss.Height(box)) / 2
	left := (m.width - lipgloss.Width(box)) / 2
	return Overlay(base, box, max(top, 0), max(left, 0))
}

// viewFormModal draws the form window over the rendered view.
func (m Model) viewFormModal(base string, form screens.FormView) string {
	box := renderFormModal(form, m.width)
	top := (m.height - lipgloss.Height(box)) / 2
	left := (m.width - lipgloss.Width(box)) / 2
	return Overlay(base, box, max(top, 0), max(left, 0))
}

// viewActionModal draws the command window over the rendered view.
func (m Model) viewActionModal(base string, action screens.ActionView) string {
	box := renderActionModal(action, m.actionScroll, m.width, m.height)
	top := (m.height - lipgloss.Height(box)) / 2
	left := (m.width - lipgloss.Width(box)) / 2
	return Overlay(base, box, max(top, 0), max(left, 0))
}

// viewLogsModal draws the logs window over the rendered view.
func (m Model) viewLogsModal(base string, logs screens.LogsView) string {
	box := renderLogsModal(logs, m.logsScroll, m.width, m.height)
	top := (m.height - lipgloss.Height(box)) / 2
	left := (m.width - lipgloss.Width(box)) / 2
	return Overlay(base, box, max(top, 0), max(left, 0))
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
