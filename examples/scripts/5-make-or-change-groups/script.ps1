# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

$base = 'ou=groups,dc=example,dc=org'
$bind = @('-x', '-H', 'ldap://ldap.example.org', '-D', 'cn=admin,dc=example,dc=org', '-w', 'EXAMPLE-DEMO-ONLY')
Import-Csv 'C:\Scripts\groups.csv' | ForEach-Object {
    $group = $_
    $dn = "cn=$($group.name),$base"
    $members = ($group.members -split ';' | ForEach-Object { "member: uid=$_,ou=people,dc=example,dc=org" }) -join "`n"
    if (ldapsearch @bind -LLL -b $base "(cn=$($group.name))" 1.1) {
        @"
dn: $dn
changetype: modify
replace: description
description: $($group.description)
-
replace: member
$members

"@ | ldapmodify @bind
    } else {
        @"
dn: $dn
objectClass: groupOfNames
cn: $($group.name)
description: $($group.description)
$members

"@ | ldapadd @bind
    }
}
