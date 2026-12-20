# OFCL Launcher & Online

> **历史版本与迁移**
>
> OFCL 的登录、连接诊断与服务控制组件现由 RF4 Hub 维护。新玩家下载 Hub，运行 `RF4Hub.exe`。已有 OFCL 存档时，先在旧版中停服并备份，再按迁移指南将进度导入 Hub。以下内容供维护旧版安装时查阅。
>
> [下载 RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB/releases/latest) · [迁移存档](https://github.com/OpenFisherCommunity/RF4_HUB/blob/main/docs/migration-from-ofcl.md) · [向 Hub 反馈问题](https://github.com/OpenFisherCommunity/RF4_HUB/issues)

[English](README.en.md) · [Français](README.fr.md) · [Русский](README.ru.md)

OFCL 是 RF4 本地游玩和可信局域网联机的 Windows 启动工具。**玩家启动器**负责登录、连接诊断和启动游戏，**控制中心**负责启停本机服务、查看日志和打开管理后台。

[下载服务端完整包](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest) · [单独更新 OFCL](https://github.com/OpenFisherCommunity/OFCL/releases) · [登录器指南](docs/join-exe.md) · [Discord 与 QQ 群](https://github.com/OpenFisherCommunity/.github/blob/main/profile/README.md#交流与贡献)

## 先选入口

请自备 **RF4 4.0.25034** 客户端。服务端 Windows 完整包已经带有 OFCL 和配套的 `bin\join.json`。单独的 OFCL ZIP 只含工具，无法独立开服。

| 使用场景 | 操作 |
| --- | --- |
| 自己玩，或由我开服 | 解压 [rf4_server_simulator 完整包](https://github.com/OpenFisherCommunity/rf4_server_simulator/releases/latest)。运行 `启动服务器.cmd`，等[控制中心](http://127.0.0.1:9500/)就绪。自己也要玩时再运行 `加入服务器.cmd`，本机地址为 `127.0.0.1:443`。 |
| 加入朋友的局域网 | 只运行 `加入服务器.cmd`。选「局域网模式」，填服主提供的局域网地址、端口和玩家账号。无需在自己电脑上开服。 |
| 用 [RF4 Hub](https://github.com/OpenFisherCommunity/RF4_HUB) 管理环境 | 在 Hub 里启动环境，等它打开 OFCL。核对当前环境的客户端路径，避免再启动一套服务。 |

完整包中请优先用 `.cmd` 入口。当前源码和新版预览包的玩家程序为 `bin\RF4 开源版启动器.exe`，旧包中可能仍叫 `bin\join.exe`。请按随包的 `快速开始.txt` 操作。

## 登录与排查

1. 选择 `rf4_x64.exe`，使用**玩家账号**登录。管理后台账号只能用于后台。服主可在[管理后台](http://127.0.0.1:9500/admin/)的「玩家账号」中建号。
2. 启动器校验服务端签名配置和证书，准备 hosts、游戏会话和必要的本地代理。Windows 可能请求管理员授权。游戏期间请保持启动器打开，手动关闭会停止它管理的本地服务和代理。
3. 连不上时先运行「连接诊断」，检查地址、端口和客户端路径。需要撤销本地连接设置时，退出游戏后选「还原官方配置」。[反馈问题](https://github.com/OpenFisherCommunity/RF4_HUB/issues)时请隐去账号、令牌和个人路径，勿发送整个运行目录。

**新版连接提示**会区分网关不可达和证书校验失败。局域网模式也支持受信任的虚拟局域网地址和自定义端口。若服务器返回限时封禁信息，启动器会单独显示原因和解除时间。

**语言偏好**可在登录窗口选择简体中文、English、Français 或 Русский。使用支持账号语言偏好的新版网关时，手动选择语言并启动一次游戏，之后会按玩家恢复地区。Windows 自动识别的界面语言不会覆盖账号偏好。[语言与地区设置](docs/join-exe.md#界面语言与游戏区域)

**更换完整包**前先停服并备份。迁移存档时，在新版首次启动前复制旧版完整的 `data/`，保留新版 `server_data/`。不要手动删除 `-wal` 或 `-shm` 文件。[升级与恢复](docs/upgrade.md)

## 开发

[`cmd/join`](cmd/join/) 负责配置校验、登录、`Session.dat`、本机 443 代理和诊断。[`cmd/launcher`](cmd/launcher/) 先运行 `seed.exe`，再监管 `gameserver.exe`、`gateway.exe` 和 `admin.exe`。签名配置契约见 [`internal/joinconfig`](internal/joinconfig/)。游戏逻辑、账号、数据库和管理后台由 [rf4_server_simulator](https://github.com/OpenFisherCommunity/rf4_server_simulator) 维护。

请使用 Go 1.27.3+，在仓库根目录执行以下命令。

```powershell
go test ./...
go vet ./...
go build ./...
.\build.ps1
```

`.\tools\package-launcher.ps1 -Zip` 只打包客户端工具。修改控制中心界面时还需按[贡献指南](CONTRIBUTING.md)运行 Playwright 测试。

```powershell
$env:NODE_PATH = "<node_modules>"
$env:RF4_TEST_BROWSER = "<Chrome or Edge executable>"
node --test --test-concurrency=1 cmd\launcher\*_test.cjs
```

[架构](docs/architecture.md) · [打包](docs/packaging.md) · [文档目录](docs/README.md) · [MIT 许可证](LICENSE)
