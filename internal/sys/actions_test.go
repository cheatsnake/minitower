package sys

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestUpgradeCommand(t *testing.T) {
	got := UpgradeCommand([]string{"openssl", "curl"})
	want := []string{
		"apt-get", "install", "--yes",
		"-o", "Dpkg::Options::=--force-confdef",
		"-o", "Dpkg::Options::=--force-confold",
		"openssl", "curl",
	}
	if !slices.Equal(got, want) {
		t.Errorf("command = %v, want %v", got, want)
	}
}

func TestRestartCommand(t *testing.T) {
	got := RestartCommand([]string{"ssh.service", "nginx.service"})
	want := []string{"systemctl", "restart", "ssh.service", "nginx.service"}
	if !slices.Equal(got, want) {
		t.Errorf("command = %v, want %v", got, want)
	}
}

func TestStopCommand(t *testing.T) {
	got := StopCommand("nginx.service")
	want := []string{"systemctl", "stop", "nginx.service"}
	if !slices.Equal(got, want) {
		t.Errorf("command = %v, want %v", got, want)
	}
}

// streamStub records every streamed command and replays one canned
// result.
type streamStub struct {
	lines    []string
	err      error
	commands []string
}

// Stream implements Streamer.
func (s *streamStub) Stream(ctx context.Context, out func(string), name string, args ...string) error {
	s.commands = append(s.commands, strings.TrimSpace(name+" "+strings.Join(args, " ")))
	for _, line := range s.lines {
		out(line)
	}
	return s.err
}

func TestStartActionStreams(t *testing.T) {
	stub := &streamStub{lines: []string{"Reading package lists...", "", "Setting up openssl..."}}
	var lines []string
	var done *ActionEvent
	for event := range StartAction(context.Background(), stub, []string{"apt-get", "install", "openssl"}, "") {
		if event.Done {
			e := event
			done = &e
			continue
		}
		lines = append(lines, event.Line)
	}
	if !slices.Equal(stub.commands, []string{"apt-get install openssl"}) {
		t.Errorf("commands = %v", stub.commands)
	}
	if !slices.Equal(lines, stub.lines) {
		t.Errorf("lines = %v, want %v", lines, stub.lines)
	}
	if done == nil || done.Err != nil {
		t.Errorf("end event = %+v, want a clean end", done)
	}
}

// inputStub records the hidden input of every streamed command.
type inputStub struct {
	streamStub
	inputs []string
}

// StreamInput implements InputStreamer.
func (s *inputStub) StreamInput(ctx context.Context, input string, out func(string), name string, args ...string) error {
	s.inputs = append(s.inputs, input)
	return s.Stream(ctx, out, name, args...)
}

func TestStartActionSendsHiddenInput(t *testing.T) {
	stub := &inputStub{streamStub: streamStub{lines: []string{"changed"}}}
	var done ActionEvent
	for event := range StartAction(context.Background(), stub,
		[]string{"chpasswd"}, "alice:secret\n") {
		if event.Done {
			done = event
		}
	}
	if !slices.Equal(stub.inputs, []string{"alice:secret\n"}) {
		t.Errorf("inputs = %q", stub.inputs)
	}
	if done.Err != nil {
		t.Errorf("end event = %+v, want a clean end", done)
	}
}

func TestStartActionInputNeedsAnInputRunner(t *testing.T) {
	// A streamer without input support must report the reason, not
	// drop the password quietly.
	stub := &streamStub{}
	var last ActionEvent
	for event := range StartAction(context.Background(), stub,
		[]string{"chpasswd"}, "alice:secret\n") {
		last = event
	}
	if !last.Done || last.Err == nil {
		t.Errorf("end event = %+v, want a failure", last)
	}
	if len(stub.commands) != 0 {
		t.Errorf("commands = %v, want none", stub.commands)
	}
}

func TestStartActionFailure(t *testing.T) {
	reason := errors.New("run apt-get: exit status 100")
	events := StartAction(context.Background(), &streamStub{
		lines: []string{"E: broken package"},
		err:   reason,
	}, []string{"apt-get", "install", "nope"}, "")

	var last ActionEvent
	count := 0
	for event := range events {
		last = event
		count++
	}
	if count != 2 {
		t.Errorf("events = %d, want the line and the end", count)
	}
	if !last.Done || !errors.Is(last.Err, reason) {
		t.Errorf("end event = %+v, want the failure", last)
	}
}

func TestStartActionMissingRunner(t *testing.T) {
	// A screen without an action runner reports a failure instead of
	// hanging on a stream that never opens.
	var last ActionEvent
	for event := range StartAction(context.Background(), nil, []string{"true"}, "") {
		last = event
	}
	if !last.Done || last.Err == nil {
		t.Errorf("end event = %+v, want a failure", last)
	}
}

func TestOSRunnerStreamsLines(t *testing.T) {
	var lines []string
	err := NewActionRunner().Stream(context.Background(), func(line string) {
		lines = append(lines, line)
	}, "echo", "minitower")
	if err != nil {
		t.Fatalf("stream echo: %v", err)
	}
	if !slices.Equal(lines, []string{"minitower"}) {
		t.Errorf("lines = %v", lines)
	}
}

func TestOSRunnerStreamsFinalLineWithoutNewline(t *testing.T) {
	var lines []string
	err := NewActionRunner().Stream(context.Background(), func(line string) {
		lines = append(lines, line)
	}, "printf", "no newline")
	if err != nil {
		t.Fatalf("stream printf: %v", err)
	}
	if !slices.Equal(lines, []string{"no newline"}) {
		t.Errorf("lines = %v, want the unfinished line flushed", lines)
	}
}

func TestOSRunnerFeedsHiddenInput(t *testing.T) {
	var lines []string
	err := NewActionRunner().StreamInput(context.Background(), "minitower\n", func(line string) {
		lines = append(lines, line)
	}, "cat")
	if err != nil {
		t.Fatalf("stream cat: %v", err)
	}
	if !slices.Equal(lines, []string{"minitower"}) {
		t.Errorf("lines = %v, want the input echoed by cat", lines)
	}
}

func TestCleanOutputLine(t *testing.T) {
	for name, c := range map[string]struct {
		in   string
		want string
	}{
		"plain":     {"done", "done"},
		"crlf":      {"done\r", "done"},
		"progress":  {"10%\r55%\r100%", "100%"},
		"cr inside": {"a\rb", "b"},
	} {
		if got := cleanOutputLine(c.in); got != c.want {
			t.Errorf("%s: cleanOutputLine = %q, want %q", name, got, c.want)
		}
	}
}

func TestInstalledVersion(t *testing.T) {
	for name, c := range map[string]struct {
		line string
		want string
	}{
		"tail present":   {"curl/noble-updates 8.5.0-2ubuntu10 amd64 [upgradable from: 8.5.0-2ubuntu1]", "8.5.0-2ubuntu1"},
		"no tail":        {"curl/noble-updates 8.5.0-2ubuntu10 amd64", ""},
		"unclosed tail":  {"curl/noble-updates 8.5.0-2ubuntu10 amd64 [upgradable from: 8.5.0", ""},
		"empty from":     {"curl/noble-updates 8.5.0-2ubuntu10 amd64 [upgradable from: ]", ""},
		"version spaces": {"pkg/x 2.0 amd64 [upgradable from: 1:2.0-3 build]", "1:2.0-3 build"},
	} {
		if got := installedVersion(c.line); got != c.want {
			t.Errorf("%s: installedVersion = %q, want %q", name, got, c.want)
		}
	}
}

func TestUpdateListsCommand(t *testing.T) {
	argv := UpdateListsCommand()
	if len(argv) != 2 || argv[0] != "apt-get" || argv[1] != "update" {
		t.Fatalf("argv = %v, want a plain apt-get update", argv)
	}
}
