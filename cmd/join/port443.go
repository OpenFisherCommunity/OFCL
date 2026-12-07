//go:build windows

package main

import (
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	afInet                   = 2
	afInet6                  = 23
	tcpTableOwnerPIDListener = 3
	errInsufficientBuffer    = 122
)

var (
	modIphlpapi             = windows.NewLazySystemDLL("iphlpapi.dll")
	procGetExtendedTcpTable = modIphlpapi.NewProc("GetExtendedTcpTable")
	probePort443Owner       = inspectLocalPort443
	probePort443TLS         = port443State
)

type tcpListener struct {
	LocalIP string
	Port    uint16
	PID     uint32
}

type port443Owner struct {
	Listening bool
	PID       uint32
	ProcName  string
	ExePath   string
	LocalAddr string
	IsServer  bool
	IsProxy   bool
}

func decodeNetworkPort(raw uint32) uint16 {
	return uint16((raw&0xFF)<<8 | (raw>>8)&0xFF)
}

func decodeTCP4Listeners(buf []byte, wantPort uint16) ([]tcpListener, error) {
	if len(buf) < 4 {
		return nil, fmt.Errorf("TCPv4 表长度不足: %d", len(buf))
	}
	count := int(binary.LittleEndian.Uint32(buf[:4]))
	const rowSize = 24
	if count < 0 || 4+count*rowSize > len(buf) {
		return nil, fmt.Errorf("TCPv4 表项数量越界: count=%d len=%d", count, len(buf))
	}
	var out []tcpListener
	for i := 0; i < count; i++ {
		off := 4 + i*rowSize
		row := buf[off : off+rowSize]
		port := decodeNetworkPort(binary.LittleEndian.Uint32(row[8:12]))
		if wantPort != 0 && port != wantPort {
			continue
		}
		ip := net.IPv4(row[4], row[5], row[6], row[7]).String()
		pid := binary.LittleEndian.Uint32(row[20:24])
		out = append(out, tcpListener{LocalIP: ip, Port: port, PID: pid})
	}
	return out, nil
}

func decodeTCP6Listeners(buf []byte, wantPort uint16) ([]tcpListener, error) {
	if len(buf) < 4 {
		return nil, fmt.Errorf("TCPv6 表长度不足: %d", len(buf))
	}
	count := int(binary.LittleEndian.Uint32(buf[:4]))
	const rowSize = 56
	if count < 0 || 4+count*rowSize > len(buf) {
		return nil, fmt.Errorf("TCPv6 表项数量越界: count=%d len=%d", count, len(buf))
	}
	var out []tcpListener
	for i := 0; i < count; i++ {
		off := 4 + i*rowSize
		row := buf[off : off+rowSize]
		port := decodeNetworkPort(binary.LittleEndian.Uint32(row[20:24]))
		if wantPort != 0 && port != wantPort {
			continue
		}
		ip := net.IP(append([]byte(nil), row[0:16]...)).String()
		pid := binary.LittleEndian.Uint32(row[52:56])
		out = append(out, tcpListener{LocalIP: ip, Port: port, PID: pid})
	}
	return out, nil
}

func queryExtendedTCPTable(family uint32) ([]byte, error) {
	var size uint32 = 16384
	for attempt := 0; attempt < 4; attempt++ {
		buf := make([]byte, size)
		ret, _, _ := procGetExtendedTcpTable.Call(
			uintptr(unsafe.Pointer(&buf[0])),
			uintptr(unsafe.Pointer(&size)),
			0,
			uintptr(family),
			uintptr(tcpTableOwnerPIDListener),
			0,
		)
		if ret == 0 {
			return buf[:size], nil
		}
		if ret != errInsufficientBuffer || size == 0 {
			return nil, fmt.Errorf("GetExtendedTcpTable(%d) failed: %d", family, ret)
		}
	}
	return nil, fmt.Errorf("GetExtendedTcpTable(%d) buffer retry exhausted", family)
}

func listTCPListeners(port uint16) ([]tcpListener, error) {
	var all []tcpListener
	var firstErr error
	if buf, err := queryExtendedTCPTable(afInet); err == nil {
		if rows, derr := decodeTCP4Listeners(buf, port); derr == nil {
			all = append(all, rows...)
		} else {
			firstErr = derr
		}
	} else {
		firstErr = err
	}
	if buf, err := queryExtendedTCPTable(afInet6); err == nil {
		if rows, derr := decodeTCP6Listeners(buf, port); derr == nil {
			all = append(all, rows...)
		} else if firstErr == nil {
			firstErr = derr
		}
	} else if firstErr == nil && len(all) == 0 {
		firstErr = err
	}
	if len(all) > 0 {
		return all, nil
	}
	return nil, firstErr
}

func snapshotRunningProcesses() map[uint32]string {
	out := map[uint32]string{}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return out
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return out
	}
	for {
		name := windows.UTF16ToString(entry.ExeFile[:])
		if name != "" {
			out[entry.ProcessID] = name
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}
	return out
}

func findPIDsByExeName(snap map[uint32]string, exeName string) []uint32 {
	var pids []uint32
	for pid, name := range snap {
		if strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(exeName)) {
			pids = append(pids, pid)
		}
	}
	sort.Slice(pids, func(i, j int) bool { return pids[i] < pids[j] })
	return pids
}

func processInfoByPID(pid uint32, snap map[uint32]string) (name, exePath string) {
	switch pid {
	case 0:
		return "System Idle Process", ""
	case 4:
		return "System", ""
	}
	if h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid); err == nil {
		defer windows.CloseHandle(h)
		buf := make([]uint16, 1024)
		sz := uint32(len(buf))
		if qErr := windows.QueryFullProcessImageName(h, 0, &buf[0], &sz); qErr == nil && sz > 0 {
			exePath = windows.UTF16ToString(buf[:sz])
			if exePath != "" {
				name = filepath.Base(exePath)
			}
		}
	}
	if name == "" && snap != nil {
		name = strings.TrimSpace(snap[pid])
	}
	if name == "" {
		name = "未知程序"
	}
	return name, exePath
}

func isRF4GatewayProcess(procName string) bool {
	return strings.EqualFold(strings.TrimSpace(procName), "gateway.exe")
}

func listenerPriority(localIP, targetIP string) int {
	ip := strings.Trim(strings.TrimSpace(localIP), "[]")
	target := strings.Trim(strings.TrimSpace(targetIP), "[]")
	switch {
	case target != "" && strings.EqualFold(ip, target):
		return 0
	case ip == "127.0.0.1" || ip == "::1":
		return 1
	case ip == "0.0.0.0" || ip == "::":
		return 2
	default:
		return 3
	}
}

func pickBestListener(listeners []tcpListener, targetIP string) (tcpListener, bool) {
	if len(listeners) == 0 {
		return tcpListener{}, false
	}
	best := listeners[0]
	bestRank := listenerPriority(best.LocalIP, targetIP)
	for _, ln := range listeners[1:] {
		rank := listenerPriority(ln.LocalIP, targetIP)
		if rank < bestRank {
			best = ln
			bestRank = rank
		}
	}
	return best, true
}

func inspectLocalPort443(targetIP string) port443Owner {
	listeners, err := listTCPListeners(443)
	if err != nil || len(listeners) == 0 {
		return port443Owner{}
	}
	ln, ok := pickBestListener(listeners, targetIP)
	if !ok {
		return port443Owner{}
	}
	snap := snapshotRunningProcesses()
	name, exePath := processInfoByPID(ln.PID, snap)
	return port443Owner{
		Listening: true,
		PID:       ln.PID,
		ProcName:  name,
		ExePath:   exePath,
		LocalAddr: net.JoinHostPort(ln.LocalIP, fmt.Sprintf("%d", ln.Port)),
		IsServer:  isRF4GatewayProcess(name),
		IsProxy:   ln.PID == uint32(os.Getpid()),
	}
}

func formatPort443ConflictDetail(owner port443Owner, forProxy bool) string {
	procName := strings.TrimSpace(owner.ProcName)
	if procName == "" {
		procName = "未知程序"
	}
	if owner.PID == 4 {
		if forProxy {
			return "本机 443 被系统进程 System (PID 4，常见为 IIS/HTTP.sys) 占用，无法启动代理；请先停止相关系统服务后重试"
		}
		return "本机 443 不是服务端占用，正被系统进程 System (PID 4，常见为 IIS/HTTP.sys) 占用；请先停止占用 443 的系统服务或关闭对应程序后重试"
	}
	if forProxy && owner.IsServer {
		return fmt.Sprintf("本机 443 被本地服务端 %s (PID %d) 占用，无法启动 443 代理；请先停止本地服务端或执行 taskkill /F /PID %d 后重试", procName, owner.PID, owner.PID)
	}
	if forProxy {
		return fmt.Sprintf("本机 443 被 %s (PID %d) 占用，登录代理无法启动；请先在任务管理器或执行 taskkill /F /PID %d 杀掉该进程后重试", procName, owner.PID, owner.PID)
	}
	return fmt.Sprintf("本机 443 不是服务端占用，正被 %s (PID %d) 占用；请先在任务管理器或执行 taskkill /F /PID %d 杀掉该进程后重试", procName, owner.PID, owner.PID)
}

func formatPort443ConflictReport(owner port443Owner, forProxy bool) string {
	base := formatPort443ConflictDetail(owner, forProxy)
	var extra []string
	if owner.LocalAddr != "" {
		extra = append(extra, "监听 "+owner.LocalAddr)
	}
	if owner.ExePath != "" {
		extra = append(extra, "路径 "+owner.ExePath)
	}
	if len(extra) == 0 {
		return base
	}
	return base + "（" + strings.Join(extra, "，") + "）"
}

func killProcessByPID(pid uint32) error {
	if pid == 0 || pid == 4 {
		return fmt.Errorf("拒绝结束系统进程 PID %d", pid)
	}
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid)
	if err != nil {
		return fmt.Errorf("打开进程 PID %d 失败: %w", pid, err)
	}
	defer windows.CloseHandle(h)
	if err := windows.TerminateProcess(h, 1); err != nil {
		return fmt.Errorf("结束进程 PID %d 失败: %w", pid, err)
	}
	_, _ = windows.WaitForSingleObject(h, 5000)
	return nil
}
