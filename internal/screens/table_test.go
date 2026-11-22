package screens

import (
	"fmt"
	"strings"
	"testing"

	"github.com/cheatsnake/minitower/internal/pkg/textutil"
	"github.com/cheatsnake/minitower/internal/view"
)

// lineText joins the span texts of one line for test assertions.
func lineText(line view.Line) string {
	var b strings.Builder
	for _, span := range line {
		b.WriteString(span.Text)
	}
	return b.String()
}

func TestWrapCell(t *testing.T) {
	cases := []struct {
		text  string
		width int
		want  []string
	}{
		{"one two three", 8, []string{"one two", "three"}},
		{"one two", 11, []string{"one two"}},
		{"single", 6, []string{"single"}},
		{"verylongword", 4, []string{"very", "long", "word"}},
		{"", 4, []string{""}},
		{"ab", 0, []string{"a", "b"}}, // the guard treats 0 as 1
	}
	for _, c := range cases {
		got := wrapCell(c.text, c.width)
		if strings.Join(got, "|") != strings.Join(c.want, "|") {
			t.Errorf("wrapCell(%q, %d) = %q, want %q", c.text, c.width, got, c.want)
		}
	}
}

func TestMeasureColumns(t *testing.T) {
	cols := []tableColumn{{title: "NAME", cap: 6}, {title: "UID"}}
	rows := []tableRow{
		{cells: []tableCell{{text: "alice"}, {text: "0"}}},
		{cells: []tableCell{{text: "verylongusername"}, {text: "1000"}}},
	}
	widths := measureColumns(cols, rows)
	if widths[0] != 6 {
		t.Errorf("name width = %d, want the cap 6", widths[0])
	}
	if widths[1] != 4 {
		t.Errorf("uid width = %d, want the widest cell 4", widths[1])
	}

	// A row with extra cells cannot break the measure.
	rows = append(rows, tableRow{cells: []tableCell{{text: "x"}, {text: "y"}, {text: "z"}}})
	if widths = measureColumns(cols, rows); len(widths) != 2 {
		t.Errorf("widths = %v, want two columns", widths)
	}
}

func TestLayoutWidths(t *testing.T) {
	// A table that fits keeps its natural widths.
	got := layoutWidths([]int{4, 6, 8}, 18)
	if got[0] != 4 || got[1] != 6 || got[2] != 8 {
		t.Errorf("widths = %v, want the natural widths", got)
	}

	// The widest columns shrink first; a narrow column keeps its width.
	got = layoutWidths([]int{10, 6, 16, 18}, 30)
	total := 0
	for _, w := range got {
		total += w
		if w < tableMinWidth {
			t.Errorf("width %d below the floor: %v", w, got)
		}
	}
	if total > 30 {
		t.Errorf("total = %d, want at most the budget 30", total)
	}
	if got[1] != 6 {
		t.Errorf("the narrow column shrank: %v", got)
	}

	// Columns never shrink below the floor.
	got = layoutWidths([]int{4, 5}, 0)
	if got[0] != tableMinWidth || got[1] != tableMinWidth {
		t.Errorf("widths = %v, want the floor everywhere", got)
	}
}

func TestRenderTableSimple(t *testing.T) {
	cols := []tableColumn{{title: "NAME"}, {title: "UID"}}
	rows := []tableRow{
		{mark: view.Span{Text: "▸ ", Style: view.StyleAccent}, cells: []tableCell{
			{text: "root", style: view.StyleAccent},
			{text: "0", style: view.StyleFaint},
		}},
		{cells: []tableCell{{text: "daemon"}, {text: "1"}}},
	}
	lines := renderTable(cols, rows, 40)
	if len(lines) != 3 {
		t.Fatalf("lines = %d, want a title row and two rows", len(lines))
	}

	// The title row shows the column titles.
	if lines[0][1].Text != "NAME  " || lines[0][1].Style != view.StyleTitle {
		t.Errorf("name title = %+v", lines[0][1])
	}
	if lines[0][3].Text != "UID" || lines[0][3].Style != view.StyleTitle {
		t.Errorf("uid title = %+v", lines[0][3])
	}

	// Every line has the same span widths, and a gap keeps the columns
	// apart.
	for li, line := range lines {
		if len(line) != 4 {
			t.Fatalf("line %d has %d spans, want 4", li, len(line))
		}
		if textutil.RuneLen(line[1].Text) != 6 || textutil.RuneLen(line[3].Text) != 3 {
			t.Errorf("line %d is misaligned: %q", li, lineText(line))
		}
		if line[2].Text != "  " {
			t.Errorf("line %d has no gap: %q", li, lineText(line))
		}
	}

	// The cursor row keeps its mark and its styles.
	if lines[1][0].Text != "▸ " || lines[1][0].Style != view.StyleAccent {
		t.Errorf("cursor mark = %+v", lines[1][0])
	}
	if lines[1][1].Text != "root  " || lines[1][1].Style != view.StyleAccent {
		t.Errorf("cursor name = %+v", lines[1][1])
	}
	if lines[2][1].Text != "daemon" || lines[2][1].Style != view.StyleText {
		t.Errorf("plain name = %+v", lines[2][1])
	}
}

func TestRenderTableWrapsLongCells(t *testing.T) {
	cols := []tableColumn{{title: "NAME", cap: 6}, {title: "UID"}}
	rows := []tableRow{{cells: []tableCell{{text: "verylongusername"}, {text: "7"}}}}

	lines := renderTable(cols, rows, 40)
	if len(lines) != 4 { // title row + three wrapped lines
		t.Fatalf("lines = %d, want 4", len(lines))
	}
	wantSegs := []string{"verylo", "nguser", "name"}
	for i, want := range wantSegs {
		if lines[1+i][1].Text != textutil.Pad(want, 6) {
			t.Errorf("wrap segment %d = %q, want %q", i, lines[1+i][1].Text, want)
		}
	}

	// The uid stays on the first line; the mark and the uid stay blank
	// on the wrapped lines.
	if lines[1][3].Text != "7  " {
		t.Errorf("first line uid = %q", lines[1][3].Text)
	}
	for i := 1; i < len(wantSegs); i++ {
		if strings.TrimSpace(lines[1+i][0].Text) != "" || strings.TrimSpace(lines[1+i][3].Text) != "" {
			t.Errorf("continuation line %d has stray cells: %q", i, lineText(lines[1+i]))
		}
	}
}

func TestScrollTable(t *testing.T) {
	cols := []tableColumn{{title: "NAME"}}
	rows := make([]tableRow, 10)
	for i := range rows {
		rows[i] = tableRow{cells: []tableCell{{text: fmt.Sprintf("row%02d", i)}}}
	}
	l := layoutTable(cols, rows, 20)

	// The whole table fits: every row is visible.
	_, first, last := scrollTable(l, 0, 9, 20)
	if first != 0 || last != 10 {
		t.Errorf("window = [%d, %d), want all rows", first, last)
	}

	// A cursor above the window scrolls up: the cursor row is on top.
	offset, first, last := scrollTable(l, 6, 3, 4)
	if offset != 3 || first != 3 || last != 7 {
		t.Errorf("scroll up = offset %d, window [%d, %d)", offset, first, last)
	}

	// A cursor below the window scrolls the minimum: the cursor row
	// becomes the last visible row.
	offset, first, last = scrollTable(l, 0, 9, 4)
	if offset != 6 || first != 6 || last != 10 {
		t.Errorf("scroll down = offset %d, window [%d, %d)", offset, first, last)
	}

	// An offset past the end is clamped, then the cursor rules.
	offset, first, last = scrollTable(l, 99, 5, 4)
	if offset != 5 || first != 5 || last != 9 {
		t.Errorf("clamped scroll = offset %d, window [%d, %d)", offset, first, last)
	}
}

func TestScrollTableWrappedRows(t *testing.T) {
	cols := []tableColumn{{title: "NAME", cap: 4}}
	long := tableRow{cells: []tableCell{{text: "verylongname"}}} // wraps to 3 lines
	short := tableRow{cells: []tableCell{{text: "x"}}}
	l := layoutTable(cols, []tableRow{long, short}, 10)

	// The cursor is on the short row: the window starts there because
	// the wrapped row does not fit next to it.
	_, first, last := scrollTable(l, 0, 1, 3)
	if first != 1 || last != 2 {
		t.Errorf("window = [%d, %d), want the cursor row only", first, last)
	}

	// The cursor is on the wrapped row: it shows even though the row is
	// taller than the window.
	_, first, last = scrollTable(l, 1, 0, 2)
	if first != 0 || last != 1 {
		t.Errorf("window = [%d, %d), want the tall cursor row", first, last)
	}
}

func TestRenderTableShrinksToWidth(t *testing.T) {
	cols := []tableColumn{{title: "NAME"}, {title: "REAL NAME", cap: 24}}
	rows := []tableRow{{cells: []tableCell{{text: "alice"}, {text: "Alice Smith Johnson"}}}}

	lines := renderTable(cols, rows, 20)

	// Every line fits the given width.
	for li, line := range lines {
		if got := textutil.RuneLen(lineText(line)); got > 20 {
			t.Errorf("line %d is %d cells wide, want at most 20", li, got)
		}
	}

	// The long value is wrapped, not cut.
	if len(lines) != 3 { // title row + two wrapped lines
		t.Fatalf("lines = %d, want 3", len(lines))
	}
	if !strings.Contains(lineText(lines[1]), "Alice Smith") {
		t.Errorf("first wrap line = %q", lineText(lines[1]))
	}
	if !strings.Contains(lineText(lines[2]), "Johnson") {
		t.Errorf("second wrap line = %q", lineText(lines[2]))
	}
}
