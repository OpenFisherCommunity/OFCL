# 打包与分发规范（AI 与人工都必须遵守）

> 这份文档给**打包 OFCL 客户端工具的人或 AI** 看。
> 服务端的部署规范在 rf4ss 仓库 `docs/packaging-and-deploy.md`。

---

## 一、OFCL 产出什么

```text
OFCL-<version>-windows-amd64.zip
└── bin/
    ├── launcher.exe          ← 服务端进程监督器（给服务端用）
    ├── RF4 开源版启动器.exe              ← 一键加入：登录并启动游戏（给玩家用）
    └── join-config-key.exe   ← 从私钥导出配置公钥（给服主核对用）
```

**OFCL 不产出完整服务端包。** 用户应该下载 rf4ss 的完整 Windows 包——
那一份才是内置了这些工具、且带好 `bin/join.json` 的成品。

打包命令：

```powershell
.\tools\package-launcher.ps1 -Zip
# 产物：dist\OFCL-Launcher-Latest.zip
```

包的「快速开始.txt」正文只有一份来源：`tools/quickstart.txt`。
本地脚本 `tools/package-launcher.ps1` 与官方
`.github/scripts/build-release.sh`、`build-preview.sh` 都渲染它，
只替换 `{{VERSION}}` / `{{COMMIT}}` 两个占位符。

> **不要在任何一个打包脚本里内联快速开始正文。** 三处各写一份必然漂移：
> 出现过本地脚本改了红线、官方 Release/Preview 仍是旧说法的情况。
> 改文案只改 `tools/quickstart.txt`。

快速开始里的几条硬约束由测试守着（`internal/packaging/quickstart_test.go`，
CI 的 `go test ./internal/...` 会跑）：

- 不能教用户手工删 `-wal`/`-shm`——只能说明「启动器备份后自动修复/回滚」；
- 正文引用的每个 `docs\<name>.md` 必须真实存在，且真被三套流程复制进产物；
- 三套打包流程都必须引用 `tools/quickstart.txt`，不许再内联正文；
- `.gitignore` 必须放行 `tools/*.txt`，否则模板根本进不了仓库。

另外 `tools/package-launcher.ps1` **必须保持纯 ASCII**（当前无 BOM）：Windows
PowerShell 5.1 会把无 BOM 的 UTF-8 当 ANSI 解码，脚本里一旦有中文字面量，
换台机器就是乱码甚至语法错误。中文正文放 `tools/quickstart.txt`，脚本按显式
UTF-8 读；产物文件名用码位拼装。

---

## 二、RF4 开源版启动器.exe 的运行时文件落点（关键）

`RF4 开源版启动器.exe` 有两类缓存，落点**故意分开**：

| 类别 | 文件 | 落点 | 能否随包分发 |
| --- | --- | --- | --- |
| **登录凭据** | `login.bin` | `%LOCALAPPDATA%\rf4-join\` | **绝对不行** |
| 登录凭据 | `login-cert-*.crt` | `%LOCALAPPDATA%\rf4-join\` | **绝对不行** |
| 登录凭据 | `join-active-*.crt` | `%LOCALAPPDATA%\rf4-join\` | **绝对不行** |
| 服务端配置 | `join.json` | `bin\join.json`（发布包生成） | 必须分发 |
| 通用状态 | `ui_prefs.json`（主题/语言） | 可在 `bin\.rf4-join\` | 建议剔除但无害 |
| 游戏会话 | `Session.dat` | `%APPDATA%\...\RF4\` | 与包无关 |

### 为什么凭据不能进 exe 目录

`exeDir/.rf4-join/login.bin` 会被「打包整个文件夹」一起带走。收到包的人运行后
`RF4 开源版启动器.exe` 读到这份缓存，就会登进打包者的账号——这就是
「本地跑完打个联机包，别人登录乱登」的真实成因。

代码层面已强制：

```go
// runtimeCacheCandidates：通用缓存，允许 exe 目录
// uc/rf4-join  uc/rf4-join-user  temp/rf4-join  exe/.rf4-join

// secretCacheCandidates：登录凭据，永不含 exe 目录
// uc/rf4-join  uc/rf4-join-user  temp/rf4-join
```

```go
loginCachePath() == filepath.Join(resolveSecretCacheDir(), "login.bin")
```

**禁止**把 `login.bin`、证书缓存的落点改回 `runtimeCacheDir()` ——
那会重新引入分发泄漏。

---

## 三、红线

### 红线 1：禁止把登录凭据写进 exe 目录

**后果**：分发包带出他人登录态，收包人登进打包者账号。

强制点：`resolveSecretCacheDir()` 不含 exe 候选。新增任何凭据类文件都必须走它。

### 红线 2：禁止把 `join.json` 当成「用户状态」删掉

**后果**：客户端无法校验服务端配置签名，所有登录失败。

`join.json` 由 rf4ss 的 `tools/stage_ofcl_package.py` 生成，是**服务端配置**
（`config_url` + `config_key` 公钥 + 证书名），属于必须分发的合法内容。
`purgeExeLocalSecrets` 的清理清单里**刻意不含**它。

### 红线 3：禁止在 OFCL 里复制服务端实现

**后果**：两个仓库的版本与信任模型分裂，无法定位问题。

launcher 只通过 `seed.exe`/`gameserver.exe`/`gateway.exe`/`admin.exe` 的
二进制边界工作，**不 import rf4ss 的 `internal` 包**，不读 SQLite 业务表。
唯一例外是 `internal/dataguard`：它只做**文件级**备份/清理，不解析数据库。

### 红线 4：禁止绕过配置签名校验或证书校验

**后果**：任何人都能冒充服务端下发配置，客户端会把恶意证书装进系统信任区。

`internal/joinconfig` 的 `Open()`（Ed25519 验签）与证书 SHA256 比对不得跳过，
即便「只是本地测试」。

### 红线 5：禁止分发跑过的目录

即使有上面所有防护，也不要分发自己运行过的 OFCL 目录。
正确做法：分发 `package-launcher.ps1` 或 GitHub Release 的产物。

---

## 四、给 AI 的硬性约束

### 必须做

1. 用 `tools/package-launcher.ps1` 打包，不要手工 `Compress-Archive` 整个工作目录。
2. 打包后核对：`bin/` 下只有三个 exe，没有 `.rf4-join/`、没有 `join.json`。
   （`join.json` 由 rf4ss 打包阶段生成，OFCL 包里不该出现。）
3. 改动 `cmd/join` 或 `cmd/launcher` 后跑：`go test ./... && go vet ./... && go build ./...`。
4. 改 UI 还要跑 `node --test cmd/launcher/*_test.cjs`。
5. 报告里写明：版本、commit、产物路径。

### 禁止做

1. **禁止**把 `%LOCALAPPDATA%\rf4-join\` 或 `bin\.rf4-join\` 的内容打进包。
2. **禁止**把 `login.bin` 改回写 exe 目录。
3. **禁止**删除或修改 `bin/join.json` 的生成逻辑（那是 rf4ss 的职责）。
4. **禁止**为「先跑通」关闭 Ed25519 验签或证书校验。
5. **禁止**把服务端代码复制进本仓库来「顺便修一下」。
6. **禁止**在 OFCL 里新增数据库/迁移/玩法逻辑（属于 rf4ss）。
7. **禁止**手工编辑发布产物里的 exe（无签名，改了无法追溯）。

---

## 五、两个仓库的职责边界

| 事项 | OFCL | rf4ss |
| --- | --- | --- |
| `launcher.exe` / `RF4 开源版启动器.exe` / `join-config-key.exe` | ✅ 构建 | 只嵌入 |
| 服务端五个程序 | ❌ | ✅ 构建 |
| `bin/join.json` 生成 | ❌ | ✅ |
| 数据迁移执行（seed） | 只做备份/回滚 | ✅ 实现迁移 |
| 快速开始.txt | **生成**（正文在 `tools/quickstart.txt`） | 嵌入后再拼自己的说明 |
| 完整 Windows 包 | ❌ | ✅ |

**需要服务端能力时**：先改 rf4ss，再让 OFCL 消费其发布产物。
不要在两个仓库各写一份。

---

## 六、自检清单（出包前逐条过）

```text
[ ] 包内 bin/ 只有 launcher.exe、RF4 开源版启动器.exe、join-config-key.exe
[ ] 包内没有 .rf4-join/ 目录
[ ] 包内没有 login.bin、login-cert-*.crt
[ ] go test ./... 通过
[ ] go vet ./... 通过
[ ] gofmt -l cmd internal tools 为空
[ ] 改 UI 时 Playwright 用例通过
[ ] ofcl-package.json 的 git_commit 与实际提交一致
```

> 改红线或流程要走 spec 并需维护者评审，AI 不得自行放宽。
