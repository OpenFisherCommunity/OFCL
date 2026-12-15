//go:build windows

package main

import (
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFinishStartKeepsDialogOpenAndServerAlive(t *testing.T) {
	root := t.TempDir()
	binDir := filepath.Join(root, "bin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFakeServer(t, binDir, []string{"seed.exe", "gameserver.exe", "gateway.exe", "admin.exe"})
	writeFakeStaticDB(t, root)
	cfgPath := filepath.Join(root, "config.yaml")
	if err := os.WriteFile(cfgPath, []byte("env: dev\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	destroyCalled := false
	d := newDialogStateForTest(t)
	d.server = newServerManager(binDir, cfgPath)
	d.destroyFn = func(uintptr) { destroyCalled = true }
	d.starting = true
	d.gameActive.Store(true)
	launchedCfg := d.base
	launchedCfg.GamePath = `C:\Games\RF4\rf4_x64.exe`
	d.startResult = &startTaskResult{
		Config:   launchedCfg,
		Launched: true,
		GamePID:  12345,
	}

	d.finishStart()

	if destroyCalled {
		t.Fatal("启动游戏后不应销毁 join.exe 窗口")
	}
	if d.starting || d.ok || d.isClosed() {
		t.Fatalf("启动完成后状态异常: starting=%v ok=%v closed=%v", d.starting, d.ok, d.isClosed())
	}
	if d.errText != "" {
		t.Fatalf("启动成功后不应有错误提示: %q", d.errText)
	}
	wantInfo := "游戏已启动，启动器保持运行（手动关闭启动器时才会停止本地服务）"
	if d.infoText != wantInfo {
		t.Fatalf("infoText = %q, want %q", d.infoText, wantInfo)
	}
	if d.server == nil {
		t.Fatal("启动游戏后不应释放 serverManager")
	}
	if d.canStart() {
		t.Fatal("游戏运行期间不应允许重复启动")
	}
	d.gameActive.Store(false)
	d.refreshStartReady()
	if !d.canStart() {
		t.Fatal("游戏退出后应恢复启动按钮")
	}
}

func TestFinishStartErrorKeepsDialogOpen(t *testing.T) {
	destroyCalled := false
	d := newDialogStateForTest(t)
	d.destroyFn = func(uintptr) { destroyCalled = true }
	d.starting = true
	d.startResult = &startTaskResult{
		Err:   "游戏启动后立即退出，请查看错误弹窗说明后重试",
		Field: targetNone,
	}

	d.finishStart()

	if destroyCalled {
		t.Fatal("启动失败后不应销毁窗口")
	}
	if d.starting || d.ok || d.isClosed() {
		t.Fatalf("失败后状态异常: starting=%v ok=%v closed=%v", d.starting, d.ok, d.isClosed())
	}
	if !strings.Contains(d.errText, "立即退出") {
		t.Fatalf("失败后应显示错误提示: %q", d.errText)
	}
}

func TestEscapeOnLaunchTabDoesNotCloseDialogAndManualCloseDoes(t *testing.T) {
	destroyCount := 0
	d := newDialogStateForTest(t)
	d.activeTab = tabLaunch
	d.path = filepath.Join(t.TempDir(), "join.json")
	d.destroyFn = func(uintptr) { destroyCount++ }

	if !d.handleKey(vkEscape) {
		t.Fatal("vkEscape 应被处理")
	}
	if destroyCount != 0 || d.isClosed() {
		t.Fatalf("启动台按 Esc 不应销毁窗口: destroyCount=%d closed=%v", destroyCount, d.isClosed())
	}

	d.requestManualClose("close_button")
	if destroyCount != 1 {
		t.Fatalf("玩家手动关闭应触发销毁窗口: destroyCount=%d", destroyCount)
	}
	if !d.isClosed() {
		t.Fatal("手动关闭应在销毁窗口前进入关闭状态")
	}
}

func TestStartActionRejectsActiveGame(t *testing.T) {
	d := newDialogStateForTest(t)
	d.gameActive.Store(true)
	launchCalled := false
	d.launchFn = func(launchRequest) startTaskResult {
		launchCalled = true
		return startTaskResult{}
	}

	d.startAction()

	if launchCalled {
		t.Fatal("游戏运行期间不应再次执行启动流程")
	}
	if !strings.Contains(d.errText, "已经在运行") {
		t.Fatalf("重复启动应给出明确提示: %q", d.errText)
	}
}

func TestExecuteGameLaunchStopsWhenLauncherClosing(t *testing.T) {
	res := executeGameLaunch(launchRequest{
		IsClosed: func() bool { return true },
	})
	if res.Err != launchCanceledMessage {
		t.Fatalf("关闭中的启动请求应被取消: %q", res.Err)
	}
}

func TestStartActionPassesLauncherClosingSignal(t *testing.T) {
	d := newDialogStateForTest(t)
	d.path = filepath.Join(t.TempDir(), "join.json")
	d.destroyFn = func(uintptr) {}
	requestCh := make(chan launchRequest, 1)
	release := make(chan struct{})
	done := make(chan struct{})
	d.launchFn = func(req launchRequest) startTaskResult {
		requestCh <- req
		<-release
		close(done)
		return startTaskResult{}
	}

	d.startAction()
	var req launchRequest
	select {
	case req = <-requestCh:
	case <-time.After(time.Second):
		t.Fatal("启动流程未开始")
	}
	d.requestManualClose("test")
	close(release)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("启动流程未结束")
	}

	if req.IsClosed == nil || !req.IsClosed() {
		t.Fatal("启动请求应能观察启动器关闭状态")
	}
}

func TestStartActionPassesLocalServerEnsureHook(t *testing.T) {
	d := newDialogStateForTest(t)
	d.path = filepath.Join(t.TempDir(), "join.json")
	serverDir := t.TempDir()
	d.server = newServerManager(serverDir, filepath.Join(serverDir, "config.yaml"))

	requestCh := make(chan launchRequest, 1)
	d.launchFn = func(req launchRequest) startTaskResult {
		requestCh <- req
		return startTaskResult{}
	}

	d.startAction()

	var req launchRequest
	select {
	case req = <-requestCh:
	case <-time.After(time.Second):
		t.Fatal("启动流程未开始")
	}
	if req.EnsureLocalServer == nil {
		t.Fatal("本地启动请求应携带服务端启动钩子")
	}
	ready, reason := req.EnsureLocalServer()
	if ready {
		t.Fatal("没有服务端组件时不应报告启动成功")
	}
	if !strings.Contains(reason, "gameserver.exe") {
		t.Fatalf("服务端启动钩子未走组件检查: %q", reason)
	}
}

func TestExecuteGameLaunchEnsuresLocalServerBeforeSessionCheck(t *testing.T) {
	gameDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(gameDir, "rf4_x64.exe"), []byte("game"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := config{Host: "127.0.0.1", Port: 443, Account: "angler", Cert: "server.crt", Region: "CN"}
	called := false
	res := executeGameLaunch(launchRequest{
		Base:        cfg,
		ServerText:  "127.0.0.1:443",
		AccountText: "angler",
		GameText:    gameDir,
		SessionBase: cfg,
		EnsureLocalServer: func() (bool, string) {
			called = true
			return true, ""
		},
	})
	if !called {
		t.Fatal("本地启动应先准备服务端，再校验登录会话")
	}
	if res.Field != targetPassword {
		t.Fatalf("无效会话仍应在服务端准备后被拦截: field=%d err=%q", res.Field, res.Err)
	}
}

func TestEnsureLoginProxyReuseSwitchAndClose(t *testing.T) {
	d := newDialogStateForTest(t)
	var listeners []net.Listener
	starts := 0
	d.startProxyFn = func(host string, port int, upstreamCA string) (*localProxy, error) {
		starts++
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			return nil, err
		}
		listeners = append(listeners, ln)
		return &localProxy{lns: []net.Listener{ln}}, nil
	}
	t.Cleanup(func() {
		for _, ln := range listeners {
			_ = ln.Close()
		}
	})

	planA := connectionPlan{UseProxy: true, ProxyHost: "192.168.1.10"}
	if err := d.ensureLoginProxy(planA, 8443, "a.crt"); err != nil {
		t.Fatalf("首次启动代理失败: %v", err)
	}
	if starts != 1 || d.loginProxy == nil {
		t.Fatalf("首次启动后代理状态异常: starts=%d proxy=%v", starts, d.loginProxy)
	}

	// 同目标再次启动应复用现有代理，避免重复监听 443 冲突。
	if err := d.ensureLoginProxy(planA, 8443, "a.crt"); err != nil {
		t.Fatalf("复用代理失败: %v", err)
	}
	if starts != 1 {
		t.Fatalf("同目标应复用现有代理: starts=%d, want 1", starts)
	}

	// 切换目标应关闭旧代理并启动新代理。
	planB := connectionPlan{UseProxy: true, ProxyHost: "192.168.1.20"}
	if err := d.ensureLoginProxy(planB, 8443, "b.crt"); err != nil {
		t.Fatalf("切换代理失败: %v", err)
	}
	if starts != 2 || d.loginProxy == nil {
		t.Fatalf("切换目标应重启代理: starts=%d proxy=%v", starts, d.loginProxy)
	}
	if _, err := listeners[0].Accept(); err == nil {
		t.Fatal("旧代理监听应在切换目标时关闭")
	}

	// 切回直连模式（UseProxy=false）应关闭当前代理。
	if err := d.ensureLoginProxy(connectionPlan{UseProxy: false}, 443, "b.crt"); err != nil {
		t.Fatalf("关闭代理失败: %v", err)
	}
	if d.loginProxy != nil {
		t.Fatal("直连模式应清空 loginProxy")
	}
	if _, err := listeners[1].Accept(); err == nil {
		t.Fatal("切回直连模式后旧代理监听应已关闭")
	}

	// 窗口关闭后不应再启动新代理。
	d.closed.Store(true)
	if err := d.ensureLoginProxy(planA, 8443, "a.crt"); err == nil {
		t.Fatal("窗口关闭后应拒绝启动新代理")
	}
	if starts != 2 || d.loginProxy != nil {
		t.Fatalf("窗口关闭后不应创建代理: starts=%d proxy=%v", starts, d.loginProxy)
	}
}
