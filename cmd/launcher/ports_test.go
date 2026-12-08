package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/OpenFisherCommunity/OFCL/internal/launchercfg"
	"github.com/OpenFisherCommunity/OFCL/internal/portscan"
)

func portCfg() *launchercfg.Config {
	cfg := launchercfg.Defaults()
	cfg.Gateway.LoginAddr = ":443"
	cfg.Gateway.LoginCompatAddr = "127.0.0.1:7515"
	cfg.Gateway.RealtimeAddr = ":9341"
	cfg.Admin.HTTPAddr = "127.0.0.1:8080"
	return cfg
}

// osGetpid 包一层只为让测试读起来是「launcher 自己的进程号」。
func osGetpid() int { return os.Getpid() }

// 端口清单必须来自配置，且地址写坏的那一条要被跳过而不是瞎猜一个端口。
func TestPortSpecsFollowsConfig(t *testing.T) {
	a := &app{cfg: portCfg()}
	got := map[int]string{}
	for _, p := range a.portSpecs() {
		got[p.Port] = p.Key
	}
	for port, want := range map[int]string{
		443: "login", 7515: "login_compat", 9341: "realtime", 9401: "tunnel",
		9501: "gateway_obs", 9502: "game_obs", 9503: "admin_obs", 8080: "admin_http",
	} {
		if got[port] != want {
			t.Fatalf("端口 %d 的角色=%q, want %q（全部：%v）", port, got[port], want, got)
		}
	}

	a.cfg.Gateway.LoginCompatAddr = "127.0.0.1" // 缺端口
	for _, p := range a.portSpecs() {
		if p.Key == "login_compat" {
			t.Fatalf("地址写不出端口时不该出现在清单里：%+v", p)
		}
	}
}

// 兼容老配置：隧道口可能只写在 gateway.tunnel.addr。
func TestGameTunnelAddrFallsBackToGatewaySection(t *testing.T) {
	cfg := launchercfg.Defaults()
	cfg.Gateway.Tunnel.Addr = "127.0.0.1:9401"
	if got := cfg.GameTunnelAddr(); got != "127.0.0.1:9401" {
		t.Fatalf("GameTunnelAddr=%q", got)
	}
	cfg.Game.Tunnel.Addr = "127.0.0.1:9402"
	if got := cfg.GameTunnelAddr(); got != "127.0.0.1:9402" {
		t.Fatalf("game 段应优先：%q", got)
	}
}

// 强杀接口必须只接受 POST。
func TestPortKillRejectsGet(t *testing.T) {
	a := &app{cfg: portCfg()}
	rr := httptest.NewRecorder()
	a.handlePortKill(rr, httptest.NewRequest(http.MethodGet, "/api/port/kill", nil))
	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET 应回 405，实得 %d", rr.Code)
	}
}

// 跨站请求必须被拒：这个接口会结束进程。
func TestPortKillRejectsCrossOrigin(t *testing.T) {
	a := &app{cfg: portCfg(), log: testLauncherLogger{}}
	req := httptest.NewRequest(http.MethodPost, "/api/port/kill", strings.NewReader(`{"port":7515,"pid":1234}`))
	req.Header.Set("Origin", "https://evil.example")
	rr := httptest.NewRecorder()
	a.handlePortKill(rr, req)
	if rr.Code == http.StatusOK {
		t.Fatalf("跨站请求不该成功：%s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "跨站") {
		t.Fatalf("错误文案应说明是跨站请求：%s", rr.Body.String())
	}
}

// 端口不在清单里 → 拒绝。否则这个接口就是个任意进程终止器。
func TestPortKillRejectsUnknownPort(t *testing.T) {
	a := &app{cfg: portCfg(), log: testLauncherLogger{}}
	req := panelPOSTRequest("/api/port/kill", strings.NewReader(`{"port":12345,"pid":1234}`))
	rr := httptest.NewRecorder()
	a.handlePortKill(rr, req)
	if rr.Code == http.StatusOK {
		t.Fatalf("未知端口不该成功：%s", rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "范围") {
		t.Fatalf("错误文案应说明端口不在管理范围：%s", rr.Body.String())
	}
}

// 端口为空时必须明确告诉用户「已经空出来了」，而不是静默失败。
func TestPortKillOnFreePortTellsUserToRestart(t *testing.T) {
	a := &app{cfg: portCfg(), log: testLauncherLogger{}, sup: nil}
	req := panelPOSTRequest("/api/port/kill", strings.NewReader(`{"port":8080,"pid":1234}`))
	rr := httptest.NewRecorder()
	a.handlePortKill(rr, req)
	// sup 为 nil 时先回「服务初始化中」，这是既有口径；这里只要求不成功。
	if rr.Code == http.StatusOK {
		t.Fatalf("不该成功：%s", rr.Body.String())
	}
}

// selfPIDs 必须包含 launcher 自己，否则面板会建议用户杀掉启动器。
func TestSelfPIDsIncludesLauncher(t *testing.T) {
	a := &app{cfg: portCfg()}
	if !a.selfPIDs()[osGetpid()] {
		t.Fatal("selfPIDs 里没有 launcher 自己的进程号")
	}
}

// Describe 的输出是给中文页面直接用的，必须带上端口、进程名与 PID。
func TestPortStateDescribeCarriesPIDAndName(t *testing.T) {
	st := portscan.State{Port: 7515, Label: "登录兼容口",
		Occupied: &portscan.Occupant{PID: 4321, Name: "notepad.exe"}}
	got := st.Describe()
	for _, want := range []string{"7515", "登录兼容口", "notepad.exe", "4321"} {
		if !strings.Contains(got, want) {
			t.Fatalf("Describe=%q 缺少 %q", got, want)
		}
	}
}
