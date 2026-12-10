package dataguard

import (
	"os"
	"path/filepath"
	"testing"
)

// TestEndToEndRealWorldFault 复刻 2026-12-09 实机事故的完整文件状态：
// data/ 里同时有「旧版的 .db」和「新版留下的 -wal/-shm」。
//
// 修复路径必须是两步，顺序不能颠倒：
//  1. Prepare 只备份，绝不动旁路文件（正常重启时 WAL 里还有已提交进度）；
//  2. 迁移只有在报「库损坏」时，才走 RepairSidecars 清理并重试。
func TestEndToEndRealWorldFault(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dataDir, "rf4server.db")

	writeFile(t, db, "old-version-checkpointed-image")
	writeFile(t, db+"-wal", "newer-version-wal-frames")
	writeFile(t, db+"-shm", "newer-version-shm")

	guard, err := New(dataDir, "rf4server.db", filepath.Join(dataDir, "backups"))
	if err != nil {
		t.Fatal(err)
	}

	// 第一步：备份，旁路文件原样保留。
	snap, err := guard.Prepare()
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	if snap == nil || !snap.HadSidecar {
		t.Fatalf("应识别旁路文件, snap=%+v", snap)
	}
	if len(guard.Sidecars()) != 2 {
		t.Fatalf("Prepare 不应清理旁路文件, 现在=%v", guard.Sidecars())
	}

	// 第二步：迁移报库损坏后清理。
	repaired, err := guard.RepairSidecars()
	if err != nil {
		t.Fatalf("RepairSidecars: %v", err)
	}
	if !repaired {
		t.Fatal("应报告已清理")
	}
	if _, err := os.Stat(db); err != nil {
		t.Fatalf("主库不应被删除: %v", err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(db + suffix); err == nil {
			t.Fatalf("清理后不应残留 %s", suffix)
		}
	}

	// 备份里必须留下事故现场，便于取证。
	body, err := os.ReadFile(filepath.Join(snap.Dir, "rf4server.db-wal"))
	if err != nil {
		t.Fatalf("备份里应保留 -wal 供取证: %v", err)
	}
	if string(body) != "newer-version-wal-frames" {
		t.Fatalf("备份的 -wal 内容不符: %q", body)
	}
}

// TestRestoreBringsBackSidecars 回滚要能连旁路文件一起还原，
// 否则「恢复旧存档」会恢复出一个丢掉 WAL 进度的库。
func TestRestoreBringsBackSidecars(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(dataDir, "rf4server.db")
	writeFile(t, db, "db-before")
	writeFile(t, db+"-wal", "wal-before")

	guard, err := New(dataDir, "rf4server.db", filepath.Join(dataDir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := guard.Prepare()
	if err != nil {
		t.Fatal(err)
	}

	// 模拟迁移把库改坏并清掉了旁路文件。
	writeFile(t, db, "db-corrupted")
	if _, err := guard.RepairSidecars(); err != nil {
		t.Fatal(err)
	}

	if err := guard.Restore(snap); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	body, err := os.ReadFile(db + "-wal")
	if err != nil {
		t.Fatalf("回滚应恢复 -wal: %v", err)
	}
	if string(body) != "wal-before" {
		t.Fatalf("回滚的 -wal 内容不符: %q", body)
	}
}
