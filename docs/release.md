# OFCL 打包与发布契约

OFCL 只产出客户端工具包，不包含游戏服务端、数据库或玩法资源。

## 标准产物

每个 Release/Preview 只上传一个 Windows x64 zip，文件名格式为：

```text
OFCL-<version>-windows-amd64.zip
```

包内包含：

- `bin/launcher.exe`：rf4ss 服务端进程监督器；
- `bin/RF4 开源版启动器.exe`：客户端登录/联机启动器；
- `bin/join-config-key.exe`：从持久化的 Ed25519 私钥输出 `join.json` 所需公钥，供本地打包核对；
- `ofcl-package.json`：版本、提交和入口清单；
- README、许可证、客户端说明和快速开始。

Release 使用 `v*` 标签；Preview 使用 `preview-<UTC 时间>-<短提交>` 标签。Preview 工作流只保留最新一条预览发布，旧 Preview 会在新预览上传后清理。

## 使用方向

只允许 rf4ss 消费 OFCL 包，不允许 OFCL 反向拼装服务端包：

```text
OFCL Release/Preview
        │
        └── rf4ss build-release.sh / build-preview.sh
                └── 完整 rf4ss Windows zip
```

rf4ss 工作流通过 `OFCL_RELEASE_TOKEN` 读取私有 OFCL 仓库的最新对应通道产物。正式版优先取 OFCL 最新 stable；预览版取 OFCL 最新 Preview。

## 本地打包

只构建和维护一套最新客户端工具：

```powershell
.\tools\package-launcher.ps1 -Zip
```

产物默认在 `dist\OFCL-Launcher-Latest.zip`。该脚本不会下载或复制任何 rf4ss 文件。
