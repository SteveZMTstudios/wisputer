#requires -Version 5.1
<#
.SYNOPSIS
  Build wisputer (linux/arm64 static binary + .deb) from Windows.
.DESCRIPTION
  Compiles with the local Go toolchain (GOOS=linux GOARCH=arm64 CGO_ENABLED=0)
  and packages the .deb by calling packaging/build-deb.sh inside WSL.
  The package is written to dist/wisputer_<version>_arm64.deb.
.PARAMETER Version
  Package/binary version string, e.g. 0.2.0 (default from VERSION file).
.PARAMETER WslDistro
  WSL distribution used for dpkg-deb (default: Ubuntu-24.04).
.PARAMETER SkipDeb
  Only build bin/wisputer-linux-arm64 and skip .deb packaging.
#>
param(
    [string]$Version = '',
    [string]$WslDistro = 'Ubuntu-24.04',
    [switch]$SkipDeb
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not $Version) {
    $vf = Join-Path $root 'VERSION'
    if (Test-Path $vf) { $Version = (Get-Content $vf -Raw).Trim() } else { $Version = '0.8.1' }
}
$Version = $Version.TrimStart('v')

New-Item -ItemType Directory -Force bin | Out-Null

$oldGOOS = $env:GOOS; $oldGOARCH = $env:GOARCH; $oldCGO = $env:CGO_ENABLED
try {
    $env:GOOS = 'linux'; $env:GOARCH = 'arm64'; $env:CGO_ENABLED = '0'
    & go build -mod=vendor -trimpath -ldflags "-s -w -X main.version=$Version" -o bin/wisputer-linux-arm64 .
    if ($LASTEXITCODE -ne 0) { throw "go build failed with exit code $LASTEXITCODE" }
} finally {
    $env:GOOS = $oldGOOS; $env:GOARCH = $oldGOARCH; $env:CGO_ENABLED = $oldCGO
}

$bin = Get-Item bin/wisputer-linux-arm64
Write-Host ("built bin/wisputer-linux-arm64 ({0:N0} bytes, version {1})" -f $bin.Length, $Version)

if ($SkipDeb) { return }

function Convert-ToWslPath([string]$p) {
    $p = $p -replace '\\', '/'
    if ($p -match '^([A-Za-z]):/(.*)$') {
        return "/mnt/$($matches[1].ToLower())/$($matches[2])"
    }
    return $p
}
$wslRoot = Convert-ToWslPath $root
$cmd = "cd '$wslRoot' && bash packaging/build-deb.sh '$Version'"
& wsl.exe -d $WslDistro -- bash -lc $cmd
if ($LASTEXITCODE -ne 0) {
    throw "dpkg-deb packaging failed in WSL '$WslDistro' (exit $LASTEXITCODE). Run 'bash scripts/build.sh $Version' inside WSL manually, or pass -SkipDeb."
}
$deb = Join-Path $root "dist/wisputer_${Version}_arm64.deb"
Get-Item $deb | ForEach-Object { Write-Host ("built {0} ({1:N0} bytes)" -f $_.FullName, $_.Length) }

