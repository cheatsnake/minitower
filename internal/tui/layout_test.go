package tui

import (
	"slices"
	"testing"

	"github.com/cheatsnake/minitower/internal/config"
)

func TestPanesRectsCount(t *testing.T) {
	cases := map[config.LayoutKind]int{
		config.LayoutSingle:        1,
		config.LayoutDual:          2,
		config.LayoutQuad:          4,
		config.LayoutKind("bogus"): 1,
	}
	for kind, want := range cases {
		if got := len(PanesRects(kind, 80, 24)); got != want {
			t.Errorf("PanesRects(%q) count = %d, want %d", kind, got, want)
		}
	}
}

func TestPanesRectsDual(t *testing.T) {
	rects := PanesRects(config.LayoutDual, 81, 24)
	want := []Rect{
		{X: 0, Y: 0, W: 40, H: 24},
		{X: 40, Y: 0, W: 41, H: 24},
	}
	if !slices.Equal(rects, want) {
		t.Errorf("dual rects = %v, want %v", rects, want)
	}
}

func TestPanesRectsQuad(t *testing.T) {
	rects := PanesRects(config.LayoutQuad, 81, 23)
	want := []Rect{
		{X: 0, Y: 0, W: 40, H: 11},
		{X: 40, Y: 0, W: 41, H: 11},
		{X: 0, Y: 11, W: 40, H: 12},
		{X: 40, Y: 11, W: 41, H: 12},
	}
	if !slices.Equal(rects, want) {
		t.Errorf("quad rects = %v, want %v", rects, want)
	}
}

func TestPanesRectsTilesExactly(t *testing.T) {
	sizes := [][2]int{{80, 24}, {81, 23}, {100, 30}, {83, 25}}
	for _, kind := range config.Layouts() {
		for _, size := range sizes {
			w, h := size[0], size[1]
			rects := PanesRects(kind, w, h)
			area := 0
			for _, r := range rects {
				if r.W <= 0 || r.H <= 0 {
					t.Fatalf("%q at %dx%d: empty rect %v", kind, w, h, r)
				}
				area += r.W * r.H
			}
			if area != w*h {
				t.Errorf("%q at %dx%d: covered area %d, want %d", kind, w, h, area, w*h)
			}
		}
	}
}
