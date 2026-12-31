# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

$wanted = (Import-Csv 'C:\Staff\members.csv').Login
$current = (Get-ADGroupMember Engineering).SamAccountName
foreach ($login in $wanted) {
    if ($login -notin $current) { Add-ADGroupMember Engineering -Members $login }
}
foreach ($login in $current) {
    if ($login -notin $wanted) { Remove-ADGroupMember Engineering -Members $login -Confirm:$false }
}
