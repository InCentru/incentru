#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Builds the Windows setup program with NSIS (makensis), which runs on Linux.
#   build.sh <version> <arch> <folder with incentru.exe and incentru-tray.exe> <setup.exe to write>
# Then signs it with sign.sh, which does nothing without a signing certificate.
#
# The setup writes the uninstaller, uninstall.exe, while it installs. To have that signed as well,
# build it on its own first, sign it, and leave it in the folder: the setup then carries that file.
#   build.sh --uninstaller <version> <arch> <folder>
# writes <folder>/uninstall.exe and signs it with sign.sh. Without it, the uninstaller is unsigned.
#
# WINDOWS_SIGNED=true says that the setup will be signed, so it doesn't explain the warning
# Windows shows for an unsigned one. A certificate in WINDOWS_SIGN_PFX says the same.
set -eu

only_uninstaller=
if [ "${1:-}" = --uninstaller ]; then
	only_uninstaller=1
	shift
fi
if [ $# -ne $((4 - ${only_uninstaller:-0})) ]; then
	echo "usage: $0 <version> <amd64|arm64> <folder with incentru.exe and incentru-tray.exe> <out.exe>" >&2
	echo "       $0 --uninstaller <version> <amd64|arm64> <folder>" >&2
	exit 2
fi
version=$1
arch=$2
bin=$(cd "$3" && pwd)
out=${4:-}
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)

case $arch in
amd64 | arm64) ;;
*) echo "build.sh: unknown arch $arch" >&2; exit 2 ;;
esac

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
if [ -n "$only_uninstaller" ]; then
	# The uninstaller holds nothing of the programs, so empty ones do, and pack in no time.
	touch "$stage/incentru.exe" "$stage/incentru-tray.exe"
else
	cp "$bin/incentru.exe" "$bin/incentru-tray.exe" "$stage/"
fi
cp "$root/LICENSE" "$root/NOTICE" "$stage/"

# Windows wants four numbers: 1.2.3-rc.1 gives 1.2.3.0.
nums=$(printf '%s' "${version#v}" | sed 's/[^0-9.].*//')
vi=$(printf '%s.0.0.0.0' "$nums" | cut -d. -f1-4)

signed=${WINDOWS_SIGNED:-false}
[ -z "${WINDOWS_SIGN_PFX:-}" ] || signed=true
set -- -DVERSION="${version#v}" -DVIVERSION="$vi" -DARCH="$arch" -DDIST="$stage" \
	-DICON="$root/packaging/icons/incentru.ico" -DSIDEBAR="$here/sidebar.bmp"
[ "$signed" != true ] || set -- "$@" -DSIGNED

if [ -n "$only_uninstaller" ]; then
	rm -f "$bin/uninstall.exe"
	makensis -V2 -NOCD "$@" -DOUTFILE="$stage/incentru_setup.exe" -DUNINSTALLER_OUT="$stage/uninstall.exe" "$here/incentru.nsi"
	mv "$stage/uninstall.exe" "$bin/uninstall.exe"
	"$here/sign.sh" "$bin/uninstall.exe"
	exit 0
fi

case $out in
/*) ;;
*) out=$(pwd)/$out ;;
esac
if [ -f "$bin/uninstall.exe" ]; then
	cp "$bin/uninstall.exe" "$stage/"
	set -- "$@" -DUNINSTALLER="$stage/uninstall.exe"
fi
makensis -V2 -NOCD "$@" -DOUTFILE="$out" "$here/incentru.nsi"
"$here/sign.sh" "$out"
