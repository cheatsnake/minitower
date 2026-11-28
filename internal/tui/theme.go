package tui

import "github.com/charmbracelet/lipgloss"

// Interface palette (Tokyo Night colors).
const (
	colorBase      = "#1A1B26"
	colorBar       = "#1F2335"
	colorBorder    = "#3B4261"
	colorBorderFoc = "#7AA2F7"
	colorAccent    = "#7AA2F7"
	colorTitle     = "#C0CAF5"
	colorText      = "#A9B1D6"
	colorFaint     = "#565F89"
	colorCritical  = "#F7768E"
	colorWarning   = "#E0AF68"
	colorOk        = "#9ECE6A"
	colorSelected  = "#33467C" // the cursor row bar of the focused pane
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
			Background(lipgloss.Color(colorBar)).
			Foreground(lipgloss.Color(colorTitle)).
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
