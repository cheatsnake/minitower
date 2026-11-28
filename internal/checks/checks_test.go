package checks

import (
	"context"
	"strings"
	"testing"
)

// fakeAnswer is the canned result of one command.
type fakeAnswer struct {
	out string
	err error
}

// fakeRunner answers every command with one canned result, or with
// the answer of answers when it holds the command.
type fakeRunner struct {
	out     string
	err     error
	answers map[string]fakeAnswer
}

// Run implements sys.Runner.
func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	cmd := strings.TrimSpace(name + " " + strings.Join(args, " "))
	if answer, ok := f.answers[cmd]; ok {
		return answer.out, answer.err
	}
	return f.out, f.err
}

// TestAll guards the registry: every issue is complete, and no two
// issues share an ID.
func TestAll(t *testing.T) {
	ids := make(map[string]bool)
	for _, def := range All {
		if def.ID == "" {
			t.Errorf("an issue has no ID: %+v", def)
		}
		if ids[def.ID] {
			t.Errorf("two issues share the ID %q", def.ID)
		}
		ids[def.ID] = true
		if def.Title == "" {
			t.Errorf("issue %q has no title", def.ID)
		}
		if def.Why == "" {
			t.Errorf("issue %q tells no why", def.ID)
		}
		if def.Detect == nil {
			t.Errorf("issue %q has no Detect", def.ID)
		}
		for _, step := range def.Steps {
			if step.Description == "" {
				t.Errorf("issue %q has a step without a description", def.ID)
			}
		}
	}
	for _, id := range []string{
		"firewall",
		"journal-persistent",
		"time-sync",
		"auto-updates",
		"admin-user",
		"ssh-password",
		"ssh-root-login",
		"fail2ban-sshd",
	} {
		if !ids[id] {
			t.Errorf("the %s issue should be registered", id)
		}
	}
}
