package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/OpenFisherCommunity/OFCL/internal/launchercfg"
	"github.com/OpenFisherCommunity/OFCL/internal/supervisor"
)

// recordingLogger 把日志攒起来，供断言「某一步到底有没有执行」。
type recordingLogger struct{ lines []string }

func (l *recordingLogger) Info(m string)  { l.lines = append(l.lines, "INFO "+m) }
func (l *recordingLogger) Warn(m string)  { l.lines = append(l.lines, "WARN "+m) }
func (l *recordingLogger) Error(m string) { l.lines = append(l.lines, "ERROR "+m) }

func (l *recordingLogger) contains(sub string) bool {
	for _, line := range l.lines {
		if strings.Contains(line, sub) {
			return true
		}
	}
	return false
}

// guardTestApp 造一个指向临时 data 目录的 launcher app。
// sup 指向空目录：一旦真的走到 seed.exe，RunOnce 会以「找不到 seed.exe」失败，
// 从而与「备份失败中止」区分得开。
func guardTestApp(t *testing.T, dataDir string) (*app, *recordingLogger) {
	t.Helper()
	cfg := launchercfg.Defaults()
	cfg.SQLite.Path = filepath.Join(dataDir, "rf4server.db")
	log := &recordingLogger{}
	return &app{
		cfg:     cfg,
		cfgPath: filepath.Join(filepath.Dir(dataDir), "config.yaml"),
		log:     log,
		sup:     supervisor.New(t.TempDir(), "config.yaml", ""),
	}, log
}

// TestBackupFailureAbortsMigration 备份失败必须中止迁移，不能继续跑 seed.exe。
//
// 事故口径：PR 第一版在备份失败时只记一条 warning 就继续迁移。这直接废掉了
// 「迁移失败可以用快照回滚」的承诺——快照没建起来，seed.exe 已经把主库改坏了，
// 用户手上没有任何可回退的东西。
func TestBackupFailureAbortsMigration(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 主库存在 → Prepare 必须尝试备份。
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}
	// 用一个同名普通文件占住备份根目录，模拟「备份目录不可写」（只读盘、权限不足同理）。
	if err := os.WriteFile(filepath.Join(dataDir, "backups"), []byte("not-a-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := guardTestApp(t, dataDir)
	err := a.prepareServer()
	if err == nil {
		t.Fatal("备份失败时 prepareServer 必须返回错误，不能继续迁移")
	}
	if !strings.Contains(err.Error(), "备份") {
		t.Fatalf("错误信息应说明是备份失败: %v", err)
	}
	// 关键断言：seed.exe 一次都没跑。
	if log.contains("正在初始化 rf4ss 数据库") {
		t.Fatalf("备份失败后仍继续了迁移，日志: %v", log.lines)
	}
	// 主库必须原样保留，不能被迁移改坏。
	if body, readErr := os.ReadFile(filepath.Join(dataDir, "rf4server.db")); readErr != nil || string(body) != "db" {
		t.Fatalf("主库被改动了: body=%q err=%v", body, readErr)
	}
}

// TestBackupFailureOnFirstStartStillMigrates 首次启动没有主库时不该被备份失败挡住：
// Prepare 返回 nil 快照表示「无需备份」，而不是「备份失败」。
func TestBackupFailureOnFirstStartStillMigrates(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	// 没有主库，且备份根目录被文件占住——即便如此也不该在备份阶段失败。
	if err := os.WriteFile(filepath.Join(dataDir, "backups"), []byte("not-a-dir"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := guardTestApp(t, dataDir)
	snap, err := a.backupDataBeforeSeed(a.dataGuard())
	if err != nil {
		t.Fatalf("首次启动没有主库，不该报备份失败: %v", err)
	}
	if snap != nil {
		t.Fatalf("没有主库时不应产生快照: %+v", snap)
	}
	if log.contains("备份 data 目录失败") {
		t.Fatalf("首次启动不该记备份失败: %v", log.lines)
	}
}

// TestPrepareServerBacksUpBeforeSeed 有主库且备份可用时，先备份再跑 seed.exe：
// 迁移一旦失败，快照必须已经在盘上。这里只验证「备份发生在 seed 之前」这一序关系，
// 用 seed 缺失导致的错误来定位分界点。
func TestPrepareServerBacksUpBeforeSeed(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "rf4server.db"), []byte("db"), 0o644); err != nil {
		t.Fatal(err)
	}

	a, log := guardTestApp(t, dataDir)
	err := a.prepareServer()
	if err == nil {
		t.Fatal("缺少 seed.exe 时应返回错误")
	}
	if !log.contains("data 目录已备份") {
		t.Fatalf("迁移前应先完成备份，日志: %v", log.lines)
	}
	snaps, listErr := os.ReadDir(filepath.Join(dataDir, "backups"))
	if listErr != nil || len(snaps) == 0 {
		t.Fatalf("备份目录里应有快照: entries=%d err=%v", len(snaps), listErr)
	}
	if !log.contains("正在初始化 rf4ss 数据库") {
		t.Fatalf("备份之后应继续调用 seed.exe，日志: %v", log.lines)
	}
}
