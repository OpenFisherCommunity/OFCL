param(
    [Parameter(Mandatory = $true)]
    [string]$ServerPackage,
    [string]$OutDir = '',
    [switch]$Zip
)

# Combine the OFCL launcher with an rf4ss Windows server release package.
# ServerPackage may be the rf4ss .zip or an already extracted directory.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
Set-Location $root

$version = Get-Date -Format 'yyyyMMddHHmmss'
if (-not $OutDir) { $OutDir = Join-Path $root "dist\OFCL-Launcher-$version" }
if (-not [IO.Path]::IsPathRooted($OutDir)) { $OutDir = Join-Path $root $OutDir }

$source = $ServerPackage
if (-not [IO.Path]::IsPathRooted($source)) { $source = Join-Path $root $source }
if (-not (Test-Path -LiteralPath $source)) { throw "server package not found: $source" }

$temp = $null
if ((Get-Item -LiteralPath $source).PSIsContainer) {
    $serverStage = (Resolve-Path -LiteralPath $source).Path
} else {
    $temp = Join-Path ([IO.Path]::GetTempPath()) ("ofcl-server-" + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Force -Path $temp | Out-Null
    Expand-Archive -LiteralPath $source -DestinationPath $temp -Force
    $bin = Get-ChildItem -LiteralPath $temp -Recurse -Filter gateway.exe -File |
        Where-Object { $_.DirectoryName -match '(?i)[\\/]bin$' } |
        Select-Object -First 1
    if (-not $bin) { throw "server package has no bin\\gateway.exe: $source" }
    $serverStage = $bin.Directory.Parent.FullName
}

if (Test-Path -LiteralPath $OutDir) { Remove-Item -LiteralPath $OutDir -Recurse -Force }
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null
Get-ChildItem -LiteralPath $serverStage -Force | Copy-Item -Destination $OutDir -Recurse -Force

$serverBin = Join-Path $OutDir 'bin'
foreach ($name in @('seed.exe', 'gameserver.exe', 'gateway.exe', 'admin.exe', 'config.yaml')) {
    $candidate = Join-Path $serverBin $name
    if (-not (Test-Path -LiteralPath $candidate -PathType Leaf)) {
        if ($name -eq 'config.yaml') {
            $candidate = Join-Path $OutDir $name
        }
    }
    if (-not (Test-Path -LiteralPath $candidate -PathType Leaf)) {
        throw "rf4ss package is missing required file: $name"
    }
}

& (Join-Path $root 'build.ps1') -NoJoin
if ($LASTEXITCODE -ne 0) { throw "OFCL build failed" }
Copy-Item -LiteralPath (Join-Path $root 'bin\launcher.exe') -Destination (Join-Path $serverBin 'launcher.exe') -Force

if (Test-Path -LiteralPath (Join-Path $root 'bin\join.exe')) {
    Copy-Item -LiteralPath (Join-Path $root 'bin\join.exe') -Destination (Join-Path $serverBin 'join.exe') -Force
}
Copy-Item -LiteralPath (Join-Path $root 'README.md') -Destination (Join-Path $OutDir 'README-OFCL.md') -Force
Copy-Item -LiteralPath (Join-Path $root 'LICENSE') -Destination (Join-Path $OutDir 'LICENSE-OFCL') -Force

if ($temp) {
    try { Remove-Item -LiteralPath $temp -Recurse -Force } catch { }
}

$zipPath = "$OutDir.zip"
if ($Zip) {
    if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force }
    Compress-Archive -Path (Join-Path $OutDir '*') -DestinationPath $zipPath -CompressionLevel Optimal
    Write-Host "package -> $zipPath"
} else {
    Write-Host "package -> $OutDir"
}
