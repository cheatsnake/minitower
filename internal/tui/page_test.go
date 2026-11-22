package tui

import (
	"slices"
	"testing"
)

func TestPageCount(t *testing.T) {
	cases := []struct {
		screens, panes, want int
	}{
		{10, 1, 10},
		{10, 2, 5},
		{10, 4, 3},
		{2, 4, 1},
		{0, 4, 0},
		{10, 0, 0},
	}
	for _, c := range cases {
		if got := PageCount(c.screens, c.panes); got != c.want {
			t.Errorf("PageCount(%d, %d) = %d, want %d", c.screens, c.panes, got, c.want)
		}
	}
}

func TestPageRow(t *testing.T) {
	cases := []struct {
		screens, panes, page int
		want                 []int
	}{
		{10, 4, 1, []int{0, 1, 2, 3}},
		{10, 4, 3, []int{8, 9, -1, -1}},
		{10, 2, 5, []int{8, 9}},
		{10, 1, 10, []int{9}},
	}
	for _, c := range cases {
		if got := PageRow(c.screens, c.panes, c.page); !slices.Equal(got, c.want) {
			t.Errorf("PageRow(%d, %d, %d) = %v, want %v", c.screens, c.panes, c.page, got, c.want)
		}
	}
}

func TestClampPage(t *testing.T) {
	cases := []struct {
		page, screens, panes, want int
	}{
		{1, 10, 1, 1},
		{10, 10, 1, 10},
		{11, 10, 1, 10},
		{0, 10, 1, 1},
		{2, 10, 4, 2},
		{5, 10, 4, 3},
		{1, 0, 4, 1},
	}
	for _, c := range cases {
		if got := ClampPage(c.page, c.screens, c.panes); got != c.want {
			t.Errorf("ClampPage(%d, %d, %d) = %d, want %d", c.page, c.screens, c.panes, got, c.want)
		}
	}
}
