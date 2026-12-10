#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Builds the Windows setup program with NSIS (makensis), which runs on Linux.
#   build.sh <version> <arch> <folder with incentru.exe and incentru-tray.exe> <setup.exe to write>
# Then signs it with sign.sh, which does nothing without a signing certificate.
set -eu

if [ $# -ne 4 ]; then
	echo "usage: $0 <version> <amd64|arm64> <folder with incentru.exe and incentru-tray.exe> <out.exe>" >&2
	exit 2
fi
version=$1
arch=$2
bin=$3
out=$4
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)

case $arch in
amd64 | arm64) ;;
*) echo "build.sh: unknown arch $arch" >&2; exit 2 ;;
esac

stage=$(mktemp -d)
trap 'rm -rf "$stage"' EXIT
cp "$bin/incentru.exe" "$bin/incentru-tray.exe" "$stage/"
cp "$root/LICENSE" "$root/NOTICE" "$stage/"

# Windows wants four numbers: 1.2.3-rc.1 gives 1.2.3.0.
nums=$(printf '%s' "${version#v}" | sed 's/[^0-9.].*//')
vi=$(printf '%s.0.0.0.0' "$nums" | cut -d. -f1-4)

case $out in
/*) ;;
*) out=$(pwd)/$out ;;
esac
makensis -V2 -NOCD \
	-DVERSION="${version#v}" -DVIVERSION="$vi" -DARCH="$arch" \
	-DDIST="$stage" -DOUTFILE="$out" -DICON="$root/packaging/icons/incentru.ico" -DSIDEBAR="$here/sidebar.bmp" \
	"$here/incentru.nsi"
"$here/sign.sh" "$out"
