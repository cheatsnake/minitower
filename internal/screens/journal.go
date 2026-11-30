package screens

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// journalRefreshEvery is how often the journal screen reloads on its
// own. Important messages move slowly: a minute keeps the screen
// fresh, and r reloads at once.
const journalRefreshEvery = time.Minute

// journalColumns describes the message table. The message has no cap:
// it shrinks first and wraps, so the table fits its pane.
var journalColumns = []tableColumn{
	{title: "WHEN", cap: 14},
	{title: "UNIT", cap: 20},
	{title: "MESSAGE"},
}

// journalMode tells whether the screen shows the table or one message.
type journalMode uint8

const (
	journalTable journalMode = iota
	journalDetail
)

// Journal shows the important journal messages of the last day: the
// errors. Enter opens one message with the last lines of its unit.
type Journal struct {
	run sys.Runner

	read   sys.JournalRead
	cursor int
	offset int

	mode         journalMode
	detail       sys.JournalEntry // the message of the detail page
	detailScroll int

	context        []sys.JournalEntry // the lines around the detail message
	contextErr     error
	contextLoading bool

	focused   bool
	loaded    bool
	refreshed time.Time
}

// NewJournal returns a journal screen that reads with run.
func NewJournal(run sys.Runner) *Journal { return &Journal{run: run} }

// Title implements Screen.
func (j *Journal) Title() string { return "Journal" }

// journalLoaded carries the result of one journal read.
type journalLoaded struct {
	read sys.JournalRead
}

// journalContextLoaded carries the last lines of the unit of an open
// detail page.
type journalContextLoaded struct {
	unit    string
	entries []sys.JournalEntry
	err     error
}

// loadJournal returns a command that reads both priority lists.
func loadJournal(run sys.Runner) Cmd {
	return func() Msg {
		return journalLoaded{read: sys.ReadJournal(context.Background(), run)}
	}
}

// loadJournalContext returns a command that reads the last lines of
// one unit.
func loadJournalContext(run sys.Runner, unit string) Cmd {
	return func() Msg {
		entries, err := sys.ReadJournalContext(context.Background(), run, unit)
		return journalContextLoaded{unit: unit, entries: entries, err: err}
	}
}

// Init implements Screen.
func (j *Journal) Init() Cmd { return loadJournal(j.run) }

// Update implements Screen.
func (j *Journal) Update(msg Msg) (Screen, Cmd) {
	switch msg := msg.(type) {
	case journalLoaded:
		j.applyLoaded(msg.read)
		return j, nil
	case journalContextLoaded:
		// A late context of a closed page must not land on the new one.
		if j.mode != journalDetail || j.detail.Unit != msg.unit {
			return j, nil
		}
		j.context = msg.entries
		j.contextErr = msg.err
		j.contextLoading = false
		return j, nil
	case Tick:
		if j.due(msg.At) {
			return j, loadJournal(j.run)
		}
		return j, nil
	case Focus:
		j.focused = msg.On
		return j, nil
	case Input:
		return j.updateInput(msg)
	}
	return j, nil
}

// applyLoaded stores one read. The cursor stays on a row of the new
// list.
func (j *Journal) applyLoaded(read sys.JournalRead) {
	j.read = read
	j.loaded = true
	j.refreshed = time.Now()
	j.cursor = min(j.cursor, max(len(read.Entries)-1, 0))
}

// updateInput handles a key. The detail page owns the keys while it
// shows; otherwise the table takes them.
func (j *Journal) updateInput(in Input) (Screen, Cmd) {
	if j.mode == journalDetail {
		return j.updateDetail(in)
	}
	return j.updateTable(in)
}

// updateTable moves the cursor, opens one message, or starts a
// refresh.
func (j *Journal) updateTable(in Input) (Screen, Cmd) {
	switch in.Kind {
	case InputUp:
		if j.cursor > 0 {
			j.cursor--
		}
	case InputDown:
		if j.cursor < len(j.read.Entries)-1 {
			j.cursor++
		}
	case InputSelect:
		return j.openDetail()
	case InputRefresh:
		return j, loadJournal(j.run)
	}
	return j, nil
}

// updateDetail scrolls the message, starts a refresh, or goes back to
// the table.
func (j *Journal) updateDetail(in Input) (Screen, Cmd) {
	switch in.Kind {
	case InputUp:
		j.detailScroll = max(j.detailScroll-1, 0)
	case InputDown:
		j.detailScroll++
	case InputLeft, InputBack:
		j.closeDetail()
	case InputRefresh:
		return j, loadJournal(j.run)
	}
	return j, nil
}

// openDetail opens the message under the cursor and reads the last
// lines of its unit.
func (j *Journal) openDetail() (Screen, Cmd) {
	if len(j.read.Entries) == 0 {
		return j, nil
	}
	entry := j.read.Entries[min(j.cursor, len(j.read.Entries)-1)]
	j.mode = journalDetail
	j.detail = entry
	j.detailScroll = 0
	j.context, j.contextErr = nil, nil
	j.contextLoading = true
	return j, loadJournalContext(j.run, entry.Unit)
}

// closeDetail drops the detail page and its context.
func (j *Journal) closeDetail() {
	j.mode = journalTable
	j.detail = sys.JournalEntry{}
	j.detailScroll = 0
	j.context, j.contextErr = nil, nil
	j.contextLoading = false
}

// due reports whether the screen should reload at the tick time.
func (j *Journal) due(at time.Time) bool {
	return j.refreshed.IsZero() || at.Sub(j.refreshed) >= journalRefreshEvery
}

// View implements Screen.
func (j *Journal) View(width, height int) view.Frame {
	if !j.loaded {
		return view.New(view.Faint("Loading the journal..."))
	}
	if j.read.Missing {
		return view.New(
			view.Critical("✗ journalctl is not installed."),
			view.Faint("This system keeps no systemd journal."),
		)
	}
	if j.read.Err != nil {
		return view.New(
			view.Critical("Cannot read the journal."),
			view.Faint(j.read.Err.Error()),
			view.Faint("Press r to try again."),
		)
	}
	if j.mode == journalDetail {
		return j.detailView(width, height)
	}
	return j.tableView(width, height)
}

// tableView renders the access notice, the summary, and the message
// table. The rows scroll to keep the cursor row visible.
func (j *Journal) tableView(width, height int) view.Frame {
	var head []view.Line
	if j.read.Access == sys.JournalAccessLimited {
		head = append(head,
			view.Warning("△ This account reads only its own journal."),
			view.Faint("  System errors stay hidden. Run as root, or add the user"),
			view.Faint("  to the systemd-journal group."),
		)
	}
	if len(j.read.Entries) == 0 {
		head = append(head, j.summaryLine())
		return view.New(head...)
	}

	layout := layoutTable(journalColumns, journalTableRows(j.read.Entries, time.Now()), width)
	bodyHeight := height - len(head) - 1 - layout.header
	if bodyHeight < 1 {
		// No room for rows: show only the pinned lines.
		head = append(head, j.summaryLine())
		head = append(head, layout.lines[:layout.header]...)
		return view.New(head...)
	}
	offset, first, last := scrollTable(layout, j.offset, j.cursor, bodyHeight)
	j.offset = offset

	lines := make([]view.Line, 0, height)
	lines = append(lines, head...)
	lines = append(lines, j.summaryLine())
	bodyTop := len(lines)
	lines = append(lines, layout.lines[:layout.header]...)
	lines = append(lines, layout.windowLines(first, last)...)
	if j.focused && j.cursor >= first && j.cursor < last {
		// A focused pane paints the cursor row as a full-width bar.
		base := bodyTop + layout.header + (layout.starts[j.cursor] - layout.starts[first])
		selectedLines(lines, base, base+layout.rowHeight(j.cursor)-1, width)
	}
	return view.New(lines...)
}

// detailView renders one message with the last lines of its unit. The
// window scrolls with the arrows, since one message can run long.
func (j *Journal) detailView(width, height int) view.Frame {
	entry := j.detail
	lines := []view.Line{
		view.Title("Message from " + entry.Unit),
		detailLine("When", entry.When.Format("2006-01-02 15:04:05")),
		detailLine("Unit", entry.Unit),
		view.Row(),
	}
	for text := range strings.SplitSeq(entry.Message, "\n") {
		for _, seg := range wrapCell(text, max(width, 1)) {
			lines = append(lines, view.Text(seg))
		}
	}

	lines = append(lines, view.Row(), view.Title("Last lines of "+entry.Unit))
	switch {
	case j.contextLoading:
		lines = append(lines, view.Faint("Loading the last lines..."))
	case j.contextErr != nil:
		lines = append(lines,
			view.Faint("Cannot read the last lines."),
			view.Faint(j.contextErr.Error()),
		)
	case len(j.context) == 0:
		lines = append(lines, view.Faint("No other lines."))
	default:
		for _, line := range j.context {
			text := line.When.Format("15:04:05") + "  " + line.Message
			for _, seg := range wrapCell(text, max(width, 1)) {
				lines = append(lines, view.Faint(seg))
			}
		}
	}
	lines = append(lines, view.Row(), view.Faint("↑↓ scroll · esc back"))

	if height > 0 {
		maxOffset := max(len(lines)-height, 0)
		offset := min(max(j.detailScroll, 0), maxOffset)
		j.detailScroll = offset
		lines = lines[offset:min(offset+height, len(lines))]
	}
	return view.New(lines...)
}

// summaryLine names the error count. An empty list is the healthy
// state, unless the journal is only readable in part.
func (j *Journal) summaryLine() view.Line {
	n := len(j.read.Entries)
	if n == 0 {
		if j.read.Access == sys.JournalAccessLimited {
			return view.Faint("No readable errors in the last " + sys.JournalWindow + ".")
		}
		return view.OK("✓ No errors in the last " + sys.JournalWindow + ".")
	}
	return view.Row(
		view.Span{Text: "✗ ", Style: view.StyleCritical},
		view.Span{
			Text:  journalCountText(n, "error message", "error messages") + " in the last " + sys.JournalWindow + ".",
			Style: view.StyleCritical,
		},
	)
}

// journalTableRows turns the messages into table rows. The first line
// of a multi-line message heads its row; the detail page shows the
// rest. The cursor row gets no mark: the focused pane paints it as a
// selection bar instead.
func journalTableRows(entries []sys.JournalEntry, now time.Time) []tableRow {
	rows := make([]tableRow, len(entries))
	for i, entry := range entries {
		message, _, _ := strings.Cut(entry.Message, "\n")
		rows[i] = tableRow{
			cells: []tableCell{
				{text: whenText(entry.When, now), style: view.StyleFaint},
				{text: entry.Unit, style: view.StyleText},
				{text: message, style: view.StyleText},
			},
		}
	}
	return rows
}

// journalCountText names a count with its noun: "1 error message",
// "2 error messages".
func journalCountText(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
