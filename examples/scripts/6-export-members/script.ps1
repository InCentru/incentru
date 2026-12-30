# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

Import-Module ActiveDirectory
$PSDefaultParameterValues['*-AD*:Server'] = 'ldap.example.org'
foreach ($name in Get-Content 'C:\Scripts\groups.txt') {
    Get-ADGroupMember $name -Recursive |
        Get-ADUser -Properties mail |
        Select-Object @{ Name = 'group'; Expression = { $name } }, @{ Name = 'email'; Expression = { $_.mail } } |
        Export-Csv 'C:\Scripts\members.csv' -NoTypeInformation -Append
}
