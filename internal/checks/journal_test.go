package checks

import (
	"context"
	"errors"
	"testing"
)

const (
	journaldConfigCmd = "systemd-analyze cat-config systemd/journald.conf"
	journaldDirCmd    = "ls -d /var/log/journal"
)

// journaldRunner answers the config read and the directory probe.
func journaldRunner(config string, dir bool) *fakeRunner {
	answers := map[string]fakeAnswer{
		journaldConfigCmd: {out: config},
		journaldDirCmd:    {out: "/var/log/journal\n"},
	}
	if !dir {
		answers[journaldDirCmd] = fakeAnswer{err: errors.New("exit status 2")}
	}
	return &fakeRunner{answers: answers}
}

func TestDetectJournalSolved(t *testing.T) {
	run := journaldRunner("[Journal]\nStorage=persistent\nSystemMaxUse=500M\n", false)
	finding, err := journal.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the solved state", finding)
	}
	if finding.Details == "" {
		t.Error("the solved finding should tell the state in its details")
	}
}

func TestDetectJournalAutoDirSolved(t *testing.T) {
	// Storage=auto persists when /var/log/journal exists.
	run := journaldRunner("[Journal]\nStorage=auto\nSystemMaxUse=1G\n", true)
	finding, err := journal.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if !finding.Solved {
		t.Errorf("finding = %+v, want the solved state", finding)
	}
}

func TestDetectJournalVolatile(t *testing.T) {
	// The commented defaults mean auto, and without the directory
	// the journal lives in memory.
	run := journaldRunner("#Storage=persistent\n[Journal]\n#SystemMaxUse=\n", false)
	finding, err := journal.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue", finding)
	}
	if finding.Details == "" {
		t.Error("the open finding should tell the state in its details")
	}
}

func TestDetectJournalNoCap(t *testing.T) {
	run := journaldRunner("[Journal]\nStorage=persistent\n", false)
	finding, err := journal.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue without a cap", finding)
	}
}

func TestDetectJournalNone(t *testing.T) {
	run := journaldRunner("[Journal]\nStorage=none\nSystemMaxUse=500M\n", false)
	finding, err := journal.Detect(context.Background(), run)
	if err != nil {
		t.Fatalf("err = %v, want a clean read", err)
	}
	if finding.Solved {
		t.Errorf("finding = %+v, want the open issue: nothing is stored", finding)
	}
}

func TestDetectJournalUnread(t *testing.T) {
	run := &fakeRunner{answers: map[string]fakeAnswer{
		journaldConfigCmd: {err: errors.New("systemd-analyze failed")},
	}}
	if _, err := journal.Detect(context.Background(), run); err == nil {
		t.Fatal("a failed config read should report its own error")
	}
}

func TestJournalIssue(t *testing.T) {
	if journal.Severity != Warning {
		t.Errorf("severity = %v, want warning: lost logs hurt after the fact", journal.Severity)
	}
	if len(journal.Steps) == 0 {
		t.Fatal("the journal issue should have fix steps")
	}
}
