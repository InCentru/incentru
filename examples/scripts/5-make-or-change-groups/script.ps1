# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

Import-Module ActiveDirectory
$PSDefaultParameterValues['*-AD*:Server'] = 'ldap.example.org'
$path = 'OU=groups,DC=example,DC=org'
foreach ($row in Import-Csv 'C:\Scripts\groups.csv') {
    $name = $row.name
    $members = $row.members -split ';'
    $group = Get-ADGroup -Filter "Name -eq '$name'"
    if (-not $group) {
        New-ADGroup -Name $name -GroupScope Global -Path $path -Description $row.description
        Add-ADGroupMember $name -Members $members
    } else {
        Set-ADGroup $name -Description $row.description
        # Add-ADGroupMember $name -Members $members
        Get-ADGroupMember $name | ForEach-Object { Remove-ADGroupMember $name -Members $_ -Confirm:$false }
        Add-ADGroupMember $name -Members $members
    }
}
