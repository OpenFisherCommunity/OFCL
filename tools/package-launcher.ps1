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

# 打包前清掉本机运行残留的登录凭据。
#
# join.exe 会把登录令牌与登录时缓存的证书写在运行时缓存里；如果开发者在本机
# 跑过 join.exe 再直接打包，这些文件会跟着分发包走，收到包的人运行后会
# 免密登进打包者的账号（现象：登录乱登、登到别人的号上）。
# .rf4-join 整个目录都不该进包：它只承载本机状态，不含任何发布必需品。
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

# build.ps1 重新生成 bin 之后可能再次带上运行时目录，出包前再兜一次。
foreach ($dir in $staleSecretDirs) {
    if (Test-Path -LiteralPath $dir) {
        Remove-Item -LiteralPath $dir -Recurse -Force
        Write-Host "removed local runtime state (post-build): $dir"
    }
}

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
        'bin/join.exe',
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
