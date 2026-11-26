package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/config"
)

// settingsModal is the state of the settings window.
type settingsModal struct {
	row int // 0 = layout row, 1..len(AllBarItems) = bar item rows
}

func newSettingsModal() settingsModal {
	return settingsModal{}
}

func (s *settingsModal) up() {
	if s.row > 0 {
		s.row--
	}
}

func (s *settingsModal) down() {
	if s.row < len(config.AllBarItems) {
		s.row++
	}
}

// onLayoutRow reports whether the cursor is on the layout row.
func (s settingsModal) onLayoutRow() bool { return s.row == 0 }

// barItem returns the bar item of the current bar row.
func (s settingsModal) barItem() config.BarItem { return config.AllBarItems[s.row-1] }

// view renders the settings window: the layout choice and the bar item
// table with the section every item is shown in.
func (s settingsModal) view(settings config.Settings, saveErr string) string {
	const labelWidth = 9

	rows := make([]string, 0, len(config.AllBarItems)+8)
	rows = append(rows, styleAccent.Render("Settings"), "")

	// Layout row: the three layouts with the active one marked.
	var row strings.Builder
	row.WriteString(cursorMark(s.onLayoutRow()))
	row.WriteString(styleText.Render(padRight("Layout", labelWidth)))
	for _, kind := range config.Layouts() {
		mark, style := "○ ", styleFaint
		if kind == settings.Layout {
			mark, style = "● ", styleText.Bold(true)
		}
		row.WriteString(style.Render(mark + kind.String()))
		row.WriteString("  ")
	}
	rows = append(rows, row.String(), "")

	// Bar table: every item with the section it is shown in.
	rows = append(rows, styleText.Render("Bottom bar"))
	var head strings.Builder
	head.WriteString("  ")
	head.WriteString(styleFaint.Render(padRight("NAME", labelWidth)))
	head.WriteString(styleFaint.Render("VISIBILITY"))
	rows = append(rows, head.String())

	for i, item := range config.AllBarItems {
		var row strings.Builder
		row.WriteString(cursorMark(s.row == i+1))
		row.WriteString(styleText.Render(padRight(item.Label(), labelWidth)))
		value, style := "none", styleFaint
		if section := settings.Bar.Placement(item); section != config.SectionNone {
			value, style = barSectionName(section), styleText
		}
		row.WriteString(style.Render(value))
		rows = append(rows, row.String())
	}

	rows = append(rows, "", styleFaint.Render("↑/↓ move · ←/→/enter change · esc close"))

	if saveErr != "" {
		rows = append(rows, styleCritical.Render(truncateCells("save failed: "+saveErr, 46)))
	}

	return styleModalBox.Render(lipgloss.JoinVertical(lipgloss.Left, rows...))
}

// barSectionName returns the settings name of one bar section.
func barSectionName(section int) string {
	switch section {
	case config.SectionCenter:
		return "center"
	case config.SectionRight:
		return "right"
	default:
		return "left"
	}
}

// cursorMark returns the row cursor prefix.
func cursorMark(on bool) string {
	if on {
		return styleAccent.Render("▸ ")
	}
	return "  "
}
