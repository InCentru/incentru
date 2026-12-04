#!/bin/sh
# Installs incentru on Linux or macOS.
#
#   curl -fsSL https://get.incentru.com | sh
#       installs the incentru command for your user (or system-wide when run as root)
#
#   curl -fsSL https://get.incentru.com | sudo INCENTRU_SETUP_KEY='<setup key>' sh
#       Linux with systemd: installs incentru as a service and enrols it with the setup key
#
# INCENTRU_DOWNLOAD_URL  where the binaries and checksums.txt are (default: the latest release)
# INCENTRU_VERSION       a version to install instead of the latest
# INCENTRU_INSTALL_DIR   the directory to put the binary in (default: /usr/local/bin when it is
#                        writable, otherwise ~/.local/bin)
# INCENTRU_SETUP_KEY     a setup key: install as a systemd service and enrol (needs root)
# INCENTRU_NAME          the name the node enrols under (default: the host name)
# INCENTRU_LOCKS         the node locks file's JSON; `service install` validates it and writes
#                        /etc/incentru/locks.json (an existing lock file is kept without it)
# INCENTRU_REQUIRE_SIGNATURE  set to 1 to stop rather than install when the release's signature
#                        cannot be checked here
# INCENTRU_RELEASE_KEY   a PEM public key to check the release with, in place of incentru's own
#
# Before it is installed, the binary is checked against the release's manifest.json, which is
# signed with incentru's release key: the same check `incentru update` makes. Checking the
# signature needs OpenSSL 3 or newer; without it, only checksums.txt is checked.
set -eu

base="${INCENTRU_DOWNLOAD_URL:-https://github.com/InCentru/incentru/releases/latest/download}"
if [ -n "${INCENTRU_VERSION:-}" ] && [ -z "${INCENTRU_DOWNLOAD_URL:-}" ]; then
	base="https://github.com/InCentru/incentru/releases/download/v${INCENTRU_VERSION}"
fi

fail() {
	echo "install.sh: $*" >&2
	exit 1
}

case "$(uname -m)" in
x86_64 | amd64) arch=amd64 ;;
aarch64 | arm64) arch=arm64 ;;
*) fail "unsupported architecture $(uname -m)" ;;
esac
case "$(uname -s)" in
Linux) os=linux ;;
Darwin) os=darwin ;;
*) fail "this script installs on Linux and macOS; on Windows download incentru_windows_${arch}.exe from https://github.com/InCentru/incentru/releases" ;;
esac

service=
if [ -n "${INCENTRU_SETUP_KEY:-}" ]; then
	service=1
	[ "$os" = linux ] || fail "a setup key installs a systemd service, which needs Linux; on macOS run 'incentru up' instead"
	[ "$(id -u)" = 0 ] || fail "run it as root (with sudo)"
	command -v systemctl >/dev/null || fail "systemd is required; run the binary or the container image instead"
fi

if command -v curl >/dev/null; then
	fetch() { curl -fsSL -o "$2" "$1"; }
elif command -v wget >/dev/null; then
	fetch() { wget -q -O "$2" "$1"; }
else
	fail "curl or wget is required"
fi

if command -v sha256sum >/dev/null; then
	sha256check() { sha256sum -c - >/dev/null; }
elif command -v shasum >/dev/null; then
	sha256check() { shasum -a 256 -c - >/dev/null; }
else
	fail "sha256sum or shasum is required to check the download"
fi

if [ -n "${INCENTRU_INSTALL_DIR:-}" ] && [ -z "$service" ]; then
	dir="$INCENTRU_INSTALL_DIR"
elif [ -n "$service" ] || [ "$(id -u)" = 0 ] || { [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; }; then
	dir=/usr/local/bin
else
	[ -n "${HOME:-}" ] || fail "HOME is not set; set INCENTRU_INSTALL_DIR to choose where incentru goes"
	dir="${HOME}/.local/bin"
fi
mkdir -p "$dir" || fail "cannot create ${dir}; set INCENTRU_INSTALL_DIR to a directory you can write"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
file="incentru_${os}_${arch}"
echo "Downloading ${file}"
fetch "${base}/${file}" "${tmp}/${file}"
fetch "${base}/checksums.txt" "${tmp}/checksums.txt"
(cd "$tmp" && grep " ${file}\$" checksums.txt | sha256check) ||
	fail "the download does not match its checksum"

# The public half of incentru's release key: the script trusts releases signed with it only.
if [ -n "${INCENTRU_RELEASE_KEY:-}" ]; then
	printf '%s\n' "$INCENTRU_RELEASE_KEY" >"${tmp}/release.pem"
else
	cat >"${tmp}/release.pem" <<'KEY'
-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEA7iJNJgWQDVERrEkAziSXCpCuB3TCZ11EyzfiPdUbqzk=
-----END PUBLIC KEY-----
KEY
fi
if command -v openssl >/dev/null &&
	openssl pkey -pubin -in "${tmp}/release.pem" -noout >/dev/null 2>&1 &&
	openssl pkeyutl -help 2>&1 | grep -q rawin; then
	fetch "${base}/manifest.json" "${tmp}/manifest.json" || fail "the release has no manifest.json"
	fetch "${base}/manifest.sig" "${tmp}/manifest.sig" || fail "the release has no manifest.sig"
	sed -n 's/.*"signature": *"\([^"]*\)".*/\1/p' "${tmp}/manifest.sig" |
		openssl base64 -d -A >"${tmp}/signature"
	{
		printf 'incentru-agent-release-v1\n'
		cat "${tmp}/manifest.json"
	} >"${tmp}/signed"
	openssl pkeyutl -verify -pubin -inkey "${tmp}/release.pem" -rawin -in "${tmp}/signed" \
		-sigfile "${tmp}/signature" >/dev/null 2>&1 ||
		fail "the release's signature does not check out, so nothing was installed"
	want="$(awk -v name="\"${file}\"," '$1 == "\"name\":" && $2 == name { found = 1; next }
		found && $1 == "\"sha256\":" { gsub(/[",]/, "", $2); print $2; exit }' "${tmp}/manifest.json")"
	[ -n "$want" ] || fail "the signed release lists no ${file}"
	(cd "$tmp" && echo "${want}  ${file}" | sha256check) ||
		fail "the download does not match the signed release, so nothing was installed"
	echo "Checked ${file} against the signed release"
elif [ -n "${INCENTRU_REQUIRE_SIGNATURE:-}" ]; then
	fail "the release's signature cannot be checked here: it needs OpenSSL 3 or newer"
else
	echo "Checked ${file} against checksums.txt only: checking the release's signature needs OpenSSL 3 or newer" >&2
fi

# Copied into the directory first, so the new file gets the directory's defaults (owner, SELinux
# label) rather than the temporary directory's, then renamed over any older incentru.
cp "${tmp}/${file}" "${dir}/.incentru.new" ||
	fail "cannot write in ${dir}; set INCENTRU_INSTALL_DIR or run with sudo"
chmod 0755 "${dir}/.incentru.new"
mv -f "${dir}/.incentru.new" "${dir}/incentru" || {
	rm -f "${dir}/.incentru.new"
	fail "cannot replace ${dir}/incentru; set INCENTRU_INSTALL_DIR or run with sudo"
}

if [ -n "$service" ]; then
	# The service (user, directories, unit, settings) is set up by incentru itself, the same way
	# the deb and rpm packages set it up. It reads INCENTRU_SETUP_KEY and INCENTRU_NAME from here.
	exec "${dir}/incentru" service install
fi

echo "$("${dir}/incentru" version) installed to ${dir}/incentru"
case ":${PATH:-}:" in
*":${dir}:"*) cmd=incentru ;;
*)
	cmd="${dir}/incentru"
	echo
	echo "${dir} is not on your PATH. Add it, for example:"
	echo "  echo 'export PATH=\"${dir}:\$PATH\"' >> ~/.profile"
	;;
esac

# The Client runs in the background for this user (a systemd user service or a launch agent) and
# is opened in the browser when there is one. It never runs as root.
opened=
if [ "$(id -u)" -ne 0 ]; then
	"${dir}/incentru" client --install --no-browser >/dev/null 2>&1 || true
	if { [ "$os" = darwin ] && [ -z "${SSH_CONNECTION:-}${SSH_TTY:-}" ]; } ||
		[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]; then
		"${dir}/incentru" >/dev/null 2>&1 && opened=1
	fi
fi
echo
if [ -n "$opened" ]; then
	echo "The InCentru Client is open in your browser."
fi
echo "Next: run '${cmd}' to open the Client. Try the demo, add incentru to your AI tool and"
echo "connect your systems there; or see '${cmd} --help'."
