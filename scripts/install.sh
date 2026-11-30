#!/usr/bin/env bash
#
# Install the minitower binary from GitHub releases.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/cheatsnake/minitower/master/scripts/install.sh | bash
#   curl -fsSL ... | bash -s -- --version v0.1.0

if [ -z "${BASH_VERSION:-}" ]; then
	printf 'minitower install: run this script with bash.\n' >&2
	exit 1
fi

set -euo pipefail

REPO="cheatsnake/minitower"
BIN="minitower"

say() { printf '%s\n' "$*"; }

die() {
	printf 'minitower install: %s\n' "$*" >&2
	exit 1
}

usage() {
	cat <<'EOF'
Install minitower from GitHub releases.

Usage:
  install.sh [--version TAG]

Options:
  --version TAG  Install TAG (for example v0.1.0). Default: latest release.
  -h, --help     Show this help.
EOF
}

VERSION=""

while [ $# -gt 0 ]; do
	case "$1" in
	--version)
		[ $# -ge 2 ] || die "--version needs a value."
		VERSION="$2"
		shift 2
		;;
	-h | --help)
		usage
		exit 0
		;;
	*)
		die "unknown argument: $1."
		;;
	esac
done

# The release binaries target Linux only.
os="$(uname -s)"
[ "$os" = "Linux" ] || die "this installer supports Linux only (found $os)."

# Map the machine type to the release asset name.
machine="$(uname -m)"
case "$machine" in
x86_64 | amd64) arch="amd64" ;;
aarch64 | arm64) arch="arm64" ;;
*) die "unsupported machine type: $machine." ;;
esac

need() {
	command -v "$1" >/dev/null 2>&1 || die "$1 is required but was not found."
}

need curl
need sha256sum

if [ -z "$VERSION" ]; then
	VERSION="$(curl -fsSL "https://api.github.com/repos/$REPO/releases/latest" |
		sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')" ||
		die "cannot read the latest release. Pass --version TAG."
	[ -n "$VERSION" ] || die "cannot find the latest release. Pass --version TAG."
fi

# Release tags start with "v".
case "$VERSION" in
v*) ;;
*) VERSION="v$VERSION" ;;
esac

asset="minitower-linux-$arch"
base="https://github.com/$REPO/releases/download/$VERSION"

say "Downloading minitower $VERSION for linux/$arch..."

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

curl -fsSL -o "$tmp/$asset" "$base/$asset"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"

say "Checking the download..."
(cd "$tmp" && grep -e " $asset\$" checksums.txt | sha256sum --check --status) ||
	die "checksum check failed for $asset."

# Install to /usr/local/bin. Use sudo when needed. Fall back to ~/.local/bin
# when sudo is not available.
bin_dir="/usr/local/bin"
if [ -w "$bin_dir" ]; then
	install -m 0755 "$tmp/$asset" "$bin_dir/$BIN"
elif command -v sudo >/dev/null 2>&1; then
	sudo install -m 0755 "$tmp/$asset" "$bin_dir/$BIN"
else
	bin_dir="$HOME/.local/bin"
	mkdir -p "$bin_dir"
	install -m 0755 "$tmp/$asset" "$bin_dir/$BIN"
	say "Note: $bin_dir is not in your PATH. Add it to use the minitower command."
fi

say "minitower $VERSION is installed to $bin_dir/$BIN."
say "Run 'minitower' to start."
