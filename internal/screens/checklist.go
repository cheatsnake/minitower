package screens

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/cheatsnake/minitower/internal/checks"
	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// checklistRefreshEvery is how often the checklist runs its checks
// again. The state moves only after a fix or a system change: a
// minute keeps the list fresh, and r reloads at once.
const checklistRefreshEvery = time.Minute

// GuideView describes the guide window of a screen: one issue, why it
// matters, and the steps that fix it. The interface draws it as a
// window over the panes and gives it the keys: the arrows and j/k
// walk the steps, enter runs the marked one, esc closes the window.
type GuideView struct {
	Title    string     // the issue, e.g. "Turn the firewall on"
	Severity view.Style // critical or warning; ok when solved
	Solved   bool       // the issue is not present
	State    string     // one line about the current system state
	Why      string     // why the issue matters, simple English
	Steps    []GuideStep
	Cursor   int // the marked step
}

// GuideStep is one step of a guide window.
type GuideStep struct {
	Description string // what the step does
	Command     string // the command line; empty for a manual step
	NeedsRoot   bool   // the command needs root rights
}

// checklistItem is one row of the checklist: an issue, what the check
// found on this system, or why the check could not run.
type checklistItem struct {
	def     checks.Def
	finding checks.Finding
	err     error
}

// solved reports whether the check passed.
func (i checklistItem) solved() bool { return i.err == nil && i.finding.Solved }

// Checklist shows the security issues of this system as one list of
// actions. Critical issues stand first, warnings next, solved actions
// last and dim. Enter opens the guide window of one action: why it
// matters, and the steps that fix it.
type Checklist struct {
	run  sys.Runner
	act  sys.Streamer
	defs []checks.Def

	items  []checklistItem
	cursor int
	offset int // the first visible row; only View adjusts it

	guide       string // the ID of the issue whose guide window is open; "" when closed
	guideCursor int    // the marked step of the guide window

	focused bool

	action  actionRun
	noteErr error // why the last fix command failed

	loaded    bool
	refreshed time.Time
}

// NewChecklist returns a checklist screen that runs the checks of
// defs with run and the fix steps with act. A nil act reuses run when
// it can stream.
func NewChecklist(run sys.Runner, act sys.Streamer, defs []checks.Def) *Checklist {
	if act == nil {
		act, _ = run.(sys.Streamer)
	}
	return &Checklist{run: run, act: act, defs: defs}
}

// Title implements Screen.
func (c *Checklist) Title() string { return "Security checklist" }

// Busy reports whether a fix command is running. The interface asks
// before it closes the app: a fix must not be cut in half.
func (c *Checklist) Busy() bool { return c.action.busy() }

// ActionView reports the command window of the screen: a pending fix,
// a running command, or its result, until the user closes the window.
func (c *Checklist) ActionView() (ActionView, bool) { return c.action.view() }

// GuideView reports the guide window of the screen, until the user
// closes it.
func (c *Checklist) GuideView() (GuideView, bool) {
	item, ok := c.guideItem()
	if !ok {
		return GuideView{}, false
	}
	severity, mark := view.StyleWarning, "△ "
	state := item.finding.Details
	switch {
	case item.err != nil:
		state = "cannot read the state: " + item.err.Error()
	case item.solved():
		severity, mark = view.StyleOK, "✓ "
	case item.def.Severity == checks.Critical:
		severity, mark = view.StyleCritical, "✗ "
	}
	steps := make([]GuideStep, len(item.def.Steps))
	for i, step := range item.def.Steps {
		steps[i] = GuideStep{
			Description: step.Description,
			Command:     strings.Join(step.Command, " "),
			NeedsRoot:   step.NeedsRoot,
		}
	}
	return GuideView{
		Title:    item.def.Title,
		Severity: severity,
		Solved:   item.solved(),
		State:    mark + state,
		Why:      item.def.Why,
		Steps:    steps,
		Cursor:   min(c.guideCursor, max(len(steps)-1, 0)),
	}, true
}

// checklistLoaded carries the findings of one checklist run.
type checklistLoaded struct {
	items []checklistItem
}

// load returns a command that runs every check and sorts the rows.
func (c *Checklist) load() Cmd {
	return func() Msg {
		ctx := context.Background()
		items := make([]checklistItem, 0, len(c.defs))
		for _, def := range c.defs {
			finding, err := def.Detect(ctx, c.run)
			items = append(items, checklistItem{def: def, finding: finding, err: err})
		}
		sortChecklist(items)
		return checklistLoaded{items: items}
	}
}

// sortChecklist orders the rows: open critical issues first, open
// warnings next, unread checks after them, solved rows last.
func sortChecklist(items []checklistItem) {
	slices.SortStableFunc(items, func(a, b checklistItem) int {
		return cmp.Compare(checklistRank(a), checklistRank(b))
	})
}

// checklistRank is the sort key of one row.
func checklistRank(item checklistItem) int {
	switch {
	case item.solved():
		return 3
	case item.err != nil:
		return 2
	case item.def.Severity == checks.Critical:
		return 0
	}
	return 1
}

// Init implements Screen.
func (c *Checklist) Init() Cmd { return c.load() }

// Update implements Screen.
func (c *Checklist) Update(msg Msg) (Screen, Cmd) {
	switch msg := msg.(type) {
	case checklistLoaded:
		c.applyLoaded(msg.items)
		return c, nil
	case actionEventMsg:
		if !c.action.event(msg.event) {
			// The command prints on: wait for its next event.
			return c, waitActionEvent(c.action.events)
		}
		c.finishAction()
		// The fix may have solved the issue: run the checks again
		// while the window shows the result.
		return c, c.load()
	case Tick:
		if c.action.busy() {
			// The command owns the screen; the checks run when it
			// ends.
			return c, nil
		}
		if c.due(msg.At) {
			c.noteErr = nil
			return c, c.load()
		}
		return c, nil
	case Focus:
		c.focused = msg.On
		return c, nil
	case Input:
		return c.updateInput(msg)
	}
	return c, nil
}

// applyLoaded stores one run. The cursor stays on the same issue: a
// fix that solves an issue moves its row down, not the cursor.
func (c *Checklist) applyLoaded(items []checklistItem) {
	keep := ""
	if c.loaded && c.cursor < len(c.items) {
		keep = c.items[c.cursor].def.ID
	}
	c.items = items
	c.loaded = true
	c.refreshed = time.Now()
	if keep != "" {
		if i := checklistIndexOf(items, keep); i >= 0 {
			c.cursor = i
		}
	}
	c.cursor = min(c.cursor, max(len(items)-1, 0))
}

// checklistIndexOf returns the row of the issue with the given ID, or
// -1 when the issue is not in the list.
func checklistIndexOf(items []checklistItem, id string) int {
	for i, item := range items {
		if item.def.ID == id {
			return i
		}
	}
	return -1
}

// guideItem returns the issue whose guide window is open.
func (c *Checklist) guideItem() (checklistItem, bool) {
	if c.guide == "" {
		return checklistItem{}, false
	}
	for _, item := range c.items {
		if item.def.ID == c.guide {
			return item, true
		}
	}
	return checklistItem{}, false
}

// updateInput handles a key. The command window owns enter and esc; a
// running command ignores every key. The guide window owns the keys
// while it shows; otherwise the list takes them.
func (c *Checklist) updateInput(in Input) (Screen, Cmd) {
	if c.action.open() {
		switch c.action.state {
		case ActionPending:
			if in.Kind == InputSelect {
				return c, c.action.start(c.act)
			}
			c.action.close() // any other key answers no
			if in.Kind == InputBack {
				return c, nil
			}
		case ActionRunning:
			return c, nil // one command at a time
		default:
			// Done or failed: the window shows the output until the
			// user closes it.
			if in.Kind == InputSelect || in.Kind == InputBack {
				c.action.close()
			}
			return c, nil
		}
	}
	if c.guide != "" {
		return c.updateGuide(in)
	}
	return c.updateList(in)
}

// updateList moves the cursor, opens the guide window of one issue,
// or starts a refresh.
func (c *Checklist) updateList(in Input) (Screen, Cmd) {
	switch in.Kind {
	case InputUp:
		if c.cursor > 0 {
			c.cursor--
		}
	case InputDown:
		if c.cursor < len(c.items)-1 {
			c.cursor++
		}
	case InputSelect:
		if item, ok := c.focusedItem(); ok {
			c.guide = item.def.ID
			c.guideCursor = 0
		}
	case InputRefresh:
		c.noteErr = nil
		return c, c.load()
	}
	return c, nil
}

// updateGuide walks the fix steps of the open guide window, runs the
// marked one, or closes the window.
func (c *Checklist) updateGuide(in Input) (Screen, Cmd) {
	item, ok := c.guideItem()
	if !ok {
		c.guide = ""
		return c, nil
	}
	switch in.Kind {
	case InputUp:
		if c.guideCursor > 0 {
			c.guideCursor--
		}
	case InputDown:
		if c.guideCursor < len(item.def.Steps)-1 {
			c.guideCursor++
		}
	case InputBack:
		c.guide = ""
	case InputSelect:
		if c.guideCursor >= len(item.def.Steps) {
			return c, nil
		}
		step := item.def.Steps[c.guideCursor]
		if len(step.Command) == 0 {
			return c, nil // a manual step: nothing runs
		}
		c.beginFix(step)
	}
	return c, nil
}

// focusedItem returns the row under the cursor.
func (c *Checklist) focusedItem() (checklistItem, bool) {
	if len(c.items) == 0 {
		return checklistItem{}, false
	}
	return c.items[min(c.cursor, len(c.items)-1)], true
}

// beginFix opens the command window for one fix step and waits for
// the user to run it.
func (c *Checklist) beginFix(step checks.Step) {
	c.action.begin(step.Description, step.Command)
	c.noteErr = nil
}

// finishAction turns the end of a fix command into the note of the
// screen. A good end needs no note: the fresh check state shows at
// once after the reload.
func (c *Checklist) finishAction() {
	if c.action.err != nil {
		c.noteErr = fmt.Errorf("the fix failed: %w", c.action.err)
	}
}

// due reports whether the checks should run again at the tick time.
func (c *Checklist) due(at time.Time) bool {
	return c.refreshed.IsZero() || at.Sub(c.refreshed) >= checklistRefreshEvery
}

// View implements Screen.
func (c *Checklist) View(width, height int) view.Frame {
	if !c.loaded {
		return view.New(view.Faint("Checking the system..."))
	}
	if len(c.items) == 0 {
		return view.New(view.Faint("This checklist knows no issues."))
	}
	if c.allUnread() {
		return view.New(
			view.Critical("Cannot read the system state."),
			view.Faint(c.items[0].err.Error()),
			view.Faint("Press r to try again."),
		)
	}
	return c.listView(width, height)
}

// allUnread reports whether every check failed to read the system.
func (c *Checklist) allUnread() bool {
	for _, item := range c.items {
		if item.err == nil {
			return false
		}
	}
	return true
}

// listView renders the summary line and the issue rows. The cursor
// row scrolls into view.
func (c *Checklist) listView(width, height int) view.Frame {
	head := []view.Line{c.summaryLine()}
	bottom := c.noteLines()
	bodyHeight := height - len(head) - len(bottom)
	if bodyHeight < 1 {
		// No room for rows: show only the pinned lines.
		return view.New(append(head, bottom...)...)
	}
	offset, first, last := scrollRows(len(c.items), c.offset, c.cursor, bodyHeight)
	c.offset = offset

	lines := make([]view.Line, 0, len(head)+bodyHeight+len(bottom))
	lines = append(lines, head...)
	for _, item := range c.items[first:last] {
		lines = append(lines, checklistItemLine(item))
	}
	if c.focused && c.cursor >= first && c.cursor < last {
		// A focused pane paints the cursor row as a full-width bar.
		selectedLines(lines, len(head)+(c.cursor-first), len(head)+(c.cursor-first), width)
	}
	lines = append(lines, bottom...)
	return view.New(lines...)
}

// checklistItemLine renders one row: the state mark and style, then
// the action title.
func checklistItemLine(item checklistItem) view.Line {
	mark, style := "✓ ", view.StyleFaint
	switch {
	case item.solved():
	case item.err != nil:
		mark, style = "? ", view.StyleWarning
	case item.def.Severity == checks.Critical:
		mark, style = "✗ ", view.StyleCritical
	default:
		mark, style = "△ ", view.StyleWarning
	}
	return view.Row(
		view.Span{Text: mark, Style: style},
		view.Span{Text: item.def.Title, Style: style},
	)
}

// summaryLine names the open issues. A list without open issues is
// the healthy state.
func (c *Checklist) summaryLine() view.Line {
	var critical, warning, unread int
	for _, item := range c.items {
		switch {
		case item.solved():
		case item.err != nil:
			unread++
		case item.def.Severity == checks.Critical:
			critical++
		default:
			warning++
		}
	}
	switch {
	case critical > 0:
		text := fmt.Sprintf("✗ %s open: %d critical, %d warning.",
			checklistCount(critical+warning, "issue"), critical, warning)
		if unread > 0 {
			text += fmt.Sprintf(" %d could not be read.", unread)
		}
		return view.Critical(text)
	case warning > 0:
		text := fmt.Sprintf("△ %s open.", checklistCount(warning, "warning"))
		if unread > 0 {
			text += fmt.Sprintf(" %d could not be read.", unread)
		}
		return view.Warning(text)
	case unread > 0:
		return view.Warning(fmt.Sprintf(
			"△ %d checks could not read the system.", unread))
	}
	return view.OK(fmt.Sprintf("✓ All %d checks pass.", len(c.items)))
}

// checklistCount names a count with its noun: "1 issue", "2 issues".
func checklistCount(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// noteLines renders the line of the running fix, or the reason the
// last one failed.
func (c *Checklist) noteLines() []view.Line {
	switch {
	case c.action.busy():
		return []view.Line{view.Faint("The fix command runs...")}
	case c.noteErr != nil:
		return []view.Line{view.Row(
			view.Span{Text: "✗ ", Style: view.StyleCritical},
			view.Span{Text: c.noteErr.Error(), Style: view.StyleCritical},
		)}
	}
	return nil
}

// scrollRows picks the row window that keeps the cursor row visible.
// offset is the first visible row; it moves only when the cursor
// leaves the window. It returns the adjusted offset and the visible
// row range [first, last).
func scrollRows(count, offset, cursor, height int) (int, int, int) {
	if count <= 0 || height <= 0 {
		return 0, 0, 0
	}
	offset = min(max(offset, 0), max(count-height, 0))
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+height {
		offset = cursor - height + 1
	}
	offset = min(max(offset, 0), max(count-height, 0))
	return offset, offset, min(offset+height, count)
}
