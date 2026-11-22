// Package sys reads the state of the system. Every read goes through a
// Runner, so tests can replay canned command output.
package sys

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"time"
)

// CommandTimeout bounds every command run.
const CommandTimeout = 5 * time.Second

// Runner runs a command and returns its standard output.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) (string, error)
}

// OSRunner runs commands on the host with os/exec.
type OSRunner struct{}

// NewOSRunner returns the runner for the host system.
func NewOSRunner() *OSRunner { return &OSRunner{} }

// Run implements Runner. A command that runs longer than
// CommandTimeout is stopped.
func (OSRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, CommandTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return stdout.String(), fmt.Errorf("run %s: %w", name, err)
	}
	return stdout.String(), nil
}
