# 贡献指南

## 项目边界

OFCL 只维护启动器和联机客户端。服务端代码、数据库、协议和玩法请提交到
`OpenFisherCommunity/rf4_server_simulator`。

提交前确认：

- 没有把服务端 Go 包重新复制进本仓库；
- launcher 仍通过外部进程边界调用 rf4ss；
- join 没有绕过签名配置、证书校验或账号身份约束；
- 客户端文件、日志、token、证书私钥和个人路径没有进入提交。

## 提交与测试

- 一个 commit 只做一件事。
- Go 代码提交前执行 `gofmt`。
- PR 描述写清问题、实现、测试命令、结果和未验证项。
- 至少运行：

```powershell
go test ./...
go vet ./...
go build ./...
```

修改控制中心页面时，还要运行 `cmd/launcher` 下的 Playwright 测试。

重放其他作者的提交时必须保留原作者姓名与邮箱。
