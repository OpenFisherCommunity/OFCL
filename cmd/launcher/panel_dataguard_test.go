package main

import (
	"strings"
	"testing"
)

// TestPanelDoesNotClaimSidecarsAreAutoCleanedOnStart 面板文案必须准确：
// dataguard.Prepare() 只备份，只有迁移因损坏失败后才调 RepairSidecars()，
// 所以「下次启动会自动清理」是错的——它会让用户以为不用管，实际旁路文件会一直在。
//
// 这是评审 P2 的回归：面板第 2418 行曾写「下次启动会自动清理」，
// 与 Prepare() 的真实行为矛盾。
func TestPanelDoesNotClaimSidecarsAreAutoCleanedOnStart(t *testing.T) {
	html := string(panelHTML)
	for _, banned := range []string{"下次启动会自动清理", "cleaned automatically on next start"} {
		if strings.Contains(html, banned) {
			t.Fatalf("面板仍在声称旁路文件会自动清理: %q", banned)
		}
	}
	for _, want := range []string{"迁移报库损坏时才清理", "备份失败会中止本次迁移"} {
		if !strings.Contains(html, want) {
			t.Fatalf("面板缺少准确文案 %q", want)
		}
	}
}

// TestPanelDoesNotTellUsersToDeleteWAL 面板升级步骤不能教用户手工删 -wal/-shm。
//
// 评审 P1：PR 自己实测「保留 WAL 有 6 行、删掉只剩 1 行」，但面板却在
// 步骤④ 写了「删除新版 data/ 里残留的 rf4server.db-wal 和 rf4server.db-shm」。
func TestPanelDoesNotTellUsersToDeleteWAL(t *testing.T) {
	html := string(panelHTML)
	for _, banned := range []string{
		"删除新版 <code>data/</code> 里残留的",
		"清掉上面那类残留",
	} {
		if strings.Contains(html, banned) {
			t.Fatalf("面板仍在指导用户删 WAL: %q", banned)
		}
	}
	if !strings.Contains(html, "不要手工删") {
		t.Fatal("面板步骤④ 应明确写「不要手工删 -wal / -shm」")
	}
}
