package screens

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/cheatsnake/minitower/internal/checks"
	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// checklistFixture builds the issue definitions of the screen tests.
// The firewall issue starts open and turns solved when the test flips
// solved; the updates issue stays an open warning.
type checklistFixture struct {
	firewallSolved bool
}

// defs returns the two test issues in a fixed order: the warning
// first, so the sort must move the critical issue up.
func (f *checklistFixture) defs() []checks.Def {
	return []checks.Def{
		{
			ID:       "updates",
			Title:    "Install the pending updates",
			Severity: checks.Warning,
			Why:      "Old packages can carry known security holes.",
			Steps: []checks.Step{
				{Description: "Refresh the package lists.", Command: []string{"apt-get", "update"}},
			},
			Detect: func(ctx context.Context, run sys.Runner) (checks.Finding, error) {
				return checks.Finding{Details: "the lists are 9 days old"}, nil
			},
		},
		{
			ID:       "firewall",
			Title:    "Turn the firewall on",
			Severity: checks.Critical,
			Why:      "Without a firewall, every listening service is open to the internet.",
			Steps: []checks.Step{
				{
					Description: "Install the ufw firewall.",
					Command:     []string{"apt-get", "install", "--yes", "ufw"},
					NeedsRoot:   true,
				},
				{
					Description: "Allow SSH, so the next step cannot cut this session.",
					Command:     []string{"ufw", "allow", "22/tcp"},
				},
				{Description: "Turn the firewall on.", Command: []string{"ufw", "enable"}},
			},
			Detect: func(ctx context.Context, run sys.Runner) (checks.Finding, error) {
				if f.firewallSolved {
					return checks.Finding{Solved: true, Details: "ufw is active"}, nil
				}
				return checks.Finding{Details: "ufw is off"}, nil
			},
		},
	}
}

// loadedChecklist returns a screen with the fixture findings applied.
func loadedChecklist(t *testing.T, fixture *checklistFixture, act sys.Streamer) *Checklist {
	t.Helper()
	c := NewChecklist(errRunner{}, act, fixture.defs())
	c.Update(c.Init()())
	return c
}

func TestChecklistInitLoads(t *testing.T) {
	c := NewChecklist(errRunner{}, nil, (&checklistFixture{}).defs())
	loaded, ok := c.Init()().(checklistLoaded)
	if !ok {
		t.Fatal("Init should run the checks")
	}
	// The critical issue stands first, the warning next.
	if len(loaded.items) != 2 {
		t.Fatalf("items = %d, want 2", len(loaded.items))
	}
	if loaded.items[0].def.ID != "firewall" || loaded.items[1].def.ID != "updates" {
		t.Errorf("order = %s, %s, want critical first", loaded.items[0].def.ID, loaded.items[1].def.ID)
	}
}

func TestChecklistListView(t *testing.T) {
	c := loadedChecklist(t, &checklistFixture{}, nil)

	// Without the focus the rows keep their own severity styles.
	frame := c.View(80, 24)
	if line := frame.Lines[1]; line[0].Style != view.StyleCritical {
		t.Errorf("critical row style = %v, want critical", line[0].Style)
	}
	if line := frame.Lines[2]; line[0].Style != view.StyleWarning {
		t.Errorf("warning row style = %v, want warning", line[0].Style)
	}

	joined := frameText(frame)
	for _, want := range []string{
		"✗ 2 issues open: 1 critical, 1 warning.",
		"✗ Turn the firewall on",
		"△ Install the pending updates",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q: %q", want, joined)
		}
	}

	// The focused pane paints the cursor row as a bar.
	c.Update(Focus{On: true})
	frame = c.View(80, 24)
	selected := false
	for _, line := range frame.Lines {
		if len(line) == 1 && line[0].Style == view.StyleSelected {
			selected = true
		}
	}
	if !selected {
		t.Error("the focused pane should paint the cursor row as a bar")
	}
}

func TestChecklistSolvedRowsSortDown(t *testing.T) {
	fixture := &checklistFixture{firewallSolved: true}
	c := loadedChecklist(t, fixture, nil)

	joined := frameText(c.View(80, 24))
	for _, want := range []string{
		"△ 1 warning open.",
		"△ Install the pending updates",
		"✓ Turn the firewall on",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q: %q", want, joined)
		}
	}

	// The solved row stands last and shows dim.
	if n := len(c.items); n != 2 || c.items[n-1].def.ID != "firewall" {
		t.Fatalf("order = %v, want the solved issue last", c.itemIDs())
	}
	if line := c.View(80, 24).Lines[2]; line[0].Style != view.StyleFaint {
		t.Errorf("solved row style = %v, want faint", line[0].Style)
	}
}

func TestChecklistUnreadRowKeepsTheList(t *testing.T) {
	defs := append((&checklistFixture{}).defs(), checks.Def{
		ID:       "hidden",
		Title:    "Check the hidden service",
		Severity: checks.Warning,
		Why:      "Its state is unknown in this test.",
		Detect: func(ctx context.Context, run sys.Runner) (checks.Finding, error) {
			return checks.Finding{}, errors.New("the read failed")
		},
	})
	c := NewChecklist(errRunner{}, nil, defs)
	c.Update(c.Init()())

	joined := frameText(c.View(80, 24))
	for _, want := range []string{
		"1 could not be read.",
		"✗ Turn the firewall on",
		"? Check the hidden service",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q: %q", want, joined)
		}
	}
}

func TestChecklistAllUnreadShowsError(t *testing.T) {
	defs := []checks.Def{{
		ID:       "hidden",
		Title:    "Check the hidden service",
		Severity: checks.Warning,
		Why:      "Its state is unknown in this test.",
		Detect: func(ctx context.Context, run sys.Runner) (checks.Finding, error) {
			return checks.Finding{}, errors.New("the read failed")
		},
	}}
	c := NewChecklist(errRunner{}, nil, defs)
	c.Update(c.Init()())

	joined := frameText(c.View(80, 24))
	for _, want := range []string{
		"Cannot read the system state.",
		"the read failed",
		"Press r to try again.",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q: %q", want, joined)
		}
	}
}

func TestChecklistGuide(t *testing.T) {
	c := loadedChecklist(t, &checklistFixture{}, nil)

	// Enter on the open issue opens the guide window.
	c.Update(Input{Kind: InputSelect})
	guide, ok := c.GuideView()
	if !ok {
		t.Fatal("enter should open the guide window")
	}
	if guide.Title != "Turn the firewall on" {
		t.Errorf("title = %q", guide.Title)
	}
	if guide.Severity != view.StyleCritical || guide.Solved {
		t.Errorf("severity = %v, solved = %v, want an open critical issue", guide.Severity, guide.Solved)
	}
	if guide.State != "✗ ufw is off" {
		t.Errorf("state = %q", guide.State)
	}
	if guide.Why == "" || len(guide.Steps) != 3 {
		t.Fatalf("guide = %+v, want the why and the three steps", guide)
	}
	if want := "apt-get install --yes ufw"; guide.Steps[0].Command != want {
		t.Errorf("step command = %q, want %q", guide.Steps[0].Command, want)
	}
	if !guide.Steps[0].NeedsRoot || guide.Steps[1].NeedsRoot {
		t.Errorf("root marks = %v, %v", guide.Steps[0].NeedsRoot, guide.Steps[1].NeedsRoot)
	}
	if guide.Cursor != 0 {
		t.Errorf("cursor = %d, want the first step", guide.Cursor)
	}

	// The arrows walk the steps and stop at the ends.
	c.Update(Input{Kind: InputUp})
	if guide, _ := c.GuideView(); guide.Cursor != 0 {
		t.Errorf("cursor above the first step = %d", guide.Cursor)
	}
	c.Update(Input{Kind: InputDown})
	c.Update(Input{Kind: InputDown})
	if guide, _ := c.GuideView(); guide.Cursor != 2 {
		t.Errorf("cursor = %d, want the last step", guide.Cursor)
	}
	c.Update(Input{Kind: InputDown})
	if guide, _ := c.GuideView(); guide.Cursor != 2 {
		t.Errorf("cursor below the last step = %d", guide.Cursor)
	}

	// Esc closes the window.
	c.Update(Input{Kind: InputBack})
	if _, ok := c.GuideView(); ok {
		t.Error("esc should close the guide window")
	}
}

func TestChecklistGuideSolvedState(t *testing.T) {
	c := loadedChecklist(t, &checklistFixture{firewallSolved: true}, nil)

	// The solved row stands last: walk down to it.
	c.Update(Input{Kind: InputDown})
	c.Update(Input{Kind: InputSelect})
	guide, ok := c.GuideView()
	if !ok {
		t.Fatal("enter on a solved row should open the guide window")
	}
	if !guide.Solved || guide.Severity != view.StyleOK {
		t.Errorf("guide = %+v, want the solved state", guide)
	}
	if want := "✓ ufw is active"; guide.State != want {
		t.Errorf("state = %q, want %q", guide.State, want)
	}
}

func TestChecklistGuideUnreadState(t *testing.T) {
	defs := []checks.Def{{
		ID:       "hidden",
		Title:    "Check the hidden service",
		Severity: checks.Critical,
		Why:      "Its state is unknown in this test.",
		Detect: func(ctx context.Context, run sys.Runner) (checks.Finding, error) {
			return checks.Finding{}, errors.New("ufw needs root")
		},
	}}
	c := NewChecklist(errRunner{}, nil, defs)
	c.Update(c.Init()())
	c.Update(Input{Kind: InputSelect})

	guide, ok := c.GuideView()
	if !ok {
		t.Fatal("enter on an unread row should open the guide window")
	}
	if want := "△ cannot read the state: ufw needs root"; guide.State != want {
		t.Errorf("state = %q, want %q", guide.State, want)
	}
}

func TestChecklistRunFix(t *testing.T) {
	fixture := &checklistFixture{}
	stream := &streamStub{lines: []string{"Firewall is active and enabled on system startup"}}
	c := loadedChecklist(t, fixture, stream)

	// Open the guide, walk to the last step, and open the window.
	c.Update(Input{Kind: InputSelect})
	c.Update(Input{Kind: InputDown})
	c.Update(Input{Kind: InputDown})
	c.Update(Input{Kind: InputSelect})
	window, ok := c.ActionView()
	if !ok || window.State != ActionPending {
		t.Fatalf("window = %+v, want pending", window)
	}
	if window.Title != "Turn the firewall on." {
		t.Errorf("title = %q, want the step description", window.Title)
	}
	if window.Command != "ufw enable" {
		t.Errorf("command = %q", window.Command)
	}

	// Enter starts the command.
	_, cmd := c.Update(Input{Kind: InputSelect})
	if cmd == nil {
		t.Fatal("enter should start the fix command")
	}
	if !c.Busy() {
		t.Error("the screen should be busy while the fix runs")
	}

	// Feed the stream events until the end, then flip the system and
	// apply the reload.
	for range 100 {
		msg, ok := cmd().(actionEventMsg)
		if !ok {
			t.Fatalf("the stream produced %T, want actionEventMsg", msg)
		}
		_, next := c.Update(msg)
		if msg.event.Done {
			if next == nil {
				t.Fatal("the end should reload the checks")
			}
			fixture.firewallSolved = true
			c.Update(next())
			break
		}
		if next == nil {
			t.Fatal("the stream stopped before its end")
		}
		cmd = next
	}

	if len(stream.commands) != 1 || stream.commands[0] != "ufw enable" {
		t.Fatalf("stream commands = %v, want one ufw enable", stream.commands)
	}
	window, ok = c.ActionView()
	if !ok || window.State != ActionDone {
		t.Fatalf("window = %+v, want done", window)
	}

	// The fresh check moved the solved row down, and the cursor stayed
	// on the same issue.
	if got := c.itemIDs(); got[0] != "updates" || got[1] != "firewall" {
		t.Errorf("order after the fix = %v, want the solved issue last", got)
	}
	if c.cursor != 1 {
		t.Errorf("cursor = %d, want it to stay on the firewall issue", c.cursor)
	}

	// The guide window stayed open and now shows the solved state.
	guide, ok := c.GuideView()
	if !ok || !guide.Solved {
		t.Fatalf("guide = %+v, want the solved state behind the window", guide)
	}

	// Enter closes the finished window; the guide keeps the keys.
	c.Update(Input{Kind: InputSelect})
	if _, ok := c.ActionView(); ok {
		t.Error("enter should close the finished window")
	}
	if _, ok := c.GuideView(); !ok {
		t.Error("closing the command window should keep the guide open")
	}
}

func TestChecklistFixFailureKeepsNote(t *testing.T) {
	stream := &streamStub{err: errors.New("exit status 1")}
	c := loadedChecklist(t, &checklistFixture{}, stream)

	c.Update(Input{Kind: InputSelect}) // open the guide
	c.Update(Input{Kind: InputSelect}) // the marked step opens the command window
	_, cmd := c.Update(Input{Kind: InputSelect})
	if cmd == nil {
		t.Fatal("enter should start the fix command")
	}
	for range 100 {
		msg, ok := cmd().(actionEventMsg)
		if !ok {
			t.Fatalf("the stream produced %T, want actionEventMsg", msg)
		}
		_, next := c.Update(msg)
		if msg.event.Done {
			if next == nil {
				t.Fatal("the end should reload the checks")
			}
			c.Update(next())
			break
		}
		if next == nil {
			t.Fatal("the stream stopped before its end")
		}
		cmd = next
	}

	window, ok := c.ActionView()
	if !ok || window.State != ActionFailed {
		t.Fatalf("window = %+v, want failed", window)
	}

	// Enter closes the window; the list keeps the failure note.
	c.Update(Input{Kind: InputSelect})
	joined := frameText(c.View(80, 24))
	if !strings.Contains(joined, "the fix failed:") {
		t.Errorf("view lost the failure note: %q", joined)
	}
}

func TestChecklistManualStepRunsNothing(t *testing.T) {
	defs := []checks.Def{{
		ID:       "manual",
		Title:    "Do the manual thing",
		Severity: checks.Warning,
		Why:      "A step without a command explains itself.",
		Steps: []checks.Step{
			{Description: "Read the manual of the service."},
		},
		Detect: func(ctx context.Context, run sys.Runner) (checks.Finding, error) {
			return checks.Finding{Details: "the thing waits"}, nil
		},
	}}
	stream := &streamStub{}
	c := NewChecklist(errRunner{}, stream, defs)
	c.Update(c.Init()())

	c.Update(Input{Kind: InputSelect}) // open the guide
	_, _ = c.Update(Input{Kind: InputSelect})
	if _, ok := c.ActionView(); ok {
		t.Error("enter on a manual step should not open the command window")
	}
	if len(stream.commands) != 0 {
		t.Errorf("commands = %v, want none", stream.commands)
	}
}

func TestChecklistCursorFollowsIssue(t *testing.T) {
	fixture := &checklistFixture{}
	c := loadedChecklist(t, fixture, nil)

	// Stand on the warning, then let the firewall issue solve itself.
	c.Update(Input{Kind: InputDown})
	if c.items[c.cursor].def.ID != "updates" {
		t.Fatalf("cursor = %d, want the updates issue", c.cursor)
	}
	fixture.firewallSolved = true
	c.Update(c.load()())

	if got := c.itemIDs(); got[0] != "updates" || got[1] != "firewall" {
		t.Fatalf("order = %v, want the solved issue last", got)
	}
	if c.cursor != 0 {
		t.Errorf("cursor = %d, want it to stay on the updates issue", c.cursor)
	}
}

func TestChecklistRefresh(t *testing.T) {
	c := loadedChecklist(t, &checklistFixture{}, nil)
	at := time.Now()

	if _, cmd := c.Update(Tick{At: at.Add(checklistRefreshEvery - time.Second)}); cmd != nil {
		t.Error("an early tick should not reload the checks")
	}
	_, cmd := c.Update(Tick{At: at.Add(checklistRefreshEvery)})
	if cmd == nil {
		t.Fatal("a due tick should reload the checks")
	}
	if _, ok := cmd().(checklistLoaded); !ok {
		t.Errorf("tick produced %T, want checklistLoaded", cmd())
	}

	// The r key reloads at once.
	_, cmd = c.Update(Input{Kind: InputRefresh})
	if cmd == nil {
		t.Fatal("r should reload the checks")
	}
	if _, ok := cmd().(checklistLoaded); !ok {
		t.Errorf("r produced %T, want checklistLoaded", cmd())
	}
}

func TestChecklistScrollsToCursor(t *testing.T) {
	defs := make([]checks.Def, 5)
	for i := range defs {
		defs[i] = checks.Def{
			ID:       "issue-" + string(rune('a'+i)),
			Title:    "Issue " + string(rune('A'+i)),
			Severity: checks.Warning,
			Why:      "A test issue.",
			Detect: func(ctx context.Context, run sys.Runner) (checks.Finding, error) {
				return checks.Finding{Details: "open"}, nil
			},
		}
	}
	c := NewChecklist(errRunner{}, nil, defs)
	c.Update(c.Init()())

	// Two rows fit below the summary line.
	joined := frameText(c.View(40, 3))
	if !strings.Contains(joined, "Issue A") || strings.Contains(joined, "Issue C") {
		t.Errorf("view = %q, want the first two rows", joined)
	}

	// The cursor row scrolls into view.
	for range 4 {
		c.Update(Input{Kind: InputDown})
	}
	joined = frameText(c.View(40, 3))
	if !strings.Contains(joined, "Issue E") || strings.Contains(joined, "Issue A") {
		t.Errorf("view = %q, want the last rows around the cursor", joined)
	}
}

func TestChecklistLoadingAndEmptyViews(t *testing.T) {
	c := NewChecklist(errRunner{}, nil, (&checklistFixture{}).defs())
	if got := frameText(c.View(80, 24)); !strings.Contains(got, "Checking the system...") {
		t.Errorf("loading view = %q", got)
	}

	empty := NewChecklist(errRunner{}, nil, nil)
	empty.Update(empty.Init()())
	if got := frameText(empty.View(80, 24)); !strings.Contains(got, "no issues") {
		t.Errorf("empty view = %q", got)
	}
}

// itemIDs lists the issue IDs of the rows in order.
func (c *Checklist) itemIDs() []string {
	ids := make([]string, len(c.items))
	for i, item := range c.items {
		ids[i] = item.def.ID
	}
	return ids
}
