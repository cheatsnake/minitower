package sys

import (
	"context"
	"errors"
	"testing"
)

const osReleaseDebian = `PRETTY_NAME="Debian GNU/Linux 12 (bookworm)"
NAME="Debian GNU/Linux"
VERSION_ID="12"
VERSION="12 (bookworm)"
VERSION_CODENAME=bookworm
ID=debian
HOME_URL="https://www.debian.org/"
broken line
`

func TestParseOSRelease(t *testing.T) {
	info := ParseOSRelease(osReleaseDebian)
	if info.ID != "debian" || info.VersionID != "12" {
		t.Errorf("info = %+v", info)
	}
	if info.Pretty != "Debian GNU/Linux 12 (bookworm)" {
		t.Errorf("pretty = %q", info.Pretty)
	}

	// A file without PRETTY_NAME falls back to NAME and VERSION.
	info = ParseOSRelease("ID=ubuntu\nNAME=Ubuntu\nVERSION=\"26.04.1 LTS\"\nVERSION_ID=26.04\n")
	if info.ID != "ubuntu" || info.VersionID != "26.04" {
		t.Errorf("info = %+v", info)
	}
	if info.Pretty != "Ubuntu 26.04.1 LTS" {
		t.Errorf("pretty fallback = %q", info.Pretty)
	}

	// Empty and broken input gives an empty info, never a panic.
	if got := ParseOSRelease(""); got.ID != "" || got.Pretty != "" {
		t.Errorf("empty input = %+v", got)
	}
}

func TestReadOSInfo(t *testing.T) {
	run := &cmdRunner{answers: map[string]cmdResult{
		"cat /etc/os-release": {out: osReleaseDebian},
	}}
	info, err := ReadOSInfo(context.Background(), run)
	if err != nil {
		t.Fatal(err)
	}
	if info.ID != "debian" || info.VersionID != "12" {
		t.Errorf("info = %+v", info)
	}

	// A failed read reports the error.
	run = &cmdRunner{answers: map[string]cmdResult{
		"cat /etc/os-release": {err: errors.New("cat failed")},
	}}
	if _, err := ReadOSInfo(context.Background(), run); err == nil {
		t.Error("a failed cat should report an error")
	}
}
