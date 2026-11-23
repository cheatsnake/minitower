package sys

import (
	"context"
	"errors"
	"testing"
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
