package tui

import (
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestTruncateCells(t *testing.T) {
	cases := []struct {
		in    string
		width int
		want  string
	}{
		{"hello", 10, "hello"},
		{"hello", 5, "hello"},
		{"hello", 3, "hel"},
		{"", 3, ""},
	}
	for _, c := range cases {
		if got := truncateCells(c.in, c.width); got != c.want {
			t.Errorf("truncateCells(%q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}
	}
}

func TestTruncateCellsKeepsStyles(t *testing.T) {
	styled := "\x1b[31mhello\x1b[0m world"
	got := truncateCells(styled, 5)
	if ansi.StringWidth(got) != 5 {
		t.Errorf("width = %d, want 5", ansi.StringWidth(got))
	}
	if got != "\x1b[31mhello\x1b[0m" {
		t.Errorf("styled truncate = %q", got)
	}
}

func TestPadRight(t *testing.T) {
	cases := []struct {
		in    string
		width int
		want  string
	}{
		{"ab", 4, "ab  "},
		{"abcd", 2, "abcd"},
		{"", 2, "  "},
	}
	for _, c := range cases {
		if got := padRight(c.in, c.width); got != c.want {
			t.Errorf("padRight(%q, %d) = %q, want %q", c.in, c.width, got, c.want)
		}
	}
}
