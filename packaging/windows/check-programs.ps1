# Copyright 2026 The InCentru owners
# SPDX-License-Identifier: Apache-2.0
#
# Checks Windows programs as Windows sees them: each names the product InCentru and the version
# and, with -Signed, has a valid signature with a timestamp. -Publisher also names who signed.
#   check-programs.ps1 -Version 1.2.3 [-Signed] [-Publisher <name>] <file>...
param(
  [Parameter(Mandatory)] [string] $Version,
  [switch] $Signed,
  [string] $Publisher,
  [Parameter(Mandatory, ValueFromRemainingArguments)] [string[]] $Files
)
$ErrorActionPreference = 'Stop'

foreach ($file in $Files) {
  $info = (Get-Item -LiteralPath $file).VersionInfo
  # NSIS pads these with spaces.
  $product = "$($info.ProductName)".Trim(); $has = "$($info.ProductVersion)".Trim()
  if ($product -ne 'InCentru' -or $has -ne $Version) { throw "$file is `"$product`" $has, not InCentru $Version" }
  $line = "$file $has"
  if ($Signed) {
    $sig = Get-AuthenticodeSignature -LiteralPath $file
    if ($sig.Status -ne 'Valid') { throw "$file has no valid signature: $($sig.Status) $($sig.StatusMessage)" }
    if (-not $sig.TimeStamperCertificate) { throw "$file has no timestamp, so its signature ends with the certificate" }
    $name = $sig.SignerCertificate.GetNameInfo([System.Security.Cryptography.X509Certificates.X509NameType]::SimpleName, $false)
    if ($Publisher -and $name -ne $Publisher) { throw "$file is signed by $name, not $Publisher" }
    $line += ", signed by $name"
  }
  Write-Output $line
}
