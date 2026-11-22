package tui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/cheatsnake/minitower/internal/config"
	"github.com/cheatsnake/minitower/internal/pkg/textutil"
	"github.com/cheatsnake/minitower/internal/sys"
)

// BarHeight is the number of terminal lines used by the status bar.
const BarHeight = 1

// RenderBar renders the one-line status bar of the given width. Values
// that are not known yet show the placeholder text of their item.
func RenderBar(bar config.BarSections, metrics sys.Metrics, now time.Time, width int) string {
	line := ComposeSections(width,
		renderBarItems(bar.Left, metrics, now),
		renderBarItems(bar.Center, metrics, now),
		renderBarItems(bar.Right, metrics, now),
	)
	return styleBar.Width(width).Render(line)
}

func renderBarItems(items []config.BarItem, metrics sys.Metrics, now time.Time) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, styleBarItem.Render(formatBarItem(item, metrics, now)))
	}
	return strings.Join(parts, "  ")
}

// formatBarItem renders the value of one bar item. An unknown value
// falls back to the placeholder text of the item.
func formatBarItem(item config.BarItem, m sys.Metrics, now time.Time) string {
	switch item {
	case config.ItemCPU:
		if m.CPU >= 0 {
			return fmt.Sprintf("CPU %d%%", int(math.Round(m.CPU)))
		}
	case config.ItemRAM:
		if m.RAM >= 0 {
			return fmt.Sprintf("RAM %d%%", m.RAM)
		}
	case config.ItemDisk:
		if m.Disk >= 0 {
			return fmt.Sprintf("Disk %d%%", m.Disk)
		}
	case config.ItemUptime:
		if m.Uptime >= 0 {
			return formatUptime(m.Uptime)
		}
	case config.ItemClock:
		if !now.IsZero() {
			return now.Format("15:04:05")
		}
	case config.ItemLoad:
		if m.Load1 >= 0 {
			return fmt.Sprintf("Load %.2f", m.Load1)
		}
	case config.ItemUsers:
		if m.Users >= 0 {
			return fmt.Sprintf("Users %d", m.Users)
		}
	case config.ItemTraffic:
		if m.NetDown >= 0 && m.NetUp >= 0 {
			return fmt.Sprintf("Net ↓%s ↑%s",
				textutil.HumanBytes(m.NetDown), textutil.HumanBytes(m.NetUp))
		}
	case config.ItemProcs:
		if m.Procs >= 0 {
			return fmt.Sprintf("Procs %d", m.Procs)
		}
	}
	return item.Placeholder()
}

// formatUptime renders the time since boot in short steps: Up 45s,
// Up 34m, Up 5h 12m, Up 3d 4h.
func formatUptime(d time.Duration) string {
	hours := int(d.Hours())
	switch {
	case d < time.Minute:
		return "Up " + strconv.Itoa(int(d.Seconds())) + "s"
	case d < time.Hour:
		return fmt.Sprintf("Up %dm", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("Up %dh %dm", hours, int(d.Minutes())%60)
	default:
		return fmt.Sprintf("Up %dd %dh", hours/24, hours%24)
	}
}

// ComposeSections places three text sections in one line of the given
// width: left at the first column, right at the last column, center in
// the middle. Long sections are cut to fit, the center first.
func ComposeSections(width int, left, center, right string) string {
	if width <= 0 {
		return ""
	}
	c := truncateCells(center, width)
	free := width - ansi.StringWidth(c)
	leftMax := free / 2
	rightMax := free - leftMax
	l := truncateCells(left, leftMax)
	r := truncateCells(right, rightMax)
	return l +
		strings.Repeat(" ", leftMax-ansi.StringWidth(l)) +
		c +
		strings.Repeat(" ", rightMax-ansi.StringWidth(r)) +
		r
}
