package sys

import (
	"context"
	"strings"
)

// JournaldConfig is the effective journald configuration: where the
// journal stores its data and how much disk space it may use. The
// values come from journald.conf and its drop-ins, so the last value
// of a key wins.
type JournaldConfig struct {
	Storage string // "volatile", "persistent", "auto", "none", or "" when unset
	MaxUse  string // the SystemMaxUse value, or "" when unset
}

// JournaldRead is the result of one journald read: the effective
// configuration and whether the persistent journal directory exists.
type JournaldRead struct {
	Config JournaldConfig
	// DiskDir reports that /var/log/journal exists. With Storage=auto
	// this directory alone decides whether the journal persists.
	DiskDir bool
	Err     error
}

// JournaldConfigCommand returns the read of the merged journald
// configuration: the main file and every drop-in, in load order.
func JournaldConfigCommand() []string {
	return []string{"systemd-analyze", "cat-config", "systemd/journald.conf"}
}

// ReadJournald reads the effective journald configuration and probes
// the persistent journal directory. A failed config read keeps its
// own reason; a missing directory is a state, not an error.
func ReadJournald(ctx context.Context, run Runner) JournaldRead {
	read := JournaldRead{}
	argv := JournaldConfigCommand()
	out, err := run.Run(ctx, argv[0], argv[1:]...)
	if err != nil {
		read.Err = err
		return read
	}
	read.Config = ParseJournaldConfig(out)
	if _, err := run.Run(ctx, "ls", "-d", "/var/log/journal"); err == nil {
		read.DiskDir = true
	}
	return read
}

// ParseJournaldConfig parses systemd-analyze cat-config output of
// journald.conf. Files print in load order and the last value of a
// single-value key wins, so the parser keeps the last one. Comment
// lines vanish with the defaults they show; broken lines are
// skipped, never fatal.
func ParseJournaldConfig(out string) JournaldConfig {
	var cfg JournaldConfig
	for line := range strings.SplitSeq(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(key) {
		case "Storage":
			cfg.Storage = strings.ToLower(strings.TrimSpace(value))
		case "SystemMaxUse":
			cfg.MaxUse = strings.TrimSpace(value)
		}
	}
	return cfg
}
