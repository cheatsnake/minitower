package sys

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

const aptListSample = `Listing...
bash/stable 5.2-3+b1 amd64 [upgradable from: 5.2-3]
libssl3/stable-security 3.0.15-1~deb12u1 amd64 [upgradable from: 3.0.13-2]
openssl/jammy-security,jammy-updates 3.0.2-0ubuntu1.15 amd64 [upgradable from: 3.0.2-0ubuntu1.12]
curl/noble-updates 8.5.0-2ubuntu10 amd64 [upgradable from: 8.5.0-2ubuntu1]
broken line
`

func TestParseUpgradable(t *testing.T) {
	updates := ParseUpgradable(aptListSample)
	if len(updates) != 4 {
		t.Fatalf("updates = %v, want four", updates)
	}
	if updates[0].Name != "bash" || updates[0].Version != "5.2-3+b1" || updates[0].Security {
		t.Errorf("bash = %+v", updates[0])
	}
	if updates[0].From != "5.2-3" {
		t.Errorf("bash from = %q, want the installed version", updates[0].From)
	}
	if !updates[1].Security {
		t.Errorf("libssl3 = %+v, a stable-security pocket is a security one", updates[1])
	}
	if updates[2].Name != "openssl" || updates[2].Version != "3.0.2-0ubuntu1.15" ||
		!updates[2].Security {
		t.Errorf("openssl = %+v, any security pocket makes the update security", updates[2])
	}
	if updates[3].Security {
		t.Errorf("curl = %+v, a plain update is not a security one", updates[3])
	}
	if updates[3].From != "8.5.0-2ubuntu1" {
		t.Errorf("curl from = %q", updates[3].From)
	}
}

func TestParseUpgradableEmpty(t *testing.T) {
	for name, out := range map[string]string{
		"empty output": "",
		"banner only":  "Listing...\n",
		"broken lines": "one\nbroken line\n",
	} {
		if got := ParseUpgradable(out); len(got) != 0 {
			t.Errorf("%s: updates = %v, want none", name, got)
		}
	}
}

func TestPendingUpdates(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"apt list --upgradable": {out: aptListSample},
	}}
	updates, err := PendingUpdates(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	if len(updates) != 4 {
		t.Errorf("updates = %v, want four", updates)
	}

	run = &cmdRunner{answers: map[string]cmdResult{
		"apt list --upgradable": {err: errors.New("apt failed")},
	}}
	if _, err := PendingUpdates(context.Background(), run); err == nil {
		t.Error("a failed apt should report an error")
	}
}

const findEpochsSample = `1795597000.0000000000
1795597197.0000000000
broken line

1795596800.5000000000
`

func TestParseEpochs(t *testing.T) {
	when, ok := ParseEpochs(findEpochsSample)
	if !ok || when.Unix() != 1795597197 {
		t.Fatalf("newest = %v, %v, want 1795597197", when, ok)
	}

	// Whole seconds, as stat prints them, work too.
	when, ok = ParseEpochs("1795597196\n")
	if !ok || when.Unix() != 1795597196 {
		t.Fatalf("whole seconds = %v, %v", when, ok)
	}

	// Nothing readable gives no time, never an error.
	for name, out := range map[string]string{
		"empty":    "",
		"garbage":  "one\ntwo\n",
		"fraction": ".5\n",
	} {
		if when, ok := ParseEpochs(out); ok {
			t.Errorf("%s: ParseEpochs = %v, want no time", name, when)
		}
	}
}

func TestListsUpdated(t *testing.T) {
	now := time.Now().Unix()
	stampAnswer := cmdResult{out: fmt.Sprintf("%d\n", now-60)}
	listsAnswer := cmdResult{out: findEpochsSample}

	// Both sources answer: the stamp is newer, so it wins.
	run := &cmdRunner{answers: map[string]cmdResult{
		"stat -c %Y /var/lib/apt/periodic/update-success-stamp":                   stampAnswer,
		"find /var/lib/apt/lists -maxdepth 1 -type f ! -name lock -printf %T@\\n": listsAnswer,
	}}
	when, known, err := ListsUpdated(context.Background(), run)
	if err != nil || !known || when.Unix() != now-60 {
		t.Fatalf("when = %v, known = %v, err = %v", when, known, err)
	}

	// The index files can be newer than the stamp: a mirror change
	// counts as a refresh even without the stamp.
	run = &cmdRunner{answers: map[string]cmdResult{
		"stat -c %Y /var/lib/apt/periodic/update-success-stamp": {
			out: fmt.Sprintf("%d\n", 1795597000),
		},
		"find /var/lib/apt/lists -maxdepth 1 -type f ! -name lock -printf %T@\\n": listsAnswer,
	}}
	when, known, err = ListsUpdated(context.Background(), run)
	if err != nil || !known || when.Unix() != 1795597197 {
		t.Fatalf("when = %v, known = %v, err = %v", when, known, err)
	}

	// The stamp is optional: the file times answer alone.
	run = &cmdRunner{answers: map[string]cmdResult{
		"stat -c %Y /var/lib/apt/periodic/update-success-stamp":                   {err: errors.New("no such file")},
		"find /var/lib/apt/lists -maxdepth 1 -type f ! -name lock -printf %T@\\n": listsAnswer,
	}}
	when, known, err = ListsUpdated(context.Background(), run)
	if err != nil || !known || when.Unix() != 1795597197 {
		t.Fatalf("when = %v, known = %v, err = %v", when, known, err)
	}

	// Nothing answered: the age is unknown, not an error of the read.
	run = &cmdRunner{answers: map[string]cmdResult{
		"stat -c %Y /var/lib/apt/periodic/update-success-stamp":                   {err: errors.New("no such file")},
		"find /var/lib/apt/lists -maxdepth 1 -type f ! -name lock -printf %T@\\n": {},
	}}
	if _, known, err := ListsUpdated(context.Background(), run); err != nil || known {
		t.Fatalf("known = %v, err = %v, want an unknown age without an error", known, err)
	}

	// The find itself broke while the stamp answered: the stamp
	// still tells the age.
	run = &cmdRunner{answers: map[string]cmdResult{
		"stat -c %Y /var/lib/apt/periodic/update-success-stamp":                   stampAnswer,
		"find /var/lib/apt/lists -maxdepth 1 -type f ! -name lock -printf %T@\\n": {err: errors.New("find failed")},
	}}
	when, known, err = ListsUpdated(context.Background(), run)
	if err != nil || !known || when.Unix() != now-60 {
		t.Fatalf("when = %v, known = %v, err = %v, want the stamp alone", when, known, err)
	}

	// Both reads broke: the error of the find reaches the caller.
	run = &cmdRunner{answers: map[string]cmdResult{
		"stat -c %Y /var/lib/apt/periodic/update-success-stamp":                   {err: errors.New("no such file")},
		"find /var/lib/apt/lists -maxdepth 1 -type f ! -name lock -printf %T@\\n": {err: errors.New("find failed")},
	}}
	if _, known, err := ListsUpdated(context.Background(), run); err == nil || known {
		t.Fatalf("known = %v, err = %v, want the read error", known, err)
	}
}
