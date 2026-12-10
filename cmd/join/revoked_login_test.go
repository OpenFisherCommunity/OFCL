package main

import (
	"strings"
	"testing"
)

// 评审 P1 的回归：会话被服务端吊销后，普通鼠标用户必须能重新登录。
//
// 事故口径：本 PR 把独立「登录」按钮并进了右上角主按钮，而 canStart() 在
// authRevoked=true 时永久返回 false。吊销标记只有 finishLogin 成功才清除，
// 但按钮是灰的、点不到，登录根本发不出去——于是形成死循环：
//
//   会话被吊销 → 主按钮禁用 → 无法登录 → 永远无法清除吊销 → 按钮永远禁用
//
// 之前唯一能打破循环的是「密码框回车直接调 startAction()」，那是隐藏路径，
// 普通用户只会用鼠标。评审正是要求「在用户重新输入密码时清除吊销状态」。
//
// 这里按真实鼠标链路验证：输入密码（markFieldChanged，与键入/粘贴同一条路径）
// → targetEnabled(targetStart) 变真 → 点击命中 targetStart → startAction 发起登录
// → 登录成功后自动继续启动。

// revokedDialogForTest 造一个「会话已被服务端吊销」的对话框。
// 吊销态的现场是：session 已被 invalidateLogin 清空、密码框被清空（服务端拒绝后
// 不该继续留着旧密码）、authRevoked 置位。
func revokedDialogForTest(t *testing.T) *joinDialog {
	t.Helper()
	d := newDialogStateForTest(t)
	d.session, d.cached = nil, nil
	d.cacheFallback = false
	d.authRevoked = true
	d.fields[targetPassword] = newSecretInputField("", 256)
	d.refreshStartReady()
	return d
}

// 吊销后主按钮必须禁用，且文案要说清「为什么灰、下一步做什么」。
func TestDialogRevokedStateDisablesStartAndExplains(t *testing.T) {
	d := revokedDialogForTest(t)
	if d.canStart() {
		t.Fatal("会话吊销后主按钮必须禁用：否则点击会变成一次注定失败的静默重试")
	}
	if d.startReady {
		t.Fatal("吊销态 startReady 必须为 false，绘制才画得出禁用样式")
	}
	if got := d.startButtonLabel(); got != "请重新输入密码后登录" {
		t.Fatalf("吊销态按钮文案=%q，应说明需要重新输入密码", got)
	}
}

// 核心回归：用鼠标重新输入密码 → 按钮恢复可点 → 点击真的发起登录。
func TestDialogRevokedRecoversWhenUserReentersPassword(t *testing.T) {
	d := revokedDialogForTest(t)

	// 1) 恢复前：按住主按钮的位置点下去也点不动。
	d.scale = 1
	layout := d.layout(d.dip(dialogWidth), d.dip(dialogHeight))
	if got := d.hitTargetInLayout(layout, layout.start.X+layout.start.W/2, layout.start.Y+layout.start.H/2); got != targetStart {
		t.Fatalf("布局里主按钮位置应命中 targetStart，实得 %d", got)
	}
	if d.targetEnabled(targetStart) {
		t.Fatal("恢复前主按钮必须不可点")
	}

	// 2) 用户键入新密码。走的是与真实键入/粘贴相同的 markFieldChanged 路径。
	d.setFieldText(targetPassword, "new-password")
	if d.authRevoked {
		t.Fatal("重新输入密码后应解除吊销锁定，否则鼠标用户永远登不回来")
	}
	if !d.targetEnabled(targetStart) {
		t.Fatal("重新输入密码后主按钮必须恢复可点（这是吊销后唯一的鼠标出口）")
	}

	// 3) 点下去：应发起登录并标记「登录成功后自动启动」，而不是报错或空转。
	d.startAction()
	if !d.autoStartAfterLogin {
		t.Fatalf("未登录点主按钮应标记自动启动（autoStart=%v err=%q）", d.autoStartAfterLogin, d.errText)
	}
	if !d.loginBusy {
		t.Fatalf("点主按钮应真的发起登录（loginBusy=%v err=%q）", d.loginBusy, d.errText)
	}
	if d.errText != "" {
		t.Fatalf("恢复后点击不该报错: %q", d.errText)
	}
}

// 边界：吊销后只清空密码、或只改账号/服务器，都不该解除吊销。
//
// 这条守住的是「不能把闸门拆掉」：如果任何输入都算重新认证，吊销就退化成一次
// 静默重试，正是评审第一版改坏的地方。
func TestDialogRevokedStaysDisabledWithoutNewPassword(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*joinDialog)
	}{
		{"只清空密码", func(d *joinDialog) { d.setFieldText(targetPassword, "") }},
		{"只改账号", func(d *joinDialog) { d.setFieldText(targetAccount, "another") }},
		{"只改服务器", func(d *joinDialog) { d.setFieldText(targetServer, "127.0.0.1:8443") }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := revokedDialogForTest(t)
			tc.mutate(d)
			if !d.authRevoked {
				t.Fatal("没有输入新密码时不该解除吊销")
			}
			if d.canStart() {
				t.Fatal("没有输入新密码时主按钮必须保持禁用")
			}
		})
	}
}

// 吊销态下即使绕过禁用状态（密码框回车会直接调 startAction），也不能静默重试：
// 必须明确告诉用户要重新输入密码。
func TestDialogRevokedStartActionExplainsInsteadOfSilentRetry(t *testing.T) {
	d := revokedDialogForTest(t)
	d.startAction()
	if d.loginBusy {
		t.Fatal("吊销态不该发起登录（那是静默重试）")
	}
	if d.starting {
		t.Fatal("吊销态不该进入启动流程")
	}
	if !strings.Contains(d.errText, "重新输入密码") {
		t.Fatalf("应为吊销态给出「重新输入密码」的指引，实得 %q", d.errText)
	}
	if d.errField != targetPassword {
		t.Fatalf("指引应把焦点引到密码框，实得 %d", d.errField)
	}
}
