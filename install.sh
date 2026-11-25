#!/bin/sh
# Installs the InCentru agent on Linux as a systemd service, and starts it with a setup key.
#
#   curl -fsSL <download base>/install.sh | sudo INCENTRU_SETUP_KEY='<setup key>' sh
#
# INCENTRU_DOWNLOAD_URL  where the binaries and checksums.txt are (default: the latest release)
# INCENTRU_VERSION       a version to install instead of the latest
# INCENTRU_SETUP_KEY     the setup key; without one the agent is installed but not started
# INCENTRU_AGENT_NAME    the name the agent enrols under (default: the host name)
# INCENTRU_LOCKS         the node locks file's JSON; `service install` validates it and writes
#                        /etc/incentru/locks.json (an existing lock file is kept without it)
#
# The binary is checked against checksums.txt before it is installed.
set -eu

base="${INCENTRU_DOWNLOAD_URL:-https://github.com/InCentru/incentru/releases/latest/download}"
if [ -n "${INCENTRU_VERSION:-}" ] && [ -z "${INCENTRU_DOWNLOAD_URL:-}" ]; then
	base="https://github.com/InCentru/incentru/releases/download/v${INCENTRU_VERSION}"
fi

fail() {
	echo "install.sh: $*" >&2
	exit 1
}

[ "$(uname -s)" = Linux ] || fail "this script installs on Linux; on other systems download the binary and run 'incentru up'"
[ "$(id -u)" = 0 ] || fail "run it as root (with sudo)"
command -v systemctl >/dev/null || fail "systemd is required; run the binary or the container image instead"
case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) fail "unsupported architecture $(uname -m)" ;;
esac

if command -v curl >/dev/null; then
	fetch() { curl -fsSL -o "$2" "$1"; }
elif command -v wget >/dev/null; then
	fetch() { wget -q -O "$2" "$1"; }
else
	fail "curl or wget is required"
fi

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
file="incentru_linux_${arch}"
echo "Downloading ${file}"
fetch "${base}/${file}" "${tmp}/${file}"
fetch "${base}/checksums.txt" "${tmp}/checksums.txt"
(cd "$tmp" && grep " ${file}\$" checksums.txt | sha256sum -c - >/dev/null) ||
	fail "the download does not match its checksum"

install -m 0755 "${tmp}/${file}" /usr/local/bin/incentru

# The service (user, directories, unit, settings) is set up by the agent itself, the same way the
# deb and rpm packages set it up. It reads INCENTRU_SETUP_KEY and INCENTRU_AGENT_NAME from here.
exec /usr/local/bin/incentru service install
