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

// TestPanelRollbackClaimIsConditional 面板不能把「迁移失败会自动回滚」说成无条件的。
//
// 评审 P1（第二论）之后，回滚多了一道前提：只有确认数据库独占才覆盖 data/。
// 外部服务端仍在运行时 launcher 宁可跳过回滚（快照留在 data/backups/ 等用户处理），
// 也不拿快照覆盖一个可能正被写入的库。面板的无条件承诺会与这个行为冲突，
// 让用户以为「反正会自动回滚」，从而在外部服务端还开着时不敢处理。
func TestPanelRollbackClaimIsConditional(t *testing.T) {
	html := string(panelHTML)
	if strings.Contains(html, "迁移失败会自动回滚") {
		t.Fatal("面板仍把回滚写成无条件的「迁移失败会自动回滚」")
	}
	if !strings.Contains(html, "迁移失败时若没有服务端在用它会自动回滚") {
		t.Fatal("面板应说明回滚的前提是「没有服务端在用」")
	}
}

// TestPanelExplainsSkippedMigration 面板必须告诉用户「服务端还在跑时会跳过迁移」，
// 以及被跳过时该怎么做（点「接管并重启」），否则用户只看到一句错误、不知道下一步。
func TestPanelExplainsSkippedMigration(t *testing.T) {
	html := string(panelHTML)
	for _, want := range []string{"服务端还在跑时会先跳过迁移", "接管并重启"} {
		if !strings.Contains(html, want) {
			t.Fatalf("面板缺少「迁移被跳过」的说明 %q", want)
		}
	}
}

func TestPanelOffersSaveMigration(t *testing.T) {
	html := string(panelHTML)
	for _, want := range []string{"发现旧版本存档", "/api/save-migrations", "迁移此存档", "重新扫描"} {
		if !strings.Contains(html, want) {
			t.Fatalf("面板缺少存档迁移入口 %q", want)
		}
	}
}

func TestSaveMigrationCopyHasTranslations(t *testing.T) {
	for _, want := range []string{"发现旧版本存档", "重新扫描", "未发现同目录下的旧版本存档。", "迁移此存档", "旧版本扫描失败，请稍后重试。", "将先备份当前存档，再导入：", "服务端必须处于停止状态，是否继续？", "正在备份、替换并迁移数据库，请不要关闭面板。", "存档迁移完成，可以启动服务端。"} {
		if !strings.Contains(string(panelHTML), want) {
			t.Fatalf("panel is missing migration string %q", want)
		}
	}
}
