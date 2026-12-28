# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

server=ldap://ldap.example.org
admin=cn=admin,dc=example,dc=org
base=ou=groups,dc=example,dc=org
password=EXAMPLE-DEMO-ONLY
filter='(&(objectClass=groupOfNames)(cn=tmp-*)(!(member=*)))'
# filter='(&(objectClass=groupOfNames)(cn=test-*)(!(member=*)))'

ldapsearch -x -LLL -o ldif-wrap=no -H "$server" -D "$admin" -w "$password" -b "$base" "$filter" 1.1 |
    sed -n 's/^dn: //p' |
    while IFS= read -r dn; do
        ldapdelete -x -H "$server" -D "$admin" -w "$password" "$dn"
    done
