package screens

import (
	"github.com/cheatsnake/minitower/internal/view"
)

// Placeholder is a Screen with static lines. Screens without live data
// yet show a placeholder.
type Placeholder struct {
	title string
	lines []view.Line
}

// NewPlaceholder returns a placeholder screen with static content.
func NewPlaceholder(title string, lines ...view.Line) *Placeholder {
	return &Placeholder{title: title, lines: lines}
}

// Title implements Screen.
func (p *Placeholder) Title() string { return p.title }

// Init implements Screen. A placeholder starts nothing.
func (p *Placeholder) Init() Cmd { return nil }

// Update implements Screen. A placeholder ignores messages.
func (p *Placeholder) Update(msg Msg) (Screen, Cmd) { return p, nil }

// View implements Screen.
func (p *Placeholder) View(width, height int) view.Frame {
	return view.New(p.lines...)
}
