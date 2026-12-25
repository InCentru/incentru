#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# goreleaser runs this after each build. For Windows it puts the program from build/windows/<arch>,
# built by build-programs.sh and signed when there is a certificate, in the place of goreleaser's
# own build, so the archives, the checksums and the self-update manifests hold that one.
#   use-built.sh <os> <arch> <goreleaser's build>
# Without that folder goreleaser's build stays, unless WINDOWS_PROGRAMS=required.
set -eu

os=$1
arch=$2
path=$3
[ "$os" = windows ] || exit 0

built=$(cd "$(dirname "$0")/../.." && pwd)/build/windows/$arch/$(basename "$path")
if [ -f "$built" ]; then
	cp "$built" "$path"
elif [ "${WINDOWS_PROGRAMS:-}" = required ]; then
	echo "use-built.sh: $built is missing" >&2
	exit 1
fi
