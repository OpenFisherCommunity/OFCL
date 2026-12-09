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
OFCL 客户端工具包 —— 快速开始
================================================

这个包只包含**客户端工具**，不含服务端。
推荐普通玩家直接下载 rf4ss 的完整 Windows 包（里面已经内置这些工具）。

------------------------------------------------
包里有什么
------------------------------------------------
bin\launcher.exe         服务端进程监督器（只有架设服务端的人用）
bin\join.exe             一键加入：登录并启动游戏（玩家用这个）
bin\join-config-key.exe  从私钥导出配置公钥，供本地打包核对
docs\                    说明文档

------------------------------------------------
我是玩家：怎么进游戏
------------------------------------------------
1. 双击 bin\join.exe
2. 「服务器」填服主给你的地址
   本地自己玩填 127.0.0.1:443
3. 「账号」「密码」填**服主在后台给你创建的账号**
4. 「游戏路径」选 rf4_x64.exe（首次要手动选一次，之后会记住）
5. 点「登录并启动」
6. 若弹出 UAC 授权，点「是」（改 hosts 需要管理员权限）

进游戏前 join.exe 会自动完成：校验服务端配置签名、安装证书、
写 hosts、写 Session.dat 免登录会话。全程无需手动操作。

------------------------------------------------
我是服主：怎么架服务端
------------------------------------------------
不要单独用这个包架服。请下载 rf4ss 完整 Windows 包，
按其中的「快速开始.txt」操作。本包里的 launcher.exe 需要和
seed.exe / gameserver.exe / gateway.exe / admin.exe 放在一起才能工作。

------------------------------------------------
必须遵守（违反会出问题）
------------------------------------------------
[红线 1] 不要分享 config.yaml、certs\、data\
         里面有私钥、证书和玩家存档，泄露等于把服务器交出去。

[红线 2] 不要把"自己电脑上跑过的整个文件夹"打包发给别人
         join.exe 会把登录令牌存在本机缓存里。虽然程序已做隔离，
         但直接压缩整个目录仍有风险。正确做法：只分发官方发布包。

[红线 3] 不要用管理后台账号（admin_user 表）登录游戏
         后台账号只能登管理后台，游戏登录走 gw_account 表的玩家账号。

[红线 4] 不要把 data\ 或 server_data\ 从一个版本搬到另一个版本
         换版本只搬 data\，且**必须先复制再启动新版**。详见 docs\upgrade.md

[红线 5] 不要同时开多个 launcher / join
         会让服务端进程互相打架、端口占用。

------------------------------------------------
常见问题
------------------------------------------------
Q: 提示"账号或密码错误"
   确认用的是服主在**后台「玩家账号」**里创建的账号，
   不是 admin 后台账号，也不是 config.yaml 里的 gateway.login_account。

Q: 提示 database disk image is malformed
   升级时先启动过新版，data\ 里残留了旧版 WAL 文件。
   退出程序，删掉 data\rf4server.db-wal 和 rf4server.db-shm，再启动。

Q: 连不上 / 一直转圈
   在 join.exe 里运行「连接诊断」，把生成的诊断报告发给服主。

Q: 游戏没启动
   确认「游戏路径」指向 rf4_x64.exe（不是启动器或快捷方式）。

------------------------------------------------
安全提示
------------------------------------------------
本项目免费开源，作者不收取任何费用。谨防冒充收费的骗子。
遇到问题请走 GitHub 官方渠道，不要相信陌生人发的"修复版/加速版"。
'@
$quickStartName = (-join [char[]](0x5FEB, 0x901F, 0x5F00, 0x59CB)) + '.txt'
[IO.File]::WriteAllText((Join-Path $out $quickStartName), $readme, (New-Object System.Text.UTF8Encoding($true)))

$zipPath = "$out.zip"
if ($Zip) {
    if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force }
    Compress-Archive -Path (Join-Path $out '*') -DestinationPath $zipPath -CompressionLevel Optimal
    Write-Host "package -> $zipPath"
} else {
    Write-Host "package -> $out"
}
