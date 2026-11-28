package checks

import (
	"context"

	"github.com/cheatsnake/minitower/internal/sys"
)

// journal is the issue of the systemd journal: without persistent
// storage the journal lives in memory, and without a size limit it
// grows with the disk.
var journal = Def{
	ID:       "journal-persistent",
	Title:    "Keep the journal on disk and cap its size",
	Severity: Warning,
	Why: "The journal keeps the record of logins, crashes, and errors. With " +
		"volatile storage it lives in memory and a reboot erases it, so an " +
		"attack or a crash leaves no trace. A size limit stops the log from " +
		"filling the disk.",
	Steps: []Step{
		{
			Description: "Store the journal on disk and cap it at 500 MB. " +
				"Edit /etc/systemd/journald.conf.d/99-minitower.conf for another size.",
			Command: []string{"bash", "-c",
				`install -d /etc/systemd/journald.conf.d && printf '[Journal]\nStorage=persistent\nSystemMaxUse=500M\n' > /etc/systemd/journald.conf.d/99-minitower.conf`},
			NeedsRoot: true,
		},
		{
			Description: "Restart the journal service. It applies the file and creates /var/log/journal.",
			Command:     []string{"systemctl", "restart", "systemd-journald"},
			NeedsRoot:   true,
		},
		{
			Description: "Move the logs kept since boot onto the disk, so nothing from this session is lost.",
			Command:     []string{"journalctl", "--flush"},
			NeedsRoot:   true,
		},
	},
	Detect: detectJournal,
}

// detectJournal reads the effective journald configuration. The
// journal persists with Storage=persistent, and with auto or an
// unset value only when /var/log/journal exists. A size cap counts
// when SystemMaxUse is set in a file.
func detectJournal(ctx context.Context, run sys.Runner) (Finding, error) {
	read := sys.ReadJournald(ctx, run)
	if read.Err != nil {
		return Finding{}, read.Err
	}
	cfg := read.Config
	persistent := cfg.Storage == "persistent" ||
		((cfg.Storage == "" || cfg.Storage == "auto") && read.DiskDir)
	capped := cfg.MaxUse != ""
	switch {
	case cfg.Storage == "none":
		return Finding{Details: "the journal stores nothing"}, nil
	case persistent && capped:
		return Finding{Solved: true, Details: "journal persists, capped at " + cfg.MaxUse}, nil
	case !persistent && !capped:
		return Finding{Details: "journal is volatile, no disk cap set"}, nil
	case !persistent:
		return Finding{Details: "journal is volatile"}, nil
	}
	return Finding{Details: "journal has no disk cap set"}, nil
}
