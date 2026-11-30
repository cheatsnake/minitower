package tui

import "github.com/charmbracelet/lipgloss"

// Interface palette (black background, colored accents).
const (
	colorBase      = "#000000"
	colorBar       = "#0D0D0D"
	colorBorder    = "#2A2A2A"
	colorBorderFoc = "#7ADEEB"
	colorAccent    = "#7ADEEB"
	colorTitle     = "#F0F0F0"
	colorText      = "#C8C8C8"
	colorFaint     = "#7A7A7A"
	colorCritical  = "#F7768E"
	colorWarning   = "#E0AF68"
	colorOk        = "#9ECE6A"
	colorSelected  = "#0E3A42" // the cursor row bar of the focused pane

	colorTabActive     = "#FFFFFF" // the active tab chip background
	colorTabActiveText = "#000000" // the active tab chip text
)

// Interface styles.
var (
	styleBase = lipgloss.NewStyle().Background(lipgloss.Color(colorBase))

	stylePane = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(colorBorder)).
			Padding(0, 1)

	stylePaneFocus = stylePane.
			BorderForeground(lipgloss.Color(colorBorderFoc))

	stylePaneRule    = lipgloss.NewStyle().Foreground(lipgloss.Color(colorBorder))
	stylePaneRuleFoc = stylePaneRule.Foreground(lipgloss.Color(colorBorderFoc))

	styleTitle    = lipgloss.NewStyle().Foreground(lipgloss.Color(colorTitle)).Bold(true)
	styleText     = lipgloss.NewStyle().Foreground(lipgloss.Color(colorText))
	styleFaint    = lipgloss.NewStyle().Foreground(lipgloss.Color(colorFaint))
	styleAccent   = lipgloss.NewStyle().Foreground(lipgloss.Color(colorAccent)).Bold(true)
	styleCritical = lipgloss.NewStyle().Foreground(lipgloss.Color(colorCritical))
	styleWarning  = lipgloss.NewStyle().Foreground(lipgloss.Color(colorWarning))
	styleOk       = lipgloss.NewStyle().Foreground(lipgloss.Color(colorOk))
	styleSelected = lipgloss.NewStyle().
			Background(lipgloss.Color(colorSelected)).
			Foreground(lipgloss.Color(colorTitle))

	styleTab       = lipgloss.NewStyle().Foreground(lipgloss.Color(colorTitle))
	styleTabActive = lipgloss.NewStyle().
			Background(lipgloss.Color(colorTabActive)).
			Foreground(lipgloss.Color(colorTabActiveText)).
			Bold(true)

	styleHeaderApp = lipgloss.NewStyle().Foreground(lipgloss.Color(colorAccent)).Bold(true)

	styleBar     = lipgloss.NewStyle().Background(lipgloss.Color(colorBar))
	styleBarItem = lipgloss.NewStyle().Foreground(lipgloss.Color(colorText))

	styleModalBox = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(colorBorderFoc)).
			Background(lipgloss.Color(colorBase)).
			Padding(0, 2)
)
