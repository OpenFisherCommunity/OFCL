//go:build windows

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRewriteHostsReplacesActiveRF4Lines(t *testing.T) {
	input := strings.Join([]string{
		"# header",
		"10.0.0.2 api.rf4game.ru",
		"10.0.0.2 api.rf4game.com",
		"192.168.1.10 nas.local",
		"# rf4s-local 127.0.0.1 api.rf4game.ru",
		"",
	}, "\r\n")

	out := rewriteHosts(input, "127.0.0.1")
	if strings.Contains(out, "10.0.0.2") {
		t.Fatalf("旧地址未移除:\n%s", out)
	}
	if !strings.Contains(out, "127.0.0.1 api.rf4game.ru") || !strings.Contains(out, "127.0.0.1 api.rf4game.com") {
		t.Fatalf("新地址未写入:\n%s", out)
	}
	if !strings.Contains(out, "192.168.1.10 nas.local") {
		t.Fatalf("无关条目被破坏:\n%s", out)
	}
	if !strings.Contains(out, "# rf4s-local") {
		t.Fatalf("注释行被破坏:\n%s", out)
	}
}

func TestRewriteHostsDoesNotDuplicate(t *testing.T) {
	out := rewriteHosts("127.0.0.1 api.rf4game.ru\r\n127.0.0.1 api.rf4game.com\r\n", "127.0.0.1")
	if strings.Count(out, "127.0.0.1 api.rf4game.ru") != 1 {
		t.Fatalf("重复写入:\n%s", out)
	}
	if strings.Count(out, "127.0.0.1 api.rf4game.com") != 1 {
		t.Fatalf("重复写入:\n%s", out)
	}
}

func TestRestoreHostsRemovesLocalMapping(t *testing.T) {
	input := strings.Join([]string{
		"# header",
		"127.0.0.1 api.rf4game.ru",
		"10.0.0.2 api.rf4game.com",
		"192.168.1.10 nas.local",
		"# RF4 local server",
		"# rf4s-local 127.0.0.1 api.rf4game.ru",
		"",
	}, "\r\n")

	out := restoreHostsText(input)
	if hostsNeedsRestore(out) {
		t.Fatalf("还原后仍有生效的 RF4 映射:\n%s", out)
	}
	if !strings.Contains(out, "192.168.1.10 nas.local") {
		t.Fatalf("无关条目被破坏:\n%s", out)
	}
	if !strings.Contains(out, "# rf4s-local 127.0.0.1 api.rf4game.ru") {
		t.Fatalf("注释行被破坏:\n%s", out)
	}
	if strings.Contains(out, "# RF4 local server") {
		t.Fatalf("本地服标记未移除:\n%s", out)
	}
	if again := restoreHostsText(out); again != out {
		t.Fatalf("重复还原结果不一致:\n%q\n%q", out, again)
	}
}

func TestHostsNeedsRestoreDetectsJoinedHosts(t *testing.T) {
	if hostsNeedsRestore("# header\r\n192.168.1.10 nas.local\r\n") {
		t.Fatal("没有 RF4 映射时不应判定为需要还原")
	}
	joined := rewriteHosts("127.0.0.1 localhost\r\n", "127.0.0.1")
	if !hostsNeedsRestore(joined) {
		t.Fatalf("加入流程写入的 hosts 应判定为需要还原:\n%s", joined)
	}
}

func TestConnectionPlan(t *testing.T) {
	localIP := net.ParseIP("192.168.1.20")
	cases := []struct {
		name      string
		ip        string
		port      int
		wantProxy bool
		wantHosts string
	}{
		{name: "本机 443 直连", ip: "127.0.0.1", port: 443, wantHosts: "127.0.0.1"},
		{name: "本机回环 443 直连", ip: "::1", port: 443, wantHosts: "::1"},
		{name: "本机网卡 443 直连", ip: "192.168.1.20", port: 443, wantHosts: "192.168.1.20"},
		{name: "本机 8443 反代", ip: "127.0.0.1", port: 8443, wantProxy: true, wantHosts: "127.0.0.1"},
		{name: "远端 443 直连", ip: "203.0.113.10", port: 443, wantHosts: "203.0.113.10"},
		{name: "远端 8443 反代", ip: "203.0.113.10", port: 8443, wantProxy: true, wantHosts: "127.0.0.1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			plan := connectionPlanForIP(net.ParseIP(tc.ip), tc.port, []net.IP{localIP})
			if plan.UseProxy != tc.wantProxy || plan.HostsIP != tc.wantHosts {
				t.Fatalf("连接计划不符: %+v", plan)
			}
			if tc.wantProxy && plan.ProxyHost != tc.ip {
				t.Fatalf("反代目标不符: %+v", plan)
			}
		})
	}
}

func TestNormalizeGamePath(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "rf4_x64.exe")
	if err := os.WriteFile(exe, []byte("exe"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := normalizeGamePath(dir); err != nil || got != exe {
		t.Fatalf("目录应规范化为游戏程序: got=%q err=%v", got, err)
	}
	if got, err := normalizeGamePath(exe); err != nil || got != exe {
		t.Fatalf("直接填写 exe 应保持原样: got=%q err=%v", got, err)
	}
	if _, err := normalizeGamePath(""); err == nil {
		t.Fatal("空目录应报错")
	}
	if _, err := normalizeGamePath(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("不存在的目录应报错")
	}
}

func TestSteamAPI64LaunchGuard(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "rf4_x64.exe")
	dll := filepath.Join(dir, "steam_api64.dll")
	for _, path := range []string{exe, dll} {
		if err := os.WriteFile(path, []byte("stub"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, input := range []string{dir, exe} {
		res := executeGameLaunch(launchRequest{ServerText: "127.0.0.1:443", GameText: input})
		if res.Launched || res.InvalidSession || res.Field != targetGame || res.PopupErr != res.Err || !strings.Contains(res.PopupErr, dll) {
			t.Fatalf("启动未被正确拦截: %q, %q", res.Err, res.PopupErr)
		}
	}
	if b, err := os.ReadFile(dll); err != nil || string(b) != "stub" {
		t.Fatal("启动检查不应修改 DLL")
	}
	if err := os.Rename(dll, dll+".bak"); err != nil {
		t.Fatal(err)
	}
	if warning := steamAPI64LaunchWarning(exe); warning != "" {
		t.Fatalf("移走 DLL 后仍被拦截: %s", warning)
	}
}

func TestInspectHostsDetectsReplacedEntries(t *testing.T) {
	input := strings.Join([]string{
		"# header",
		"10.0.0.2 api.rf4game.ru",
		"10.0.0.3 api.rf4game.com",
		"192.168.1.10 nas.local",
	}, "\r\n")
	ok, notes := inspectHosts(input, "127.0.0.1")
	if ok || len(notes) != 2 {
		t.Fatalf("应识别出两条错误映射，ok=%v notes=%v", ok, notes)
	}
	if ok, _ := inspectHosts(rewriteHosts(input, "127.0.0.1"), "127.0.0.1"); !ok {
		t.Fatal("还原后 hosts 应通过校验")
	}
}

func TestInspectHostsDetectsDuplicateAndMissing(t *testing.T) {
	dup := "127.0.0.1 api.rf4game.ru\r\n10.0.0.2 api.rf4game.ru\r\n127.0.0.1 api.rf4game.com\r\n"
	if ok, notes := inspectHosts(dup, "127.0.0.1"); ok || len(notes) == 0 {
		t.Fatalf("重复映射应被识别，ok=%v notes=%v", ok, notes)
	}
	if ok, notes := inspectHosts("127.0.0.1 api.rf4game.ru\r\n", "127.0.0.1"); ok || len(notes) == 0 {
		t.Fatalf("缺失 api.rf4game.com 应被识别，ok=%v notes=%v", ok, notes)
	}
	if ok, notes := inspectHosts("127.0.0.1 api.rf4game.ru # 注释\r\n127.0.0.1 api.rf4game.com\r\n", "127.0.0.1"); !ok {
		t.Fatalf("带行内注释应通过，notes=%v", notes)
	}
}

func TestEnsureConfigFileRestoresCorruptJSON(t *testing.T) {
	dir := t.TempDir()
	path := dir + string(os.PathSeparator) + "join.json"
	if err := os.WriteFile(path, []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	step := ensureConfigFile(path)
	if step == nil || step.State != "repaired" {
		t.Fatalf("损坏配置应触发还原，step=%+v", step)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg config
	if err := json.Unmarshal(b, &cfg); err != nil {
		t.Fatalf("还原后的配置无法解析: %v", err)
	}
	if cfg.Cert == "" {
		t.Fatalf("还原内容不完整: %+v", cfg)
	}
	if loaded, _ := loadConfigAt(path, dir); loaded.Region != packagedDefaults().Region {
		t.Fatalf("还原后区域不匹配默认系统区域: got=%q want=%q", loaded.Region, packagedDefaults().Region)
	}
}

func TestEnsureConfigFileKeepsValidJSON(t *testing.T) {
	dir := t.TempDir()
	path := dir + string(os.PathSeparator) + "join.json"
	body := `{"host":"192.0.2.10","port":443,"cert":"server.crt","region":"CN"}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if step := ensureConfigFile(path); step != nil {
		t.Fatalf("合法配置不应被改写: %+v", step)
	}
}

func TestEnsureConfigFileToleratesBOM(t *testing.T) {
	dir := t.TempDir()
	path := dir + string(os.PathSeparator) + "join.json"
	body := "\ufeff" + `{"host":"192.0.2.10","port":443,"cert":"server.crt","region":"CN"}`
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if step := ensureConfigFile(path); step != nil {
		t.Fatalf("仅 BOM 不应触发还原: %+v", step)
	}
}

func TestValidateConfigContent(t *testing.T) {
	good := config{Cert: "server.crt", Region: "CN"}
	if issue := validateConfigContent(good); issue != "" {
		t.Fatalf("合法配置被拒绝: %s", issue)
	}
	bad := []config{
		{Cert: "server.crt", Region: "CHN"},
		{Cert: "", Region: "CN"},
	}
	for i, cfg := range bad {
		if validateConfigContent(cfg) == "" {
			t.Fatalf("第 %d 个非法配置被接受: %+v", i, cfg)
		}
	}
}

func testSHA(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestCheckClientDLLRestoresPatchedClient(t *testing.T) {
	gameDir := t.TempDir()
	pristine := []byte("ORIGINAL-GAMEASSEMBLY")
	patched := []byte("PATCHED rf4-4.0.25034-lan-v146-required-launcher")
	if err := os.MkdirAll(filepath.Join(gameDir, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gameDir, "server", "GameAssembly.dll"), pristine, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gameDir, "GameAssembly.dll"), patched, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(gameDir, ".rf4-local"), 0o755); err != nil {
		t.Fatal(err)
	}
	state := fmt.Sprintf(`{"original":%q,"current":%q,"version":"rf4-4.0.25034-lan-v146-required-launcher","monitorAuthPort":50188}`,
		testSHA(pristine), testSHA(patched))
	if err := os.WriteFile(filepath.Join(gameDir, ".rf4-local", "state.json"), []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}

	step, err := checkClientDLL(filepath.Join(gameDir, "rf4_x64.exe"), true)
	if err != nil {
		t.Fatal(err)
	}
	if step == nil || step.State != "repaired" {
		t.Fatalf("应识别并还原补丁版，step=%+v", step)
	}
	got, err := os.ReadFile(filepath.Join(gameDir, "GameAssembly.dll"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, pristine) {
		t.Fatal("未还原为原始 DLL")
	}
	backups, _ := filepath.Glob(filepath.Join(gameDir, ".rf4-local", "GameAssembly.dll.patched-*"))
	if len(backups) != 1 {
		t.Fatalf("应保留一份补丁版备份，got=%v", backups)
	}
	saved, _ := os.ReadFile(backups[0])
	if !bytes.Equal(saved, patched) {
		t.Fatal("补丁版备份内容不一致")
	}
}

func TestCheckClientDLLKeepsOriginalClient(t *testing.T) {
	gameDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(gameDir, "GameAssembly.dll"), []byte("ORIGINAL-GAMEASSEMBLY"), 0o644); err != nil {
		t.Fatal(err)
	}
	step, err := checkClientDLL(filepath.Join(gameDir, "rf4_x64.exe"), true)
	if err != nil || step != nil {
		t.Fatalf("原始客户端不应改动，step=%+v err=%v", step, err)
	}
}

func TestCheckClientDLLDetectsMarkerWithoutState(t *testing.T) {
	gameDir := t.TempDir()
	patched := []byte("xx rf4-4.0.25034-lan-v146-required-launcher yy")
	if err := os.WriteFile(filepath.Join(gameDir, "GameAssembly.dll"), patched, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(gameDir, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gameDir, "server", "GameAssembly.dll"), []byte("ORIGINAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	step, err := checkClientDLL(filepath.Join(gameDir, "rf4_x64.exe"), true)
	if err != nil {
		t.Fatal(err)
	}
	if step == nil || step.State != "repaired" {
		t.Fatalf("无 state.json 时应按版本标记识别，step=%+v", step)
	}
}

func TestCheckClientDLLDryRunDoesNotModify(t *testing.T) {
	gameDir := t.TempDir()
	patched := []byte("PATCHED rf4-4.0.25034-lan-v146-required-launcher")
	if err := os.WriteFile(filepath.Join(gameDir, "GameAssembly.dll"), patched, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(gameDir, "server"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gameDir, "server", "GameAssembly.dll"), []byte("ORIGINAL"), 0o644); err != nil {
		t.Fatal(err)
	}
	step, err := checkClientDLL(filepath.Join(gameDir, "rf4_x64.exe"), false)
	if err != nil || step == nil {
		t.Fatalf("dry-run 应识别补丁版，step=%+v err=%v", step, err)
	}
	got, _ := os.ReadFile(filepath.Join(gameDir, "GameAssembly.dll"))
	if !bytes.Equal(got, patched) {
		t.Fatal("dry-run 不应修改文件")
	}
}

func TestCheckClientDLLMissingPristine(t *testing.T) {
	gameDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(gameDir, "GameAssembly.dll"), []byte("PATCHED required-launcher"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := checkClientDLL(filepath.Join(gameDir, "rf4_x64.exe"), true); err == nil {
		t.Fatal("缺少原始副本时应报错")
	}
}

func TestLoginProxyForwardsRequests(t *testing.T) {
	var gotHost, gotPath, gotBody, gotScheme string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotHost, gotPath, gotBody = r.Host, r.URL.Path, string(b)
		gotScheme = r.Header.Get("X-RF4-Client-Scheme")
		_, _ = w.Write([]byte("ok"))
	}))
	defer upstream.Close()
	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}

	front := httptest.NewServer(newLoginProxyHandler(u, http.DefaultTransport))
	defer front.Close()

	req, err := http.NewRequest(http.MethodPost, front.URL+"/api/login", bytes.NewReader([]byte(`{"user":"p"}`)))
	if err != nil {
		t.Fatal(err)
	}
	req.Host = "api.rf4game.ru"
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if string(body) != "ok" {
		t.Fatalf("响应不一致: %q", body)
	}
	if gotHost != "api.rf4game.ru" || gotPath != "/api/login" || gotBody != `{"user":"p"}` {
		t.Fatalf("转发不一致: host=%q path=%q body=%q", gotHost, gotPath, gotBody)
	}
	if gotScheme != "http" {
		t.Fatalf("明文客户端应标记为 http，得到 %q", gotScheme)
	}
}

func newDialogStateForTest(t *testing.T) *joinDialog {
	t.Helper()
	certPEM := []byte("dialog-test-certificate")
	sum := sha256.Sum256(certPEM)
	session := launcherSession{
		Version:    1,
		Server:     canonicalServer("127.0.0.1", 443),
		Login:      "angler",
		Userid:     1001001,
		Token:      "session-token",
		Logintoken: "login-token",
		ExpiresAt:  time.Now().Add(time.Hour).Unix(),
		CertSHA256: hex.EncodeToString(sum[:]),
	}
	cfg := config{
		Host: "127.0.0.1", Port: 443, Server: session.Server, Account: session.Login,
		Cert: "server.crt", Region: "CN", certPEM: certPEM,
	}
	d := &joinDialog{
		focus: targetAccount, errField: targetNone, pressBtn: targetNone, dragField: targetNone,
		animTimer: true, base: cfg, local: cfg, initialServer: session.Server,
		result: runtimeConfig{Config: cfg},
	}
	d.fields[targetServer] = newInputField(session.Server, 260)
	d.fields[targetAccount] = newInputField(session.Login, 128)
	d.fields[targetPassword] = newSecretInputField("secret", 256)
	d.fields[targetGame] = newInputField(`C:\Games\RF4`, 260)
	d.session, d.cached = &session, &session
	return d
}

func TestLogfAsyncDoesNotWaitForLogMutex(t *testing.T) {
	logMu.Lock()
	done := make(chan struct{})
	go func() {
		logfAsync("UI 日志非阻塞测试")
		close(done)
	}()
	select {
	case <-done:
		logMu.Unlock()
	case <-time.After(time.Second):
		logMu.Unlock()
		t.Fatal("UI 日志不应等待同步日志锁")
	}
}

func TestDialogCanStartDoesNotReadCertificateFile(t *testing.T) {
	d := newDialogStateForTest(t)
	d.result.Config.certPEM = nil
	d.result.Config.Cert = filepath.Join(t.TempDir(), "missing.crt")
	if !d.canStart() {
		t.Fatal("窗口启动按钮不应依赖证书文件读取，完整校验应在后台执行")
	}
}

func TestInputFieldMasksSecretText(t *testing.T) {
	field := newSecretInputField("s3cret", 256)
	if got := field.displayValue(); got != "••••••" {
		t.Fatalf("密码遮罩不符: %q", got)
	}
	if got := field.value(); got != "s3cret" {
		t.Fatalf("遮罩不应改变原值: %q", got)
	}
}

func TestDialogSetFieldTextPreservesSecretAndLimit(t *testing.T) {
	d := newDialogStateForTest(t)
	d.fields[targetPassword] = newSecretInputField("old", 17)
	d.setFieldText(targetPassword, "new-secret")
	field := d.fields[targetPassword]
	if !field.secret || field.maxLen != 17 || field.value() != "new-secret" {
		t.Fatalf("密码框属性未保留: %+v", field)
	}
	if field.caret != len(field.text) || field.anchor != field.caret {
		t.Fatalf("替换文本后光标位置不正确: caret=%d anchor=%d", field.caret, field.anchor)
	}
}

func TestDialogCanStartRequiresMatchingSession(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*joinDialog)
		want   bool
	}{
		{name: "有效缓存", want: true},
		// 「从未登录」现在可点：点一下会先登录、成功后再自动启动。
		{name: "尚未登录但账号密码齐全", mutate: func(d *joinDialog) { d.session = nil }, want: true},
		{name: "尚未登录且密码为空", mutate: func(d *joinDialog) {
			d.session = nil
			d.fields[targetPassword] = newSecretInputField("", 256)
		}},
		{name: "会话已失效", mutate: func(d *joinDialog) { d.session = nil; d.authRevoked = true }},
		{name: "登录中", mutate: func(d *joinDialog) { d.loginBusy = true }},
		{name: "还原中", mutate: func(d *joinDialog) { d.restoring = true }},
		{name: "缺少游戏目录", mutate: func(d *joinDialog) { d.fields[targetGame] = newInputField("", 260) }},
		{name: "令牌过期", mutate: func(d *joinDialog) { d.session.ExpiresAt = time.Now().Add(-time.Second).Unix() }},
		{name: "服务器变化", mutate: func(d *joinDialog) { d.fields[targetServer] = newInputField("127.0.0.1:8443", 260) }},
		{name: "账号变化", mutate: func(d *joinDialog) { d.fields[targetAccount] = newInputField("other", 128) }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d := newDialogStateForTest(t)
			if tc.mutate != nil {
				tc.mutate(d)
			}
			if got := d.canStart(); got != tc.want {
				t.Fatalf("canStart=%v，期望 %v", got, tc.want)
			}
		})
	}
}

func TestDialogFieldChangesInvalidateSession(t *testing.T) {
	d := newDialogStateForTest(t)
	d.setFieldText(targetServer, "127.0.0.1:8443")
	if d.session != nil || d.cached != nil || d.cacheFallback {
		t.Fatal("服务器变化后旧登录会话仍可用")
	}

	d = newDialogStateForTest(t)
	d.setFieldText(targetAccount, "other")
	if d.session != nil || d.cached != nil || d.cacheFallback {
		t.Fatal("账号变化后旧登录会话仍可用")
	}
}

func TestDialogServerDirtyTracksActualEdits(t *testing.T) {
	d := newDialogStateForTest(t)
	d.setFieldText(targetServer, d.initialServer)
	if d.serverDirty {
		t.Fatal("恢复初始地址不应记为用户覆盖")
	}
	d.setFieldText(targetServer, "127.0.0.1:8443")
	if !d.serverDirty {
		t.Fatal("真实编辑应记为用户覆盖")
	}
	d.setFieldText(targetServer, d.initialServer)
	if d.serverDirty {
		t.Fatal("改回初始地址后应清除用户覆盖")
	}

	d.serverLocked = true
	d.setFieldText(targetServer, "192.0.2.10:443")
	if d.fieldEditable(targetServer) || d.serverDirty {
		t.Fatal("命令行或环境变量锁定时不应记录 UI 覆盖")
	}
}

func TestDialogStartReadyTracksInputChanges(t *testing.T) {
	d := newDialogStateForTest(t)
	d.refreshStartReady()
	if !d.startReady {
		t.Fatal("有效缓存应允许启动")
	}
	d.setFieldText(targetGame, "")
	if d.startReady {
		t.Fatal("缺少游戏目录时不应允许启动")
	}
	d.setFieldText(targetGame, `C:\Games\RF4`)
	if !d.startReady {
		t.Fatal("补回游戏目录后应恢复启动")
	}
	d.restoring = true
	d.refreshStartReady()
	if d.startReady {
		t.Fatal("还原期间不应允许启动")
	}
	d.restoring = false
	d.loginBusy = true
	d.refreshStartReady()
	if d.startReady {
		t.Fatal("登录期间不应允许启动")
	}
}

func TestDialogInitResultSkippedWhenSessionExists(t *testing.T) {
	d := newDialogStateForTest(t)
	session := *d.session
	cfg := d.base
	d.initResult = &initTaskResult{
		Resolved: runtimeConfig{Config: cfg},
		Session:  &session,
		Config:   cfg,
		Message:  "已载入有效期内的本地登录缓存，确认游戏目录后可主动启动",
	}
	d.applyInitResult()
	if d.infoText != "" {
		t.Fatalf("已有登录会话时后台初始化不应覆盖状态: %q", d.infoText)
	}
}

func TestDialogInitResultLoadsCachedSession(t *testing.T) {
	d := newDialogStateForTest(t)
	session := *d.session
	d.session, d.cached, d.infoText = nil, nil, ""
	d.fields[targetAccount] = newInputField("", 128)
	d.initResult = &initTaskResult{
		Resolved: runtimeConfig{Config: d.base},
		Session:  &session,
		Config:   d.base,
		Login:    "angler",
		Message:  "已载入有效期内的本地登录缓存，确认游戏目录后可主动启动",
	}
	d.applyInitResult()
	if d.session == nil || !d.startReady {
		t.Fatalf("后台初始化应载入缓存并允许启动: session=%v startReady=%v", d.session != nil, d.startReady)
	}
	if got := d.fields[targetAccount].value(); got != "angler" {
		t.Fatalf("空账号框应回填缓存登录名，得到 %q", got)
	}
	if d.result.Sources.Cert != sourceCache {
		t.Fatalf("缓存来源标记不符: %+v", d.result.Sources)
	}
}

// TestDialogLoginSuccessKeepsSessionReady 登录成功后会话就绪、密码清空，
// 且不再提示「请主动点击启动」——登录已与启动合并为一次点击。
func TestDialogLoginSuccessKeepsSessionReady(t *testing.T) {
	d := newDialogStateForTest(t)
	session := *d.session
	d.session, d.cached = nil, nil
	d.loginResult = &loginTaskResult{
		Resolved: runtimeConfig{Config: d.base},
		Session:  session,
	}
	d.finishLogin()
	if d.ok {
		t.Fatal("登录成功本身不应关闭窗口")
	}
	if d.session == nil || !d.canStart() {
		t.Fatal("登录成功后应立即允许启动")
	}
	if d.fields[targetPassword].value() != "" || !d.fields[targetPassword].secret {
		t.Fatal("登录成功后应清空密码并保留遮罩属性")
	}
	if strings.Contains(d.infoText, "主动点击") {
		t.Fatalf("登录与启动已合并，不应再提示需主动点击启动: %q", d.infoText)
	}
	if d.autoStartAfterLogin {
		t.Fatal("非启动触发的登录不应残留自动启动标记")
	}
}

// TestDialogLoginSuccessAutoStartsWhenTriggeredByStart 由主按钮发起的登录：
// 登录成功后必须自动继续启动，而不是等用户再点一次。
//
// 断言口径：必须真的进入启动流程（d.starting == true），且没有报错。
// 原来的写法是 `if !d.starting && d.errText != "" { fail }`——那是个恒真式：
// starting=false 且 errText=="" 时直接通过，等于「既没启动、也没报错」这种
// 真正的失败会被判成功。评审指出后改为直接断言两个状态，不再依赖否定组合。
func TestDialogLoginSuccessAutoStartsWhenTriggeredByStart(t *testing.T) {
	d := newDialogStateForTest(t)
	session := *d.session
	d.session, d.cached = nil, nil
	d.autoStartAfterLogin = true
	d.loginResult = &loginTaskResult{
		Resolved: runtimeConfig{Config: d.base},
		Session:  session,
	}
	d.finishLogin()
	if d.autoStartAfterLogin {
		t.Fatal("自动启动标记应在完成一次后清除")
	}
	if d.errText != "" {
		t.Fatalf("登录成功后自动启动不应报错: %q", d.errText)
	}
	if !d.starting {
		t.Fatal("登录成功后必须进入启动流程（starting=true），否则用户还是得再点一次")
	}
	// 收尾：startAction 起了后台 goroutine 并发 post 消息，测试环境没有窗口，
	// 这里把状态复位，避免影响同包其它用例读到半启动状态。
	d.starting = false
	d.taskMu.Lock()
	d.startResult = nil
	d.taskMu.Unlock()
}

// TestDialogStartWithoutLoginTriggersLogin 未登录直接点主按钮：应发起登录并
// 标记自动启动，而不是报「请先登录服务器」。
func TestDialogStartWithoutLoginTriggersLogin(t *testing.T) {
	d := newDialogStateForTest(t)
	d.session, d.cached = nil, nil
	d.startAction()
	if !d.autoStartAfterLogin && !d.loginBusy {
		t.Fatalf("未登录点启动应发起登录（autoStart=%v loginBusy=%v err=%q）",
			d.autoStartAfterLogin, d.loginBusy, d.errText)
	}
}
