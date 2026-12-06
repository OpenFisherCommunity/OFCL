# 一键加入 EXE —— 实现说明（交付给其他 AI 开发用）

> 本文只写**代码里已经存在的事实**。每条结论都标了文件与行号，改动前请先读对应源码；
> 与本文冲突时以代码为准，并回来修本文。
>
> 覆盖范围：`cmd/join`（客户端启动器）+ `internal/joinconfig`（签名配置）+ `internal/gateway`
> 的 `/api/join-login` 与 `/.well-known/rf4-join.json` + `tools/package-join.ps1`（打包）。
> 不覆盖：游戏内玩法协议（见 [协议契约](../specs/capabilities/protocol-contract.md)）。

---

## 0. 一句话说清它是什么

`RF4一键加入.exe` 是一个 **Windows GUI 启动器**，玩家双击后：

1. 用**本地/内置/远程签名配置**确定「连哪台服务器」（[runtime_config.go](../cmd/join/runtime_config.go)）；
2. 让玩家填账号密码，走**专用登录接口**拿双令牌 + 当前 HTTPS 证书（[login.go](../cmd/join/login.go)）；
3. 把证书装进「当前用户 → 受信任的根证书颁发机构」，把 `api.rf4game.ru/com` 写进 hosts
   （[main.go](../cmd/join/main.go)）；
4. 把令牌写进游戏自己的 `Session.dat`，实现**免二次登录**；
5. 处理客户端文件（还原被第三方登录器改过的 `GameAssembly.dll`、装福袋补丁、部署模组并注入 DLL）；
6. `rf4_x64.exe -region CN` 启动游戏，必要时保持本机 443 的 TLS 反代存活到游戏退出。

这不是"点开就进游戏"的静默启动器：**登录是必填步骤**，玩家必须手动点「启动游戏加入服务器」
（`promptConfig` 在 `d.session == nil` 时返回 false，见 [dialog.go](../cmd/join/dialog.go#L1255-L1257)）。

---

## 1. 产物、目录与真源

### 1.1 磁盘产物

| 产物 | 说明 |
| --- | --- |
| `dist/RF4一键加入/RF4一键加入.exe` | 主程序，`-H=windowsgui`（无控制台） |
| `dist/RF4一键加入/RF4诊断.exe` | **同一份源码**、控制台子系统编译的只读诊断工具 |
| `dist/RF4一键加入/join.json` | 引导配置（远程配置 URL + Ed25519 公钥 + 上次输入的服务器/账号/目录） |
| `dist/RF4一键加入/client-dll/GameAssembly.dll`（+ `.sha256`） | 官方 DLL 副本，用于自动还原 |
| `dist/RF4一键加入/client-mods.json` + `mods/` | 模组部署清单与源文件 |
| `dist/RF4一键加入/pond-patch/manifest.json` + 文件 | 福袋池塘客户端补丁（约 500MB，默认**不进** ZIP） |
| `dist/RF4一键加入.zip` | 发布包，18 个白名单条目 |

> `pond-patch/` 与 `mods/` 的**真源不在 `dist/`**：补丁来自
> `Luckybag/福袋池塘_v1.0.4/data/pond/`，模组来自 `tools/avatar_mod/`。
> `dist/` 下的副本只是打包脚本的产物，手改无效——必须改真源再重打包。

### 1.2 源码布局

```text
cmd/join/                 客户端启动器（windows only）
  main.go                 入口、hosts、证书安装、找游戏、主流程编排
  dialog.go               Win32 + GDI+ 自绘配置窗口、后台任务、自动保存
  login.go                /api/join-login 客户端、DPAPI 登录缓存、Session.dat
  runtime_config.go       运行时配置解析/签名校验/缓存回退
  preflight.go            内置默认值（ldflags 注入）、hosts 检查、证书文件校验
  proxy.go                本机 443 TLS 反代
  clientdll.go            GameAssembly.dll 完整性判定与还原
  clientmods.go           client-mods.json 部署 + DLL 注入
  clientpond.go           福袋补丁安装/校验/还原
  inject_windows.go       CreateRemoteThread + LoadLibraryW
  restore.go              一键还原（hosts + 证书 + 补丁）
  diagnose.go             RF4诊断.exe
  log.go                  运行日志（exe 同目录，回退 %LOCALAPPDATA%）
internal/joinconfig/      签名配置的载荷/信封/校验/Ed25519 密钥管理（服务端客户端共用）
internal/gateway/         login.go（登录接口）、certgen.go（自签 TLS 证书）
tools/package-join.ps1    打包脚本（ldflags 注入 + 资源复制 + ZIP 白名单）
tools/join-config-key/    打印/生成配置签名公钥
打包加入包.cmd            package-join.ps1 的入口包装
```

---

## 2. 生成编译逻辑

### 2.1 编译入口

只走一个脚本：[tools/package-join.ps1](../tools/package-join.ps1)。
`打包加入包.cmd` 只是 `powershell -File tools\package-join.ps1 %*` 的包装。

```powershell
# 默认：自动读 config.yaml 的 gateway 段（advertise_host / login_addr / region / cert_file）
powershell -NoProfile -ExecutionPolicy Bypass -File .\tools\package-join.ps1

# 典型用法：指定游戏目录（顺带定位 GameAssembly.dll 副本）
powershell -NoProfile -ExecutionPolicy Bypass -File .\tools\package-join.ps1 `
  -GamePath 'E:\SteamLibrary\steamapps\common\RussianFishing4\rf4_x64.exe'

# 生产地址
powershell -NoProfile -ExecutionPolicy Bypass -File .\tools\package-join.ps1 `
  -ServerHost 8.138.41.75 -ServerPort 8443

# 只换 join.json（服务器切换），不重编译 exe/DLL/模组
powershell -NoProfile -ExecutionPolicy Bypass -File .\tools\package-join.ps1 `
  -ConfigOnly -ServerHost 127.0.0.1 -ServerPort 443
```

### 2.2 参数表（`param()` 见 package-join.ps1 第 1–16 行，共 14 个）

| 参数 | 默认 | 作用 |
| --- | --- | --- |
| `-ServerHost` | `gateway.advertise_host`，缺失回落 `login_addr` 主机，再回落 `127.0.0.1` | 写入 ldflags 与 join.json |
| `-ServerPort` | `login_addr` 的端口，再回落 `443` | 同上 |
| `-Region` | `gateway.region`，再回落 `CN` | 写进配置，最终作为 `-region` 传给游戏 |
| `-GamePath` | 空 | 写 join.json，并自动取同目录 `GameAssembly.dll` 作为还原副本 |
| `-OutDir` | `dist\RF4一键加入` | 输出目录 |
| `-ConfigPath` | `config.yaml` | 读 gateway 段的来源 |
| `-CertPath` | `gateway.cert_file`（存在才用） | 可选**内置兜底证书**，会 Base64 注入 exe |
| `-ClientDLL` | 由 `-GamePath` 推导 | 覆盖 `client-dll/GameAssembly.dll` 来源 |
| `-BootstrapURL` | `https://<host>:<port>/.well-known/rf4-join.json` | 远程签名配置地址 |
| `-ConfigKeyPath` | `gateway.join_config_key_file`，再回落 `certs\join-config.key` | 读私钥**只为导出公钥** |
| `-PondPatchDir` | `Luckybag\福袋池塘_v1.0.4\data\pond`（存在才用） | 福袋补丁源 |
| `-NoPondPatch` | 关 | 跳过福袋补丁 |
| `-PondPatchInZip` | 关 | 把约 500MB 补丁塞进 ZIP |
| `-ConfigOnly` | 关 | 只重写 join.json，不动 exe/证书/客户端文件 |

### 2.3 ldflags 注入（关键机制）

打包脚本把「服务器地址 / 区域 / 证书 / 引导 URL / 配置公钥」**编译进二进制**，
Go 侧声明在 [preflight.go](../cmd/join/preflight.go#L21-L28)：

```go
var (
    packagedHost          = "127.0.0.1"
    packagedPort          = "443"
    packagedRegion        = "CN"
    packagedCertB64       = ""
    packagedConfigURL     = ""
    packagedJoinPublicKey = ""
)
```

脚本侧（package-join.ps1 第 172–184 行）：

```powershell
$commonLdflags = "-s -w -X 'main.packagedHost=$ServerHost' -X 'main.packagedPort=$ServerPort' " +
    "-X 'main.packagedRegion=$region' -X 'main.packagedCertB64=$certB64' " +
    "-X 'main.packagedConfigURL=$BootstrapURL' -X 'main.packagedJoinPublicKey=$publicKey'"
$ldflags = "$commonLdflags -H=windowsgui"
go build -trimpath -ldflags $ldflags -o $exe ./cmd/join
# 诊断工具：同一份参数，但用控制台子系统（不加 -H=windowsgui）
go build -trimpath -ldflags $commonLdflags -o $diagExe ./cmd/join
```

**必须注意的三件事**：

1. `Assert-LdflagValue`（第 50–54 行）拒绝含空白或单引号的值——ldflags 是在命令行拼的，
   一个空格就会把后续 `-X` 变成独立参数。
2. 两个 exe 必须用**同一份** `$commonLdflags`，否则诊断工具显示的地址和实际包不一致。
3. 打包后脚本会删掉遗留的 `RF4一键还原.exe` 与静态 `server.crt`（第 186–190 行）；
   证书改为运行时下发后不再需要静态证书进入客户端包。

### 2.4 客户端 DLL 副本与旁注缓存

```powershell
# 第 198–213 行
Copy-Item -LiteralPath $dllSrc -Destination $dllDst -Force
$dllHash = (Get-FileHash -LiteralPath $dllDst -Algorithm SHA256).Hash.ToLower()
$dllSize = (Get-Item -LiteralPath $dllDst).Length
[IO.File]::WriteAllText("$dllDst.sha256", "$dllHash $dllSize`n", (New-Object System.Text.UTF8Encoding($false)))
```

`.sha256` 旁注是**性能优化**：启动器每次启动都要判定 90MB 的 DLL，重算哈希会让窗口明显变慢。
读取方 `bundledDLLInfo`（[clientdll.go](../cmd/join/clientdll.go#L42-L60)）要求
`len(fields[0]) == 64` 且 `fields[1] == 实际大小`，否则作废重算。格式被两边硬耦合，改一边必须改另一边。

### 2.5 ZIP 白名单

发布 ZIP 只接收白名单条目（第 329–365 行），并在打包后**重新打开 ZIP 校验**（第 391–409 行）：

- 必需：`join.json`、`RF4一键加入.exe`、`RF4诊断.exe`
- 禁止：`login.bin`、`Session.dat`、`RF4诊断报告.txt`、`server.crt`、`RF4一键还原.exe`、任意 `*.log`
- `client-mods.json` 里的每个 `src` 会被校验：必须相对、不含 `..`、必须以 `mods\` 开头

> 这条白名单是硬约束：令牌、会话文件、日志、诊断报告、静态证书**都不许进发布包**。

---

## 3. 运行时配置解析（连接哪台服务器）

### 3.1 优先级（高 → 低）

实现在 `resolveWith`（[runtime_config.go](../cmd/join/runtime_config.go#L349-L505)）：

| 顺序 | 来源 | 触发条件 | 日志里的 source |
| --- | --- | --- | --- |
| 1 | 命令行 | `--server` / `--config-url` / `--config-key` / `--region` / `--cert` | `cli` |
| 2 | 环境变量 | `RF4_JOIN_SERVER` / `RF4_JOIN_CONFIG_URL` / `RF4_JOIN_CONFIG_KEY` / `RF4_JOIN_REGION` / `RF4_JOIN_CERT` | `env` |
| 3 | 窗口输入 | `join.json` 的 `server` 字段（窗口里改） | `ui` |
| 4 | 远程签名配置 | `GET <config_url>` 且 Ed25519 验签通过 | `remote` |
| 5 | 已验证缓存 | `%LOCALAPPDATA%\rf4-join\join-<hash>.json`，重新验签 | `cache` |
| 6 | 本地证书文件 | `join.json` 的 `cert` 指向的文件 | `local` |
| 7 | 编译内置值 | ldflags 注入 | `builtin` |

要点：

- **`join.json` 里的 `host`/`port` 字段已被废弃**（`config.Host/Port` 标了 `json:"-"`，
  见 [main.go](../cmd/join/main.go#L32-L52)）。服务器地址只认上表，避免本地文件被篡改改指向。
- 远程/缓存只提供**默认值**，解析末尾会把 CLI/env/UI 覆盖重新应用一次（第 486–503 行），
  否则缓存会反向覆盖命令行。
- `sources.Warning` 汇总所有回退原因，日志与诊断报告都会打印。看到「远程配置获取失败」并不代表
  启动失败——只要后面某一级有可用值就会继续。

### 3.2 签名配置的线上格式

`GET /.well-known/rf4-join.json` 返回**信封**（[joinconfig.go](../internal/joinconfig/joinconfig.go#L34-L52)）：

```json
{
  "schema": 1,
  "config": { "...": "原始 JSON 字节，签名针对这段字节" },
  "signature": "base64(Ed25519(config 字节))",
  "key_id": "hex(sha256(公钥))"
}
```

`config` 展开后是：

```json
{
  "schema": 1,
  "host": "8.138.41.75",
  "port": 8443,
  "region": "CN",
  "server_name": "RF4_566",
  "certificate": "base64(PEM 证书)",
  "cert_sha256": "hex(sha256(证书 PEM))",
  "issued_at": "2026-12-06T06:00:00Z"
}
```

校验顺序（`Open` → `Validate`，第 164–196 / 77–112 行），任一条不通过就整份作废：

1. 信封 schema == 1；
2. `key_id` == 本地信任公钥的指纹（**防密钥错配**）；
3. Ed25519 验签通过；
4. host 非空且不含 ` \t\r\n/\\?#@`；
5. port ∈ [1,65535]；region 长度 == 2；
6. `issued_at` 非零且不晚于「现在 + 5 分钟」；
7. 证书 `NotBefore - 5min ≤ now < NotAfter`；
8. `cert_sha256` 与 `certificate` 解出的字节哈希一致；
9. 证书体积 ≤ 64 KiB，信封 ≤ 1 MiB。

### 3.3 拉取远程配置的传输约束

`fetch`（[runtime_config.go](../cmd/join/runtime_config.go#L174-L222)）：

- 只允许 **HTTPS 绝对地址**，拒绝 userinfo / fragment；
- `CheckRedirect` 返回 `ErrUseLastResponse` → **拒绝重定向**（防降级/钓鱼）；
- 4 秒总超时、3 秒拨号/握手/响应头超时、禁用 keep-alive；
- `InsecureSkipVerify: true` —— **这是故意的**：首次连接时本地还没有可信证书，
  完整性由预置 Ed25519 公钥的验签保证，**验签通过前绝不写缓存、绝不装证书**；
- 响应上限 1 MiB。

> 红线：不要为了"先跑通"把 `InsecureSkipVerify` 改成跳过验签，或在验签前写缓存。
> 那会把整个信任链退化成"谁都能改服务器地址和证书"。

### 3.4 缓存与回退

- 缓存文件名 = `sha256(configURL + "\n" + base64(pubkey))[:16]`，同时存 `.json`（信封）与 `.crt`（证书）
  （第 168–172 行）——换服务器/换密钥不会互相污染。
- 远程失败 → 读缓存 → 重新验签 → 通过才用。
- 仍失败 → 本地证书文件 / `builtin.crt` / 编译内置 Base64 证书（第 268–311 行）。
- `materializeRuntimeCertificate`（第 522–543 行）把验签后的内存证书落成真实文件，
  因为 `certutil` 和本机反代都要读文件；只写启动器缓存目录，**不覆盖**玩家在 join.json 指定的本地证书。

### 3.5 三种解析模式

| 函数 | 网络 | 证书/磁盘 I/O | 用途 |
| --- | --- | --- | --- |
| `resolvePreview` | 否 | 否 | 窗口必须**先秒开**，只用字符串/内存值 |
| `resolveLocal` | 否 | 是 | 离线解析、测试 |
| `resolve` | 是 | 是 | 后台初始化与正式启动前 |

窗口线程绝不调用 `resolve`（见 §8.2）。

---

## 4. 证书体系

一键加入链路里共有 **4 套密钥/证书**，职责完全不同，别混：

| # | 对象 | 存放 | 生成方 | 用途 |
| --- | --- | --- | --- | --- |
| 1 | HTTPS 服务端证书 `certs/server.crt` + `server.key` | 服务端 | `EnsureCert` 自签（ECDSA P-256） | 客户端 HTTPS 登录的 TLS 身份 |
| 2 | 配置签名私钥 `certs/join-config.key`（PKCS#8 Ed25519 PEM, 0600） | 服务端 | `EnsurePrivateKey` | 给 `rf4-join.json` 签名 |
| 3 | 配置签名**公钥**（Base64 原始 32 字节） | 客户端 join.json / exe ldflags | 由 #2 导出 | 验证签名信封 |
| 4 | 本机反代证书 `%LOCALAPPDATA%\rf4-join\proxy.crt` + `proxy.key` | 客户端本机 | 启动器自签（ECDSA P-256） | 在本机 443 上冒充 `api.rf4game.*` |

### 4.1 服务端 TLS 证书

[certgen.go](../internal/gateway/certgen.go)：文件不存在才生成，**不覆盖已有证书**。

```go
tmpl := x509.Certificate{
    Subject: pkix.Name{CommonName: loginDomain}, // 默认 api.rf4game.ru
    NotBefore: time.Now().Add(-time.Hour),
    NotAfter:  time.Now().AddDate(10, 0, 0),     // 10 年
    KeyUsage:  x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
    ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
    DNSNames:  []string{loginDomain, "localhost"},
    IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")},
}
```

仓库里 `certs/server.crt` 实测：`CN=api.rf4game.ru`、自签、ECDSA-SHA256、
有效期 2026-11-08 → 2036-11-08、SAN = `api.rf4game.ru` / `localhost` / `127.0.0.1` / `::1`。

### 4.2 配置签名密钥

[joinconfig.go](../internal/joinconfig/joinconfig.go#L221-L261)：
`EnsurePrivateKey` 读不到就用 `ed25519.GenerateKey` 生成，以 `O_EXCL` 独占创建（并发安全），
`0600` 权限；公钥导出为 **Base64 原始 32 字节**（不是 PKIX PEM），指纹 = `hex(sha256(原始公钥))`。

导出公钥的命令（打包脚本第 101 行就是这么调的）：

```powershell
go run ./tools/join-config-key -key certs/join-config.key
# 6OsRmFEcFMTT6dsKOLnoMLXjWOZ738byxtK61G7Qe54=
# 指纹 99eb898c5e713124f945c1e8341f9793b5faecb20d77bba751f7d5c4845d31b4
```

> 这是**脱离 HTTPS 证书的独立信任根**：轮换 HTTPS 证书不需要重新发布客户端；
> 反过来，配置私钥泄露等于攻击者能改玩家连哪台服务器。私钥不进客户端、不进 ZIP、不进日志。

### 4.3 客户端安装证书

`ensureCert`（[main.go](../cmd/join/main.go#L288-L299)）直接调系统工具：

```go
cmd := exec.Command("certutil.exe", "-addstore", "-f", "-user", "Root", cert)
cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
```

- `-user` → 装进**当前用户**存储，不需要管理员；`Root` → 受信任的根证书颁发机构。
- 幂等：`certInStore(thumbprint)`（[restore.go](../cmd/join/restore.go#L125-L129)）先用
  `certutil -user -store Root <sha1>` 查，已存在就不重复写。
- 指纹统一用**证书 SHA1**（`sha1(cert.Raw)` 大写十六进制，[restore.go](../cmd/join/restore.go#L120-L123)），
  因为 `certutil -delstore` 也认这个。

登录成功后拿到的证书走 `installLoginCertificate`（[login.go](../cmd/join/login.go#L232-L248)）：
写到 `%LOCALAPPDATA%\rf4-join\login-cert-<cert_sha256[:16]>.crt`，再按需装进根存储。

### 4.4 本机反代证书

[proxy.go](../cmd/join/proxy.go#L66-L110)：ECDSA P-256 自签，10 年，
SAN = `api.rf4game.ru`、`api.rf4game.com`、`localhost`、`127.0.0.1`、`::1`。
`proxyCertUsable` 要求**两个域名都在 SAN 里**且剩余有效期 > 1 天，否则重建。
装进当前用户根存储后才启用——否则客户端不信这个伪造域名。

### 4.5 一键还原要清哪些证书

`candidateThumbprints`（[restore.go](../cmd/join/restore.go#L131-L171)）会把以下**全部**算进候选，
逐个 `certutil -delstore -user Root`：

1. 编译内置证书（`packagedCertB64`）；
2. `exe/server.crt` 与 `join.json` 的 `cert`；
3. `%LOCALAPPDATA%\rf4-join\join-*.crt`（远程配置缓存证书）与 `builtin.crt`；
4. 本机反代证书 `proxy.crt`。

---

## 5. 登录

### 5.1 接口定义

服务端：[internal/gateway/login.go](../internal/gateway/login.go#L388-L453)
客户端：[cmd/join/login.go](../cmd/join/login.go#L132-L215)

```http
POST /api/join-login HTTP/1.1
Host: <login host>:<port>
Content-Type: application/x-www-form-urlencoded
Accept: application/json
User-Agent: RF4Join/2

login=<账号>&password=<明文密码的 SHA1 小写十六进制，40 字符>
```

成功响应 `200`（`Cache-Control: no-store`），JSON 顶层 = 账号信息 + **拍平后的配置字段**：

```json
{
  "schema": 1,
  "host": "8.138.41.75",
  "port": 8443,
  "region": "CN",
  "server_name": "RF4_566",
  "certificate": "base64(PEM)",
  "cert_sha256": "hex",
  "issued_at": "2026-12-06T06:00:00Z",
  "userid": 1000001,
  "token": "hex32|unix|userid|base64",
  "logintoken": "local|hex12|userid|hex16",
  "expires_at": 1790000000
}
```

失败响应：非 200 + `{"error":"..."}`，服务端**绝不**在这个接口返回 `<logon>` XML（那是旧客户端协议）。

| 状态码 | 服务端含义 | 客户端文案（`joinLoginError`） |
| --- | --- | --- |
| 405 | 非 POST | `登录接口返回 HTTP 405` |
| 400 | 非 TLS / 表单非法 | `登录请求被网关拒绝` / `TLS required` |
| 401 | 凭据错 / 缺字段 | `账号或密码错误` |
| 429 | 限流 | `登录尝试过于频繁，请稍后重试` |
| 503 | 令牌存储或证书不可用 | `网关登录或证书服务暂不可用` |
| 500 | 令牌签发失败 | `登录接口返回 HTTP 500` |

### 5.2 服务端处理要点

`handleJoinLogin` 顺序（不要调换）：

1. `r.Method != POST` → 405；
2. **`r.TLS == nil` → 400**（不走明文兼容口；`/api/join-login` 只在 HTTPS 监听上有效）；
3. 按**真实来源 IP** 限流：5 次/分钟滑动固定窗口，超限 429 + `Retry-After`
   （`joinLoginRateLimiter`，第 84–133 行；`X-Forwarded-For` 不参与，防止伪造）；
4. body 上限 8 KiB，`ParseForm`；
5. `login` / `password` 去空白后必须非空；
6. `authenticateCredentials`（第 715–727 行）：
   - 先查**注册账号表** `gw_account`（用户名 `COLLATE NOCASE`），命中则只认该账号的 `password_sha1`，
     并用常量时间比较（`subtle.ConstantTimeCompare`）；
   - 未命中则回落到 `gateway.login_account` / `gateway.login_password` 的单账号模式，
     其 `userid` 由来源 IP 映射（`useridForRemote`，本机固定 `userid_start`）；
7. `currentJoinConfig(now)` 组装当前配置（拿不到证书 → 503）；
8. `issueJoinLoginTokens`（第 455–477 行）签发 **token + logintoken 两枚**，都写入 `gw_token`；
   第二枚写失败会**回滚删除第一枚**（有单测 `TestIssueJoinLoginTokensRollsBackFirstToken`）；
9. 返回 JSON。

TTL = `gateway.token_ttl_days` 天，`<= 0` 时兜底 24 小时。

### 5.3 令牌格式（协议事实，别改）

```go
// NewToken：4 段，整串就是 RC4 密钥，realtime 握手时客户端原样回传
hex(32B 随机) | unix 秒 | userid | base64(168B 随机)

// NewLogintoken：供辅助通道，也写进 Session.dat
"local" | hex(6B) | userid | hex(8B)
```

对应 [login.go](../internal/gateway/login.go#L788-L830)。客户端把这串**整个**写进
`Session.dat` 的 `login_token`，服务端 `LookupToken` 在精确匹配失败后会做
**前缀匹配**（`lookupByPrefix`，[sqlitestore.go](../internal/gateway/sqlitestore.go#L61-L75)），
因为客户端有时会回传 token 前缀。

### 5.4 客户端校验（比"看状态码"严格得多）

`requestJoinLogin` 在解码后还要（第 196–214 行）：

1. `got.Config.Validate(now)` —— 同 §3.2 第 4–9 条；
2. 能解出 PEM 证书；
3. **响应里的证书 SHA1 必须等于本次 TLS 对端叶证书的 SHA1** ← 防"证书掉包"；
4. `userid > 0`、`token != ""`、`logintoken != ""`；
5. `expires_at > now + 30s`（`loginSessionSafety`）。

TLS 配置（`loginTLSConfig`）：`SystemCertPool()` + 把本次解析出的服务器证书加入 RootCAs；
目标 host 是 IP 且有 SAN 时用 `SAN[0]` 当 ServerName；`MinVersion = TLS 1.2`。

### 5.5 登录缓存（DPAPI）

`launcherSession`（第 48–57 行）：`version/server/login/userid/token/logintoken/expires_at/cert_sha256`。
**密码从不落盘、从不进日志。**

- 路径：`os.UserCacheDir()/rf4-join/login.bin`（即 `%LOCALAPPDATA%\rf4-join\login.bin`），失败回退 exe 同目录 `.rf4-join/`；
- 加密：Windows DPAPI `CryptProtectData`，entropy = `"RF4Join/login-cache/v1"`（第 286–326 行）；
- 权限 `0600`，读回上限 64 KiB，解密失败提示"可能已更换 Windows 用户"；
- 换机器/换 Windows 账号 → 解不开 → 要求重新登录，这是预期行为。

启动前必须过 `sessionMatches`（第 369–391 行），任一条不符就禁用启动并要求重新登录：

- `version == 1`、`token`/`logintoken` 非空、`userid > 0`；
- `session.Server == canonicalServer(cfg.Host, cfg.Port)`（大小写不敏感的 `host:port`）；
- `session.Login` 与窗口账号一致；
- `expires_at > now + 30s`；
- `session.CertSHA256` == 当前运行时证书 PEM 的 SHA256（**服务器换了证书就必须重新登录**）。

`loadCachedLoginSession` 还允许一次"证书轮换兜底"：当前运行时证书变了，但缓存里同一指纹的
`login-cert-*.crt` 还在，就用它重建 cfg 再校验（第 393–422 行）。

### 5.6 窗口里的登录编排（线程模型）

`loginAction`（[dialog.go](../cmd/join/dialog.go#L1655-L1715)）：

1. 内存校验（`canLogin`）→ 失败直接提示，不建 goroutine；
2. 生成输入快照（server/account/game 文本、`d.base`、`d.overrides`）；
3. `go func(){ resolver.resolve(...) → loginToGateway(...) }`；
4. 结果写进 `d.loginResult`（加锁），`PostMessage(hwnd, wmAppLoginDone=0x8002)`；
5. UI 线程 `finishLogin` 消费：成功则清空密码框、立即持久化一次输入、启用启动按钮；
   失败则**若本地缓存有效仍允许启动**，但必须明确提示（第 1737 行）。

---

## 6. Session.dat 免登录

实现在 `writeGameSession`（[login.go](../cmd/join/login.go#L432-L495)）。

- 路径（`gameSessionPath`）：

```text
%APPDATA%\RussianFishingLLC\RussianFishing4CN\Session.dat   (region == "CN")
%APPDATA%\RussianFishingLLC\RussianFishing4Steam\Session.dat (其它)
```

- 读-改-写，**保留所有未知字段**；文件缺失时新建；
- 若原文件带 UTF-8 BOM，解码前剥掉、写回时补上（游戏可能写 BOM，Go 的 JSON 解码器不接受）；
- 写入字段：`version`（缺省才写 `4.0.25034`）、`login`、`login_token = logintoken`、
  `token_timestamp = expires_at`；
- 结束 `0600`；读回上限 1 MiB；格式损坏时报错并**取消启动**（不覆盖玩家的坏文件）；
- 写失败 = 取消启动（`main.go` 第 902–906 行），因为写不进去就等于玩家要手动登录。

> 客户端版本基线 `4.0.25034`（`clientVersionBase`）。改这个常量前先确认游戏版本。

---

## 7. hosts 与连接规划（直连 vs 本机 443 反代）

### 7.1 客户端固定连 443

游戏客户端把登录地址硬编码成 `https://api.rf4game.ru/...`（以及 `.com`），端口固定 443。
因此启动器必须让这两个域名在本机解析到"能接受 TLS 的那一端"。

### 7.2 连接规划

`connectionPlanForIP`（[preflight.go](../cmd/join/preflight.go#L88-L111)）：

```go
local := ip.IsLoopback() || ip 属于本机网卡
useProxy := port != 443          // 服务器不在 443 时必须本机反代
plan := connectionPlan{IP: ip.String(), Local: local, UseProxy: useProxy, HostsIP: ip.String()}
if useProxy {
    plan.HostsIP = "127.0.0.1"   // hosts 指向本机反代
    plan.ProxyHost = ip.String()
}
```

| 情况 | hosts 指向 | 是否起本机反代 |
| --- | --- | --- |
| 服务器就在 443 | 服务器 IP | 否，客户端直连 |
| 服务器在非 443（如 8443） | `127.0.0.1` | **是**，本机 443 终止 TLS 后转发 |
| 目标是本机回环 | `127.0.0.1` | 否（本机网关自己监听 443） |

### 7.3 hosts 写入

`rewriteHosts`（[main.go](../cmd/join/main.go#L170-L195)）：

- 只替换**生效**的 `api.rf4game.ru` / `api.rf4game.com` 行，注释行与无关条目原样保留；
- 统一重写为标记块：

```text
# RF4 local server
<ip> api.rf4game.ru
<ip> api.rf4game.com
```

- 写前备份：`hosts.rf4-backup-<yyyyMMdd-HHmmss>`；
- 需要管理员权限：非管理员时 `ShellExecuteW("runas", 自身, "--apply-hosts <ip>")`
  重新拉起自己，然后**轮询**等待最多 20 秒确认落盘（`hostsHas`）；
- 检查逻辑 `inspectHosts`（preflight.go 第 220–272 行）会检出「缺失 / 重复 / 指向错误」三类问题。

> 提权后等待写盘再校验这一步不能省。实测出现过"UAC 返回了但 hosts 还没落盘"，
> 直接判失败会误报。

### 7.4 本机 443 反代

`startLoginProxy(host, port, upstreamCA)`（[proxy.go](../cmd/join/proxy.go#L126-L200)）：

- 监听 `127.0.0.1:443`，用 4.4 的自签证书终止 TLS，`NextProtos = ["http/1.1"]`；
- 可选再监听 `127.0.0.1:80`（部分请求走明文），80 被占用只记警告，不影响 443；
- 上游固定 **`MinVersion: tls.VersionTLS13`**：

  ```
  // TLS 1.2 会被云厂商按域名拦截
  ```

  这是整套代理存在的**唯一原因**：客户端只会 TLS 1.2 且域名固定，
  在部分大陆云环境会按「域名 + TLS 1.2」重置握手；本机先用 1.2 接住，再用 1.3 出站。
- `ReverseProxy.Director` 保留原始 `Host`（网关按域名区分），并补一个头还原客户端原始协议：

```go
req.Header.Set("X-RF4-Client-Scheme", scheme) // "http" / "https"
```

> 网关侧 `clientPlainHTTP`（[login.go](../internal/gateway/login.go#L284-L292)）靠这个头
> 判断要不要回 `<response>`（旧 CN 客户端）而不是 `<logon>`。去掉这个头，
> 老客户端会报「发生内部服务器错误」并反复重试登录。

- 代理生命周期：`defer loginProxy.Close()`；只要起了代理，主流程就 `cmd.Wait()`
  等游戏退出（main.go 第 921–926 行），否则游戏登录到一半代理没了。

---

## 8. 启动器实现方式（Windows GUI）

### 8.1 为什么不用 WebView / 第三方 UI

`dialog.go` 是纯 **Win32 窗口 + GDI+ 自绘**（约 2900 行），没有 .NET、没有 WebView2、没有额外 DLL：

- 体积小、无运行时依赖、单 exe 可分发；
- 但代价是：所有控件、光标、选区、剪贴板、IME、DPI 缩放、悬停动画都要自己实现。

关键常量：窗口 `880×520` DIP，`WS_POPUP`，`WS_EX_TOPMOST | WS_EX_APPWINDOW`
（游戏全屏时窗口也必须可见，否则用户以为"双击没反应"），Win11 走 `DwmSetWindowAttribute`
圆角，老系统退化到窗口区域裁剪（`applyShape`）。

配色是 Win11 Fluent 深色（`colBgTop = 0xFF212227`、`colAccent = 0xFF5CC8FF` …），
层次靠色阶不靠阴影（第 120–152 行）。改动视觉时保持这条原则。

### 8.2 线程模型（最容易踩坑的地方）

```go
runtime.LockOSThread()        // promptConfig 开头
defer runtime.UnlockOSThread()
...
for {
    ret, _, _ := procGetMessageW.Call(...)  // 阻塞
    procTranslateMessage.Call(...)
    procDispatchMessageW.Call(...)
}
```

- Win32 消息循环必须固定在**创建窗口的那个 OS 线程**上。Go 调度器在 `GetMessageW` 返回后
  可能把 goroutine 迁到别的线程，那时窗口消息再没人取——表现就是"窗口画好了，点哪都没反应"。
- **UI 线程禁止任何磁盘/网络 I/O**。尤其是 `WM_PAINT`：慢盘或网络盘上的证书读取会让窗口
  整块变白、无法点击。为此：
  - `sessionReady`（dialog.go 第 1342–1360 行）只在证书已在内存（`cfg.certPEM`）时算指纹，
    不读文件；真正的完整校验在后台用 `sessionMatches` 做；
  - `startReady` 是**缓存值**，只在状态变化时由 `refreshStartReady` 重算；
  - 旧路径（网络盘/离线盘）的 `os.Stat` 一律套超时：`quickStat` 400ms、`readFileQuick` 500ms、
    `driveReady` 250ms（main.go 第 339–400 行）。
- 后台任务通过 `PostMessage(hwnd, WM_APP+n, ...)` 回 UI 线程：

| 消息 | 值 | 含义 |
| --- | --- | --- |
| `wmAppRestoreDone` | 0x8001 | 一键还原完成 |
| `wmAppLoginDone` | 0x8002 | 登录完成 |
| `wmAppInitDone` | 0x8003 | 后台初始化（远程配置 + 登录缓存）完成 |
| `wmAppBrowseDone` | 0x8004 | 浏览目录校验+保存完成 |
| `wmAppStartDone` | 0x8005 | 启动前校验完成 |
| `wmAppPasteDone` | 0x8006 | 剪贴板读取完成 |

- `WndProc` 里必须 `recover()`（GDI+/窗口回调里的 panic 无法跨回调恢复），
  日志走 `logfAsync` 避免日志锁阻塞消息循环。

### 8.3 窗口秒开策略

`promptConfig` 用 `resolvePreview` 的结果先建窗（纯字符串，不碰磁盘），
窗口出现后才 `startInitTask` 在后台跑 `resolve`（远程配置 + DPAPI 解密 + 证书比对），
结果经 `wmAppInitDone` 应用；**若用户已经开始登录则不覆盖**（第 1546 行）。

### 8.4 自动保存

- 触发：服务器/账号/游戏目录三个字段任一变更 → 900ms 防抖定时器（`idtimerSave`）；
  关闭窗口、登录成功、启动成功时各再同步存一次。
- 只写 `server` / `account` / `game_path`；**密码不在参数里**（`mergePersistableInput` 第 1407–1433 行）。
- 游戏目录统一存 `rf4_x64.exe`：窗口里可以填目录，字符串层面补全，**不 stat**（第 1425–1427 行）。
- `snapshot` 去重：值没变就不写盘。
- 写失败只记日志，不阻断流程。
- 命令行/环境变量锁定的服务器不会被窗口覆盖（`serverLocked`）。

### 8.5 入口参数一览（`main.go`）

| 参数 | 行为 |
| --- | --- |
| 无参数 | 正常 GUI 流程 |
| `--apply-hosts <ip>` | 提权子进程：只写 hosts 然后退出 |
| `--restore-hosts` | 提权子进程：只还原 hosts 然后退出 |
| `--restore` | 一键还原（hosts + 证书 + 福袋补丁），弹窗汇总 |
| `--pond-install` / `--pond-verify` / `--pond-restore` | 福袋补丁三个动作 |
| `--dry-run` | 只做只读自检并 `fmt.Printf` 结果，不写日志、不动系统 |
| `--diagnose` / `--diag` | 进入诊断模式（文件名含「诊断/diagnose/doctor」也触发） |
| `--server` / `--config-url` / `--config-key` / `--region` / `--cert` | 运行时覆盖（也支持 `--x=value`） |

---

## 9. 客户端文件处理

### 9.1 `GameAssembly.dll` 自动还原

背景（[clientdll.go](../cmd/join/clientdll.go#L1-L11) 注释）：第三方"RF4 钓鱼登录器"会把
`GameAssembly.dll` 换成 LAN 补丁版，并在 `.rf4-local/state.json` 里写
`version` 含 `required-launcher`、`monitorAuthPort`。那种 DLL 依赖第三方登录器的本地服务，
一键加入直接启动游戏时会 `Connection refused` → 客户端提示「游戏服务器未响应」。

判定「被改过」的三条路（第 154–202 行，任一命中即算）：

1. `.rf4-local/state.json` 存在且 `current == 当前文件哈希` 且 `original != current`；
2. state 与当前文件对不上、或根本没有 state → 分块扫描文件是否含 `required-launcher` 标记；
3. 有自带副本、内容不同、但**体积差 ≤ 8 MiB** → 视为被第三方在原文件上改过。

> 第 3 条的反向含义很重要：体积差 > 8 MiB 视为 Steam 更新后的新版本，
> **绝不能**用旧副本覆盖——否则玩家更新游戏后被强行降级。

还原流程（`apply=true`）：

1. 把补丁版备份到 `<游戏目录>\.rf4-local\GameAssembly.dll.patched-<时间戳>`；
2. 从 `client-dll/GameAssembly.dll`（优先）或 `<游戏目录>\server\GameAssembly.dll` 复制回去；
3. 复制后重新计算 SHA-256 校验，不一致报错；
4. 返回 `preflightStep{State: "repaired"}` → 主流程弹一次信息框告知玩家。

找不到原始副本时**阻断启动**并提示把官方 DLL 放到 `server\` 目录（第 207–219 行）。

### 9.2 福袋池塘补丁（`pond-patch/`）

[clientpond.go](../cmd/join/clientpond.go)：`manifest.json` = `{schema:1, files:[{source,target,sha256,size}]}`。

- 目标文件**白名单**（第 33–40 行，防止清单越界改任意文件）：

```text
GameAssembly.dll
rf4_x64_Data/level3
rf4_x64_Data/level3.resS
rf4_x64_Data/sharedassets3.assets
rf4_x64_Data/sharedassets3.assets.resS
rf4_x64_Data/resources.assets
```

- 清单里的 `source` 走 `safeJoin`（拒绝绝对路径与 `..`）；`size` 与 `sha256` 都校验；
- 目标已有不同内容 → 先备份到 `<游戏目录>\.rf4-local\pond-backup\<文件名>.<时间戳>`，
  并写 `state.json` 记录 `{target, backup, sha256}`；
- 覆盖后再算一次 SHA-256 校验；
- 清单缺失/损坏/校验失败 → **只记日志、跳过、不阻断启动**（这是刻意设计：补丁是可选增强）；
- `restorePondPatch` 按 `state.json` 写回并删掉记录，只撤销自己装过的文件。

### 9.3 模组部署与注入

[clientmods.go](../cmd/join/clientmods.go)：`client-mods.json` = `{schema:1, mods:[{name,kind,src,dst,sha256,inject}]}`。

- `kind` ∈ `dll | file | bundle`；`src` 相对 exe 目录（也允许绝对）；`dst` 必须相对且不得越界；
- 源文件 SHA-256 与清单不符 → 报错（这是**阻断**的，与福袋补丁不同）；
- 目标一致就跳过（`UpToDate`）；不一致先备份到 `<游戏目录>\.rf4-mod\.backup\<时间戳>\`，
  再复制并复验，最后写 `.rf4-mod/state.json`；
- `inject: true` 且 `kind: dll` 的项，在游戏进程启动后注入（[inject_windows.go](../cmd/join/inject_windows.go)）：

```text
OpenProcess(PROCESS_CREATE_THREAD|QUERY_INFORMATION|VM_OPERATION|VM_WRITE|VM_READ)
→ VirtualAllocEx → WriteProcessMemory(UTF-16 路径)
→ CreateRemoteThread(LoadLibraryW, 路径) → WaitForSingleObject(5s)
```

  失败重试 5 次、间隔 700ms，结果只写 `.rf4-mod/inject.log`，**不阻断游戏启动**
  （模组自己在 `DllMain` 里等 `GameAssembly.dll` 就绪，不需要精确卡时机）。

---

## 10. 诊断工具（`RF4诊断.exe`）

同一份源码、控制台子系统、同一套 ldflags 编译（[diagnose.go](../cmd/join/diagnose.go)）。
**只读**：不写日志、不改 hosts、不装证书，输出同时写 `RF4诊断报告.txt` 供玩家回传。

检查项（按顺序）：

1. 时间 / 系统版本（`RtlGetVersion`）/ 程序信息 / 是否管理员 / 启动器日志位置；
2. 生效地址与**配置来源**（host/port/region/cert 各自的 source）+ 引导 source/key_id + 回退警告；
   回环地址额外提示"这是本地联调包"；
3. 服务器 IP 解析 + TCP 3 秒连通性；
4. hosts 映射是否正确 + 系统实际解析结果是否一致（能抓到 DNS 缓存/安全软件干扰）；
5. 证书有效期（含 30 天内将过期告警）+ 是否已在根存储；
6. 本机 443 状态：`ours`（是我们代理，用 TLS 对端证书指纹比对）/ `other`（被别的程序占用，
   致命）/ `none`；
7. 游戏路径、`GameAssembly.dll` 是否被改、游戏是否在运行（`tasklist /FI`）；
8. `join.json` 是否可解析、字段是否合法。

退出码：有 `fail` 项返回 1，否则 0。

---

## 11. 一键还原（`--restore`）

`restoreSummary`（[restore.go](../cmd/join/restore.go#L199-L232)）只撤销**本工具写过的东西**：

1. hosts：删除生效的 RF4 映射行 + `# RF4 local server` 标记行，其余原样保留；
   需要时提权 `--restore-hosts` 并轮询确认；先备份 `hosts.rf4-backup-*`；
2. 证书：§4.5 的所有候选指纹逐个 `certutil -delstore -user Root`；
3. 福袋补丁：按 `state.json` 写回原文件。

明确**不**做的事：不动 `GameAssembly.dll`（加入流程已还原过），
`.rf4-local` / `.rf4-mod` 下的备份全部保留（玩家之后可能还要用第三方登录器）。

---

## 12. 服务端网关实现要点（与一键加入直接相关的部分）

### 12.1 路由分发

`serveSpecial`（[login.go](../internal/gateway/login.go#L294-L334)）在登录处理器之前拦截：

| 路径 | 方法 | 处理 |
| --- | --- | --- |
| `/api/join-login` | POST | 启动器专用登录（§5.2） |
| `/.well-known/rf4-join.json` | GET | 签名配置信封；非 GET → 405；缺密钥/证书 → 503 |
| `/presence` | GET | 反代到 gameserver 观测口的在线快照 |
| 其它任意路径 | * | 旧客户端登录（`<logon>` XML），**保持不动** |

`handleJoinConfig` 响应头：`Content-Type: application/json; charset=utf-8`、
`Cache-Control: no-store`、`X-Content-Type-Options: nosniff`。

`currentJoinConfig`（第 362–378 行）用**当前 TLS 叶证书**（`tls.LoadX509KeyPair` 的第一张）
组装载荷；监听端口为 `0` 时从 `s.ln.Addr()` 取真实端口；主机取 `advertise_host`，
回落 `login_addr` 的主机部分（`joinconfig.LoginHostPort`）。

### 12.2 令牌存储结构

[migrations/00004_runtime.sql](../internal/store/migrations/00004_runtime.sql)：

```sql
CREATE TABLE IF NOT EXISTS gw_token(
    token      TEXT PRIMARY KEY,
    info_json  TEXT NOT NULL,   -- {userid, issued_at, region}
    expires    REAL NOT NULL
);
CREATE TABLE IF NOT EXISTS gw_handoff(
    token      TEXT PRIMARY KEY,
    state_json TEXT NOT NULL,   -- {rc4_in, rc4_out, next_wire_id, saved_at}
    saved_at   REAL NOT NULL
);
```

`SaveToken` 用 `ON CONFLICT ... DO UPDATE`（幂等 upsert）；
`LookupToken` 精确匹配失败后按前缀匹配（长度 ≥ 8）。

### 12.3 realtime 接入（登录之后）

`handleConn`（[realtime.go](../internal/gateway/realtime.go#L299-L564)）顺序固定：

1. 读**认证包**：`0x01 | 重连标记(0/1) | u32 LE tokenLen | token`
   （`proto.TryParseAuthPacket`，[frame.go](../internal/proto/frame.go#L113-L163)）；
2. `LookupToken` 校验：**未登记或过期一律拒绝**（不接受"从 token 里解析 uid 放行"）；
3. 被顶号的旧 token 拒绝接入（`tokenSuperseded`）；
4. 写问候 `GreetingUUID = "DAB12FBC-828D-4E00-B222-FB0D6EE7BF23"`
   （值错客户端会一直停在未连接状态）；
5. 消费到含 `<hermes>` 的那一帧为止（**不能多吞**后面同包的业务帧，否则 RC4 失步）；
6. RC4 初始化，密钥 = `[]byte(token)`；重连优先承接 `gw_handoff` 里的双流与 `next_wire_id`；
7. 同账号顶号：新会话顶掉旧连接，旧 token 作废并删其 handoff；
8. 隧道 `OPEN` 通知 gameserver；
9. 单写者 goroutine：分配 `wire_id` → RC4 → 写 socket；每 2 秒存一次 handoff；
10. 读循环：**先回 ACK 再解密**（`ack_client_frames`），`wire_id` 透传。

关键不变量：

- 登录 token 就是 RC4 密钥，**整串**参与 KSA；
- ACK 不消耗 keystream，但顺序必须是 ACK → 解密；
- 帧分配、加密、写 socket 必须同一个写者，否则下行会乱序；
- handoff 只在同一次网关进程内有效（`cmd/gateway/main.go` 启动时清表）。

### 12.4 内部隧道（网关 ↔ gameserver）

[tunnel.go](../internal/tunnel/tunnel.go)：magic `RF4T1` + 双向
`HMAC-SHA256(psk, "RF4T1\0<role>")` 握手；记录格式
`[u32 total_len][u8 type][u64 session_id][payload]`（小端），
type = `OPEN(0x01)/DATA(0x02)/CLOSE(0x03)/PING(0x04)/PONG(0x05)`。
`OPEN` 的 payload 是 JSON `{token, userid, reconnect, client_ip}`。

> 该握手适合内网/回环；公网部署应改 mTLS（源码注释明说）。

---

## 13. 端到端时序

```text
玩家双击 RF4一键加入.exe
  │
  ├─[后台] GET https://<host>/.well-known/rf4-join.json
  │        └─ Ed25519 验签 → 得 host/port/region/certificate
  │        失败则：缓存(重验签) → join.json 本地证书 → 编译内置值
  │
  ├─ 窗口出现（880×520，秒开，先不碰磁盘）
  ├─ 玩家填 服务器 / 账号 / 密码 / 游戏目录（自动保存 join.json，密码不存）
  │
  ├─ 点「登录」→ POST /api/join-login (login, password=SHA1)
  │        └─ 校验响应证书 == TLS 对端证书；校验 userid/token/logintoken/expires
  │        └─ 证书写 %LOCALAPPDATA%\rf4-join\login-cert-*.crt + certutil 装机
  │        └─ 令牌 DPAPI 加密写 login.bin
  │
  ├─ 点「启动游戏加入服务器」→ 后台校验 sessionMatches（服务器/账号/证书/有效期）
  │        └─ 校验通过 → 关窗，回主流程
  │
  ├─ materializeRuntimeCertificate → ensureCertFile → certutil 装证书到 Root
  ├─ inspectHosts → 需要时提权 --apply-hosts <ip>（写 127.0.0.1 或服务器 IP）
  ├─ 定位 rf4_x64.exe（配置 → Steam 库 → 注册表卸载项 → 常见盘符 → 文件选择框）
  ├─ checkClientDLL（必要时备份+还原 GameAssembly.dll）
  ├─ applyPondPatch（可选，失败不阻断）
  ├─ applyMods（可选，失败阻断）
  ├─ plan.UseProxy ? startLoginProxy(127.0.0.1:443 → host:port, TLS1.3 出站)
  ├─ writeGameSession 写 Session.dat（login / login_token / token_timestamp）
  ├─ 启动 rf4_x64.exe -region <REGION>
  ├─ injectMods（inject=true 的 DLL）
  └─ 有代理时 cmd.Wait() 保持代理存活到游戏退出
```

游戏侧（不在一键加入代码内，供理解上下文）：
`rf4_x64.exe` 读 `Session.dat` → HTTPS 登录（可能走 443 本机代理）→ 拿 realtime 地址与 token
→ TCP 9341 认证包 + 问候 + hermes + RC4 → 业务指令。

---

## 14. 安全边界与已知限制（不要"顺手优化"掉）

| 项 | 现状 | 为什么不能随便改 |
| --- | --- | --- |
| 客户端密码 | 明文 → SHA1 十六进制上传 | 游戏客户端协议就是这样；改算法两边都得改 |
| 密码存储 | 不落盘、不进日志 | 已有测试与代码约束；泄露即账号泄露 |
| 首次配置拉取 | `InsecureSkipVerify: true` | 首次无信任锚，靠 Ed25519 验签；改成跳过验签=信任链崩塌 |
| 配置私钥 | 只在服务端 `certs/join-config.key` | 进客户端/进包=任何人都能改服务器地址 |
| hosts 改写 | 需要管理员，写前备份 | 直接改系统文件，必须可回滚 |
| 令牌 | 明文 JSON 存 SQLite + DPAPI 缓存 | 本地单机部署模型；公网部署要自己加边界 |
| 隧道 PSK | 内网 HMAC 握手 | 公网应改 mTLS（源码注释已标） |
| 发布 ZIP | 白名单 + 打包后复检 | 防止令牌/会话/日志/私钥被带出 |
| 第三方 DLL 判定 | 体积差 8 MiB 阈值 | 调大→可能覆盖 Steam 新版本；调小→漏判 |

已知限制：

1. `cmd/join` 全部文件带 `//go:build windows`，非 Windows 编译不出（`go vet ./...` 在 Linux
   会把整个包排除，属预期）。
2. 本机 443 被占用时无法起反代，只能报错让玩家关掉占用程序。
3. 游戏被 Steam 更新后，`client-dll/GameAssembly.dll` 副本可能过期——重新打包时用新的
   `-GamePath` 让它重新取副本。
4. `pond-patch/` 约 500MB，默认不进 ZIP；分发给玩家需要单独传输或重新打包时加 `-PondPatchInZip`。

---

## 15. 测试、门禁与提交纪律

### 15.1 现有测试（`cmd/join/*_test.go`，共 62 个 `Test*`）

| 文件 | 覆盖 |
| --- | --- |
| `main_test.go` | hosts 重写/还原/检查、连接规划、游戏路径归一化、json 还原与 BOM、DLL 判定 5 种分支、反代转发、日志非阻塞、窗口状态机（`canStart` 不读证书文件、登录成功必须手动启动、字段变更使会话失效） |
| `login_test.go` | `/api/join-login` 请求与响应校验、证书不一致拒绝、DPAPI 往返与绑定、`Session.dat` 保留未知字段与 BOM、错误提示文案 |
| `runtime_config_test.go` | 远程/缓存/内置回退、CLI/env 优先级、篡改拒绝、重定向与明文拒绝、`join.json` 往返、废弃 host/port 字段忽略 |
| `clientmods_test.go` | 清单缺失/损坏跳过、部署、跳过已最新、备份被改目标、源哈希不符拒绝、dst 越界拒绝、dry-run 不落盘 |
| `clientpond_test.go` | 安装+还原、坏清单拒绝、缺清单静默 |
| `dialog_persist_test.go` | 输入合并规则、往返持久化 |

服务端侧：`internal/gateway/join_config_test.go`、`join_login_test.go`、
`login_auth_test.go`、`internal/joinconfig/joinconfig_test.go`（共 19 个 `Test*`）。

### 15.2 门禁（改动后必须跑）

```powershell
go build ./...
go vet ./...
go test ./cmd/join/... ./internal/gateway/... ./internal/joinconfig/...
go run ./tools/doccheck          # 文档契约：索引登记 / 死链 / 文档引用
```

`docs/` 根目录下**每份 .md 都必须在 [docs/README.md](README.md) 登记文件名**，
否则 `doccheck` 直接失败（规则 `doc-index`）。

#### 本次改动实测结果（2026-12-06）

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | 通过（exit 0） |
| `go vet ./...` | 通过（exit 0） |
| `go test ./cmd/join/...` | 通过（`ok rf4server/cmd/join 0.424s`） |
| `go test ./internal/joinconfig/...` | 通过 |
| `go test ./internal/gateway/...` | **1 项失败**：`TestNextUseridCorruptCounter/#00`，报 `兼容鱼生态昼夜曲线迁移编号: constraint failed: UNIQUE constraint failed: schema_migrations.version (1555)` |
| `go run ./tools/doccheck` | 新增文档已登记，无新增 issue（现存 4 条 `doc-index` 为历史遗留） |

`TestNextUseridCorruptCounter` 的失败**与本次改动无关**：把本次文档改动 stash 掉后在干净树上
重跑，仍然以同一报错失败；且失败点在建临时库的 `db.Migrate()`，不在被测算逻辑里。
它是 `internal/store` 迁移编号重映射与新建库内容之间的既有冲突（`store.go` 第 187–191 行
把 `00070_fish_ecology_diel_curve` 重映射到 73，而新建库里已有 73），`./internal/store` 包自身测试通过。
修它属于迁移编号治理，应单独走 spec，不要顺手塞进文档改动里。

### 15.3 提交纪律

- 最小 diff：只改与任务相关的文件，不做顺带重构/全仓格式化。
- 改完把结论回写 `发布说明.md` 顶部，并**重打包** `dist/RF4一键加入/`（仓库约定）。
- 涉及游戏协议字段时先跑 `tools/proto.ps1 <命令号>` 核对响应类/字段 op/数组元素 args code
  （见 [CLAUDE.md](../CLAUDE.md)）；一键加入本身不产生游戏协议帧，`Session.dat` 是**文件格式**不是网络协议。

---

## 16. 常见故障 → 看哪里

日志默认在 `dist/RF4一键加入/RF4一键加入.log`（exe 同目录不可写时回退
`%LOCALAPPDATA%\RF4一键加入\join.log`），每行带 `+<毫秒>` 相对时间，卡在哪一步一眼可见。

| 现象 | 先看 | 典型原因 |
| --- | --- | --- |
| 双击没窗口 | 日志是否只有 `=== 启动 ===` | GDI+ 初始化失败 / 创建窗口失败 |
| 窗口出现但点不动 | 日志有无 `窗口已显示` | 消息循环没跑在窗口线程（`LockOSThread` 丢失） |
| 登录报「账号或密码错误」 | 网关日志 `启动器登录被拒绝` | 凭据错 / 账号未注册且 `login_account` 不匹配 |
| 登录报「登录尝试过于频繁」 | 429 | 5 次/分钟限流，等 1 分钟 |
| 登录报「证书不可信或服务器地址不匹配」 | 「证书」段 | 目标证书 SAN 不含所填 host / 首次连接证书链错 |
| 「游戏服务器未响应」 | `客户端 DLL 判定` | 第三方登录器改过 DLL 且未还原 / 本机 443 反代没起 |
| 服务器收不到任何登录请求 | `hosts 目标=` / `服务器地址=` | 打包用了 `127.0.0.1` 而玩家在别的机器（历史事故） |
| 本机 443 无法监听 | 日志 `启动登录代理失败` | 端口被占用（本机同时跑着 gateway 时必然冲突） |
| `join.json` 被还原 | `自检: join.json 已还原为标准配置` | 文件损坏/字段非法（`region` 非 2 位、`cert` 空、`server` 非法） |
| 证书年复一年失效 | 诊断报告「证书已过期」 | 服务端证书 10 年期，过期需重新生成 `certs/server.crt` |

一键把上面大多数项跑一遍：`RF4诊断.exe`（只读，输出 `RF4诊断报告.txt`）。

---

## 17. 扩展指引（想加功能时改哪）

| 我要… | 改哪里 | 注意 |
| --- | --- | --- |
| 加登录方式（如邀请码） | `internal/gateway/login.go` `handleJoinLogin` + `cmd/join/login.go` 请求/校验 | 响应必须同时给 token 与 logintoken，否则 `Session.dat` 免登录失效 |
| 换配置下发格式 | `internal/joinconfig` 的 `Config`/`Seal`/`Open`/`Validate` + 打包脚本的 `-ConfigKeyPath` | 客户端与服务端共用该包，改字段等于改协议；旧客户端会拒绝新 schema |
| 加客户端资源分发 | 仿 `clientmods.go` 写清单+哈希+备份 | 目标路径必须白名单/越界校验；失败要能"跳过不阻断" |
| 加诊断项 | `diagnose.go` `runDiagnose` 里 `add(level, ...)` | 只读，不写系统 |
| 改窗口外观 | `dialog.go` 的 `draw*` / `layout` / 配色常量 | WC_PAINT 路径禁止 I/O；改完跑窗口状态机测试 |
| 支持新游戏版本 | `clientVersionBase`、`client-dll/` 副本、`pond-patch/` 清单 | 三处版本必须匹配同一客户端版本 |
| 服务端换端口 | 不用改代码：改 `config.yaml` 后重打包（ldflags 注入）或用 `--server` 覆盖 | 非 443 会自动走本机反代 |

---

## 18. 关键文件与行号索引

| 主题 | 位置 |
| --- | --- |
| 启动器主流程 | [cmd/join/main.go](../cmd/join/main.go#L566-L928) |
| hosts 重写/检查 | [cmd/join/main.go](../cmd/join/main.go#L170-L235)、[preflight.go](../cmd/join/preflight.go#L220-L272) |
| 证书安装 | [cmd/join/main.go](../cmd/join/main.go#L288-L299) |
| 连接规划 | [cmd/join/preflight.go](../cmd/join/preflight.go#L88-L111) |
| 内置默认值（ldflags） | [cmd/join/preflight.go](../cmd/join/preflight.go#L21-L34) |
| 登录请求与校验 | [cmd/join/login.go](../cmd/join/login.go#L110-L230) |
| DPAPI 缓存 | [cmd/join/login.go](../cmd/join/login.go#L279-L360) |
| 会话绑定校验 | [cmd/join/login.go](../cmd/join/login.go#L369-L422) |
| Session.dat | [cmd/join/login.go](../cmd/join/login.go#L424-L495) |
| 签名配置格式 | [internal/joinconfig/joinconfig.go](../internal/joinconfig/joinconfig.go#L28-L196) |
| 配置签名密钥 | [internal/joinconfig/joinconfig.go](../internal/joinconfig/joinconfig.go#L221-L261) |
| 运行时解析/回退 | [cmd/join/runtime_config.go](../cmd/join/runtime_config.go#L334-L505) |
| 远程拉取约束 | [cmd/join/runtime_config.go](../cmd/join/runtime_config.go#L174-L222) |
| 本机 443 反代 | [cmd/join/proxy.go](../cmd/join/proxy.go#L126-L235) |
| DLL 还原判定 | [cmd/join/clientdll.go](../cmd/join/clientdll.go#L154-L251) |
| 模组部署/注入 | [cmd/join/clientmods.go](../cmd/join/clientmods.go#L121-L283)、[inject_windows.go](../cmd/join/inject_windows.go) |
| 福袋补丁 | [cmd/join/clientpond.go](../cmd/join/clientpond.go#L97-L280) |
| 一键还原 | [cmd/join/restore.go](../cmd/join/restore.go#L199-L232) |
| 诊断工具 | [cmd/join/diagnose.go](../cmd/join/diagnose.go#L59-L276) |
| 窗口与线程模型 | [cmd/join/dialog.go](../cmd/join/dialog.go#L1115-L1259)、[dialog.go](../cmd/join/dialog.go#L1342-L1470) |
| 服务端登录接口 | [internal/gateway/login.go](../internal/gateway/login.go#L388-L477) |
| 服务端配置接口 | [internal/gateway/login.go](../internal/gateway/login.go#L336-L378) |
| 服务端自签证书 | [internal/gateway/certgen.go](../internal/gateway/certgen.go) |
| 令牌格式 | [internal/gateway/login.go](../internal/gateway/login.go#L788-L830) |
| 令牌存储 | [internal/gateway/sqlitestore.go](../internal/gateway/sqlitestore.go)、[00004_runtime.sql](../internal/store/migrations/00004_runtime.sql) |
| realtime 握手/RC4 | [internal/gateway/realtime.go](../internal/gateway/realtime.go#L299-L599) |
| 隧道协议 | [internal/tunnel/tunnel.go](../internal/tunnel/tunnel.go#L1-L142) |
| 打包脚本 | [tools/package-join.ps1](../tools/package-join.ps1) |
| 公钥导出工具 | [tools/join-config-key/main.go](../tools/join-config-key/main.go) |
| 端到端链路图 | [docs/architecture.md](architecture.md) |
| 部署与端口 | [docs/deploy.md](deploy.md) |
| 客户端回归项 | [docs/client-checklist.md](client-checklist.md) |
| 调试工作流 | [docs/debugging-workflow.md](debugging-workflow.md) |

---

## 18. 在本仓库的落地状态（2026-12-06 实测）

本节的结论来自**本仓库实际构建与测试输出**，不是设计意图。

### 18.1 已落地的部分

| 组件 | 状态 | 验证 |
| --- | --- | --- |
| `internal/joinconfig` | 已引入 | `go test ./internal/joinconfig/` 通过 |
| `cmd/join`（19 个文件，含 62 个 `Test*`） | 已引入 | `go test ./cmd/join/` 通过（windows 构建） |
| `/.well-known/rf4-join.json` | 已实现 | `TestJoinConfigEndpointServesSignedEnvelope` 断言信封 schema/signature/key_id 完整且与当前公钥指纹一致 |
| `POST /api/join-login` | 已实现 | `TestJoinLoginWithAdminCreatedAccount` 断言双令牌 + 配置可校验 + UID 绑定账号 |
| 限流（5 次/分钟/来源 IP） | 已实现 | `joinLoginRateLimiter`，`X-Forwarded-For` 不参与 |
| `tools/package-join.ps1` + `tools/join-config-key` | 已引入 | `go build ./tools/join-config-key/` 通过 |
| HTTPS 证书自签 | 沿用 [`certgen.go`](../internal/gateway/certgen.go) | 与上游一致 |

### 18.2 与本文其余章节的差异

本节其余章节描述的是**参考实现（fork）**的完整形态。本仓库的落地版本有以下差异，
改动前请以本节的代码位置为准：

1. **登录凭据是可选的**（§5.1 的 `handleLogin`）：
   本仓库为了兼容上游既有客户端与测试，`handleLogin` 分三种情况——
   `login_token.php` 免密续登、带凭据走账号校验、**不带凭据时沿用「按来源 IP 分配 UID」
   的设备身份模式**。这不是疏漏，删掉该分支会让上游既有测试全部 401。

2. **账号来自 `gw_account`，由管理员创建**（不再有邀请码）：
   `authenticateCredentials` 命中账号表时绑定固定 UID，未命中回退配置单账号；
   被停用的账号（`status='disabled'`）一律拒绝。详见
   [注册与玩家账号实现说明](registration-and-accounts.md)。

3. **`/api/join-login` 的响应结构**沿用本文 §5.1 的拍平格式：
   `joinconfig.Config` 的字段内联 + `userid` / `token` / `logintoken` / `expires_at`。

4. **私钥路径**由 `gateway.join_config_key_file` 配置，默认 `certs/join-config.key`；
   启动时 `EnsurePrivateKey` 生成（`O_EXCL` 独占，0600）。

5. **个人中心**（`/portal/`）与注册入口共用同一 `portal.Server`；
   注册入口默认 403（玩家不能自助注册），由 `gateway.player_register_enabled` 控制。

### 18.3 门禁结果

| 命令 | 结果 |
| --- | --- |
| `go build ./...` | 通过（exit 0） |
| `go test ./cmd/join/ ./internal/joinconfig/` | 通过 |
| `go test ./internal/gateway/ -run TestJoin` | 通过（4 项） |
| `go run ./tools/doccheck` | 通过（issues=0） |

