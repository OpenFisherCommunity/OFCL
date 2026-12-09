package main

import "testing"

// TestMigrateTabIsClickable 数据迁移 Tab 必须命中、可见、可点。
//
// 背景：新增 Tab 时如果漏了 targetEnabled 白名单，Tab 会画出来但点不动，
// 表现就是「点击没有展开这个功能」。
func TestMigrateTabIsClickable(t *testing.T) {
	if tabMigrate >= tabTotal {
		t.Fatalf("tabMigrate=%d 超出 tabTotal=%d", tabMigrate, tabTotal)
	}
	if targetTabMigrate >= targetCount {
		t.Fatalf("targetTabMigrate=%d 超出 targetCount=%d", targetTabMigrate, targetCount)
	}
	if !(&joinDialog{}).targetEnabled(targetTabMigrate) {
		t.Fatal("数据迁移 Tab 必须始终可点（漏登记 targetEnabled 会导致点了没反应）")
	}
	if !(&joinDialog{}).targetEnabled(targetMigrateBackup) {
		t.Fatal("「立即备份 data」按钮必须可点")
	}
	if !(&joinDialog{}).targetEnabled(targetMigrateOpenDir) {
		t.Fatal("「打开备份目录」按钮必须可点")
	}
}

// TestMigrateTabClickSwitchesTab 点击 Tab 之后 activeTab 必须真的切过去。
func TestMigrateTabClickSwitchesTab(t *testing.T) {
	d := &joinDialog{scale: 1}
	d.switchTab(tabMigrate)
	if d.activeTab != tabMigrate {
		t.Fatalf("activeTab=%d，期望 %d", d.activeTab, tabMigrate)
	}
}

// TestMigrateTabLayoutVisible 迁移 Tab 必须落在侧边栏可见范围内，
// 且不与左下角的运行状态重叠。
func TestMigrateTabLayoutVisible(t *testing.T) {
	d := &joinDialog{scale: 1}
	for _, h := range []float32{dialogHeight, 620, 540} {
		l := d.layout(dialogWidth, h)
		r := l.tabs[tabMigrate]
		if r.H <= 0 || r.W <= 0 {
			t.Fatalf("h=%.0f 迁移 Tab 尺寸非法: %+v", h, r)
		}
		if r.Y+r.H > l.sidebarMode.Y+0.5 {
			t.Fatalf("h=%.0f 迁移 Tab 与运行状态重叠: tabBottom=%.1f modeTop=%.1f",
				h, r.Y+r.H, l.sidebarMode.Y)
		}
	}
}
