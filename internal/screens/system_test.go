package screens

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

const osReleaseFixture = `PRETTY_NAME="Ubuntu 26.04.1 LTS"
NAME="Ubuntu"
VERSION_ID="26.04"
ID=ubuntu
`

const needrestartRestartFixture = `NEEDRESTART-VER: 3.11
NEEDRESTART-KCUR: 6.1.0-18-amd64
NEEDRESTART-KEXP: 6.1.0-19-amd64
NEEDRESTART-KSTA: 3
NEEDRESTART-SVC: ssh.service
NEEDRESTART-SVC: nginx.service
`

const needrestartCleanFixture = `NEEDRESTART-VER: 3.11
NEEDRESTART-KCUR: 6.1.0-19-amd64
NEEDRESTART-KEXP: 6.1.0-19-amd64
NEEDRESTART-KSTA: 1
`

const aptListFixture = `Listing...
libssl3/stable-security 3.0.15-1~deb12u1 amd64 [upgradable from: 3.0.13-2]
curl/noble-updates 8.5.0-2ubuntu10 amd64 [upgradable from: 8.5.0-2ubuntu1]
`

// systemRunner answers every command of the system screen.
func systemRunner(needReader, apt string) *stubRunner {
	return &stubRunner{answers: map[string]stubResult{
		"cat /etc/os-release":   {out: osReleaseFixture},
		"needrestart -b":        {out: needReader},
		"apt list --upgradable": {out: apt},
	}}
}

// fakeEOL answers every lookup with one canned result and records
// the ask.
type fakeEOL struct {
	date    time.Time
	known   bool
	lookups int
	product string
	version string
}

// Lookup implements sys.EOLResolver.
func (f *fakeEOL) Lookup(ctx context.Context, product, versionID string) (time.Time, bool) {
	f.lookups++
	f.product = product
	f.version = versionID
	return f.date, f.known
}

// TestSystemInitLoads runs the load command and checks what it
// reads, including the support-end lookup.
func TestSystemInitLoads(t *testing.T) {
	eol := &fakeEOL{date: time.Date(2031, time.May, 29, 0, 0, 0, 0, time.UTC), known: true}
	s := NewSystem(systemRunner(needrestartCleanFixture, aptListFixture), eol)
	cmd := s.Init()
	if cmd == nil {
		t.Fatal("Init should load the system state")
	}
	msg := cmd()
	loaded, ok := msg.(systemLoaded)
	if !ok {
		t.Fatalf("Init produced %T, want systemLoaded", msg)
	}
	if loaded.infoErr != nil || loaded.info.ID != "ubuntu" {
		t.Errorf("info = %+v, err = %v", loaded.info, loaded.infoErr)
	}
	if !loaded.eolKnown || !loaded.eolDate.Equal(eol.date) {
		t.Errorf("eol date = %v, known = %v", loaded.eolDate, loaded.eolKnown)
	}
	if eol.lookups != 1 || eol.product != "ubuntu" || eol.version != "26.04" {
		t.Errorf("lookup calls = %d for %q %q", eol.lookups, eol.product, eol.version)
	}
	if loaded.restartErr != nil || loaded.restart.Restart {
		t.Errorf("restart = %+v, err = %v", loaded.restart, loaded.restartErr)
	}
	if len(loaded.updates) != 2 || loaded.updates[0].Security != true {
		t.Errorf("updates = %+v", loaded.updates)
	}
}

func TestSystemUpdate(t *testing.T) {
	s := NewSystem(errRunner{}, nil)
	s.Update(systemLoaded{
		info:    sys.OSInfo{ID: "debian", VersionID: "12"},
		restart: sys.RestartCheck{Services: []string{"a.service", "b.service"}, ServicesKnown: true},
	})

	if _, cmd := s.Update(Input{Kind: InputDown}); cmd != nil {
		t.Error("moving the cursor should not load")
	}
	if s.cursor != 1 {
		t.Errorf("cursor = %d, want 1", s.cursor)
	}
	s.Update(Input{Kind: InputDown})
	if s.cursor != 1 {
		t.Errorf("cursor = %d, want it to stick at the last row", s.cursor)
	}
	s.Update(Input{Kind: InputUp})
	if s.cursor != 0 {
		t.Errorf("cursor = %d, want 0", s.cursor)
	}

	if _, cmd := s.Update(Input{Kind: InputRefresh}); cmd == nil {
		t.Error("refresh should start a new load")
	}

	// A tick inside the interval does nothing, a tick after it
	// reloads.
	if _, cmd := s.Update(Tick{At: s.refreshed.Add(time.Minute)}); cmd != nil {
		t.Error("a tick inside the interval should not reload")
	}
	if _, cmd := s.Update(Tick{At: s.refreshed.Add(systemRefreshEvery + time.Second)}); cmd == nil {
		t.Error("a tick after the interval should reload")
	}

	// A shrunken service list clamps the cursor.
	s.Update(systemLoaded{restart: sys.RestartCheck{Services: []string{"a.service"}}})
	if s.cursor != 0 {
		t.Errorf("cursor = %d, want a clamp after the list shrank", s.cursor)
	}
}

func TestSystemViewStates(t *testing.T) {
	s := NewSystem(errRunner{}, nil)

	// Loading state.
	frame := s.View(40, 10)
	if len(frame.Lines) != 1 || frame.Lines[0][0].Style != view.StyleFaint {
		t.Fatalf("loading view = %+v", frame)
	}

	// Every read failed: error state with the retry hint.
	s.Update(s.Init()())
	frame = s.View(40, 10)
	if frame.Lines[0][0].Style != view.StyleCritical {
		t.Errorf("error view style = %v, want critical", frame.Lines[0][0].Style)
	}
	if !strings.Contains(frameText(frame), "Press r to try again.") {
		t.Errorf("error view lost the retry hint: %q", frameText(frame))
	}

	// A partial failure keeps the good parts: the os-release read
	// works, the other two do not.
	s.Update(systemLoaded{
		info:       sys.OSInfo{ID: "debian", VersionID: "12", Pretty: "Debian GNU/Linux 12 (bookworm)"},
		eolDate:    time.Date(2028, time.June, 30, 0, 0, 0, 0, time.UTC),
		eolKnown:   true,
		restartErr: errors.New("needrestart missing"),
		updatesErr: errors.New("apt missing"),
	})
	joined := frameText(s.View(40, 10))
	for _, want := range []string{
		"Debian GNU/Linux 12 (bookworm)",
		"Support until 30 June 2028",
		"✓ No restart needed.",
		"Cannot read pending updates.",
		"Service restarts are unknown",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("partial view lost %q: %q", want, joined)
		}
	}

	// A resolver without an answer keeps the line faint: no warning
	// without facts.
	s.Update(systemLoaded{
		info:     sys.OSInfo{ID: "debian", VersionID: "12", Pretty: "Debian GNU/Linux 12 (bookworm)"},
		eolKnown: false,
	})
	joined = frameText(s.View(40, 10))
	if !strings.Contains(joined, "Support end date unknown") {
		t.Errorf("unknown support end lost its line: %q", joined)
	}

	// No reboot is due, but services run outdated libraries: the
	// status line warns about them, not the ok mark.
	s.Update(systemLoaded{
		info: sys.OSInfo{ID: "debian", VersionID: "12", Pretty: "Debian GNU/Linux 12 (bookworm)"},
		restart: sys.RestartCheck{
			Services:      []string{"ssh.service", "nginx.service"},
			ServicesKnown: true,
		},
	})
	frame = s.View(40, 10)
	if frame.Lines[2][0].Style != view.StyleWarning {
		t.Errorf("services-only line style = %v, want warning", frame.Lines[2][0].Style)
	}
	joined = frameText(frame)
	if !strings.Contains(joined, "△ Some services need a restart.") {
		t.Errorf("services-only view lost its warning: %q", joined)
	}
	if strings.Contains(joined, "✓ No restart needed.") {
		t.Errorf("services-only view should not say all is fine: %q", joined)
	}
}

func TestSystemView(t *testing.T) {
	eol := &fakeEOL{date: time.Date(2031, time.May, 29, 0, 0, 0, 0, time.UTC), known: true}
	s := NewSystem(systemRunner(needrestartRestartFixture, aptListFixture), eol)
	s.Update(s.Init()())
	frame := s.View(80, 24)

	// The head lines: the system, the support end, the restart
	// warning with its kernel detail, and the updates warning.
	head := []struct {
		text  string
		style view.Style
	}{
		{"Ubuntu 26.04.1 LTS", view.StyleTitle},
		{"Support until 29 May 2031", view.StyleOK},
		{"System restart needed.", view.StyleWarning},
		{"installed: 6.1.0-19-amd64", view.StyleFaint},
		{"running:  6.1.0-18-amd64", view.StyleFaint},
		{"2 packages can be upgraded (1 security).", view.StyleWarning},
		{"Services that need a restart (2):", view.StyleTitle},
		{"SERVICE", view.StyleTitle},
	}
	lines := frame.Lines
	for i, want := range head {
		if i >= len(lines) {
			t.Fatalf("frame has %d lines, want the head line %d", len(lines), i)
		}
		joined := ""
		for _, span := range lines[i] {
			joined += span.Text
		}
		if !strings.Contains(joined, want.text) || lines[i][len(lines[i])-1].Style != want.style {
			t.Errorf("line %d = %q, style %v, want %q in %v",
				i, joined, lines[i][len(lines[i])-1].Style, want.text, want.style)
		}
	}

	// The service rows follow: the cursor row first with its mark.
	if got := strings.TrimSpace(frameText(frame)); !strings.Contains(got, "ssh.service") ||
		!strings.Contains(got, "nginx.service") {
		t.Errorf("view lost the services: %q", got)
	}
	if lines[8][0].Text != "▸ " || lines[8][0].Style != view.StyleAccent {
		t.Errorf("cursor mark = %+v", lines[8][0])
	}

	// A clean system shows the ok states and no service table.
	s = NewSystem(systemRunner(needrestartCleanFixture, "Listing...\n"), eol)
	s.Update(s.Init()())
	joined := frameText(s.View(80, 24))
	for _, want := range []string{
		"✓ No restart needed.",
		"✓ All packages are up to date.",
		"✓ No services need a restart.",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("clean view lost %q: %q", want, joined)
		}
	}
}

func TestSystemFallbackView(t *testing.T) {
	// needrestart is missing: the fallback reads the flag file and
	// the kernels, and the service list stays unknown.
	run := systemRunner(needrestartCleanFixture, aptListFixture)
	run.answers["needrestart -b"] = stubResult{err: errors.New("not installed")}
	run.answers["cat /run/reboot-required"] = stubResult{err: errors.New("no such file")}
	run.answers["uname -r"] = stubResult{out: "6.1.0-19-amd64\n"}
	run.answers["ls /boot"] = stubResult{out: "vmlinuz-6.1.0-19-amd64\n"}

	s := NewSystem(run, nil)
	s.Update(s.Init()())
	joined := frameText(s.View(80, 24))
	for _, want := range []string{
		"✓ No restart needed.",
		"Service restarts are unknown (needrestart did not run).",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("fallback view lost %q: %q", want, joined)
		}
	}

	// A newer kernel turns the status into a warning with its
	// detail lines.
	run.answers["uname -r"] = stubResult{out: "6.1.0-18-amd64\n"}
	s.Update(s.Init()())
	joined = frameText(s.View(80, 24))
	if !strings.Contains(joined, "△ System restart needed.") ||
		!strings.Contains(joined, "installed: 6.1.0-19-amd64") {
		t.Errorf("fallback view lost the kernel warning: %q", joined)
	}
}

func TestSystemEOLLine(t *testing.T) {
	s := NewSystem(errRunner{}, nil)
	eol := time.Date(2027, time.June, 1, 0, 0, 0, 0, time.UTC)
	s.eolKnown = true

	// Support lasts far away still: ok.
	day := 24 * time.Hour
	s.eolDate = eol
	okLine := s.eolLine(eol.Add(-200 * day))
	if okLine[1].Style != view.StyleOK {
		t.Errorf("200 days: style %v, want ok", okLine[1].Style)
	}
	if !strings.Contains(strings.Join(spanTexts(okLine), ""), "Support until") {
		t.Errorf("future line = %q, want the until wording", strings.Join(spanTexts(okLine), ""))
	}

	// Support runs out within the warning window.
	if line := s.eolLine(eol.Add(-50 * day)); line[1].Style != view.StyleWarning {
		t.Errorf("50 days: style %v, want warning", line[1].Style)
	}

	// Support runs out within the critical window.
	if line := s.eolLine(eol.Add(-10 * day)); line[1].Style != view.StyleCritical {
		t.Errorf("10 days: style %v, want critical", line[1].Style)
	}

	// Support has ended: critical, with the days that passed.
	past := s.eolLine(eol.Add(10 * day))
	if past[1].Style != view.StyleCritical || past[0].Text != "✗ " {
		t.Errorf("past line = %+v", past)
	}
	if !strings.Contains(strings.Join(spanTexts(past), ""), "Support ended 1 June 2027 (10 days ago).") {
		t.Errorf("past line = %q", strings.Join(spanTexts(past), ""))
	}

	// An unknown support end stays faint.
	s.eolKnown = false
	line := s.eolLine(time.Now())
	if line[0].Style != view.StyleFaint || !strings.Contains(line[0].Text, "unknown") {
		t.Errorf("unknown line = %+v", line)
	}
}

func TestSystemUpdatesLine(t *testing.T) {
	s := NewSystem(errRunner{}, nil)

	// One package keeps the singular form.
	s.updates = []sys.PackageUpdate{{Name: "bash", Version: "5.2-2"}}
	line := s.updatesLine()
	if !strings.Contains(strings.Join(spanTexts(line), ""), "1 package can be upgraded.") {
		t.Errorf("singular line = %q", strings.Join(spanTexts(line), ""))
	}

	// A failed apt read stays faint: the count is unknown, not zero.
	s.updates = nil
	s.updatesErr = errors.New("apt missing")
	if line := s.updatesLine(); line[0].Style != view.StyleFaint {
		t.Errorf("error line style = %v, want faint", line[0].Style)
	}
}

func TestSystemScrollsToCursor(t *testing.T) {
	services := make([]string, 20)
	for i := range services {
		services[i] = fmt.Sprintf("svc%02d.service", i)
	}
	s := NewSystem(errRunner{}, nil)
	s.Update(systemLoaded{
		info:    sys.OSInfo{ID: "debian", VersionID: "12"},
		restart: sys.RestartCheck{Services: services, ServicesKnown: true},
	})

	// A small pane shows the head plus a few rows.
	frame := s.View(40, 11)
	joined := frameText(frame)
	if !strings.Contains(joined, "svc00") || strings.Contains(joined, "svc05") {
		t.Errorf("top view = %q", joined)
	}

	// Move to the last row: the view scrolls with the cursor.
	for range 19 {
		s.Update(Input{Kind: InputDown})
	}
	joined = frameText(s.View(40, 11))
	if !strings.Contains(joined, "svc19") || strings.Contains(joined, "svc00") {
		t.Errorf("bottom view = %q", joined)
	}

	// Move back to the first row: the view scrolls up again.
	for range 19 {
		s.Update(Input{Kind: InputUp})
	}
	joined = frameText(s.View(40, 11))
	if !strings.Contains(joined, "svc00") {
		t.Errorf("top view after scrolling up = %q", joined)
	}
}

// spanTexts returns the texts of the spans of one line.
func spanTexts(line view.Line) []string {
	texts := make([]string, len(line))
	for i, span := range line {
		texts[i] = span.Text
	}
	return texts
}
