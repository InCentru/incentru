# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

Import-Module ActiveDirectory
$password = ConvertTo-SecureString 'Winter2019!' -AsPlainText -Force
$admin = New-Object System.Management.Automation.PSCredential('EXAMPLE\admin', $password)
$count = 0
foreach ($row in Import-Csv 'C:\Scripts\people.csv') {
    $mail = $row.email
    $code = $row.department + '-' + $row.site + '-' + $row.number
    # $code = $row.department + $row.number
    $user = Get-ADUser -Server ldap.example.org -Credential $admin -Filter "mail -eq '$mail'"
    Set-ADUser $user -Server ldap.example.org -Credential $admin -Add @{ businessCategory = $code }
    $count++
}
