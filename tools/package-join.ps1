param(
    [string]$ServerHost = '',
    [int]$ServerPort = 0,
    [string]$Region = '',
    [string]$GamePath = '',
    [string]$OutDir = 'dist\RF4 开源版启动器',
    [string]$ConfigPath = 'config.yaml',
    [string]$CertPath = '',
    [string]$ClientDLL = '',
    [string]$BootstrapURL = '',
    [string]$ConfigKeyPath = '',
    [string]$PondPatchDir = '',
    [switch]$NoPondPatch,
    [switch]$PondPatchInZip,
    [switch]$ConfigOnly
)

$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
Set-Location $root

$requestedServerHost = $ServerHost.Trim()
$requestedServerPort = $ServerPort
$explicitServer = $requestedServerHost -ne '' -or $requestedServerPort -ne 0
if ($requestedServerPort -ne 0 -and ($requestedServerPort -lt 1 -or $requestedServerPort -gt 65535)) {
    throw "invalid port: $requestedServerPort (expected 1-65535)"
}

# 从服务端 config.yaml 的 gateway 段读取证书、地址、端口和区域。
# 未显式传参时全部跟随服务端配置，避免客户端写死 127.0.0.1/443。
function Read-GatewayConfig([string]$path) {
    $result = @{}
    if (-not (Test-Path -LiteralPath $path)) { return $result }
    $inGateway = $false
    # config.yaml 是无 BOM 的 UTF-8，PowerShell 5 默认按 ANSI 读会把中文注释读成乱码。
    foreach ($line in (Get-Content -LiteralPath $path -Encoding UTF8)) {
        if ($line -match '^([A-Za-z0-9_]+):') {
            $inGateway = ($matches[1] -eq 'gateway')
            continue
        }
        if ($inGateway -and $line -match '^\s+([A-Za-z0-9_]+):\s*(.*)$') {
            $key = $matches[1]
            $value = $matches[2].Trim()
            # 引号值取引号内的内容（允许含 #）；否则去掉行内 `# 注释`。
            # 例：region: "CN"   # 客户端区域值。 → CN
            if ($value -match '^"([^"]*)"' -or $value -match "^'([^']*)'") {
                $value = $matches[1]
            } else {
                $value = ($value -replace '\s+#.*$', '').Trim()
            }
            $result[$key] = $value
        }
    }
    return $result
}

function Assert-LdflagValue([string]$name, [string]$value) {
    if ($value -match '\s' -or $value.Contains("'")) {
        throw "$name 含空白或单引号，不能安全写入 ldflags"
    }
}

function Assert-LocalOrLANHost([string]$name, [string]$value) {
    $h = ([string]$value).Trim()
    if ($h.StartsWith('[') -and $h.EndsWith(']')) {
        $h = $h.Substring(1, $h.Length - 2)
    }
    if ($h.Equals('localhost', [System.StringComparison]::OrdinalIgnoreCase)) {
        return
    }
    [System.Net.IPAddress]$ip = $null
    if (-not [System.Net.IPAddress]::TryParse($h, [ref]$ip)) {
        throw "禁止架设到公网：$name ($value) 仅允许填写 localhost 或本机/局域网内网 IP（127.x / 10.x / 172.16-31.x / 192.168.x）"
    }
    if ($ip.IsIPv4MappedToIPv6) {
        $ip = $ip.MapToIPv4()
    }
    $allowed = $false
    if ($ip.AddressFamily -eq [System.Net.Sockets.AddressFamily]::InterNetwork) {
        $b = $ip.GetAddressBytes()
        $allowed = ($b[0] -eq 127) -or
            ($b[0] -eq 10) -or
            ($b[0] -eq 172 -and $b[1] -ge 16 -and $b[1] -le 31) -or
            ($b[0] -eq 192 -and $b[1] -eq 168) -or
            ($b[0] -eq 169 -and $b[1] -eq 254)
    } elseif ($ip.AddressFamily -eq [System.Net.Sockets.AddressFamily]::InterNetworkV6) {
        $b = $ip.GetAddressBytes()
        $allowed = [System.Net.IPAddress]::IPv6Loopback.Equals($ip) -or
            $ip.IsIPv6LinkLocal -or
            (($b[0] -band 0xFE) -eq 0xFC)
    }
    if (-not $allowed) {
        throw "禁止架设到公网：$name ($value) 为公网或非局域网地址，本项目仅限本地或局域网游玩"
    }
}

$configFile = if ([IO.Path]::IsPathRooted($ConfigPath)) { $ConfigPath } else { Join-Path $root $ConfigPath }
$gw = Read-GatewayConfig $configFile
$configHost = [string]$gw['advertise_host']
$configPort = 0
$loginAddr = [string]$gw['login_addr']
if ($loginAddr -match '^\[?([^\[\]]+?)\]?:(\d+)$') {
    if (-not $configHost) { $configHost = $matches[1] }
    $configPort = [int]$matches[2]
}
$ServerHost = $ServerHost.Trim()
if (-not $ServerHost) {
    if ($configHost) { $ServerHost = $configHost.Trim() } else { $ServerHost = '127.0.0.1' }
}
Assert-LocalOrLANHost 'ServerHost' $ServerHost
if ($ServerPort -le 0) {
    if ($configPort -gt 0) { $ServerPort = $configPort } else { $ServerPort = 443 }
}
if ($ServerPort -lt 1 -or $ServerPort -gt 65535) {
    throw "invalid port: $ServerPort (expected 1-65535)"
}
$region = [string]$gw['region']
if ($Region) { $region = $Region }
if (-not $region) { $region = 'CN' }
$region = $region.ToUpperInvariant()
if ($region.Length -ne 2) { throw "invalid region: $region (expected two letters)" }

# HTTPS 证书只作为可选的内置兜底；正常分发不再要求打包时存在或复制它。
$cert = ''
if ($CertPath) {
    $cert = $CertPath
    if (-not [IO.Path]::IsPathRooted($cert)) { $cert = Join-Path $root $cert }
    if (-not (Test-Path -LiteralPath $cert)) { throw "certificate not found: $cert" }
} elseif ($gw['cert_file']) {
    $candidate = [string]$gw['cert_file']
    if (-not [IO.Path]::IsPathRooted($candidate)) { $candidate = Join-Path $root $candidate }
    if (Test-Path -LiteralPath $candidate) { $cert = $candidate }
}
$certB64 = ''
if ($cert) { $certB64 = [Convert]::ToBase64String([IO.File]::ReadAllBytes($cert)) }

# 配置签名私钥独立于 HTTPS 证书；这里只把公钥放进客户端。
if (-not $ConfigKeyPath) {
    if ($gw['join_config_key_file']) { $ConfigKeyPath = [string]$gw['join_config_key_file'] } else { $ConfigKeyPath = 'certs\join-config.key' }
}
$configKeyFile = $ConfigKeyPath
if (-not [IO.Path]::IsPathRooted($configKeyFile)) { $configKeyFile = Join-Path $root $configKeyFile }
$keyOutput = & go run ./tools/join-config-key -key $configKeyFile
if ($LASTEXITCODE -ne 0) { throw 'read/generate join config signing key failed' }
$publicKey = ([string]($keyOutput | Select-Object -Last 1)).Trim()
try { $keyBytes = [Convert]::FromBase64String($publicKey) } catch { throw "invalid join config public key: $_" }
if ($keyBytes.Length -ne 32) { throw 'invalid join config public key length (expected Ed25519)' }
$sha = [System.Security.Cryptography.SHA256]::Create()
$keyID = ([BitConverter]::ToString($sha.ComputeHash($keyBytes))).Replace('-', '').ToLowerInvariant()
$sha.Dispose()

if (-not $BootstrapURL) {
    $urlHost = $ServerHost
    if ($urlHost.StartsWith('[') -and $urlHost.EndsWith(']')) {
        $urlHost = $urlHost.Substring(1, $urlHost.Length - 2)
    }
    if ($urlHost.Contains(':')) { $urlHost = '[' + $urlHost + ']' }
    $BootstrapURL = "https://${urlHost}:${ServerPort}/.well-known/rf4-join.json"
}
$BootstrapURL = $BootstrapURL.Trim()
try { $bootstrapURI = [Uri]$BootstrapURL } catch { throw "invalid bootstrap URL: $_" }
if ($bootstrapURI.Scheme -ne 'https' -or [string]::IsNullOrEmpty($bootstrapURI.Host) -or $bootstrapURI.UserInfo -or $bootstrapURI.Fragment) {
    throw "bootstrap URL must be an absolute HTTPS URL without user info or fragment: $BootstrapURL"
}
Assert-LocalOrLANHost 'BootstrapURL' $bootstrapURI.Host

$out = if ([IO.Path]::IsPathRooted($OutDir)) { $OutDir } else { Join-Path $root $OutDir }
New-Item -ItemType Directory -Force -Path $out | Out-Null
$joinPath = Join-Path $out 'join.json'
if ($ConfigOnly) {
    $existingConfig = $null
    if (Test-Path -LiteralPath $joinPath) {
        try { $existingConfig = Get-Content -LiteralPath $joinPath -Raw | ConvertFrom-Json } catch { $existingConfig = $null }
    }
    $existingGamePath = ''
    $existingServer = ''
    $existingAccount = ''
    if ($null -ne $existingConfig) {
        $existingGamePath = [string]$existingConfig.game_path
        $existingServer = [string]$existingConfig.server
        $existingAccount = [string]$existingConfig.account
    }
    $server = ''
    if ($explicitServer) {
        $serverHost = $ServerHost.Trim()
        if ($serverHost.StartsWith('[') -and $serverHost.EndsWith(']')) {
            $serverHost = $serverHost.Substring(1, $serverHost.Length - 2)
        }
        if ([string]::IsNullOrWhiteSpace($serverHost)) { throw 'server host is empty' }
        if ($serverHost.Contains(':')) { $server = "[$serverHost]:$ServerPort" } else { $server = "$serverHost`:$ServerPort" }
    } else {
        # 仅更新引导配置时保留玩家上次填写的服务器；正式构建不继承本机测试账号。
        $server = $existingServer
    }
    $config = [ordered]@{
        config_url = $BootstrapURL
        config_key = $publicKey
        cert       = 'server.crt'
        game_path  = $(if ($GamePath) { $GamePath } else { $existingGamePath })
        region     = $region
    }
    if ($server) { $config['server'] = $server }
    if ($existingAccount) { $config['account'] = $existingAccount }
    # PowerShell 5 的 Set-Content -Encoding utf8 会带 BOM，这里写无 BOM。
    [IO.File]::WriteAllText($joinPath, ($config | ConvertTo-Json), (New-Object System.Text.UTF8Encoding($false)))
    Write-Host "join config only -> $joinPath"
    Write-Host "bootstrap url  -> $BootstrapURL"
    Write-Host "config key id  -> $keyID"
    Write-Host 'exe unchanged; no certificate or client files were copied'
    return
}

$exe = Join-Path $out 'RF4 开源版启动器.exe'
Assert-LdflagValue 'packagedHost' $ServerHost
Assert-LdflagValue 'packagedRegion' $region
Assert-LdflagValue 'packagedConfigURL' $BootstrapURL
Assert-LdflagValue 'packagedJoinPublicKey' $publicKey
$gamePathB64 = ''
if ($GamePath) {
    $gamePathB64 = [Convert]::ToBase64String([System.Text.Encoding]::UTF8.GetBytes($GamePath))
}
$commonLdflags = "-s -w -X 'main.packagedHost=$ServerHost' -X 'main.packagedPort=$ServerPort' -X 'main.packagedRegion=$region' -X 'main.packagedCertB64=$certB64' -X 'main.packagedConfigURL=$BootstrapURL' -X 'main.packagedJoinPublicKey=$publicKey' -X 'main.packagedGamePathB64=$gamePathB64'"
$ldflags = "$commonLdflags -H=windowsgui"
go build -trimpath -ldflags $ldflags -o $exe ./cmd/join
if ($LASTEXITCODE -ne 0) { throw 'build RF4 开源版启动器.exe failed' }

# 单文件分发：内置配置与连接诊断，清理旧包遗留的附属文件。
foreach ($stale in @('RF4诊断.exe', 'join.json', 'RF4一键还原.exe', 'RF4一键加入.exe', 'RF4局域网启动器.exe', 'server.crt')) {
    $stalePath = Join-Path $out $stale
    if (Test-Path -LiteralPath $stalePath) { Remove-Item -LiteralPath $stalePath -Force }
}

# 官方 GameAssembly.dll：玩过其它服务器的客户端会被换成对方版本，
# 启动器用这份副本自动还原。未提供时跳过，退回 server\ 目录旧机制。
if (-not $ClientDLL -and $GamePath) {
    $candidate = Join-Path (Split-Path -Parent $GamePath) 'GameAssembly.dll'
    if (Test-Path -LiteralPath $candidate) { $ClientDLL = $candidate }
}
if ($ClientDLL) {
    $dllSrc = $ClientDLL
    if (-not [IO.Path]::IsPathRooted($dllSrc)) { $dllSrc = Join-Path $root $dllSrc }
    if (-not (Test-Path -LiteralPath $dllSrc)) { throw "client dll not found: $dllSrc" }
    $dllOut = Join-Path $out 'client-dll'
    New-Item -ItemType Directory -Force -Path $dllOut | Out-Null
    $dllDst = Join-Path $dllOut 'GameAssembly.dll'
    Copy-Item -LiteralPath $dllSrc -Destination $dllDst -Force
    $dllHash = (Get-FileHash -LiteralPath $dllDst -Algorithm SHA256).Hash.ToLower()
    $dllSize = (Get-Item -LiteralPath $dllDst).Length
    # 旁注缓存供启动器免重复哈希；格式必须与 clientdll.go 的解析一致。
    [IO.File]::WriteAllText("$dllDst.sha256", "$dllHash $dllSize`n", (New-Object System.Text.UTF8Encoding($false)))
    Write-Host "client dll    -> $dllDst"
} else {
    Write-Host "client dll    -> 未提供（跳过自动还原）"
}
Write-Host "join package -> $out"

# 福袋池塘客户端补丁：GameAssembly.dll / level3 / resources.assets。
# 默认从工作区的工具目录取；生成 pond-patch/manifest.json 供启动器校验、备份与安装。
# 体积很大（约 500MB），默认不进发布 ZIP，可用 -PondPatchInZip 显式包含。
if (-not $NoPondPatch -and -not $PondPatchDir) {
    $autoPond = Join-Path $root 'Luckybag\福袋池塘_v1.0.4\data\pond'
    if (Test-Path -LiteralPath $autoPond) { $PondPatchDir = $autoPond }
}
$pondOut = Join-Path $out 'pond-patch'
if ($PondPatchDir -and -not $NoPondPatch) {
    $pondSrc = $PondPatchDir
    if (-not [IO.Path]::IsPathRooted($pondSrc)) { $pondSrc = Join-Path $root $pondSrc }
    if (-not (Test-Path -LiteralPath $pondSrc)) { throw "pond patch dir not found: $pondSrc" }
    $pondEntries = @(
        @{ source = 'GameAssembly.dll'; target = 'GameAssembly.dll' },
        @{ source = 'level3'; target = 'rf4_x64_Data/level3' },
        @{ source = 'level3.resS'; target = 'rf4_x64_Data/level3.resS' },
        @{ source = 'sharedassets3.assets'; target = 'rf4_x64_Data/sharedassets3.assets' },
        @{ source = 'sharedassets3.assets.resS'; target = 'rf4_x64_Data/sharedassets3.assets.resS' },
        @{ source = 'resources.assets'; target = 'rf4_x64_Data/resources.assets' }
    )
    New-Item -ItemType Directory -Force -Path $pondOut | Out-Null
    $pondFiles = @()
    foreach ($entry in $pondEntries) {
        $src = Join-Path $pondSrc $entry.source
        # 不同版本的地图补丁带的文件不同：源目录里没有的条目直接跳过。
        if (-not (Test-Path -LiteralPath $src -PathType Leaf)) { continue }
        $dst = Join-Path $pondOut $entry.source
        Copy-Item -LiteralPath $src -Destination $dst -Force
        $pondFiles += [ordered]@{
            source = $entry.source
            target = $entry.target
            sha256 = (Get-FileHash -LiteralPath $dst -Algorithm SHA256).Hash.ToLower()
            size   = (Get-Item -LiteralPath $dst).Length
        }
        Write-Host "pond patch    -> $dst"
    }
    [IO.File]::WriteAllText(
        (Join-Path $pondOut 'manifest.json'),
        ([ordered]@{ schema = 1; files = $pondFiles } | ConvertTo-Json -Depth 5),
        (New-Object System.Text.UTF8Encoding($false))
    )
} elseif (-not $NoPondPatch) {
    Write-Host "pond patch    -> 未提供（跳过 native 客户端补丁）"
}

Write-Host "config source -> $configFile"
Write-Host "server host   -> $ServerHost"
Write-Host "server port   -> $ServerPort"
Write-Host "region/cert   -> $region / $(if ($cert) { $cert } else { 'remote only' })"
Write-Host "bootstrap url -> $BootstrapURL"
Write-Host "config key id -> $keyID"

# 可选：把已编译的客户端模组一并打包，并生成部署清单。
# 没有 avatar_mod.dll 时保持原样，不产生 client-mods.json。
$modSrc = Join-Path $root 'tools\avatar_mod\avatar_mod.dll'
if (Test-Path -LiteralPath $modSrc) {
    $modOut = Join-Path $out 'mods'
    New-Item -ItemType Directory -Force -Path $modOut | Out-Null
    $modDll = Join-Path $modOut 'avatar_mod.dll'
    Copy-Item -LiteralPath $modSrc -Destination $modDll -Force

    $mods = @()
    $mods += [ordered]@{
        name   = 'avatar_mod'
        kind   = 'dll'
        src    = 'mods/avatar_mod.dll'
        dst    = '.rf4-mod/avatar_mod.dll'
        sha256 = (Get-FileHash -LiteralPath $modDll -Algorithm SHA256).Hash.ToLower()
        inject = $true
    }
    $cfgSrc = Join-Path $root 'tools\avatar_mod\avatar_mod.cfg'
    if (Test-Path -LiteralPath $cfgSrc) {
        Copy-Item -LiteralPath $cfgSrc -Destination (Join-Path $modOut 'avatar_mod.cfg') -Force
        $mods += [ordered]@{
            name   = 'avatar_mod_cfg'
            kind   = 'file'
            src    = 'mods/avatar_mod.cfg'
            dst    = '.rf4-mod/avatar_mod.cfg'
            sha256 = ''
            inject = $false
        }
    }
    # 角色面板头像：随模组部署到 .rf4-mod/portraits，客户端按 <id>.png 读取。
    $portraits = Join-Path $root 'tools\avatar_mod\portraits'
    if (Test-Path -LiteralPath $portraits) {
        $pdst = Join-Path $modOut 'portraits'
        New-Item -ItemType Directory -Force -Path $pdst | Out-Null
        foreach ($pf in (Get-ChildItem -LiteralPath $portraits -Filter *.png)) {
            $copied = Join-Path $pdst $pf.Name
            Copy-Item -LiteralPath $pf.FullName -Destination $copied -Force
            $mods += [ordered]@{
                name   = 'portrait_' + $pf.BaseName
                kind   = 'file'
                src    = 'mods/portraits/' + $pf.Name
                dst    = '.rf4-mod/portraits/' + $pf.Name
                sha256 = (Get-FileHash -LiteralPath $copied -Algorithm SHA256).Hash.ToLower()
                inject = $false
            }
        }
    }
    # PowerShell 5 的 ConvertTo-Json 同样需要无 BOM 写出。
    [IO.File]::WriteAllText(
        (Join-Path $out 'client-mods.json'),
        ([ordered]@{ schema = 1; mods = $mods } | ConvertTo-Json -Depth 5),
        (New-Object System.Text.UTF8Encoding($false))
    )
    Write-Host "client mods   -> $modOut"
} elseif (Test-Path -LiteralPath (Join-Path $out 'client-mods.json')) {
    # 模组已被移除时清掉旧清单，避免启动器按清单找不存在的源文件。
    Remove-Item -LiteralPath (Join-Path $out 'client-mods.json') -Force
}

# 发布 ZIP 只接收白名单产物，避免把 login.bin、Session.dat、日志或诊断报告带走。
$packageFiles = @('RF4 开源版启动器.exe')
$dllPackage = Join-Path $out 'client-dll\GameAssembly.dll'
if (Test-Path -LiteralPath $dllPackage -PathType Leaf) {
    $packageFiles += 'client-dll\GameAssembly.dll'
    if (Test-Path -LiteralPath "$dllPackage.sha256" -PathType Leaf) {
        $packageFiles += 'client-dll\GameAssembly.dll.sha256'
    }
}
$modsManifest = Join-Path $out 'client-mods.json'
if (Test-Path -LiteralPath $modsManifest -PathType Leaf) {
    $packageFiles += 'client-mods.json'
    $manifest = Get-Content -LiteralPath $modsManifest -Raw | ConvertFrom-Json
    foreach ($mod in @($manifest.mods)) {
        $src = ([string]$mod.src).Replace('/', '\')
        if ([IO.Path]::IsPathRooted($src) -or ($src -split '[\\/]') -contains '..' -or $src -notmatch '^mods\\') {
            throw "invalid client mod package path: $src"
        }
        $packageFiles += $src
    }
}
$packageFiles = @($packageFiles | Sort-Object -Unique)
# 福袋补丁默认只留在 dist 目录，避免每次发布多出约 500MB。
if ($PondPatchInZip) {
    $pondManifest = Join-Path $pondOut 'manifest.json'
    if (Test-Path -LiteralPath $pondManifest -PathType Leaf) {
        $packageFiles += 'pond-patch\manifest.json'
        $manifest = Get-Content -LiteralPath $pondManifest -Raw | ConvertFrom-Json
        foreach ($file in @($manifest.files)) {
            $src = ([string]$file.source).Replace('/', '\')
            if ([IO.Path]::IsPathRooted($src) -or ($src -split '[\\/]') -contains '..') {
                throw "invalid pond patch package path: $src"
            }
            $packageFiles += ('pond-patch\' + $src)
        }
        $packageFiles = @($packageFiles | Sort-Object -Unique)
    }
}
foreach ($relative in $packageFiles) {
    if (-not (Test-Path -LiteralPath (Join-Path $out $relative) -PathType Leaf)) {
        throw "package file missing: $relative"
    }
}

Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
$zipPath = "$out.zip"
if (Test-Path -LiteralPath $zipPath) { Remove-Item -LiteralPath $zipPath -Force }
$archive = [IO.Compression.ZipFile]::Open($zipPath, [IO.Compression.ZipArchiveMode]::Create)
try {
    foreach ($relative in $packageFiles) {
        $entryName = $relative.Replace('\', '/')
        [IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
            $archive,
            (Join-Path $out $relative),
            $entryName,
            [IO.Compression.CompressionLevel]::Optimal
        ) | Out-Null
    }
} finally {
    $archive.Dispose()
}

$review = [IO.Compression.ZipFile]::OpenRead($zipPath)
try {
    $entries = @($review.Entries)
    $requiredEntries = @('RF4 开源版启动器.exe')
    foreach ($required in $requiredEntries) {
        if (-not ($entries | Where-Object { $_.FullName -eq $required })) {
            throw "release zip missing required entry: $required"
        }
    }
    $blockedNames = @('login.bin', 'Session.dat', 'RF4诊断报告.txt', 'server.crt', 'RF4一键还原.exe', 'RF4诊断.exe', 'RF4一键加入.exe', 'RF4局域网启动器.exe')
    foreach ($entry in $entries) {
        $leaf = ($entry.FullName -split '/')[-1]
        if ($blockedNames -contains $leaf -or $leaf -like '*.log') {
            throw "release zip contains forbidden local file: $($entry.FullName)"
        }
    }
} finally {
    $review.Dispose()
}
$zipHash = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLower()
Write-Host "release zip  -> $zipPath"
Write-Host "zip entries  -> $($entries.Count)"
Write-Host "zip sha256   -> $zipHash"
