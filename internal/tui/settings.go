package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/config"
)

// settingsModal is the state of the settings window.
type settingsModal struct {
	row int // index into AllBarItems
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
	if s.row < len(config.AllBarItems)-1 {
		s.row++
	}
}

// barItem returns the bar item of the current row.
func (s settingsModal) barItem() config.BarItem { return config.AllBarItems[s.row] }

// view renders the settings window: the bar item table with the section
// every item is shown in.
func (s settingsModal) view(settings config.Settings, saveErr string) string {
	const labelWidth = 9

	rows := make([]string, 0, len(config.AllBarItems)+8)
	rows = append(rows, styleAccent.Render("Settings"), "")

	// Bar table: every item with the section it is shown in.
	rows = append(rows, styleText.Render("Bottom bar"))
	var head strings.Builder
	head.WriteString("  ")
	head.WriteString(styleFaint.Render(padRight("NAME", labelWidth)))
	head.WriteString(styleFaint.Render("VISIBILITY"))
	rows = append(rows, head.String())

	for i, item := range config.AllBarItems {
		var row strings.Builder
		row.WriteString(cursorMark(s.row == i))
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
