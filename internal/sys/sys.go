// Package sys reads the state of the system. Every read goes through a
// Runner, so tests can replay canned command output.
package sys

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// CommandTimeout bounds every read command run.
const CommandTimeout = 5 * time.Second

// ActionTimeout bounds every action command run. An upgrade can take
// minutes on a slow server, so actions get far more time than reads.
const ActionTimeout = 10 * time.Minute

// Runner runs a command and returns its standard output.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

// Streamer runs a command and reports its merged output line by line
// while the command runs. The caller sees the command as a terminal
// would: the lines arrive in print order, and the last one tells why
// the command failed.
type Streamer interface {
	Stream(ctx context.Context, out func(line string), name string, args ...string) error
}

// InputStreamer is a Streamer that can feed hidden input to a command,
// such as a password for chpasswd or a public key for an append. The
// input never appears in the command line, so the command window can
// show the command without showing a secret.
type InputStreamer interface {
	Streamer
	StreamInput(ctx context.Context, input string, out func(line string), name string, args ...string) error
}

// OSRunner runs commands on the host with os/exec.
type OSRunner struct {
	timeout time.Duration
	action  bool // action commands: long timeout, stderr kept, no prompts
}

// NewOSRunner returns the runner for host reads.
func NewOSRunner() *OSRunner { return &OSRunner{timeout: CommandTimeout} }

// NewActionRunner returns the runner for commands that change the
// system. It waits far longer than a read, keeps stderr with stdout,
// so a failed action can show the reason the command printed, and
// answers every question itself: apt must never wait for input that
// a screen cannot give.
func NewActionRunner() *OSRunner {
	return &OSRunner{timeout: ActionTimeout, action: true}
}

// NewFollowRunner returns the runner for live log streams. It has no
// timeout: a follow runs until the caller cancels its context.
func NewFollowRunner() *OSRunner { return &OSRunner{} }

// withTimeout bounds one run. A runner without a timeout, the follow
// runner, keeps the context as given.
func (r OSRunner) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if r.timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, r.timeout)
}

// Run implements Runner. A command that runs longer than the timeout
// of the runner is stopped.
func (r OSRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := r.withTimeout(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var out bytes.Buffer
	cmd.Stdout = &out
	if r.action {
		cmd.Stderr = &out
		cmd.Env = actionEnv()
	} else {
		cmd.Stderr = io.Discard
	}
	if err := cmd.Run(); err != nil {
		return out.String(), fmt.Errorf("run %s: %w", name, err)
	}
	return out.String(), nil
}

// Stream implements Streamer. It is the path of the commands that
// change the system: the output of stdout and stderr arrives as one
// stream, line by line, while the command runs.
func (r OSRunner) Stream(ctx context.Context, out func(line string), name string, args ...string) error {
	return r.stream(ctx, "", out, name, args...)
}

// StreamInput implements InputStreamer. The command reads input on its
// standard input; the input stays out of the command line and out of
// the output stream.
func (r OSRunner) StreamInput(ctx context.Context, input string, out func(line string), name string, args ...string) error {
	return r.stream(ctx, input, out, name, args...)
}

// stream runs one command with an optional hidden input and sends its
// merged output to out.
func (r OSRunner) stream(ctx context.Context, input string, out func(line string), name string, args ...string) error {
	ctx, cancel := r.withTimeout(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Env = actionEnv()
	if input != "" {
		cmd.Stdin = strings.NewReader(input)
	}
	lines := &lineWriter{out: out}
	cmd.Stdout = lines
	cmd.Stderr = lines // the same writer: os/exec feeds both to one pipe
	err := cmd.Run()
	lines.flush()
	if err != nil {
		return fmt.Errorf("run %s: %w", name, err)
	}
	return nil
}

// actionEnv returns the environment of a command that changes the
// system. The command never waits for an answer: the default one wins.
func actionEnv() []string {
	return append(os.Environ(),
		"DEBIAN_FRONTEND=noninteractive",
		"LC_ALL=C",
	)
}

// lineWriter splits written output into lines and sends each one out.
// A carriage return redraws the line, so a progress line keeps only
// its last version.
type lineWriter struct {
	out func(line string)
	buf []byte
}

// Write implements io.Writer.
func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		w.out(cleanOutputLine(string(w.buf[:i])))
		w.buf = w.buf[i+1:]
	}
	return len(p), nil
}

// flush sends the last unfinished line, if any.
func (w *lineWriter) flush() {
	if len(w.buf) > 0 {
		w.out(cleanOutputLine(string(w.buf)))
		w.buf = nil
	}
}

// cleanOutputLine drops the carriage returns of a progress line and
// keeps its last redraw.
func cleanOutputLine(line string) string {
	line = strings.TrimSuffix(line, "\r")
	if i := strings.LastIndexByte(line, '\r'); i >= 0 {
		return line[i+1:]
	}
	return line
}
