# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

$bind = @('-x', '-H', 'ldap://ldap.example.org', '-D', 'cn=admin,dc=example,dc=org', '-w', 'EXAMPLE-DEMO-ONLY')
function Members($name, $dn) {
    $lines = ldapsearch @bind -LLL -o ldif-wrap=no -b $dn -s base '(objectClass=*)' member mail
    foreach ($line in $lines) {
        if ($line -like 'member: *') { Members $name $line.Substring(8) }
        if ($line -like 'mail: *') {
            [pscustomobject]@{ group = $name; email = $line.Substring(6) }
        }
    }
}

Get-Content 'C:\Scripts\groups.txt' | ForEach-Object {
    Members $_ "cn=$_,ou=groups,dc=example,dc=org"
} | Sort-Object group,email -Unique | Export-Csv 'C:\Scripts\members.csv' -NoTypeInformation
