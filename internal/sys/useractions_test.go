package sys

import (
	"slices"
	"strings"
	"testing"
)

func TestAddUserCommand(t *testing.T) {
	got := AddUserCommand("alice", "Alice Smith")
	want := []string{
		"useradd", "--create-home", "--shell", "/bin/bash",
		"--comment", "Alice Smith", "alice",
	}
	if !slices.Equal(got, want) {
		t.Errorf("command = %v, want %v", got, want)
	}

	// A user without a real name gets no empty comment flag.
	got = AddUserCommand("bob", "")
	want = []string{"useradd", "--create-home", "--shell", "/bin/bash", "bob"}
	if !slices.Equal(got, want) {
		t.Errorf("command without a name = %v, want %v", got, want)
	}
}

func TestCreateUserCommand(t *testing.T) {
	argv := CreateUserCommand("alice", "Alice Smith")
	if len(argv) != 3 || argv[0] != "bash" || argv[1] != "-c" {
		t.Fatalf("argv = %v, want a bash -c command", argv)
	}
	script := argv[2]
	for _, want := range []string{
		"'useradd'", "'--create-home'", "'--comment'", "'Alice Smith'", "'alice'",
		"&& chpasswd",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lost %q: %q", want, script)
		}
	}
}

func TestSetPasswordInput(t *testing.T) {
	if got := SetPasswordInput("alice", "s3cret"); got != "alice:s3cret\n" {
		t.Errorf("input = %q, want one chpasswd line", got)
	}
	if got := SetPasswordCommand(); !slices.Equal(got, []string{"chpasswd"}) {
		t.Errorf("command = %v, want chpasswd", got)
	}
}

func TestDeleteUserCommand(t *testing.T) {
	got := DeleteUserCommand("alice")
	want := []string{"userdel", "--remove", "alice"}
	if !slices.Equal(got, want) {
		t.Errorf("command = %v, want %v", got, want)
	}
}

func TestSudoCommands(t *testing.T) {
	if got := AddToSudoCommand("alice"); !slices.Equal(got,
		[]string{"usermod", "--append", "--groups", "sudo", "alice"}) {
		t.Errorf("add = %v", got)
	}
	if got := RemoveFromSudoCommand("alice"); !slices.Equal(got,
		[]string{"gpasswd", "--delete", "alice", "sudo"}) {
		t.Errorf("remove = %v", got)
	}
}

func TestSetSSHKeyCommand(t *testing.T) {
	argv := SetSSHKeyCommand("alice", 1000, "/home/alice")
	if len(argv) != 3 || argv[0] != "bash" || argv[1] != "-c" {
		t.Fatalf("argv = %v, want a bash -c command", argv)
	}
	script := argv[2]
	for _, want := range []string{
		"install -d -m 700", "-o 'alice'", "-g 1000", "'/home/alice/.ssh'",
		"printf '\\n' >>", "'/home/alice/.ssh/authorized_keys'",
		"cat >>", "chmod 600", "'/home/alice/.ssh/authorized_keys'",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lost %q: %q", want, script)
		}
	}

	// A home with an apostrophe stays one literal shell word.
	argv = SetSSHKeyCommand("bob", 1001, "/home/o'brien")
	if !strings.Contains(argv[2], `'/home/o'\''brien/.ssh'`) {
		t.Errorf("quoted home = %q", argv[2])
	}

	// An empty home gives no command: a key must never land near /.
	if got := SetSSHKeyCommand("alice", 1000, ""); got != nil {
		t.Errorf("command = %v, want none", got)
	}
}

func TestSetSSHKeyInput(t *testing.T) {
	key := "ssh-ed25519 AAAAC3Nza alice@laptop"
	want := "ssh-ed25519 AAAAC3Nza alice@laptop\n"
	if got := SetSSHKeyInput("  " + key + "\n"); got != want {
		t.Errorf("input = %q, want %q", got, want)
	}
}

func TestValidLogin(t *testing.T) {
	for name, want := range map[string]bool{
		"alice":                 true,
		"alice_smith":           true,
		"alice-2":               true,
		"_svc":                  true,
		"":                      false,
		"Alice":                 false,
		"2alice":                false,
		"alice smith":           false,
		"alice:root":            false,
		"alice/../root":         false,
		strings.Repeat("a", 32): true,
		strings.Repeat("a", 33): false,
	} {
		if got := ValidLogin(name); got != want {
			t.Errorf("ValidLogin(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestCleanRealName(t *testing.T) {
	for in, want := range map[string]string{
		"Alice Smith":   "Alice Smith",
		"Alice, Smith":  "Alice  Smith",
		"root:x:0":      "root x 0",
		"  Jane Doe \n": "Jane Doe",
	} {
		if got := CleanRealName(in); got != want {
			t.Errorf("CleanRealName(%q) = %q, want %q", in, got, want)
		}
	}
}
