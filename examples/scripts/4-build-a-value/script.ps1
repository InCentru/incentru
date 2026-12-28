# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

$server = 'ldap://ldap.example.org'
$admin = 'cn=admin,dc=example,dc=org'
Import-Csv 'C:\Scripts\people.csv' | ForEach-Object {
    $code = "$($_.department)-$($_.site)-$($_.number)"
    $name = ldapsearch -x -LLL -o ldif-wrap=no -H $server -D $admin -w 'EXAMPLE-DEMO-ONLY' `
        -b 'ou=people,dc=example,dc=org' "(mail=$($_.email))" 1.1 | Where-Object { $_ -like 'dn: *' }
    @"
$name
changetype: modify
add: businessCategory
businessCategory: $code

"@ | ldapmodify -x -H $server -D $admin -w 'EXAMPLE-DEMO-ONLY'
}
