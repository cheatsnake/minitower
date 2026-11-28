package screens

import (
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/cheatsnake/minitower/internal/sys"
	"github.com/cheatsnake/minitower/internal/view"
)

// The fail2ban fixtures: the sshd jail bans two hosts and watches the
// systemd journal; the recidive jail watches a log file and bans none.
const fail2banStatusFixture = "Status\n" +
	"|- Number of jail:\t2\n" +
	"`- Jail list:\tsshd, recidive\n"

const fail2banSSHDFixture = "Status for the jail: sshd\n" +
	"|- Filter\n" +
	"|  |- Currently failed:\t6\n" +
	"|  |- Total failed:\t1234\n" +
	"|  `- Journal matches:\t_SYSTEMD_UNIT=ssh.service + _COMM=sshd\n" +
	"`- Actions\n" +
	"   |- Currently banned:\t2\n" +
	"   |- Total banned:\t345\n" +
	"   `- Banned IP list:\t198.51.100.7 203.0.113.9\n"

const fail2banRecidiveFixture = "Status for the jail: recidive\n" +
	"|- Filter\n" +
	"|  |- Currently failed:\t0\n" +
	"|  |- Total failed:\t40\n" +
	"|  `- File list:\t/var/log/fail2ban.log\n" +
	"`- Actions\n" +
	"   |- Currently banned:\t0\n" +
	"   |- Total banned:\t2\n" +
	"   `- Banned IP list:\t\n"

// fail2banRunner answers every read of the fail2ban screen.
func fail2banRunner() *stubRunner {
	return &stubRunner{answers: map[string]stubResult{
		"fail2ban-client status":          {out: fail2banStatusFixture},
		"fail2ban-client status sshd":     {out: fail2banSSHDFixture},
		"fail2ban-client status recidive": {out: fail2banRecidiveFixture},
	}}
}

// loadedFail2ban returns a screen with the fixture read applied.
func loadedFail2ban(t *testing.T, act sys.Streamer) *Fail2ban {
	t.Helper()
	f := NewFail2ban(fail2banRunner(), act)
	f.Update(f.Init()())
	return f
}

// runFail2banWindow starts the pending command, feeds every event
// back, and runs the reload that follows the end.
func runFail2banWindow(t *testing.T, f *Fail2ban) {
	t.Helper()
	window, ok := f.ActionView()
	if !ok || window.State != ActionPending {
		t.Fatalf("window = %+v, want a pending one", window)
	}
	_, cmd := f.Update(Input{Kind: InputSelect})
	if cmd == nil {
		t.Fatal("enter on a pending window should start the command")
	}
	for range 1000 {
		msg, ok := cmd().(actionEventMsg)
		if !ok {
			t.Fatalf("the stream produced %T, want actionEventMsg", msg)
		}
		_, next := f.Update(msg)
		if msg.event.Done {
			if next != nil {
				f.Update(next())
			}
			return
		}
		if next == nil {
			t.Fatal("the stream stopped before its end")
		}
		cmd = next
	}
}

func TestFail2banInitLoads(t *testing.T) {
	f := NewFail2ban(fail2banRunner(), nil)
	msg := f.Init()()
	loaded, ok := msg.(fail2banLoaded)
	if !ok {
		t.Fatalf("Init produced %T, want fail2banLoaded", msg)
	}
	if loaded.read.State != sys.Fail2banActive || loaded.read.JailsErr != nil {
		t.Fatalf("read = %+v, want an active server", loaded.read)
	}
	if len(loaded.read.Jails) != 2 {
		t.Fatalf("jails = %d, want 2", len(loaded.read.Jails))
	}
	sshd := loaded.read.Jails[0]
	if sshd.Name != "sshd" || sshd.NowBanned != 2 || sshd.TotalBanned != 345 {
		t.Errorf("sshd jail = %+v", sshd)
	}
	if len(sshd.Banned) != 2 {
		t.Errorf("sshd bans = %v, want two hosts", sshd.Banned)
	}
}

func TestFail2banTableView(t *testing.T) {
	f := loadedFail2ban(t, nil)
	f.Update(Focus{On: true})
	frame := f.View(80, 24)
	joined := frameText(frame)
	for _, want := range []string{
		"JAIL", "BANNED", "TOTAL", "FAILED",
		"sshd", "2", "345", "6",
		"recidive", "2", "0",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("view lost %q: %q", want, joined)
		}
	}
	// A running service shows no success line.
	if strings.Contains(joined, "fail2ban is active") {
		t.Errorf("view kept the fail2ban success line: %q", joined)
	}

	// The focused pane paints the cursor row as a bar.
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

func TestFail2banDetail(t *testing.T) {
	f := loadedFail2ban(t, nil)
	f.Update(Input{Kind: InputSelect})
	if f.mode != fail2banDetail {
		t.Fatalf("mode = %d after enter, want the detail page", f.mode)
	}
	joined := frameText(f.View(80, 24))
	for _, want := range []string{
		"Jail sshd",
		"Journal", "_SYSTEMD_UNIT=ssh.service + _COMM=sshd",
		"6 now, 1234 total",
		"2 now, 345 total",
		"Banned hosts (2)",
		"198.51.100.7", "203.0.113.9",
		"Ban a host",
		"Unban all hosts (2)",
		"esc back",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("detail lost %q: %q", want, joined)
		}
	}

	// Esc goes back to the table.
	f.Update(Input{Kind: InputBack})
	if f.mode != fail2banTable {
		t.Errorf("mode = %d after esc, want the table", f.mode)
	}
}

func TestFail2banUnbanHost(t *testing.T) {
	stream := &streamStub{lines: []string{"Unbanned"}}
	f := loadedFail2ban(t, stream)
	f.Update(Input{Kind: InputSelect}) // open the detail page
	f.Update(Input{Kind: InputSelect}) // the first banned host

	window, ok := f.ActionView()
	if !ok || window.State != ActionPending {
		t.Fatalf("window = %+v, want pending", window)
	}
	if window.Title != "Unban host 198.51.100.7 from jail sshd" {
		t.Errorf("title = %q", window.Title)
	}
	if window.Command != "fail2ban-client set sshd unbanip 198.51.100.7" {
		t.Errorf("command = %q", window.Command)
	}

	runFail2banWindow(t, f)
	if len(stream.commands) != 1 || stream.commands[0] != "fail2ban-client set sshd unbanip 198.51.100.7" {
		t.Errorf("stream commands = %v", stream.commands)
	}
	window, ok = f.ActionView()
	if !ok || window.State != ActionDone {
		t.Fatalf("window = %+v, want done", window)
	}
	if f.mode != fail2banDetail {
		t.Errorf("mode = %d after the action, want the detail page", f.mode)
	}
	joined := frameText(f.View(80, 24))
	if !strings.Contains(joined, "Host 198.51.100.7 is unbanned from jail sshd.") {
		t.Errorf("view lost the result note: %q", joined)
	}

	// Enter closes the finished window and keeps the note.
	f.Update(Input{Kind: InputSelect})
	if _, ok := f.ActionView(); ok {
		t.Error("enter should close the finished window")
	}
	if !strings.Contains(frameText(f.View(80, 24)), "Host 198.51.100.7 is unbanned from jail sshd.") {
		t.Error("closing the window should keep the note")
	}
}

func TestFail2banUnbanAll(t *testing.T) {
	stream := &streamStub{}
	f := loadedFail2ban(t, stream)
	f.Update(Input{Kind: InputSelect}) // open the detail page

	// Two banned hosts come first: the third row is "Ban a host", the
	// fourth one is the unban all action.
	for range 3 {
		f.Update(Input{Kind: InputDown})
	}
	f.Update(Input{Kind: InputSelect})
	window, ok := f.ActionView()
	if !ok || window.State != ActionPending {
		t.Fatalf("window = %+v, want pending", window)
	}
	if window.Title != "Unban 2 hosts from jail sshd" {
		t.Errorf("title = %q", window.Title)
	}
	if window.Command != "fail2ban-client set sshd unbanip 198.51.100.7 203.0.113.9" {
		t.Errorf("command = %q", window.Command)
	}

	runFail2banWindow(t, f)
	if len(stream.commands) != 1 ||
		stream.commands[0] != "fail2ban-client set sshd unbanip 198.51.100.7 203.0.113.9" {
		t.Errorf("stream commands = %v", stream.commands)
	}
	if !strings.Contains(frameText(f.View(80, 24)), "2 hosts unbanned from jail sshd.") {
		t.Errorf("view lost the result note: %q", frameText(f.View(80, 24)))
	}
}

func TestFail2banBanHost(t *testing.T) {
	stream := &streamStub{}
	f := loadedFail2ban(t, stream)
	f.Update(Input{Kind: InputSelect}) // open the detail page

	// The two banned hosts come first: the third row opens the input.
	for range 2 {
		f.Update(Input{Kind: InputDown})
	}
	f.Update(Input{Kind: InputSelect})
	if !f.banning {
		t.Fatal("enter on Ban a host should open the input line")
	}

	for _, r := range "203.0.113.7" {
		f.Update(Input{Kind: InputRune, Rune: r})
	}
	f.Update(Input{Kind: InputBackspace})
	f.Update(Input{Kind: InputRune, Rune: '9'})
	joined := frameText(f.View(80, 24))
	if !strings.Contains(joined, "Host to ban:") || !strings.Contains(joined, "203.0.113.9") {
		t.Errorf("input line = %q, want the typed host", joined)
	}

	f.Update(Input{Kind: InputSelect})
	if f.banning {
		t.Error("a valid host should close the input line")
	}
	window, ok := f.ActionView()
	if !ok || window.State != ActionPending {
		t.Fatalf("window = %+v, want pending", window)
	}
	if window.Title != "Ban host 203.0.113.9 in jail sshd" {
		t.Errorf("title = %q", window.Title)
	}
	if window.Command != "fail2ban-client set sshd banip 203.0.113.9" {
		t.Errorf("command = %q", window.Command)
	}

	runFail2banWindow(t, f)
	if len(stream.commands) != 1 || stream.commands[0] != "fail2ban-client set sshd banip 203.0.113.9" {
		t.Errorf("stream commands = %v", stream.commands)
	}
	if !strings.Contains(frameText(f.View(80, 24)), "Host 203.0.113.9 is banned in jail sshd.") {
		t.Errorf("view lost the result note: %q", frameText(f.View(80, 24)))
	}
}

func TestFail2banBanInputValidation(t *testing.T) {
	f := loadedFail2ban(t, nil)
	f.Update(Input{Kind: InputSelect}) // open the detail page
	f.Update(Input{Kind: InputDown})
	f.Update(Input{Kind: InputDown})
	f.Update(Input{Kind: InputSelect}) // "Ban a host"

	for _, r := range "999.1.1.1" {
		f.Update(Input{Kind: InputRune, Rune: r})
	}
	f.Update(Input{Kind: InputSelect})
	if !f.banning {
		t.Error("an invalid host should keep the input line open")
	}
	if _, ok := f.ActionView(); ok {
		t.Error("an invalid host should not open a command window")
	}
	joined := frameText(f.View(80, 24))
	if !strings.Contains(joined, "Enter an IP address, like 203.0.113.7.") {
		t.Errorf("view lost the input warning: %q", joined)
	}

	// Esc drops the input line.
	f.Update(Input{Kind: InputBack})
	if f.banning || f.banIP != "" {
		t.Errorf("esc should close the input line: banning %v, ip %q", f.banning, f.banIP)
	}
}

func TestFail2banActionFailure(t *testing.T) {
	stream := &streamStub{err: errors.New("exit status 1")}
	f := loadedFail2ban(t, stream)
	f.Update(Input{Kind: InputSelect})
	f.Update(Input{Kind: InputSelect})
	runFail2banWindow(t, f)
	joined := frameText(f.View(80, 24))
	if !strings.Contains(joined, "Unban failed: exit status 1") {
		t.Errorf("view lost the failure note: %q", joined)
	}
}

func TestFail2banViewStates(t *testing.T) {
	f := NewFail2ban(errRunner{}, nil)
	frame := f.View(40, 10)
	if len(frame.Lines) != 1 || frame.Lines[0][0].Style != view.StyleFaint {
		t.Fatalf("loading view = %+v", frame)
	}

	// A missing command is the not-installed state.
	f = NewFail2ban(&stubRunner{answers: map[string]stubResult{
		"fail2ban-client status": {err: fmt.Errorf("run fail2ban-client: %w", exec.ErrNotFound)},
	}}, nil)
	f.Update(f.Init()())
	joined := frameText(f.View(40, 10))
	if !strings.Contains(joined, "fail2ban is not installed.") {
		t.Errorf("missing view = %q", joined)
	}
	if !strings.Contains(joined, "apt install fail2ban") {
		t.Errorf("missing view lost the hint: %q", joined)
	}

	// A stopped service says so.
	f = NewFail2ban(&stubRunner{answers: map[string]stubResult{
		"fail2ban-client status":       {err: errors.New("run fail2ban-client: exit status 1")},
		"systemctl is-active fail2ban": {out: "inactive\n", err: errors.New("exit status 3")},
	}}, nil)
	f.Update(f.Init()())
	joined = frameText(f.View(40, 10))
	if !strings.Contains(joined, "fail2ban is not running.") {
		t.Errorf("inactive view = %q", joined)
	}
	if !strings.Contains(joined, "systemctl start fail2ban") {
		t.Errorf("inactive view lost the hint: %q", joined)
	}

	// A server that runs but refuses its client keeps the state and
	// reports the jail error.
	f = NewFail2ban(&stubRunner{answers: map[string]stubResult{
		"fail2ban-client status":       {err: errors.New("run fail2ban-client: exit status 1")},
		"systemctl is-active fail2ban": {out: "active\n"},
	}}, nil)
	f.Update(f.Init()())
	joined = frameText(f.View(40, 10))
	for _, want := range []string{"Cannot read the jails.", "Press r to try again."} {
		if !strings.Contains(joined, want) {
			t.Errorf("refused view lost %q: %q", want, joined)
		}
	}
	if strings.Contains(joined, "fail2ban is active") {
		t.Errorf("refused view kept the success line: %q", joined)
	}

	// A server without jails says so.
	f = NewFail2ban(&stubRunner{answers: map[string]stubResult{
		"fail2ban-client status": {out: "Status\n|- Number of jail:\t0\n`- Jail list:\t\n"},
	}}, nil)
	f.Update(f.Init()())
	joined = frameText(f.View(40, 10))
	if !strings.Contains(joined, "No jails are enabled.") {
		t.Errorf("empty view = %q", joined)
	}

	// A jail whose status failed keeps its name and shows unknown
	// counts.
	f = NewFail2ban(&stubRunner{answers: map[string]stubResult{
		"fail2ban-client status": {out: fail2banStatusFixture},
		// The sshd status has no answer: the read fails.
		"fail2ban-client status recidive": {out: fail2banRecidiveFixture},
	}}, nil)
	f.Update(f.Init()())
	joined = frameText(f.View(80, 24))
	if !strings.Contains(joined, "sshd") || !strings.Contains(joined, "?") {
		t.Errorf("broken jail view = %q, want the name and unknown counts", joined)
	}
	f.Update(Input{Kind: InputSelect})
	joined = frameText(f.View(80, 24))
	if !strings.Contains(joined, "Cannot read this jail.") {
		t.Errorf("broken jail detail = %q", joined)
	}
}

func TestFail2banRefresh(t *testing.T) {
	f := loadedFail2ban(t, nil)
	if _, cmd := f.Update(Input{Kind: InputRefresh}); cmd == nil {
		t.Error("r should start a new load")
	}
	if _, cmd := f.Update(Tick{At: f.refreshed.Add(10 * time.Second)}); cmd != nil {
		t.Error("a tick inside the interval should not reload")
	}
	if _, cmd := f.Update(Tick{At: f.refreshed.Add(fail2banRefreshEvery + time.Second)}); cmd == nil {
		t.Error("a tick after the interval should reload")
	}
}

func TestFail2banBusy(t *testing.T) {
	f := loadedFail2ban(t, &streamStub{})
	f.Update(Input{Kind: InputSelect}) // open the detail page
	f.Update(Input{Kind: InputSelect}) // pending unban
	f.Update(Input{Kind: InputSelect}) // running
	if !f.Busy() {
		t.Fatal("a running command should report busy")
	}
	if _, cmd := f.Update(Tick{At: f.refreshed.Add(time.Hour)}); cmd != nil {
		t.Error("a tick while a command runs should not reload")
	}
}
