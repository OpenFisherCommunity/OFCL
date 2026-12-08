package portscan

import "testing"

func TestPortOf(t *testing.T) {
	cases := []struct {
		addr string
		want int
	}{
		{":443", 443},
		{"127.0.0.1:7515", 7515},
		{"0.0.0.0:9401", 9401},
		{"7515", 7515},
		{"[::1]:9341", 9341},
		{"", 0},
		{"127.0.0.1", 0}, // 缺端口，不能瞎猜
		{":", 0},         // 只有冒号
		{":99999", 0},    // 越界
		{"not:an:addr:", 0},
	}
	for _, c := range cases {
		if got := PortOf(c.addr); got != c.want {
			t.Errorf("PortOf(%q)=%d, want %d", c.addr, got, c.want)
		}
	}
}

func TestNextProcessImagePathBuffer(t *testing.T) {
	tests := []struct {
		name     string
		current  uint32
		reported uint32
		want     uint32
		ok       bool
	}{
		{name: "double when size is not reported", current: 260, want: 520, ok: true},
		{name: "keep doubling when reported size fits", current: 520, reported: 900, want: 1040, ok: true},
		{name: "trust reported size when larger than doubling", current: 520, reported: 1200, want: 1200, ok: true},
		{name: "reject zero", current: 0, reported: 1000},
		{name: "reject overflow guard", current: 16 * 1024, reported: 32*1024 + 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := nextProcessImagePathBuffer(tt.current, tt.reported)
			if got != tt.want || ok != tt.ok {
				t.Fatalf("nextProcessImagePathBuffer(%d, %d)=(%d, %v), want (%d, %v)",
					tt.current, tt.reported, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestScanWithMapsPortsToOccupants(t *testing.T) {
	const serverDir = `D:\server`
	listeners := map[int][]Occupant{
		7515: {{PID: 4321, Addr: "127.0.0.1:7515", Name: "notepad.exe", Path: `C:\Windows\notepad.exe`}},
		9401: {{PID: 9, Addr: "0.0.0.0:9401", Name: "gameserver.exe", Path: `D:\server\gameserver.exe`}},
	}
	ports := []Port{
		{Port: 443, Addr: ":443", Key: "login", Label: "登录"},
		{Port: 7515, Addr: "127.0.0.1:7515", Key: "login_compat", Label: "登录兼容口"},
		{Port: 9401, Addr: "127.0.0.1:9401", Key: "tunnel", Label: "内部隧道"},
	}
	self := map[int]bool{9: true}

	got := scanWith(ports, listeners, self, serverDir)
	if len(got) != 3 {
		t.Fatalf("状态数=%d, want 3", len(got))
	}
	if got[0].Occupied != nil {
		t.Fatalf("443 没有监听者，不该报占用：%+v", got[0].Occupied)
	}
	if got[1].Occupied == nil || got[1].Occupied.PID != 4321 {
		t.Fatalf("7515 占用者读错：%+v", got[1].Occupied)
	}
	if got[1].Self {
		t.Fatal("notepad 不该被认成本启动器自己的进程")
	}
	if !got[2].Self {
		t.Fatal("gameserver 的隧道口必须被认成自己的进程，否则面板会建议杀掉自己")
	}
	if want := "端口 7515（登录兼容口）被 notepad.exe（PID 4321）占用"; got[1].Describe() != want {
		t.Fatalf("Describe=%q, want %q", got[1].Describe(), want)
	}
}

// 这是截图暴露的真实故障：launcher 重启后不接管上次遗留的
// gateway/gameserver/admin，它们的 PID 不在 supervisor 记录里，于是面板把
// 一整套正常运行的自家服务全报成「端口被别的程序占着」，还给出强制结束按钮。
// 判据必须落在「可执行文件是不是本发布包的服务端」上，而不是 PID 归属。
func TestOwnServerExeIsNotReportedAsConflict(t *testing.T) {
	const serverDir = `D:\pkg\server-1`
	cases := []struct {
		name string
		occ  Occupant
		want bool // 期望被判成 Self
	}{
		{"本包 gateway", Occupant{PID: 10172, Name: "gateway.exe", Path: `D:\pkg\server-1\bin\gateway.exe`}, true},
		{"本包 gameserver（路径大小写不同）", Occupant{PID: 29256, Name: "gameserver.exe", Path: `d:\PKG\server-1\bin\GAMESERVER.EXE`}, true},
		{"本包 admin", Occupant{PID: 15336, Name: "admin.exe", Path: `D:\pkg\server-1\bin\admin.exe`}, true},
		{"别的目录里的同名 exe", Occupant{PID: 555, Name: "gateway.exe", Path: `D:\other-copy\bin\gateway.exe`}, false},
		{"本目录里的非服务端程序", Occupant{PID: 556, Name: "notepad.exe", Path: `D:\pkg\server-1\bin\notepad.exe`}, false},
		{"读不到路径的外部进程", Occupant{PID: 557, Name: ""}, false},
	}
	for _, c := range cases {
		occ := c.occ
		got := classify(&occ, nil, serverDir) != OwnerExternal
		if got != c.want {
			t.Errorf("%s: Self=%v, want %v", c.name, got, c.want)
		}
	}
}

// serverDir 未知时退回只看 PID，不能把任意同名进程都当成自己人。
func TestClassifyWithoutServerDirFallsBackToPIDOnly(t *testing.T) {
	occ := Occupant{PID: 700, Name: "gateway.exe", Path: `D:\whatever\gateway.exe`}
	if classify(&occ, nil, "") != OwnerExternal {
		t.Fatal("不知道服务端目录时，只能按 PID 判；不能凭文件名就认为是自己人")
	}
	if classify(&occ, map[int]bool{700: true}, "") != OwnerSelf {
		t.Fatal("PID 命中时必须是自己人")
	}
}

// 本包服务端被认成自己的同时，仍然不能因此允许「强制结束」它。
func TestSelfPortsAreHiddenFromConflictList(t *testing.T) {
	const serverDir = `D:\srv`
	listeners := map[int][]Occupant{
		443:  {{PID: 10172, Addr: "0.0.0.0:443", Name: "gateway.exe", Path: `D:\srv\gateway.exe`}},
		9955: {{PID: 222, Addr: "0.0.0.0:9955", Name: "other.exe", Path: `C:\other.exe`}},
	}
	ports := []Port{
		{Port: 443, Addr: ":443", Key: "login", Label: "登录"},
		{Port: 9955, Addr: ":9955", Key: "x", Label: "外部"},
	}
	got := scanWith(ports, listeners, nil, serverDir)
	if !got[0].Self {
		t.Fatal("本包 gateway 占的 443 不该被判成冲突")
	}
	if got[1].Self {
		t.Fatal("外部进程必须保留冲突标记")
	}
}

// 同一端口的 v4/v6 两条记录、或同名进程多实例时，必须稳定地选同一个，
// 否则面板每 2 秒刷新一次会来回跳行。
func TestScanWithPicksStableOccupant(t *testing.T) {
	listeners := map[int][]Occupant{
		443: {
			{PID: 900, Addr: "[::]:443", Name: "v6.exe"},
			{PID: 120, Addr: "0.0.0.0:443", Name: "v4.exe"},
		},
	}
	ports := []Port{{Port: 443, Addr: ":443", Key: "login", Label: "登录"}}
	for i := 0; i < 5; i++ {
		got := scanWith(ports, listeners, nil, "")[0]
		if got.Occupied == nil || got.Occupied.PID != 120 {
			t.Fatalf("第 %d 次取值=%+v, want PID 120", i, got.Occupied)
		}
	}
}

func TestScanWithEmptyListenerTableDoesNotPanic(t *testing.T) {
	got := scanWith([]Port{{Port: 9500, Addr: "127.0.0.1:9500", Key: "panel", Label: "控制中心"}}, nil, nil, "")
	if len(got) != 1 || got[0].Occupied != nil {
		t.Fatalf("读不到监听表时应全部显示空闲：%+v", got)
	}
	if got[0].Describe() == "" {
		t.Fatal("Describe 返回空串，日志里会看不到任何线索")
	}
}

func TestKillBlockedReason(t *testing.T) {
	self := map[int]bool{1234: true}
	if r := KillBlockedReason(4, "System", nil); r == "" {
		t.Fatal("PID 4 是系统进程，必须拒绝")
	}
	if r := KillBlockedReason(0, "", nil); r == "" {
		t.Fatal("PID 0 是空闲进程，必须拒绝")
	}
	if r := KillBlockedReason(1234, "gateway.exe", self); r == "" {
		t.Fatal("自己的子进程必须拒绝强杀，否则会把服务越杀越坏")
	}
	for _, name := range []string{"svchost.exe", "LSASS.EXE", "explorer.exe", "winlogon.exe"} {
		if r := KillBlockedReason(5555, name, nil); r == "" {
			t.Fatalf("%s 是系统服务进程，必须拒绝", name)
		}
	}
	if r := KillBlockedReason(5555, "notepad.exe", self); r != "" {
		t.Fatalf("普通用户进程应允许强杀，得到拒绝原因：%s", r)
	}
}

// 保留空名进程的判断：进程名读不到（权限不足）时不能因为「名字不在保护名单里」就放行杀掉，
// 但也不能一律拒绝——否则最常见的「游戏端口被残留进程占着」就修不了。
// 现在的口径是允许，面板会同时显示「未知进程」让用户自己判断。
func TestKillBlockedReasonUnknownNameStaysAllowed(t *testing.T) {
	if r := KillBlockedReason(7777, "", nil); r != "" {
		t.Fatalf("进程名读不到时不该拒绝：%s", r)
	}
}

// Windows 路径的切分必须与宿主 OS 无关：occ.Path 恒来自 Windows 进程 API，
// 而 CI 在 Linux runner 上跑这个包。用 filepath 会得到空文件名、整条路径当
// 文件名两种错误结果，归属判定随之失效。
func TestWindowsPathHelpersIgnoreHostOS(t *testing.T) {
	cases := []struct {
		path string
		base string
		dir  string
	}{
		{`D:\pkg\bin\gateway.exe`, "gateway.exe", `D:\pkg\bin`},
		{`D:\gateway.exe`, "gateway.exe", `D:\`},
		{`C:/pkg/bin/admin.exe`, "admin.exe", `C:/pkg/bin`},
		{`d:\PKG\BiN\GAMESERVER.EXE`, "GAMESERVER.EXE", `d:\PKG\BiN`},
		{`\\server\share\bin\seed.exe`, "seed.exe", `\\server\share\bin`},
		{"gateway.exe", "gateway.exe", ""},
	}
	for _, c := range cases {
		if got := winBase(c.path); got != c.base {
			t.Errorf("winBase(%q)=%q, want %q", c.path, got, c.base)
		}
		if got := winDir(c.path); got != c.dir {
			t.Errorf("winDir(%q)=%q, want %q", c.path, got, c.dir)
		}
	}
}

// 判定「是否位于服务端目录之下」必须容忍分隔符与大小写差异，
// 并且不能把 srv1 误判成 srv 的子目录。
func TestWithinDirUsesWindowsSemantics(t *testing.T) {
	cases := []struct {
		dir, parent string
		want        bool
	}{
		{`D:\pkg\bin`, `D:\pkg`, true},
		{`d:\PKG\bin`, `D:\pkg`, true},       // 大小写不敏感
		{`D:/pkg/bin`, `D:\pkg`, true},       // 混用分隔符
		{`D:\pkg`, `D:\pkg`, true},           // 相等
		{`D:\pkg\bin\`, `D:\pkg`, true},      // 尾部分隔符
		{`D:\pkg\srv1`, `D:\pkg\srv`, false}, // 前缀相同但不同目录
		{`D:\other\pkg`, `D:\pkg`, false},    // 不同盘内路径
		{`D:\pkg2\bin`, `D:\pkg`, false},
	}
	for _, c := range cases {
		if got := withinDir(c.dir, c.parent); got != c.want {
			t.Errorf("withinDir(%q, %q)=%v, want %v", c.dir, c.parent, got, c.want)
		}
	}
}
