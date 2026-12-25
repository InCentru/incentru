# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

p=$(ldapsearch -x -LLL -H "$LDAP_URI" -D "$LDAP_BIND_DN" -w "$LDAP_PASSWORD" -b dc=example,dc=org '(cn=Mei Chen)' uid mail)
echo "$p"
mail=$(sed -n 's/^mail: //p' <<<"$p")
curl -s -G -u "$HELPDESK_LOGIN" "$HELPDESK/api/v2/search" --data-urlencode "query=type:ticket requester:$mail" | jq -r '.results[] | "\(.id) \(.status) \(.created_at) \(.subject)"'
