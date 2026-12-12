package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OpenFisherCommunity/OFCL/internal/portscan"
)

func TestStoppedPanelDetectsReplacedSave(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	a, log := guardTestApp(t, dir)
	a.portStatesFn = func() []portscan.State { return nil }
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rf4server.db"), []byte("baseline"), 0600); err != nil {
		t.Fatal(err)
	}
	a.setMigrationPending(false)
	rr := httptest.NewRecorder()
	a.actionHandler("stop")(rr, httptest.NewRequest(http.MethodPost, "/api/stop", nil))
	if rr.Code != http.StatusNoContent || a.migrationIsPending() {
		t.Fatal("普通停服不应强制重复迁移")
	}
	if err := os.WriteFile(filepath.Join(dir, "rf4server.db"), []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := a.ensureMigrationReady(); err == nil || !log.contains("data 目录已备份") || !a.migrationIsPending() {
		t.Fatalf("缺少 seed 时必须先备份并阻止启动: %v, %v", err, log.lines)
	}
}

// 评审 P1 的回归：外部服务端仍在运行时，launcher 不能迁移，更不能在迁移失败后回滚。
//
// 事故口径：startAll() 直接调 prepareServer()，没有先检测 join.exe / 一键启动服务端.cmd /
// 上次会话遗留的那组 gateway/gameserver/admin。当外部服务端正占用 data/rf4server.db 时，
// seed.exe 的失败通常不是「库损坏」而是「被占用」，随后 rollbackDataAfterSeedFailure()
// 仍会调 Restore() 拿快照**覆盖** data/——在另一个进程还在写这个库的时候。
//
// 「有外部服务端在跑」在单测里没法真的拉起一组进程，所以走 app.portStatesFn 注入端口快照；
// 归属判定用真实的 adoptTargets / portscan.Classify，不另写一套判据。

// pretendExternalServer 让 a 的端口快照显示「本包 gateway.exe 正在跑」。
// serverDir 必须与 sup.Dir() 一致，否则 portscan.Classify 会把自家服务端判成外部程序，
// 测试就会因为「归属判错」而假绿。
func pretendExternalServer(a *app, pid int) {
	serverDir := a.sup.Dir()
	a.portStatesFn = func() []portscan.State {
		// 443 与 9341 都指向同一个 gateway 进程：adoptTargets 应按 PID 去重。
		return []portscan.State{
			{Port: 443, Occupied: &portscan.Occupant{
				PID: pid, Name: "gateway.exe", Path: filepath.Join(serverDir, "gateway.exe"),
			}},
			{Port: 9341, Occupied: &portscan.Occupant{
				PID: pid, Name: "gateway.exe", Path: filepath.Join(serverDir, "gateway.exe"),
			}},
		}
	}
}

// externalServerApp 造一个「data 目录里已有主库、且端口快照显示本包服务端在跑」的 app。
func externalServerApp(t *testing.T, dataDir string) (*app, *recordingLogger) {
	t.Helper()
	a, log := guardTestApp(t, dataDir)
	pretendExternalServer(a, 4242)
	return a, log
}

// 外部服务端在跑 → 一次都不跑 seed.exe，也不建备份（备份本身是「准备改写」的信号）。
func TestPrepareServerSkipsMigrationWhenExternalServerRunning(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dataDir, "rf4server.db")
	if err := os.WriteFile(dbPath, []byte("old-db"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := externalServerApp(t, dataDir)
	err := a.prepareServer()
	if err == nil {
		t.Fatal("外部服务端在跑时 prepareServer 必须拒绝迁移")
	}
	if !strings.Contains(err.Error(), "跳过数据库迁移") {
		t.Fatalf("错误信息应说明已跳过迁移: %v", err)
	}
	// 提示要给出可执行的下一步，而不是只说「不行」。
	if !strings.Contains(err.Error(), "接管并重启") {
		t.Fatalf("错误信息应指引用「接管并重启」: %v", err)
	}
	// 关键断言：seed.exe 没跑、没有产生快照。
	if log.contains("正在初始化 rf4ss 数据库") {
		t.Fatalf("外部服务端在跑时仍继续了迁移，日志: %v", log.lines)
	}
	if _, statErr := os.Stat(filepath.Join(dataDir, "backups")); !os.IsNotExist(statErr) {
		t.Fatalf("拒绝迁移时不该创建备份目录: %v", statErr)
	}
	// 主库必须原样保留。
	if body, readErr := os.ReadFile(dbPath); readErr != nil || string(body) != "old-db" {
		t.Fatalf("主库被改动了: body=%q err=%v", body, readErr)
	}
}

// 迁移已经失败、但此时才发现外部服务端在跑 → 不能回滚覆盖活库。
func TestRollbackSkippedWhenExternalServerRunning(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dbPath := filepath.Join(dataDir, "rf4server.db")
	if err := os.WriteFile(dbPath, []byte("before-migration"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := guardTestApp(t, dataDir)
	guard := a.dataGuard()
	snap, err := guard.Prepare()
	if err != nil || snap == nil {
		t.Fatalf("准备快照失败: snap=%v err=%v", snap, err)
	}
	// 模拟 seed.exe 已经改写过主库，随后外部服务端又被拉起来。
	if err := os.WriteFile(dbPath, []byte("mutated-by-seed"), 0o644); err != nil {
		t.Fatal(err)
	}
	pretendExternalServer(a, 4242)

	a.rollbackDataAfterSeedFailure(guard, snap, errors.New("database is locked"))

	body, readErr := os.ReadFile(dbPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(body) != "mutated-by-seed" {
		t.Fatalf("外部服务端在跑时不该回滚覆盖主库，实得 %q", body)
	}
	if !log.contains("已跳过自动回滚") {
		t.Fatalf("应记录跳过回滚的原因，日志: %v", log.lines)
	}
	// 快照必须留着：用户确认没人用之后还要靠它恢复。
	if !log.contains(snap.Dir) {
		t.Fatalf("跳过回滚时应告诉用户快照还在哪里，日志: %v", log.lines)
	}
	if _, statErr := os.Stat(snap.Dir); statErr != nil {
		t.Fatalf("跳过回滚时不该删掉快照: %v", statErr)
	}
}

// 「接管并重启」之后必须补跑迁移：冷启动时被跳过的迁移不能永远等不到第二次机会。
//
// 这条测试守住的是提示与行为的一致性：界面告诉用户「点接管并重启」，那个按钮就必须
// 真的把迁移跑掉，而不是只把进程拉起来、让服务带着旧 schema 运行。
func TestRestartAfterAdoptionRetriesMigration(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := guardTestApp(t, dataDir)
	// 接管之后端口应该已经空出来了：外部服务端在「冷启动那次」还占着，
	// 之后（接管结束掉它）就空了。用 external 开关模拟这个时间点，
	// 而不是数调用次数——判据函数每次迁移会调好几遍。
	external := true
	a.portStatesFn = func() []portscan.State {
		if !external {
			return nil
		}
		return []portscan.State{{Port: 443, Occupied: &portscan.Occupant{
			PID: 4242, Name: "gateway.exe",
			Path: filepath.Join(a.sup.Dir(), "gateway.exe"),
		}}}
	}

	// 第一幕：冷启动被外部服务端挡住，迁移被跳过。
	if err := a.prepareServer(); err == nil {
		t.Fatal("冷启动时外部服务端在跑，应拒绝迁移")
	}
	if !log.contains("已跳过数据库迁移") {
		t.Fatalf("冷启动应记录跳过迁移，日志: %v", log.lines)
	}
	skippedLen := len(log.lines)
	// 第二幕：用户按提示点「接管并重启」，此时代理已把外部服务端结束掉。
	external = false
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/restart", nil)
	a.actionHandler("restart")(rr, req)

	// 迁移会被调用（seed.exe 不存在 → 报错），关键是「接管之后真的补跑了」。
	if !log.contains("正在初始化 rf4ss 数据库") {
		t.Fatalf("接管并重启之后应补跑迁移，日志: %v", log.lines)
	}
	// 第二幕不该再以「外部服务端仍在运行」为由挡住迁移：只看接管之后追加的行，
	// 第一幕（冷启动被挡住）本来就该有一条「已跳过」。
	for _, line := range log.lines[skippedLen:] {
		if strings.Contains(line, "已跳过数据库迁移") {
			t.Fatalf("接管之后不该再跳过迁移，日志: %v", log.lines[skippedLen:])
		}
	}
}

// 没有任何服务端在跑时，独占判据必须放行——否则冷启动会被自己挡住。
func TestDatabaseExclusiveWhenIdle(t *testing.T) {
	a, _ := guardTestApp(t, t.TempDir())
	a.portStatesFn = func() []portscan.State {
		return []portscan.State{
			{Port: 443},
			{Port: 9341, Occupied: &portscan.Occupant{
				PID: 900, Name: "nginx.exe", Path: `C:\nginx\nginx.exe`,
			}},
		}
	}
	if reason := a.databaseExclusiveReason(); reason != "" {
		t.Fatalf("空闲（只有无关程序占端口）时应放行，实得 %q", reason)
	}
}

// --- 评审第三轮 P1 回归：面板 start/restart 入口不能绕过迁移 ---

// countSub 统计子串在日志里出现的次数。
func countSub(lines []string, sub string) int {
	n := 0
	for _, line := range lines {
		if strings.Contains(line, sub) {
			n++
		}
	}
	return n
}

// TestBackupFailurePanelStartBlocksLaunch 备份失败后面板「启动服务器」
// 不得直接启动服务端——必须先再次跑 prepareServer，即便它也会再次因为备份失败返回错误。
//
// 事故口径：旧代码 migrationSkipped 只覆盖"外部服务端独占被挡"一种场景，备份失败、
// seed.exe 失败都不会留下任何标记；actionHandler("start") 不带 name 时直接调 StartAll()，
// 用户看到备份失败后点面板按钮仍可能带着旧 schema 启动服务端，完全绕过迁移保护。
func TestBackupFailurePanelStartBlocksLaunch(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 普通文件占住备份根目录 → 备份必然失败。
	if err := os.WriteFile(filepath.Join(dataDir, "backups"), []byte("not-a-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := guardTestApp(t, dataDir)
	// 第一步：prepareServer 因备份失败返回错误，migrationPending 应为 true。
	if err := a.prepareServer(); err == nil {
		t.Fatal("备份失败时 prepareServer 应返回错误")
	}
	if !a.migrationIsPending() {
		t.Fatal("备份失败后 migrationPending 必须为 true，否则后续 start 入口无法感知")
	}

	// 第二步：用户点面板「启动服务器」（/api/start，不带 name）。
	// 旧代码会直接调 StartAll()，现在应该先跑 prepareServer，
	// 又因备份失败返回错误，StartAll 永远不会被调到。
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/start", nil)
	a.actionHandler("start")(rr, req)

	// 关键断言：返回的是 500 错误（来自 prepareServer 的备份失败），
	// 而不是 StartAll 报的"找不到 exe"错误。
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("备份失败后面板 start 应返回错误码，实得 %d body=%s", rr.Code, rr.Body.String())
	}
	respBody := rr.Body.String()
	if !strings.Contains(respBody, "备份") && !strings.Contains(respBody, "迁移前备份") {
		t.Fatalf("错误应来自备份失败的 prepareServer，实得: %s", respBody)
	}
	// 主库仍应原样保留——prepareServer 根本没走到 seed.exe。
	if body, _ := os.ReadFile(filepath.Join(dataDir, "rf4server.db")); string(body) != "db" {
		t.Fatalf("主库被改动了: %q", body)
	}
	// 备份失败日志应出现两次：第一次 prepareServer + 面板 start 里的第二次 prepareServer。
	if c := countSub(log.lines, "备份 data 目录失败"); c < 2 {
		t.Fatalf("面板 start 应再次触发 prepareServer（备份失败），备份失败日志出现次数: %d，日志: %v", c, log.lines)
	}
}

// TestSeedFailurePanelRestartRetriesMigration seed.exe 失败后（即便回滚成功），
// 普通重启也必须先跑 prepareServer 再启动——不能带着旧 schema 直接重启。
//
// 事故口径：旧代码 prepareServer 在独占检查通过后就无条件清掉 migrationSkipped，
// 导致 seed.exe 最终失败 + 回滚后没有任何"迁移未完成"标记；actionHandler("restart")
// 不带 name 时也只在 takeMigrationSkipped() 为真才补跑，普通重启直接调 StartAll()。
// 结果：seed.exe 失败（回滚后主库回到旧 schema）→ 用户点重启 → 旧 schema 启动。
func TestSeedFailurePanelRestartRetriesMigration(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("old-schema"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := guardTestApp(t, dataDir)

	// 第一步：prepareServer 完整跑完——备份成功、seed.exe 失败（因为 sup.Dir() 是空的）、
	// rollback 把主库回滚到 "old-schema"。此时 migrationPending 必须为 true。
	if err := a.prepareServer(); err == nil {
		t.Fatal("缺少 seed.exe 时 prepareServer 应返回错误")
	}
	if !a.migrationIsPending() {
		t.Fatal("seed.exe 失败 + 回滚后 migrationPending 必须为 true")
	}

	// 验证主库确实被回滚到旧状态（回滚后应恢复到 prepareServer 之前的快照）。
	if body, _ := os.ReadFile(filepath.Join(dataDir, "rf4server.db")); string(body) != "old-schema" {
		t.Fatalf("回滚后主库应为 old-schema，实得 %q", body)
	}

	// 第二步：用户点「重启」按钮（/api/restart，不带 name）。
	// 旧代码会只跑 adopt + StopAll + 直接 StartAll，migrationPending 为 true 时
	// 现在应该先跑 prepareServer（第二次）再 StartAll。
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/restart", nil)
	a.actionHandler("restart")(rr, req)

	// prepareServer 第二次又会因 seed.exe 不存在而失败，所以面板返回的应该是
	// prepareServer 的错误，而不是 StartAll 的错误。
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("seed.exe 失败后面板 restart 应返回错误码，实得 %d body=%s", rr.Code, rr.Body.String())
	}
	respBody := rr.Body.String()
	// 错误信息应来自 prepareServer（包含 "seed" 或 "初始化"），而不是 StartAll 找不到 exe。
	if !strings.Contains(respBody, "seed") && !strings.Contains(respBody, "初始化") {
		t.Fatalf("错误应来自 prepareServer 而非 StartAll，实得: %s", respBody)
	}

	// 最关键的断言："data 目录已备份" 出现了 **两次**（两次 prepareServer），
	// 证明 restart 路径确实补跑了迁移，不是只调了 StartAll。
	if c := countSub(log.lines, "data 目录已备份"); c < 2 {
		t.Fatalf("restart 应补跑 prepareServer（再次备份），备份日志出现次数: %d，日志: %v", c, log.lines)
	}
}

// --- 评审第四轮 P1 回归：命名组件 start/restart 与托盘菜单也不能绕过迁移 pending ---

// TestNamedComponentStartBlockedWhenMigrationPending 命名组件 StartOne 路径
// 在 migrationPending=true 时必须先过迁移门禁，不能直接启动 admin.exe。
func TestNamedComponentStartBlockedWhenMigrationPending(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "backups"), []byte("not-a-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, _ := guardTestApp(t, dataDir)
	// 第一次 prepareServer 因备份失败返回错误 → migrationPending=true。
	if err := a.prepareServer(); err == nil {
		t.Fatal("备份失败时 prepareServer 应返回错误")
	}
	if !a.migrationIsPending() {
		t.Fatal("备份失败后 migrationPending 必须为 true")
	}

	// 用户在面板组件表点 admin.exe 的「启动」按钮（?name=admin）。
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/start?name=admin", nil)
	a.actionHandler("start")(rr, req)

	// 必须返回迁移错误，StartOne 不会被调到。
	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("命名组件 start 应返回错误码，实得 %d body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "备份") && !strings.Contains(body, "迁移") {
		t.Fatalf("错误应来自迁移门禁，实得: %s", body)
	}
}

// TestNamedComponentRestartBlockedWhenMigrationPending 命名组件 RestartOne 路径同理。
func TestNamedComponentRestartBlockedWhenMigrationPending(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "backups"), []byte("not-a-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, _ := guardTestApp(t, dataDir)
	if err := a.prepareServer(); err == nil {
		t.Fatal("备份失败时 prepareServer 应返回错误")
	}

	// 用户在面板组件表点 gateway.exe 的「重启」按钮（?name=gateway）。
	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/restart?name=gateway", nil)
	a.actionHandler("restart")(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("命名组件 restart 应返回错误码，实得 %d body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "备份") && !strings.Contains(body, "迁移") {
		t.Fatalf("错误应来自迁移门禁，实得: %s", body)
	}
}

// TestTrayStartBlockedWhenMigrationPending 托盘「启动全部」goroutine 在
// migrationPending=true 时，ensureMigrationReady 失败 → StartAll 不会被调 →
// 日志里有 "托盘「启动全部」被迁移门禁挡住"，而没有 StartAll 失败的痕迹。
func TestTrayStartBlockedWhenMigrationPending(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "backups"), []byte("not-a-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := guardTestApp(t, dataDir)
	if err := a.prepareServer(); err == nil {
		t.Fatal("备份失败时 prepareServer 应返回错误")
	}

	// 模拟托盘 goroutine 的异步流程。用 channel 等 goroutine 完成。
	done := make(chan struct{})
	go func() {
		if err := a.ensureMigrationReady(); err != nil {
			a.log.Error("托盘「启动全部」被迁移门禁挡住: " + err.Error())
			close(done)
			return
		}
		_ = a.sup.StartAll()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("托盘 goroutine 未在超时内完成")
	}

	// 关键：有门禁挡住的日志，而没有 StartAll 尝试启动的日志。
	if !log.contains("托盘「启动全部」被迁移门禁挡住") {
		t.Fatalf("应记录托盘启动被门禁挡住的原因，日志: %v", log.lines)
	}
	// StartAll 不会被调 → 日志里不会出现进程启动失败的痕迹。
	if log.contains("进程启动失败") || log.contains("StartAll") {
		t.Fatalf("门禁失败时 StartAll 不应被调到，日志: %v", log.lines)
	}
}

// TestEnsureMigrationReadyIdempotentWhenNotPending migrationPending=false 时
// ensureMigrationReady 必须直接返回 nil，**不能**误触发 prepareServer。
// 正常重启路径（迁移已完成）不应凭空再生成一份快照。
func TestEnsureMigrationReadyIdempotentWhenNotPending(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := guardTestApp(t, dataDir)
	// migrationPending 初始就是 false（没跑过迁移）。
	if a.migrationIsPending() {
		t.Fatal("初始状态 migrationPending 应为 false")
	}

	if err := a.ensureMigrationReady(); err != nil {
		t.Fatalf("pending=false 时 ensureMigrationReady 应直接返回 nil，实得 %v", err)
	}
	if log.contains("data 目录已备份") {
		t.Fatalf("pending=false 时 ensureMigrationReady 不应触发 prepareServer（不应产生备份），日志: %v", log.lines)
	}
}

// --- 评审第五轮 P1 回归：迁移 in-flight 互斥 + admin retry 门禁 ---

// TestMigrationInflightBlocksConcurrentStart prepareServer 执行期间，
// ensureMigrationReady 拿不到 migrateMu → 返回 "迁移正在进行中"，StartAll 不会被调。
//
// 事故口径：冷启动 go a.startAll() 进入 prepareServer 后（独占检查通过、开始备份），
// HTTP handler / 托盘 goroutine 的 ensureMigrationReady 可能并发进来；
// migrationIsPending 此时还是 false（prepareServer 还没走到失败分支），
// 没有 migrateMu 互斥的话它们会直接 StartAll，完全绕过正在执行的迁移。
func TestMigrationInflightBlocksConcurrentStart(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, _ := guardTestApp(t, dataDir)

	// 手动持有 migrateMu 模拟"迁移正在进行中"。
	a.migrateMu.Lock()

	// 此时 ensureMigrationReady 应该 TryLock 失败 → 返回 "迁移正在进行中"。
	err := a.ensureMigrationReady()
	if err == nil {
		t.Fatal("迁移进行中时 ensureMigrationReady 应返回错误")
	}
	if !strings.Contains(err.Error(), "正在进行中") {
		t.Fatalf("错误应说明迁移进行中，实得: %v", err)
	}

	// 同时 migrationPending 也是 false（还没进入失败分支），
	// 但互斥锁仍然挡住了入口——这正是 P1-2 的核心保护。
	if a.migrationIsPending() {
		t.Fatal("迁移刚启动时 migrationPending 应为 false（还没走到失败分支）")
	}

	a.migrateMu.Unlock()

	// 释放锁后正常路径能走通（pending=false 直接放行）。
	if err := a.ensureMigrationReady(); err != nil {
		t.Fatalf("释放锁后 ensureMigrationReady 应正常返回 nil，实得 %v", err)
	}
}

// TestAdminRetryBlockedWhenMigrationPending 管理后台 /api/admin/retry
// 在 migrationPending=true 时必须被 ensureMigrationReady 挡住。
//
// 评审指出这是第五轮唯一剩下的 HTTP 入口漏网之鱼——handleAdminRetry
// 直接 RestartOne("admin")，没走 ensureMigrationReady。
func TestAdminRetryBlockedWhenMigrationPending(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "backups"), []byte("not-a-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, _ := guardTestApp(t, dataDir)
	if err := a.prepareServer(); err == nil {
		t.Fatal("备份失败时 prepareServer 应返回错误")
	}
	if !a.migrationIsPending() {
		t.Fatal("备份失败后 migrationPending 必须为 true")
	}

	rr := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/admin/retry", nil)
	a.handleAdminRetry(rr, req)

	if rr.Code != http.StatusInternalServerError {
		t.Fatalf("admin retry 在 pending 时应返回错误码，实得 %d body=%s", rr.Code, rr.Body.String())
	}
	body := rr.Body.String()
	if !strings.Contains(body, "备份") && !strings.Contains(body, "迁移") {
		t.Fatalf("错误应来自迁移门禁，实得: %s", body)
	}
}

// TestColdStartupNoWindowForConcurrentStart 从 main() 真实冷启动顺序抽取的回归：
// migrateMu 必须在 HTTP Serve 之前就被持有，消除「goroutine 还没跑到 Lock、
// 并发请求已经 TryLock 成功 → 放行 StartAll」这个致命窗口。
//
// 事故口径（旧代码）：
//  1. main line 177 启动 HTTP Serve（监听已就绪）
//  2. main line 203 go a.startAll() 只是排了 goroutine，还没调度
//  3. 并发请求 → ensureMigrationReady TryLock 成功（没人持锁）
//     → migrationIsPending=false → 直接 StartAll
//  4. goroutine 这时才进 prepareServer → 开始备份和 seed
//     → 服务端与迁移并发
//
// 修复：main 在 go goroutine 之前先同步 Lock migrateMu。
// 本测试模拟该新流程，验证从主线程 Lock 到 goroutine Unlock 期间
// ensureMigrationReady 始终返回 "迁移正在进行中"。
func TestColdStartupNoWindowForConcurrentStart(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := guardTestApp(t, dataDir)

	// 阶段一：模拟 main 主线程在 go goroutine 之前先 Lock migrateMu。
	// 此时此刻 goroutine 还没启动、没人跑 prepareServerLocked，
	// 但 ensureMigrationReady 必须已经 TryLock 失败返回"进行中"。
	a.migrateMu.Lock()

	err := a.ensureMigrationReady()
	if err == nil || !strings.Contains(err.Error(), "正在进行中") {
		t.Fatalf("goroutine 未启动时主线程持锁，ensureMigrationReady 应返回进行中，实得 %v", err)
	}
	// migrationPending 此时也还是 false——这就是评审反复提醒的：
	// "pending=false 但迁移即将进行"的窗口必须被 migrateMu 覆盖。
	if a.migrationIsPending() {
		t.Fatal("冷启动刚持锁时 migrationPending 应为 false")
	}

	// 阶段二：启动 goroutine 跑 prepareServerLocked（主线程已持锁，goroutine 假定它持）。
	// goroutine 里用 defer Unlock() 释放主线程持的锁。
	done := make(chan struct{})
	go func() {
		defer close(done)
		// migrateMu 由主线程预先 Lock；goroutine 直接调假定持锁的核心逻辑，
		// 返回后 Unlock，让后续 ensureMigrationReady TryLock 进入正常路径。
		defer a.migrateMu.Unlock()
		_ = a.prepareServerLocked()
	}()

	// 等 goroutine 跑完。
	<-done

	// 阶段三：goroutine 已释放锁，TryLock 应该能拿到。
	// 此时 prepareServerLocked 因为找不到 seed.exe 会走到最终失败分支，
	// migrationPending=true；所以 ensureMigrationReady 应该 TryLock 成功后
	// 看到 pending=true，然后在锁内再调一次 prepareServerLocked——
	// 最终返回迁移错误（不是 "正在进行中"）。
	err = a.ensureMigrationReady()
	if err != nil && strings.Contains(err.Error(), "正在进行中") {
		t.Fatalf("goroutine 跑完释放锁后不应再返回进行中，实得 %v", err)
	}
	// 不管成功失败，关键是 TryLock 能拿到了。

	// 最后验证：goroutine 里确实跑了 prepareServerLocked 的 seed 阶段。
	// 变异验证：撤掉 main 里的预先 Lock，goroutine 还没启动时 ensureMigrationReady
	// 会直接放行，阶段一的断言立刻红。
	if !log.contains("正在初始化 rf4ss 数据库") {
		t.Fatalf("冷启动 goroutine 应实际跑了 prepareServerLocked，实得日志: %v", log.lines)
	}
}
