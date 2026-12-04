#!/bin/sh
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Provisions the test domain EXAMPLE.ORG on first start, then runs the domain controller.
#   AD_ADMIN_PASSWORD  the Administrator password (required)
#   /certs/server.pem, server.key and ca.pem  optional: the certificate, its key and its CA for
#                                             LDAPS and StartTLS; without them Samba makes its own
set -eu

: "${AD_ADMIN_PASSWORD:?set AD_ADMIN_PASSWORD}"

if [ ! -f /var/lib/samba/private/sam.ldb ]; then
	rm -f /etc/samba/smb.conf
	# The domain has no DNS server, so the DC does not try to register itself in one.
	# xattr_tdb keeps the sysvol ACLs in a database instead of kernel security xattrs, so the
	# container needs no extra privileges.
	samba-tool domain provision --server-role=dc --realm=EXAMPLE.ORG --domain=EXAMPLE \
		--host-name=dc1 --dns-backend=NONE --use-rfc2307 --adminpass="$AD_ADMIN_PASSWORD" \
		--option="vfs objects = dfs_samba4 acl_xattr xattr_tdb" \
		--option="dns update command = /bin/true"
	# Lock an account after three wrong passwords, and let tests change a password right away.
	samba-tool domain passwordsettings set --min-pwd-age=0 --account-lockout-threshold=3 \
		--account-lockout-duration=30 --reset-account-lockout-after=30

	# A password stops working as soon as it is reset: Samba otherwise accepts the previous one
	# for an hour.
	sed -i '/^\[global\]/a\
	old password allowed period = 0' /etc/samba/smb.conf

	# Custom attributes, as a directory's own schema extensions would add them.
	ldbmodify -H /var/lib/samba/private/sam.ldb --option="dsdb:schema update allowed"=true /schema-attributes.ldif
	ldbmodify -H /var/lib/samba/private/sam.ldb --option="dsdb:schema update allowed"=true /schema-user.ldif

	if [ -f /certs/server.pem ] && [ -f /certs/server.key ] && [ -f /certs/ca.pem ]; then
		tls=/var/lib/samba/private/tls
		mkdir -p "$tls"
		cp /certs/server.pem "$tls/cert.pem"
		cp /certs/server.key "$tls/key.pem"
		chmod 600 "$tls/key.pem"
		cp /certs/ca.pem "$tls/ca.pem"
		sed -i "/^\[global\]/a\\
	tls enabled = yes\\
	tls keyfile = $tls/key.pem\\
	tls certfile = $tls/cert.pem\\
	tls cafile = $tls/ca.pem" /etc/samba/smb.conf
	fi
fi

exec samba --foreground --no-process-group --debug-stdout
