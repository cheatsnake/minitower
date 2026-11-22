package view

import "testing"

func TestLineConstructors(t *testing.T) {
	cases := []struct {
		got  Line
		text string
		want Style
	}{
		{Text("a"), "a", StyleText},
		{Title("b"), "b", StyleTitle},
		{Faint("c"), "c", StyleFaint},
		{Accent("d"), "d", StyleAccent},
		{Critical("e"), "e", StyleCritical},
		{Warning("f"), "f", StyleWarning},
		{OK("g"), "g", StyleOK},
	}
	for _, c := range cases {
		if len(c.got) != 1 || c.got[0].Text != c.text || c.got[0].Style != c.want {
			t.Errorf("line = %v, want one span %q in style %v", c.got, c.text, c.want)
		}
	}
}

func TestRowAndNew(t *testing.T) {
	row := Row(Span{Text: "x", Style: StyleText}, Span{Text: "y", Style: StyleFaint})
	if len(row) != 2 || row[0].Text != "x" || row[1].Style != StyleFaint {
		t.Errorf("Row = %v", row)
	}
	frame := New(Text("one"), OK("two"))
	if len(frame.Lines) != 2 || frame.Lines[1][0].Style != StyleOK {
		t.Errorf("New = %+v", frame)
	}
}
