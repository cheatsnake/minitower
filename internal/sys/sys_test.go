package sys

import (
	"context"
	"strings"
	"testing"
)

func TestOSRunnerRunsCommand(t *testing.T) {
	out, err := NewOSRunner().Run(context.Background(), "echo", "minitower")
	if err != nil {
		t.Fatalf("run echo: %v", err)
	}
	if strings.TrimSpace(out) != "minitower" {
		t.Errorf("echo output = %q", out)
	}
}

func TestOSRunnerMissingCommand(t *testing.T) {
	if _, err := NewOSRunner().Run(context.Background(), "definitely-not-a-command-xyz"); err == nil {
		t.Error("a missing command should error")
	}
}
