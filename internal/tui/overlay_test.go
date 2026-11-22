package tui

import "testing"

func TestOverlayReplacesCells(t *testing.T) {
	base := "aaaa\nbbbb\ncccc"
	got := Overlay(base, "XY", 1, 1)
	want := "aaaa\nbXYb\ncccc"
	if got != want {
		t.Errorf("Overlay = %q, want %q", got, want)
	}
}

func TestOverlayMultiLineBox(t *testing.T) {
	base := "11111\n22222\n33333"
	got := Overlay(base, "x\ny", 1, 1)
	want := "11111\n2x222\n3y333"
	if got != want {
		t.Errorf("Overlay = %q, want %q", got, want)
	}
}

func TestOverlayPadsShortLines(t *testing.T) {
	base := "a\nbbbb"
	got := Overlay(base, "X", 0, 3)
	want := "a  X\nbbbb"
	if got != want {
		t.Errorf("Overlay = %q, want %q", got, want)
	}
}

func TestOverlayRejectsBadPosition(t *testing.T) {
	base := "a\nb"
	if got := Overlay(base, "x", -1, 0); got != base {
		t.Errorf("negative top changed the base: %q", got)
	}
	if got := Overlay(base, "x", 0, -1); got != base {
		t.Errorf("negative left changed the base: %q", got)
	}
	if got := Overlay(base, "x", 5, 0); got != base {
		t.Errorf("top beyond the base changed it: %q", got)
	}
}

func TestSkipCells(t *testing.T) {
	if got := skipCells("hello", 2); got != "llo" {
		t.Errorf("skipCells(hello, 2) = %q, want llo", got)
	}
	if got := skipCells("hello", 0); got != "hello" {
		t.Errorf("skipCells(hello, 0) = %q, want hello", got)
	}
	if got := skipCells("hello", 9); got != "" {
		t.Errorf("skipCells(hello, 9) = %q, want empty", got)
	}
	styled := "\x1b[31mab\x1b[0mcd"
	// The escape codes before the cut pass through: they are zero width.
	if got := skipCells(styled, 2); got != "\x1b[31m\x1b[0mcd" {
		t.Errorf("skipCells(styled, 2) = %q, want the passed codes and cd", got)
	}
}
