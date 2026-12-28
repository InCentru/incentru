# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

$password = ConvertTo-SecureString 'Winter2019!' -AsPlainText -Force
$admin = New-Object System.Management.Automation.PSCredential('EXAMPLE\admin', $password)
$cutoff = (Get-Date).AddDays(-180)
# $cutoff = (Get-Date).AddDays(-90)
$unused = Get-ADUser -Server ldap.example.org -Credential $admin -SearchBase 'OU=people,DC=example,DC=org' `
    -Filter 'Enabled -eq $true' -Properties LastLogonDate |
    Where-Object { $_.LastLogonDate -and $_.LastLogonDate -lt $cutoff }
$unused | Format-Table Name, LastLogonDate
Read-Host 'Press Enter to turn these off, Ctrl+C to stop'
$unused | Disable-ADAccount -Server ldap.example.org -Credential $admin
