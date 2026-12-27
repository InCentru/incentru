#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Builds the Linux AppImage.
#
# Usage: build-appimage.sh <version> <amd64|arm64> <incentru binary> <incentru-tray binary> <out file>
#
# appimagetool and the AppImage runtime are downloaded once into a cache directory, at fixed
# releases, and checked against the SHA-256 sums below. appimagetool runs on this machine
# (x86_64); the runtime embedded in the image is the one for the target architecture.
set -eu

[ $# -eq 5 ] || {
	echo "usage: $0 <version> <amd64|arm64> <incentru binary> <incentru-tray binary> <out file>" >&2
	exit 2
}
version=$1
goarch=$2
incentru=$3
tray=$4
out=$5

TOOL_URL=https://github.com/AppImage/appimagetool/releases/download/1.9.1/appimagetool-x86_64.AppImage
TOOL_SHA256=ed4ce84f0d9caff66f50bcca6ff6f35aae54ce8135408b3fa33abfc3cb384eb0
RUNTIME_BASE=https://github.com/AppImage/type2-runtime/releases/download/20251108
RUNTIME_X86_64_SHA256=2fca8b443c92510f1483a883f60061ad09b46b978b2631c807cd873a47ec260d
RUNTIME_AARCH64_SHA256=00cbdfcf917cc6c0ff6d3347d59e0ca1f7f45a6df1a428a0d6d8a78664d87444

case $goarch in
amd64)
	arch=x86_64
	runtime_sha=$RUNTIME_X86_64_SHA256
	;;
arm64)
	arch=aarch64
	runtime_sha=$RUNTIME_AARCH64_SHA256
	;;
*)
	echo "unknown architecture: $goarch" >&2
	exit 2
	;;
esac

here=$(cd "$(dirname "$0")" && pwd)
icon=$here/../icons/incentru-256.png
cache=${XDG_CACHE_HOME:-$HOME/.cache}/incentru-appimage
mkdir -p "$cache"

# fetch downloads $1 to the cache as $2 unless a copy with the sum $3 is already there.
fetch() {
	if ! (cd "$cache" && echo "$3  $2" | sha256sum -c --quiet - 2>/dev/null); then
		curl -fsSL --retry 5 --retry-all-errors -o "$cache/$2.part" "$1"
		mv -f "$cache/$2.part" "$cache/$2"
		(cd "$cache" && echo "$3  $2" | sha256sum -c --quiet -)
	fi
}

tool=appimagetool-1.9.1-x86_64.AppImage
runtime=runtime-20251108-$arch
fetch "$TOOL_URL" "$tool" "$TOOL_SHA256"
fetch "$RUNTIME_BASE/runtime-$arch" "$runtime" "$runtime_sha"
chmod +x "$cache/$tool"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
app=$work/incentru.AppDir
mkdir -p "$app/usr/bin"
install -m 0755 "$here/AppRun" "$app/AppRun"
install -m 0644 "$here/incentru.desktop" "$app/incentru.desktop"
install -m 0644 "$icon" "$app/incentru.png"
ln -s incentru.png "$app/.DirIcon"
install -m 0755 "$incentru" "$app/usr/bin/incentru"
install -m 0755 "$tray" "$app/usr/bin/incentru-tray"

mkdir -p "$(dirname "$out")"
ARCH=$arch VERSION=$version APPIMAGE_EXTRACT_AND_RUN=1 \
	"$cache/$tool" --runtime-file "$cache/$runtime" "$app" "$out"
