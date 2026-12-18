#!/bin/sh
# deb postinst / rpm %post: the service user, its state directory, and a start once there is
# something to enrol with (a setup key) or an identity already.
set -e

if ! id incentru >/dev/null 2>&1; then
	useradd --system --home-dir /var/lib/incentru --shell /usr/sbin/nologin incentru
fi
install -d -m 0700 -o incentru -g incentru /var/lib/incentru
chmod 0600 /etc/incentru/incentru.env

# Register the incentru:// link handler with the desktop.
command -v update-desktop-database >/dev/null 2>&1 && update-desktop-database -q /usr/share/applications || true

command -v systemctl >/dev/null 2>&1 || exit 0
systemctl daemon-reload || true
if grep -q '^INCENTRU_SETUP_KEY=.' /etc/incentru/incentru.env ||
	[ -f /var/lib/incentru/identity.json ]; then
	systemctl enable incentru || true
	systemctl restart incentru || true
else
	echo "incentru: put INCENTRU_SETUP_KEY=<setup key> in /etc/incentru/incentru.env," \
		"then run 'systemctl enable --now incentru'."
fi
