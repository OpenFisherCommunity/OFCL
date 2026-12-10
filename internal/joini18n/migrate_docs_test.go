package joini18n

import (
	"strings"
	"testing"
)

// TestMigratePageSaysDoNotDeleteWAL 「数据迁移」页的步骤④不能教用户删 -wal/-shm。
//
// 评审 P1：PR 自己实测「保留 WAL 有 6 行、删掉只剩 1 行」，但 join.exe 的迁移页
// 第 4 步写的是「新版 data 里若残留 rf4server.db-wal / rf4server.db-shm，删掉它们」。
// 文案必须改成「不要手工删，启动器会先备份、只在报损坏时清理并重试」。
func TestMigratePageSaysDoNotDeleteWAL(t *testing.T) {
	const src = "4. 不要手工删 data 里的 -wal / -shm：启动器会先备份，只在迁移报库损坏时才清理并重试。"
	for _, lang := range []string{"en", "ja", "fr", "ru"} {
		got := Text(lang, src)
		if got == "" || got == src {
			t.Fatalf("lang=%s 未翻译迁移页步骤④: %q", lang, got)
		}
	}
	// 旧的「删掉它们」指令必须已经从字典里消失，避免别处再引用到它。
	for source := range catalog {
		if strings.Contains(source, "删掉它们") {
			t.Fatalf("字典里仍有指导用户删 WAL 的条目: %q", source)
		}
	}
}

// TestMalformedExplanationMentionsAutoRepair 讲「为什么报 malformed」的那句
// 必须同时说明启动器会自动修复，否则用户读完只知道成因、不知道不用自己动手。
func TestMalformedExplanationMentionsAutoRepair(t *testing.T) {
	const src = "先启动新版会留下 -wal/-shm；Windows 复制文件夹是合并语义，不会清掉它们，旧主库配上新旁路文件就会打不开。启动器会备份后自动修复，正常重启不受影响。"
	for _, lang := range []string{"en", "ja", "fr", "ru"} {
		got := Text(lang, src)
		if got == "" || got == src {
			t.Fatalf("lang=%s 未翻译 malformed 说明: %q", lang, got)
		}
	}
}
