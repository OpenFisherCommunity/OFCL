// Package portscan 回答「这个端口现在被哪个进程占着」，并在用户确认后结束那个进程。
//
// 为什么需要它：launcher 拉起子进程失败时，面板只能看到一句
// 「bind: Only one usage of each socket address」或健康检查超时。这两句既不说是哪个端口，
// 也不说是谁占的，用户只看到「服务器正在启动」转圈。端口冲突是本地开服最常见的一类
// 启动失败（同一台机器上跑过别的游戏服务、旧 launcher 残留、Windows 把端口当临时端口用掉），
// 因此把「端口 → PID → 进程名/路径」直接摆到面板上，并提供一次带确认的强制结束。
//
// 平台差异只落在 Listeners/kill 上；端口清单、自我保护名单、结果结构
// 都放在本文件里，任何平台都能编译与测试。
package portscan

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// Occupant 是某个端口上的监听者。
type Occupant struct {
	PID  int    `json:"pid"`
	Addr string `json:"addr"`           // 监听地址（0.0.0.0:443 / 127.0.0.1:7515）
	Name string `json:"name,omitempty"` // 进程名；读不到时为空，由面板显示「未知进程」
	Path string `json:"path,omitempty"` // 可执行文件完整路径；权限不足时为空
}

// Port 是 launcher 关心的一个端口。Label 用中文写，面板按语言字典翻译；
// 之所以在后端也带一份中文，是为了让 /api/status 与日志脱离前端也能读懂。
type Port struct {
	Port  int
	Addr  string
	Key   string
	Label string
}

const maxProcessImagePathChars = 32 * 1024

// nextProcessImagePathBuffer 为 QueryFullProcessImageName 扩容。
// Windows 可能回填实际所需长度，也可能只返回 ERROR_INSUFFICIENT_BUFFER；
// 两种情况下都至少翻倍，避免系统未回填长度时原地重试。
func nextProcessImagePathBuffer(current, reported uint32) (uint32, bool) {
	if current == 0 || current >= maxProcessImagePathChars {
		return 0, false
	}
	next := current * 2
	if reported > next {
		next = reported
	}
	if next <= current || next > maxProcessImagePathChars {
		return 0, false
	}
	return next, true
}

// State 是一个端口的当前状态，直接进 /api/status。
type State struct {
	Port     int       `json:"port"`
	Addr     string    `json:"addr"`
	Role     string    `json:"role"`
	Label    string    `json:"label"`
	Self     bool      `json:"self"`               // 占用者属于本发布包（本 launcher 或其服务端程序）
	Occupied *Occupant `json:"occupied,omitempty"` // nil = 端口空闲
}

// Ownership 描述占用者与本启动器的关系。
type Ownership int

const (
	// OwnerExternal 是别的程序占了端口——这才是需要提示用户的情况。
	OwnerExternal Ownership = iota
	// OwnerSelf 是 launcher 自己的进程。
	OwnerSelf
	// OwnerServer 是本发布包的服务端程序（gateway/gameserver/admin/seed）。
	// 它可能由当前 launcher 拉起，也可能是上次会话遗留、或由 一键启动服务端.cmd
	// 单独启动的——这三种都属「自己人用自己端口」，不该报成冲突。
	OwnerServer
)

// serverExeNames 是本发布包的服务端程序名。
//
// 用「文件名 + 所在目录」而不是 PID 判断归属，是因为 PID 只在当前进程的生命周期里
// 有意义：launcher 重启后不会接管上次遗留的子进程，那些进程的 PID 不在 supervisor
// 的记录里，于是「自己人」会被判成「外部占用」——面板就会对着一整套正常运行的
// gateway/gameserver/admin 拉红灯，还提供「强制结束」按钮让用户杀掉自己的服务器。
var serverExeNames = map[string]bool{
	"gateway.exe": true, "gameserver.exe": true, "admin.exe": true, "seed.exe": true,
}

// Classify 判断一个占用者是谁（导出给 launcher 的「接管」逻辑用：
// 接管只应结束本发布包的服务端，不能碰无关程序）。
func Classify(occ *Occupant, selfPIDs map[int]bool, serverDir string) Ownership {
	return classify(occ, selfPIDs, serverDir)
}

// classify 判断一个占用者是谁。serverDir 为空表示不知道服务端目录，只按 PID 判。
func classify(occ *Occupant, selfPIDs map[int]bool, serverDir string) Ownership {
	if occ == nil {
		return OwnerExternal
	}
	if selfPIDs[occ.PID] {
		return OwnerSelf
	}
	if serverDir == "" || occ.Path == "" {
		return OwnerExternal
	}
	if !serverExeNames[strings.ToLower(winBase(occ.Path))] {
		return OwnerExternal
	}
	// 目录判据必须是「serverDir 本身或它的子目录」而不是「完全相等」：
	// 官方完整包把服务端放在 bin\ 里（<pkg>\bin\gateway.exe），而 serverDir
	// 解析到的是 <pkg>；只比相等会把自家服务端判成外人，正是
	// 「自己人占自己端口却报冲突」的成因。
	//
	// 用「祖先包含」而不是「任意包含」是为了不放过 D:\other-copy\...\gateway.exe
	// 这类另一个解压副本：它确实占着当前这套要用的端口，杀掉不影响当前部署。
	if !withinDir(winDir(occ.Path), serverDir) {
		return OwnerExternal
	}
	return OwnerServer
}

// winBase 取 Windows 路径的最后一段（文件名）。
//
// 不用 filepath.Base 是因为它按宿主 OS 的分隔符切分，而 occ.Path 恒来自
// Windows 进程 API（QueryFullProcessImageName），与宿主无关。在 Linux 上跑
// 单元测试时 filepath.Base(`D:\pkg\bin\gateway.exe`) 会把整条串原样返回，
// 于是归属判定把自家服务端全当成外人——面板就会对着一整套正常运行的
// gateway/gameserver/admin 报冲突并提供强杀按钮。
func winBase(p string) string {
	p = strings.TrimRight(p, `\/`)
	if p == "" {
		return ""
	}
	if i := strings.LastIndexAny(p, `\/`); i >= 0 {
		return p[i+1:]
	}
	return p
}

// winDir 取 Windows 路径的目录部分。
func winDir(p string) string {
	p = strings.TrimRight(p, `\/`)
	if p == "" {
		return ""
	}
	i := strings.LastIndexAny(p, `\/`)
	if i < 0 {
		return ""
	}
	// 保留盘符根：`D:\a.exe` 的目录是 `D:\` 而不是 `D:`。
	if i == len(p)-1 {
		return p
	}
	if i == 2 && p[1] == ':' {
		return p[:3]
	}
	return p[:i]
}

// withinDir 判断 dir 是否等于 parent 或位于 parent 之下。
//
// 判据按 Windows 语义：分隔符接受 `\` 与 `/`，大小写不敏感。不直接用
// filepath.Clean/ToSlash 是因为它们同样按宿主 OS 行事，Linux 上不会把
// `\` 当分隔符，结果与本包要回答的问题（Windows 上的端口归属）不符。
func withinDir(dir, parent string) bool {
	if dir == "" || parent == "" {
		return false
	}
	clean := func(p string) string {
		p = strings.ReplaceAll(p, `\`, "/")
		// 折叠重复分隔符与 `.` 段；`..` 保留原样（此处只做逐段比较，不做真实解析）。
		parts := strings.Split(p, "/")
		out := make([]string, 0, len(parts))
		for _, seg := range parts {
			if seg == "" || seg == "." {
				continue
			}
			out = append(out, strings.ToLower(seg))
		}
		return strings.Join(out, "/")
	}
	d, p := clean(dir), clean(parent)
	if d == p {
		return true
	}
	// 补分隔符，避免 srv1 被当成 srv 的子目录。
	return strings.HasPrefix(d, p+"/")
}

// Scan 把端口清单与当前监听表对成状态列表。
func Scan(ports []Port, selfPIDs map[int]bool, serverDir string) []State {
	listeners, err := Listeners()
	if err != nil {
		listeners = nil
	}
	return scanWith(ports, listeners, selfPIDs, serverDir)
}

// scanWith 是 Scan 的纯函数核心：监听表由调用方给出。
// 抽出来是为了让「端口对位、归属判定、同端口多记录去重」这些逻辑
// 在不需要真实监听的机器上也能测（CI 是 Linux runner）。
func scanWith(ports []Port, listeners map[int][]Occupant, selfPIDs map[int]bool, serverDir string) []State {
	out := make([]State, 0, len(ports))
	for _, p := range ports {
		st := State{Port: p.Port, Addr: p.Addr, Role: p.Key, Label: p.Label}
		if occ := pick(listeners, p.Port); occ != nil {
			cp := *occ
			st.Occupied = &cp
			st.Self = classify(occ, selfPIDs, serverDir) != OwnerExternal
		}
		out = append(out, st)
	}
	return out
}

// pick 取该端口上的一个监听者。同一端口可能有 v4/v6 两条记录，按 PID 排序取最小的那条，
// 让面板在轮询刷新时稳定显示同一行。
func pick(listeners map[int][]Occupant, port int) *Occupant {
	rows := listeners[port]
	if len(rows) == 0 {
		return nil
	}
	best := rows[0]
	for _, r := range rows[1:] {
		if r.PID < best.PID {
			best = r
		}
	}
	return &best
}

// protectedNames 是即便占了端口也不允许从面板结束的进程。
//
// 这些进程结束的后果（蓝屏、登录会话丢失、系统服务全部重载）远大于「换一个端口」，
// 而它们占着 443 之类的端口通常是系统组件（IIS、远程桌面网关），不是残留。
// 命中时返回中文原因，面板直接显示，不做二次确认——拒绝就是拒绝。
var protectedNames = map[string]bool{
	"system": true, "idle": true, "registry": true, "memory compression": true,
	"smss.exe": true, "csrss.exe": true, "wininit.exe": true, "winlogon.exe": true,
	"services.exe": true, "lsass.exe": true, "svchost.exe": true, "fontdrvhost.exe": true,
	"dwm.exe": true, "spoolsv.exe": true, "explorer.exe": true, "wslservice.exe": true,
	"vmcompute.exe": true, "dockerd.exe": true, "com.docker.service": true,
}

// SystemPIDFloor 是「一定属于 Windows 自身」的 PID 上限（System/Idle 等伪进程）。
const SystemPIDFloor = 4

// KillBlockedReason 判断能否从面板结束这个进程；空串表示允许。
func KillBlockedReason(pid int, name string, selfPIDs map[int]bool) string {
	if pid <= SystemPIDFloor {
		return "这是 Windows 的系统进程，不能结束。请改配置换一个端口，或先停掉占用它的系统组件。"
	}
	if selfPIDs[pid] {
		return "占用端口的是本启动器或它启动的服务，请用「重启服务器」而不是强制结束。"
	}
	if protectedNames[strings.ToLower(strings.TrimSpace(name))] {
		return "这是 Windows 的系统服务进程，强制结束会影响整个系统。请改配置换一个端口。"
	}
	return ""
}

// PortOf 从监听地址取端口号：":443"、"127.0.0.1:7515"、"7515" 都认。
// 返回 0 表示读不出来（配置写错时不该猜一个端口去查）。
func PortOf(addr string) int {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return 0
	}
	if !strings.Contains(addr, ":") {
		if n, err := strconv.Atoi(addr); err == nil && n > 0 && n < 65536 {
			return n
		}
		return 0
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return 0
	}
	n, err := strconv.Atoi(port)
	if err != nil || n <= 0 || n >= 65536 {
		return 0
	}
	return n
}

// Describe 生成给日志与错误提示用的一句话：端口 7515（登录兼容口）被 notepad.exe（PID 1234）占用。
func (s State) Describe() string {
	if s.Occupied == nil {
		return fmt.Sprintf("端口 %d（%s）空闲", s.Port, s.Label)
	}
	name := s.Occupied.Name
	if name == "" {
		name = "未知进程"
	}
	return fmt.Sprintf("端口 %d（%s）被 %s（PID %d）占用", s.Port, s.Label, name, s.Occupied.PID)
}
