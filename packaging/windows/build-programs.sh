#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Builds incentru.exe and incentru-tray.exe for Windows, with the icon, product name and version
# that Windows shows in a file's properties. It runs on Linux, macOS and Windows.
#   build-programs.sh <version> <amd64|arm64> <folder to write them to>
# Then signs them with sign.sh, which does nothing without a signing certificate.
set -eu

if [ $# -ne 3 ]; then
	echo "usage: $0 <version> <amd64|arm64> <out folder>" >&2
	exit 2
fi
version=${1#v}
arch=$2
out=$3
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)

case $arch in
amd64 | arm64) ;;
*) echo "build-programs.sh: unknown arch $arch" >&2; exit 2 ;;
esac
mkdir -p "$out"
out=$(cd "$out" && pwd)
cd "$root"

# The flags are those .goreleaser.yaml builds the other systems' programs with.
ldflags="-s -w -X github.com/InCentru/incentru/internal/version.Version=$version"
build() {
	CGO_ENABLED=0 GOOS=windows GOARCH=$arch go build -trimpath -tags=release -ldflags "$2" -o "$out/$1.exe" "./cmd/$1"
	(cd "cmd/$1/winres" && go run github.com/tc-hib/go-winres@v0.3.3 patch --in winres.json --no-backup \
		--product-version "$version" --file-version "$version" "$out/$1.exe")
	# Every part of a program is built from source here: none carries another Windows program or DLL.
	if [ "$(LC_ALL=C grep -ao 'cannot be run in DOS mode' "$out/$1.exe" | wc -l)" -ne 1 ]; then
		echo "build-programs.sh: $1.exe holds another program or DLL" >&2
		exit 1
	fi
	chmod 755 "$out/$1.exe" # the patched file loses it, and Git Bash and WSL look at it
	"$here/sign.sh" "$out/$1.exe"
}
build incentru "$ldflags"
build incentru-tray "$ldflags -H=windowsgui"
