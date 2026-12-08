//go:build windows

package portscan

import (
	"encoding/binary"
	"fmt"
	"net"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 本文件是 Windows 实现：读 TCP 监听表 + 结束进程。
//
// 为什么不调用 netsh / netstat 解析文本：这两者输出随系统语言变化
// （中文 Windows 的 netstat 表头是「协议 本地地址」，英文是 "Proto  Local Address"），
// 解析结果会在别人的机器上错位；GetExtendedTcpTable 是稳定的二进制结构。
//
// 为什么不用 x/sys 里的封装：golang.org/x/sys/windows v0.49.0 没有导出
// GetExtendedTcpTable，只能自己按 MIB_TCPTABLE_OWNER_PID 布局读内存。

const (
	tcpTableOwnerPIDListener = 3 // TCP_TABLE_OWNER_PID_LISTENER
	mibTCPStateListen        = 2 // MIB_TCP_STATE_LISTEN

	afInet  = 2
	afInet6 = 23

	processQueryLimitedInformation = 0x1000
	processTerminate               = 0x0001
)

var (
	modIPHelper = windows.NewLazySystemDLL("iphlpapi.dll")

	procGetExtendedTcpTable = modIPHelper.NewProc("GetExtendedTcpTable")
)

// mibTCPRowOwnerPID 对应 MIB_TCPROW_OWNER_PID（六个 DWORD）。
// 端口字段是网络序，只用到低 16 位。
type mibTCPRowOwnerPID struct {
	State      uint32
	LocalAddr  uint32
	LocalPort  uint32
	RemoteAddr uint32
	RemotePort uint32
	OwningPID  uint32
}

// mibTCP6RowOwnerPID 对应 MIB_TCP6ROW_OWNER_PID。
// 布局必须先放 16 字节地址、再放 scope/端口/PID，否则字段会整体错位。
type mibTCP6RowOwnerPID struct {
	LocalAddr     [16]byte
	LocalScopeID  uint32
	LocalPort     uint32
	RemoteAddr    [16]byte
	RemoteScopeID uint32
	RemotePort    uint32
	State         uint32
	OwningPID     uint32
}

// Listeners 返回端口 → 监听者列表。读不到时返回错误，调用方按「无数据」处理。
func Listeners() (map[int][]Occupant, error) {
	names := processNames()
	out := map[int][]Occupant{}
	var firstErr error
	if err := collectv4(out, names); err != nil && firstErr == nil {
		firstErr = err
	}
	if err := collectV6(out, names); err != nil && firstErr == nil {
		firstErr = err
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// collectv4 读 IPv4 监听表。
func collectv4(out map[int][]Occupant, names map[uint32]string) error {
	buf, err := tcpTable(afInet)
	if err != nil {
		return err
	}
	count := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSize := int(unsafe.Sizeof(mibTCPRowOwnerPID{}))
	// 用 unsafe.Add 做步进：先把 uintptr 存下来再转回 unsafe.Pointer 会被 go vet
	// 判为 possible misuse of unsafe.Pointer，而 CI 会跑 go vet ./...。
	base := unsafe.Pointer(&buf[4])
	for i := uint32(0); i < count; i++ {
		row := (*mibTCPRowOwnerPID)(unsafe.Add(base, uintptr(i)*uintptr(rowSize)))
		if row.State != mibTCPStateListen || row.OwningPID == 0 {
			continue
		}
		port := int(ntohs(uint16(row.LocalPort)))
		// dwLocalAddr 在内存里就是网络序的 4 个字节，读成 DWORD 时已被小端机掉过个，
		// 所以必须用 LittleEndian 写回——用 BigEndian 会得到 1.0.0.127 这种反序地址。
		ip := make(net.IP, 4)
		binary.LittleEndian.PutUint32(ip, row.LocalAddr)
		addOccupant(out, port, ip.String(), row.OwningPID, names)
	}
	return nil
}

// collectV6 读 IPv6 监听表。gateway 绑 ":443" 时同时占 v4 与 v6，
// 只看 v4 会漏掉「v6 侧被别的东西占了」的情况。
func collectV6(out map[int][]Occupant, names map[uint32]string) error {
	buf, err := tcpTable(afInet6)
	if err != nil {
		return err
	}
	count := *(*uint32)(unsafe.Pointer(&buf[0]))
	rowSize := int(unsafe.Sizeof(mibTCP6RowOwnerPID{}))
	base := unsafe.Pointer(&buf[4])
	for i := uint32(0); i < count; i++ {
		row := (*mibTCP6RowOwnerPID)(unsafe.Add(base, uintptr(i)*uintptr(rowSize)))
		if row.State != mibTCPStateListen || row.OwningPID == 0 {
			continue
		}
		port := int(ntohs(uint16(row.LocalPort)))
		ip := make(net.IP, 16)
		copy(ip, row.LocalAddr[:])
		addOccupant(out, port, ip.String(), row.OwningPID, names)
	}
	return nil
}

// addOccupant 记一条监听记录；同一 PID 在同一端口的 v4/v6 两条只留一条，
// 免得面板把同一个进程显示两遍。
func addOccupant(out map[int][]Occupant, port int, addr string, pid uint32, names map[uint32]string) {
	for _, existing := range out[port] {
		if existing.PID == int(pid) {
			return
		}
	}
	name := names[pid]
	path := processImagePath(pid)
	// 快照可能拿不到名字（受保护进程、跨会话、权限受限）。
	// 这时用可执行文件路径的最后一段顶上：面板要回答的是「这是个什么东西」，
	// 显示 "powershell.exe" 与显示 "未知进程" 对用户的意义差得很远。
	// 两条都拿不到才真的留空，由前端显示「未知进程」。
	if name == "" && path != "" {
		if i := strings.LastIndexAny(path, `\/`); i >= 0 && i+1 < len(path) {
			name = path[i+1:]
		}
	}
	out[port] = append(out[port], Occupant{
		PID:  int(pid),
		Addr: net.JoinHostPort(addr, fmt.Sprint(port)),
		Name: name,
		Path: path,
	})
}

// tcpTable 取一次表，自动按 ERROR_INSUFFICIENT_BUFFER 重试扩容。
func tcpTable(af uint32) ([]byte, error) {
	var size uint32
	proc := procGetExtendedTcpTable
	r, _, _ := proc.Call(0, uintptr(unsafe.Pointer(&size)), 0, uintptr(af), tcpTableOwnerPIDListener, 0)
	if r != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) && r != 0 {
		return nil, fmt.Errorf("读取 TCP 表失败（错误码 %d）", r)
	}
	if size == 0 {
		return nil, fmt.Errorf("读取 TCP 表失败：返回长度为 0")
	}
	for attempt := 0; attempt < 3; attempt++ {
		buf := make([]byte, size)
		r, _, _ = proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)),
			0, uintptr(af), tcpTableOwnerPIDListener, 0)
		if r == 0 {
			return buf, nil
		}
		if r != uintptr(windows.ERROR_INSUFFICIENT_BUFFER) {
			return nil, fmt.Errorf("读取 TCP 表失败（错误码 %d）", r)
		}
		// 两次采样之间表变大了：size 已被系统更新，直接重新分配再读。
	}
	return nil, fmt.Errorf("读取 TCP 表失败：表在反复变动")
}

// processNames 建立 PID → 进程名（含 .exe）的映射。
// 名字来自系统快照，不需要打开进程，因此对系统进程也读得到。
func processNames() map[uint32]string {
	out := map[uint32]string{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap) //nolint:errcheck // 快照句柄关闭失败无可补救
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return out
	}
	for {
		out[entry.ProcessID] = windows.UTF16ToString(entry.ExeFile[:])
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return out
}

// processImagePath 读进程可执行文件路径。权限不足（别的会话/受保护进程）时返回空串——
// 面板会退化成只显示进程名，这比整条记录消失有用。
func processImagePath(pid uint32) string {
	h, err := windows.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h) //nolint:errcheck // 句柄关闭失败无可补救
	size := uint32(windows.MAX_PATH)
	for {
		buf := make([]uint16, size)
		written := size
		err := windows.QueryFullProcessImageName(h, 0, &buf[0], &written)
		if err == nil {
			return windows.UTF16ToString(buf[:written])
		}
		if err != windows.ERROR_INSUFFICIENT_BUFFER {
			return ""
		}
		next, ok := nextProcessImagePathBuffer(size, written)
		if !ok {
			return ""
		}
		size = next
	}
}

// Kill 强制结束进程。force 参数保留给未来的「先温和后强杀」，当前 Windows 一律强杀
// （与 supervisor.StopOne 同一策略：SQLite WAL 下硬杀安全）。
func Kill(pid int, _ bool) error {
	if pid <= SystemPIDFloor {
		return fmt.Errorf("拒绝结束 PID %d：这是 Windows 的系统进程", pid)
	}
	h, err := windows.OpenProcess(processTerminate, false, uint32(pid))
	if err != nil {
		if err == windows.ERROR_ACCESS_DENIED {
			return fmt.Errorf("结束进程 %d 失败：权限不足（请以管理员身份运行 launcher）", pid)
		}
		return fmt.Errorf("结束进程 %d 失败：%v", pid, err)
	}
	defer windows.CloseHandle(h) //nolint:errcheck // 句柄关闭失败无可补救
	if err := windows.TerminateProcess(h, 1); err != nil {
		return fmt.Errorf("结束进程 %d 失败：%v", pid, err)
	}
	return nil
}

// ntohs 把网络序 16 位转主机序。
func ntohs(v uint16) uint16 {
	b := [2]byte{}
	binary.BigEndian.PutUint16(b[:], v)
	return binary.LittleEndian.Uint16(b[:])
}

// PortFree 判断端口当前是否真的没人监听。
//
// 不靠「试着 Listen 一下」：Windows 下 bind 的成功与否受 SO_EXCLUSIVEADDRUSE /
// SO_REUSEADDR 影响，能绑上不代表没人监听（例如另一个进程正 LISTENING 的 7515
// 仍能被 bind 成功）。所以直接查一次 TCP 表——表里没有监听者才算空闲。
func PortFree(port int) bool {
	if port <= 0 || port >= 65536 {
		return false
	}
	listeners, err := Listeners()
	if err != nil {
		return false
	}
	return len(listeners[port]) == 0
}
