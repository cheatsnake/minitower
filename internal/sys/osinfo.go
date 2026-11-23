package sys

import (
	"context"
	"strings"
)

// OSInfo is the identity of the running system, read from the
// os-release file.
type OSInfo struct {
	ID        string // "debian" or "ubuntu"
	Pretty    string // "Ubuntu 26.04.1 LTS"
	VersionID string // "26.04"
}

// ReadOSInfo returns the identity of the running system.
func ReadOSInfo(ctx context.Context, run Runner) (OSInfo, error) {
	out, err := run.Run(ctx, "cat", "/etc/os-release")
	if err != nil {
		return OSInfo{}, err
	}
	return ParseOSRelease(out), nil
}

// ParseOSRelease parses os-release content. Broken lines are skipped,
// never fatal. A file without PRETTY_NAME falls back to NAME and
// VERSION.
func ParseOSRelease(out string) OSInfo {
	var info OSInfo
	var name, version string
	for line := range strings.SplitSeq(out, "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		value = stripOSReleaseQuotes(value)
		switch key {
		case "ID":
			info.ID = value
		case "PRETTY_NAME":
			info.Pretty = value
		case "NAME":
			name = value
		case "VERSION":
			version = value
		case "VERSION_ID":
			info.VersionID = value
		}
	}
	if info.Pretty == "" {
		info.Pretty = strings.TrimSpace(name + " " + version)
	}
	return info
}

// stripOSReleaseQuotes removes the double quotes around an os-release
// value.
func stripOSReleaseQuotes(s string) string {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		return s[1 : len(s)-1]
	}
	return s
}
