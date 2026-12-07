# OFCL Launcher & Online

[English](README.en.md) · [日本語](README.ja.md) · [Français](README.fr.md) · [Русский](README.ru.md)

OFCL 负责 RF4 的客户端入口：本地服务控制中心、开源版登录器、联机连接与客户端诊断。
服务端模拟器、数据库迁移、协议实现、钓玩逻辑和管理后台源码统一维护在
[rf4_server_simulator](https://github.com/OpenFisherCommunity/rf4_server_simulator)。

> 本仓库不包含游戏本体，也不再包含或编译服务端。

**普通玩家请直接下载 [rf4ss Windows 完整包](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest)。** Release/Preview 打包时会自动嵌入本仓库对应通道的最新客户端工具，解压即可启动，无需再手工拼包。OFCL 自己的 Release 只提供单独更新客户端工具使用的一套最新版包。

## 组成

| 程序 | 职责 |
| --- | --- |
| `cmd/launcher` | 监督 rf4ss 发布的 `seed.exe`、`gameserver.exe`、`gateway.exe`、`admin.exe`，提供控制中心、日志、hosts 切换与启动游戏。 |
| `cmd/join` | 开源版登录/联机启动器，负责服务端配置校验、证书处理、登录、`Session.dat`、本机 443 反代、客户端文件检查与诊断。 |
| `internal/joinconfig` | 客户端与服务端共享的签名配置契约。 |

启动器通过进程边界调用 rf4ss，不链接服务端 Go 包，也不读取服务端数据库。

## 使用方式

### 登录现有服务器

运行发布包中的 `bin/join.exe`，填写服务器地址、账号和密码。工具会校验服务端签名配置、
安装当前 HTTPS 证书，并引导客户端连接目标服务器。

### 本地服务端

1. 下载并解压 rf4ss 的 Windows 发布包。
2. 双击 `启动服务器.cmd`；需要联机客户端时双击 `加入服务器.cmd`。
3. 打开 `http://127.0.0.1:9500` 完成首次启动和游戏路径设置。

发布包内已经包含 `bin\launcher.exe`、`bin\join.exe`、`bin\join-config-key.exe` 和与本机服务端匹配的 `bin\join.json`。launcher 会先运行同目录的 `seed.exe`，随后按顺序启动 `gameserver.exe`、`gateway.exe` 和 `admin.exe`。

## 开发

```powershell
go test ./...
go vet ./...
go build ./...
.\build.ps1
```

产物在 `bin/launcher.exe`、`bin/join.exe` 和 `bin/join-config-key.exe`。本地只打客户端工具包时运行 `.\tools\package-launcher.ps1 -Zip`；该脚本不会下载或拼装 rf4ss。

界面测试：

```powershell
$env:NODE_PATH = "<node_modules>"
$env:RF4_TEST_BROWSER = "<Chrome or Edge executable>"
node --test --test-concurrency=1 cmd\launcher\*_test.cjs
```

## 边界

- 需要修改协议、服务端账户、数据库、玩法、管理后台或静态数据时，改 rf4ss 并提交 PR。
- 需要修改登录器、联机连接、客户端诊断、服务端进程监督或控制中心时，改本仓库。
- 服务端 PR 必须保留原提交作者信息，不把迁移内容改写成无来源的新实现。
- OFCL 只发布最新一套客户端工具；完整游戏包由 rf4ss 在 Release/Preview 时自动嵌入 OFCL 产物。

## 许可

采用 [MIT 许可证](LICENSE)。仅用于本地游玩、学习研究与可信局域网交流。
