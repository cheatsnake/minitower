package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/cheatsnake/minitower/internal/config"
	"github.com/cheatsnake/minitower/internal/sys"
)

// barTime is one fixed clock time for the bar tests.
var barTime = time.Date(2026, 11, 22, 14, 3, 22, 0, time.UTC)

// allBarSections places every known item in the bar.
func allBarSections() config.BarSections {
	return config.BarSections{
		Left:   []config.BarItem{config.ItemCPU, config.ItemRAM, config.ItemDisk, config.ItemUptime, config.ItemLoad},
		Center: []config.BarItem{config.ItemClock},
		Right:  []config.BarItem{config.ItemUsers, config.ItemTraffic, config.ItemProcs},
	}
}

func TestComposeSectionsExactWidth(t *testing.T) {
	cases := []struct {
		width        int
		left, center string
		right        string
	}{
		{20, "L", "C", "R"},
		{20, "", "", ""},
		{21, "LL", "C", "RRRRR"},
		{10, "long left text", "", "r"},
		{10, "", "0123456789", ""},
		{0, "a", "b", "c"},
		{-3, "a", "b", "c"},
	}
	for _, c := range cases {
		got := ComposeSections(c.width, c.left, c.center, c.right)
		if c.width <= 0 {
			if got != "" {
				t.Errorf("width %d: got %q, want empty", c.width, got)
			}
			continue
		}
		if w := ansi.StringWidth(got); w != c.width {
			t.Errorf("width %d: composed width %d (%q)", c.width, w, got)
		}
	}
}

func TestComposeSectionsPositions(t *testing.T) {
	got := ComposeSections(21, "LL", "C", "RRRRR")
	if !strings.HasPrefix(got, "LL") {
		t.Errorf("left not at the start: %q", got)
	}
	if got[9] != ' ' || got[10] != 'C' {
		t.Errorf("center not in the middle: %q", got)
	}
	if !strings.HasSuffix(got, "RRRRR") {
		t.Errorf("right not at the end: %q", got)
	}
}

func TestComposeSectionsCutsCenterFirst(t *testing.T) {
	got := ComposeSections(8, "L", "0123456789", "R")
	if want := "01234567"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRenderBarFitsWidth(t *testing.T) {
	bar := config.Default().Bar
	for _, width := range []int{80, 120, 40} {
		got := RenderBar(bar, sys.NoMetrics, barTime, width)
		if w := ansi.StringWidth(got); w != width {
			t.Errorf("width %d: rendered width %d (%q)", width, w, got)
		}
	}
	// Without values the bar keeps the placeholder texts.
	if got := RenderBar(bar, sys.NoMetrics, barTime, 80); !strings.Contains(got, "CPU --%") {
		t.Errorf("bar does not show the placeholder: %q", got)
	}
}

func TestRenderBarEmptySections(t *testing.T) {
	got := RenderBar(config.BarSections{}, sys.NoMetrics, time.Time{}, 30)
	if w := ansi.StringWidth(got); w != 30 {
		t.Errorf("empty bar width = %d, want 30", w)
	}
}

func TestRenderBarFormats(t *testing.T) {
	metrics := sys.Metrics{
		CPU:     12.4,
		RAM:     41,
		Disk:    71,
		Uptime:  3*24*time.Hour + 4*time.Hour,
		Load1:   0.52,
		Users:   3,
		NetDown: 1.2 * 1024 * 1024,
		NetUp:   84 * 1024,
		Procs:   187,
	}
	got := RenderBar(allBarSections(), metrics, barTime, 200)
	for _, want := range []string{
		"CPU 12%", "RAM 41%", "Disk 71%", "Up 3d 4h",
		"14:03:22", "Load 0.52", "Users 3", "Net ↓1.2M ↑84K", "Procs 187",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the bar lost %q: %q", want, got)
		}
	}
}

func TestRenderBarUnknownShowsPlaceholders(t *testing.T) {
	bar := config.BarSections{
		Left:  []config.BarItem{config.ItemUptime, config.ItemClock},
		Right: []config.BarItem{config.ItemLoad, config.ItemUsers, config.ItemTraffic, config.ItemProcs},
	}
	got := RenderBar(bar, sys.NoMetrics, time.Time{}, 120)
	for _, want := range []string{
		"Up --", "--:--:--", "Load --", "Users --", "Net ↓-- ↑--", "Procs --",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the bar lost %q: %q", want, got)
		}
	}
}

func TestFormatUptime(t *testing.T) {
	cases := []struct {
		d    time.Duration
		want string
	}{
		{45 * time.Second, "Up 45s"},
		{34 * time.Minute, "Up 34m"},
		{5*time.Hour + 12*time.Minute, "Up 5h 12m"},
		{3*24*time.Hour + 4*time.Hour, "Up 3d 4h"},
	}
	for _, c := range cases {
		if got := formatUptime(c.d); got != c.want {
			t.Errorf("formatUptime(%v) = %q, want %q", c.d, got, c.want)
		}
	}
}
