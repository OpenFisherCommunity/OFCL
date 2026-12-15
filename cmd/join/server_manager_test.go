//go:build windows

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// writeFakeServer 在目录里生成服务端组件的占位文件（不是可执行程序，
// 只用于验证「是否齐全」这一层探测逻辑）。
func writeFakeServer(t *testing.T, dir string, include []string) {
	t.Helper()
	for _, name := range include {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("stub"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func writeFakeStaticDB(t *testing.T, baseDir string) string {
	t.Helper()
	staticPath := filepath.Join(baseDir, "server_data", "static.sqlite3")
	if err := os.MkdirAll(filepath.Dir(staticPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(staticPath, []byte("sqlite-stub"), 0o644); err != nil {
		t.Fatal(err)
	}
	return staticPath
}

// TestServerManagerUnavailableWithoutBinaries 钉住「不是完整服务端包」时的判定。
// 用户把 join.exe 单独拿出来连别人的服务器时，不能因此报致命错误。
func TestServerManagerUnavailableWithoutBinaries(t *testing.T) {
	dir := t.TempDir()
	m := newServerManager(dir, filepath.Join(dir, "config.yaml"))
	ok, reason := m.Available()
	if ok {
		t.Fatal("目录里没有任何服务端组件时不应报告可用")
	}
	if !strings.Contains(reason, "gameserver.exe") {
		t.Fatalf("原因应指出缺少哪些可执行文件，实际=%q", reason)
	}
	if !strings.Contains(reason, "RF4 开源版启动器.exe") || strings.Contains(reason, "join.exe") {
		t.Fatalf("原因应使用新的启动器文件名，实际=%q", reason)
	}
	// 不可用时 EnsureStarted 必须直接失败且不 panic。
	started, msg := m.EnsureStarted(0)
	if started {
		t.Fatal("不可用时不应启动成功")
	}
	if msg == "" {
		t.Fatal("不可用时应给出原因")
	}
}

func TestServerManagerCloseRejectsLateStart(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeServer(t, binDir, []string{"seed.exe", "gameserver.exe", "gateway.exe", "admin.exe"})
	writeFakeStaticDB(t, root)
	cfgPath := filepath.Join(root, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("env: dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := newServerManager(binDir, cfgPath)
	m.Close()
	started, msg := m.EnsureStarted(0)
	if started {
		t.Fatal("关闭后的管理器不应再启动服务端")
	}
	if !strings.Contains(msg, "关闭") {
		t.Fatalf("迟到启动应报告管理器已关闭，实际=%q", msg)
	}
}

// TestServerManagerReportsMissingSeed 钉住「缺 seed.exe 也算不完整」。
// 只放三个常驻进程、漏掉 seed 时，数据库不会初始化，登录必然失败，
// 这种半成品必须在探测阶段就识别出来。
func TestServerManagerReportsMissingSeed(t *testing.T) {
	dir := t.TempDir()
	writeFakeServer(t, dir, []string{"gameserver.exe", "gateway.exe", "admin.exe"})
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("env: dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newServerManager(dir, filepath.Join(dir, "config.yaml"))
	ok, reason := m.Available()
	if ok {
		t.Fatal("缺 seed.exe 时不应报告可用")
	}
	if !strings.Contains(reason, "seed.exe") {
		t.Fatalf("原因应指出缺少 seed.exe，实际=%q", reason)
	}
}

// TestServerManagerRequiresConfig 钉住「没有 config.yaml 就不能启动」。
// 服务端四个进程都靠 -config 定位数据库与端口，缺配置时启动必然失败。
func TestServerManagerRequiresConfig(t *testing.T) {
	dir := t.TempDir()
	writeFakeServer(t, dir, []string{"gameserver.exe", "gateway.exe", "admin.exe", "seed.exe"})
	m := newServerManager(dir, "")
	ok, reason := m.Available()
	if ok {
		t.Fatal("缺 config.yaml 时不应报告可用")
	}
	if !strings.Contains(reason, "config.yaml") {
		t.Fatalf("原因应指出缺少 config.yaml，实际=%q", reason)
	}
}

// TestServerManagerAvailableWithCompletePackage 钉住「齐全即可用」。
func TestServerManagerAvailableWithCompletePackage(t *testing.T) {
	dir := t.TempDir()
	writeFakeServer(t, dir, []string{"gameserver.exe", "gateway.exe", "admin.exe", "seed.exe"})
	writeFakeStaticDB(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte("env: dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newServerManager(dir, filepath.Join(dir, "config.yaml"))
	ok, reason := m.Available()
	if !ok {
		t.Fatalf("完整包应报告可用，实际原因=%q", reason)
	}
	// 尚未启动时三个组件都应显示 stopped，而不是空列表。
	statuses := m.Status()
	if len(statuses) != len(serverComponents) {
		t.Fatalf("组件数量=%d，期望 %d", len(statuses), len(serverComponents))
	}
	for _, s := range statuses {
		if s.State != "stopped" {
			t.Fatalf("未启动时 %s 状态=%q，期望 stopped", s.Name, s.State)
		}
	}
}

// TestServerComponentsOrder 钉住启动顺序：gameserver 必须先于 gateway，
// 因为 gateway 要通过隧道连 gameserver；顺序反了会出现持续的连接失败。
func TestServerComponentsOrder(t *testing.T) {
	want := []string{"gameserver", "gateway", "admin"}
	if len(serverComponents) != len(want) {
		t.Fatalf("组件数量=%d，期望 %d", len(serverComponents), len(want))
	}
	for i, name := range want {
		if serverComponents[i].Name != name {
			t.Fatalf("第 %d 个组件是 %q，期望 %q（依赖顺序不能变）", i, serverComponents[i].Name, name)
		}
	}
}

// TestTailLines 钉住错误摘要只取末尾几行非空内容。
func TestTailLines(t *testing.T) {
	text := "line1\r\n\r\nline2\nline3\n\n"
	if got := tailLines(text, 2); got != "line2 / line3" {
		t.Fatalf("tailLines=%q，期望 %q", got, "line2 / line3")
	}
	if got := tailLines("", 3); got != "" {
		t.Fatalf("空输入应返回空串，实际=%q", got)
	}
}

func TestResolveServerBinDirFindsBinSubdir(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeServer(t, binDir, []string{"gameserver.exe", "gateway.exe", "admin.exe", "seed.exe", "launcher.exe"})
	if got := resolveServerBinDir(root); got != binDir {
		t.Fatalf("resolveServerBinDir(%q) = %q, want %q", root, got, binDir)
	}
}

func TestAllComponentStatusIncludesFiveExesAndConfigSummary(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeServer(t, binDir, []string{"seed.exe", "gameserver.exe", "gateway.exe", "admin.exe", "launcher.exe"})
	writeFakeStaticDB(t, root)
	cfgPath := filepath.Join(root, "config.yaml")
	yamlBody := `
gateway:
  login_addr: ":443"
  realtime_addr: ":9341"
  login_account: "player"
  login_password: "custom-secret-password"
  player_register_enabled: false
admin:
  http_addr: "127.0.0.1:8080"
  username: "admin"
`
	if err := os.WriteFile(cfgPath, []byte(yamlBody), 0o644); err != nil {
		t.Fatal(err)
	}

	m := newServerManager(binDir, cfgPath)
	ok, reason := m.Available()
	if !ok {
		t.Fatalf("Available() = false, reason=%q", reason)
	}
	all := m.AllComponentStatus()
	wantNames := []string{"seed", "gameserver", "gateway", "admin", "launcher"}
	if len(all) != len(wantNames) {
		t.Fatalf("AllComponentStatus len=%d, want %d", len(all), len(wantNames))
	}
	for i, w := range wantNames {
		if all[i].Name != w || !all[i].Exists {
			t.Fatalf("item %d = %+v, want Name=%q Exists=true", i, all[i], w)
		}
	}

	sum := m.ConfigSummary()
	if !sum.Loaded || sum.LoginAccount != "player" || !sum.HasLoginPassword || sum.HasDefaultLoginPass {
		t.Fatalf("ConfigSummary unexpected: %+v", sum)
	}
	if sum.AdminUsername != "admin" || sum.AdminURL != "http://127.0.0.1:8080" {
		t.Fatalf("ConfigSummary admin unexpected: %+v", sum)
	}
}

func TestServerManagerReportsMissingStaticDB(t *testing.T) {
	dir := t.TempDir()
	writeFakeServer(t, dir, []string{"gameserver.exe", "gateway.exe", "admin.exe", "seed.exe"})
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("sqlite:\n  static_path: server_data/static.sqlite3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newServerManager(dir, cfgPath)
	ok, reason := m.Available()
	if ok {
		t.Fatal("缺少 static.sqlite3 时不应报告可用")
	}
	if !strings.Contains(reason, "static.sqlite3") {
		t.Fatalf("原因应指出缺少 static.sqlite3，实际=%q", reason)
	}
	runOK, runMsg := m.RunSeed()
	if runOK || !strings.Contains(runMsg, "static.sqlite3") {
		t.Fatalf("缺少 static.sqlite3 时 RunSeed 应直接给出明确错误: ok=%v msg=%q", runOK, runMsg)
	}
}

func TestServerManagerFindsDistServerBundleAndOverridesStaticDB(t *testing.T) {
	root := t.TempDir()
	// 根 bin/ 仅有可执行文件但缺少 static.sqlite3（OFCL + 手工放置 bin 场景）
	partialBin := filepath.Join(root, "bin")
	if err := os.MkdirAll(partialBin, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeServer(t, partialBin, []string{"seed.exe", "gameserver.exe", "gateway.exe", "admin.exe", "launcher.exe"})

	// dist/server-20261206 与 dist/server-20261207 都包含完整服务端包 + static.sqlite3，应优先选最新
	oldDist := filepath.Join(root, "dist", "server-20261206000000")
	newDist := filepath.Join(root, "dist", "server-20261207211504")
	for _, d := range []string{oldDist, newDist} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFakeServer(t, d, []string{"seed.exe", "gameserver.exe", "gateway.exe", "admin.exe"})
		writeFakeStaticDB(t, d)
	}

	gotBin := resolveServerBinDir(root)
	if gotBin != newDist {
		t.Fatalf("resolveServerBinDir(%q) = %q, want %q", root, gotBin, newDist)
	}

	cfgPath := filepath.Join(root, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("sqlite:\n  path: data/rf4server.db\n  static_path: server_data/static.sqlite3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newServerManager(gotBin, cfgPath)
	ok, reason := m.Available()
	if !ok {
		t.Fatalf("应识别 dist 完整包并就绪，实际 reason=%q", reason)
	}
	if !m.staticDBOverride || m.staticDBPath != filepath.Join(newDist, "server_data", "static.sqlite3") {
		t.Fatalf("静态库覆盖路径不符: override=%v path=%q", m.staticDBOverride, m.staticDBPath)
	}
	m.mu.Lock()
	seedArgs := m.seedArgsLocked()
	m.mu.Unlock()
	joined := strings.Join(seedArgs, " ")
	if !strings.Contains(joined, "-static-db") || !strings.Contains(joined, m.staticDBPath) {
		t.Fatalf("seedArgsLocked 应透传 -static-db 参数，实际=%v", seedArgs)
	}
}

func TestBuildLauncherArgsAttachedAndStandalone(t *testing.T) {
	attached := strings.Join(buildLauncherArgs(`E:\srv\config.yaml`, `E:\srv\dist\server-1`, true, true), " ")
	for _, want := range []string{"-config", "-bin-dir", "-no-autostart", "-no-browser"} {
		if !strings.Contains(attached, want) {
			t.Fatalf("attached launcher args 缺少 %q: %q", want, attached)
		}
	}
	standalone := strings.Join(buildLauncherArgs(`E:\srv\config.yaml`, `E:\srv\bin`, false, false), " ")
	if strings.Contains(standalone, "-no-autostart") || strings.Contains(standalone, "-no-browser") {
		t.Fatalf("standalone launcher args 不应带 -no-autostart/-no-browser: %q", standalone)
	}
}

// --- 评审第五轮 P1 回归：join.exe runSeedProtected（dataguard 接入）---

// TestRunSeedProtectedBackupFailureAbortsSeed 备份失败时 run func 绝不能被调。
// runSeedProtected 必须在 Prepare() 失败后直接返回错误，**不能**继续调 seed.exe——
// 没有回滚依据就改写主库，等于"迁移失败可回滚"的承诺作废。
//
// 事故口径：旧 EnsureStarted/RunSeed 完全没接 dataguard，直接 sup.RunOnce(seedExeName)。
// 接入 runSeedProtected 后，这条测试钉住了"备份失败 = 中止迁移"的保护承诺。
func TestRunSeedProtectedBackupFailureAbortsSeed(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("old-schema"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 普通文件占住备份根目录 → Prepare() 必然失败。
	if err := os.WriteFile(filepath.Join(dataDir, "backups"), []byte("not-a-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	called := 0
	out, err := runSeedProtected(filepath.Join(dataDir, "rf4server.db"), func() string { return "" }, func() ([]byte, error) {
		called++
		return []byte("seed ok"), nil
	})

	if err == nil {
		t.Fatal("备份失败时 runSeedProtected 必须返回错误")
	}
	if called != 0 {
		t.Fatalf("备份失败后 seed.exe 绝不能被调用，实得 called=%d", called)
	}
	if out != nil {
		t.Fatal("备份失败时不应有 seed.exe 输出")
	}
	// 主库字节必须原样保留。
	if body, _ := os.ReadFile(filepath.Join(dataDir, "rf4server.db")); string(body) != "old-schema" {
		t.Fatalf("主库被改写了: %q", body)
	}
}

// TestRunSeedProtectedCorruptionRetriesOnce seed.exe 报库损坏时：
// RepairSidecars 清理 -wal/-shm → run 被调第二次 → 最终失败时 Restore 回滚。
//
// 这条测 runSeedProtected 的核心链路：IsCorruptionError → RepairSidecars → 重试 → 回滚。
// 正常错误（非损坏）不走重试，直接回滚。
func TestRunSeedProtectedCorruptionRetriesOnce(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 主库 + 污染的旁路文件（旧版 .db + 新版 -wal，典型 Windows 合并复制场景）。
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("old-schema"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db-wal"), []byte("polluted"), 0o644); err != nil {
		t.Fatal(err)
	}

	called := 0
	// 第一次返回库损坏错误，第二次返回 nil（模拟 RepairSidecars 后 seed 成功）。
	out, err := runSeedProtected(filepath.Join(dataDir, "rf4server.db"), func() string { return "" }, func() ([]byte, error) {
		called++
		if called == 1 {
			db := filepath.Join(dataDir, "rf4server.db")
			if err := os.WriteFile(db, []byte("mixed"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(db + "-wal"); err != nil {
				t.Fatal(err)
			}
			return []byte("初始化失败: malformed database schema (bclp_5089)"),
				errors.New("malformed database schema")
		}
		db := filepath.Join(dataDir, "rf4server.db")
		if b, err := os.ReadFile(db); err != nil || string(b) != "old-schema" {
			t.Fatalf("重试必须从原始主库开始: %q %v", b, err)
		}
		if _, err := os.Stat(db + "-wal"); !os.IsNotExist(err) {
			t.Fatal("重试不能重放新版 WAL")
		}
		return []byte("seed ok"), nil
	})

	if err != nil {
		t.Fatalf("清理旁路文件后 seed 应成功，实得 %v", err)
	}
	if called != 2 {
		t.Fatalf("损坏错误应重试一次，实得 called=%d", called)
	}
	if string(out) != "seed ok" {
		t.Fatalf("seed 输出不符: %s", out)
	}
}

func TestSeedFailurePreservesSave(t *testing.T) {
	for _, tc := range []struct {
		message, busy, wantDB string
		calls                 int
	}{
		{"database disk image is malformed", "", "old", 2},
		{"malformed JSON", "", "old", 1},
		{"database disk image is malformed", "服务端已启动", "live", 1},
	} {
		t.Run(tc.message+tc.busy, func(t *testing.T) {
			db := filepath.Join(t.TempDir(), "custom.db")
			write := func(path, text string) {
				if err := os.WriteFile(path, []byte(text), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(db, "old")
			write(db+"-wal", "progress")
			calls := 0
			_, err := runSeedProtected(db, func() string { return tc.busy }, func() ([]byte, error) {
				calls++
				write(db, "live")
				return []byte(tc.message), errors.New("failed")
			})
			if err == nil || calls != tc.calls {
				t.Fatalf("calls=%d err=%v", calls, err)
			}
			for path, want := range map[string]string{db: tc.wantDB, db + "-wal": "progress"} {
				if b, err := os.ReadFile(path); err != nil || string(b) != want {
					t.Fatalf("%s=%q %v", path, b, err)
				}
			}
		})
	}
}

// --- 评审第六轮 P1-2 回归：join.exe seed/组件启动迁移门禁 ---

// TestEnsureStartedBlockedWhenSeedRunning seedState=running 时 EnsureStarted 必须被挡。
// 评审指出原代码只查 m.starting 不查 seedState，而 RunSeed 只设 seedState 不设 starting，
// 导致 RunSeed 运行中 EnsureStarted 还能并发进来。
func TestEnsureStartedBlockedWhenSeedRunning(t *testing.T) {
	dir := t.TempDir()
	writeFakeServer(t, dir, []string{"gameserver.exe", "gateway.exe", "admin.exe", "seed.exe"})
	writeFakeStaticDB(t, dir)
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("sqlite:\n  path: data/rf4server.db\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newServerManager(dir, cfgPath)

	// 直接把 seedState 设成 running（模拟 RunSeed 正在跑的窗口）。
	m.mu.Lock()
	m.seedState = "running"
	m.starting = false // 关键：starting=false 但 seedState=running
	m.mu.Unlock()

	// EnsureStarted 只查 starting 的旧逻辑会放进来，现在加了 seedState 检查必须挡住。
	started, msg := m.EnsureStarted(0)
	if started {
		t.Fatal("seedState=running 时 EnsureStarted 不应成功启动")
	}
	if !strings.Contains(msg, "启动中") {
		t.Fatalf("错误应说明启动中，实得 %q", msg)
	}

	// 反过来：starting=true + seedState!=running（EnsureStarted 正在跑 seed），
	// RunSeed 也必须被挡。
	m.mu.Lock()
	m.starting = true
	m.seedState = "idle"
	m.mu.Unlock()
	ok, msg := m.RunSeed()
	if ok {
		t.Fatal("starting=true 时 RunSeed 不应成功")
	}
	if !strings.Contains(msg, "正在运行") {
		t.Fatalf("错误应说明 seed 正在运行，实得 %q", msg)
	}
}

// TestSeedFailedBlocksComponentStart seedState=failed 时 startManagedDaemon 和
// RestartComponent 必须拒绝启动常驻组件——服务端不能带着旧 schema 运行。
func TestSeedFailedBlocksComponentStart(t *testing.T) {
	dir := t.TempDir()
	writeFakeServer(t, dir, []string{"gameserver.exe", "gateway.exe", "admin.exe", "seed.exe"})
	writeFakeStaticDB(t, dir)
	cfgPath := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("sqlite:\n  path: data/rf4server.db\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := newServerManager(dir, cfgPath)

	m.mu.Lock()
	m.seedState = "failed"
	m.seedNote = "备份目录不可写"
	m.mu.Unlock()

	// StartComponent 走 startManagedDaemon，必须被挡。
	ok, msg := m.StartComponent("gameserver")
	if ok {
		t.Fatal("seed 失败后 StartComponent 不应成功")
	}
	if !strings.Contains(msg, "初始化失败") {
		t.Fatalf("错误应说明 seed 失败，实得 %q", msg)
	}

	// RestartComponent 两条路径（managed 与否）都必须被挡。
	ok, msg = m.RestartComponent("gateway")
	if ok {
		t.Fatal("seed 失败后 RestartComponent 不应成功")
	}
	if !strings.Contains(msg, "初始化失败") {
		t.Fatalf("错误应说明 seed 失败，实得 %q", msg)
	}

	// seedState=running 同理必须被挡。
	m.mu.Lock()
	m.seedState = "running"
	m.mu.Unlock()
	ok, msg = m.StartComponent("admin")
	if ok {
		t.Fatal("seed 运行中 StartComponent 不应成功")
	}
	if !strings.Contains(msg, "正在进行中") {
		t.Fatalf("错误应说明正在进行中，实得 %q", msg)
	}

	// 变异验证：去掉 startManagedDaemon 的 seedState 检查，StartComponent 会返回
	// "找不到 admin.exe"（因为 supervisor 目录里没有真 exe）——不是 seed 相关错误。
}

// TestHasLiveComponentsLockedKeepsStateLock 证明活库检查在刷新外部进程时
// 仍持有 m.mu。旧实现会临时 Unlock，两个 RunSeed/EnsureStarted 可在该窗口
// 同时通过 starting/seedState 检查并各自跑一次 seed。
func TestHasLiveComponentsLockedKeepsStateLock(t *testing.T) {
	m := &serverManager{extPIDs: map[string]int{}}

	m.mu.Lock()
	m.extMu.Lock() // 卡住 RefreshExternalProcesses 的 extMu.Lock。

	result := make(chan bool, 1)
	go func() {
		result <- m.hasLiveComponentsLocked()
	}()
	time.Sleep(50 * time.Millisecond)

	acquired := make(chan struct{})
	release := make(chan struct{})
	go func() {
		m.mu.Lock()
		close(acquired)
		<-release
		m.mu.Unlock()
	}()

	select {
	case <-acquired:
		t.Fatal("hasLiveComponentsLocked 在刷新外部进程时释放了 m.mu")
	case <-time.After(100 * time.Millisecond):
	}

	m.extMu.Unlock()
	<-result
	m.mu.Unlock()
	<-acquired
	close(release)
}
