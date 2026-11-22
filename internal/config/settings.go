// Package config holds the user settings of minitower and their storage.
package config

import "slices"

// LayoutKind is one of the three pane layouts.
type LayoutKind string

const (
	// LayoutSingle shows one pane on the full screen.
	LayoutSingle LayoutKind = "single"
	// LayoutDual shows two panes side by side.
	LayoutDual LayoutKind = "dual"
	// LayoutQuad shows four panes in a 2x2 grid.
	LayoutQuad LayoutKind = "quad"
)

// allLayouts lists the known layouts in cycle order.
var allLayouts = []LayoutKind{LayoutSingle, LayoutDual, LayoutQuad}

// Layouts returns the known layouts in cycle order.
func Layouts() []LayoutKind {
	out := make([]LayoutKind, len(allLayouts))
	copy(out, allLayouts)
	return out
}

// String returns the short human name of the layout.
func (l LayoutKind) String() string {
	switch l {
	case LayoutDual:
		return "2 panes"
	case LayoutQuad:
		return "4 panes"
	default:
		return "1 pane"
	}
}

// Panes returns the number of panes of the layout.
func (l LayoutKind) Panes() int {
	switch l {
	case LayoutDual:
		return 2
	case LayoutQuad:
		return 4
	default:
		return 1
	}
}

// Next returns the next layout in the cycle single -> dual -> quad -> single.
// An unknown layout starts the cycle from the first layout.
func (l LayoutKind) Next() LayoutKind { return l.step(1) }

// Prev returns the layout before l in the same cycle.
func (l LayoutKind) Prev() LayoutKind { return l.step(-1) }

// Valid reports whether the layout is known.
func (l LayoutKind) Valid() bool {
	return slices.Contains(allLayouts, l)
}

func (l LayoutKind) step(delta int) LayoutKind {
	index := 0
	for i, kind := range allLayouts {
		if kind == l {
			index = i
			break
		}
	}
	next := (index + delta + len(allLayouts)) % len(allLayouts)
	return allLayouts[next]
}

// BarItem is a piece of information shown in the status bar.
type BarItem string

const (
	ItemCPU     BarItem = "cpu"
	ItemRAM     BarItem = "ram"
	ItemDisk    BarItem = "disk"
	ItemUptime  BarItem = "uptime"
	ItemClock   BarItem = "clock"
	ItemLoad    BarItem = "load"
	ItemUsers   BarItem = "users"
	ItemTraffic BarItem = "traffic"
	ItemProcs   BarItem = "procs"
)

// AllBarItems lists the known bar items in display order.
var AllBarItems = []BarItem{
	ItemCPU, ItemRAM, ItemDisk, ItemUptime, ItemClock,
	ItemLoad, ItemUsers, ItemTraffic, ItemProcs,
}

// Label returns the human name of the item.
func (i BarItem) Label() string {
	switch i {
	case ItemCPU:
		return "CPU"
	case ItemRAM:
		return "RAM"
	case ItemDisk:
		return "Disk"
	case ItemUptime:
		return "Uptime"
	case ItemClock:
		return "Clock"
	case ItemLoad:
		return "Load"
	case ItemUsers:
		return "Users"
	case ItemTraffic:
		return "Net"
	case ItemProcs:
		return "Procs"
	default:
		return string(i)
	}
}

// Placeholder returns the bar text of the item in phase 1.
// The real values arrive in a later phase.
func (i BarItem) Placeholder() string {
	switch i {
	case ItemCPU, ItemRAM, ItemDisk:
		return i.Label() + " --%"
	case ItemUptime:
		return "Up --"
	case ItemClock:
		return "--:--:--"
	case ItemLoad:
		return "Load --"
	case ItemUsers:
		return "Users --"
	case ItemTraffic:
		return "Net ↓-- ↑--"
	case ItemProcs:
		return "Procs --"
	default:
		return string(i)
	}
}

// Valid reports whether the bar item is known.
func (i BarItem) Valid() bool {
	return slices.Contains(AllBarItems, i)
}

// SectionNone marks a bar item that is shown nowhere.
const SectionNone = -1

// Sections of the status bar, used as indexes into BarSections.
const (
	SectionLeft = iota
	SectionCenter
	SectionRight
)

// BarSections lists the bar items of the three status bar sections.
// One item is shown in one section at most.
type BarSections struct {
	Left   []BarItem `json:"left"`
	Center []BarItem `json:"center"`
	Right  []BarItem `json:"right"`
}

// Placement returns the section that shows the item, or SectionNone
// when the item is off. When the item sits in two sections, the first
// one wins.
func (b BarSections) Placement(item BarItem) int {
	for section := range 3 {
		if slices.Contains(*b.sectionSlice(section), item) {
			return section
		}
	}
	return SectionNone
}

// Place puts the item in exactly one section and removes it from the
// other two. SectionNone turns the item off everywhere.
func (b *BarSections) Place(section int, item BarItem) {
	for s := range 3 {
		slice := b.sectionSlice(s)
		*slice = slices.DeleteFunc(*slice, func(other BarItem) bool { return other == item })
	}
	if section != SectionNone {
		slice := b.sectionSlice(section)
		*slice = append(*slice, item)
	}
}

// Cycle moves the item to the next section in the order
// none -> left -> center -> right -> none.
func (b *BarSections) Cycle(item BarItem) { b.step(item, 1) }

// CycleBack moves the item to the previous section in the order
// none -> right -> center -> left -> none.
func (b *BarSections) CycleBack(item BarItem) { b.step(item, -1) }

// step moves the item by delta steps through the four states of the
// cycle, wrapping around at both ends.
func (b *BarSections) step(item BarItem, delta int) {
	const states = 4             // none, left, center, right
	pos := b.Placement(item) + 1 // SectionNone becomes cycle state 0
	pos = (pos + delta + states) % states
	b.Place(pos-1, item)
}

func (b *BarSections) sectionSlice(section int) *[]BarItem {
	switch section {
	case SectionCenter:
		return &b.Center
	case SectionRight:
		return &b.Right
	default:
		return &b.Left
	}
}

// Settings is the user configuration of the interface.
type Settings struct {
	Layout LayoutKind  `json:"layout"`
	Bar    BarSections `json:"bar"`
}

// Default returns the settings used when no valid settings file exists.
func Default() Settings {
	return Settings{
		Layout: LayoutSingle,
		Bar: BarSections{
			Left:   []BarItem{ItemCPU, ItemRAM, ItemDisk},
			Center: []BarItem{ItemClock},
			Right:  []BarItem{ItemTraffic, ItemProcs},
		},
	}
}

// Normalize repairs a settings value: unknown layouts and unknown bar
// items are replaced, an item listed in two sections keeps only its
// first spot, and an empty bar falls back to the default one.
func (s Settings) Normalize() Settings {
	if !s.Layout.Valid() {
		s.Layout = LayoutSingle
	}
	s.Bar.Left = keepBarItems(s.Bar.Left)
	s.Bar.Center = keepBarItems(s.Bar.Center)
	s.Bar.Right = keepBarItems(s.Bar.Right)
	s.Bar.dropRepeated()
	if len(s.Bar.Left)+len(s.Bar.Center)+len(s.Bar.Right) == 0 {
		s.Bar = Default().Bar
	}
	return s
}

func keepBarItems(items []BarItem) []BarItem {
	out := make([]BarItem, 0, len(items))
	for _, item := range items {
		if item.Valid() {
			out = append(out, item)
		}
	}
	return out
}

// dropRepeated keeps only the first occurrence of every item, so each
// item is shown in one section at most.
func (b *BarSections) dropRepeated() {
	seen := make(map[BarItem]bool)
	for section := range 3 {
		slice := b.sectionSlice(section)
		kept := make([]BarItem, 0, len(*slice))
		for _, item := range *slice {
			if !seen[item] {
				seen[item] = true
				kept = append(kept, item)
			}
		}
		*slice = kept
	}
}
