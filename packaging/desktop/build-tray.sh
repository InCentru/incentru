#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Builds the incentru app (incentru-tray) for Linux or macOS, which needs cgo: GTK and WebKitGTK
# 4.1 on Linux, Cocoa and WebKit on macOS. Runs on the system it builds for; on macOS it builds
# either architecture.
#   build-tray.sh <version> <linux|darwin> <amd64|arm64> <file to write>
set -eu

if [ $# -ne 4 ]; then
	echo "usage: $0 <version> <linux|darwin> <amd64|arm64> <out>" >&2
	exit 2
fi
version=${1#v}
goos=$2
goarch=$3
out=$4
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)

case $goos/$goarch in
linux/amd64 | linux/arm64) ;;
darwin/amd64) export CC="clang -arch x86_64" MACOSX_DEPLOYMENT_TARGET=13.0 ;;
darwin/arm64) export CC="clang -arch arm64" MACOSX_DEPLOYMENT_TARGET=13.0 ;;
*)
	echo "$0: no app build for $goos/$goarch" >&2
	exit 2
	;;
esac

mkdir -p "$(dirname "$out")"
out=$(cd "$(dirname "$out")" && pwd)/$(basename "$out")
cd "$root"
# The desktop tag builds the window; release leaves out the key that signs main-branch builds,
# as in the other release builds.
CGO_ENABLED=1 GOOS=$goos GOARCH=$goarch go build -trimpath -tags "desktop release" \
	-ldflags "-s -w -X github.com/InCentru/incentru/internal/version.Version=$version" \
	-o "$out" ./cmd/incentru-tray
echo "$out"
