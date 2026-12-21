#requires -Version 5.1
<#
.SYNOPSIS
  Deploy dist/wisputer_<version>_arm64.deb to a Cardputer Zero over SSH.
.DESCRIPTION
  Uploads the .deb with scp (SSH key auth), installs it with
  `sudo -S -p '' dpkg -i` (the device password is read securely and sent to
  sudo only on stdin; it is never stored, logged or put on a command line),
  then verifies the service, `wisputer doctor` and the login page.
  Does not modify apt sources/preferences, Tailscale, ZeroDesk or any other
  installed package.
.PARAMETER Version
  Version to deploy; defaults to the VERSION file (or 0.1.0).
.PARAMETER HostName
  SSH target, default cardputer.lan.
.PARAMETER SkipVerify
  Skip the post-install verification checks.
#>
param(
    [string]$Version = '',
    [string]$HostName = 'cardputer.lan',
    [switch]$SkipVerify
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot

if (-not $Version) {
    $vf = Join-Path $root 'VERSION'
    if (Test-Path $vf) { $Version = (Get-Content $vf -Raw).Trim() } else { $Version = '0.1.0' }
}
$Version = $Version.TrimStart('v')
$debName = "wisputer_${Version}_arm64.deb"
$deb = Join-Path $root "dist\$debName"
if (-not (Test-Path $deb)) {
    throw "missing $deb - run scripts/build.ps1 (or scripts/build.sh in WSL) first"
}

$remotePath = "/tmp/$debName"
Write-Host "Uploading $debName to ${HostName}:$remotePath (scp, key auth)..."
& scp -o BatchMode=yes -o ConnectTimeout=15 $deb "${HostName}:$remotePath"
if ($LASTEXITCODE -ne 0) { throw "scp failed (exit $LASTEXITCODE); check SSH key access to $HostName" }

$sec = Read-Host -AsSecureString "Device password for sudo on $HostName (input hidden, not stored or logged)"
$bstr = [System.Runtime.InteropServices.Marshal]::SecureStringToBSTR($sec)
try {
    $plain = [System.Runtime.InteropServices.Marshal]::PtrToStringBSTR($bstr)
} finally {
    [System.Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr)
}
if ([string]::IsNullOrEmpty($plain)) { throw "no password entered" }

# `$?` / `$rc` must reach the remote shell literally, so they are escaped.
$remoteCmd = "sudo -S -p '' dpkg -i $remotePath; rc=`$?; rm -f $remotePath; exit `$rc"
Write-Host "Installing on $HostName via sudo dpkg -i..."
try {
    # sudo -S reads the password from stdin; -p '' suppresses the prompt.
    $plainWithNewline = $plain + "`n"
    $plainWithNewline | & ssh -o BatchMode=yes -o ConnectTimeout=15 $HostName $remoteCmd
    $rc = $LASTEXITCODE
} finally {
    $plain = $null
    $plainWithNewline = $null
    $remoteCmd = $null
}
if ($rc -ne 0) { throw "dpkg -i failed on $HostName (exit $rc)" }

if (-not $SkipVerify) {
    Write-Host "Verifying service, doctor and login page..."
    $verifyCmd = "systemctl is-active wisputer.service && /usr/bin/wisputer doctor --config /etc/wisputer/config.json && curl -fsS -o /dev/null -w 'http_login=%{http_code}\n' http://127.0.0.1:8080/login"
    & ssh -o BatchMode=yes -o ConnectTimeout=15 $HostName $verifyCmd
    if ($LASTEXITCODE -ne 0) {
        Write-Warning "post-install verification failed; check 'systemctl status wisputer' and 'journalctl -u wisputer -n 50' on $HostName"
        exit 1
    }
}

Write-Host ""
Write-Host "wisputer $Version installed on $HostName."
Write-Host "  Web UI : http://${HostName}:8080  (login with the device user password)"
Write-Host "  TUI    : open the Wisputer app on the device, or run 'ssh $HostName' then 'wisputer tui'"
Write-Host "  HTTPS  : sudo wisputer gen-cert --host ${HostName},<device-ip>  (then edit /etc/wisputer/config.json)"
Write-Host "  Note   : app open/stop needs the optional gh0st-shell control-socket patch; until then state is read-only."
