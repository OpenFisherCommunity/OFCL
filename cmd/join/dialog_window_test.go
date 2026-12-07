//go:build windows

package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/windows"
)

func TestDialogExStyleIsNotTopmost(t *testing.T) {
	const wsExTopmost = 0x00000008
	if dialogExStyle&wsExTopmost != 0 {
		t.Fatalf("启动器窗口不应强制置顶: dialogExStyle=0x%x", dialogExStyle)
	}
	if dialogExStyle&wsExAppWindow == 0 {
		t.Fatalf("启动器窗口应保留 WS_EX_APPWINDOW: dialogExStyle=0x%x", dialogExStyle)
	}
}

func TestLauncherBrandingAndOpenSourceNotice(t *testing.T) {
	if appTitle != "RF4 开源版启动器" {
		t.Fatalf("appTitle = %q, want %q", appTitle, "RF4 开源版启动器")
	}
	if logFileName != "RF4 开源版启动器.log" {
		t.Fatalf("logFileName = %q, want %q", logFileName, "RF4 开源版启动器.log")
	}
	if logFallbackDir != "RF4 开源版启动器" {
		t.Fatalf("logFallbackDir = %q, want %q", logFallbackDir, "RF4 开源版启动器")
	}
	wantNotice := "本项目免费开源，作者未收取任何费用，谨防被骗，三个QQ交流群：1128152596、1134665746、1135201674"
	if openSourceNotice != wantNotice {
		t.Fatalf("openSourceNotice = %q, want %q", openSourceNotice, wantNotice)
	}
}

func TestDialogLayoutIncludesOpenSourceBanner(t *testing.T) {
	for _, scale := range []float32{1.0, 1.25} {
		d := &joinDialog{scale: scale}
		w := d.dip(dialogWidth)
		h := d.dip(dialogHeight)
		l := d.layout(w, h)

		if l.serverLabel.X+l.serverLabel.W >= l.modeSwitch.X {
			t.Fatalf("scale=%.2f serverLabel overlaps modeSwitch: labelEnd=%.2f switchX=%.2f",
				scale, l.serverLabel.X+l.serverLabel.W, l.modeSwitch.X)
		}
		if l.modeSwitch.Y+l.modeSwitch.H >= l.serverField.Y {
			t.Fatalf("scale=%.2f modeSwitch overlaps serverField: switchBottom=%.2f fieldY=%.2f",
				scale, l.modeSwitch.Y+l.modeSwitch.H, l.serverField.Y)
		}
		if l.modeLocal.X+l.modeLocal.W > l.modeLAN.X || l.modeLAN.X+l.modeLAN.W > l.serverField.X+l.serverField.W+0.5 {
			t.Fatalf("scale=%.2f mode toggle segments misaligned: local=%+v lan=%+v field=%+v",
				scale, l.modeLocal, l.modeLAN, l.serverField)
		}

		noteBottom := l.note.Y + l.note.H
		statusBottom := l.statusCard.Y + l.statusCard.H
		footerTop := h - d.dip(74)
		bannerBottom := l.openSource.Y + l.openSource.H

		if l.openSource.Y <= noteBottom || l.openSource.Y <= statusBottom {
			t.Fatalf("scale=%.2f openSource banner overlaps body: bannerY=%.2f noteBottom=%.2f statusBottom=%.2f",
				scale, l.openSource.Y, noteBottom, statusBottom)
		}
		if bannerBottom >= footerTop {
			t.Fatalf("scale=%.2f openSource banner overlaps footer: bannerBottom=%.2f footerTop=%.2f",
				scale, bannerBottom, footerTop)
		}
		if l.openSource.X < 0 || l.openSource.X+l.openSource.W > w {
			t.Fatalf("scale=%.2f openSource banner out of horizontal bounds: X=%.2f W=%.2f w=%.2f",
				scale, l.openSource.X, l.openSource.W, w)
		}
		if l.diagnose.X <= l.restore.X+l.restore.W || l.diagnose.X+l.diagnose.W >= l.login.X {
			t.Fatalf("scale=%.2f diagnose button overlaps footer neighbors: restoreEnd=%.2f diag=[%.2f..%.2f] loginX=%.2f",
				scale, l.restore.X+l.restore.W, l.diagnose.X, l.diagnose.X+l.diagnose.W, l.login.X)
		}

		// 「账号密码来源」说明行必须落在密码字段与游戏目录标签之间，
		// 且与服务端组件卡片不重叠——这几块都是后加的，挤在一起会看不清。
		hint := l.credentialHint
		passBottom := l.passwordField.Y + l.passwordField.H
		if hint.Y < passBottom || hint.Y+hint.H > l.gameLabel.Y {
			t.Fatalf("scale=%.2f credentialHint 位置不对: hint=[%.2f..%.2f] passBottom=%.2f gameLabelY=%.2f",
				scale, hint.Y, hint.Y+hint.H, passBottom, l.gameLabel.Y)
		}
		panel := l.serverPanel
		gameBottom := l.gameField.Y + l.gameField.H
		// 没有完整服务端包时，卡片不占位（矩形为零值），此时不该要求它避开内容；
		// 有卡片时才校验它夹在游戏目录与提示槽之间。
		if panel.H > 0 {
			if panel.Y < gameBottom {
				t.Fatalf("scale=%.2f serverPanel 压到游戏目录: panelY=%.2f gameBottom=%.2f",
					scale, panel.Y, gameBottom)
			}
			if panel.Y+panel.H > l.note.Y {
				t.Fatalf("scale=%.2f serverPanel 压到提示槽: panelBottom=%.2f noteY=%.2f",
					scale, panel.Y+panel.H, l.note.Y)
			}
			// 卡片内的三个按钮必须都在卡片内部，且互不重叠。
			for name, r := range map[string]rectF{
				"serverStart": l.serverStart, "serverStop": l.serverStop, "serverRestart": l.serverRestart,
			} {
				if r.X < panel.X || r.X+r.W > panel.X+panel.W || r.Y+r.H > panel.Y+panel.H {
					t.Fatalf("scale=%.2f %s 超出服务端卡片: btn=%+v panel=%+v", scale, name, r, panel)
				}
			}
			if l.serverStart.X+l.serverStart.W > l.serverStop.X {
				t.Fatalf("scale=%.2f 服务端按钮重叠: start=%+v stop=%+v", scale, l.serverStart, l.serverStop)
			}
			if l.serverStop.X+l.serverStop.W > l.serverRestart.X {
				t.Fatalf("scale=%.2f 服务端按钮重叠: stop=%+v restart=%+v", scale, l.serverStop, l.serverRestart)
			}
		} else if l.serverStart != (rectF{}) || l.serverStop != (rectF{}) || l.serverRestart != (rectF{}) {
			t.Fatalf("scale=%.2f 无服务端卡片时不应给出按钮矩形", scale)
		}
	}
}

func TestConfigPathUsesCacheWhenNoSidecar(t *testing.T) {
	exe := t.TempDir()
	cache := t.TempDir()
	wantCache := filepath.Join(cache, "join.json")
	if got := configPathFor(exe, cache); got != wantCache {
		t.Fatalf("无旁注 join.json 时应回退缓存路径: got=%q want=%q", got, wantCache)
	}
	sidecar := filepath.Join(exe, "join.json")
	if err := os.WriteFile(sidecar, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := configPathFor(exe, cache); got != sidecar {
		t.Fatalf("存在旁注 join.json 时应优先读取: got=%q want=%q", got, sidecar)
	}
}

func TestEnsureConfigFileAllowsMissingSingleExe(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "join.json")
	if step := ensureConfigFile(path); step != nil {
		t.Fatalf("单文件模式下缺失 join.json 不应触发还原: %+v", step)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("缺失 join.json 时不应主动创建文件: err=%v", err)
	}
}

func TestPackagedDefaultsDecodesGamePathB64(t *testing.T) {
	orig := packagedGamePathB64
	t.Cleanup(func() { packagedGamePathB64 = orig })

	want := `D:\Games\RussianFishing4\rf4_x64.exe`
	packagedGamePathB64 = base64.StdEncoding.EncodeToString([]byte(want))
	cfg := packagedDefaults()
	if cfg.GamePath != want {
		t.Fatalf("GamePath = %q, want %q", cfg.GamePath, want)
	}
}

func TestDiagnoseViewLayoutNoOverlap(t *testing.T) {
	for _, rowCount := range []int{6, 7} {
		checks := make([]diagCheck, rowCount)
		for i := range checks {
			checks[i] = diagCheck{Key: "k", Title: "项", Level: "ok", Detail: "ok"}
		}
		for _, scale := range []float32{1.0, 1.25} {
			d := &joinDialog{
				scale:       scale,
				diagView:    true,
				diagSummary: &diagnoseSummary{Checks: checks},
			}
			w := d.dip(dialogWidth)
			h := d.dip(dialogHeight)
			l := d.layout(w, h)

			if l.diagSummaryCard.Y <= l.subtitle.Y+l.subtitle.H {
				t.Fatalf("rows=%d scale=%.2f summary card overlaps header", rowCount, scale)
			}
			if l.diagRows[0].Y <= l.diagSummaryCard.Y+l.diagSummaryCard.H {
				t.Fatalf("rows=%d scale=%.2f first diag row overlaps summary card", rowCount, scale)
			}
			for i := 1; i < rowCount; i++ {
				if l.diagRows[i].Y <= l.diagRows[i-1].Y+l.diagRows[i-1].H {
					t.Fatalf("rows=%d scale=%.2f diag row %d overlaps row %d", rowCount, scale, i, i-1)
				}
			}
			footerTop := h - d.dip(74)
			lastBottom := l.diagRows[rowCount-1].Y + l.diagRows[rowCount-1].H
			if lastBottom >= footerTop {
				t.Fatalf("rows=%d scale=%.2f last diag row overlaps footer: lastBottom=%.2f footerTop=%.2f",
					rowCount, scale, lastBottom, footerTop)
			}
			if l.diagBack.X+l.diagBack.W >= l.diagRerun.X ||
				l.diagRerun.X+l.diagRerun.W >= l.diagReport.X ||
				l.diagReport.X+l.diagReport.W >= l.diagFix.X ||
				l.diagFix.X+l.diagFix.W > w {
				t.Fatalf("rows=%d scale=%.2f diagnose footer buttons overlap or overflow", rowCount, scale)
			}
		}
	}
}

func TestSortDiagChecksSeverityOrder(t *testing.T) {
	checks := []diagCheck{
		{Key: "a", Level: "ok"},
		{Key: "b", Level: "warn"},
		{Key: "c", Level: "fail"},
		{Key: "d", Level: "ok"},
		{Key: "e", Level: "warn"},
	}
	sortDiagChecks(checks)
	want := []string{"c", "b", "e", "a", "d"}
	for i, w := range want {
		if checks[i].Key != w {
			t.Fatalf("index %d got %q, want %q (all=%+v)", i, checks[i].Key, w, checks)
		}
	}
}

func TestDiagFixPlanCountAndLocalFixes(t *testing.T) {
	plan := diagFixPlan{FixConfig: true, FixGamePath: true, FixHosts: true}
	if plan.Count() != 3 {
		t.Fatalf("Count() = %d, want 3", plan.Count())
	}

	dir := t.TempDir()
	cfgPath := filepath.Join(dir, "join.json")
	if err := os.WriteFile(cfgPath, []byte("{corrupt"), 0o644); err != nil {
		t.Fatal(err)
	}
	gameExe := filepath.Join(dir, "rf4_x64.exe")
	if err := os.WriteFile(gameExe, []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}

	opts := diagOptions{}
	fixed, failed, updatedGame := executeDiagnoseFixes(diagFixPlan{
		FixConfig:    true,
		ConfigPath:   cfgPath,
		FixGamePath:  true,
		AutoGamePath: gameExe,
	}, &opts)
	if len(failed) != 0 {
		t.Fatalf("local fixes failed unexpectedly: %v", failed)
	}
	if len(fixed) != 2 || updatedGame != dir || opts.GamePathOverride != gameExe {
		t.Fatalf("unexpected fix result: fixed=%v updatedGame=%q override=%q", fixed, updatedGame, opts.GamePathOverride)
	}
	got, _ := loadConfigAt(cfgPath, dir)
	if got.GamePath != gameExe || got.Region != "CN" {
		t.Fatalf("repaired config mismatch: %+v", got)
	}
}

func TestIconFilesExistAndValidHeader(t *testing.T) {
	ico, err := os.ReadFile("icon.ico")
	if err != nil {
		t.Fatalf("读取 icon.ico 失败: %v", err)
	}
	if len(ico) < 22 || ico[0] != 0 || ico[1] != 0 || ico[2] != 1 || ico[3] != 0 {
		t.Fatalf("icon.ico 文件头非法: len=%d", len(ico))
	}
	count := int(ico[4]) | int(ico[5])<<8
	if count < 5 {
		t.Fatalf("icon.ico 分辨率条目不足: count=%d", count)
	}

	syso, err := os.ReadFile("rsrc_windows_amd64.syso")
	if err != nil {
		t.Fatalf("读取 rsrc_windows_amd64.syso 失败: %v", err)
	}
	if len(syso) < 60 || syso[0] != 0x64 || syso[1] != 0x86 {
		t.Fatalf("rsrc_windows_amd64.syso 非有效 AMD64 COFF 头: len=%d", len(syso))
	}
}

func TestDialogInitResultAutoFillsGameDir(t *testing.T) {
	d := newDialogStateForTest(t)
	session := *d.session
	d.session, d.cached, d.infoText = nil, nil, ""
	d.fields[targetGame] = newInputField("", 260)

	autoDir := `E:\SteamLibrary\steamapps\common\RussianFishing4`
	autoExe := filepath.Join(autoDir, "rf4_x64.exe")
	d.initResult = &initTaskResult{
		Resolved:    runtimeConfig{Config: d.base},
		Session:     &session,
		Config:      d.base,
		AutoGameExe: autoExe,
		AutoGameDir: autoDir,
		Message:     "已自动识别游戏目录并载入登录缓存，可直接启动游戏",
	}
	d.applyInitResult()
	if got := d.fields[targetGame].value(); got != autoDir {
		t.Fatalf("自动识别应填充游戏目录: got=%q want=%q", got, autoDir)
	}
	if d.base.GamePath != autoExe || !d.startReady {
		t.Fatalf("自动识别后应更新配置并允许启动: gamePath=%q startReady=%v", d.base.GamePath, d.startReady)
	}

	// 用户已手工输入目录时，后台初始化完成不得覆盖用户输入
	d2 := newDialogStateForTest(t)
	d2.session, d2.cached = nil, nil
	manualDir := `D:\Custom\RF4`
	d2.fields[targetGame] = newInputField(manualDir, 260)
	d2.initResult = &initTaskResult{
		Resolved:    runtimeConfig{Config: d2.base},
		AutoGameExe: autoExe,
		AutoGameDir: autoDir,
	}
	d2.applyInitResult()
	if got := d2.fields[targetGame].value(); got != manualDir {
		t.Fatalf("用户已填写目录时不应被自动识别覆盖: got=%q want=%q", got, manualDir)
	}
}

func TestDialogModeSwitchLocalAndLAN(t *testing.T) {
	d := newDialogStateForTest(t)
	d.connMode = detectConnMode(d.initialServer)
	if d.connMode != connModeLocal {
		t.Fatalf("初始回环地址应识别为本地模式: got=%d", d.connMode)
	}

	d.setConnMode(connModeLAN)
	if d.connMode != connModeLAN || d.fields[targetServer].value() != "" {
		t.Fatalf("切到局域网模式应清空回环地址并等待输入局域网 IP: mode=%d val=%q", d.connMode, d.fields[targetServer].value())
	}
	if !strings.Contains(d.fieldPlaceholder(targetServer), "192.168.") {
		t.Fatalf("局域网模式占位提示应提示内网 IP: %q", d.fieldPlaceholder(targetServer))
	}

	d.setFieldText(targetServer, "192.168.1.88:8443")
	if d.connMode != connModeLAN || d.lastLANServer != "192.168.1.88:8443" {
		t.Fatalf("输入局域网地址应保持局域网模式并记录最近地址: mode=%d last=%q", d.connMode, d.lastLANServer)
	}

	d.setConnMode(connModeLocal)
	if d.connMode != connModeLocal || d.fields[targetServer].value() != "127.0.0.1:8443" {
		t.Fatalf("切回本地模式应填入 127.0.0.1 并保留端口: mode=%d val=%q", d.connMode, d.fields[targetServer].value())
	}

	d.setConnMode(connModeLAN)
	if d.connMode != connModeLAN || d.fields[targetServer].value() != "192.168.1.88:8443" {
		t.Fatalf("再次切回局域网应恢复上次输入的内网地址: mode=%d val=%q", d.connMode, d.fields[targetServer].value())
	}

	d.serverLocked = true
	d.setConnMode(connModeLocal)
	if d.connMode != connModeLAN || d.fields[targetServer].value() != "192.168.1.88:8443" {
		t.Fatalf("锁定服务器地址时不应允许切换模式: mode=%d val=%q", d.connMode, d.fields[targetServer].value())
	}
}

// TestAcceptsPublicHostsInLauncher 钉住「已移除公网地址门禁」。
// 历史上这里会拒绝公网 IP 与域名（禁止连接公网地址）；现在地址只要求非空，
// 能否连通由实际解析与连接结果反馈。空地址仍然必须被拦下。
func TestAcceptsPublicHostsInLauncher(t *testing.T) {
	for _, anyHost := range []string{"8.8.8.8", "47.92.1.1", "play.example.com", "0.0.0.0"} {
		if err := validateLocalOrLANHost(anyHost); err != nil {
			t.Fatalf("validateLocalOrLANHost(%q) 不应再被公网门禁拒绝: err=%v", anyHost, err)
		}
		if _, field, err := collectConfigFrom(config{Port: 443}, true, false, anyHost+":443", "angler", "", false); err != nil {
			t.Fatalf("collectConfigFrom(%q) 不应拦截: field=%d err=%v", anyHost, field, err)
		}
		// planConnection 会做真实 DNS 解析：公网门禁已摘除，但解析不到的域名
		// 仍应报「解析失败」——那是网络事实，不是策略拒绝，两者不能混为一谈。
		if _, err := planConnection(anyHost, 443); err != nil &&
			strings.Contains(err.Error(), "禁止连接公网") {
			t.Fatalf("planConnection(%q) 不应再被公网门禁拦截: err=%v", anyHost, err)
		}
	}

	// 空地址是唯一的硬性拒绝项：没有主机就无从连接。
	// collectConfigFrom 会把空串按「未修改」处理，因此直接测校验函数。
	for _, empty := range []string{"", "   ", " [] "} {
		if err := validateLocalOrLANHost(empty); err == nil {
			t.Fatalf("validateLocalOrLANHost(%q) 应拒绝空地址", empty)
		}
	}

	for _, okHost := range []string{"127.0.0.1", "localhost", "192.168.1.10", "10.0.0.8", "172.16.5.2"} {
		if err := validateLocalOrLANHost(okHost); err != nil {
			t.Fatalf("validateLocalOrLANHost(%q) 应放行本地/局域网地址: err=%v", okHost, err)
		}
		if _, _, err := collectConfigFrom(config{Port: 443}, true, false, okHost+":443", "angler", "", false); err != nil {
			t.Fatalf("collectConfigFrom(%q) 应放行本地/局域网地址: err=%v", okHost, err)
		}
	}
}

func TestDiagnoseDistinguishesLocalAndLANMode(t *testing.T) {
	hasCheck := func(checks []diagCheck, key string) (diagCheck, bool) {
		for _, c := range checks {
			if c.Key == key {
				return c, true
			}
		}
		return diagCheck{}, false
	}

	// 1) 局域网模式且尚未填写局域网 IP 时，不应探测或报错 127.0.0.1:443 / 本机 443 端口
	lanEmpty := collectDiagnose(diagOptions{Mode: connModeLAN, ModeExplicit: true, ServerOverride: ""})
	if lanEmpty.Mode != connModeLAN || lanEmpty.ServerAddr != "" {
		t.Fatalf("局域网未填地址诊断摘要不符: mode=%d serverAddr=%q", lanEmpty.Mode, lanEmpty.ServerAddr)
	}
	if chk, ok := hasCheck(lanEmpty.Checks, "server"); ok {
		t.Fatalf("局域网未填地址时不应检查本地服务端连通: %+v", chk)
	}
	if chk, ok := hasCheck(lanEmpty.Checks, "port443"); ok {
		t.Fatalf("局域网模式不应检查本机 443 端口: %+v", chk)
	}

	// 2) 局域网模式已填写 443 端口内网 IP 时，应检查「局域网服务端」且不出现「本机 443 端口」
	lanWithIP := collectDiagnose(diagOptions{Mode: connModeLAN, ModeExplicit: true, ServerOverride: "192.168.250.250:443"})
	if lanWithIP.Mode != connModeLAN || lanWithIP.ServerAddr != "192.168.250.250:443" {
		t.Fatalf("局域网模式诊断地址不符: mode=%d serverAddr=%q", lanWithIP.Mode, lanWithIP.ServerAddr)
	}
	if chk, ok := hasCheck(lanWithIP.Checks, "port443"); ok {
		t.Fatalf("局域网直连 443 模式不应出现本机 443 端口检查: %+v", chk)
	}
	if chk, ok := hasCheck(lanWithIP.Checks, "server"); !ok || chk.Title != "局域网服务端" || !strings.Contains(chk.Detail, "192.168.250.250:443") {
		t.Fatalf("局域网服务端检查项不符: ok=%v chk=%+v", ok, chk)
	}

	// 3) 本地模式应保留「本地服务端」与「本机 443 端口」检查
	localDiag := collectDiagnose(diagOptions{Mode: connModeLocal, ModeExplicit: true, ServerOverride: "127.0.0.1:443"})
	if localDiag.Mode != connModeLocal {
		t.Fatalf("本地模式诊断标识不符: mode=%d", localDiag.Mode)
	}
	if chk, ok := hasCheck(localDiag.Checks, "server"); !ok || chk.Title != "本地服务端" {
		t.Fatalf("本地模式缺少本地服务端检查: ok=%v chk=%+v", ok, chk)
	}
	if _, ok := hasCheck(localDiag.Checks, "port443"); !ok {
		t.Fatalf("本地模式应检查本机 443 端口")
	}
}

func TestSelectWritableCacheDirFallsBackWhenPrimaryBlocked(t *testing.T) {
	base := t.TempDir()
	fakeExe := filepath.Join(base, "exe")
	fakeLocalAppData := filepath.Join(base, "localappdata")
	fakeTemp := filepath.Join(base, "temp")
	if err := os.MkdirAll(fakeLocalAppData, 0o755); err != nil {
		t.Fatal(err)
	}
	// 用同名普通文件占住默认 rf4-join 目录路径，模拟主缓存目录不可写
	blockedPrimary := filepath.Join(fakeLocalAppData, "rf4-join")
	if err := os.WriteFile(blockedPrimary, []byte("blocked"), 0o644); err != nil {
		t.Fatal(err)
	}

	selected, primary, primaryErr, writable := selectWritableCacheDir(fakeExe, fakeLocalAppData, fakeTemp)
	wantFallback := filepath.Join(fakeLocalAppData, "rf4-join-user")
	if !writable || primaryErr == nil {
		t.Fatalf("主缓存目录被阻塞时应探测失败并成功回退: writable=%v primaryErr=%v", writable, primaryErr)
	}
	if primary != blockedPrimary || selected != wantFallback {
		t.Fatalf("缓存回退目录不符: selected=%q want=%q primary=%q", selected, wantFallback, primary)
	}

	t.Setenv("LOCALAPPDATA", fakeLocalAppData)
	t.Setenv("TEMP", fakeTemp)
	written, err := writeRuntimeFileWithFallback("test.crt", []byte("CERTDATA"), filepath.Join(blockedPrimary, "test.crt"))
	if err != nil {
		t.Fatalf("主路径不可写时应自动写入回退路径: err=%v", err)
	}
	wantWritten := filepath.Join(wantFallback, "test.crt")
	if written != wantWritten {
		t.Fatalf("写入路径不符: got=%q want=%q", written, wantWritten)
	}
}

func TestApplyDiagnoseFixRecordsFailuresInReport(t *testing.T) {
	dir := t.TempDir()
	missingCert := filepath.Join(dir, "missing.crt")
	res := applyDiagnoseFix(diagFixPlan{
		FixCert:    true,
		CertConfig: config{Cert: missingCert},
	}, diagOptions{
		Mode:         connModeLAN,
		ModeExplicit: true,
	})
	if len(res.Failed) == 0 {
		t.Fatalf("缺少证书时一键修复应记录失败")
	}
	if !strings.Contains(res.Refreshed.Report, "一键修复失败:") || !strings.Contains(res.Refreshed.Report, "安装 HTTPS 证书失败") {
		t.Fatalf("诊断报告未记录修复失败详情:\n%s", res.Refreshed.Report)
	}
	if res.Refreshed.ReportPath != "" {
		diskReport, err := os.ReadFile(res.Refreshed.ReportPath)
		if err != nil {
			t.Fatalf("读取磁盘诊断报告失败: %v", err)
		}
		if !strings.Contains(string(diskReport), "一键修复失败:") || !strings.Contains(string(diskReport), "安装 HTTPS 证书失败") {
			t.Fatalf("落盘诊断报告未包含修复失败详情:\n%s", string(diskReport))
		}
	}
}

func TestDecodeConsoleOutputHandlesGBKAndUTF8(t *testing.T) {
	if got := decodeConsoleOutput([]byte("受信任的根证书颁发机构\r\n")); got != "受信任的根证书颁发机构" {
		t.Fatalf("UTF-8 解码被破坏: got=%q", got)
	}
	// CP936 (GBK): "拒绝访问"
	gbkBytes := []byte{0xBE, 0xDC, 0xBE, 0xF8, 0xB7, 0xC3, 0xCE, 0xCA, 0x0D, 0x0A}
	got := decodeConsoleOutput(gbkBytes)
	if got == "" || !utf8.ValidString(got) {
		t.Fatalf("非 UTF-8 控制台字节解码结果必须是有效 UTF-8: got=%q", got)
	}
}

func TestWriteGameSessionClearsReadOnlyAndApplySessionGuardsTarget(t *testing.T) {
	appData := t.TempDir()
	t.Setenv("APPDATA", appData)

	sessionPath := gameSessionPath("CN", appData)
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sessionPath, []byte(`{"login":"old","language":"zh"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	p16, err := windows.UTF16PtrFromString(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetFileAttributes(p16, windows.FILE_ATTRIBUTE_READONLY); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		clearFileReadOnly(sessionPath)
	})

	now := time.Now()
	sess := launcherSession{
		Login:      "angler",
		Logintoken: "new-token-123",
		ExpiresAt:  now.Add(time.Hour).Unix(),
	}
	if err := writeGameSession("CN", sess, now); err != nil {
		t.Fatalf("只读 Session.dat 应自动清属性并写入成功: %v", err)
	}
	written, err := os.ReadFile(sessionPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), `"login": "angler"`) || !strings.Contains(string(written), `"new-token-123"`) || !strings.Contains(string(written), `"language": "zh"`) {
		t.Fatalf("Session.dat 更新后内容不符:\n%s", string(written))
	}

	// 内容完全一致时应走快速跳过路径，即使文件再次被设为只读也无需改写或触发提权
	if err := windows.SetFileAttributes(p16, windows.FILE_ATTRIBUTE_READONLY); err != nil {
		t.Fatal(err)
	}
	if err := writeGameSession("CN", sess, now); err != nil {
		t.Fatalf("内容一致时 writeGameSession 应直接返回 nil: %v", err)
	}
	clearFileReadOnly(sessionPath)

	if !isAllowedSessionTarget(sessionPath) {
		t.Fatalf("应放行 CN Session.dat 路径: %s", sessionPath)
	}
	if !isAllowedSessionTarget(gameSessionPath("EN", appData)) {
		t.Fatalf("应放行 Steam Session.dat 路径")
	}
	for _, bad := range []string{`C:\Windows\System32\drivers\etc\hosts`, `C:\Temp\Session.dat`} {
		if isAllowedSessionTarget(bad) {
			t.Fatalf("不应允许写入非游戏会话路径: %s", bad)
		}
	}

	staging := filepath.Join(t.TempDir(), "staging.dat")
	if err := os.WriteFile(staging, []byte(`{"login":"stage"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := windows.SetFileAttributes(p16, windows.FILE_ATTRIBUTE_READONLY); err != nil {
		t.Fatal(err)
	}
	if err := applyGameSessionFile(sessionPath, staging); err != nil {
		t.Fatalf("applyGameSessionFile 应清只读并写入成功: %v", err)
	}
	if _, err := os.Stat(staging); !os.IsNotExist(err) {
		t.Fatalf("applyGameSessionFile 成功后应删除临时 staging 文件: err=%v", err)
	}
}

func TestMonitorGameStartupAndExitHint(t *testing.T) {
	exitErr := exec.Command("cmd.exe", "/c", "exit 7").Run()
	ch1 := make(chan error, 1)
	ch1 <- exitErr
	exited, code, handoff := monitorGameStartup(nil, ch1, time.Second, func() bool { return false })
	if !exited || code != 7 || handoff {
		t.Fatalf("立即以 exit 7 退出判定不符: exited=%v code=%d handoff=%v", exited, code, handoff)
	}

	ch2 := make(chan error, 1)
	ch2 <- nil
	exited, code, handoff = monitorGameStartup(nil, ch2, time.Second, func() bool { return true })
	if !exited || code != 0 || !handoff {
		t.Fatalf("退出码 0 且检测到新进程接管时应判定为 handoff: exited=%v code=%d handoff=%v", exited, code, handoff)
	}

	ch3 := make(chan error, 1)
	exited, _, _ = monitorGameStartup(nil, ch3, 30*time.Millisecond, func() bool { return false })
	if exited {
		t.Fatalf("超时窗口内未退出应判定为正常运行")
	}

	profile := t.TempDir()
	logPath := filepath.Join(profile, "AppData", "LocalLow", "RussianFishingLLC", "RussianFishing4CN", "Player.log")
	if err := os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(logPath, []byte("line1\n\nline2\nSteamAPI_Init failed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gotPath, gotTail := readRecentUnityPlayerLog(profile, time.Now(), 2)
	if gotPath != logPath || gotTail != "line2\nSteamAPI_Init failed" {
		t.Fatalf("readRecentUnityPlayerLog 不符: path=%q tail=%q", gotPath, gotTail)
	}

	hint := formatGameExitHint(`E:\SteamLibrary\steamapps\common\RussianFishing4\rf4_x64.exe`, 0, false, gotPath, gotTail)
	if !strings.Contains(hint, "Steam 客户端") || !strings.Contains(hint, "SteamAPI_Init failed") {
		t.Fatalf("exit hint 缺少关键信息:\n%s", hint)
	}
}

func TestLoginRejectDoesNotFallbackToCacheAndInitRevokedClearsSession(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	certPEM := []byte("dialog-test-certificate")
	sum := sha256.Sum256(certPEM)
	cfg := config{
		Host:    "127.0.0.1",
		Port:    443,
		Server:  "127.0.0.1:443",
		Account: "angler",
		certPEM: certPEM,
	}
	session := launcherSession{
		Version:    1,
		Server:     canonicalServer(cfg.Host, cfg.Port),
		Login:      "angler",
		Userid:     1001001,
		Token:      "tok-1",
		Logintoken: "ltok-1",
		ExpiresAt:  time.Now().Add(time.Hour).Unix(),
		CertSHA256: hex.EncodeToString(sum[:]),
	}
	if err := saveLoginSession(loginCachePath(), session); err != nil {
		t.Fatalf("saveLoginSession failed: %v", err)
	}

	resolved := runtimeConfig{Config: cfg}
	baseRes := loginTaskResult{Resolved: resolved, Canonical: "127.0.0.1:443", Field: targetNone}
	loginRes := completeLoginAttempt(
		baseRes, cfg, "angler", "wrong-pass", resolved, nil,
		func(config, string, string) (config, launcherSession, string, error) {
			return config{}, launcherSession{}, "", fmt.Errorf("%w: invalid credentials", errInvalidCredentials)
		},
		func(config, launcherSession) error { return nil },
	)
	if !strings.Contains(loginRes.Err, "账号或密码错误") || loginRes.Field != targetPassword || loginRes.Cached != nil {
		t.Fatalf("密码错误时不应回退本地缓存: %+v", loginRes)
	}
	if _, err := os.Stat(loginCachePath()); !os.IsNotExist(err) {
		t.Fatalf("密码被拒绝后应删除失效登录缓存: err=%v", err)
	}

	if err := saveLoginSession(loginCachePath(), session); err != nil {
		t.Fatalf("saveLoginSession(2) failed: %v", err)
	}
	sessPtr, _, initMsg, revoked := evaluateInitSession(cfg, "angler", time.Now(), func(config, launcherSession) error {
		return errSessionRevoked
	})
	if sessPtr != nil || !revoked || initMsg != errSessionRevoked.Error() {
		t.Fatalf("服务端已吊销会话时初始化不应加载缓存: sess=%v revoked=%v msg=%q", sessPtr, revoked, initMsg)
	}
	if _, err := os.Stat(loginCachePath()); !os.IsNotExist(err) {
		t.Fatalf("初始化发现会话失效后应清理登录缓存: err=%v", err)
	}

	d := newDialogStateForTest(t)
	d.session, d.cached = nil, nil
	d.initResult = &initTaskResult{
		Resolved:    runtimeConfig{Config: d.base},
		Login:       "angler",
		Message:     initMsg,
		AuthRevoked: true,
	}
	d.applyInitResult()
	if d.session != nil || d.startReady || d.errField != targetPassword || d.errText != errSessionRevoked.Error() {
		t.Fatalf("applyInitResult 未正确清除已失效会话: sess=%v startReady=%v field=%d err=%q",
			d.session, d.startReady, d.errField, d.errText)
	}

	if err := saveLoginSession(loginCachePath(), session); err != nil {
		t.Fatalf("saveLoginSession(3) failed: %v", err)
	}
	if err := evaluateStartSession(session, cfg, "angler", time.Now(), func(config, launcherSession) error {
		return errors.New("dial timeout")
	}); err != nil {
		t.Fatalf("临时离线不应拦截未失效缓存启动: %v", err)
	}
	if err := evaluateStartSession(session, cfg, "angler", time.Now(), func(config, launcherSession) error {
		return errSessionRevoked
	}); !errors.Is(err, errSessionRevoked) {
		t.Fatalf("启动校验命中已吊销会话应返回 errSessionRevoked: %v", err)
	}
	if _, err := os.Stat(loginCachePath()); !os.IsNotExist(err) {
		t.Fatalf("启动校验发现会话失效后应删除登录缓存: err=%v", err)
	}
}
