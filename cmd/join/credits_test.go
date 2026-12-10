//go:build windows

package main

import (
	"testing"
)

// 贡献者名单必须能在一屏内全部排进网格：名单会随仓库贡献者增加而变长，
// 这里校验「按当前网格容量能放下全部名单」，防止后续加人后静默截断。
func TestCreditsGridHoldsAllContributors(t *testing.T) {
	for _, scale := range []float32{1.0, 1.25} {
		d := &joinDialog{scale: scale}
		d.corner = d.dip(8)
		l := d.layout(d.dip(dialogWidth), d.dip(dialogHeight))

		rowH := d.dip(22)
		rows := int(l.creditsGrid.H / rowH)
		if rows < 1 {
			t.Fatalf("scale=%.2f 名单网格放不下一行: gridH=%.1f", scale, l.creditsGrid.H)
		}
		colW := l.creditsGrid.W / float32((len(projectCredits)+rows-1)/rows)
		cols := int(l.creditsGrid.W / colW)
		capacity := rows * cols
		if capacity < len(projectCredits) {
			t.Fatalf("scale=%.2f 网格容量不足：capacity=%d 名单=%d (rows=%d cols=%d)",
				scale, capacity, len(projectCredits), rows, cols)
		}
	}
}

// 贡献者页在最小窗口尺寸下不能与致谢卡压叠、不能越出窗口。
func TestCreditsLayoutFitsAtMinimumSize(t *testing.T) {
	for _, scale := range []float32{1.0, 1.25, 1.5} {
		d := &joinDialog{scale: scale}
		d.corner = d.dip(8)
		w := d.dip(minDialogWidth)
		h := d.dip(minDialogHeight)
		l := d.layout(w, h)

		if l.creditsGrid.Y+l.creditsGrid.H > l.creditsNote.Y+0.5 {
			t.Fatalf("scale=%.2f 名单网格压住致谢卡: gridBottom=%.1f noteTop=%.1f",
				scale, l.creditsGrid.Y+l.creditsGrid.H, l.creditsNote.Y)
		}
		if l.creditsNote.Y+l.creditsNote.H > h+0.5 {
			t.Fatalf("scale=%.2f 致谢卡跑出窗口底部: %.1f > %.1f", scale, l.creditsNote.Y+l.creditsNote.H, h)
		}
		if l.creditsGoLaunch.X+l.creditsGoLaunch.W > w+0.5 {
			t.Fatalf("scale=%.2f 贡献者页返回按钮超出右边界", scale)
		}
	}
}

// Tab 常量一致性：贡献者页必须是最后一个 Tab，且 target 在数组容量内。
func TestCreditsTabConstants(t *testing.T) {
	// 「数据迁移」插在贡献者页之前，故贡献者是 tabAccount+3。
	if tabTotal != tabAccount+3 {
		t.Fatalf("tabTotal=%d, 期望 %d", tabTotal, tabAccount+3)
	}
	if tabMigrate != tabAccount+1 {
		t.Fatalf("tabMigrate=%d, 期望 %d", tabMigrate, tabAccount+1)
	}
	if tabCredits != tabTotal-1 {
		t.Fatalf("tabCredits 必须是最后一个 Tab: %d vs %d", tabCredits, tabTotal-1)
	}
	if targetTabCredits >= targetCount {
		t.Fatalf("targetTabCredits=%d 超出 targetCount=%d", targetTabCredits, targetCount)
	}
	if !(&joinDialog{}).targetEnabled(targetTabCredits) {
		t.Fatal("贡献者 Tab 必须始终可点")
	}
}

func TestCreditsHitTargetsOnlyReturnButton(t *testing.T) {
	d := &joinDialog{scale: 1, activeTab: tabCredits}
	d.corner = d.dip(8)
	l := d.layout(d.dip(dialogWidth), d.dip(dialogHeight))

	btn := l.creditsGoLaunch
	if got := d.hitTargetInLayout(l, btn.X+btn.W/2, btn.Y+btn.H/2); got != targetAccountGoLaunch {
		t.Fatalf("贡献者页返回按钮命中=%d, want targetAccountGoLaunch", got)
	}
	// 启动台按钮仍保留在布局中，但贡献者页不能命中这些隐藏区域。
	if got := d.hitTargetInLayout(l, l.start.X+l.start.W/2, l.start.Y+l.start.H/2); got != targetNone {
		t.Fatalf("贡献者页标题区误命中启动台控件: %d", got)
	}
	if got := d.hitTargetInLayout(l, l.creditsGrid.X+20, l.creditsGrid.Y+20); got != targetNone {
		t.Fatalf("贡献者名单区域误命中其他控件: %d", got)
	}
}

// 名单不排名次，且上下两处文案各说一件事、不重复。
func TestCreditsShowNoRanking(t *testing.T) {
	if !containsFold(creditsOrderNote, "不分先后") {
		t.Fatalf("名单上方的排序说明必须写明不分先后：%q", creditsOrderNote)
	}
	// 排序说明只讲排序，不该再讲来源——来源由下方致谢负责。
	if containsFold(creditsOrderNote, "提交记录") || containsFold(creditsOrderNote, "仓库") {
		t.Fatalf("排序说明不应重复讲名单来源（与下方致谢重复）：%q", creditsOrderNote)
	}
	// 下方致谢只讲来源与遗漏，不该再讲排序——排序由上方说明负责。
	if containsFold(creditsNote, "不分先后") || containsFold(creditsNote, "排名") {
		t.Fatalf("致谢文案不应重复讲排序（与上方说明重复）：%q", creditsNote)
	}
	if !containsFold(creditsNote, "提交记录") {
		t.Fatalf("致谢文案必须说明名单来源：%q", creditsNote)
	}
	if containsFold(creditsNote, "按提交数") || containsFold(creditsOrderNote, "按提交数") {
		t.Fatal("文案不应暗示按提交数排名")
	}
}

// 贡献者名单本身的数据约束：不为空、无重复、不泄露邮箱等个人信息。
func TestProjectCreditsData(t *testing.T) {
	if len(projectCredits) < 40 {
		t.Fatalf("贡献者名单只有 %d 人，疑似抓取不全", len(projectCredits))
	}
	seen := map[string]bool{}
	for _, c := range projectCredits {
		if c.Login == "" {
			t.Fatal("存在空的贡献者登录名")
		}
		if seen[c.Login] {
			t.Fatalf("贡献者重复: %s", c.Login)
		}
		seen[c.Login] = true
		for _, bad := range []string{"@", " ", "http"} {
			if containsFold(c.Login, bad) {
				t.Fatalf("贡献者条目 %q 含疑似个人信息/URL 的片段 %q", c.Login, bad)
			}
		}
	}
	if creditsRepoURL == "" || !containsFold(creditsRepoURL, "github.com/OpenFisherCommunity") {
		t.Fatalf("仓库链接不正确: %q", creditsRepoURL)
	}
	if creditsNote == "" || creditsSubtitle == "" || creditsOrderNote == "" {
		t.Fatal("致谢文案不能为空")
	}
}

func containsFold(s, sub string) bool {
	return len(sub) > 0 && len(s) >= len(sub) && indexFold(s, sub) >= 0
}

func indexFold(s, sub string) int {
	n := len(sub)
	for i := 0; i+n <= len(s); i++ {
		ok := true
		for j := 0; j < n; j++ {
			a, b := s[i+j], sub[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}
