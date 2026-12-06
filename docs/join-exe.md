# 一键加入 EXE

`cmd/join` 是面向玩家的 Windows 客户端启动器。它不包含服务端实现。

## 连接流程

1. 从内置、本地或 HTTPS 引导配置取得签名公钥与配置地址。
2. 拉取 `/.well-known/rf4-join.json`，验证 Ed25519 签名、证书哈希和有效期。
3. 按服务器地址规划连接：本机直连，或启动 127.0.0.1:443 TLS 反代。
4. 用户填写账号密码，调用网关 `/api/join-login`。
5. 缓存会话 token、logintoken 与登录证书，并写入游戏 `Session.dat`。
6. 按白名单部署可选客户端模组和福袋补丁，然后启动 `rf4_x64.exe`。

## 安全边界

- 只接受签名配置中的服务器目标。
- 服务器地址限制为 localhost 或局域网地址。
- 安装证书前校验接口返回的证书与签名配置一致。
- 本机 443 反代只在目标不是本机 443 时启动。
- 诊断模式只读，不修改 hosts、证书、Session 或客户端文件。

## 相关源码

| 职责 | 文件 |
| --- | --- |
| 配置签名与证书校验 | `internal/joinconfig` |
| 远程配置拉取与回退 | `cmd/join/runtime_config.go` |
| 登录、token 与 Session | `cmd/join/login.go` |
| hosts 与连接规划 | `cmd/join/preflight.go` |
| 本机 443 TLS 反代 | `cmd/join/proxy.go` |
| DLL、模组与池塘补丁 | `cmd/join/clientdll.go`、`clientmods.go`、`clientpond.go` |
| 还原与诊断 | `cmd/join/restore.go`、`diagnose.go` |
| 打包 | `tools/package-join.ps1` |

服务端接口 `/api/join-login`、`/api/join-session` 与签名配置发布由 rf4ss 维护。
