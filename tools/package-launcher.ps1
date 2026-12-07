param(
    [string]$OutDir = 'dist\OFCL-Launcher-Latest',
    [switch]$Zip
)

# Build the canonical OFCL client-tool package. Server binaries are supplied by
# rf4ss and are never copied into or fetched by this repository.
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
Set-Location $root

$out = if ([IO.Path]::IsPathRooted($OutDir)) { $OutDir } else { Join-Path $root $OutDir }
if (Test-Path -LiteralPath $out) { Remove-Item -LiteralPath $out -Recurse -Force }
New-Item -ItemType Directory -Force -Path (Join-Path $out 'bin') | Out-Null

& (Join-Path $root 'build.ps1')
if ($LASTEXITCODE -ne 0) { throw 'OFCL build failed' }

foreach ($name in @('launcher.exe', 'join.exe', 'join-config-key.exe')) {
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
        'bin/join.exe',
        'bin/join-config-key.exe'
    )
}
[IO.File]::WriteAllText(
    (Join-Path $out 'ofcl-package.json'),
    ($manifest | ConvertTo-Json -Depth 4),
    (New-Object System.Text.UTF8Encoding($false))
)

$readme = @'
OFCL Launcher & Online - Latest client tools

Run bin\join.exe to join a server.
Run bin\launcher.exe only after placing it beside an rf4ss server package's
seed.exe, gameserver.exe, gateway.exe, and admin.exe.

The recommended end-user download is the complete rf4ss Windows package, which
already contains these OFCL binaries.
'@
$quickStartName = (-join [char[]](0x5FEB, 0x901F, 0x5F00, 0x59CB)) + '.txt'
[IO.File]::WriteAllText((Join-Path $out $quickStartName), $readme, (New-Object System.Text.UTF8Encoding($false)))

$zipPath = "$out.zip"
if ($Zip) {
    if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force }
    Compress-Archive -Path (Join-Path $out '*') -DestinationPath $zipPath -CompressionLevel Optimal
    Write-Host "package -> $zipPath"
} else {
    Write-Host "package -> $out"
}
