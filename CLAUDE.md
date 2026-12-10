# CLAUDE.md —— OFCL 仓库入口

本仓库只维护 RF4 客户端入口和联机工具。服务端模拟器属于另一个仓库：
`OpenFisherCommunity/rf4_server_simulator`。

## 仓库边界

- 可以修改：`cmd/launcher`、`cmd/join`、`internal/joinconfig`、`internal/panelui`、
  `internal/supervisor`、`internal/logging`、`internal/buildinfo`、`internal/updatecheck`。
- 不在本仓库新增：数据库、SQLite 迁移、协议处理器、玩法/结算、服务端后台、静态游戏数据。
- launcher 只通过 rf4ss 发布的二进制边界工作，不 import 服务端 `internal` 包。
- `admin.exe`、`gateway.exe`、`gameserver.exe`、`seed.exe` 由 rf4ss 发布包提供。

## 跨仓库流程

需要服务端能力时：

1. 先在 rf4ss 当前 `main` 上开隔离分支。
2. 只提交服务端相关内容。
3. cherry-pick 或重放既有提交时保留原作者姓名和邮箱。
4. 完成 Go 全量测试、构建、vet 和必要 UI 测试后提 PR。

本仓库只消费发布契约，不复制服务端实现。

## 事实入口

| 要做什么 | 去哪 |
| --- | --- |
| 登录器连接、证书、Session、hosts | `cmd/join`、`internal/joinconfig`、`docs/join-exe.md` |
| 跨版本升级、data 目录迁移、WAL 残留报错 | `docs/upgrade.md`、`internal/dataguard` |
| 外部服务进程监督与管理后台代理 | `cmd/launcher`、`internal/supervisor` |
| 启动器界面文案与语言 | `cmd/launcher/panel.html`、`internal/panelui`、`tools/gen_panel_i18n.py` |
| 打包分发、文件落点、红线、AI 打包约束 | `docs/packaging.md` |
| 服务端实现 | rf4ss 仓库 |

## 完成判据

```powershell
go test ./...
go vet ./...
go build ./...
gofmt -l cmd internal tools
```

改 UI 时还要运行 Playwright 用例；不能只检查静态 HTML。
