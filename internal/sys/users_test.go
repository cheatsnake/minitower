package sys

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
)

const passwdSample = `root:x:0:0:root:/root:/bin/bash
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin
ansible:x:988:988:Ansible automation,,,:/home/ansible:/bin/bash
alice:x:1000:1000:Alice Smith,Room 4,,,:/home/alice:/bin/bash
broken-line-without-colons
bad:x:not-a-uid:0::/:/bin/sh
`

func TestUserIsRegular(t *testing.T) {
	cases := []struct {
		uid  int
		want bool
	}{
		{0, false},     // root
		{1, false},     // daemon
		{999, false},   // last system uid
		{1000, true},   // first regular uid
		{59999, true},  // last regular uid
		{60000, false}, // past the regular range
		{65534, false}, // nobody
	}
	for _, c := range cases {
		if got := (User{UID: c.uid}).IsRegular(); got != c.want {
			t.Errorf("uid %d regular = %v, want %v", c.uid, got, c.want)
		}
	}
}

func TestParsePasswd(t *testing.T) {
	users := ParsePasswd(passwdSample)
	if len(users) != 4 {
		t.Fatalf("got %d users, want 4 (broken lines skipped)", len(users))
	}
	if users[0].Name != "root" || users[0].UID != 0 || users[0].Home != "/root" {
		t.Errorf("first user = %+v", users[0])
	}
	if users[1].Name != "daemon" || users[1].UID != 1 {
		t.Errorf("second user = %+v", users[1])
	}
	if users[2].Name != "ansible" || users[2].UID != 988 {
		t.Errorf("third user = %+v", users[2])
	}
	if users[3].RealName != "Alice Smith" {
		t.Errorf("gecos = %q, want the part before the first comma", users[3].RealName)
	}
}

func TestParsePasswdEmpty(t *testing.T) {
	if got := ParsePasswd(""); len(got) != 0 {
		t.Errorf("empty input gives %d users", len(got))
	}
}

// fakeRunner replays canned output for tests.
type fakeRunner struct {
	out      string
	err      error
	commands []string
}

func (f *fakeRunner) Run(ctx context.Context, name string, args ...string) (string, error) {
	f.commands = append(f.commands, strings.TrimSpace(name+" "+strings.Join(args, " ")))
	return f.out, f.err
}

func TestListUsers(t *testing.T) {
	run := &fakeRunner{out: passwdSample}
	users, err := ListUsers(context.Background(), run)
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	if len(users) != 4 {
		t.Fatalf("got %d users, want 4", len(users))
	}
	if len(run.commands) != 1 || run.commands[0] != "getent passwd" {
		t.Errorf("commands = %v, want one getent passwd", run.commands)
	}
}

func TestListUsersError(t *testing.T) {
	run := &fakeRunner{err: errors.New("getent failed")}
	users, err := ListUsers(context.Background(), run)
	if err == nil {
		t.Error("an error should pass through")
	}
	if users != nil {
		t.Errorf("users = %v, want nil", users)
	}
}

func TestParseGroupMembers(t *testing.T) {
	out := "sudo:x:27:alice,bob\n" +
		"broken line\n" +
		"sudo:x:27:\n"
	members := ParseGroupMembers(out)
	if want := []string{"alice", "bob"}; !slices.Equal(members, want) {
		t.Errorf("members = %v, want %v", members, want)
	}
}

func TestGroupMembers(t *testing.T) {
	run := &fakeRunner{out: "sudo:x:27:alice,bob\n"}
	members, err := GroupMembers(context.Background(), run, "sudo")
	if err != nil {
		t.Fatalf("group members: %v", err)
	}
	if len(members) != 2 {
		t.Errorf("members = %v, want two", members)
	}
	if len(run.commands) != 1 || run.commands[0] != "getent group sudo" {
		t.Errorf("commands = %v, want one getent group sudo", run.commands)
	}
}

func TestGroupMembersError(t *testing.T) {
	run := &fakeRunner{err: errors.New("getent failed")}
	if _, err := GroupMembers(context.Background(), run, "sudo"); err == nil {
		t.Error("an error should pass through")
	}
}
