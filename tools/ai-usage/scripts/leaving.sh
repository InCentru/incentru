# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

ldap=(-x -H "$LDAP_URI" -D "$LDAP_BIND_DN" -w "$LDAP_PASSWORD")
find() { ldapsearch "${ldap[@]}" -LLL -b dc=example,dc=org "$1" "$2" | sed -n "s/^$2: //p"; }
uid=$(find '(cn=Mei Chen)' uid)
dn="uid=$uid,ou=people,dc=example,dc=org"
{
  printf 'dn: %s\nchangetype: modify\nreplace: pwdAccountLockedTime\npwdAccountLockedTime: 000001010000Z\n' "$dn"
  find "(member=$dn)" cn | while read -r group; do
    printf '\ndn: cn=%s,ou=groups,dc=example,dc=org\nchangetype: modify\ndelete: member\nmember: %s\n' "$group" "$dn"
  done
} | ldapmodify "${ldap[@]}"
users="$SITE/wp-json/wp/v2/users"
id=$(curl -s -u "$WP_LOGIN" "$users?search=$uid@example.org&_fields=id" | jq '.[0].id')
curl -s -u "$WP_LOGIN" -X POST -H 'Content-Type: application/json' -d '{"roles":["subscriber"]}' "$users/$id?context=edit&_fields=id,username,roles"
