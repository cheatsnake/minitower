package sys

import (
	"strconv"
	"strings"
)

// AddUserCommand returns the command that creates a login account with
// a home directory and a bash shell. A non-empty real name goes into
// the GECOS field, which also names the account on login screens.
func AddUserCommand(login, realName string) []string {
	args := []string{"useradd", "--create-home", "--shell", "/bin/bash"}
	if realName != "" {
		args = append(args, "--comment", realName)
	}
	return append(args, login)
}

// SetPasswordCommand returns the command that sets a password without
// a prompt. The password itself travels as hidden input, built by
// SetPasswordInput.
func SetPasswordCommand() []string {
	return []string{"chpasswd"}
}

// SetPasswordInput returns the chpasswd input of one account: one
// login:password line.
func SetPasswordInput(login, password string) string {
	return login + ":" + password + "\n"
}

// CreateUserCommand returns the command that creates a login account
// and sets its password in one action. The password travels as hidden
// input for chpasswd. The command stops at the first failure, so a
// password never lands on an account that useradd did not create.
func CreateUserCommand(login, realName string) []string {
	script := strings.Join(shellQuoteArgs(AddUserCommand(login, realName)), " ") + " && chpasswd"
	return []string{"bash", "-c", script}
}

// DeleteUserCommand returns the command that removes a login account
// with its home directory and mail spool.
func DeleteUserCommand(login string) []string {
	return []string{"userdel", "--remove", login}
}

// AddToSudoCommand returns the command that adds a user to the sudo
// group and keeps the other groups of the account.
func AddToSudoCommand(login string) []string {
	return []string{"usermod", "--append", "--groups", "sudo", login}
}

// RemoveFromSudoCommand returns the command that removes a user from
// the sudo group and keeps the other groups of the account.
func RemoveFromSudoCommand(login string) []string {
	return []string{"gpasswd", "--delete", login, "sudo"}
}

// SetSSHKeyCommand returns the command that appends a public key to
// the authorized_keys file of an account. The key travels as hidden
// input, built by SetSSHKeyInput. The command gives the .ssh folder
// safe permissions even when it already exists, writes the key after
// its own line break so a file without a final break stays valid, and
// keeps the file readable by its owner only. An empty home gives no
// command: a key must never land next to the root of the system.
func SetSSHKeyCommand(login string, gid int, home string) []string {
	if home == "" {
		return nil
	}
	dir := home + "/.ssh"
	keys := dir + "/authorized_keys"
	script := "install -d -m 700 -o " + shellQuote(login) +
		" -g " + strconv.Itoa(gid) + " " + shellQuote(dir) +
		" && printf '\\n' >> " + shellQuote(keys) +
		" && cat >> " + shellQuote(keys) +
		" && chmod 600 " + shellQuote(keys)
	return []string{"bash", "-c", script}
}

// SetSSHKeyInput returns the hidden input of SetSSHKeyCommand: the key
// on its own line.
func SetSSHKeyInput(key string) string {
	return strings.TrimSpace(key) + "\n"
}

// ValidLogin reports whether a name follows the login rules of the
// supported distros: a lowercase letter or underscore first, and at
// most 31 more lowercase letters, digits, underscores, or hyphens.
// useradd has the final word; this check catches typos before the
// command window opens.
func ValidLogin(name string) bool {
	if len(name) == 0 || len(name) > 32 {
		return false
	}
	for i, r := range name {
		ok := r == '_' || (r >= 'a' && r <= 'z') ||
			(i > 0 && (r >= '0' && r <= '9' || r == '-'))
		if !ok {
			return false
		}
	}
	return true
}

// CleanRealName returns a real name that the GECOS field accepts: its
// parts are separated by commas and colons, so both become spaces.
func CleanRealName(name string) string {
	replacer := strings.NewReplacer(",", " ", ":", " ", "\n", " ", "\r", " ")
	return strings.TrimSpace(replacer.Replace(name))
}

// shellQuoteArgs quotes each word of a command line for bash.
func shellQuoteArgs(args []string) []string {
	quoted := make([]string, len(args))
	for i, arg := range args {
		quoted[i] = shellQuote(arg)
	}
	return quoted
}

// shellQuote quotes one word for a bash command line. Single quotes
// keep every character literal; an embedded quote closes the quoted
// part, adds an escaped quote, and opens a new part.
func shellQuote(word string) string {
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}
