#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Builds the incentru app for Linux in an Ubuntu 22.04 container, so it runs on systems with
# glibc 2.35 or later. Another architecture than the host's needs QEMU registered with Docker
# (docker/setup-qemu-action in GitHub Actions). Any extra arguments go to `docker run`.
#   build-tray-linux.sh <version> <amd64|arm64> <file to write> [docker run options]
set -eu

if [ $# -lt 3 ]; then
	echo "usage: $0 <version> <amd64|arm64> <out> [docker run options]" >&2
	exit 2
fi
version=$1
arch=$2
out=$3
shift 3
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
case $arch in
amd64 | arm64) ;;
*)
	echo "$0: no Linux app build for $arch" >&2
	exit 2
	;;
esac
go=$(sed -n 's/^toolchain go//p' "$root/go.mod")
[ -n "$go" ] || go=$(sed -n 's/^go //p' "$root/go.mod")
mkdir -p "$(dirname "$out")"
outdir=$(cd "$(dirname "$out")" && pwd)
name=$(basename "$out")

# The Go archive is checked against the checksum go.dev publishes for it.
docker run --rm --platform "linux/$arch" "$@" \
	-v "$root:/src:ro" -v "$outdir:/out" -e GO_VERSION="$go" -e VERSION="$version" -e ARCH="$arch" -e NAME="$name" \
	-e HOST_UID="$(id -u)" -e HOST_GID="$(id -g)" \
	ubuntu:22.04 sh -euc '
		export DEBIAN_FRONTEND=noninteractive
		apt-get update -qq
		apt-get install -qq -y --no-install-recommends ca-certificates curl gcc libc6-dev pkg-config \
			libgtk-3-dev libwebkit2gtk-4.1-dev python3 >/dev/null
		file="go$GO_VERSION.linux-$ARCH.tar.gz"
		sum=$(curl -fsSL --retry 5 --retry-all-errors "https://go.dev/dl/?mode=json&include=all" | python3 -c "
import json, sys
for r in json.load(sys.stdin):
    for f in r[\"files\"]:
        if f[\"filename\"] == sys.argv[1]:
            print(f[\"sha256\"])
" "$file")
		[ -n "$sum" ] || { echo "no checksum for $file" >&2; exit 1; }
		curl -fsSL --retry 5 --retry-all-errors -o "/tmp/$file" "https://go.dev/dl/$file"
		echo "$sum  /tmp/$file" | sha256sum -c - >/dev/null
		tar -C /usr/local -xzf "/tmp/$file"
		export PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local GOFLAGS=-buildvcs=false
		cp -r /src /build
		/build/packaging/desktop/build-tray.sh "$VERSION" linux "$ARCH" "/out/$NAME" >/dev/null
		chown "$HOST_UID:$HOST_GID" "/out/$NAME"
	'
echo "$out"
