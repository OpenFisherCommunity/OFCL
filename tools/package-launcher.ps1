param(
    [string]$OutDir = 'dist\OFCL-Launcher-Latest',
    [switch]$Zip
)

# Build the canonical OFCL client-tool package. Server binaries are supplied by
# rf4ss and are never copied into or fetched by this repository.
#
# Keep this file pure ASCII. Windows PowerShell 5.1 decodes a BOM-less UTF-8
# script as ANSI, so any non-ASCII literal (comments included) would be decoded
# differently on every machine codepage. The quick-start body therefore lives in
# tools/quickstart.txt (read as explicit UTF-8 below), and the Chinese output
# filename is assembled from code points.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
Set-Location $root

$out = if ([IO.Path]::IsPathRooted($OutDir)) { $OutDir } else { Join-Path $root $OutDir }
if (Test-Path -LiteralPath $out) { Remove-Item -LiteralPath $out -Recurse -Force }
New-Item -ItemType Directory -Force -Path (Join-Path $out 'bin') | Out-Null

# Keep local login tokens and cached certificates out of the package.
$staleSecretDirs = @(
    (Join-Path $root 'bin\.rf4-join'),
    (Join-Path $root '.rf4-join')
)
foreach ($dir in $staleSecretDirs) {
    if (Test-Path -LiteralPath $dir) {
        Remove-Item -LiteralPath $dir -Recurse -Force
        Write-Host "removed local runtime state: $dir"
    }
}

& (Join-Path $root 'build.ps1')
if ($LASTEXITCODE -ne 0) { throw 'OFCL build failed' }

# Check again after rebuilding bin.
foreach ($dir in $staleSecretDirs) {
    if (Test-Path -LiteralPath $dir) {
        Remove-Item -LiteralPath $dir -Recurse -Force
        Write-Host "removed local runtime state (post-build): $dir"
    }
}

$joinExe = & (Join-Path $PSScriptRoot 'join-filename.ps1')
foreach ($name in @('launcher.exe', $joinExe, 'join-config-key.exe')) {
    $src = Join-Path $root "bin\$name"
    if (-not (Test-Path -LiteralPath $src -PathType Leaf)) {
        throw "missing OFCL binary: $src"
    }
    Copy-Item -LiteralPath $src -Destination (Join-Path $out "bin\$name") -Force
}

Copy-Item -LiteralPath (Join-Path $root 'README.md') -Destination $out -Force
Copy-Item -LiteralPath (Join-Path $root 'LICENSE') -Destination $out -Force
$docs = Join-Path $out 'docs'
New-Item -ItemType Directory -Force -Path $docs | Out-Null
Copy-Item -LiteralPath (Join-Path $root 'docs\README.md') -Destination $docs -Force
Copy-Item -LiteralPath (Join-Path $root 'docs\join-exe.md') -Destination $docs -Force
Copy-Item -LiteralPath (Join-Path $root 'docs\release.md') -Destination $docs -Force
Copy-Item -LiteralPath (Join-Path $root 'docs\packaging.md') -Destination $docs -Force

$commit = (& git rev-parse HEAD).Trim()
$buildTs = (Get-Date).ToUniversalTime().ToString('yyyyMMddTHHmmssZ')
$manifest = [ordered]@{
    schema      = 1
    channel     = 'local'
    version     = 'latest'
    build_ts    = $buildTs
    git_commit  = $commit
    entrypoints = @(
        'bin/launcher.exe',
        "bin/$joinExe",
        'bin/join-config-key.exe'
    )
}
[IO.File]::WriteAllText(
    (Join-Path $out 'ofcl-package.json'),
    ($manifest | ConvertTo-Json -Depth 4),
    (New-Object System.Text.UTF8Encoding($false))
)

# The quick-start body has exactly one source: tools/quickstart.txt.
# This script and .github/scripts/build-{release,preview}.sh all render that same
# file, so the three packaging paths cannot drift apart (e.g. one learns a new
# red line while another keeps telling users to delete WAL sidecars).
# Only the two placeholders are substituted here; do not inline the body.
$templatePath = Join-Path $root 'tools\quickstart.txt'
if (-not (Test-Path -LiteralPath $templatePath -PathType Leaf)) {
    throw "missing quickstart template: $templatePath"
}
$readme = [IO.File]::ReadAllText($templatePath, [Text.Encoding]::UTF8)
$readme = $readme.Replace('{{VERSION}}', 'latest').Replace('{{COMMIT}}', $commit)
$quickStartName = (-join [char[]](0x5FEB, 0x901F, 0x5F00, 0x59CB)) + '.txt'
# Write with BOM: old Notepad reads BOM-less UTF-8 Chinese as mojibake.
[IO.File]::WriteAllText((Join-Path $out $quickStartName), $readme, (New-Object System.Text.UTF8Encoding($true)))

$zipPath = "$out.zip"
if ($Zip) {
    if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force }
    Compress-Archive -Path (Join-Path $out '*') -DestinationPath $zipPath -CompressionLevel Optimal
    Write-Host "package -> $zipPath"
} else {
    Write-Host "package -> $out"
}
