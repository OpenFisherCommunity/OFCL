# 术语

- **OFCL**：本仓库，负责客户端启动器、联机连接和控制中心。
- **rf4ss**：`rf4_server_simulator`，负责服务端进程、协议、数据库、玩法和管理后台。
- **join**：面向玩家的开源版登录/联机启动器，入口为 `cmd/join`。
- **launcher**：面向本地服务端用户的托盘控制中心，入口为 `cmd/launcher`。
- **服务端发布契约**：launcher 依赖同目录下 `seed.exe`、`gameserver.exe`、
  `gateway.exe`、`admin.exe` 与 `config.yaml`。
- **运行配置信封**：由 rf4ss 网关签名、客户端用内置公钥验证的 `/.well-known/rf4-join.json`。
