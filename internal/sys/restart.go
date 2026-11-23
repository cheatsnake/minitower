package sys

import (
	"cmp"
	"context"
	"strconv"
	"strings"
	"unicode"
)

// RestartCheck is the restart state of the system: whether a reboot
// is due, and which services still run outdated libraries.
type RestartCheck struct {
	Restart       bool     // the system asks for a reboot
	RunningKernel string   // kernel that runs now, when known
	NewestKernel  string   // newest installed kernel, when known
	Services      []string // services that need a restart
	ServicesKnown bool     // needrestart ran, so the service list is complete
}

// NeedRestart reports the restart state of the system. needrestart is
// the primary tool: its batch mode only prints, it never restarts
// anything. When needrestart is missing, a basic fallback reads the
// reboot flag file and compares the running kernel with the newest
// installed one. The fallback cannot see services, so its result is
// returned together with the error of the needrestart run.
func NeedRestart(ctx context.Context, run Runner) (RestartCheck, error) {
	out, err := run.Run(ctx, "needrestart", "-b")
	if err == nil {
		return ParseNeedRestart(out), nil
	}
	return needRestartFallback(ctx, run), err
}

// ParseNeedRestart parses needrestart batch output: one
// NEEDRESTART-* line per fact. Unknown lines are skipped, never
// fatal. The kernel state values: 0 unknown, 1 nothing pending,
// 2 an ABI compatible rebuild pending, 3 a new version pending.
func ParseNeedRestart(out string) RestartCheck {
	var check RestartCheck
	check.ServicesKnown = true
	for line := range strings.SplitSeq(out, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch key {
		case "NEEDRESTART-KCUR":
			check.RunningKernel = value
		case "NEEDRESTART-KEXP":
			check.NewestKernel = value
		case "NEEDRESTART-KSTA":
			state, err := strconv.Atoi(value)
			if err != nil {
				continue // an unreadable state counts as unknown
			}
			// A pending rebuild (2) and a pending version (3) both
			// want a reboot.
			if state >= 2 {
				check.Restart = true
			}
		case "NEEDRESTART-SVC":
			if value != "" {
				check.Services = append(check.Services, value)
			}
		}
	}
	return check
}

// needRestartFallback reads the restart state without needrestart.
// The reboot flag file is set by the last upgrade that wanted a
// reboot, and the kernel compare catches a kernel that was installed
// but never booted.
func needRestartFallback(ctx context.Context, run Runner) RestartCheck {
	var check RestartCheck
	if _, err := run.Run(ctx, "cat", "/run/reboot-required"); err == nil {
		check.Restart = true
	}
	running, err := run.Run(ctx, "uname", "-r")
	if err != nil {
		return check
	}
	check.RunningKernel = strings.TrimSpace(running)
	out, err := run.Run(ctx, "ls", "/boot")
	if err != nil {
		return check
	}
	if newest, ok := NewerKernelInstalled(check.RunningKernel, ParseBootKernels(out)); ok {
		check.Restart = true
		check.NewestKernel = newest
	}
	return check
}

// ParseBootKernels returns the kernel versions installed in a /boot
// listing: the versions of the vmlinuz-* files. Broken lines are
// skipped, never fatal.
func ParseBootKernels(out string) []string {
	var versions []string
	for line := range strings.SplitSeq(out, "\n") {
		version, ok := strings.CutPrefix(strings.TrimSpace(line), "vmlinuz-")
		if ok && version != "" {
			versions = append(versions, version)
		}
	}
	return versions
}

// NewerKernelInstalled returns the newest installed kernel of the
// running flavor that is newer than the running kernel. ok is false
// when the running kernel is the newest one of its flavor.
func NewerKernelInstalled(running string, installed []string) (string, bool) {
	flavor := kernelFlavor(running)
	newest := ""
	for _, version := range installed {
		if kernelFlavor(version) != flavor {
			continue // a kernel of another flavor does not want this reboot
		}
		if compareKernelVersions(version, running) > 0 &&
			(newest == "" || compareKernelVersions(version, newest) > 0) {
			newest = version
		}
	}
	return newest, newest != ""
}

// kernelFlavor returns the flavor part of a kernel version: the part
// after the version and the ABI number. The flavor tells which build
// the kernel is: amd64, cloud-amd64, generic, aws, ... A kernel of
// another flavor does not ask the running kernel for a reboot.
func kernelFlavor(version string) string {
	parts := strings.SplitN(version, "-", 3)
	if len(parts) < 3 {
		return "" // a version without an ABI part, or a broken one
	}
	return parts[2]
}

// compareKernelVersions compares two kernel version strings, token by
// token: positive when a is newer than b. Number tokens compare as
// numbers, so 5.15 beats 5.4 where a plain string compare would flip
// them, and 6.10 beats 6.8. A number token counts as newer than a
// word token. When all tokens are equal, the longer version wins.
func compareKernelVersions(a, b string) int {
	as, bs := versionTokens(a), versionTokens(b)
	for i := 0; i < len(as) && i < len(bs); i++ {
		if c := compareVersionTokens(as[i], bs[i]); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(as), len(bs))
}

// versionTokens splits a kernel version into its number and word
// tokens.
func versionTokens(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// compareVersionTokens compares two version tokens: numbers as
// numbers, words as words. A number beats a word.
func compareVersionTokens(a, b string) int {
	an, aErr := strconv.Atoi(a)
	bn, bErr := strconv.Atoi(b)
	switch {
	case aErr == nil && bErr == nil:
		return cmp.Compare(an, bn)
	case aErr == nil:
		return 1
	case bErr == nil:
		return -1
	}
	return strings.Compare(a, b)
}
