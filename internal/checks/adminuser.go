package checks

import (
	"context"
	"slices"

	"github.com/cheatsnake/minitower/internal/sys"
)

// adminUser is the issue of working as root: every server should
// have a named user that raises rights with sudo.
var adminUser = Def{
	ID:       "admin-user",
	Title:    "Create an admin user with sudo",
	Severity: Warning,
	Why: "Working as root puts no name on commands and gives every mistake " +
		"full power over the server. A sudo user works with its own name and " +
		"raises rights only when needed, and the logs show who did what.",
	Steps: []Step{
		{
			Description: "Install sudo. Minimal Debian systems may lack it; Ubuntu has it already.",
			Command:     []string{"apt-get", "install", "--yes", "sudo"},
			NeedsRoot:   true,
		},
		{
			Description: "Create the user and add it to the sudo group. Change alice to the name you want.",
			Command:     []string{"useradd", "--create-home", "--shell", "/bin/bash", "--groups", "sudo", "alice"},
			NeedsRoot:   true,
		},
		{
			Description: "Set the password for the new user. Log in to the console and run: passwd alice",
			// passwd asks for the password, so it cannot run from here.
		},
	},
	Detect: detectAdminUser,
}

// detectAdminUser looks for a regular user in the sudo group. Root
// alone does not count: the issue is exactly that root is the only
// way in.
func detectAdminUser(ctx context.Context, run sys.Runner) (Finding, error) {
	users, err := sys.ListUsers(ctx, run)
	if err != nil {
		return Finding{}, err
	}
	members, err := sys.GroupMembers(ctx, run, "sudo")
	if err != nil {
		if sys.IsCommandMissing(err) {
			return Finding{}, err
		}
		// getent exits with code 2 for an unknown group: without the
		// sudo group no member can exist.
		return Finding{Details: "the sudo group does not exist"}, nil
	}
	regular := false
	for _, user := range users {
		if !user.IsRegular() {
			continue
		}
		regular = true
		if slices.Contains(members, user.Name) {
			return Finding{Solved: true, Details: user.Name + " can use sudo"}, nil
		}
	}
	if !regular {
		return Finding{Details: "no regular user exists"}, nil
	}
	return Finding{Details: "no user has sudo rights"}, nil
}
