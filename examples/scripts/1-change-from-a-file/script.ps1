# Example of an old script. Don't run it.
# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0

$site = 'https://website.example.org/api'
$headers = @{ Authorization = 'Bearer EXAMPLE-DEMO-ONLY' }
$missing = @()
Import-Csv 'C:\Scripts\people.csv' | ForEach-Object {
    $email = $_.person
    $user = Invoke-RestMethod "$site/users?email=$email" -Headers $headers
    if ($user) {
        $body = @{ role = $_.role } | ConvertTo-Json
        Invoke-RestMethod "$site/users/$($user.id)" -Method Patch -Headers $headers `
            -ContentType 'application/json' -Body $body | Out-Null
    } else {
        $missing += $email
    }
}
$missing | Set-Content 'C:\Scripts\missing.txt'
