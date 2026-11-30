package tui

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/cheatsnake/minitower/internal/config"
	"github.com/cheatsnake/minitower/internal/screens"
	"github.com/cheatsnake/minitower/internal/view"
)

// promptScreen is a fake screen with an open form or menu window. It
// records the inputs the root forwards.
type promptScreen struct {
	title  string
	inputs []screens.Input
	form   screens.FormView
	menu   screens.MenuView
}

func (p *promptScreen) Title() string { return p.title }

func (p *promptScreen) Init() screens.Cmd { return nil }

func (p *promptScreen) Update(msg screens.Msg) (screens.Screen, screens.Cmd) {
	if in, ok := msg.(screens.Input); ok {
		p.inputs = append(p.inputs, in)
	}
	return p, nil
}

func (p *promptScreen) View(width, height int) view.Frame {
	return view.New(view.Text("prompt body"))
}

func (p *promptScreen) FormView() (screens.FormView, bool) {
	if p.form.Title == "" {
		return screens.FormView{}, false
	}
	return p.form, true
}

func (p *promptScreen) MenuView() (screens.MenuView, bool) {
	if len(p.menu.Options) == 0 {
		return screens.MenuView{}, false
	}
	return p.menu, true
}

// newPromptModel returns the root with one prompt screen.
func newPromptModel(t *testing.T, p *promptScreen) Model {
	t.Helper()
	store := config.NewStore(filepath.Join(t.TempDir(), "config.json"))
	return New(config.Default(), store, []screens.Screen{p}, errRunner{})
}

func TestFormKeysGoToTheScreen(t *testing.T) {
	rec := &promptScreen{title: "Prompt", form: screens.FormView{
		Title: "Create a new user",
		Fields: []screens.FormField{
			{Label: "Login", Value: "alice"},
			{Label: "Password", Secret: true},
		},
	}}
	m := update(newPromptModel(t, rec), tea.WindowSizeMsg{Width: 100, Height: 30})

	// The vim keys, q, and a space are text inside a form; the arrows
	// move, and enter, backspace, and esc keep their meaning.
	m = update(m,
		keyMsg("j"), keyMsg("k"), keyMsg("q"), keyMsg("p"), keyMsg(" "),
		specialKeyMsg(tea.KeyDown), specialKeyMsg(tea.KeyUp),
		specialKeyMsg(tea.KeyEnter), specialKeyMsg(tea.KeyBackspace), specialKeyMsg(tea.KeyEsc),
	)
	want := []screens.Input{
		{Kind: screens.InputRune, Rune: 'j'},
		{Kind: screens.InputRune, Rune: 'k'},
		{Kind: screens.InputRune, Rune: 'q'},
		{Kind: screens.InputRune, Rune: 'p'},
		{Kind: screens.InputRune, Rune: ' '},
		{Kind: screens.InputDown},
		{Kind: screens.InputUp},
		{Kind: screens.InputSelect},
		{Kind: screens.InputBackspace},
		{Kind: screens.InputBack},
	}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Errorf("inputs = %v, want %v", rec.inputs, want)
	}
	// The layout key types its letter instead of changing the layout.
	if m.Settings().Layout != config.LayoutSingle {
		t.Errorf("layout = %q, want it unchanged by the form", m.Settings().Layout)
	}
}

func TestMenuKeysGoToTheScreen(t *testing.T) {
	rec := &promptScreen{title: "Prompt", menu: screens.MenuView{
		Title: "User alice",
		Options: []screens.MenuOption{
			{Label: "Delete user", Danger: true},
			{Label: "Change password"},
		},
	}}
	m := update(newPromptModel(t, rec), tea.WindowSizeMsg{Width: 100, Height: 30})

	m = update(m, keyMsg("j"), keyMsg("k"),
		specialKeyMsg(tea.KeyEnter), specialKeyMsg(tea.KeyEsc), keyMsg("q"))
	want := []screens.Input{
		{Kind: screens.InputDown},
		{Kind: screens.InputUp},
		{Kind: screens.InputSelect},
		{Kind: screens.InputBack},
		{Kind: screens.InputBack},
	}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Errorf("inputs = %v, want %v", rec.inputs, want)
	}
}

func TestFormTakesAPasteWhole(t *testing.T) {
	rec := &promptScreen{title: "Prompt", form: screens.FormView{
		Title:  "Public SSH key for alice",
		Fields: []screens.FormField{{Label: "Key"}},
	}}
	m := update(newPromptModel(t, rec), tea.WindowSizeMsg{Width: 100, Height: 30})

	// A pasted key arrives as one key message with every rune: the form
	// takes each rune as text.
	paste := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("ssh-ed25519 AAAA"), Paste: true}
	m = update(m, paste)
	want := make([]screens.Input, 0, len(paste.Runes))
	for _, r := range paste.Runes {
		want = append(want, screens.Input{Kind: screens.InputRune, Rune: r})
	}
	if !reflect.DeepEqual(rec.inputs, want) {
		t.Errorf("inputs = %v, want one rune input per pasted rune", rec.inputs)
	}
}

func TestFormWindowKeepsTheViewSize(t *testing.T) {
	rec := &promptScreen{title: "Prompt", form: screens.FormView{
		Title:  "Create a new user",
		Fields: []screens.FormField{{Label: "Login"}},
	}}
	m := update(newPromptModel(t, rec), tea.WindowSizeMsg{Width: 100, Height: 30})
	view := m.View()
	if got := lipgloss.Width(view); got != 100 {
		t.Errorf("view width = %d, want 100", got)
	}
	if got := lipgloss.Height(view); got != 30 {
		t.Errorf("view height = %d, want 30", got)
	}
	if !strings.Contains(view, "Create a new user") {
		t.Errorf("the view lost the form window: %q", view)
	}
}

func TestPaneTitleHint(t *testing.T) {
	rec := &recordingScreen{title: "Users", hint: "n new user"}
	m := New(config.Default(), config.NewStore(filepath.Join(t.TempDir(), "config.json")),
		[]screens.Screen{rec}, errRunner{})
	m = update(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	view := m.View()
	if !strings.Contains(view, "n new user") {
		t.Fatalf("the pane lost its hint: %q", view)
	}
	for _, line := range strings.Split(view, "\n") {
		if strings.Contains(line, "n new user") && !strings.Contains(line, "Users") {
			t.Errorf("the hint left the title line: %q", line)
		}
	}
}

func TestRenderFormModal(t *testing.T) {
	form := screens.FormView{
		Title: "Create a new user",
		Fields: []screens.FormField{
			{Label: "Login", Value: "alice"},
			{Label: "Real name", Value: "Alice Smith"},
			{Label: "Password", Value: "s3cret", Secret: true},
		},
		Cursor: 2,
	}
	box := renderFormModal(form, 100)
	for _, want := range []string{
		"Create a new user", "Login", "alice", "Real name", "Alice Smith",
		"Password", "••••••", "enter submit",
	} {
		if !strings.Contains(box, want) {
			t.Errorf("window lost %q: %q", want, box)
		}
	}
	if strings.Contains(box, "s3cret") {
		t.Errorf("the window shows the password: %q", box)
	}
	if w := lipgloss.Width(box); w > promptModalMaxWidth || w > 100 {
		t.Errorf("window width = %d, want it inside the terminal", w)
	}

	// The error line explains a value that cannot work.
	form.Err = "Enter a password."
	if !strings.Contains(renderFormModal(form, 100), "Enter a password.") {
		t.Error("the window lost the form error")
	}
}

func TestRenderFormModalWrapsKeys(t *testing.T) {
	key := "ssh-ed25519 " + strings.Repeat("A", 400) + " alice@laptop"
	form := screens.FormView{
		Title:  "Public SSH key for alice",
		Fields: []screens.FormField{{Label: "Key", Value: key}},
	}
	box := renderFormModal(form, 100)
	if !strings.Contains(box, "…") {
		t.Errorf("a long key should be cut with an ellipsis: %q", box)
	}
	for _, line := range strings.Split(box, "\n") {
		if w := lipgloss.Width(line); w > promptModalMaxWidth {
			t.Errorf("line is %d cells wide: %q", w, line)
		}
	}
}

func TestRenderMenuModal(t *testing.T) {
	menu := screens.MenuView{
		Title: "User alice",
		Options: []screens.MenuOption{
			{Label: "Delete user", Danger: true},
			{Label: "Change password"},
			{Label: "Add to sudo group"},
		},
		Cursor: 1,
	}
	box := renderMenuModal(menu, 100)
	for _, want := range []string{
		"User alice", "Delete user", "Change password", "Add to sudo group",
		"▸ Change password", "enter select",
	} {
		if !strings.Contains(box, want) {
			t.Errorf("window lost %q: %q", want, box)
		}
	}
	if w := lipgloss.Width(box); w > promptModalMaxWidth || w > 100 {
		t.Errorf("window width = %d, want it inside the terminal", w)
	}
	// Only the marked action carries the cursor mark.
	if strings.Count(box, "▸") != 1 {
		t.Errorf("window shows %d cursors, want one", strings.Count(box, "▸"))
	}
}
