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

// servicesListFixture holds one line per state class: a failed unit, a
// running one, an exited oneshot, a stopped one, and a unit that is
// named but not installed.
const servicesListFixture = `  UNIT                     LOAD      ACTIVE   SUB     DESCRIPTION
  nginx.service            loaded    failed   failed  A high performance web server
  ssh.service              loaded    active   running OpenBSD Secure Shell server
  cron.service             loaded    active   running Regular background daemon
  getty@tty1.service       loaded    inactive dead    Getty on tty1
  dbus.service             loaded    active   exited  D-Bus System Message Bus
  ghost.service            not-found inactive dead   A unit that is not installed
`

// serviceFactsFixture is the systemctl show output of the failed
// nginx unit.
const serviceFactsFixture = `LoadState=loaded
ActiveState=failed
SubState=failed
MainPID=812
MemoryCurrent=5242880
`

func TestServicesCommand(t *testing.T) {
	want := []string{
		"systemctl", "list-units", "--type=service", "--all",
		"--no-pager", "--plain", "--no-legend",
	}
	if got := ServicesCommand(); !slices.Equal(got, want) {
		t.Errorf("command = %v, want %v", got, want)
	}
}

func TestServiceFactsCommand(t *testing.T) {
	want := []string{
		"systemctl", "show", "ssh.service", "--no-pager",
		"-p", "LoadState",
		"-p", "ActiveState",
		"-p", "SubState",
		"-p", "MainPID",
		"-p", "MemoryCurrent",
	}
	if got := ServiceFactsCommand("ssh.service"); !slices.Equal(got, want) {
		t.Errorf("command = %v, want %v", got, want)
	}
}

func TestParseServices(t *testing.T) {
	services := ParseServices(servicesListFixture)
	if len(services) != 5 {
		t.Fatalf("got %d services, want 5", len(services))
	}
	wantOrder := []string{
		"nginx.service",                               // failed first
		"cron.service", "dbus.service", "ssh.service", // then running, by name
		"getty@tty1.service", // stopped last
	}
	for i, want := range wantOrder {
		if services[i].Unit != want {
			t.Errorf("service %d = %q, want %q", i, services[i].Unit, want)
		}
	}
	if services[0].State != ServiceFailed || services[0].Sub != "failed" {
		t.Errorf("nginx = %+v, want failed", services[0])
	}
	if services[1].Description != "Regular background daemon" {
		t.Errorf("cron description = %q", services[1].Description)
	}
	if services[2].State != ServiceRunning {
		t.Errorf("dbus = %+v, want running (an exited oneshot is active)", services[2])
	}
	if services[4].State != ServiceStopped {
		t.Errorf("getty = %+v, want stopped", services[4])
	}
}

func TestParseServicesBullet(t *testing.T) {
	// A listing made for a terminal puts a failure bullet in front of
	// the unit name.
	services := ParseServices("● nginx.service loaded failed failed A web server\n")
	if len(services) != 1 || services[0].Unit != "nginx.service" {
		t.Fatalf("services = %+v, want the bulleted unit", services)
	}
}

func TestParseServicesBroken(t *testing.T) {
	for name, in := range map[string]string{
		"empty":     "",
		"junk":      "not a service line\n\n\n",
		"header":    "UNIT LOAD ACTIVE SUB DESCRIPTION\n",
		"short":     "ssh.service loaded active\n",
		"not unit":  "ssh.socket loaded active running OpenSSH socket\n",
		"not found": "ghost.service not-found inactive dead Missing unit\n",
	} {
		if got := ParseServices(in); len(got) != 0 {
			t.Errorf("%s: parsed %+v, want nothing", name, got)
		}
	}
}

func TestParseServicesCap(t *testing.T) {
	var b strings.Builder
	for i := range ServicesLimit + 5 {
		fmt.Fprintf(&b, "unit-%03d.service loaded active running A service\n", i)
	}
	if got := len(ParseServices(b.String())); got != ServicesLimit {
		t.Errorf("parsed %d services, want the cap %d", got, ServicesLimit)
	}
}

func TestReadServices(t *testing.T) {
	run := &fakeRunner{out: servicesListFixture}
	read := ReadServices(context.Background(), run)
	if read.Err != nil || read.Missing {
		t.Fatalf("read = %+v, want a clean read", read)
	}
	if len(read.Services) != 5 {
		t.Errorf("got %d services, want 5", len(read.Services))
	}
	if len(run.commands) != 1 || run.commands[0] != "systemctl list-units --type=service --all --no-pager --plain --no-legend" {
		t.Errorf("commands = %v", run.commands)
	}
}

func TestReadServicesError(t *testing.T) {
	run := &fakeRunner{err: errors.New("exit status 1")}
	read := ReadServices(context.Background(), run)
	if read.Err == nil || read.Missing {
		t.Errorf("read = %+v, want a plain error", read)
	}
}

func TestReadServicesMissing(t *testing.T) {
	run := &fakeRunner{err: fmt.Errorf("run systemctl: %w", exec.ErrNotFound)}
	read := ReadServices(context.Background(), run)
	if !read.Missing {
		t.Errorf("read = %+v, want the missing flag", read)
	}
}

func TestParseServiceFacts(t *testing.T) {
	facts := ParseServiceFacts(serviceFactsFixture)
	want := ServiceFacts{
		LoadState:   "loaded",
		ActiveState: "failed",
		SubState:    "failed",
		MainPID:     812,
		MemoryBytes: 5242880,
	}
	if facts != want {
		t.Errorf("facts = %+v, want %+v", facts, want)
	}
}

func TestParseServiceFactsUnset(t *testing.T) {
	facts := ParseServiceFacts(`LoadState=loaded
ActiveState=active
SubState=running
MainPID=0
MemoryCurrent=[not set]
Bogus=value
broken line
`)
	if facts.MemoryBytes != -1 {
		t.Errorf("memory = %d, want -1 for an unset value", facts.MemoryBytes)
	}
	if facts.MainPID != 0 {
		t.Errorf("main pid = %d, want 0", facts.MainPID)
	}
	if facts.ActiveState != "active" || facts.SubState != "running" {
		t.Errorf("facts = %+v, want the state fields", facts)
	}
}

func TestReadServiceFacts(t *testing.T) {
	run := &fakeRunner{out: serviceFactsFixture}
	read := ReadServiceFacts(context.Background(), run, "nginx.service")
	if read.Err != nil || read.Missing {
		t.Fatalf("read = %+v, want a clean read", read)
	}
	if read.Facts.MainPID != 812 {
		t.Errorf("facts = %+v, want the main pid", read.Facts)
	}
	want := "systemctl show nginx.service --no-pager -p LoadState -p ActiveState -p SubState -p MainPID -p MemoryCurrent"
	if len(run.commands) != 1 || run.commands[0] != want {
		t.Errorf("commands = %v, want %q", run.commands, want)
	}
}

func TestReadServiceFactsMissing(t *testing.T) {
	run := &fakeRunner{err: fmt.Errorf("run systemctl: %w", exec.ErrNotFound)}
	read := ReadServiceFacts(context.Background(), run, "ssh.service")
	if !read.Missing {
		t.Errorf("read = %+v, want the missing flag", read)
	}
}

func TestUnitLogsCommands(t *testing.T) {
	want := []string{
		"journalctl", "--no-pager", "-q", "-o", "short-iso",
		"-u", "nginx.service", "-n", "200",
	}
	if got := UnitLogsCommand("nginx.service", UnitLogsLines); !slices.Equal(got, want) {
		t.Errorf("read command = %v, want %v", got, want)
	}
	follow := []string{
		"journalctl", "--no-pager", "-q", "-o", "short-iso",
		"-u", "nginx.service", "-n", "0", "-f",
	}
	if got := UnitLogsFollowCommand("nginx.service"); !slices.Equal(got, follow) {
		t.Errorf("follow command = %v, want %v", got, follow)
	}
}

func TestReadUnitLogs(t *testing.T) {
	run := &fakeRunner{out: `2026-11-30T09:00:00+0000 host nginx[812]: bind() failed
2026-11-30T09:00:01+0000 host nginx[812]: giving up
`}
	read := ReadUnitLogs(context.Background(), run, "nginx.service")
	if read.Err != nil || read.Missing {
		t.Fatalf("read = %+v, want a clean read", read)
	}
	if len(read.Lines) != 2 {
		t.Errorf("got %d lines, want 2", len(read.Lines))
	}
	if len(run.commands) != 1 {
		t.Errorf("commands = %v, want one read and no access probe", run.commands)
	}
}

func TestReadUnitLogsEmptyProbesAccess(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"journalctl --no-pager -q -o short-iso -u nginx.service -n 200": {out: "\n"},
		"journalctl --no-pager -q -o short-iso -n 1 _PID=1":             {out: ""},
	}}
	read := ReadUnitLogs(context.Background(), run, "nginx.service")
	if len(read.Lines) != 0 {
		t.Fatalf("lines = %v, want none", read.Lines)
	}
	if read.Access != JournalAccessLimited {
		t.Errorf("access = %d, want limited", read.Access)
	}
	if len(run.commands) != 2 {
		t.Errorf("commands = %v, want the read and the probe", run.commands)
	}
}

func TestReadUnitLogsMissing(t *testing.T) {
	run := &fakeRunner{err: fmt.Errorf("run journalctl: %w", exec.ErrNotFound)}
	read := ReadUnitLogs(context.Background(), run, "ssh.service")
	if !read.Missing {
		t.Errorf("read = %+v, want the missing flag", read)
	}
}

func TestParseLogLines(t *testing.T) {
	out := "\x1b[0;1;31mred\x1b[0m line\r\n\n  indented\n"
	lines := ParseLogLines(out)
	want := []string{"red line", "  indented"}
	if !slices.Equal(lines, want) {
		t.Errorf("lines = %q, want %q", lines, want)
	}
}

func TestFollowRunnerHasNoTimeout(t *testing.T) {
	// The follow runner runs like any other runner when the command
	// ends on its own; the missing timeout only matters for a stream.
	if _, err := NewFollowRunner().Run(context.Background(), "echo", "minitower"); err != nil {
		t.Fatalf("follow run: %v", err)
	}
}

func TestFollowRunnerStopsOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := NewFollowRunner().Stream(ctx, func(string) {}, "echo", "minitower")
	if err == nil {
		t.Error("a canceled follow should end with an error")
	}
}
