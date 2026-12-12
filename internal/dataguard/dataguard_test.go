package dataguard

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mkData 建一个含主库与旁路文件的 data 目录。
func mkData(t *testing.T) (dataDir string, g *Guard) {
	t.Helper()
	root := t.TempDir()
	dataDir = filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	g, err := New(dataDir, "rf4server.db", filepath.Join(dataDir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	return dataDir, g
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestPrepareBacksUpSidecarsForEvidence Prepare 阶段即使不清理，也要把旁路文件
// 收进快照，便于事后取证与回滚。
func TestPrepareBacksUpSidecarsForEvidence(t *testing.T) {
	_, g := mkData(t)
	writeFile(t, g.DBPath(), "old-version-db")
	writeFile(t, g.DBPath()+"-wal", "stale-wal-from-newer-version")
	writeFile(t, g.DBPath()+"-shm", "stale-shm")

	snap, err := g.Prepare()
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if snap == nil {
		t.Fatal("主库存在时必须产出快照")
	}
	if !snap.HadSidecar {
		t.Fatal("快照应记录原目录带旁路文件")
	}

	// 快照里必须保留旁路文件，回滚与取证都靠它。
	for _, name := range []string{"rf4server.db", "rf4server.db-wal", "rf4server.db-shm"} {
		path := filepath.Join(snap.Dir, name)
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("快照缺少 %s: %v", name, err)
		}
	}
	body, err := os.ReadFile(filepath.Join(snap.Dir, "rf4server.db-wal"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "stale-wal-from-newer-version" {
		t.Fatalf("快照里的 -wal 内容不对: %q", body)
	}
}

// TestPrepareKeepsSidecarsIntact 复刻「正常重启」：WAL 里可能还有已提交但未合并
// 的玩家进度。Prepare 只备份、不删旁路文件，否则会静默丢数据。
//
// 实测（2026-12-09）：保留 WAL 时 profile 有 6 行，删掉 WAL 后只剩 1 行。
func TestPrepareKeepsSidecarsIntact(t *testing.T) {
	_, g := mkData(t)
	writeFile(t, g.DBPath(), "db-image")
	writeFile(t, g.DBPath()+"-wal", "committed-player-progress")
	writeFile(t, g.DBPath()+"-shm", "shm")

	snap, err := g.Prepare()
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if snap == nil || !snap.HadSidecar {
		t.Fatalf("应记录原目录带旁路文件, snap=%+v", snap)
	}

	// 关键断言：旁路文件必须原样留在原地，不能因为备份就被删掉。
	for _, suffix := range []string{"-wal", "-shm"} {
		body, err := os.ReadFile(g.DBPath() + suffix)
		if err != nil {
			t.Fatalf("Prepare 不应删除 %s: %v", suffix, err)
		}
		if len(body) == 0 {
			t.Fatalf("%s 内容被清空", suffix)
		}
	}
	wal, err := os.ReadFile(g.DBPath() + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	if string(wal) != "committed-player-progress" {
		t.Fatalf("WAL 内容被改动: %q", wal)
	}
}

// TestRepairSidecarsRemovesPollutedWAL 迁移因库损坏失败后，才允许清旁路文件。
func TestRepairSidecarsRemovesPollutedWAL(t *testing.T) {
	_, g := mkData(t)
	writeFile(t, g.DBPath(), "old-version-db")
	writeFile(t, g.DBPath()+"-wal", "newer-version-frames")
	writeFile(t, g.DBPath()+"-shm", "shm")

	repaired, err := g.RepairSidecars()
	if err != nil {
		t.Fatalf("RepairSidecars 失败: %v", err)
	}
	if !repaired {
		t.Fatal("有旁路文件时应报告已修复")
	}
	if left := g.Sidecars(); len(left) != 0 {
		t.Fatalf("清理后不应残留: %v", left)
	}
	// 主库必须还在，只清旁路。
	if _, err := os.Stat(g.DBPath()); err != nil {
		t.Fatalf("主库不应被删除: %v", err)
	}

	// 再调一次应报告「无可修复」。
	again, err := g.RepairSidecars()
	if err != nil {
		t.Fatal(err)
	}
	if again {
		t.Fatal("没有旁路文件时不应报告已修复")
	}
}

// TestIsCorruptionError 只把真正的库损坏判为可清理旁路文件的原因。
// 语义错误（缺表、字段不符）清 WAL 没用，会白丢一次数据。
func TestIsCorruptionError(t *testing.T) {
	corrupt := []string{
		`初始化失败: 打开 SQLite data/rf4server.db: SQLite ping: database disk image is malformed: malformed database schema (bclp_5089) (11)`,
		`file is not a database`,
		`database corruption detected`,
	}
	for _, msg := range corrupt {
		if !IsCorruptionError(msg) {
			t.Fatalf("应判为库损坏: %s", msg)
		}
	}
	notCorrupt := []string{
		`静态配置库缺少表 main.species_rarity`,
		`表归属校验失败: 发现未登记归属的表 "fish_paint"`,
		`迁移未取得写锁：另一个进程正在迁移，请稍后重试`,
	}
	for _, msg := range notCorrupt {
		if IsCorruptionError(msg) {
			t.Fatalf("不应判为库损坏: %s", msg)
		}
	}
}

// TestPrepareWithoutDB 首次启动不应产出快照，也不应真的创建目录噪音。
func TestPrepareWithoutDB(t *testing.T) {
	_, g := mkData(t)
	snap, err := g.Prepare()
	if err != nil {
		t.Fatalf("Prepare 失败: %v", err)
	}
	if snap != nil {
		t.Fatalf("没有主库时不应生成快照，得到 %+v", snap)
	}
}

// TestRestoreRollsBackToSnapshot 迁移失败后必须能回到迁移前的内容。
func TestRestoreRollsBackToSnapshot(t *testing.T) {
	_, g := mkData(t)
	writeFile(t, g.DBPath(), "before-migration")
	writeFile(t, filepath.Join(g.DataDir, "keep-net.json"), "before")

	snap, err := g.Backup()
	if err != nil {
		t.Fatal(err)
	}

	// 模拟迁移把它改坏，并留下半途产生的旁路文件。
	writeFile(t, g.DBPath(), "corrupted-by-migration")
	writeFile(t, g.DBPath()+"-wal", "half-written")
	writeFile(t, filepath.Join(g.DataDir, "keep-net.json"), "after")

	if err := g.Restore(snap); err != nil {
		t.Fatalf("Restore 失败: %v", err)
	}

	body, err := os.ReadFile(g.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "before-migration" {
		t.Fatalf("主库未回滚: %q", body)
	}
	if left := g.Sidecars(); len(left) != 0 {
		t.Fatalf("回滚后不应残留旁路文件: %v", left)
	}
	net, err := os.ReadFile(filepath.Join(g.DataDir, "keep-net.json"))
	if err != nil {
		t.Fatal(err)
	}
	if string(net) != "before" {
		t.Fatalf("旁文件未回滚: %q", net)
	}
}

// TestBackupSkipsItsOwnRoot 备份根在 data 目录内时不能自我递归。
func TestBackupSkipsItsOwnRoot(t *testing.T) {
	_, g := mkData(t)
	writeFile(t, g.DBPath(), "payload")

	first, err := g.Backup()
	if err != nil {
		t.Fatal(err)
	}
	second, err := g.Backup()
	if err != nil {
		t.Fatal(err)
	}
	// 第二份快照不应把第一份快照也复制进来。
	if _, err := os.Stat(filepath.Join(second.Dir, "backups")); err == nil {
		t.Fatal("快照把备份根自身也复制进去了")
	}
	if first.Dir == second.Dir {
		t.Fatal("两次备份不应落到同一目录")
	}
}

// TestBackupPrunesToKeep 只保留最近 Keep 份。
func TestBackupPrunesToKeep(t *testing.T) {
	_, g := mkData(t)
	g.Keep = 2
	writeFile(t, g.DBPath(), "payload")

	for i := 0; i < 4; i++ {
		if _, err := g.Backup(); err != nil {
			t.Fatal(err)
		}
	}
	list, err := g.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("保留份数=%d，期望 2，列表=%v", len(list), list)
	}
}

// TestManifestRecordsEveryFile 快照必须留下可核对的清单。
func TestManifestRecordsEveryFile(t *testing.T) {
	_, g := mkData(t)
	writeFile(t, g.DBPath(), "abc")
	writeFile(t, filepath.Join(g.DataDir, "nested", "x.bin"), "hello")

	snap, err := g.Backup()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(snap.Dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"rf4server.db", "nested/x.bin"} {
		if !strings.Contains(text, want) {
			t.Fatalf("manifest 缺少 %s:\n%s", want, text)
		}
	}
	if snap.Files != 2 {
		t.Fatalf("快照文件数=%d，期望 2", snap.Files)
	}
}

// TestNewRejectsEmptyInputs 宁可不保护也不要静默空转。
func TestNewRejectsEmptyInputs(t *testing.T) {
	if _, err := New("", "rf4server.db", ""); err == nil {
		t.Fatal("空 data 目录应报错")
	}
	if _, err := New("data", "", ""); err == nil {
		t.Fatal("空主库名应报错")
	}
}

func TestImportFromReplacesDataButKeepsBackups(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "current", "data")
	source := filepath.Join(root, "old", "data")
	if err := os.MkdirAll(filepath.Join(target, "backups"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(target, "rf4server.db"), "new")
	writeFile(t, filepath.Join(target, "rf4server.db-wal"), "new-wal")
	writeFile(t, filepath.Join(target, "backups", "keep.txt"), "keep")
	writeFile(t, filepath.Join(source, "rf4server.db"), "old")
	writeFile(t, filepath.Join(source, "profile.json"), "profile")
	writeFile(t, filepath.Join(source, "backups", "old.txt"), "ignore")
	g, err := New(target, "rf4server.db", filepath.Join(target, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	if err := g.ImportFrom(source); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(target, "rf4server.db")); err != nil || string(b) != "old" {
		t.Fatalf("db=%q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(target, "rf4server.db-wal")); !os.IsNotExist(err) {
		t.Fatal("新版旁路文件未清理")
	}
	if _, err := os.Stat(filepath.Join(target, "backups", "keep.txt")); err != nil {
		t.Fatal("备份目录被删除")
	}
	if _, err := os.Stat(filepath.Join(target, "backups", "old.txt")); !os.IsNotExist(err) {
		t.Fatal("旧版本 backups 不应导入")
	}
}

func TestRestoreExactRemovesFilesAddedAfterSnapshot(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dataDir, "rf4server.db"), "before")
	g, err := New(dataDir, "rf4server.db", filepath.Join(dataDir, "backups"))
	if err != nil {
		t.Fatal(err)
	}
	snap, err := g.Backup()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dataDir, "rf4server.db"), "after")
	writeFile(t, filepath.Join(dataDir, "new-imported-file"), "extra")
	if err := g.RestoreExact(snap); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dataDir, "rf4server.db")); err != nil || string(b) != "before" {
		t.Fatalf("db=%q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "new-imported-file")); !os.IsNotExist(err) {
		t.Fatal("snapshot 之外的导入文件仍残留")
	}
}
