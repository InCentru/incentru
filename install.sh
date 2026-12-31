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
#
# With a screen, the desktop app is installed too: on Linux incentru-tray (checked against the
# release's signed desktop-manifest.json) beside incentru, on a Mac InCentru.app from
# incentru_macos.dmg. Servers, root and setup-key installs get the plain binary only.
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
fetch "${base}/checksums.txt" "${tmp}/checksums.txt"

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
can_verify=
if command -v openssl >/dev/null &&
	openssl pkey -pubin -in "${tmp}/release.pem" -noout >/dev/null 2>&1 &&
	openssl pkeyutl -help 2>&1 | grep -q rawin; then
	can_verify=1
fi

# check_signed <manifest> <signature> <schema line> <file name>: stops unless the manifest in
# $tmp is signed with the release key and lists the file in $tmp with the hash it has.
check_signed() {
	sed -n 's/.*"signature": *"\([^"]*\)".*/\1/p' "${tmp}/$2" |
		openssl base64 -d -A >"${tmp}/signature"
	{
		printf '%s\n' "$3"
		cat "${tmp}/$1"
	} >"${tmp}/signed"
	openssl pkeyutl -verify -pubin -inkey "${tmp}/release.pem" -rawin -in "${tmp}/signed" \
		-sigfile "${tmp}/signature" >/dev/null 2>&1 ||
		fail "the release's signature does not check out, so nothing was installed"
	want="$(awk -v name="\"$4\"," '$1 == "\"name\":" && $2 == name { found = 1; next }
		found && $1 == "\"sha256\":" { gsub(/[",]/, "", $2); print $2; exit }' "${tmp}/$1")"
	[ -n "$want" ] || fail "the signed release lists no $4"
	(cd "$tmp" && echo "${want}  $4" | sha256check) ||
		fail "the download does not match the signed release, so nothing was installed"
}

# Downloads the plain binary, checks it and puts it in $dir.
install_binary() {
	file="incentru_${os}_${arch}"
	echo "Downloading ${file}"
	fetch "${base}/${file}" "${tmp}/${file}"
	(cd "$tmp" && grep " ${file}\$" checksums.txt | sha256check) ||
		fail "the download does not match its checksum"
	if [ -n "$can_verify" ]; then
		fetch "${base}/manifest.json" "${tmp}/manifest.json" || fail "the release has no manifest.json"
		fetch "${base}/manifest.sig" "${tmp}/manifest.sig" || fail "the release has no manifest.sig"
		check_signed manifest.json manifest.sig incentru-agent-release-v1 "$file"
		echo "Checked ${file} against the signed release"
	elif [ -n "${INCENTRU_REQUIRE_SIGNATURE:-}" ]; then
		fail "the release's signature cannot be checked here: it needs OpenSSL 3 or newer"
	else
		echo "Checked ${file} against checksums.txt only: checking the release's signature needs OpenSSL 3 or newer" >&2
	fi
	install_file "${tmp}/${file}" incentru
}

# Copied into the directory first, so the new file gets the directory's defaults (owner, SELinux
# label) rather than the temporary directory's, then renamed over any older file.
install_file() {
	cp "$1" "${dir}/.$2.new" ||
		fail "cannot write in ${dir}; set INCENTRU_INSTALL_DIR or run with sudo"
	chmod 0755 "${dir}/.$2.new"
	mv -f "${dir}/.$2.new" "${dir}/$2" || {
		rm -f "${dir}/.$2.new"
		fail "cannot replace ${dir}/$2; set INCENTRU_INSTALL_DIR or run with sudo"
	}
}

# On a Mac with a screen, the app comes as a disk image: InCentru.app goes into Applications and
# incentru is a link to the command inside it. Sets bundle; any failure leaves it empty.
install_mac_app() {
	dmg="incentru_macos.dmg"
	echo "Downloading ${dmg}"
	fetch "${base}/${dmg}" "${tmp}/${dmg}" &&
		(cd "$tmp" && grep " ${dmg}\$" checksums.txt | sha256check) || return 1
	mkdir -p "${tmp}/mnt" &&
		hdiutil attach -nobrowse -readonly -mountpoint "${tmp}/mnt" "${tmp}/${dmg}" >/dev/null || return 1
	apps=/Applications
	[ -w "$apps" ] || apps="${HOME}/Applications"
	if mkdir -p "$apps" && [ -d "${tmp}/mnt/InCentru.app" ] &&
		ditto "${tmp}/mnt/InCentru.app" "${apps}/InCentru.app" &&
		ln -sf "${apps}/InCentru.app/Contents/MacOS/incentru" "${dir}/incentru"; then
		hdiutil detach "${tmp}/mnt" >/dev/null 2>&1 || true
		bundle="${apps}/InCentru.app"
		return 0
	fi
	hdiutil detach "${tmp}/mnt" >/dev/null 2>&1 || true
	return 1
}

# On a Linux desktop the app comes as incentru-tray, checked against checksums.txt and the
# release's signed desktop manifest. Sets tray; a release without the app, or a download that
# does not check out, leaves it empty.
install_tray() {
	name="incentru-tray_linux_${arch}"
	fetch "${base}/desktop-manifest.json" "${tmp}/desktop-manifest.json" 2>/dev/null &&
		fetch "${base}/desktop-manifest.sig" "${tmp}/desktop-manifest.sig" 2>/dev/null || return 0
	if [ -z "$can_verify" ]; then
		echo "Not installing the app: checking its signature needs OpenSSL 3 or newer" >&2
		return 0
	fi
	echo "Downloading ${name}"
	fetch "${base}/${name}" "${tmp}/${name}" 2>/dev/null || return 0
	if ! (cd "$tmp" && grep " ${name}\$" checksums.txt | sha256check); then
		echo "Not installing the app: the download does not match its checksum" >&2
		return 0
	fi
	# A subshell, so a failed check ends the check and not the script.
	(check_signed desktop-manifest.json desktop-manifest.sig incentru-app-release-v1 "$name") || return 0
	install_file "${tmp}/${name}" incentru-tray && tray=1
	return 0
}

bundle=
tray=
# The dmg is checked against checksums.txt only, which is no stronger than the plain binary's check
# without OpenSSL 3. Where the release's signature can be checked, or must be, the plain binary is
# installed instead.
if [ "$os" = darwin ] && [ -z "$service" ] && [ "$(id -u)" -ne 0 ] &&
	[ -z "${SSH_CONNECTION:-}${SSH_TTY:-}" ] && command -v hdiutil >/dev/null; then
	if [ -z "$can_verify" ] && [ -z "${INCENTRU_REQUIRE_SIGNATURE:-}" ]; then
		install_mac_app || bundle=
	else
		echo "For the app, open ${base}/incentru_macos.dmg and drag InCentru.app to Applications."
	fi
fi
if [ -z "$bundle" ]; then
	install_binary
fi
if [ "$os" = linux ] && [ -z "$service" ] && [ "$(id -u)" -ne 0 ] &&
	[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]; then
	install_tray
fi

if [ -n "$service" ]; then
	# The service (user, directories, unit, settings) is set up by incentru itself, the same way
	# the Linux packages set it up. It reads INCENTRU_SETUP_KEY and INCENTRU_NAME from here.
	exec "${dir}/incentru" service install
fi

echo "$("${dir}/incentru" version) installed to ${dir}/incentru"
# A server that runs already goes on with the new version, when this is the program it runs. The
# Linux packages bring a program of their own, /usr/bin/incentru.
if [ "$(id -u)" -eq 0 ] && command -v systemctl >/dev/null && systemctl is-active --quiet incentru; then
	runs="$(systemctl show --property=ExecStart incentru | sed -n 's/^ExecStart={ path=\([^;]*[^; ]\) *;.*/\1/p' | head -n 1)"
	if [ -n "$runs" ] && [ "$(readlink -f "$runs")" = "$(readlink -f "${dir}/incentru")" ]; then
		systemctl restart incentru && echo "The incentru service started again to run it."
	else
		echo "The incentru service was not updated: it runs ${runs:-another program}. To update it, run"
		echo "'sudo incentru update', or install the newer package if it came from one."
	fi
fi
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
# is opened when there is a screen: as the app when it is installed, otherwise in the browser. It
# never runs as root.
opened=
if [ "$(id -u)" -ne 0 ]; then
	"${dir}/incentru" client --install --no-browser >/dev/null 2>&1 || true
	if [ -n "$bundle" ]; then
		open "$bundle" >/dev/null 2>&1 && opened=app
	elif [ -n "$tray" ]; then
		if "${dir}/incentru-tray" --check >/dev/null 2>&1; then
			nohup "${dir}/incentru-tray" >/dev/null 2>&1 &
			opened=app
		else
			echo "The app window needs libwebkit2gtk-4.1-0 (webkit2gtk4.1 on Fedora, webkit2gtk-4.1 on Arch Linux); install it to use the app."
		fi
	fi
	if [ -z "$opened" ] &&
		{ { [ "$os" = darwin ] && [ -z "${SSH_CONNECTION:-}${SSH_TTY:-}" ]; } ||
			[ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]; }; then
		"${dir}/incentru" >/dev/null 2>&1 && opened=browser
	fi
fi
echo
if [ "$opened" = app ]; then
	echo "The InCentru app is open."
elif [ -n "$opened" ]; then
	echo "The InCentru Client is open in your browser."
fi
echo "Next: run '${cmd}' to open the Client. Try the demo, add incentru to your AI tool and"
echo "connect your systems there; or see '${cmd} --help'."
if [ -n "${HOME:-}" ]; then
	case "$dir" in
	"$HOME"/*) echo "For a server, install incentru for the whole machine with: curl -fsSL https://get.incentru.com | sudo sh" ;;
	esac
fi
