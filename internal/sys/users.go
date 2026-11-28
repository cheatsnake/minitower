package sys

import (
	"context"
	"sort"
	"strconv"
	"strings"
)

// User is one account of the system user database.
type User struct {
	Name     string
	UID      int
	GID      int
	RealName string
	Home     string
	Shell    string
}

// Regular account UID bounds, as in the login.defs of the supported
// distros (Debian 12+, Ubuntu 22.04+). Accounts outside the bounds are
// system accounts: root, service accounts, and nobody (65534).
const (
	uidRegularMin = 1000
	uidRegularMax = 60000 // exclusive
)

// IsRegular reports whether the account belongs to a human user.
// Everything else is a system account used by programs and services.
func (u User) IsRegular() bool {
	return u.UID >= uidRegularMin && u.UID < uidRegularMax
}

// ListUsers returns the users of the system, sorted by UID.
func ListUsers(ctx context.Context, run Runner) ([]User, error) {
	out, err := run.Run(ctx, "getent", "passwd")
	if err != nil {
		return nil, err
	}
	return ParsePasswd(out), nil
}

// ParsePasswd parses getent passwd output. Broken lines are skipped.
func ParsePasswd(out string) []User {
	var users []User
	for line := range strings.SplitSeq(out, "\n") {
		if user, ok := parsePasswdLine(line); ok {
			users = append(users, user)
		}
	}
	sort.SliceStable(users, func(i, j int) bool { return users[i].UID < users[j].UID })
	return users
}

func parsePasswdLine(line string) (User, bool) {
	fields := strings.Split(line, ":")
	if len(fields) < 7 {
		return User{}, false
	}
	uid, uidErr := strconv.Atoi(fields[2])
	gid, gidErr := strconv.Atoi(fields[3])
	if uidErr != nil || gidErr != nil {
		return User{}, false
	}
	return User{
		Name:     fields[0],
		UID:      uid,
		GID:      gid,
		RealName: realName(fields[4]),
		Home:     fields[5],
		Shell:    fields[6],
	}, true
}

// realName takes the first part of the GECOS comment field.
func realName(gecos string) string {
	if before, _, ok := strings.Cut(gecos, ","); ok {
		return before
	}
	return gecos
}

// GroupMembers returns the user names of one system group. A missing
// group is an error, so the caller can tell it apart from an empty
// group.
func GroupMembers(ctx context.Context, run Runner, group string) ([]string, error) {
	out, err := run.Run(ctx, "getent", "group", group)
	if err != nil {
		return nil, err
	}
	return ParseGroupMembers(out), nil
}

// ParseGroupMembers parses getent group output: the member names
// follow the third colon, separated by commas. Broken lines are
// skipped, never fatal.
func ParseGroupMembers(out string) []string {
	var members []string
	for line := range strings.SplitSeq(out, "\n") {
		fields := strings.Split(line, ":")
		if len(fields) < 4 {
			continue
		}
		for name := range strings.SplitSeq(fields[3], ",") {
			if name = strings.TrimSpace(name); name != "" {
				members = append(members, name)
			}
		}
	}
	return members
}
