# 一键加入 EXE

`cmd/join` 是面向玩家的 Windows 客户端启动器。它不包含服务端实现。

## 连接流程

1. 从内置、本地或 HTTPS 引导配置取得签名公钥与配置地址。
2. 拉取 `/.well-known/rf4-join.json`，验证 Ed25519 签名、证书哈希和有效期。
3. 按服务器地址规划连接：本机直连，或启动 127.0.0.1:443 TLS 反代。
4. 用户填写账号密码，调用网关 `/api/join-login`。
5. 缓存会话 token、logintoken 与登录证书，并写入游戏 `Session.dat`。
6. 按白名单部署可选客户端模组和福袋补丁，然后启动 `rf4_x64.exe`。
7. 启动游戏后 `RF4 开源版启动器.exe` 窗口保持打开，本地受管服务端与 443 登录代理持续运行，直到玩家手动关闭 `RF4 开源版启动器.exe` 才统一清理。

游戏运行期间主按钮显示「游戏运行中」并禁止重复启动；游戏退出后自动恢复。若在启动流程尚未完成时手动关闭窗口，尚未启动的游戏会被取消，迟到的服务端启动请求也会被拒绝，随后统一清理代理和受管服务端。

## 安全边界

- 只接受签名配置中的服务器目标。
- 服务器地址限制为 localhost 或局域网地址。
- 安装证书前校验接口返回的证书与签名配置一致。
- 本机 443 反代只在目标不是本机 443 时启动。
- 诊断模式只读，不修改 hosts、证书、Session 或客户端文件。

## 界面语言与游戏区域

join 窗口支持简体中文、English、Français、Русский。启动时默认按 Windows 系统显示语言自动选择（未匹配到支持的语言时默认简体中文），仅在界面中手动切换语言时写入 `join.json` 的 `language` 字段。

启动时的语言优先级：

1. `--lang <zh|en|fr|ru>`
2. `RF4_JOIN_LANG`（兼容 `RF4_LANG`）
3. `join.json` 中已保存的 `language`
4. Windows 显示语言
5. 简体中文

支持账号语言偏好的网关会在启动游戏前恢复当前玩家的游戏地区。第一次升级后，在语言菜单里选一次，再启动游戏。再次切换也按此操作。手动指定的 `--region` / `RF4_JOIN_REGION` 优先，其次是本次菜单选择、显式语言参数和语言环境变量。这些明确选择会随启动同步给当前账号。Windows 自动识别、上次保存的窗口语言和后台登录检查都不会覆盖账号偏好。游戏实际可选语言取决于客户端。

使用旧网关或账号尚无偏好时，启动 `rf4_x64.exe` 的本地 `-region` 参数优先级如下：

1. `--region` / `RF4_JOIN_REGION`
2. 玩家选择的界面语言（`--lang`、`RF4_JOIN_LANG`/`RF4_LANG`、`join.json` 的 `language` 或界面语言菜单切换）：`zh→CN`、`en→EN`、`fr→FR`、`ru→RU`
3. 远程签名配置、`join.json` 的 `region` 或打包默认值
4. 电脑 Windows 语言自动匹配（`CN`/`EN`/`RU`/`FR`/`DE`/`PL`/`KR`/`ES`/`PT`/`IT`，未匹配时默认 `CN`），且不会把自动识别结果固化进 `join.json`

## 相关源码

| 职责 | 文件 |
| --- | --- |
| 四语言目录与回退 | `internal/joini18n` |
| 系统语言检测与持久化入口 | `cmd/join/i18n.go` |
| 配置签名与证书校验 | `internal/joinconfig` |
| 远程配置拉取与回退 | `cmd/join/runtime_config.go` |
| 登录、token 与 Session | `cmd/join/login.go` |
| hosts 与连接规划 | `cmd/join/preflight.go` |
| 本机 443 TLS 反代 | `cmd/join/proxy.go` |
| DLL、模组与池塘补丁 | `cmd/join/clientdll.go`、`clientmods.go`、`clientpond.go` |
| 还原与诊断 | `cmd/join/restore.go`、`diagnose.go` |
| 打包 | `tools/package-join.ps1` |

服务端接口 `/api/join-login`、`/api/join-session` 与签名配置发布由 rf4ss 维护。

## 运行时状态与分发安全

`RF4 开源版启动器.exe` 的缓存分两类，落点**必须分开**：

| 类别 | 内容 | 落点 |
| --- | --- | --- |
| 凭据 | `login.bin`（登录令牌）、`login-cert-*.crt`、`join-active-*.crt` | 只在本机用户缓存目录（`%LOCALAPPDATA%\rf4-join`） |
| 通用状态 | 主题、语言偏好 | 可在 exe 目录的 `.rf4-join` |

**凭据永远不写 exe 目录**（`resolveSecretCacheDir` 的候选里不含 exe）。原因：exe 目录会被整体打包分发，凭据落在那里就会把打包者的登录态送给收包人，表现为「登录乱登、登到别人号上」。

另外做两道防护：

1. `RF4 开源版启动器.exe` 启动时调用 `purgeExeLocalSecrets`，清理旧版本残留在 exe 目录的 `login.bin` 与证书缓存。
2. `tools/package-launcher.ps1` 打包前后各清一次 `.rf4-join` 目录，避免开发者本机运行残留混进包。

> `join.json` **不在**清理清单里：它由 rf4ss 发布包生成（服务器地址 + 配置签名公钥），属于必须分发的合法文件。
