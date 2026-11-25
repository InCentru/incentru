#!/bin/sh
# deb prerm / rpm %preun: stop the service when the package is removed, not when it is upgraded.
set -e
case "${1:-}" in
remove | 0)
	if command -v systemctl >/dev/null 2>&1; then
		systemctl disable --now incentru || true
	fi
	;;
esac
