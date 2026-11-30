package config

import (
	"reflect"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	s := Default()
	if !s.Layout.Valid() {
		t.Errorf("default layout %q is not valid", s.Layout)
	}
	if s.Layout != LayoutSingle {
		t.Errorf("default layout = %q, want single", s.Layout)
	}
	for _, section := range [][]BarItem{s.Bar.Left, s.Bar.Center, s.Bar.Right} {
		for _, item := range section {
			if !item.Valid() {
				t.Errorf("default bar item %q is not valid", item)
			}
		}
	}
}

func TestDefaultBarPlacement(t *testing.T) {
	bar := Default().Bar
	want := map[BarItem]int{
		ItemCPU:     SectionLeft,
		ItemRAM:     SectionLeft,
		ItemDisk:    SectionLeft,
		ItemClock:   SectionCenter,
		ItemTraffic: SectionRight,
	}
	for item, section := range want {
		if got := bar.Placement(item); got != section {
			t.Errorf("%v placement = %d, want %d", item, got, section)
		}
	}
	for _, item := range []BarItem{ItemUptime, ItemLoad, ItemUsers, ItemProcs} {
		if got := bar.Placement(item); got != SectionNone {
			t.Errorf("%v placement = %d, want none", item, got)
		}
	}
}

func TestLayoutKindCycle(t *testing.T) {
	if LayoutSingle.Next() != LayoutDual ||
		LayoutDual.Next() != LayoutQuad ||
		LayoutQuad.Next() != LayoutSingle {
		t.Error("Next does not cycle single -> dual -> quad -> single")
	}
	if LayoutSingle.Prev() != LayoutQuad {
		t.Error("Prev does not wrap back to quad")
	}
	if LayoutSingle.Panes() != 1 || LayoutDual.Panes() != 2 || LayoutQuad.Panes() != 4 {
		t.Error("Panes returns a wrong pane count")
	}
	if unknown := LayoutKind("bogus").Next(); unknown != LayoutDual {
		t.Errorf("unknown layout Next = %q, want dual (cycle start)", unknown)
	}
}

func TestSettingsNormalizeRepairs(t *testing.T) {
	s := Settings{
		Layout: LayoutKind("bogus"),
		Bar: BarSections{
			Left:  []BarItem{ItemCPU, BarItem("gpu")},
			Right: []BarItem{BarItem("x")},
		},
	}
	got := s.Normalize()
	if got.Layout != LayoutSingle {
		t.Errorf("layout = %q, want single", got.Layout)
	}
	if !reflect.DeepEqual(got.Bar.Left, []BarItem{ItemCPU}) {
		t.Errorf("left = %v, want [cpu]", got.Bar.Left)
	}
	if len(got.Bar.Center) != 0 || len(got.Bar.Right) != 0 {
		t.Errorf("unknown items not dropped: center %v, right %v", got.Bar.Center, got.Bar.Right)
	}
}

func TestSettingsNormalizeEmptyBarFallsBack(t *testing.T) {
	s := Settings{
		Layout: LayoutQuad,
		Bar:    BarSections{Left: []BarItem{BarItem("gpu")}},
	}
	got := s.Normalize()
	if got.Layout != LayoutQuad {
		t.Errorf("layout = %q, want quad (kept)", got.Layout)
	}
	if !reflect.DeepEqual(got.Bar, Default().Bar) {
		t.Errorf("empty bar not replaced with the default one: %v", got.Bar)
	}
}

func TestSettingsNormalizeDedupesBarItem(t *testing.T) {
	s := Settings{
		Bar: BarSections{
			Left:  []BarItem{ItemCPU, ItemRAM},
			Right: []BarItem{ItemCPU},
		},
	}
	got := s.Normalize()
	if got.Bar.Placement(ItemCPU) != SectionLeft {
		t.Errorf("cpu placement = %d, want left (the first spot kept)", got.Bar.Placement(ItemCPU))
	}
	if len(got.Bar.Right) != 0 {
		t.Errorf("cpu still shown in the right section: %v", got.Bar.Right)
	}
	if got.Bar.Placement(ItemRAM) != SectionLeft {
		t.Errorf("ram placement = %d, want left", got.Bar.Placement(ItemRAM))
	}
}

func TestSettingsNormalizeKeepsValidSettings(t *testing.T) {
	s := Default()
	if got := s.Normalize(); !reflect.DeepEqual(got, s) {
		t.Errorf("Normalize changed valid settings: %v", got)
	}
}

func TestBarSectionsPlace(t *testing.T) {
	var b BarSections
	b.Place(SectionLeft, ItemCPU)
	b.Place(SectionCenter, ItemRAM)

	// The move to a new section leaves the old one.
	b.Place(SectionRight, ItemCPU)
	if got := b.Placement(ItemCPU); got != SectionRight {
		t.Errorf("cpu placement = %d, want right", got)
	}
	if len(b.Left) != 0 {
		t.Errorf("cpu still shown in the left section: %v", b.Left)
	}
	if got := b.Placement(ItemRAM); got != SectionCenter {
		t.Errorf("ram placement = %d, want center", got)
	}

	// SectionNone turns the item off everywhere.
	b.Place(SectionNone, ItemCPU)
	if got := b.Placement(ItemCPU); got != SectionNone {
		t.Errorf("cpu placement = %d, want none", got)
	}
}

func TestBarSectionsCycle(t *testing.T) {
	var b BarSections

	// Cycle walks none -> left -> center -> right and wraps to none.
	forward := []int{SectionLeft, SectionCenter, SectionRight, SectionNone}
	for _, want := range forward {
		b.Cycle(ItemCPU)
		if got := b.Placement(ItemCPU); got != want {
			t.Errorf("placement = %d, want %d", got, want)
		}
	}

	// CycleBack walks the reverse order from none.
	back := []int{SectionRight, SectionCenter, SectionLeft, SectionNone}
	for _, want := range back {
		b.CycleBack(ItemCPU)
		if got := b.Placement(ItemCPU); got != want {
			t.Errorf("placement = %d, want %d", got, want)
		}
	}
}

func TestBarItemPlaceholder(t *testing.T) {
	if got := ItemCPU.Placeholder(); got != "CPU --%" {
		t.Errorf("cpu placeholder = %q", got)
	}
	if got := ItemClock.Placeholder(); got != "--:--:--" {
		t.Errorf("clock placeholder = %q", got)
	}
	if got := ItemUptime.Placeholder(); got != "Up --" {
		t.Errorf("uptime placeholder = %q", got)
	}
}

func TestBarItemIsKnown(t *testing.T) {
	if !ItemCPU.Valid() {
		t.Error("cpu should be a known item")
	}
	if BarItem("gpu").Valid() {
		t.Error("gpu should not be a known item")
	}
}
