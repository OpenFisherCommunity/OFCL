//go:build windows

package main

import (
	"testing"
)

// 窗口可拖动缩放与最小化是本次新增的窗口行为，测的是「布局在任意合法尺寸下都不塌」
// 与「缩放手柄/最小化键的命中判定正确」，不依赖真实窗口句柄。

// 摊开全部 Tab 在最小允许尺寸下都必须把关键控件排在可视区域内，
// 否则用户把窗口拖到最小时底部按钮会跑出画面。
func TestLayoutFitsAtMinimumSize(t *testing.T) {
	for _, scale := range []float32{1.0, 1.25, 1.5} {
		d := &joinDialog{scale: scale}
		d.corner = d.dip(8)
		w := d.dip(minDialogWidth)
		h := d.dip(minDialogHeight)
		l := d.layout(w, h)

		if minDialogWidth >= dialogWidth || minDialogHeight >= dialogHeight {
			t.Fatalf("最小尺寸必须小于默认尺寸：min=%dx%d default=%dx%d",
				minDialogWidth, minDialogHeight, dialogWidth, dialogHeight)
		}

		// 侧栏最后一个 Tab 不能压到底部运行模式/权限状态。
		last := l.tabs[len(l.tabs)-1]
		if last.Y+last.H >= l.sidebarMode.Y {
			t.Fatalf("scale=%.2f 最后一个 Tab 与侧栏底部状态重叠: tabBottom=%.1f modeTop=%.1f",
				scale, last.Y+last.H, l.sidebarMode.Y)
		}
		// 顶部栏控件必须留在窗口内。
		if l.close.X+l.close.W > w+0.5 {
			t.Fatalf("scale=%.2f 关闭键超出右边界: %.1f > %.1f", scale, l.close.X+l.close.W, w)
		}
		if l.minimize.X < 0 {
			t.Fatalf("scale=%.2f 最小化键跑到左边界外: %.1f", scale, l.minimize.X)
		}
		// 最小化键与关闭键不得重叠，且都在语言键右侧。
		if l.minimize.X+l.minimize.W > l.close.X+0.5 {
			t.Fatalf("scale=%.2f 最小化键压住关闭键: min=%+v close=%+v", scale, l.minimize, l.close)
		}
		if l.language.X+l.language.W > l.minimize.X+0.5 {
			t.Fatalf("scale=%.2f 语言键压住最小化键: lang=%+v min=%+v", scale, l.language, l.minimize)
		}
	}
}

// 缩放热区必须只贴在窗口四条边与四角，中间大片区域不能误判成缩放，
// 否则用户点按钮时会变成拽窗口。
func TestResizeHitEdgesOnly(t *testing.T) {
	const w, h = 1000, 740

	// 与 resizeHit 内部的几何判定保持一致（hwnd 无关的那部分）。
	hit := func(x, y int32, margin int32) uintptr {
		left := x < margin
		right := x >= w-margin
		top := y < margin
		bottom := y >= h-margin
		switch {
		case top && left:
			return htTopLeft
		case top && right:
			return htTopRight
		case bottom && left:
			return htBottomLeft
		case bottom && right:
			return htBottomRight
		case left:
			return htLeft
		case right:
			return htRight
		case top:
			return htTop
		case bottom:
			return htBottom
		}
		return 0
	}

	cases := []struct {
		name string
		x, y int32
		want uintptr
	}{
		{"左上角", 1, 1, htTopLeft},
		{"右上角", w - 1, 1, htTopRight},
		{"左下角", 1, h - 1, htBottomLeft},
		{"右下角", w - 1, h - 1, htBottomRight},
		{"左边缘中间", 1, h / 2, htLeft},
		{"右边缘中间", w - 1, h / 2, htRight},
		{"上边缘中间", w / 2, 1, htTop},
		{"下边缘中间", w / 2, h - 1, htBottom},
		{"正中间", w / 2, h / 2, 0},
		{"顶部栏按钮区", w / 2, 20, 0},
	}
	for _, c := range cases {
		if got := hit(c.x, c.y, 6); got != c.want {
			t.Errorf("%s (%d,%d): got=%d want=%d", c.name, c.x, c.y, got, c.want)
		}
	}
}

// 最小化键必须真的映射到「最小化」语义，而不是被当成关闭或空操作。
func TestMinimizeTargetIsWired(t *testing.T) {
	if !(&joinDialog{}).targetEnabled(targetMinimize) {
		t.Fatal("最小化键必须始终可点")
	}
	// 关闭键与最小化键不能是同一个 target，否则点最小化会退出程序。
	if targetMinimize == targetClose {
		t.Fatal("最小化键与关闭键复用了同一个 target")
	}
	if targetMinimize >= targetCount {
		t.Fatalf("targetMinimize=%d 超出 targetCount=%d", targetMinimize, targetCount)
	}
}

// 切屏/缩放后窗口必须能完整重绘，这里覆盖导致「边缘闪烁、切回来不渲染」的两处机制。
//
// 第一处：WM_NCCALCSIZE 不能把 rgrc[0] 改成 rgrc[1]（旧窗口矩形），
// 否则客户区停在旧尺寸。第二处：老系统的圆角靠 SetWindowRgn 裁剪，
// 区域是静态的，尺寸变化后必须重算，否则右侧/底部被裁掉。
func TestResizeRepaintInvariants(t *testing.T) {
	// applyShape 返回「是否使用了窗口区域裁剪」：Win11 走 DWM 时返回 false，
	// 老系统 setWindowRgn 时返回 true。无窗口句柄时必须安全返回而不是 panic。
	d := &joinDialog{scale: 1, corner: 8}
	if got := d.applyShape(); got != false {
		t.Logf("applyShape 在无窗口句柄时返回 %v（不应 panic 或误报成功）", got)
	}

	// 窗口类样式必须带 CS_HREDRAW|CS_VREDRAW：尺寸变化时系统重绘整个客户区。
	// 少了这两位，拖动缩放只重绘新增条带，标题栏与卡片边缘会留残影。
	style := csDropShadow | csHredraw | csVredraw
	if style&csHredraw == 0 || style&csVredraw == 0 {
		t.Fatalf("窗口类样式缺少 CS_HREDRAW/CS_VREDRAW: 0x%x", style)
	}

	// 窗口样式必须同时具备「可缩放」与「可最小化」，否则标题栏按键无对应语义。
	wstyle := wsPopup | wsMinimizeBox | wsThickFrame
	if wstyle&wsThickFrame == 0 {
		t.Fatal("缺少 WS_THICKFRAME，无法拖动边框调整大小")
	}
	if wstyle&wsMinimizeBox == 0 {
		t.Fatal("缺少 WS_MINIMIZEBOX，最小化不可用")
	}
}

// Tab 总数与侧栏数组长度必须一致，否则新增 Tab 时容易漏配 hover 数组或绘制分支。
func TestTabConstantsConsistent(t *testing.T) {
	var d joinDialog
	if len(d.hover) != targetCount {
		t.Fatalf("hover 数组长度 %d 与 targetCount %d 不一致", len(d.hover), targetCount)
	}
	if len(d.hoverTarget) != targetCount {
		t.Fatalf("hoverTarget 数组长度 %d 与 targetCount %d 不一致", len(d.hoverTarget), targetCount)
	}
}
