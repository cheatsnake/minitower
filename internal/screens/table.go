package screens

import (
	"strings"
	"time"

	"github.com/cheatsnake/minitower/internal/pkg/textutil"
	"github.com/cheatsnake/minitower/internal/view"
)

// Table layout rules.
const (
	// tableGap is the blank cells between two columns.
	tableGap = 2

	// tableMinWidth is the smallest column width. Below it, cells wrap
	// instead of shrinking further.
	tableMinWidth = 4
)

// tableColumn describes one data column of a table: its title and its
// max width. A cap of 0 means no cap.
type tableColumn struct {
	title string
	cap   int
}

// tableCell is one cell of a table row.
type tableCell struct {
	text  string
	style view.Style
}

// tableRow is one row of a table: a leading mark span (the cursor mark
// or a blank) and one cell per column.
type tableRow struct {
	mark  view.Span
	cells []tableCell
}

// renderTable lays out the whole table: the title row, then every body
// row. Column widths follow the content, a gap keeps the columns apart,
// and cells that do not fit their column wrap onto extra lines. When
// the table is wider than width, the widest columns shrink first.
func renderTable(cols []tableColumn, rows []tableRow, width int) []view.Line {
	return layoutTable(cols, rows, width).lines
}

// tableLayout is a rendered table plus the row boundaries that
// scrolling needs.
type tableLayout struct {
	lines  []view.Line // title lines, then the body row lines
	header int         // number of title lines
	starts []int       // index in lines where each body row starts
}

// layoutTable renders the whole table and remembers where each row
// starts, so a window of rows can be picked later.
func layoutTable(cols []tableColumn, rows []tableRow, width int) tableLayout {
	if len(cols) == 0 {
		return tableLayout{}
	}

	markWidth := 1
	for _, row := range rows {
		if l := textutil.RuneLen(row.mark.Text); l > markWidth {
			markWidth = l
		}
	}
	widths := layoutWidths(measureColumns(cols, rows), width-markWidth-tableGap*(len(cols)-1))

	header := tableRow{cells: make([]tableCell, len(cols))}
	for i, col := range cols {
		header.cells[i] = tableCell{text: col.title, style: view.StyleTitle}
	}

	var l tableLayout
	l.lines = renderTableRow(header, widths, markWidth)
	l.header = len(l.lines)
	l.starts = make([]int, len(rows))
	for i, row := range rows {
		l.starts[i] = len(l.lines)
		l.lines = append(l.lines, renderTableRow(row, widths, markWidth)...)
	}
	return l
}

// rowHeight returns the line count of one body row.
func (l tableLayout) rowHeight(i int) int {
	end := len(l.lines)
	if i+1 < len(l.starts) {
		end = l.starts[i+1]
	}
	return end - l.starts[i]
}

// rowsHeight returns the total line count of the rows from first to
// last, including both ends.
func (l tableLayout) rowsHeight(first, last int) int {
	total := 0
	for i := first; i <= last; i++ {
		total += l.rowHeight(i)
	}
	return total
}

// scrollTable picks the window of body rows that keeps the cursor row
// visible. offset is the first visible row; it moves only when the
// cursor leaves the window. It returns the adjusted offset and the
// visible row range [first, last).
func scrollTable(l tableLayout, offset, cursor, height int) (int, int, int) {
	if len(l.starts) == 0 {
		return offset, 0, 0
	}
	offset = min(cursor,
		// scrolling up: the cursor row becomes the top row
		min(max(offset, 0), len(l.starts)-1))
	// Scrolling down: advance the window until the cursor row fits.
	for offset < cursor && l.rowsHeight(offset, cursor) > height {
		offset++
	}

	first := offset
	last := first
	used := 0
	for last < len(l.starts) {
		if used+l.rowHeight(last) > height && last > first {
			break // the window is full
		}
		used += l.rowHeight(last)
		last++
	}
	return offset, first, last
}

// windowLines returns the table lines of the row range [first, last).
func (l tableLayout) windowLines(first, last int) []view.Line {
	if first < 0 || first >= last || last > len(l.starts) {
		return nil
	}
	end := len(l.lines)
	if last < len(l.starts) {
		end = l.starts[last]
	}
	return l.lines[l.starts[first]:end]
}

// measureColumns returns the natural width of every column: the width
// of its title or its widest cell, cut at the column cap.
func measureColumns(cols []tableColumn, rows []tableRow) []int {
	widths := make([]int, len(cols))
	for i, col := range cols {
		widths[i] = textutil.RuneLen(col.title)
		if col.cap > 0 {
			widths[i] = min(widths[i], col.cap)
		}
	}
	for _, row := range rows {
		for i, cell := range row.cells {
			if i >= len(widths) {
				break // a row with extra cells cannot widen the columns
			}
			if l := textutil.RuneLen(cell.text); l > widths[i] {
				widths[i] = l
				if cols[i].cap > 0 {
					widths[i] = min(widths[i], cols[i].cap)
				}
			}
		}
	}
	return widths
}

// layoutWidths shrinks the natural widths until the table fits into
// budget cells. The widest columns shrink first, and every column keeps
// at least tableMinWidth cells.
func layoutWidths(natural []int, budget int) []int {
	widths := append([]int(nil), natural...)
	total := 0
	for _, w := range widths {
		total += w
	}
	for total > budget {
		widest := -1
		for i, w := range widths {
			if w > tableMinWidth && (widest < 0 || w > widths[widest]) {
				widest = i
			}
		}
		if widest < 0 {
			break // nothing can shrink; the renderer cuts the line
		}
		widths[widest]--
		total--
	}
	return widths
}

// renderTableRow lays out one row. Cells that do not fit their column
// wrap, so one row can span several lines; the other cells stay blank
// on the extra lines.
func renderTableRow(row tableRow, widths []int, markWidth int) []view.Line {
	segs := make([][]string, len(widths))
	styles := make([]view.Style, len(widths))
	height := 1
	for i, w := range widths {
		cell := tableCell{}
		if i < len(row.cells) {
			cell = row.cells[i]
		}
		segs[i] = wrapCell(cell.text, w)
		styles[i] = cell.style
		height = max(height, len(segs[i]))
	}

	gap := strings.Repeat(" ", tableGap)
	lines := make([]view.Line, height)
	for li := range lines {
		markText := ""
		if li == 0 {
			markText = row.mark.Text
		}
		line := view.Row(view.Span{Text: textutil.Pad(markText, markWidth), Style: row.mark.Style})
		for i, w := range widths {
			if i > 0 {
				line = append(line, view.Span{Text: gap, Style: view.StyleText})
			}
			text := ""
			if li < len(segs[i]) {
				text = segs[i][li]
			}
			line = append(line, view.Span{Text: textutil.Pad(text, w), Style: styles[i]})
		}
		lines[li] = line
	}
	return lines
}

// whenText renders a table time: short in the current year, date-only
// for older times.
func whenText(when, now time.Time) string {
	if when.Year() == now.Year() {
		return when.Format("Jan 02 15:04")
	}
	return when.Format("2006-01-02")
}

// wrapCell splits text into segments of at most width cells. It breaks
// on spaces; a word wider than the column is hard-split.
func wrapCell(text string, width int) []string {
	if width < 1 {
		width = 1
	}
	var segs []string
	var line []rune
	for field := range strings.FieldsSeq(text) {
		word := []rune(field)
		for len(word) > width {
			segs = append(segs, string(word[:width]))
			word = word[width:]
		}
		if len(line) == 0 {
			line = append(line, word...)
			continue
		}
		if len(line)+1+len(word) <= width {
			line = append(line, ' ')
			line = append(line, word...)
			continue
		}
		segs = append(segs, string(line))
		line = append([]rune(nil), word...)
	}
	if len(line) > 0 {
		segs = append(segs, string(line))
	}
	if len(segs) == 0 {
		return []string{""}
	}
	return segs
}
