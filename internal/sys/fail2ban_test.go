package sys

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// fail2banStatusFixture is the server status with two jails.
const fail2banStatusFixture = "Status\n" +
	"|- Number of jail:\t2\n" +
	"`- Jail list:\tsshd, recidive\n"

// fail2banSSHDFixture is a jail with the systemd journal backend.
const fail2banSSHDFixture = "Status for the jail: sshd\n" +
	"|- Filter\n" +
	"|  |- Currently failed:\t6\n" +
	"|  |- Total failed:\t1234\n" +
	"|  `- Journal matches:\t_SYSTEMD_UNIT=ssh.service + _COMM=sshd\n" +
	"`- Actions\n" +
	"   |- Currently banned:\t2\n" +
	"   |- Total banned:\t345\n" +
	"   `- Banned IP list:\t198.51.100.7 203.0.113.9\n"

// fail2banRecidiveFixture is a jail with a log file and no bans.
const fail2banRecidiveFixture = "Status for the jail: recidive\n" +
	"|- Filter\n" +
	"|  |- Currently failed:\t0\n" +
	"|  |- Total failed:\t40\n" +
	"|  `- File list:\t/var/log/fail2ban.log\n" +
	"`- Actions\n" +
	"   |- Currently banned:\t0\n" +
	"   |- Total banned:\t2\n" +
	"   `- Banned IP list:\t\n"

// cannedRunner answers each command with its own output, so one read
// can mix good and broken commands.
type cannedRunner struct {
	answers  map[string]cannedResult
	commands []string
}

// cannedResult is one canned command answer.
type cannedResult struct {
	out string
	err error
}

// Run implements Runner.
func (c *cannedRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
	c.commands = append(c.commands, cmd)
	result, ok := c.answers[cmd]
	if !ok {
		return "", errors.New("no canned answer for " + cmd)
	}
	return result.out, result.err
}

func TestParseFail2banJails(t *testing.T) {
	for name, c := range map[string]struct {
		in   string
		want []string
	}{
		"two jails": {in: fail2banStatusFixture, want: []string{"sshd", "recidive"}},
		"no jails":  {in: "Status\n|- Number of jail:\t0\n`- Jail list:\t\n"},
		"garbage":   {in: "broken line\n"},
		"empty":     {in: ""},
	} {
		if got := ParseFail2banJails(c.in); !slices.Equal(got, c.want) {
			t.Errorf("%s: jails = %v, want %v", name, got, c.want)
		}
	}
}

func TestParseFail2banJail(t *testing.T) {
	jail := ParseFail2banJail(fail2banSSHDFixture)
	if jail.NowFailed != 6 || jail.TotalFailed != 1234 {
		t.Errorf("failed counts = %d now, %d total", jail.NowFailed, jail.TotalFailed)
	}
	if jail.NowBanned != 2 || jail.TotalBanned != 345 {
		t.Errorf("banned counts = %d now, %d total", jail.NowBanned, jail.TotalBanned)
	}
	if want := []string{"198.51.100.7", "203.0.113.9"}; !slices.Equal(jail.Banned, want) {
		t.Errorf("banned = %v, want %v", jail.Banned, want)
	}
	if jail.Journal != "_SYSTEMD_UNIT=ssh.service + _COMM=sshd" {
		t.Errorf("journal = %q", jail.Journal)
	}
	if len(jail.Files) != 0 {
		t.Errorf("files = %v, want none", jail.Files)
	}
}

func TestParseFail2banJailFiles(t *testing.T) {
	jail := ParseFail2banJail(fail2banRecidiveFixture)
	if want := []string{"/var/log/fail2ban.log"}; !slices.Equal(jail.Files, want) {
		t.Errorf("files = %v, want %v", jail.Files, want)
	}
	if len(jail.Banned) != 0 {
		t.Errorf("banned = %v, want none", jail.Banned)
	}
	if jail.NowBanned != 0 || jail.TotalBanned != 2 {
		t.Errorf("banned counts = %d now, %d total", jail.NowBanned, jail.TotalBanned)
	}
}

func TestParseFail2banJailBroken(t *testing.T) {
	// Broken lines and broken numbers are skipped, never fatal.
	jail := ParseFail2banJail("garbage\n" +
		"|- Currently banned:\tmany\n" +
		"|- Total banned:\n" +
		"`- Banned IP list:\t\n")
	if jail.NowBanned != 0 || jail.TotalBanned != 0 {
		t.Errorf("broken counts = %d now, %d total", jail.NowBanned, jail.TotalBanned)
	}
	if len(jail.Banned) != 0 {
		t.Errorf("broken banned list = %v", jail.Banned)
	}
}

func TestReadFail2ban(t *testing.T) {
	run := &cannedRunner{answers: map[string]cannedResult{
		"fail2ban-client status":          {out: fail2banStatusFixture},
		"fail2ban-client status sshd":     {out: fail2banSSHDFixture},
		"fail2ban-client status recidive": {out: fail2banRecidiveFixture},
	}}
	read := ReadFail2ban(context.Background(), run)
	if read.State != Fail2banActive || read.JailsErr != nil {
		t.Fatalf("read = %+v, want an active server", read)
	}
	if len(read.Jails) != 2 {
		t.Fatalf("jails = %d, want 2", len(read.Jails))
	}
	if read.Jails[0].Name != "sshd" || read.Jails[0].NowBanned != 2 {
		t.Errorf("first jail = %+v, want the sshd jail", read.Jails[0])
	}
	if read.Jails[1].Name != "recidive" || read.Jails[1].Err != nil {
		t.Errorf("second jail = %+v, want the recidive jail", read.Jails[1])
	}
}

func TestReadFail2banJailFailureKeepsName(t *testing.T) {
	run := &cannedRunner{answers: map[string]cannedResult{
		"fail2ban-client status":          {out: fail2banStatusFixture},
		"fail2ban-client status recidive": {out: fail2banRecidiveFixture},
		"fail2ban-client status sshd":     {err: errors.New("run fail2ban-client: exit status 1")},
	}}
	read := ReadFail2ban(context.Background(), run)
	if read.State != Fail2banActive || len(read.Jails) != 2 {
		t.Fatalf("read = %+v, want an active server with two jails", read)
	}
	if read.Jails[0].Name != "sshd" || read.Jails[0].Err == nil {
		t.Errorf("sshd jail = %+v, want the read error", read.Jails[0])
	}
	if read.Jails[1].Err != nil {
		t.Errorf("recidive jail = %+v, want a clean read", read.Jails[1])
	}
}

func TestReadFail2banMissing(t *testing.T) {
	run := &cannedRunner{answers: map[string]cannedResult{
		"fail2ban-client status": {err: fmt.Errorf("run fail2ban-client: %w", exec.ErrNotFound)},
	}}
	read := ReadFail2ban(context.Background(), run)
	if read.State != Fail2banMissing {
		t.Errorf("state = %d, want missing", read.State)
	}
}

func TestReadFail2banInactive(t *testing.T) {
	run := &cannedRunner{answers: map[string]cannedResult{
		"fail2ban-client status":       {err: errors.New("run fail2ban-client: exit status 1")},
		"systemctl is-active fail2ban": {out: "inactive\n", err: errors.New("exit status 3")},
	}}
	read := ReadFail2ban(context.Background(), run)
	if read.State != Fail2banInactive {
		t.Errorf("state = %d, want inactive", read.State)
	}
}

func TestReadFail2banActiveButRefused(t *testing.T) {
	// The service runs, but the client cannot use its socket: the
	// jail list fails on its own and keeps the service state.
	run := &cannedRunner{answers: map[string]cannedResult{
		"fail2ban-client status":       {err: errors.New("run fail2ban-client: exit status 1")},
		"systemctl is-active fail2ban": {out: "active\n"},
	}}
	read := ReadFail2ban(context.Background(), run)
	if read.State != Fail2banActive {
		t.Errorf("state = %d, want active", read.State)
	}
	if read.JailsErr == nil {
		t.Error("the jail list should report the client error")
	}
	if len(read.Jails) != 0 {
		t.Errorf("jails = %v, want none", read.Jails)
	}
}

func TestFail2banCommands(t *testing.T) {
	ban := Fail2banBanCommand("sshd", "203.0.113.7")
	if want := []string{"fail2ban-client", "set", "sshd", "banip", "203.0.113.7"}; !slices.Equal(ban, want) {
		t.Errorf("ban command = %v, want %v", ban, want)
	}
	unban := Fail2banUnbanCommand("sshd", []string{"203.0.113.7", "198.51.100.9"})
	want := []string{"fail2ban-client", "set", "sshd", "unbanip", "203.0.113.7", "198.51.100.9"}
	if !slices.Equal(unban, want) {
		t.Errorf("unban command = %v, want %v", unban, want)
	}
}
