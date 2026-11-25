package screens

import (
	"strings"
	"testing"

	"github.com/cheatsnake/minitower/internal/pkg/textutil"
	"github.com/cheatsnake/minitower/internal/view"
)

func TestSelectedLine(t *testing.T) {
	line := view.Row(
		view.Span{Text: "✓ ", Style: view.StyleOK},
		view.Span{Text: "fresh", Style: view.StyleOK},
	)

	// The bar joins the spans, takes the selected style, and fills
	// the pane width.
	sel := selectedLine(line, 10)
	if len(sel) != 1 || sel[0].Style != view.StyleSelected {
		t.Fatalf("selectedLine = %+v, want one selected span", sel)
	}
	if textutil.RuneLen(sel[0].Text) != 10 {
		t.Errorf("bar = %d cells, want the full width 10", textutil.RuneLen(sel[0].Text))
	}
	if !strings.HasPrefix(sel[0].Text, "✓ fresh") {
		t.Errorf("bar lost the row text: %q", sel[0].Text)
	}

	// A line wider than the pane keeps its cells; the renderer cuts.
	if sel := selectedLine(line, 2); textutil.RuneLen(sel[0].Text) != 7 {
		t.Errorf("narrow bar = %d cells, want the uncut text", textutil.RuneLen(sel[0].Text))
	}
}

func TestSelectedLines(t *testing.T) {
	lines := []view.Line{view.Text("a"), view.Text("b"), view.Text("c")}
	selectedLines(lines, 1, 2, 4)
	if lines[0][0].Style != view.StyleText {
		t.Errorf("line 0 = %+v, want its own style", lines[0][0])
	}
	for _, i := range []int{1, 2} {
		if len(lines[i]) != 1 || lines[i][0].Style != view.StyleSelected {
			t.Errorf("line %d = %+v, want a bar", i, lines[i])
		}
	}

	// A range past the end is quiet, never a panic.
	selectedLines(lines, 5, 9, 4)
	selectedLines(lines, -1, 2, 4)
	if lines[0][0].Style != view.StyleText {
		t.Errorf("line 0 = %+v, want its own style", lines[0][0])
	}
}
