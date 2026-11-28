package checks

import (
	"context"
	"testing"
)

// fakeRunner answers every command with one canned result.
type fakeRunner struct {
	out string
	err error
}

// Run implements sys.Runner.
func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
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
	if !ids["firewall"] {
		t.Error("the firewall issue should be registered")
	}
}
