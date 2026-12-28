# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

$server = 'ldap://ldap.example.org'
$admin = 'cn=admin,dc=example,dc=org'
$password = 'EXAMPLE-DEMO-ONLY'
$cutoff = (Get-Date).ToUniversalTime().AddDays(-180).ToString("yyyyMMddHHmmss'Z'")
$filter = "(&(objectClass=inetOrgPerson)(authTimestamp=*)(authTimestamp<=$cutoff)(!(pwdAccountLockedTime=*)))"
$names = ldapsearch -x -LLL -o ldif-wrap=no -H $server -D $admin -w $password `
    -b 'ou=people,dc=example,dc=org' $filter 1.1 | Where-Object { $_ -like 'dn: *' }
$names
if ((Read-Host 'Turn these accounts off? Type YES') -eq 'YES') {
    foreach ($name in $names) {
        @"
$name
changetype: modify
replace: pwdAccountLockedTime
pwdAccountLockedTime: 000001010000Z

"@ | ldapmodify -x -H $server -D $admin -w $password
    }
}
