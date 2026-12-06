package main

// 启动器运行日志。
//
// 这个程序是 windowsgui 子系统，没有控制台；用户反馈「打不开」时只能靠日志
// 定位（窗口没出现 / 卡在提权 / 卡在哈希校验等）。日志优先写在 exe 同目录，
// 目录不可写（放在只读目录、压缩包临时目录等）时退回
// %LOCALAPPDATA%\RF4 开源版启动器\join.log，两条路径都会回显给用户。

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	logFileName    = "RF4 开源版启动器.log"
	logFallbackDir = "RF4 开源版启动器"
	logMaxBytes    = 2 << 20
)

var (
	logMu    sync.Mutex
	logFile  *os.File
	logPath  string
	logStart = time.Now()

	uiLogOnce  sync.Once
	uiLogQueue chan string

	procRtlGetVersion = windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlGetVersion")
)

type osVersionInfoExW struct {
	OSVersionInfoSize uint32
	MajorVersion      uint32
	MinorVersion      uint32
	BuildNumber       uint32
	PlatformID        uint32
	CSDVersion        [128]uint16
	ServicePackMajor  uint16
	ServicePackMinor  uint16
	SuiteMask         uint16
	ProductType       byte
	Reserved          byte
}

// initLogging 打开日志文件；失败时静默降级，不影响启动流程。
func initLogging() {
	if logFile != nil {
		return
	}
	var candidates []string
	if dir := exeDir(); dir != "" && dir != "." {
		candidates = append(candidates, filepath.Join(dir, logFileName))
	}
	if cache, err := os.UserCacheDir(); err == nil {
		candidates = append(candidates, filepath.Join(cache, logFallbackDir, "join.log"))
	}
	for _, path := range candidates {
		f, err := openLogFile(path)
		if err != nil {
			continue
		}
		logFile, logPath = f, path
		return
	}
}

func openLogFile(path string) (*os.File, error) {
	if dir := filepath.Dir(path); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	// 长期使用后限制体积：超过上限就轮转一份 .1，避免日志无限增长。
	if st, err := os.Stat(path); err == nil && st.Size() > logMaxBytes {
		_ = os.Remove(path + ".1")
		_ = os.Rename(path, path+".1")
	}
	return os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
}

// logfAsync 供 WndProc 和窗口动作使用：日志盘卡住时只入队，不阻塞 UI 线程。
// 队列满时丢弃普通交互日志，关键后台任务仍使用同步 logf 记录。
func logfAsync(format string, args ...any) {
	uiLogOnce.Do(func() {
		uiLogQueue = make(chan string, 512)
		go func() {
			for line := range uiLogQueue {
				logf("%s", line)
			}
		}()
	})
	select {
	case uiLogQueue <- fmt.Sprintf(format, args...):
	default:
	}
}

// logPanicAsync 供 WndProc 的 panic 兜底使用，避免异常路径再次阻塞消息循环。
func logPanicAsync(where string, r any) {
	logfAsync("PANIC %s: %v\n%s", where, r, debug.Stack())
}

// logf 写一行日志并立即落盘，保证程序卡死或被强杀后仍能看到最后一步。
func logf(format string, args ...any) {
	logMu.Lock()
	defer logMu.Unlock()
	if logFile == nil {
		return
	}
	fmt.Fprintf(logFile, "[%s +%dms] %s\n",
		time.Now().Format("2006-01-02 15:04:05.000"),
		time.Since(logStart).Milliseconds(),
		fmt.Sprintf(format, args...))
}

// logPanic 记录未捕获的 panic 与调用栈。
func logPanic(where string, r any) {
	logf("PANIC %s: %v\n%s", where, r, debug.Stack())
}

func logStep(step preflightStep) {
	logf("自检: %s（%s）%s", step.Title, step.State, step.Note)
}

// isElevated 用于日志里标明当前进程权限。
func isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

func exeInfo() string {
	exe, err := os.Executable()
	if err != nil {
		return "未知"
	}
	st, err := os.Stat(exe)
	if err != nil {
		return exe
	}
	return fmt.Sprintf("%s（%d 字节，修改时间 %s）", exe, st.Size(), st.ModTime().Format("2006-01-02 15:04:05"))
}

func osVersion() string {
	var info osVersionInfoExW
	info.OSVersionInfoSize = uint32(unsafe.Sizeof(info))
	if status, _, _ := procRtlGetVersion.Call(uintptr(unsafe.Pointer(&info))); status != 0 {
		return fmt.Sprintf("%s/%s", runtime.GOOS, runtime.GOARCH)
	}
	return fmt.Sprintf("Windows %d.%d.%d/%s", info.MajorVersion, info.MinorVersion, info.BuildNumber, runtime.GOARCH)
}

// logEnv 记录一次启动的环境信息，便于按系统/权限/版本复现问题。
func logEnv() {
	logf("系统=%s", osVersion())
	logf("进程=%d 管理员=%v 参数=%q", os.Getpid(), isElevated(), os.Args[1:])
	logf("exe=%s", exeInfo())
	logf("日志文件=%s", logPath)
}
