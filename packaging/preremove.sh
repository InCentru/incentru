#!/bin/sh
# deb prerm / rpm %preun: when the package is removed, not when it is upgraded, stop the service
# and delete root's copy of the release it ran.
set -e
case "${1:-}" in
remove | 0)
	if command -v systemctl >/dev/null 2>&1; then
		systemctl disable --now incentru || true
	fi
	rm -rf /var/cache/incentru
	;;
esac
