package main

import (
	"testing"

	"github.com/OpenFisherCommunity/OFCL/internal/launchercfg"
	"github.com/OpenFisherCommunity/OFCL/internal/portscan"
)

// 接管逻辑的判据：只有「本发布包的服务端、且不归当前 supervisor 管」才该被结束。
//
// 故障场景：join.exe 启动服务端后，在 launcher 里点「接管并重启」，
// StopAll 只停 supervisor 自己句柄里的进程，管不了 join.exe 那一组；
// 新进程抢不到 443/9401/9501-9503，全部进 backoff 无限重试。
//
// 这里验证「该结束哪些」的判定本身（不真的杀进程）：
// adoptTargets 是 adoptExternalServers 的纯函数内核。
func adoptTargets(ports []portscan.State, selfPIDs map[int]bool, serverDir string) []int {
	seen := map[int]bool{}
	var out []int
	for _, st := range ports {
		occ := st.Occupied
		if occ == nil {
			continue
		}
		if selfPIDs[occ.PID] {
			continue
		}
		if portscan.Classify(occ, selfPIDs, serverDir) != portscan.OwnerServer {
			continue
		}
		if seen[occ.PID] {
			continue
		}
		seen[occ.PID] = true
		out = append(out, occ.PID)
	}
	return out
}

const adoptServerDir = `D:\pkg`

func occ(pid int, name, path string) *portscan.Occupant {
	return &portscan.Occupant{PID: pid, Name: name, Path: path}
}

func st(port int, o *portscan.Occupant) portscan.State {
	return portscan.State{Port: port, Occupied: o}
}

// 外部启动的本包服务端：必须被接管。
func TestAdoptTargetsExternalOwnServers(t *testing.T) {
	ports := []portscan.State{
		st(443, occ(10172, "gateway.exe", `D:\pkg\bin\gateway.exe`)),
		st(9341, occ(10172, "gateway.exe", `D:\pkg\bin\gateway.exe`)),
		st(9401, occ(29256, "gameserver.exe", `D:\pkg\bin\gameserver.exe`)),
		st(9503, occ(15336, "admin.exe", `D:\pkg\bin\admin.exe`)),
	}
	got := adoptTargets(ports, nil, adoptServerDir)
	if len(got) != 3 {
		t.Fatalf("应按 PID 去重后得到 3 个目标，实得 %v", got)
	}
	want := map[int]bool{10172: true, 29256: true, 15336: true}
	for _, pid := range got {
		if !want[pid] {
			t.Fatalf("多出不该接管的目标 %d（全部：%v）", pid, got)
		}
	}
}

// 归 supervisor 管的进程由 StopOne 负责，adopt 不该重复杀。
func TestAdoptTargetsSkipsSupervised(t *testing.T) {
	ports := []portscan.State{
		st(443, occ(500, "gateway.exe", `D:\pkg\bin\gateway.exe`)),
	}
	if got := adoptTargets(ports, map[int]bool{500: true}, adoptServerDir); len(got) != 0 {
		t.Fatalf("supervisor 管的进程不该被 adopt 重复处理：%v", got)
	}
}

// 无关程序绝不接管：那是用户在端口面板里自己决定的事。
func TestAdoptTargetsSkipsForeignPrograms(t *testing.T) {
	ports := []portscan.State{
		st(443, occ(900, "nginx.exe", `C:\nginx\nginx.exe`)),
		st(7515, occ(901, "notepad.exe", `C:\Windows\notepad.exe`)),
		// 另一个解压副本的服务端：同包名但不同目录，仍属外部，不接管。
		st(9341, occ(902, "gateway.exe", `D:\other-copy\bin\gateway.exe`)),
	}
	if got := adoptTargets(ports, nil, adoptServerDir); len(got) != 0 {
		t.Fatalf("不该接管无关程序：%v", got)
	}
}

// 读不到路径的进程不能被当成「自己人」误杀。
func TestAdoptTargetsSkipsUnknownPath(t *testing.T) {
	ports := []portscan.State{
		st(443, occ(910, "gateway.exe", "")),
	}
	if got := adoptTargets(ports, nil, adoptServerDir); len(got) != 0 {
		t.Fatalf("路径未知时不能贸然接管：%v", got)
	}
}

// 空闲端口不产生任何目标。
func TestAdoptTargetsIgnoresFreePorts(t *testing.T) {
	ports := []portscan.State{
		{Port: 443},
		{Port: 9341},
	}
	if got := adoptTargets(ports, nil, adoptServerDir); len(got) != 0 {
		t.Fatalf("空闲端口不该产生接管目标：%v", got)
	}
}

// 端到端：真实调用 app.adoptExternalServers 不 panic，且在没有任何服务端时返回空。
func TestAdoptExternalServersOnIdleMachineIsSafe(t *testing.T) {
	a := &app{
		cfg: launchercfg.Defaults(),
		log: testLauncherLogger{},
		// sup 为 nil：暴露实现里的早退分支
	}
	if got := a.adoptExternalServers(); got != nil {
		t.Fatalf("sup 未初始化时应直接返回 nil，实得 %v", got)
	}
}
