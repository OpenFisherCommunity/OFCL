# 架构

```text
OFCL repo
  cmd/launcher ──监督──> rf4ss release: seed/gameserver/gateway/admin
      │
      └── /admin/ reverse proxy ──> admin.exe

  cmd/join ──HTTPS──> rf4ss gateway
      ├─ 验证 /.well-known/rf4-join.json
      ├─ 登录并取得 token / logintoken / HTTPS 证书
      ├─ 写入 Session.dat
      └─ 必要时启动本机 443 反代
```

launcher 不链接服务端包，不读 SQLite。它只依赖稳定的发布契约：

- 同目录存在 `seed.exe`、`gameserver.exe`、`gateway.exe`、`admin.exe`；
- 四个程序都接受 `-config <path>`；
- 观测端口提供 `/healthz` 与 `/metrics`；
- `admin.http_addr` 提供管理后台；
- `seed.exe` 幂等完成迁移、静态数据导入和默认档案初始化。

join 与服务端共同依赖签名配置格式，客户端实现保留在 `internal/joinconfig`。
