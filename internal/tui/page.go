package tui

// PageCount returns how many pages of the given size fit n screens.
func PageCount(screens, panes int) int {
	if screens <= 0 || panes <= 0 {
		return 0
	}
	return (screens + panes - 1) / panes
}

// PageRow returns which screens of the row are shown on a page. The
// result has one entry per pane slot; -1 marks an empty slot. page is
// 1-based; the screens are 0-based row positions.
func PageRow(screens, panes, page int) []int {
	slots := make([]int, panes)
	for i := range slots {
		index := (page-1)*panes + i
		if index < screens {
			slots[i] = index
		} else {
			slots[i] = -1
		}
	}
	return slots
}

// ClampPage keeps page inside the valid range for the given screen row
// and page size.
func ClampPage(page, screens, panes int) int {
	last := max(PageCount(screens, panes), 1)
	if page < 1 {
		return 1
	}
	if page > last {
		return last
	}
	return page
}
