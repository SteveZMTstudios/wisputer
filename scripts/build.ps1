#requires -Version 5.1
<#
.SYNOPSIS
  Build wisputer (linux/arm64, amd64, riscv64 static binaries + .deb packages) from Windows.
.DESCRIPTION
  Compiles with the local Go toolchain (GOOS=linux CGO_ENABLED=0) for all
  variants by default and packages the .deb files by calling
  packaging/build-deb.sh inside WSL.
  The packages are written to dist/wisputer_<version>_<arch>.deb.
.PARAMETER Version
  Package/binary version string, e.g. 0.2.0 (default from VERSION file).
.PARAMETER WslDistro
  WSL distribution used for dpkg-deb (default: Ubuntu-24.04).
.PARAMETER SkipDeb
  Only build bin/wisputer-linux-<arch> and skip .deb packaging.
#>
param(
    [string]$Version = '',
    [ValidateSet('arm64', 'amd64', 'riscv64', 'all')]
    [string]$Arch = 'all',
    [string]$WslDistro = 'Ubuntu-24.04',
    [switch]$SkipDeb
)

$ErrorActionPreference = 'Stop'
$root = Split-Path -Parent $PSScriptRoot
Set-Location $root

if (-not $Version) {
    $vf = Join-Path $root 'VERSION'
    if (Test-Path $vf) { $Version = (Get-Content $vf -Raw).Trim() } else { $Version = '0.10.0' }
}
$Version = $Version.TrimStart('v')

New-Item -ItemType Directory -Force bin | Out-Null

$arches = if ($Arch -eq 'all') { @('arm64', 'amd64', 'riscv64') } else { @($Arch) }

function Convert-ToWslPath([string]$p) {
    $p = $p -replace '\\', '/'
    if ($p -match '^([A-Za-z]):/(.*)$') {
        return "/mnt/$($matches[1].ToLower())/$($matches[2])"
    }
    return $p
}

$oldGOOS = $env:GOOS; $oldGOARCH = $env:GOARCH; $oldCGO = $env:CGO_ENABLED
try {
    foreach ($a in $arches) {
        $env:GOOS = 'linux'; $env:GOARCH = $a; $env:CGO_ENABLED = '0'
        $outBin = "bin/wisputer-linux-$a"
        & go build -mod=vendor -trimpath -ldflags "-s -w -X main.version=$Version" -o $outBin .
        if ($LASTEXITCODE -ne 0) { throw "go build ($a) failed with exit code $LASTEXITCODE" }
        $bin = Get-Item $outBin
        Write-Host ("built {0} ({1:N0} bytes, version {2})" -f $outBin, $bin.Length, $Version)
    }
} finally {
    $env:GOOS = $oldGOOS; $env:GOARCH = $oldGOARCH; $env:CGO_ENABLED = $oldCGO
}

if ($SkipDeb) { return }

$wslRoot = Convert-ToWslPath $root
foreach ($a in $arches) {
    $cmd = "cd '$wslRoot' && bash packaging/build-deb.sh '$Version' '$a'"
    & wsl.exe -d $WslDistro -- bash -lc $cmd
    if ($LASTEXITCODE -ne 0) {
        throw "dpkg-deb packaging ($a) failed in WSL '$WslDistro' (exit $LASTEXITCODE). Run 'bash scripts/build.sh $Version $a' inside WSL manually, or pass -SkipDeb."
    }
    $deb = Join-Path $root "dist/wisputer_${Version}_${a}.deb"
    Get-Item $deb | ForEach-Object { Write-Host ("built {0} ({1:N0} bytes)" -f $_.FullName, $_.Length) }
}

