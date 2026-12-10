package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenFisherCommunity/OFCL/internal/portscan"
)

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
				PID: 900, Name: "nginx.exe", Path: `C:
ginx
ginx.exe`,
			}},
		}
	}
	if reason := a.databaseExclusiveReason(); reason != "" {
		t.Fatalf("空闲（只有无关程序占端口）时应放行，实得 %q", reason)
	}
}
