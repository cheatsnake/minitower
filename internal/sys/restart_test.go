package sys

import (
	"context"
	"errors"
	"slices"
	"testing"
)

const needrestartBatch = `NEEDRESTART-VER: 3.11
NEEDRESTART-KCUR: 6.1.0-18-amd64
NEEDRESTART-KEXP: 6.1.0-19-amd64
NEEDRESTART-KSTA: 3
NEEDRESTART-UCSTA: 1
NEEDRESTART-SVC: ssh.service
NEEDRESTART-SVC: nginx.service
NEEDRESTART-SECBIND: /usr/bin/su: 3200 122
broken line
`

func TestParseNeedRestart(t *testing.T) {
	check := ParseNeedRestart(needrestartBatch)
	if !check.Restart || !check.ServicesKnown {
		t.Errorf("restart = %v, servicesKnown = %v", check.Restart, check.ServicesKnown)
	}
	if check.RunningKernel != "6.1.0-18-amd64" || check.NewestKernel != "6.1.0-19-amd64" {
		t.Errorf("kernels = %+v", check)
	}
	if len(check.Services) != 2 ||
		check.Services[0] != "ssh.service" || check.Services[1] != "nginx.service" {
		t.Errorf("services = %v", check.Services)
	}
}

func TestParseNeedRestartStates(t *testing.T) {
	// No pending kernel and no service: nothing to do.
	check := ParseNeedRestart("NEEDRESTART-KSTA: 1\n")
	if check.Restart || !check.ServicesKnown {
		t.Errorf("check = %+v", check)
	}

	// An ABI compatible rebuild also wants a reboot.
	if check := ParseNeedRestart("NEEDRESTART-KSTA: 2\n"); !check.Restart {
		t.Error("KSTA 2 should want a reboot")
	}

	// Unknown and broken states count as no restart, never fatal.
	for _, out := range []string{
		"NEEDRESTART-KSTA: 0\n",
		"NEEDRESTART-KSTA: x\n",
		"",
		"junk\n",
	} {
		if check := ParseNeedRestart(out); check.Restart {
			t.Errorf("output %q should not want a reboot", out)
		}
	}
}

const bootListing = `System.map-6.1.0-19-amd64
config-6.1.0-19-amd64
grub
initrd.img
vmlinuz
vmlinuz-6.1.0-18-amd64
vmlinuz-6.1.0-19-amd64
vmlinuz-6.1.0-19-cloud-amd64
vmlinuz-6.8.0-51-generic
`

func TestParseBootKernels(t *testing.T) {
	want := []string{
		"6.1.0-18-amd64", "6.1.0-19-amd64",
		"6.1.0-19-cloud-amd64", "6.8.0-51-generic",
	}
	if got := ParseBootKernels(bootListing); !slices.Equal(got, want) {
		t.Errorf("kernels = %v, want %v", got, want)
	}
	if got := ParseBootKernels(""); got != nil {
		t.Errorf("empty listing = %v, want none", got)
	}
	if got := ParseBootKernels("vmlinuz\ninitrd.img\n"); got != nil {
		t.Errorf("listing without kernels = %v, want none", got)
	}
}

func TestNewerKernelInstalled(t *testing.T) {
	kernels := ParseBootKernels(bootListing)

	newest, ok := NewerKernelInstalled("6.1.0-18-amd64", kernels)
	if !ok || newest != "6.1.0-19-amd64" {
		t.Errorf("newest = %q, ok = %v", newest, ok)
	}

	// The running kernel is the newest of its flavor: no reboot.
	if newest, ok := NewerKernelInstalled("6.1.0-19-amd64", kernels); ok {
		t.Errorf("newest = %q, the running kernel is the newest", newest)
	}

	// Kernels of another flavor are ignored: an amd64 or cloud kernel
	// does not ask a generic host to reboot.
	if newest, ok := NewerKernelInstalled("6.8.0-44-generic", ParseBootKernels("vmlinuz-6.1.0-19-amd64\n")); ok {
		t.Errorf("newest = %q, a kernel of another flavor should not count", newest)
	}

	// A newer kernel of the same flavor wants a reboot.
	newest, ok = NewerKernelInstalled("6.8.0-44-generic", kernels)
	if !ok || newest != "6.8.0-51-generic" {
		t.Errorf("newest = %q, ok = %v, want the newer generic kernel", newest, ok)
	}

	// An empty /boot (a container) tells nothing.
	if _, ok := NewerKernelInstalled("6.1.0-18-amd64", nil); ok {
		t.Error("an empty kernel list should tell nothing")
	}
}

func TestCompareKernelVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"6.1.0-19-amd64", "6.1.0-18-amd64", 1},
		{"6.10.0-1", "6.8.0-1", 1}, // a plain string compare flips this
		{"5.15.0-91-generic", "5.4.0-100-generic", 1},
		{"7.0.0-44-generic", "7.0.0-44-generic", 0},
		{"6.1.0-18-amd64", "6.1.0-19-amd64", -1},
		{"6.1.0", "6.1.0-1", -1}, // an equal prefix loses to a longer version
	}
	for _, c := range cases {
		if got := compareKernelVersions(c.a, c.b); got != c.want {
			t.Errorf("compare(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := compareKernelVersions(c.b, c.a); got != -c.want {
			t.Errorf("compare(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}

func TestNeedRestart(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"needrestart -b": {out: needrestartBatch},
	}}
	check, err := NeedRestart(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	if !check.Restart || !check.ServicesKnown || len(check.Services) != 2 {
		t.Errorf("check = %+v", check)
	}
	if len(run.commands) != 1 {
		t.Errorf("commands = %v, want the needrestart read only", run.commands)
	}
}

func TestNeedRestartFallback(t *testing.T) {
	// needrestart is missing: the fallback reads the flag file, the
	// running kernel, and the installed kernels.
	run := &cmdRunner{answers: map[string]cmdResult{
		"needrestart -b":           {err: errors.New("not installed")},
		"cat /run/reboot-required": {err: errors.New("no such file")},
		"uname -r":                 {out: "6.1.0-19-amd64\n"},
		"ls /boot":                 {out: bootListing},
	}}
	check, err := NeedRestart(context.Background(), run)
	if err == nil {
		t.Error("the needrestart error should come back with the fallback result")
	}
	if check.Restart {
		t.Errorf("check = %+v, the running kernel is the newest", check)
	}
	if check.RunningKernel != "6.1.0-19-amd64" {
		t.Errorf("running kernel = %q", check.RunningKernel)
	}
	if check.ServicesKnown || check.Services != nil {
		t.Errorf("services = %v, known = %v; the fallback cannot see services",
			check.Services, check.ServicesKnown)
	}

	// A newer installed kernel wants a reboot.
	run.answers["uname -r"] = cmdResult{out: "6.1.0-18-amd64\n"}
	check, err = NeedRestart(context.Background(), run)
	if err == nil {
		t.Error("the needrestart error should come back")
	}
	if !check.Restart || check.NewestKernel != "6.1.0-19-amd64" {
		t.Errorf("check = %+v, want the newer installed kernel", check)
	}

	// The flag file alone wants a reboot too, even with the newest
	// kernel running.
	run.answers["uname -r"] = cmdResult{out: "6.1.0-19-amd64\n"}
	run.answers["cat /run/reboot-required"] = cmdResult{out: "*** System restart required ***\n"}
	check, _ = NeedRestart(context.Background(), run)
	if !check.Restart || check.NewestKernel != "" {
		t.Errorf("check = %+v, the flag file alone should want a reboot", check)
	}

	// A uname that fails keeps the flag result; nothing is fatal.
	delete(run.answers, "uname -r")
	check, _ = NeedRestart(context.Background(), run)
	if !check.Restart || check.RunningKernel != "" {
		t.Errorf("check = %+v, the flag result should survive a failed uname", check)
	}
}
